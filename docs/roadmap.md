# Snellius — Roadmap

**Last updated:** 2026-11-22

**Program:** [kgateway-tooling program.md](https://github.com/DuncanDoyle/kgateway-tooling/blob/main/program.md)

## Goal
A read-only web UI for kgateway (Envoy data plane) that lets platform operators see at a glance whether their gateways are healthy, understand where traffic goes and which policies are declared for an object and what the controller reports about them, and debug misrouted traffic in large deployments (100s of hostnames, 1000s of routes). It layers the higher-level semantics of Gateway API and kgateway policies on top of the cluster state, rather than being yet another Kubernetes resource viewer. The project is built so that downstream distributions can extend it without forking or copying code.

## Product principles
These apply to every phase. A phase design that breaks one needs a `decisions.md` entry.

1. **Semantics first, not a CR viewer.** Every page answers an operator question: is it healthy, where does this traffic go, what applies here. Raw YAML is a secondary tab, never the primary view.
2. **Read-only.** The UI never changes the cluster and stays GitOps-friendly. At most it outputs YAML (D-001). It may send test traffic through a Gateway, opt-in and guarded (D-064).
3. **Health is the home page.** It starts thin in Phase 1, and every later phase feeds new signals into it.
4. **Speak Gateway API; never re-implement translation.**
   - Gateway API resources and their status are the primary source, presented in the user's language.
   - A route that is Accepted and Programmed is treated as active as specified; the UI does not verify the data plane against the spec. It does show every signal that contradicts that status — xDS rejects, dropped or replaced rules, proxy readiness — and never reports green while one of them is active (D-006; the Phase 12 snapshot comparison is withdrawn, D-124).
   - Envoy/xDS config is evidence, not vocabulary. It is used only where Gateway API objects cannot answer the question, such as filter order or rejected config, and is always mapped back to the Gateway API objects that produced it.
   - The UI must never re-implement kgateway translation logic.
   - Policy resolution (attachment, inheritance, precedence, merge, override) comes only from the controller. Every policy value names its source: declared, controller-reported, inferred or unknown (D-121, D-122; program P-008).
5. **Built for 1000s of routes.** From Phase 2 on, indexing, filtering and pagination happen on the server. A whole-cluster graph is never a landing page.
6. **Works without an external metrics backend**, and gets richer when one is present. The first integration targets PromQL-compatible backends (Prometheus, Thanos, Mimir, VictoriaMetrics, …), behind an interface that downstreams can implement for others (D-007).
7. **Extensible.** Resource kinds, health checks, analyzers and pages register through a registry. A downstream distribution adds to it without touching core code (D-003).
8. **Never handles secret material.** The default RBAC has no Secret read access.
9. **Least privilege.** In secure mode a person, or an agent acting for them, sees nothing beyond what their Kubernetes RBAC lets them read. A change to an object the viewer cannot read never changes what they see. Snellius has no permission model of its own (D-085).
10. **One operator app.** Each feature answers an operator question on the page where that question comes up; the overview keeps only what needs action now, and each phase design states its overview footprint (D-088).

## UX & visual design
**Baseline:** the frontend design and frontend conventions guidelines that the agent tooling applies to this project:
- motion, layout, themes, contrast (at least WCAG AA), components, designed empty/error/loading states, and UX rules;
- React + TypeScript code structure.

**Project requirements on top of that baseline:**
1. **Open component library.** The repo is public, so the UI builds on an open-source component library (or its own components), never a proprietary one. The choice is made in the Phase 1 design.
2. **Rebrandable by downstreams.** All colour, typography, logo and product-name decisions flow from theme tokens, and a downstream build can override them without forking styles (D-008).
3. **Snellius identity.** The default theme carries the Snellius identity (from Phase 4). kgateway keeps its name wherever the UI shows the implementation it observes (D-061, superseding this point of D-008).
4. **One health vocabulary.** There is a fixed set of states (healthy, warning, error, unknown), always expressed as colour + icon + text, never colour alone. It is used identically everywhere: the banner, lists, detail pages and flow diagrams.
5. **Operator-grade navigation and density.**
   - Every view, including its filters and selection, has a shareable deep link.
   - The UI can be navigated with the keyboard.
   - Dense tables stay usable at 1000s of rows.

## Phases
Phases 4 and 5 were inserted on 2026-11-07 (D-061); the old Phases 4–11 became 6–13. Phase 7 was inserted on 2026-11-14 (D-084); the old Phases 7–13 are now 8–14. Closed records keep the old numbers; D-061 and D-084 map them.


### Phase 1 — Foundation & Overview
**Status:** Complete (2026-10-21) — `docs/phases/phase-1/phase-1-complete.md`
**Docs:** `docs/phases/phase-1/`

A minimal UI that is deployable and operational and already provides value. It can be installed with Helm or run locally against a kubeconfig, from the same binary (D-002). An operator sees:
- the kgateway logo, version and edition, and the health of the controller;
- counts of GatewayClasses, Gateways, routes by kind and policies by kind;
- the list of Gateways with their status;
- a first health banner: green, or the resources that are not Accepted or Programmed.

It also delivers the build foundation: the Go binary with the embedded SPA, a container image, a Helm chart, CI, and the extension registry seam. It also delivers the design foundation: the chosen component library, design tokens and themes (including the downstream override), and the health states.

### Phase 2 — Gateway & Route Explorer
**Status:** Complete (2026-10-29; `docs/phases/phase-2/phase-2-complete.md`)
**Docs:** `docs/phases/phase-2/`

- Drill into a Gateway: its listeners, ports, hostnames, TLS mode, addresses and attached routes.
- Drill into an HTTPRoute: its rules, matchers, filters, parentRefs, backends, conditions, delegation and ListenerSets.
- Navigate both ways, route → gateway and gateway → routes.
- Lists are indexed, filtered and paginated on the server.

### Phase 3 — Health & Diagnostics
**Status:** Complete (2026-11-07) — `docs/phases/phase-3/phase-3-complete.md`
**Docs:** `docs/phases/phase-3/`

"At a glance": the home page becomes the health overview, ranked by severity. Each finding links to the resource it concerns. Sources:
- an analyzer with stable finding codes: unresolved references, missing ReferenceGrant, rules dropped or replaced, policies whose target is not found, conflicting listeners;
- xDS rejects (NACKs) per gateway;
- controller and proxy pod health.
- "Pod health" is "process health": restarts and readiness come from the provider (D-016).
- A deterministic **suggested fix** where the evidence leaves exactly one correct change, such as the missing ReferenceGrant as YAML. No model: this is the first layer of AI-assisted diagnosis (Phase 14).

Open design question (raised 2026-10-28, decide during Phase 3 planning): should the engine move from full recomputes to incremental ones, for example with Istio's KRT collections, which kgateway itself uses? The gain is cheaper recomputes as clusters and analyzers grow. Phase 2 ended near its CPU budget, at 104–125 ms per full recompute on CI. The costs are a heavy, unversioned dependency, harder per-request consistency, and no reuse of kgateway's own code, because Go cannot link kgateway 2.3 and 2.4 into one binary. Before deciding, spike view A as KRT collections and measure CPU and memory against the current engine on the Large tier. Decided in 3.1 (2026-11-02): keep the immutable full recompute, with per-check memoization (D-027).

### Phase 4 — Snellius rebrand
**Status:** Complete (2026-11-07, v0.5.0)
**Docs:** `docs/phases/phase-4/`

The UI product is renamed Snellius: "See the whole picture.", "Kubernetes Gateway Management & Observability" (D-061).
- The UI identity: name, logo, palette and theme tokens.
- The artifacts: GitHub repo, Go module path, container image, Helm chart and binary names.
- kgateway stays the name of the observed implementation in all content about it.
- Finding codes keep the `KGWUI-` prefix, so API v1 does not break.

### Phase 5 — Generic Gateway API core
**Status:** Complete (2026-11-09, v0.6.0) — `docs/phases/phase-5/phase-5-complete.md`
**Docs:** `docs/phases/phase-5/`

The base becomes implementation-independent Kubernetes Gateway API. kgateway is plugin #1, on the same extension seam later editions use (D-061). No multi-implementation support is claimed; a core-only build is checked in a private compatibility CI, outside this repo, as proof the seam holds.

Rough sub-phases:
1. G1: a neutral install and detector, and a default scope.
2. G2: controller metrics behind the collector seam; kgateway-only checks move into a kgateway pack.
3. G3: dedupe the kgw23, kgw24 and kgw25 rule sets; extract a generic view A; delegation becomes optional.
4. G4: a kgateway pack for checks, kinds and condition types.
5. G5: web vocabulary and the delegation tab as contributions.
6. G6: the private compatibility check of a core-only build.

Why now: about 60% of the code is already generic, and the refactor is cheaper before the Policies phase adds kgateway policy semantics. Hooks run per install or per stage, so there is no measurable performance cost. Memory is the tight budget (+39.3 of 48 MiB retained heap), so the core owns the shared cache.

### Phase 6 — Traffic Flow & Backends
**Status:** Complete (2026-11-12, v0.7.0; patch v0.7.1 2026-11-14) — `docs/phases/phase-6/phase-6-complete.md`
**Docs:** `docs/phases/phase-6/`

- Where a route actually sends traffic: Services and Backends, weights, endpoint health and endpoint discovery status.
- A scoped flow diagram centred on a single gateway or route.
- A Backends list (kgateway `Backend` objects, Kubernetes Services and any other kind a route sends traffic to). Selecting one shows every route that routes to it, through which Gateways, listeners and hostnames: how this backend is exposed. It is the inverse of the route page's "other routes using this backend" (user, 2026-11-07).
- Must work with `Backend` status alone; Services and EndpointSlices are optional (D-016). Envoy cluster and endpoint health from the proxies moves to the proxy endpoint view after GA (D-069, #35); Phase 6 keeps the seams for it.

### Phase 7 — Identity & Access
**Status:** Complete (2026-11-19, v0.8.0) — `docs/phases/phase-7/phase-7-complete.md`
**Docs:** `docs/phases/phase-7/`

Inserted 2026-11-14 (D-084): authentication and authorisation come before any new feature. Ships as `v0.8.0`. Visibility follows Kubernetes RBAC exactly (principle 9, D-085).
- **Local mode (default):** UI and API on 127.0.0.1 in the pod, reachable only by `kubectl port-forward`, with a banner; whoever may port-forward sees everything Snellius reads (D-086).
- **Secure mode (production):** OIDC login through the issuer the cluster trusts; identity from TokenReview (no claim-mapping fallback in v0.8.0, D-098; managed clusters such as GKE and AKS through #51); access from SubjectAccessReview per object, cached briefly; fails closed. Exposing Snellius on a Service or HTTPRoute requires it. OpenShift's built-in OAuth follows after this phase, once a test cluster exists (user, 2026-11-14).
- **Visibility everywhere:** pages, lists, counts, facets, search, the map, exports and the API follow D-085's rule; pages from before Phase 6 get the D-077 treatment.
- **Two signals per route** (D-087): route configuration and traffic path. The traffic path reads unknown or incomplete when parts are hidden; `gateway-rejecting` and `backend-problem` move into it.
- **Sessions:** authorization code with PKCE, server-held tokens, idle and absolute expiry, CSRF protection.
- **Audit log:** a separate stream with a documented schema. On by default: security events, MCP calls, deliberate reads (detail, YAML, export) and list access summarised per session. Opt-in: a disclosure profile and every request.
- **Contract for agents** (D-089): every MCP form uses the same filter and audit records. The remote MCP server follows this phase.
- Not in scope: remote MCP, multi-cluster, a trusted-proxy identity mode (added when a user needs it), views beyond RBAC.

### Phase 8 — Policies & Filters
**Status:** Complete 2026-11-25 (`phases/phase-8/phase-8-complete.md`); release `v0.9.0` pending
**Docs:** `docs/phases/phase-8/`

Rescoped 2026-11-22 (D-121): declared policy visibility. Snellius never resolves policy; "effective policy" is not used.
- A Policies list and detail: targets as written, controller status per ancestor in its own words, missing targets, configuration per feature (CORS, JWT, ext-auth, rate limiting, transformations, …).
- On Gateway, listener, route and backend pages: policies that target the object, and policies that target its parents, each labelled with its source (D-122).
- Precedence annotations shown, never evaluated (D-126). Label selectors shown, never resolved (D-125).
- `pkg/policy`, the declared-policy model kgwctl imports (E7, D-123).
- Not in scope: which policies apply to a route, which won, merge results. The controller does not report them per route; the asks are upstream (design §10). The runtime view moves to Phase 12 (D-124). Route signals are unchanged (D-127).

### Phase 9 — Search & Route Tester
**Status:** Not started
**Docs:** `docs/phases/phase-9/`
**Version:** `v0.12.0`. The API seams for #97 and #98 ship first as `v0.11.0` (D-171, D-172, `docs/phases/api-seams/`; owner 2026-12-24).

- Search across 100s of hostnames and 1000s of paths.
- "Why does this request go here?": given a host, path, method and headers, show the winning listener, route and rule, and its backends.
- Show the rules that lost, and why, and shadowed or conflicting routes.
- **Send the request (opt-in):** send it to a Gateway listener from the UI and show the prediction next to the actual response (status, timing, Envoy's upstream headers). A mismatch links to the finding that explains it, e.g. KGWUI-023 for a 503 to a backend with no ready endpoints. Guardrails per D-064.
- **Copy as curl:** a `kubectl port-forward` plus `curl` pair that reproduces the request in a terminal or a ticket.
- Not in scope: saved test suites, re-runs or load tests. Snellius is an admin's debugging tool, not a testing platform like Postman or JMeter (user, 2026-11-08).

**Design question:** route precedence is defined by the Gateway API spec, so evaluating it over accepted routes is "speaking Gateway API". kgateway-specific behaviour (delegation, rule replacement) is the risk. The design decides whether the controller's xDS snapshot is used as a cross-check.

### Bundle mode (E16)
**Status:** library minor complete, release candidate in the gate (PR #80, `v0.10.0`); offline promotions wait on kgwctl#24; UI not started
**Docs:** `docs/phases/bundle-library/` (library minor)

Show one kgwctl support bundle in an environment with no access to the cluster (snellius#74). Owner priority (2026-11-28): right after Phase 9, before Phases 14 and 10–13.
1. **Library minor, now (D-150):** `v0.10.0`, before Phase 9, which becomes `v0.11.0` (now `v0.12.0`, after the API seams minor). Other Go programs build a snapshot from a bundle read through `kgwbundle`, or from plain objects, and run the engine once under the offline rules: missing or not-proven data never reads clean, and only KGWUI-005 and the controller case of 021 decide (D-157, owner 2026-12-04). Every other branch reads "could not check", and an offline install is never healthy. Convergence stays unknown (E14). Recorded and recomputed findings stay apart and are compared per finding. First consumer: kgwctl `bundle analyze` (Phase 4c.4). Also fixes snellius#79.
2. **Offline promotions, after the writer fields:** each branch that reads "could not check" in `v0.10.0` decides in its own additive minor, with a design note and a Codex review against the requirements of design §7.3. Order:
   1. KGWUI-023 (backend endpoints);
   2. KGWUI-004 (watched namespaces);
   3. KGWUI-024 (withheld config);
   4. the proxy case of KGWUI-021;
   5. the status checks: 002, 003, 011 (declared), 013, 014, 015, 016 (status), 017.

   Depends on kgwctl writing list outcomes, read windows, label provenance, install completeness and comparison data into the bundle ([kgwctl#24](https://github.com/DuncanDoyle/kgwctl/issues/24), edge E16). A promotion gets a slot once kgwctl names the kgwbundle release that carries its fields. Every ownership promotion (023, 004, 024, proxy 021) needs field 4, install completeness; 023 and 004 also need field 3, label provenance. kgwbundle `v0.3.0` brings fields 1, 2, 4, 5 and 6 (kgwctl D-041), so 024 and the proxy case of 021 can come first; 023 and 004 wait for field 3. Checks that need change over time (001 growth, 006, 010, 012, 018, 019, 020) and data that bundles do not collect (025, 026, config dumps) stay "could not check" offline. The rest (001 gauge, 007, 008, 009, 022 version skew, computed 011 and 016) have no promotion path yet; each needs its own design note first.
3. **Bundle mode UI, after Phase 9:** open a bundle in Snellius, label each finding "recorded at capture" or "recomputed", and show where they differ, with its own authorization model (no SubjectAccessReview without a cluster).
- Not in scope: collecting bundles on a schedule, alert context in bundles (kgwctl D-038).

### Phase 10 — Security Posture
**Status:** Not started
**Docs:** `docs/phases/phase-10/`

- TLS, mTLS and backend TLS indicators on flows (lock icons).
- Listener TLS modes.
- Routes without authentication or authorization.
- An opt-in certificate inventory with expiry dates (opt-in because it needs Secret access, see principle 8).
- Certificates may come from files, not Secrets (D-016).

**Requirement to design (user, 2026-11-12): updates and CVEs.** Supply-chain pressure makes "am I on a patched version?" a core posture question.
1. Show when a newer release, patch releases first, exists for Snellius itself and for each observed platform (kgateway, and any distribution a downstream adds through an extension seam).
2. Later: list the CVEs the running versions are affected by (critical, high and maybe medium), and whether an upgrade fixes them.

This is an upgrade decision for the operator (D-088), covering kgateway, its Envoy and Snellius. Image scanning stays with existing scanners. Security and compliance teams get machine-readable exports, not UI (#45).

**Design questions:** this is the UI's first outbound call, so it is opt-in and must work air-gapped (an offline feed or a mirror URL); which sources to trust (release feeds, OSV or GitHub advisories) and how to show their freshness; image digests versus version tags; how a downstream plugs in its own release and advisory feed.

### Phase 11 — Metrics & Insights
**Status:** Not started
**Docs:** `docs/phases/phase-11/`

- Golden metrics (traffic, errors, latency) shown in context on gateway and route pages, sourced from the proxy and controller metrics endpoints.
- An optional integration with a PromQL-compatible metrics backend for longer windows, with links out to Grafana for history.
- An exploration of access logs and traces, assuming they are exported via OpenTelemetry (D-007).

**Design question:** where this UI's job stops and the job of the metrics platform starts.

**Idea: alerting through exported findings (user, 2026-11-29).** Snellius publishes its findings as Prometheus metrics, so the platforms people already run (a Prometheus-compatible server, an observability platform, or an OTel Collector that scrapes) can alert on them. Snellius never becomes an alerting platform: no rule engine and no notification routing.
1. **Metric contract.** Metrics are per install, not per route: `snellius_active_findings{install,code,severity}`, `snellius_finding_evaluation_state{install,code,state}` (complete, pending or unavailable) and `snellius_finding_last_successful_evaluation_timestamp_seconds{install,code}`. Codes and severities come from fixed allowlists. Names, hosts, messages, versions, UIDs and evidence are never labels. Pull (`/metrics`) comes first and native OTLP later. Two tested example alert rules (a sustained finding, lost observation) ship outside the default chart install and are documented on snellius.dev. The first code is KGWUI-023. The design decides whether 001, 013 and 025/026 join in v1.
2. **Release blockers.**
   1. Disclosure: opt-in, on a separate protected listener, never on the probe port. A decision under D-085 sets the boundary for machine consumers (who can read dashboards, rules, remote-write data and notifications).
   2. False recovery: a finding drops to zero only after a complete assessment. Pending and unavailable are not cleared. Tests cover lost route, ownership and endpoint inputs, stalled collection and the warm-up after a restart.
3. **Two profiles, one engine.** The full Snellius with the metrics port on, or a headless `snellius-agent`: its own command and image, with no web assets, API, sessions, OIDC or MCP, and read-only RBAC. One Helm chart offers both profiles, never both in one release. The agent is for production clusters where the UI isn't allowed. The flow there: the agent alerts, the operator captures a `kgwctl bundle`, and opens it in Snellius bundle mode outside production (E16).
4. **Shared runtime.** The live wiring moves out of `pkg/app` (cache start, kind discovery, pack and extension collectors, engine loop) into a runtime both entry points use. One exporter reads one published model per scrape.
5. **One publisher per scope.** By default one profile runs. When alerting must survive UI maintenance or needs its own identity, both can run, and only the agent publishes. No leader election in v1: rollouts don't overlap, and the observation gap is documented.
6. **Extension seam (D-003).** A downstream build can make its own headless agent with its own detectors, checks and collectors, and opts its codes into the metric catalog explicitly. The design defines what `extension.Deps` supplies without the UI.
7. kgwctl is not the exporter. It stays capture and one-shot.

### Phase 12 — Runtime Filter Chain
**Status:** Not started
**Docs:** `docs/phases/phase-12/`

- The actual Envoy HTTP filter chain and filter order per route, mapped back to the Gateway API and policy resources that produced it.
- Controller-reported policy contributions (scoped `merge.*` records for listener, RouteConfiguration, virtual host and route), per level and never as the governing policy; the access and redaction decisions (D-124). Whole-block visibility (Phase 8 design §9) uses each block's enumerable evidence scope.
- An optional xDS cross-check of M-1's matcher that returns ambiguous on multi-context joins.
- Builds on the xdsview Phase 9 tag (program P-010, edge E15), which carries E4, E5 and E13. xdsview owns the mapping from Envoy names to Gateway API refs: `computed.EnvoyNamer` calls its `NameMapper`, which returns claims with certainty, kind and ambiguity (P-001).
- Before xdsview approves its Phase 9 design, Snellius reviews it against these needs (program open question 7).
- Easier standalone, because the admin server (9095) and Envoy admin are local (D-016).

### Phase 13 — App-Team Views
**Status:** Not started
**Docs:** `docs/phases/phase-13/`

Login and RBAC-driven visibility arrive in Phase 7. This phase adds what an application developer needs on top:
- Views centred on their own namespaces: their routes, their health and their traffic paths, without the platform-wide pages.
- A neutral authorisation story for platforms that are not plain Kubernetes RBAC is a design question (D-016).

### Phase 14 — AI-Assisted Diagnosis
**Status:** Not started
**Sequence:** after Phase 9, before Phase 10. It keeps the last number so references to Phases 10–13 stay valid.
**Docs:** `docs/phases/phase-14/`

"Explain this problem and suggest a fix", on a finding, a Gateway or a route. It builds on three layers:
1. Deterministic suggested fixes (Phase 3), which need no model.
2. The MCP server milestone, which lets any agent reason over the UI's data.
3. In this phase, an assistant inside the UI, behind a pluggable model provider. Any OpenAI-compatible endpoint works, which includes a local model, so no data has to leave the network.

The evidence from Phases 6–9 (backends, policies, the route tester) is what makes its suggestions good, which is why it comes after Phase 9.

**Constraints, from the product principles:**
- Optional and off by default, behind a provider interface like the metrics backend (principle 6, D-007).
- Read-only: suggestions are text and YAML the user applies; the UI never acts (principle 2, D-001).
- The model sees only what the viewer may see (the `Authorizer`), and never Secret material (principle 8).
- Every suggestion cites the evidence it rests on and is labelled as a suggestion. A model's guess about kgateway behaviour is not translation logic and is never presented as fact (principle 4).
- Cluster text (annotations, status messages, names) is untrusted input to the model. Prompt injection can at worst produce a bad suggestion, never an action.

**Design questions:** offline validation of suggested YAML (CRD schemas; a server-side dry-run needs write access); whether a kgateway debugging skill ships with the MCP server; how suggestions are evaluated before release.

**Idea to design (user, 2026-11-08): the agent proposes a test request.** To confirm a hypothesis ("the 503 is the empty endpoint slice"), the assistant proposes one route-tester request (Phase 9). A human reviews it and clicks Send; the agent never sends traffic itself. Same guardrails as D-064. The response goes back to the assistant as evidence. It is one request to confirm a diagnosis, not a test run.

## Milestones outside the phase sequence
- **Extension seam proof (after Phase 2):** runs as Phase 3 sub-phase 3.0 (2026-11-01). Besides kinds and detection, it adds the seams a downstream needs to ship a whole feature without forking: API endpoints, background collectors, check inputs, capabilities, a published shell package, in-page slots and chart extension values. `examples/downstream` uses every seam and runs in CI, so the proof is kept rather than thrown away. This validates D-003 before later phases build on it.
- **MCP server (D-089, D-149):** one read-only tool set (installs, findings with evidence and suggested fixes, the computed views), a Snellius package, growing as later phases add API such as the route tester (Phase 9). An agent never sees more than the person or identity it acts for, and its calls are audited.
  - **Remote MCP on Snellius (after Phase 7):** OAuth 2.1 resource server per the MCP spec, through the same `Authorizer` and audit log. For hosted agents without Kubernetes credentials, web-based AI clients, and people with SSO but no kubectl.
- **User manual (before Phase 14, user 2026-11-06):** user-facing documentation, written before Phase 14 (AI-Assisted Diagnosis), since its suggestions point users at it. It draws on `docs/documentation-notes.md`, and includes a scalability section: what the UI watches and holds in memory per kind, why some watches are cluster-wide (Services and EndpointSlices, D-031), and measured sizing per cluster size.

## Deferred / out of roadmap
- **Pre-apply "what-if" analysis of pasted YAML** (like gwctl `analyze -f`). Valuable, but write-path adjacent; revisit after Phase 9.
- **A kgateway CLI** is now a planned separate project. It imports `pkg/cache` and `pkg/engine` for a one-shot load (edge E2) and the Phase 3.3 analyzer as a package (edge E3). The MCP server milestone covers part of this need.
- **A Headlamp plugin.** It would be a second surface; one surface comes first.
- **A support-bundle export.** Revisit after Phase 12.
- **Proxy endpoint view** (#35, D-069). Per-proxy endpoints, health and drift against Kubernetes and the controller, opt-in. After GA; needs an upstream kgateway option for read-only `/clusters`.
- **GRPCRoute, TCPRoute and TLSRoute.** Not in Phase 2 scope (HTTPRoute first). Added when a phase design pulls them in.

## Assumptions
- Supported kgateway versions: the current OSS minor and the one before it (N, N-1). The exact matrix is set in the Phase 1 design.
- Tech stack: a Go backend and a React + TypeScript frontend, confirmed in the Phase 1 design.
