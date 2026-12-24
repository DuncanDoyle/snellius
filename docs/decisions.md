# Decision log

Append-only. Newest at the bottom. Supersede, don't edit.

## D-001 — The UI is read-only (2026-10-15, roadmap)
**Context:** Gateway configuration is typically managed through GitOps. CRUD-centric gateway UIs drift from Git and compete with the source of truth.
**Decision:** The UI never mutates cluster state. At most, a later feature may output YAML for the user to apply through their own pipeline.
**Alternatives:** A CRUD UI — rejected because it conflicts with GitOps and widens the RBAC and security surface.
**Consequences:** The backend needs only get/list/watch RBAC. Write-adjacent ideas (e.g. "what-if" YAML analysis) are deferred.

## D-002 — A Go backend with an embedded SPA, in one binary, for in-cluster and local use (2026-10-15, roadmap)
**Context:** A browser-only SPA cannot reach the controller admin server or proxy metrics. The API server offers no CORS support or browser login. Search, analyzers and effective-policy views over 1000s of routes need watch caches and indexes.
**Decision:** A single Go binary serves the API and the embedded React + TypeScript SPA. In-cluster it runs as a Helm-installed pod with a read-only ServiceAccount; locally it runs with the user's kubeconfig.
**Alternatives:**
- A pure SPA, through `kubectl proxy` or a token in the browser — rejected for the reachability, auth and scale reasons above.
- In-cluster only — rejected because of the slower dev loop.
- A Headlamp plugin — rejected because it binds the UI to a Kubernetes resource-viewer model; it remains a possible second surface (deferred).
**Consequences:** We own a backend, an image and a Helm chart from Phase 1. Semantics (health rules, analyzers) live in testable Go packages that a future CLI could reuse.

## D-003 — Extension through libraries and a downstream build (2026-10-15, roadmap)
**Context:** Downstream distributions must be able to extend the UI (extra policy kinds, pages, edition detection) without forking or copying code. This repo is public; downstream code is private.
**Decision:**
- This repo publishes a Go module, which holds the registries for resource kinds, health checks, analyzers and API routes, and a frontend package, which holds the app shell plus extension points for navigation, pages, per-kind renderers and health cards.
- A downstream repo has its own `main` and frontend entry point. It imports both, registers its extras, and builds its own image.
- The UI is descriptor-driven where practical, i.e. the backend describes kinds and features and the frontend renders them generically, so that most downstream additions need only Go code.
**Alternatives:**
- Runtime plugins (discoverable extension services plus remotely loaded JS modules) — rejected because versioning, security and compatibility testing are too complex for a single known downstream.
- One codebase with an edition flag — rejected because downstream code cannot live in a public repo.
**Consequences:**
- Public package boundaries (Go `pkg/`, the npm package exports) are an API and must be versioned.
- The extension seam is validated by a throwaway downstream build after Phase 2.
- This mirrors the functional-options and plugin-registration pattern that kgateway downstreams already use.

## D-004 — Platform operator is the primary persona (2026-10-15, roadmap)
**Context:** The persona determines the landing page, whether views are scoped, and how RBAC-aware the backend must be.
**Decision:** The UI is optimised for platform operators who own the gateways and need cluster-wide views. It acts with its own read-only ServiceAccount (in-cluster) or the user's kubeconfig (local).
**Alternatives:**
- Operators and app teams from day one — rejected because it pulls OIDC and impersonation into Phase 1.
- App developer first — rejected; the operator need is broader and more urgent.
**Consequences:** In-cluster access control relies on who can reach the Service until Phase 10 adds OIDC, impersonation and namespace-scoped views.

## D-005 — Present Gateway API semantics; never re-implement translation (2026-10-15, roadmap)
**Context:** Users think in Gateway API and policy resources, not Envoy xDS. Gateway API resources and their status already describe hostnames, paths and attachments. Re-implementing kgateway translation would drift from the controller.
**Decision:**
- Gateway API resources and their status conditions are the primary data source and the vocabulary of the UI.
- A route that is Accepted and Programmed is treated as active as specified. Divergence in the data plane is a kgateway bug, which the UI surfaces.
- xDS and Envoy config are used only where Gateway API cannot answer the question (filter order, rejected config), and are always mapped back to the originating resources.
- kgateway translation logic (including policy merge semantics) is never re-implemented.
- Separately: because the repo is public, vendor and commercial edition names are not used in code, file names or repo text; they are called "downstream distributions".
**Alternatives:** Deriving all routing answers from xDS — rejected because it makes Envoy the vocabulary and hides the Gateway API model users reason in.
**Consequences:**
- Phase 5 (effective policy) must build on policy ancestor status rather than on its own merge logic.
- Phase 6 (route tester) may evaluate spec-defined Gateway API precedence, but must decide how to handle kgateway-specific behaviour (delegation, rule replacement).

## D-006 — Contradicting signals are shown, not verified (2026-10-16, roadmap)
**Context:** D-005 said a data-plane divergence "is a kgateway bug, which the UI surfaces rather than hides". Read literally, that promises the UI verifies the data plane against the spec. Doing that requires predicting the expected Envoy config, which is the translation logic D-005 rules out.
**Decision:** This narrows the wording of D-005; the rest of D-005 stands.
- A route that is Accepted and Programmed is treated as active as specified, and the UI does not verify the data plane against the spec.
- The UI shows every signal that contradicts that status and never reports green while one of them is active. These signals are xDS rejects per gateway, dropped or replaced rules, Gateway `Programmed=False`, proxy readiness, and (Phase 9) differences between the controller's xDS snapshot and the config Envoy accepted.
**Alternatives:** Verifying the data plane against the spec — rejected because it requires re-implementing translation (D-005).
**Consequences:**
- A translation that is wrong but was accepted by Envoy stays invisible to the UI.
- Health roll-ups (Phase 1 banner, Phase 3 overview) must combine all of these signals, and no single green status can mask another.

## D-007 — Metrics backends are PromQL-first behind an interface; OpenTelemetry covers logs and traces (2026-10-16, roadmap)
**Context:** Principle 6 named Prometheus. Users run a range of metrics platforms, and OpenTelemetry was suggested as a more generic term.
**Decision:**
- The UI works without any external metrics backend. When one is configured, it queries it through a backend interface.
- The first implementation of that interface targets PromQL-compatible backends (Prometheus, Thanos, Mimir, Cortex, VictoriaMetrics). This fits because kgateway and Envoy expose Prometheus-format metrics, whether those metrics reach the store by scraping or through an OpenTelemetry Collector.
- Downstreams can implement the interface for other backends.
- In Phase 8, access-log and trace exploration assumes these are exported via OpenTelemetry.
**Alternatives:**
- Naming OpenTelemetry as the metrics source — rejected because OpenTelemetry defines production and transport (SDKs, OTLP, Collector), not a query API, so the UI cannot read metrics "from OTel".
- Naming Prometheus only — rejected as too narrow.
**Consequences:** The Phase 8 design defines the metrics backend interface and its extension point.

## D-008 — The UI is rebrandable by downstreams through theme tokens (2026-10-16, roadmap)
**Context:** D-003 lets downstream distributions extend the UI. A downstream build also needs to look like its own product (logo, palette, product name, typography) without forking styles or components. The public repo cannot use proprietary component libraries.
**Decision:**
- All visual identity flows from theme tokens: colours, typography, logo, product name and status colours.
- The default theme carries the kgateway identity.
- A downstream build supplies its own token set (and may add themes) through the frontend extension package. Core components never hard-code brand values.
- The UI builds on an open-source component library, chosen in the Phase 1 design. A downstream may use its own component library for the pages it adds.
**Alternatives:** Downstream forks the stylesheet or overrides CSS selectors — rejected as copy/paste in disguise, which breaks on every upstream change.
**Consequences:**
- The token set is part of the public extension API (D-003) and is versioned with it.
- Phase 1 must deliver the token system and at least one override path, tested.

## D-009 — Own watches for resources; pluggable, verified scope per controller install (2026-10-17, phase 1)
**Context:**
- The kgateway controller does not watch the whole cluster. `discoveryNamespaceSelectors` (env `KGW_DISCOVERY_NAMESPACE_SELECTORS`; a JSON list of label selectors, OR'ed, where empty means all) limits every namespaced kind it watches.
- Gateways count only if their GatewayClass `controllerName` matches.
- A resource outside that scope gets no status from kgateway, and previously written status is not cleared when a namespace is deselected. So a UI that ignores scope shows false errors and stale data.
- As of kgateway main `8a498c6406` (and 2.3/2.4), the controller exposes no effective-scope API. The admin server has no settings endpoint. `/snapshots/krt` is an internal, unbounded debug dump (it includes ConfigMap data) and is localhost-bound. `kgateway_resources_managed{namespace,parent,resource}` counts the namespace-filtered resources but is a metric, not a contract.
- Label filters for Secrets, ConfigMaps and Services are proposed upstream (kgateway#14530, #14801) and not merged.
- A cluster can run multiple kgateway installs with different scopes and versions.

Investigated independently by Codex and by a Claude subagent against kgateway main `8a498c6406`, `v2.4.x` and `v2.3.x`; the findings agreed.

**Decision:**
1. **Resources come from our own Kubernetes watches, permanently.** Informers provide change notification, a local cache and server-side indexing. We will not ask the controller to serve resources or notifications.
2. **Scope is pluggable.**
   - A `ScopeProvider` answers, per controller install, which namespaces and which `controllerName`s are in scope.
   - v1 is `NamespaceSelectorScope`: it reads `KGW_DISCOVERY_NAMESPACE_SELECTORS` from the running controller Pod spec (duplicate env entries resolve last-wins), applies kgateway's semantics (OR'ed selectors, empty means all, cluster-scoped objects always pass), and tracks namespace label changes live.
   - A later `ControllerScope` asks the controller once it exposes its effective scope.
   - Downstreams can register their own provider (D-003).
3. **Scope is verified.**
   - A pluggable `ScopeVerifier` checks the UI's view against the controller.
   - v1 compares per-namespace, per-kind counts with `kgateway_resources_managed`. A mismatch is a health warning ("UI scope differs from the controller"), never a silent correction.
   - The check is soft, because metric names can change upstream.
4. **Filters on referenced objects are not mirrored** (Secret/ConfigMap/Service label selectors, ServiceEntry/WorkloadEntry exclusions). The UI never resolves references itself; it shows `ResolvedRefs` as kgateway reports it (D-005).
5. **Scope is per controller install and first-class.**
   - The backend discovers all installs. Each one is a scope: namespace selector, controller and class names, version, edition and metrics endpoint.
   - One shared cache serves all scopes.
   - The API and URLs carry the install (`/api/v1/installs/{ns}/{name}/…`).
   - The shell shows an install switcher when there is more than one install, and the home page shows a health line per install.
   - A pinned mode (`--install`, Helm value) restricts the UI to one install for environments where installs isolate teams.
   - Routes are assigned to an install by the `controllerName` of the Gateway they attach to.
6. **Unwatched-namespace diagnostic.**
   - Route parentRefs are watched cluster-wide.
   - A route in a namespace outside its target Gateway's install scope becomes a warning finding ("targets Gateway X, but its namespace is not watched by the controller").
   - Such routes never count towards totals or health.
7. **Upstream proposal.** Propose a small read-only "effective scope" endpoint in kgateway: controller identity, version, `controllerName`s, and the effective namespace scope. It must be reachable without opening the admin server's pprof and log-level handlers.

**Alternatives:**
- Watching the whole cluster unfiltered — rejected: false errors and stale status.
- Using `/snapshots/krt` as the scope source — rejected: an unstable internal format, an unbounded dump that includes ConfigMap data, and localhost-bound.
- Deriving scope from status `controllerName` — rejected: out-of-scope and not-yet-reconciled resources look identical, and stale status survives deselection.
- Using `resources_managed` as the primary scope source — rejected as primary because it is a metric, not a contract; it is kept as the verifier.
- Fetching resources from the controller via a new introspection API — rejected: it needs a streaming and notification API upstream, which is a large ask with little gain over watches.
- Mirroring all controller filters — rejected: referenced-object filters are already reflected in status.

**Consequences:**
- `NamespaceSelectorScope` duplicates a small, stable piece of controller logic. It is pinned by tests per supported kgateway version, and the verifier exposes drift at runtime.
- The backend needs cluster-wide read access to the watched kinds and to Pods (for the controller env), plus `services/proxy` on the controller metrics Service for local mode.
- Open item for the Phase 1 design, to verify on a cluster: whether two installs can share a `controllerName` with disjoint namespace selectors. If they can, install assignment needs another tie-breaker.

## D-010 — Frontend foundation: React 19, emotion and open primitives (2026-10-17, phase 1)
**Context:**
- The OSS shell must host pages contributed by downstream builds (D-003).
- A known downstream's component library is built on React 19, emotion, `@rc-component/*`, `lucide-react`, `react-router` and SWR, with Vite and Vitest.
- Proprietary libraries cannot be used in this public repo (D-008).
**Decision:**
- React 19, TypeScript and Vite.
- `@emotion/react` / `@emotion/styled`, `react-router`, `lucide-react` and SWR.
- TanStack Table with virtualisation for dense tables.
- Vitest, Testing Library, Playwright and Biome for testing, linting and formatting.
- Our own small component set, built on open primitives.
**Alternatives:**
- MUI — rejected: heavy, and its distinctive look fights rebranding; downstream pages would show two visual languages.
- Radix/shadcn + Tailwind — rejected: a second styling system next to emotion for downstream pages.
**Consequences:**
- Downstream pages built on that library slot into the shell without a second styling system or conflicting React/router versions.
- The peer versions (React, emotion, router) become part of the extension contract.

## D-011 — Install page layout A, cluster landing C, "Control room" visual direction (2026-10-17, phase 1)
**Context:** The overview must answer "is it healthy, and if not, why" at a glance, scale to many findings, and handle clusters with several installs. Options were compared as wireframes in the visual companion.
**Decision:**
- **Install page (layout A):** a full-width health strip, then the top findings, count tiles and the Gateway table.
- **Cluster landing (layout C):** one card per install, shown only when there is more than one install and the UI is not pinned.
- **Visual direction "Control room":**
  - The dark theme is the default, built on the logo ink and logo blue; a light theme keeps the ink header band.
  - Figtree for UI text; JetBrains Mono for resource names, with the namespace dimmed.
  - Health states are always icon + colour + text.
**Alternatives:**
- Layout B, the inventory with a findings rail — rejected: the rail truncates findings and does not scale to many of them.
- Layout C as the only landing page — rejected: an extra click in the common single-install case.
- The "kgateway native" light-first direction — not chosen; the user preferred an operations-console feel.
**Consequences:**
- The theme tokens must support a dark-first default.
- Additional themes (for example Solarized) arrive later through the same tokens.

## D-012 — Multi-install and metric replica behaviour, observed (2026-10-19, phase 1)
**Context:** Design §13 items 1–2; experiment on kind with kgateway v2.4.7 (Gateway API v1.6.1), two installs (`kgw-a/kgateway`, `kgw-b/kgateway`) with disjoint `discoveryNamespaceSelectors` (`team=a`, `team=b`), both on the default `controllerName` `kgateway.dev/kgateway`. The metrics capture and the observedGeneration check were repeated on v2.3.11 (Gateway API v1.5.1, one install, two replicas).
**Decision:**
- **Shared `controllerName` works.** Both `helm install`s succeeded with no cluster-scoped conflict. There is one GatewayClass `kgateway` (`spec.controllerName: kgateway.dev/kgateway`), with a single `Accepted=True` condition ("GatewayClass accepted by kgateway controller", `observedGeneration: 1`). Its `resourceVersion` stayed at `683` across a 30 s wait and across the later scale-up, so there is no flapping. Both installs ran `KGW_DISCOVERY_NAMESPACE_SELECTORS` for their own team.
- **Gateways are reconciled only by the install whose selector matches.** `kubectl get gateway -A -o wide` shows `app-a/gw` and `app-b/gw` both `PROGRAMMED True`. Each namespace got its own `gw` proxy Deployment (`1/1`). The install in `kgw-a` logged nothing about `app-b`, and the install in `kgw-b` logged nothing about `app-a` (0 matching lines each). Proxy `node_id` was `gw-...-9pfwn.app-b` on install B.
- **Controller Pod labels** (identical on v2.4.7 and v2.3.11): `app.kubernetes.io/component=controller,app.kubernetes.io/instance=kgateway,app.kubernetes.io/name=kgateway,kgateway=kgateway,pod-template-hash=...`. Deployment name is `kgateway` in each install namespace (release name `kgateway`).
- **Metric replica semantics.** With `kgw-a/kgateway` at 2 replicas, both replicas report the same `kgateway_resources_managed` series (krt runs on every replica):
  ```
  kgateway_resources_managed{namespace="app-a",parent="",resource="BackendConfigPolicy"} 1
  kgateway_resources_managed{namespace="app-a",parent="gw",resource="Gateway"} 1
  kgateway_resources_managed{namespace="app-a",parent="gw",resource="HTTPRoute"} 1
  ```
  Only the replica that serves the proxy's xDS stream reports the reject, the other has no `envoy_xds_rejects_*` series at all (the series appears only after a reject). This is the same on v2.4.7 and v2.3.11:
  ```
  kgateway_envoy_xds_rejects_active{gateway_name="gw",gateway_namespace="app-a",type_url="envoy.config.cluster.v3.Cluster"} 1
  kgateway_envoy_xds_rejects_total{gateway_name="gw",gateway_namespace="app-a",type_url="envoy.config.cluster.v3.Cluster"} 1
  ```
  So the UI sums rejects over replicas and takes the max of `resources_managed`. A Gateway with no routes or policies shows only its own `resource="Gateway"` series, which is why the captures were taken after the routes were added.
- **observedGeneration is set** (v2.4.7 and v2.3.11): `kubectl get gateway -n app-a gw -o jsonpath='{.metadata.generation} {.status.conditions[*].observedGeneration}'` printed `1 1 1 1` (Accepted, Programmed and ResolvedRefs all at generation 1). On v2.4.7 the listener conditions (Accepted, Conflicted, ResolvedRefs, Programmed) were also at 1.
- **Reject trigger.** The invalid-cipher-suites `BackendConfigPolicy` produced the reject on both versions within seconds of the proxy being connected. Captures are in `pkg/ctrlmetrics/testdata/v2.4.7.txt` and `v2.3.11.txt`.

Install assignment keeps design §4.3 (controllerName ∩ namespace scope; ambiguity finding when >1). Metrics: rejects summed over replicas; resources_managed max over replicas.
**Alternatives:** n/a (observation).
**Consequences:** No change to design §4.3. Because both installs share one GatewayClass and one `controllerName`, `controllerName` alone cannot tell installs apart, so the namespace scope must. The GatewayClass status is not per install and cannot be used for per-install health. Task 8's contract test can rely on a reject series being present only after a reject, so its absence must read as zero.

## D-013 — Trust model: whoever reaches the UI may see everything it shows (2026-10-18, phase 1)
**Context:** The UI reads the cluster with its own ServiceAccount and has no authentication in Phase 1. Anyone who reaches it sees what that ServiceAccount can read, which can exceed their own Kubernetes RBAC. Any field of any resource can hold a secret (an inline token in an AI `Backend`, a literal env var in a Deployment), so field-level redaction cannot be made reliable.
**Decision:**
- Phase 1 follows the Argo CD model: a user who can access the UI is allowed to view everything the UI can show.
- The UI never reads Secrets; the ClusterRole excludes them. This is what "never handles secret material" means; no other field is redacted.
- Exposure stays the operator's choice: port-forward to the ClusterIP Service, or the optional HTTPRoute with authentication and authorisation in front of it (for example a kgateway TrafficPolicy on that route).
- The trust model is documented prominently in the README, the chart README/NOTES and the `httpRoute` values, and later in the docs.
- `pkg/api` gets an `Authorizer` seam that decides per request which resources and findings a caller may see. Phase 1 ships an allow-all implementation.
**Alternatives:**
- Per-user authorisation now (OIDC login plus SubjectAccessReview against a shared cache, like Kiali) — deferred: identity integration differs per cluster (OIDC, cloud IAM, none), and partial visibility needs its own health roll-up design.
- Port-forward only, no HTTPRoute — rejected by the user: operators can secure the route with the gateway they already run.
- Hiding Deployments or redacting fields — rejected: secrets can sit in any field, so it suggests a guarantee the UI cannot give.
**Consequences:**
- Per-user AuthN/AuthZ becomes a roadmap item that plugs into the `Authorizer` seam rather than a retrofit through every handler.
- Finding links work for every watched kind, Deployments included.
- Health stays truthful under partial visibility: the roll-up covers all findings. A finding about a resource the user may not view still shows its severity, code and resource identity (kind, namespace, name) so the platform team knows which team to ask, but not its message or evidence (user, 2026-10-18). This reveals that the named resource exists; a stricter namespace-only variant can be revisited with the per-user design.
- Namespace scope counts and install identity are not filtered by the `Authorizer`; revisit with per-user authorisation.
- Phase 7 (TLS posture) must not read Secrets under this model; certificate details wait for per-user authorisation or another source.

## D-014 — Watch freshness trusts informers, with failure detection (2026-10-19, phase 1)
**Context:** D-006 forbids a false green, so the UI must notice when its cached view of the cluster may be outdated. Five cross-model review rounds showed that exact catch-up detection on top of client-go informers (heartbeats on bookmarks, replay checkpoints) cannot be made correct without tracking client-go internals: bookmark delivery is not guaranteed, and a resumed watch's first event does not mean its backlog is applied.
**Decision:**
- Any failed List or Watch call, or a `watch.Error` event, makes that kind unavailable, which turns the install unknown.
- The kind recovers on a successful Watch call opened after the latest failure, or on the initial-events-end bookmark in watch-list mode. No event is required, so idle kinds recover too.
- Dead connections are detected by client-go's HTTP/2 health check (about 45 s).
- Known limit: right after recovery, the UI can show the pre-outage state for the few seconds client-go needs to replay missed events. The outage itself shows as unknown.
- Known limit: a routine 410 Gone / Expired relist counts as a failure, so the kind shows unknown for the relist window.
- Known limit: a late `watch.Error` from an already-replaced stream can keep a kind unavailable until the next Watch call.
**Alternatives:**
- Periodic full relists with list-age freshness — rejected: a permanent API load of one full list per kind per minute, for a few-second window.
- Heartbeat on watch bookmarks — rejected: bookmarks are not guaranteed on idle watches.
**Consequences:**
- The UI is as fresh as any controller built on informers, including kgateway's own.
- No extra API-server load.

## D-015 — Scope falls back to the Deployment template (2026-10-19, phase 1)
**Context:** The namespace scope is read from `KGW_DISCOVERY_NAMESPACE_SELECTORS` on a controller Pod. With no Pod (Deployment scaled to 0, Pods deleted, or the Pod watch failing) the scope was unknown, and an install with an unknown scope can only claim Gateways that no other install claims.
**Decision:**
- Source order: a Ready controller Pod, then any controller Pod, then the controller Deployment's Pod template.
- The Pod comes first because it shows what is running; during a rollout the template already holds the new config.
- The scope records its source, and the scope check names it when the template is used.
- `valueFrom`, invalid JSON and a downstream provider's unknown still give an unknown scope.
**Alternatives:**
- Template first — rejected: during a rollout it describes the future, not the running controller.
- Pod only (the previous rule) — rejected by the user: a controller scaled to 0 should not lose its scope.
**Consequences:**
- A controller scaled to 0 keeps its Gateways and shows red through KGWUI-005, not an ownership change.
- Known limit: during a rollout that changes the selectors, old and new Pods carry different scopes, so the scope can switch between them and the verifier may briefly report a mismatch.

## D-016 — Platform neutrality is a design principle (2026-10-20, phase 1)
**Context:**
- The product focus stays kgateway (and later downstream distributions) installed on Kubernetes. Standalone is a separate project; UI integration comes later. This decision only keeps that future open.
- A separate project will run kgateway (controller and Envoy) on hosts without Kubernetes workloads, and the UI should later work on top of it. Two future modes:
  - **kube-lite**: a local kube-apiserver serves Gateway API and kgateway CRDs and their status, but no Pods, Deployments, Services or EndpointSlices exist. The controller and Envoy are host processes; Gateways use `GatewayParameters.spec.selfManaged`.
  - **file mode**: no apiserver. Config is a folder of YAML files, status lives in the controller's memory, objects have no UID, `resourceVersion` or `generation`, and the UI may be embedded in the standalone binary.
- An audit at `c2c52b8` found that the shared object model (`pkg/objects`, `pkg/kinds`), the `Authorizer` and the read-only stance are already neutral. Install identity, readiness, metrics targets, scope, freshness keys, `/meta`, the API v1 install paths and SPA copy assume Kubernetes workloads (design §14.2).
- The first release (sub-phase 1.4) freezes API v1 paths and SPA URLs. Anything client-visible is cheap to neutralise before it and a breaking change after it.
- `selfManaged` Gateways exist in Kubernetes mode too. Today each one gets a false KGWUI-006 "Proxy deployment not found" warning.

**Decision:**
1. Platform neutrality is a design principle with eleven constraints, R1–R11 (design §14.1). Kubernetes is the first platform, not an assumption of core code.
2. "Core" means object assignment, checks, roll-up, overview, the API handlers and the SPA. Kubernetes workload types (`corev1`, `appsv1`), discovery and client-go live in a **provider**. Today that boundary is the `cache.Snapshot` plus `pkg/install`; making it a real provider interface waits until standalone exists (design §14.4).
3. Client-visible contracts are neutralised **now**, before the first release (design §14.3):
   - opaque install IDs;
   - optional platform-specific fields meaning "not applicable";
   - a platform plus capability set in `/meta`;
   - a SPA vocabulary for platform copy.
   Internal refactors wait. The exception is self-managed proxies, a bug in Kubernetes mode today. The Go extension API is excluded from the first release's compatibility promise until the extension-seam milestone.
4. **No new hard dependencies.** No new `corev1`/`appsv1` import, Pod or Deployment assumption, or discovery-API dependency enters core code. A per-file import-boundary test enforces the imports, and review checks the semantic assumptions.
5. **Supersedes part of D-009 §1.** "Resources come from our own Kubernetes watches" becomes the rule *for the Kubernetes and kube-lite providers*. A file-mode provider may get objects and status from the controller, because file mode has no other source. D-009's other rules, D-012 and D-015 are rules of the Kubernetes provider.
6. **D-014 is the Kubernetes provider's freshness contract.** Other providers state their own. A provider that cannot confirm status matches the current spec cannot report green.
7. Mirroring controller logic stays a pluggable interim with an upstream ask, including the self-managed detection (design §14.3, H5).

**Alternatives:**
- Do nothing until standalone is real. Rejected: install IDs, API paths, DTO required fields and the extension `Detector` signature would ship in v1 and need a breaking change later.
- Build the provider interface and a neutral `Install` now. Rejected: designing it without a second implementation guesses its shape, and it is a large refactor of approved, merged scope.
- A mode string (`platform: kubernetes|standalone`) the SPA branches on. Rejected: capabilities compose (kube-lite has scope but no workloads) and downstreams can add their own.

**Consequences:**
- Phase 1 gains a small set of hedges (design §14.3). They change the API v1 install path from `{ns}/{name}` to `{id}`, which is a public interface change before its first release.
- A self-managed Gateway no longer gets a false "proxy Deployment not found" warning. The UI says it cannot see that proxy's readiness instead, and every observed failure still shows.
- Later phases design against capabilities, not Kubernetes (design §14.5). Phase 3 "pod health" becomes "process health"; Phase 4 must work with `Backend` and Envoy cluster health alone; Phase 10 authorisation is K8s-only through a capability unless a neutral story exists.
- What a standalone status source must provide is recorded as requirements for that project, not designed here (design §14.6).
- User decisions (2026-10-20): the hedges are a new planned sub-phase 1.3, and packaging, CI and e2e become 1.4. Self-managed readiness is info. `Backend` is registered in the Phase 2 design.

## D-017 — Phase 1 review fixes: health gaps, RBAC, YAML freshness (2026-10-21, phase 1)
**Context:**
- The Phase 1 cross-model review (reviews/phase-codex.md) found health false greens and two smaller contract gaps. A separate verifier confirmed each against the code and kgateway v2.3.11/v2.4.7.
- Some fixes need a choice the design did not make.

**Decision:**
1. **Workloads at zero.** A controller Deployment with 0 desired replicas is red KGWUI-005 (D-015 already says so). A managed proxy Deployment with 0 desired replicas is warning KGWUI-006: the Gateway serves no traffic, but scaling to zero may be intentional. A proxy with fewer ready than desired replicas stays an error.
2. **ListenerSet status is required.** Owned ListenerSets join design §5.2's required-status list, because kgateway writes some failures (`rejectDeniedListenerSets`) only on the ListenerSet (D-006).
3. **Grace keeps a check pending.** During a missing proxy's grace period, the required proxy check is pending, not OK, so the install cannot show green.
4. **Scope verification compares stable kinds only.** Kinds that kgateway only watches with experimental features on (pre-v1 TCPRoute and TLSRoute, XListenerSet) are left out of KGWUI-007's comparison. We do not read the experimental-features flag. When the upstream scope endpoint reports enabled kinds (D-009 §7), the verifier uses that list, so experimental Gateway API support works across kgateway and downstream distributions.
5. **Least-privilege RBAC.** The ClusterRole drops the ReferenceGrant and CRD reads. No code reads them, and discovery needs neither. This supersedes design §8's list and pre-flight ruling PF11.
6. **YAML freshness.** The YAML view polls like the other pages. The resource endpoint reports the collection time in a response header, so the v1 JSON body is unchanged.

**Alternatives:**
- Proxy at zero as error. Rejected: scaling a Gateway to zero can be deliberate.
- Read the experimental-features env from the controller Pod. Rejected: it mirrors more controller logic; the upstream endpoint is the right source.
- Add a `collectedAt` field to the resource body. Rejected: the body is the raw object, and wrapping it breaks v1.

**Consequences:**
- Stabilization sub-phase 1.5 implements these with queue items Q9–Q17.
- The upstream scope proposal should ask for enabled kinds, as the draft already does; the verifier switches to it when it exists.

## D-018 — Status-less experimental objects warn, with a hint (2026-10-21, phase 1)
**Context:**
- Sub-phase 1.5 first skipped experimental-only objects (XListenerSet, pre-v1 TCPRoute and TLSRoute) that carry no status from the controller, so installs with experimental features off stayed quiet.
- The 1.5 cross-model review (reviews/1.5-codex.md #1) showed this hides a real failure: kgateway enables experimental features by default, so a never-processed object looked healthy.

**Decision:**
1. Status-less experimental-only objects follow the normal rule: KGWUI-003 "not yet processed" warning after the grace period.
2. The finding adds a hint that the controller's experimental Gateway API features may be off.
3. Which kinds are experimental-only depends on the controller version: kgateway 2.3 watches no TCPRoute without experimental features; 2.4 watches v1 TCPRoute always. When the version is unknown, a kind counts as experimental-only if any supported version gates it.
4. D-017 §4 (scope verification on stable kinds only) is unchanged and applies on the metrics side too.

**Alternatives:**
- Info only, roll-up green. Rejected: a failure on a default install stays green.
- Health unknown while such objects exist. Rejected: installs with experimental features off stay unknown forever.

**Consequences:**
- Installs with experimental features off show a steady, explained warning for those objects until the upstream scope endpoint reports enabled kinds (D-017 §4).

## D-019 — Event-driven model recompute (2026-10-22, phase 2)
**Status:** accepted 2026-10-23 (proposed 2026-10-22 from the user's design review; approved with the Phase 2 design)
**Context:**
- Phase 1 recomputes the whole model on a fixed ticker, `--poll-interval`, default 2 s (`pkg/engine/engine.go:209-222`, `cmd/kgateway-ui/main.go:23`). Most recomputes see an unchanged cache.
- Phase 2 adds computed views and indexes per recompute (D-020, Phase 2 design §3). A fixed 2 s cost at the Large tier is waste on an idle cluster and still adds up to 2 s of latency on a busy one.
- Informers already deliver every change. Time-driven state (grace expiry, metrics staleness) and access transitions (D-014) do not arrive as object events.

**Decision:**
1. The engine recomputes on triggers:
   - informer add, update and delete events for every watched kind, including Namespaces, Pods and Deployments;
   - access transitions, from the list/watch progress hooks, with a 1 s confirm tick as a fallback;
   - metrics scrape results; the scrape cadence (`--metrics-interval`) stays separate;
   - served-kinds changes;
   - scheduled deadlines: grace expiry, metrics staleness, and the maturation of KGWUI-012 and the computed KGWUI-011;
   - a slow safety timer.
2. **Source fingerprint.** Triggers only start recomputes; they prove nothing, because client-go updates the informer store before it calls event handlers. While copying the stores, a snapshot computes a fingerprint of exactly what it copied: per kind, the object count and an order-independent hash of (uid, `resourceVersion`), plus every access state, the metrics result and the served kinds. A model records the fingerprint of its snapshot.
3. **Scheduler.** One goroutine owns the state: idle, pending (with a due time) or running. Debounce: a 250 ms trailing quiet window, bounded to 1 s from the first trigger of a burst. Deadlines run at their instant without debounce. Single flight: triggers during a run keep the state pending, and one more run follows. A run never clears a trigger that arrived during it.
4. **Publication.** A run publishes one immutable value, `{Model, Source fingerprint, ConfirmedAt}`, through an atomic pointer. `ConfirmedAt` starts as the snapshot time. Nothing in a published value is changed afterwards.
5. **Confirmation.** Every second, when nothing is pending or running, the confirm tick computes the live fingerprint of the stores. If it equals the published one, it publishes a new value with the same Model and `ConfirmedAt = now`. If not, it does not confirm and schedules a recompute, so a change whose handler has not run yet is still caught. A hung recompute stops confirmation, so the SPA's stale rule still fires (D-006).
6. **Timestamps.** `computedAt` on the install list keeps its meaning: when the model behind health was computed. A new optional `confirmedAt` carries `ConfirmedAt`, and the cluster cards, install switcher and header read it, falling back to `computedAt`. `collectedAt` on the overview, health and every Phase 2 body, and the `Collected-At` header, carry `ConfirmedAt`. Per-check `collectedAt` and finding `since` are unchanged. The Phase 2 design §3.1 lists every field and consumer.
7. **`--poll-interval`** keeps its name and type. Its meaning becomes "recompute at least this often" (the safety timer). The default rises from 2 s to 30 s. A user who set 2 s gets Phase 1's cadence as a floor, so existing settings stay valid.
8. **Polling only reads.** The SPA keeps its 5 s poll. A request loads the published value once and serves its Model and `ConfirmedAt`; it renews nothing. Push stays out of scope.

**Alternatives:**
- Keep the fixed ticker. Rejected: a constant full recompute on idle clusters, and latency bounded by the interval.
- Incremental per-object index updates. Rejected for now: much more complex than an immutable rebuild, and unnecessary at the Large tier. Revisit if the Extreme tier numbers demand it.
- No debounce (recompute per event). Rejected: a Helm upgrade would cause hundreds of recomputes.
- Replace `--poll-interval` with a new flag. Rejected: it breaks existing invocations for no gain.
- Redefine `computedAt` as the confirmation time. Rejected: it has a documented meaning, and clients may rely on it.
- Stamp the confirmation time on the published Model. Rejected: it breaks immutability and can stamp an old model as current.
- Confirm on a counter bumped by event handlers. Rejected: handlers run after the store changes, so a notification backlog would renew freshness on old data.
- An engine-owned mirror store with its own revision. Rejected: the lagging handlers fill it, so it proves only what they delivered.

**Consequences:**
- The Model stays immutable and is swapped atomically. Between changes the Model, and so list order and cursors, stays the same.
- `pkg/cache` registers event handlers and exposes a trigger source and fingerprinted snapshots. The engine takes a clock, a trigger source and a snapshot source, so tests are deterministic with a fake clock, including the interleavings of snapshot, event, publication and confirmation, and paused handler delivery.
- The confirm tick walks the stores once a second; its cost is benchmarked in sub-phase 2.1.
- `installs.json` and `bare-installs.json` gain the optional `confirmedAt`; the change is additive.
- Budgets are stated per recompute and per change burst, not per fixed interval (Phase 2 design §9.6).
- The README and chart notes describe the new meaning of `--poll-interval`.

## D-020 — Computed views, labelled and cross-checked (2026-10-22, phase 2)
**Status:** accepted 2026-10-23 (proposed 2026-10-22 from the user's design review; approved with the Phase 2 design)
**Context:**
- D-005, D-016 §7 and the memory rule keep the UI from re-implementing controller logic, except as a pluggable, verified interim with an upstream ask.
- Three questions at the core of Gateway API observability have no answer in kgateway's status:
  - which listener a route attached to, and with which effective hostnames (status is per parentRef; listener status has only `attachedRoutes`);
  - which children a delegation ref selected, and which it dropped (a child dropped by the matcher fit gets no status, `v2.4.7 pkg/kgateway/translator/httproute/delegation_helpers.go:33-107`);
  - a delegated child's effective matcher.
- The only controller source is the admin server's `/snapshots/xds`. It binds to localhost, shares a port with `/logging` and pprof, and needs `pods/portforward` (Phase 2 design §3.7).

**Decision:** the user overrides the strict boundary for three views:
- **(A) route → listener attachment:** sectionName and port, allowedRoutes namespaces (including `Selector` on Namespace labels), kinds, and hostname intersection;
- **(B) delegation child selection:** name, `*` and label, with the namespace including the `DELEGATION_WILDCARD_NAMESPACE` controller env, read from the controller Pod like the scope selector, with D-015's fallback. Also the child's parentRef permission and the matcher fit, so the UI can show children that were selected but dropped;
- **(C) the effective matcher** of delegated children, in inherit-parent-matcher and default mode.

Rules for each view:
1. Every computed fact is labelled "computed by the UI", with the rule applied and the rule set.
2. It is cross-checked against what the controller reports:
   - per-listener `attachedRoutes`, with kgateway's exact counting semantics;
   - parentRef `Accepted` reasons;
   - child status entries;
   - the parent's `ResolvedRefs` (`BackendNotFound`, `RefNotPermitted`).
   A signal checks only the stage the rules model; later failures, such as backend resolution, are never disagreements. Expected signals are aggregated at the controller's reporting granularity. A passing check says what it covered ("count agrees", "status compatible" or "not independently verified"). A persistent disagreement is shown as "computed view disagrees with controller" and raises KGWUI-012 (warning). It is never hidden. `docs/phases/phase-2/computed-rules.md` §8-9 defines the contract.
3. The computation sits behind a pluggable interface (`pkg/computed`, like `pkg/proxymode`). It is pinned and tested per kgateway minor (rule sets `kgateway-2.3` and `kgateway-2.4`), with per-version golden fixtures. The rules are specified in `docs/phases/phase-2/computed-rules.md`. Delegation is evaluated with the parent's match as its ancestors left it; where that context cannot be resolved, the result is unknown.
4. Ownership, counts and install health stay status-based. A computed view explains and cross-checks; it never owns an object.
5. Each view has an upstream ask, and the computation becomes a cross-check once kgateway reports the fact.

Shadowed-match detection stays the controller's job: an upstream ask, consumed later. Hostname intersection (view A) is also recorded as a limitation: the UI shows status-level hostnames, not 2.4's listener isolation.

**Alternatives:**
- Status only, with "All listeners" and observed children only. Rejected by the user: it leaves the most common questions unanswered.
- Read `/snapshots/xds`. Rejected for Phase 2: write-class RBAC, a debug surface, and no reliable source attribution on 2.3.
- Compute without cross-check. Rejected: a silent UI bug would look like controller truth.

**Consequences:**
- The UI reads Namespace labels (already watched), and two controller env settings (`DELEGATION_WILDCARD_NAMESPACE`, `KGW_ENABLE_EXPERIMENTAL_GATEWAY_API_FEATURES`), for the computed views only. D-017 §4 is unchanged for the scope verifier.
- A new kgateway minor needs a rule-set review before it is supported.
- The kind e2e asserts that computed and controller counts agree on 2.3 and 2.4.
- New finding KGWUI-012. KGWUI-011 gains a computed trigger.
- When an install's discovery scope is unknown, view A is unknown (`scope-unknown`), so no KGWUI-012 comes from guessed candidates (user, 2026-10-24).
- Upstream asks: resolved route → listener relationships, delegation resolution per child, a controller-written state CRD outside Gateway API, shadowed-match conditions, and hostname resolution (Phase 2 design §14).

## D-021 — Delegation and attachment status, observed on a cluster (2026-10-23, phase 2)
**Status:** accepted 2026-10-23 (observation, sub-phase 2.1 Task 1)
**Context:**
- `computed-rules.md` §10 lists ten behaviours the rule sets assume but code reading cannot settle (design §9.5).
- Run on kind with kgateway v2.4.7 / Gateway API v1.6.1 and v2.3.11 / v1.5.1, experimental CRDs, plus the legacy XListenerSet CRD from v1.4.1 (the last release that ships it). Fixtures and runner: `test/e2e/fixtures/observe/`.
- World: Gateway `infra/edge` with listeners `http` 8080 and `https` 8443 (`*.example.com`); parent HTTPRoute `shop/api` attached to it. Each item was recorded after the Gateway and `shop/api` reported their current generation and two records 5 s apart matched. Items 1 and 6 were recorded again 30 s later; nothing changed.
- "Entry" means a `status.parents` item with `controllerName: kgateway.dev/kgateway`. "Synthesized ref" is `{group: gateway.networking.k8s.io, kind: HTTPRoute, name: api, namespace: shop}`.

**Decision:** the rule sets use these facts. Both tags agree except where noted.

| # | Applied | v2.4.7 | v2.3.11 |
|---|---|---|---|
| 1 | implicit child `c1`, then the parent switches its ref to `c1b` | `c1` entry under the synthesized ref, then `parents: []` | same |
| 2 | explicit child, parentRef `{group, kind: HTTPRoute, name: api}` (no namespace) | entry under the ref as written, no namespace | `parents: []` (no entry) |
| 3 | explicit children: `sectionName: http`; `port: 8080` | both entries as written, with `sectionName` or `port` | `sectionName`: `parents: []`; `port`: entry with `port: 8080` |
| 4 | implicit children by name, `*` in `orders`, label in `shop`, label in namespace `all` | an `Accepted=True` entry under the synthesized ref for each | same |
| 5 | hostname children: `c5d` fails the fit, `c5k` fits | `c5d` no status; `c5k` `Accepted=False/UnsupportedValue`; parent `ResolvedRefs=False/BackendNotFound` | same |
| 6 | child `c6` attached, then the parent match becomes `/store` | entry, then `parents: []` | same |
| 7 | quirk 1: refs `c7a`, `c7b` in one rule | proxy has two `/q1/a` routes (both from `c7a`) and one `/q1/b` | same |
| 7 | quirk 2: `c7c` under `/q1` and `/q2`; `c7d` (`/q1/d`) only under `/q2` | `c7d` `Accepted=True`; proxy has `/q1/d`; parent `ResolvedRefs=False/BackendNotFound` | same |
| 8 | mid-level `c8p`: self-delegation (cycle) and a missing Service, observed with two rule orderings | cycle rule first → `BackendNotFound`; Service rule first → `RefNotPermitted` | same |
| 8 | top-level: working Service rule plus an unresolved delegation ref | `ResolvedRefs=False/BackendNotFound` | same |
| 9 | one rule, matches `/api` and `/other`, child `c9` `/api/nine` | one entry, `Accepted=True`; parent `ResolvedRefs=False/BackendNotFound`; one proxy route | same |
| 10 | delegated child `c10`; route `lsr` on ListenerSet `infra/ls` (`extra` 8090); route `xlsr` on XListenerSet `infra/xls` (`legacy` 8091) | Gateway `http=3 https=3`: `good`, `broken` and `api`, not `c10` (baseline before any item: 2 each); `extra=1`; `legacy=1`; both sets `Accepted=True` | same |

Verbatim excerpts (`kubectl get httproute -o json | jq '.status.parents'`):
- Item 2, v2.4.7: `"parentRef":{"group":"gateway.networking.k8s.io","kind":"HTTPRoute","name":"api"}` with `Accepted=True`. v2.3.11: `"parents":[]`.
- Item 3, v2.3.11: `c3p` `"parentRef":{"group":"gateway.networking.k8s.io","kind":"HTTPRoute","name":"api","namespace":"shop","port":8080}`, `Accepted=True`; `c3s` `"parents":[]`.
- Items 1 and 6, both tags: `{"n":"shop/c1","parents":[]}`, `{"n":"shop/c6","parents":[]}`.
- Item 8, both tags: `c8p` `ResolvedRefs=False/BackendNotFound@1` (cycle rule first); `ResolvedRefs=False/RefNotPermitted@1` (Service rule first).
- Item 10, both tags: baseline `{"listeners":[{"name":"http","attachedRoutes":2},{"name":"https","attachedRoutes":2}]}`; after item 10 `{"name":"http","attachedRoutes":3},{"name":"https","attachedRoutes":3}`; `infra/ls` `{"type":"Accepted","status":"True","reason":"Accepted","observedGeneration":1}`, `{"name":"extra","attachedRoutes":1}`; `infra/xls` `{"type":"Accepted","status":"True","reason":"Accepted","observedGeneration":1}`, `{"name":"legacy","attachedRoutes":1}`.

Verbatim proxy routes for item 7, listener 8080, identical on both tags (`run.sh xds`; the `https` listener repeats them):
```
quirk 1 (prefix /q1):
{"name":"listener~8080~*-route-1-httproute-c7a-shop-0-0-matcher-0","match":{"path_separated_prefix":"/q1/a"}}
{"name":"listener~8080~*-route-2-httproute-c7a-shop-0-0-matcher-0","match":{"path_separated_prefix":"/q1/a"}}
{"name":"listener~8080~*-route-3-httproute-c7b-shop-0-0-matcher-0","match":{"path_separated_prefix":"/q1/b"}}
quirk 2 (prefix /q):
{"name":"listener~8080~*-route-1-httproute-c7c-shop-0-0-matcher-0","match":{"path_separated_prefix":"/q1/c"}}
{"name":"listener~8080~*-route-2-httproute-c7c-shop-0-0-matcher-0","match":{"path_separated_prefix":"/q2/c"}}
{"name":"listener~8080~*-route-3-httproute-c7d-shop-0-0-matcher-0","match":{"path_separated_prefix":"/q1/d"}}
{"name":"listener~8080~*-route-5-httproute-api-shop-1-0-matcher-0","match":{"path_separated_prefix":"/q2"}}
```

**Alternatives:** n/a (observation).

**Consequences:**
- Report keys (§7) are confirmed as written on both tags, including the 2.3 port case. No rule-set change.
- Clearing is verified on both sets only when a parent edit causes the drop: deselection (item 1) and matcher drop (item 6). §2 and the §8.3 "unexpected status" row mark that case verified, so a current leftover entry there can raise KGWUI-012 on 2.3 too (sub-phase 2.4). A drop caused by a child edit was not observed, and 2.3's clearing path was not traced in code. A leftover entry after a child-edit drop stays inconclusive (`not-verified`, no `disagrees`, no KGWUI-012) until observed. Reported-edge eligibility (§4.2) is unchanged.
- The two quirks of §5.4 are verified on both tags; the flag is removed. With quirk 2 a child can attach under a rule that never names it.
- A delegation context with no kept child sets the parent's `ResolvedRefs=False/BackendNotFound` (items 5, 7, 9), as §5.4's `valid == 0` says. 2.4 goldens for those fixtures expect it.
- When delegation and backend failures meet on one key, the last rule in spec order wins (observed with two rule orderings). §8.2 already compares the reason only without non-delegation backendRefs; unchanged.
- `attachedRoutes` never counts delegated children. A ListenerSet or XListenerSet route counts only on that set's listener, not on the Gateway's. View A (2.3) uses this.
- Phase 1's base fixtures attach `good` and `broken`; `blog/posts` is outside install A's scope and was not counted.

**Amended 2026-10-26 (observation):** A kind observation on kgateway v2.4.7 (Gateway API v1.6.1) and v2.3.11 (v1.5.1) showed that the controller clears a delegated child's stale status entry for a parent when the child is edited. Results are in `.superpowers/sdd/implementation-plan/observe-child-edit.md`; fixtures `test/e2e/fixtures/observe/11-child-matcher-edit.yaml` (child match becomes `/other/six`) and `12-child-parentrefs-edit.yaml` (child adds a parentRef the parent does not satisfy).
- Per tag, on v2.4.7 and on v2.3.11: case 1 (the child's match changes, so it no longer fits) and case 2 (the child adds parentRefs that do not permit the parent) each went from one entry to `[]` before the first poll (under 0.15 s). The control, a parent edit (`06b-matcher-dropped.yaml`), cleared too, in the same time.
- Code reading agrees: `ProcessHTTPRouteStatusMarkers` (`pkg/krtcollections/policy.go` V3:1119-1137, called from `proxy_syncer.go` V3:292-293; V4:1147-1178) clears any kgateway entry that is not reported, whatever caused the drop.
- Consequence: clearing is verified on both rule sets for every cause. A current leftover entry after any drop or deselection is `disagrees` after the 30 s window, and so KGWUI-012, on both sets. The split by cause in the consequences above, and PF1's use of first-seen times to decide the cause, are removed. Case 2 was a child that became `forbidden` (its new parentRef no longer permits the parent), so a forbidden child's leftover entry is verified too (ruling 2026-10-26, Task 61 fix round). Rules §2, §8.3, §10 and §11.4, design §5.2 and §14.5, the 2.4 brief and Task 61 follow.

## D-022 — Memory is gated on CPU and retained heap, not allocation (2026-10-25, phase 2)
**Status:** accepted 2026-10-25 (user)
**Context:**
- Design §9.6 gated allocation per warm recompute at ≤ 32 MiB at the Large tier, an unexplained number of our own (all §9.6 budgets are "our call"). The user kept it on 2026-10-23 when 2.2 measured 35.7 MB on CI.
- Allocation is short-lived garbage; it costs only through garbage collection. The stream budget (engine CPU ≤ 15 % of one core) measures that cost directly, and retained heap measures what the UI holds against the chart's pod limit (`limits.memory: 512Mi`).
- 2.3 at Large: 29.2 MiB per recompute in a consistent world, 44.2 MiB in a worst case where every route status contradicts view A (3,309 KGWUI-012 and 2,574 Phase 1 KGWUI-002 findings), 35.1 MiB after the cuts below; retained heap +13.6 and +16.1 MiB over the baseline.

**Decision:**
1. Allocation per warm recompute is reported, not gated.
2. The gates are engine CPU in the sustained stream (≤ 15 % of one core), retained heap (≤ 32 MiB above the baseline) and staying well inside the pod memory limit, each in the consistent world and in the worst case. "Well inside" is memory obtained from the OS during the sustained stream ≤ 256 MiB, half the limit **(our call)**.

**Consequences:**
- Task 49 runs the sustained stream in both worlds and applies the cheap allocation cuts anyway (pre-sized finding slices, `Finding.parent` as a pointer), which bring the worst case from 44.2 to 35.1 MiB.
- Replaces the user's 2026-10-23 "keep 32 MiB" for allocation; the ledger note to revisit it at each sub-phase close now applies to CPU and retained heap.

## D-023 — View A on the wire: hidden counts and merged written refs (2026-10-25, phase 2)
**Status:** accepted 2026-10-25 (user)
**Context:**
- The 2.3 cross-model review found that a hidden candidate route moved a visible route's membership: the count's unknown state and the `listener=` filter ignored the count's dependencies.
- The review also found that the route list showed only the first of several written parentRefs that resolve to one parent. Each has its own report key and check (rules §8.2), so a contradicting second check was invisible in the list.

**Decision:**
1. A count's facts, its check and its unknown state, reach a membership and the `listener=` filter only when the count's dependencies are visible. Otherwise the membership carries only its parentRef's check (design §7.2, §7.4 rule 5).
2. The list's one `ParentSummary.computed` merges those checks: worst state first (`disagrees` > `pending` > `unknown` > `restricted` > `checked`), coverage united, `restricted` if any side is. Route detail keeps each written ref separate (design §7.3, rules §8.4).

**Consequences:**
- A caller who cannot view a count's dependencies may see a membership as checked where an unrestricted caller sees it unknown. That reveals nothing hidden.
- No wire format change: `ParentSummary` keeps its shape.

**Amended 2026-10-26 (user):**
- Decision 1 is replaced. Listener facts are shown to every caller who can see the listener: the computed count, its cross-check, its unknown state and reason, and its isolation note. The count includes members the caller cannot see, as `attachedRoutes` does. A visible route's membership takes the count's state again, so an unknown count makes it unknown for every caller, and `listener=` has no members under it. Per-route facts of hidden routes stay hidden (design §7.2, §7.4 rules 4 and 5).
- Why: the re-review (R1, R2) showed that restricting a count leaks. Moving a hidden route or ListenerSet into or out of a listener's dependencies flipped visible facts between "Hidden" and their real state. The number of routes a Gateway serves is also a property of that Gateway.
- Decision 2, the written-ref merge, stands.

## D-024 — Views B and C: unknown scope and the inherited match (2026-10-26, phase 2)
**Status:** accepted 2026-10-26 (user; sub-phase 2.4 pre-flight PF4, PF5)
**Context:**
- When an install's discovery scope is unknown, view A is unknown: its candidates are a guess (user, 2026-10-24; rules §3.3). Views B and C had no such rule. With an unknown scope every namespace counts as in scope (`pkg/install/scope.go:45-48`), so view B would select routes the controller may not watch and could raise computed KGWUI-011 and KGWUI-012 on them.
- Design §7.4 rule 4 made a delegation context, row or effective matcher `restricted` when any route on its path was hidden. D-023's amendment showed that such restriction leaks: a fact flips between "Hidden" and its real state as a hidden object enters or leaves its dependencies. A hidden ancestor gaining or losing a path to a visible child flips that child's rows the same way.

**Decision:**
1. **Unknown scope.** An unknown discovery scope makes views B and C unknown. Every delegation row, context, effective matcher and check is `unknown` with reason `scope-unknown`. No computed or orphan KGWUI-011 and no KGWUI-012 from `child-entry` or `parent-resolvedrefs` is raised while it holds. This extends the 2026-10-24 decision.
2. **Inherited match.** A delegation row, delegation context or effective matcher on a child the caller can see shows its inherited match: the match each ancestor rule on the path delegated under, and the ancestors' names, even when an ancestor is hidden. Nothing else of a hidden ancestor is sent: no other rules, filters, backends, status or detail link (`link: none`). So these facts never turn "Hidden" because of a hidden ancestor.
3. The rule covers `GET …/delegation` (rows, contexts and the `outcome` filter), `RouteDetail.effective` and the computed `dropped` flag. Per-route facts of hidden routes that are not ancestors of a visible row stay hidden (design §7.4 rule 4). Row presence and `total` still count visible children only (rule 3).
- Why (user): the child's owner needs the inherited match to manage the child; the ancestor's name is already in the child's status (design §7.4 rule 8); the delegating match is what the parent deliberately handed to the child.

**Alternatives:**
- Restrict every fact with a hidden route on its path (design §7.4 rule 4 as first written). Rejected: visible rows flip to "Hidden" as hidden ancestors come and go, and the child's owner loses what they need.
- Compute views B and C over a guessed scope. Rejected: selection outside the controller's real scope raises false warnings.

**Consequences:**
- Rules §3.3, §5.6 and §11.2, and design §6.2, §7.3, §7.4 (rule 4b) and §9.1 change with this entry.
- A context's path steps carry each ancestor's name and the match it delegated under. Retained contexts grow by one match per path step, inside the retention caps of rules §5.7.
- Non-route dependencies still restrict: a root admitted through a `Selector` over a hidden Namespace, or a status root whose target is hidden, keeps its descendants' contexts, rows and effective matchers `restricted` (rules §11.2). Those facts are decided by hidden labels or hidden objects, not handed over by an ancestor **(our call; raised with the user)**.
- The same rule holds everywhere a hidden ancestor route of a visible child appears: the route header's up-chain step (design §7.4 rule 3, ancestor routes only) and KGWUI-011 and KGWUI-012 evidence (rule 7) show its name and the matches it delegated under, with no link and nothing else. A finding whose only hidden dependencies are such ancestors is not `evidenceRestricted`. Hidden Gateways and ListenerSets on the up-chain keep `{restricted: true}` **(our call, extends D-024)**.
- The computed `dropped` flag follows decision 2 (our call).

## D-025 — Delegation edge cap: lower default, configurable, GOMEMLIMIT (2026-10-27, phase 2)
**Status:** accepted 2026-10-27 (user)
**Context:**
- The Task 68 review measured Extreme dense selection (100 wildcard parents × 1,000 routes) with realistic status: at most 32 entries per route, the Gateway API MaxItems. At the 50,000 edge cap the peak heap was 640 MiB and the peak RSS 730 MiB, past the chart's 512Mi limit. `GOMEMLIMIT=400MiB` held the heap at 393 MiB but thrashed the GC (RSS 505 MiB). An edge cap of 10,000 gave 361 and 427 MiB; Large dense (20 × 500) 179 and 215 MiB.
- The scale fixture wrote 100 status entries per route, which a real API server rejects.
- Measured again for the cap (`bench/2.4-dense-memory.txt`, Apple M5, GOMAXPROCS=4, no `GOMEMLIMIT`): peak RSS 423–465 MiB at 10,000, 509–566 MiB at 20,000, 702–760 MiB at 50,000. Below 10,000 the curve flattens: 404–412 MiB at 5,000 and 372–433 MiB at 2,000 or less. The floor is the snapshot (69 MiB live) plus the rest of the engine and model (54 MiB live), doubled by the GC's heap target while two models are live.

**Decision:**
1. The default edge cap is 10,000 selected edges per install, down from 50,000 (rules §5.7) **(user, 2026-10-27)**. It is the largest round value inside the limit; it keeps Large dense (10,000 edges) uncut and Large's 2,017 view B rows well under it.
2. The cap is configurable: the binary flag `--delegation-edge-cap` and the chart value `delegation.edgeCap`. Zero keeps the default; a negative value fails start-up. The other bounds stay unexposed **(user, 2026-10-27)**.
3. The chart sets `GOMEMLIMIT` to the container's `limits.memory` through the downward API, and leaves it unset without a memory limit **(user, 2026-10-27)**. The downward API cannot scale the value, so it is the whole limit, not a fraction of it.
- The gate `TestBudgetDenseMemory` (bench tag) holds Extreme dense at the default, with no `GOMEMLIMIT`, to peak RSS ≤ 480 MiB and peak heap ≤ 432 MiB. The 400 and 320 MiB first proposed sit below the floor at any cap, so no cap meets them **(our call; raised with the user)**.

**Consequences:**
- Past the cap, parents read "too large to compute"; rows already computed keep their outcomes with some paths not computed.
- A hit edge cap makes every route incomplete (rules §8.5), so negative checks are silent across the install: no missing child entry and no computed KGWUI-011.
- A higher cap needs a higher memory limit. The user docs say so (`docs/documentation-notes.md`).
- `GOMEMLIMIT` follows the pod limit, so raising `limits.memory` raises it too. It is a safety net, not a substitute for the cap: at 50,000 with the limit set the RSS still reached 599 MiB.
- `scale.DenseSelection` writes at most 32 status entries per route (`scale.MaxRouteParentStatuses`).
- Depth bound 100 (our call, 2.4): a path of more than 100 routes is cut there as `too-large` (rules §5.7). Each context's deps hold its path's routes, so an uncapped 3,000-route chain retained 290 MiB; at the cap it retains about 1 MiB (`TestBudgetDeepChain`). It is not exposed as a flag.

**Amended 2026-10-27 (user sign-off):**
- The gate `TestBudgetDenseMemory` checks peak heap only (≤ 432 MiB at the default cap). RSS stays measured and logged but is not gated: it had about 11 MiB of margin and could flake on CI. This replaces the RSS ≤ 480 MiB part of the gate above.
- `GOMEMLIMIT` is 90 % of the pod memory limit, not the whole limit, and the binary sets it. The chart passes the raw limit in `KGWUI_MEMORY_LIMIT` through the downward API (only with `resources.limits.memory`), and at start-up the binary calls `debug.SetMemoryLimit` with 90 % of it. An explicit `GOMEMLIMIT` wins; a missing, zero or unparsable value is ignored and logged. This replaces decision 3's chart-set `GOMEMLIMIT` and the matching consequence.

**Amended 2026-10-28 (user):**
- The gate takes the median peak heap of five child processes at the default cap, still ≤ 432 MiB. A single peak sample flakes on GC timing: the same code and allocations ranged 362–452 MiB. Twice the default and 50,000 run once and are reported only.

## D-026 — Sub-phase 2.5: expected outputs the design does not state (2026-10-28, phase 2)
**Status:** accepted 2026-10-28 (our call)

**Context:** The 2.5 brief marks three expected outputs as inferred. The process requires each to be confirmed or recorded before implementation.

**Decision:**
1. A failed or stale `/delegation` poll turns the Delegation tab's states Unknown at once, and the next good poll restores them. This is how the 2.2 detail pages behave (design §8.6).
2. A hidden ref that the edge cap cut reads the same as an uncut restricted ref: `restricted`, nothing more (design §7.4 rule 4c).
3. The TypeScript golden guard fails typecheck or the tests when a wire value's type in `types.ts` stops matching the goldens.

**Consequences:** These are the 2.5 acceptance rows for Q1, Q4 and Q7. Each reuses an existing rule, so no new behaviour is introduced.

**Alternatives:** n/a.

## D-028 — Stable finding identity, groups and ranking (2026-11-01, phase 3)
**Status:** accepted 2026-11-01 (user approved the Phase 3 design and plan)

**Context:** Phase 2 findings have no id, so the SPA cannot link, page or track a finding across recomputes (phase-2 review finding 8).

**Decision:** Every finding gets a stable `id` from its code and identity key, and a `group` when it shares a cause with others. Groups are ranked by severity, blast radius and class (design §5).

**Consequences:** `id` and `group` are optional API fields. Findings page on the server by rank.

**Alternatives:** n/a.

## D-029 — Process health through `process.Source` (2026-11-01, phase 3)
**Status:** accepted 2026-11-01 (user approved the Phase 3 design and plan)

**Context:** Phase 3 reports controller and proxy process health (D-016) without reading admin ports or Pod output.

**Decision:** Process facts come through `process.Source`, with one allowlisted Kubernetes source. Proxy Pods, Warning Events and Gateway API CRD metadata are watched. Termination messages and probe output are never read (design §9, §18). This reverses D-017 §5 for CRD metadata only, behind a toggle.

**Consequences:** New watches and RBAC rows, each with a capability that degrades to "not available".

**Alternatives:** n/a.

## D-030 — Specific codes replace KGWUI-002 for their reasons (2026-11-01, phase 3)
**Status:** accepted 2026-11-01 (user approved the Phase 3 design and plan)

**Context:** KGWUI-002 covers every `False` condition, so its message cannot say what to fix.

**Decision:** Specific codes (013, 014, 015, 016) replace 002 for their reasons; 002 stays the fallback. KGWUI-001 is re-specified rather than adding a "status says healthy" code. A row whose Gateway rejects config is never healthy (design §7.1, §8.3, §8.4).

**Consequences:** A listed exception to the additive golden test: only the `code` and `slug` of the named findings change. API v1 has no release yet.

**Alternatives:** n/a.

## D-031 — Backend readiness from Services and EndpointSlices (2026-11-01, phase 3)
**Status:** accepted 2026-11-01 (user approved the Phase 3 design and plan)

**Context:** A route can be accepted while its backend has no ready endpoints.

**Decision:** KGWUI-023 reads Services and EndpointSlices, limited to Service refs the controller resolved (design §11).

**Consequences:** New watches with transforms and an `endpoints` capability, in 3.4.

**Alternatives:** n/a.

## D-032 — The `health.Check` contract changes to `Name`, `Inputs`, `Run(RunContext)` (2026-11-01, phase 3)
**Status:** accepted 2026-10-29 (user)

**Context:** Checks recompute on every change, and downstream checks cannot declare new inputs.

**Decision:** A breaking change to `Name`, `Inputs`, `Run(RunContext)`, with an engine-owned Store per (install, check) and memoization on the declared inputs (design §16.2).

**Consequences:** Every core, example and downstream check migrates in 3.1. README upgrade notes. The last planned break of the Go extension API.

**Alternatives:** n/a.

## D-033 — kgateway 2.5 joins the support matrix at GA (2026-11-01, phase 3)
**Status:** accepted 2026-10-29 (user)

**Decision:** kgateway 2.5 is supported in 3.4, once 2.5.0 GA ships. Before GA it runs on the 2.4 rule set (design §7.6, §8.6, §23).

**Consequences:** If GA is not out at 3.4, its 2.5 tasks wait and the rest ships.

**Alternatives:** n/a.

## D-034 — No Phase 3 check is required (2026-11-01, phase 3)
**Status:** accepted 2026-11-01 (our call, approved with the design)

**Decision:** A check whose input is off, denied, failing or absent returns "not available" with a reason. It never raises KGWUI-008 and never turns the install unknown. `since` is the controller's time for status findings and the UI's first-seen time for UI-derived ones (design §5.1, §7.1).

**Consequences:** Existing required checks keep their flag.

**Alternatives:** n/a.

## D-035 — Path-based breadcrumbs, a shared object header and a fluid layout (2026-11-01, phase 3)
**Status:** accepted 2026-10-29 (user)

**Decision:** Breadcrumbs follow the path the user took, carried in the URL (`via`). Every detail page has an object header. The layout is fluid up to 2400 px, with two columns on detail pages from 1600 px (design §17.6).

**Alternatives:** n/a.

## D-036 — Deterministic suggested fixes (2026-11-01, phase 3)
**Status:** accepted 2026-10-29 (user)

**Decision:** A fix is suggested only where exactly one change follows from the spec, discovery or a watched object. It is a fragment with its location for existing objects. It is never applied and never derived from translation logic (design §7.7).

**Consequences:** AI-assisted diagnosis is a later phase (roadmap Phase 11).

**Alternatives:** n/a.

## D-037 — Envoy stats from the proxies; controller logs opt-in (2026-11-01, phase 3)
**Status:** accepted 2026-11-01 (user)

**Decision:** Envoy stats are read from each proxy's stats listener, with no new RBAC. Controller logs are opt-in and limited to the install namespace; only fixed fields are kept, and log text is never stored or shown. Proxy logs, `/config_dump` and admin ports stay out until per-user identity (Phase 10) and Phase 9 (design §8.8, §8.9, §12, §18).

**Alternatives:** n/a.

## D-038 — Extension seams for downstream features, as sub-phase 3.0 (2026-11-01, phase 3)
**Status:** accepted 2026-11-01 (user)

**Context:** A downstream build could add checks, but not a whole feature, without forking.

**Decision:** Seven seams: endpoints, collectors, open check inputs, capabilities, a built shell package, in-page slots and chart extension values (design §4.1). They ship as sub-phase 3.0. `examples/downstream` in CI is the standing proof.

**Alternatives:** n/a.

## D-039 — Dense memory gate on retained heap and bytes per recompute (2026-11-01, phase 3)
**Status:** accepted 2026-11-01 (user); D-044 adds the analyzer stage's allocations to the deterministic gates

**Context:** `TestBudgetDenseMemory` gated the median peak heap of five runs at ≤ 432 MiB (D-025). Peak heap depends on when the GC runs: on the same code, medians ranged 427–440 MiB, and the 2.4 code (`3eceda6`) failed it too. The heap retained and the bytes allocated were identical in every run, before and after 3.0.

**Decision:** The gate checks three medians at the default edge cap: the heap retained after warm recomputes (≤ 176 MiB), the bytes allocated by the cold recompute (≤ 246 MiB) and per warm recompute (≤ 185 MiB). Each is the 2.4 measurement (160, 210 and 168 MiB; the cold allocation is 224 MiB on the linux/amd64 CI runner) plus about 10 % of the larger value. The cold budget went from 231 to 246 MiB on 2026-11-02 so CI keeps the same headroom (user). Peak heap and RSS stay logged, not gated. The binary's soft memory limit (90 % of the pod limit, D-025) makes the GC work harder near the limit; it does not guarantee the pod stays under it.

**Consequences:** A regression in what the engine keeps or allocates fails the gate deterministically. A change that only moves GC timing does not. A change that holds more memory at once without allocating more is not gated; peak heap is logged for it (tracked in `phase-status.md`).

**Alternatives:** Raise the peak-heap budget; rejected, since the 2.4 code already sits at it and noise stays.

## D-027 — Keep the immutable full recompute; no KRT (2026-11-02, phase 3)
**Status:** accepted 2026-11-02 (decision rule of design §16.1, written before the spike)

**Context:** Recompute cost grows with analyzers and cluster size, and Phase 2 ended near its CPU budget. Istio's KRT collections recompute incrementally. Sub-phase 3.1 rebuilt view A on KRT in a throwaway spike and measured it at Large against the current engine (`bench/3.1-krt-spike.txt`).

**Decision:** Keep the immutable full recompute. Add per-check memoization (design §16.2). The spike failed two of five criteria:

| Criterion | Measured | Pass |
|---|---|---|
| Spec-edit stream CPU at least 40 % lower | 14.2 % against 10.9 % of one core: 30 % higher | no |
| Retained heap no more than +16 MiB | +16.5 to +19.4 MiB | no |
| One immutable published value per request | yes, only through a hand-built three-step barrier (KRT has no flush call) | yes |
| No `replace` directives | none | yes |
| Apache-2.0 compatible licences | Apache-2.0, MIT, BSD, MPL-2.0 | yes |

Other costs: binary +7.9 MB (+27 %), module graph 318 → 1,429 lines, Go floor 1.27.1, a forced Kubernetes client upgrade, and `istio.io/istio` has only pseudo-versions.

**Consequences:** Phase 3 continues with declared check inputs and memoization (Task 18), which an incremental engine could feed later. The spike rebuilt view A only, which is 3.6 % of recompute CPU, so it could not show a 40 % gain on its own. A future proposal would have to move all views and checks, at the dependency costs above.

**Alternatives:** Adopt KRT for views and analyzers in a follow-up phase; rejected by the rule.

## D-040 — Finding ids hash only data a restricted row shows (2026-11-02, phase 3)
**Status:** accepted 2026-11-02 (user, Codex 3.1 review #3); replaces ruling R24

**Context:** A restricted row shows a finding's `id`, code and resource. The hash scheme is public. KGWUI-002 hashed the condition type into its id, so a caller could hash `Accepted` and `Programmed` and learn which hidden condition failed. A low-entropy value is not hidden by hashing it.

**Decision:** An id hashes only the install, the code, the resource and data the resource's spec shows. Hidden parts of the discriminator become ordinals (`#n`): a rank in a stable order among the resource's findings of that code. This covers KGWUI-002 condition types, KGWUI-011 computed parents, KGWUI-012 subjects and status-only owners (policy ancestors, status-reported route parents; ruling R33). Design §5.1 lists the discriminators; §14 rule 11 states the rule.

**Consequences:** A restricted id reveals nothing a restricted row does not. An id can shift when a sibling finding on the same owner appears or clears, and the UI-derived `since` moves with it. Clients compare ids and never parse them.

**Alternatives:** Hash the hidden values (R24); rejected, since a guessed value can be confirmed.

## D-041 — Breadcrumbs resolve through the Authorizer (2026-11-02, phase 3)
**Status:** accepted 2026-11-02 (user, Codex 3.1 review #4); replaces ruling R31

**Context:** The breadcrumb trail lives in the URL (`via`, D-035). A crumb the page did not hold showed its URL name and linked to it, so a deleted object stayed clickable and a hidden object's name showed.

**Decision:** `GET /api/v1/installs/{id}/refs` takes 1–6 `ref` values and returns each as a `LinkedRef`, through the Authorizer. The shell resolves the last 12 object crumbs, in at most two requests (ruling R34); older crumbs get the restricted label without a link. Until the answer arrives, a crumb, the current one included, shows a neutral placeholder, never its URL name. A `none` link shows the restricted label, since hidden and absent read the same (D-013). A network failure retries; only a final answer restricts a crumb.

**Consequences:** No crumb shows a name the caller may not see. A page view costs up to two extra small requests. Very long trails lose links on their oldest crumbs.

**Alternatives:** Trust names held by the page and let the target say "not in scope" (R31); rejected, since the trail then shows names it never checked.

## D-042 — Side column from 1600 px on detail pages (2026-11-02, phase 3)
**Status:** accepted 2026-11-02 (user, Codex 3.1 review #5); replaces ruling R30

**Context:** D-035 asks for two columns on detail pages at wide widths. Under R30, core pages stayed one column, because only contributed sections went to the side.

**Decision:** From 1600 px, conditions and related objects (Gateway conditions, a ListenerSet's parent and conditions, a route's ancestry and parent conditions) sit in a side column beside the structure. Below 1600 px they sit at the top of the main column. The page switches what it renders at the breakpoint, not the CSS order, so tab order follows what is visible. The first render reads the media query, and the skeleton reserves the same split (design §17.6).

**Consequences:** Wide screens show conditions and related objects beside the structure. The browser tests check the column split at 720, 1280, 1600 and 3008 px.

**Alternatives:** CSS `order` or grid placement; rejected, since tab order would then differ from the visual order.

## D-043 — Median-of-five OS-memory gate at a measured value; opt-in chart memory limit (2026-11-03, phase 3)
**Status:** accepted 2026-11-03 (user, Task 46 interim measurement); amends D-022's and design §16.3's 256 MiB OS-memory gate; D-044 makes the 288 MiB gate a reference-machine budget, reported in CI

**Context:**
- The 3.2 measurement world broke the OS-memory gate (≤ 256 MiB). Memory from the OS follows the GC goal: a GC during a maturation compute marks about 115 MB live, so the goal reaches about 230 MB.
- One run per world is noisy: runs on the same code differed by up to 45 MiB.
- A 224 MiB default soft limit passed the stream gate, but thrashed the dense Extreme world (100 × 1000, default edge cap): warm recompute 110 → 312 ms, GC cycles 12 → 395, GC CPU 0.6 → 20.9 s. 90 % of the 512Mi limit (460 MiB) matched no limit. A fixed default would also stop a raised `limits.memory` from raising the target.
- Retained heap broke by 0.5 MiB. The world's routes carried a Service backendRef per referenced Service, seeded for 3.4, which no 3.2 check reads; they cost 1.6 MB.

**Decision:**
1. No default soft limit beyond D-025: the binary sets 90 % of the pod's memory limit, `GOMEMLIMIT` wins, and no pod limit sets none. The chart's `memoryLimit` is opt-in and renders `GOMEMLIMIT`; empty renders nothing.
2. The stream OS-memory gate reads the median of five runs per world, like the heap and dense gates, and is 288 MiB: the worst median of the spec-edit and annotation streams plus about 10 %, rounded up to 8 MiB (256.1 MiB, spec-edit in the measurement world). CPU stays gated in every run.
3. The Service backendRefs leave the 3.2 measurement world. 3.4 seeds them again with the Services and EndpointSlices.

**Consequences:** The gate keeps OS memory inside the 512Mi pod limit with headroom, but no longer at half of it. A stream test takes five times as long.

**Alternatives:** A 224 MiB default soft limit (rejected: the dense thrash above); a lower GOGC (rejected: it costs CPU at every heap size); cutting per-recompute garbage, mostly Phase 2 views and the explorer index (deferred: a larger refactor).

## D-044 — Bench gates split by what they measure (2026-11-04, phase 3)
**Status:** accepted 2026-11-04 (user); amends D-039 and D-043

**Context:** GitHub-hosted runners are shared VMs with variable CPU. On identical code, 3.1's warm recompute ranged 102.9–151.3 ms on CI. The 3.2 memoized analyzer stage with a new scrape each run is 1.14 ms locally and 2.31 ms on CI run 41718646271, against a 2 ms gate. D-039 already moved dense memory to deterministic measures for the same reason.

**Decision:** Three classes of gate.
1. **Deterministic**, gated everywhere, CI included: retained heap (over the 2.1 and 3.1 baselines), dense retained heap and cold and warm allocation (D-039), recompute counts (idle 10 min, burst, stream rate), the matcher page allocation, and the analyzer stage's allocations per run. The stage budgets are the 3.2 measurement plus about 10 %, the same on darwin/arm64 and amd64:

   | World / §16.3-scope mode | Measured | Budget |
   |---|---|---|
   | Large, warm | 173,864 B, 642 allocs | 192,000 B, 710 |
   | Large, memoized | 28,904 B, 491 | 32,000 B, 540 |
   | Large, memoized, new scrape each run | 31,480 B, 503 | 35,000 B, 555 |
   | Measurement world, warm | 5,061,760 B, 18,837 | 5,570,000 B, 20,700 |
   | Measurement world, memoized | 80,024 B, 1,471 | 88,000 B, 1,620 |
   | Measurement world, memoized, new scrape each run | 933,136 B, 5,335 | 1,027,000 B, 5,870 |

2. **Timing regression**, gated in CI: base and head run in the same job, interleaved, five runs each (`make bench-ab`, `internal/benchab`). The gate fails when head's median ns/op is more than 15 % above base's. It covers warm recompute (Large, contradicting, unchanged views, measurement world), cold recompute, the confirm tick at Large and the analyzer stage's three §16.3-scope modes. A benchmark base lacks is reported "new", not gated. The base is the PR's base commit, or the `base` input of a manual run (default `main`). Stream CPU stays reported in CI: five 60 s runs per world and variant take about 20 min a side.
3. **Reference**, absolute time budgets: warm ≤ 150 ms, cold ≤ 1 s, analyzer ≤ 20 / 2 ms, confirm tick ≤ 5 ms, burst p95 ≤ 1.2 s, endpoints p95 < 50 / p99 < 100 / 20 clients p95 < 100 ms, stream CPU ≤ 15 / 25 %, OS memory median ≤ 288 MiB. They gate on the reference machine, an Apple M5 Max at the default GOMAXPROCS (all 18 CPUs), in `make bench`. `KGWUI_BENCH_TIMING=report`, which the workflow sets, logs a miss instead of failing; unset or `reference` gates.

**Consequences:** CI fails on what changes deterministically or on a measured slowdown against the base on the same VM, not on runner speed. The §16.3 time budgets hold only as measured on the reference machine; each sub-phase's local `make bench` record carries them. The workflow runs about twice the engine benchmarks. A PR from a long-lived phase branch compares against `main`, so its A/B reports the whole phase's change.

**Alternatives:** Raise the CI time budgets (rejected: runner speed varies more than the headroom); retry flaky timing gates (rejected: it hides real regressions).

## D-045 — Install page reserves Needs attention from the summary; fallback fonts after the font cap (2026-11-04, phase 3)
**Status:** accepted 2026-11-04 (user, Codex 3.2 review #5 and #6)

**Context:**
- The install page skeleton reserved no Needs attention block, so an unhealthy install pushed Processes and the inventory down when diagnostics arrived (§17.4). A fixed reservation would show an empty box on healthy installs (§6), and the SPA derives no state (ruling R62).
- The first render waits up to 3 s for the bundled fonts. They load with `font-display: swap`, so a font that arrived after the cap still swapped in and could rewrap text.

**Decision:**
1. `InstallSummary` gains `groupRows`: the number of groups `…/diagnostics` lists for the same caller (at most 10). A group with a hidden cause counts, as its restricted row shows.
2. When the summary arrives before diagnostics, the skeleton reserves the loaded block: the heading, `groupRows` rows at the collapsed row height and the "Show all" footer. `groupRows: 0` reserves nothing. Below 720 px a collapsed row is 88 px, so both layouts keep a fixed height.
3. The 3 s font cap stays. When it fires, `renderWhenFontsReady` sets `font-fallback` on the root element, and the theme drops the leading web font from its UI and mono stacks for the session.

**Consequences:** Loading to loaded shifts nothing when the summary is cached, as it is once the header has loaded. A first visit with a slow font request stays on the fallback fonts until reload. A theme's font stacks must lead with their web font.

**Alternatives:** Reserve one row for every install (rejected: healthy installs shift, and others still move); derive the rows from the summary's finding counts (rejected: R62, and groups ≤ findings); amend §17.4 to exempt the loading swap; `font-display: optional` (rejected: a cold load may use the fallback even when the font is fast); no font cap (rejected: a hung request blocks the page).

## D-046 — The 3.2 watches' retained state is its own heap part (2026-11-04, phase 3)
**Status:** accepted 2026-11-04 (user, Codex 3.2 review #7; ruling R75); adds to design §16.3's retained-heap gate

**Context:** The retained-heap gate stops the measurement world's live cache before it measures, so the snapshot's copies count but the proxy Pod, Event and CRD informer stores, the Pod UID index and the Event delta histories do not. Keeping the whole cache would also count the Phase 2 stores and the fake clients' trackers, which no baseline counted.

**Decision:**
1. Each heap child builds a fresh measurement world for its tier and measures the HeapAlloc freed by stopping only the proxy Pod, Event and CRD watches. They run under their own context in `cache.Start`; a `bench`-tagged hook stops them and drops their state.
2. The part is gated on its median of five, deterministic class (D-044): ≤ 1,600,000 B in every world, the measurement world's median plus about 10 %. Measured on darwin/arm64:

   | World | Median | Min–max |
   |---|---|---|
   | large | 1,392,888 B | 1,392,840–1,393,000 |
   | large-contradicting | 1,392,984 B | 1,392,872–1,393,000 |
   | large-contradicting-worst (measurement) | 1,450,216 B | 1,450,136–1,450,344 |

3. The retained-heap gates (≤ 32 MiB over 2.1, ≤ +24 MiB over 3.1) and their baselines are unchanged.

**Consequences:** Growth in the new watches' state fails the heap test on its own, even while the main gate has headroom. The worst world's histories cost about 57 KB. Each heap child builds one more world.

**Alternatives:** Re-baseline the whole retained heap with the live cache kept (rejected: it counts Phase 2 stores and fake trackers); bound the stores by their caps and log them (rejected: R75 asks for a measured gate).

## D-047 — The spec-edit stream gates edit-driven recomputes; grace deadlines are logged (2026-11-04, phase 3)
**Status:** accepted 2026-11-04 (user, Codex 3.2 review #4); amends D-044's "stream rate" for the spec-edit variant

**Context:** The spec-edit stream totals 1.25–1.38 recomputes/s over 10 min, against ≤ 1/s. Each edit leaves the route's status stale, so KGWUI-003 turns from info to warning at first-seen + 60 s (`health.Grace`). D-019 runs that grace deadline without debounce. A deadline run stamps the edits since the last run, so it schedules another run 60 s later. In a 150 s run, all 47 deadline runs raised KGWUI-003 warnings, so these runs are needed.

**Decision:**
1. The stream counts each run by cause in the harness: deadline when the last published `Model.Next` is due at its start, safety 30 s after the last publication, edit-driven otherwise. The engine records no cause.
2. Edit-driven runs are gated ≤ 1/s in the spec-edit stream, 60 s and 10 min, deterministic (D-044). This uses its own flag. Deadline and total rates are logged only. KGWUI-012 assertions stay off for spec-edit.
3. The annotation stream keeps its ≤ 1/s gate on the total.

Measured on the reference machine, 5 runs per world:

| Run | Edit-driven | Deadline | Total |
|---|---|---|---|
| 60 s (`make bench`) | 0.93–0.95/s | 0 | 0.93–0.95/s |
| 10 min (`make bench-specedit`) | 0.51–0.60/s | 0.70–0.81/s | 1.25–1.38/s |

**Consequences:** The 60 s gate has 5–7 % headroom. This is structural: under a steady stream, the debounce runs once per `MaxDelay` (1 s) plus the wait for the next edit. Any change to the debounce or the edit cadence moves that number. Over 10 min, deadline runs absorb pending bursts, so the edit-driven rate falls. Grace deadlines are not bounded by a gate.

**Alternatives:** Gate the 10 min total at a measured value (rejected by the user); let a grace deadline wait for a pending burst (rejected: it amends D-019, and a warning could appear up to 1 s late); have a fake controller catch status up (rejected: it changes what the variant measures).

## D-048 — Proxy stats evidence carries flags and names, not counts (2026-11-04, phase 3)
**Status:** accepted by the user on 2026-11-04, from rulings made during 3.2 execution (rulings R48, R49, R52, R53, R55); recorded at the 3.2 close. Amends design §8.8 and §13.3

**Context:**
- §13.3 gave KGWUI-001 a per-Pod `rejectsSinceLastScrape` count. While a proxy rejects, its `update_rejected` counter grows by hundreds a minute, because the controller pushes again and again.
- A published count changes the collector's fingerprint on every scrape. Every dependent check would then rerun on every scrape, against the D-044 recompute-count gates.
- §8.8 pairs `cluster.<name>.update_rejected` with CDS. In Envoy it is the per-cluster EDS subscription counter.
- §8.8 gates 025 and 026 on a Ready proxy. A downstream stats source can report a Pod the process data does not know.
- §13.3 gives 025 and 026 evidence for one Pod, but each is one finding per Gateway.

**Decision:**
1. Per Pod and xDS type, proxy stats publish `rejecting` (the counter grew since the previous scrape) and `rejectingSince`, plus the Envoy names whose counters grew (`envoyResources`, capped, with `envoyResourcesTruncated`). Never a raw count (R49).
2. Names from `cluster.<name>.update_rejected` are listed under `ClusterLoadAssignment`. CDS rejects carry no names (R53).
3. A stats Pod the process data does not know counts as Ready when Envoy reports `server.state` `live`, which is what Envoy's `/ready` checks. Unknown readiness is not Ready (R52).
4. 025 and 026 evidence is `{kind: "proxy-stats", pods: [{pod, connected?, warmingListeners?, warmingClusters?, serverState?}]}`. A missing field was not reported.
5. On `xds-rejects` evidence, `proxies` and `recentlyChanged` are omitted when empty. A self-managed Gateway has no proxies the UI knows (R48, R55).

**Consequences:** The evidence shows "New rejects, started …", never a number. A growing counter no longer changes the fingerprint on every scrape. A Cluster reject shows `rejecting` on the Cluster type only.

**Alternatives:** The per-Pod count of §13.3, which Codex 3.2 review #3 asked for (rejected: R49, the fingerprint churn above).

## D-049 — Probe type from the whole Pod; skew rules for CRDs and ListenerSets (2026-11-04, phase 3)
**Status:** accepted by the user on 2026-11-04, from rulings made during 3.2 execution (rulings R41, R45); recorded at the 3.2 close. Amends design §9.2 and §9.4

**Context:**
- §9.2 names a probe type when "the container" defines one. The cache keeps no Event `fieldPath`, so the UI cannot tell which container's probe failed.
- §9.4 says a standard-channel Gateway CRD decides the ListenerSet hint. Gateway API v1.5 and later standard CRDs define `allowedListeners`, so the channel alone is not enough.
- §7.1 suppresses all of 022 during a controller rollout; §9.4 states it for proxies only.

**Decision:**
1. The probe type is the one type the Pod's containers define together, else "a probe" (R41).
2. The ListenerSet hint decides from channel and bundle version. Standard before v1.5 and experimental before v1.3 lack `allowedListeners`; a CRD that defines it drops the hint (R45).
3. Every 022 finding, the CRD ones included, is suppressed during a controller rollout and for 10 min after (R45, §7.1).

**Consequences:** A Pod with a sidecar that has its own probe reads "a probe". A CRD skew warning waits for the controller rollout to settle.

**Alternatives:** n/a.

## D-050 — Diagnostics are built per request; summary shapes (2026-11-04, phase 3)
**Status:** accepted by the user on 2026-11-04, from rulings made during 3.2 execution (Task 45 and 49 reviews, ruling R62); recorded at the 3.2 close. Amends design §6, §13.1, §13.3 and §20

**Context:**
- §20 precomputes the diagnostics summary per Model. Retained heap had about 4 MiB headroom at the 3.2 start (3.1 record), and 3.2 watches add to it.
- §13.3 names `ProcessSummary` and `ProxySummary` but gives no fields. The SPA must not derive health (R62).
- §6 shows the controller's restarts in 15 min. The restart check keeps its window per Pod but names one Pod per subject, so a sum over Pods undercounts.

**Decision:**
1. `GET …/diagnostics` is built per request from the published Model and the caller's view. Nothing per caller is retained.
2. `ProcessSummary` is `{state, observed, ready?, desired?, version?, restricted?}`. `state` is the worst controller finding, 005 included; unknown when not observed and none fired (R62).
3. `ProxySummary` is `{state, gateways, ready, rejecting, skew, restarting, notObserved, selfManaged}`, over visible Gateways. `selfManaged` counts Gateways with a KGWUI-010; they are also in `notObserved`. `state` is the worst known Gateway health in the row-state order; a healthy Gateway with unobserved proxies counts as unknown.
4. `ProcessSummary` has no `restartsRecent`. A recent restart shows as a 019 group and on the Processes page, where `ProcessDTO.restartsRecent` is the named Pod's count.
5. `dataPlane` is `{gateways, rejecting, unavailable?}`. `rejecting` counts Gateways with a 001 over every finding (§14 rule 18). `gateways` counts visible Gateways plus hidden ones a restricted 001 already names, so `rejecting` never exceeds it and no hidden count leaks. `withheld` waits for 024 (3.4).
6. `DataPlaneDTO` on the Gateway page adds `rejecting`, `unavailable` (the xDS rejects check is not OK, so `rejecting: false` means unknown), `evidenceRestricted` and `proxyStats {available, unavailable?, reason?}` per Gateway. `snapshot` gains `by: "controller"`.
7. `GroupRow` adds `code`, the top member's code, which restricted rows show. `Verdict` adds `counts` per severity. `ProcessSetDTO` adds `restricted`.
8. `OverviewGatewayRow` gains `dataPlane`: `ok`, `rejects` or `unknown`, computed on the server.

**Consequences:** The worst-case diagnostics request takes p95 0.86 ms sequential and 4.85 ms with 20 clients (restricted, measurement world; `bench/3.2.txt`). The controller line shows no restart count until the restart check exposes every Pod's window.

**Alternatives:** Precompute per Model, as §20 planned (not taken: retained heap headroom).

## D-051 — Next-step commands from a Go seam; the evidence view owns finding renderers (2026-11-04, phase 3)
**Status:** accepted by the user on 2026-11-04, from rulings made during 3.2 execution (rulings R39, R64); recorded at the 3.2 close. Amends design §8.5 and §17.2

**Context:**
- §8.5 takes commands from the SPA `Vocabulary`. Next steps are built on the server, per caller, so that rule 15 hides commands that name hidden objects.
- The install page no longer lists single findings, so finding renderers and actions lost their place there. Two components rendering the same renderer gave it two owners.

**Decision:**
1. Commands come from `diagnose.Commands`, default `diagnose.Kubectl`. A downstream replaces them with `extension.WithCommands`, for a platform without kubectl (R39).
2. `EvidenceView` is the only owner of `findingRenderers`. It renders the code's renderer for an evidence kind the shell does not know, or for a finding with no evidence; a restricted finding renders none (R64).
3. `findingActions` render on the finding page. `FindingRow` still renders both.

**Consequences:** A downstream that changes commands ships Go, not only an SPA build. The README upgrade notes say where renderers and actions moved.

**Alternatives:** n/a.

## D-052 — A memo with a wake time reuses only while scrape times hold (2026-11-04, phase 3)
**Status:** accepted by the user on 2026-11-04, from rulings made during 3.2 execution (Task 52, rulings R69 and R70); recorded at the 3.2 close. Amends design §16.2

**Context:**
- A memo hit returned the wake time of the run that stored it. The xDS rejects check wakes at `Metrics.CollectedAt` + max age, which the input print leaves out. Idle scrapes then kept an old wake and forced a recompute every 45 s: 29 idle recomputes in 10 min against 20.
- Fixing that reruns xDS rejects after every scrape. Its fresh findings slice then made health re-merge the report and the engine rebuild the diagnosis: the memoized analyzer stage took 3.11 ms against 2 ms (R70).

**Decision:**
1. A memo whose result set a wake time is reused only while the times of the metrics and the declared collector values are unchanged (`timesPrint`).
2. A rerun whose findings equal the memo's returns the memo's slice. The merged report and the diagnosis are reused when every check's findings slice is the same.
3. The diagnosis is built only from the inputs its memo key covers: findings, the install, Owned, the views of Owned's objects and the group ids. Next steps read the snapshot per request.

**Consequences:** Idle 10 min is back to 20 recomputes. The memoized stage with a new scrape each run is 1.14 ms on the reference machine (measurement world).

**Alternatives:** Drop the xDS rejects wake time (rejected: the declared-input guard needs it).

## D-053 — An exported config helper and a static metrics source for one-shot callers (2026-11-04, phase 3)
**Status:** accepted by the user on 2026-11-04, for program edge E8 ([#13](https://github.com/DuncanDoyle/kgateway-ui/issues/13)); planned as Task 71a in sub-phase 3.3. Adds to the plan; no design section changes

**Context:**
- kgwctl's `check` runs `engine.New(cfg).Compute()` once over a settled cache, with controller metrics from one `Collect` call (program edge E8).
- `cache.Config` and `engine.Config` are built in `pkg/app/app.go`. `pkg/app` is the UI's wiring, not a library, so a second caller copies the scope, detector, selector and verifier setup and drifts from it.
- `ctrlmetrics.Source` is exported, so a caller can wrap a `Collect` result itself, but its staleness handling can then differ from the UI's.
- #13 asks whether the helper should take the time-based checks into account (restart hold, grace periods, `Report.Next`).

**Decision:**
1. A new package under `pkg/` (`pkg/setup`) builds `cache.Config` and `engine.Config` from the Kubernetes clients, the options and an `*extension.Registry`, the way `pkg/app` does. `pkg/app` builds its own config through it, so the two cannot drift. `pkg/app` keeps its exported names.
2. `ctrlmetrics.Static` is an optional `ctrlmetrics.Source` over one `Collect` result per install. Staleness is the engine's, through `MetricsMaxAge`, the same as in the UI.
3. Time-based waiting stays with the caller. Neither the helper nor the static source waits. A single pass reads the restart hold, grace periods, scope-verifier persistence and metric staleness as pending, and `Report.Next` says when to compute again. The Go doc says so. This answers #13's open question.
4. This is an addition to the versioned `pkg/` API (D-003): new names only, no existing signature changes.

**Consequences:** kgwctl drops its copy of the wiring. `pkg/setup/setup.go` gets an import-boundary allowlist entry (D-016), since it names the client-go interfaces. Task 71a touches 6 files (⚠ guardrail, approved here). Its one-shot test also serves as the E3 acceptance test: an external module runs the analyzer over a cache snapshot.

**Alternatives:** A helper that waits for the time-based checks (rejected: a CLI picks its own timeout and output, and a library that sleeps hides latency). Leave the wiring to each caller (rejected: drift).

## D-054 — Retained heap over 2.1 raised to 40 MiB (2026-11-05, phase 3)
**Status:** accepted by the user on 2026-11-05 (sub-phase 3.3, Task 71). Changes design §16.3's retained-heap gate

**Context:**
- The gate holds the median retained heap at Large to ≤ 32 MiB above the 2.1 baseline. The 32 MiB is our own number (D-022); every sub-phase adds findings and state to it.
- 3.3 measures +34.8 MiB (3.2: +30.8). The growth is the 3.3 checks' findings and state, plus about 1 MiB of derived log events; no regression was found.
- The gates that guard the pod limit pass: OS memory during the stream 210.2 MiB (≤ 288 MiB, D-043; pod limit 512 Mi), and +10.4 MiB above the 3.1 baseline (≤ +24 MiB).

**Decision:** The retained-heap gate over the 2.1 baseline is ≤ 40 MiB. The ≤ +24 MiB gate over the 3.1 baseline and every other gate are unchanged.

**Consequences:** 5.2 MiB of headroom for 3.4. `TestBudgetHeap` gates 40 MiB.

**Alternatives:** Cut retained state to fit 32 MiB (not taken: about 0.2 MiB of savings found; the other gates already bound the pod's memory).

## D-055 — Sub-phase 3.3 as built: deviations from the design (2026-11-05, phase 3)
**Status:** accepted by the user on 2026-11-05; rulings R79, R88, R94, R95, R101, R102, R105 and R108 and the 3.3 task reviews. Amends design §5.2, §5.3, §7.5, §7.7, §8.9, §13.3, §17.2, §17.4 and the 3.3 row of §23

**Context:**
- 3.3 shipped with the choices below, made while building it. Each is verified against the code.

**Decision:**
1. §7.7, R88: `Finding.Fix` is dropped. `diagnose.Fix(f)` builds the suggested fix per request from the finding's evidence alone.
2. §5.3, Task 64: a group's class is its lowest-numbered member class, so its rank follows its most severe member.
3. §5.2, Task 64: the "Not permitted" group key is (from namespace, to namespace, to group and kind).
4. §7.5, R94, R95: rule names are "listener port and hostname" and "listener port and protocol". The condition's reason picks the other side, from listeners kgateway kept only. Other reasons list none.
5. §8.9, R101: the previous-container read asks for the last 200 lines with a 4 MiB client cap and sends no byte limit, which would cut the end of the tail.
6. §8.9, Task 68: KGWUI-001's `since` survives a UI restart only within the 15-minute log backfill.
7. §8.9, Task 72: Envoy never creates a rejected cluster or listener, so CDS and LDS reject names never appear in proxy stats. On real clusters those rejects keep only the error class. Unit tests cover the name-keeping path.
8. §13.3, R108: `GroupRow` gains `grant`, the shape of a "Not permitted" group, which has no cause object.
9. §17.2, Task 69: the web component is `SuggestedFixView`. The type `SuggestedFix` keeps its name.
10. §8.9, Tasks 65 and 66: the log parser types (`LogParser`, `LogWindow`, `DeployerLogClass`) live in `pkg/computed`.
11. §8.9, R105: "withheld" evidence expires 15 minutes after the last qualifying line.
12. §17.4, Task 69: the grouped findings view drops the flat view's filters, and browser Back does not restore them.
13. §23 (3.3 row), R79: `analyze -f` over files is not in 3.3. 3.3 delivers the analyzer over a cache snapshot, proven by the one-shot test (D-053, program edge E3).
14. §8.9, R102: the newest panic keeps a reserved slot in the 1,000-event cap. When that panic is the oldest event, the next oldest is dropped instead, so newer events never evict it.

**Consequences:** The design states the as-built behaviour. Offline snapshot semantics for `analyze -f` (served kinds, discovery, access, install) need a design before they are built. Changing the previous-container read is one constant.

**Alternatives:** n/a.

## D-056 — Two kgwctl E2 requests join sub-phase 3.4 (2026-11-06, phase 3)
**Status:** accepted 2026-11-06 (user)

**Context:** kgwctl filed four non-blocking E2 requests after `v0.3.0`: three missing kinds (#17), a list-only snapshot (#18), namespace-scoped listing (#19) and a way to wait for the cache's goroutines (#20).

**Decision:** #17 and #20 ship in 3.4 as Tasks 78a and 78b. DirectResponse, GatewayExtension and ReferenceGrant get descriptors, appended after the v1 kinds; ReferenceGrants are listed and shown, never evaluated. `pkg/cache` gains a call that returns once every goroutine `Start` launched has exited. #18 and #19 go to Phase 4 planning, because they change how the cache handles access and scope.

**Consequences:** Two more watches' worth of RBAC and memory in 3.4, measured in Task 81. A minor tag after 3.4 carries the new exported API.

**Alternatives:** None of the four in 3.4; all four in 3.4 (a design change to the cache's access model).

## D-057 — Retained heap over 2.1 raised to 48 MiB; Service and EndpointSlice facts shrunk (2026-11-06, phase 3)
**Status:** accepted 2026-11-06 (user); budget raised to 64 MiB by D-100 (2026-11-15)

**Context:** The 3.4 bench (`bench/3.4.txt`) measures +41.9 MiB retained heap over 2.1 in the measurement world, against the 40 MiB gate (D-054). Real data grew 4.4 MB (EndpointSlice facts, the snapshot's fact slices and the routes' Service backendRefs). Freed informer stores leave 6–14 MB of fragmentation that varies between runs. The Service and EndpointSlice watches hold about 960 B per object, not the design's 200 B (design §11).

**Decision:** First shrink the facts toward the design's 200 B per object: EndpointSlice ready counts as a slice indexed like the ports, not a map. Then raise the retained-heap gate to 48 MiB over 2.1. The ≤ +24 MiB over 3.1 gate is unchanged.

**Consequences:** `TestBudgetHeap` gates at 48 MiB. The 3.4 bench is re-run after the shrink. OS memory (275.5 of 288 MiB) is also tight and benefits from the shrink.

**Alternatives:** Shrink only and keep 40 MiB; raise the gate without shrinking.

## D-058 — Sub-phase 3.4 as built: deviations from the design (2026-11-06, phase 3)
**Status:** confirmed by the user (2026-11-06/07); items 7, 10 and 11 revised

**Context:** 3.4 (brief `phases/phase-3/phase-3.4-brief.md`) shipped with these differences from design and plan. Each was ruled during the work (ledger rulings in brackets).

**Decision:**
1. KGWUI-023 has no proxy membership evidence (plan Task 76) [R118]. It needs a forward Service-port-to-Envoy-cluster mapping, which mirrors controller naming. It comes back once a verified, port-aware reverse mapping exists (xdsview `origin`, UI Phase 9).
2. KGWUI-024's warning is tested on a real 2.5.0 capture: a `flip_release` before/after pair from kind with `REFERENCED` xDS scoping, a 20 ms publish budget and a CPU-capped controller (`pkg/ctrlmetrics/testdata/v2.5.0-released-a/-b.txt`). Its error (`warm_withheld`) is tested only on a fixture synthesised in the GA format [R130]. On kind a referenced cluster is missing from CDS for tens of milliseconds at most, so the gauge never outlasts a scrape. The 2.5 e2e row checks that 024 is available with no finding; the release trigger needs settings that would change the whole row, so it is not an e2e case (plan Task 86).
3. 024's availability marker is any series of a 2.5 per-client family or of `kgateway_build_info`, not the withheld and bounded families themselves: a healthy 2.5 controller exports none of those (§8.6). Each signal has its own evidence.
4. `kgateway_build_info`'s `version`, when it parses as a version, is the controller version for the install header, 022 and rule-set selection. A value that does not parse ("undefined") is ignored. Replicas that disagree keep the last agreed version [R132–R134].
5. ReferenceGrant read access returns to the ClusterRole, reversing D-017 item 5 for that kind (D-056). The CRD read stays off.
6. DirectResponse, GatewayExtension and ReferenceGrant are list-only: listed and shown, never judged, and outside `cluster access`, `Synced` and `Settled` [R124, R125]. kgateway writes status on an attached DirectResponse; judging it belongs to Phase 5 (Policies).
7. On 2.5, a `targetSelector` that matches nothing shows 003, not 016 (§7.6). kgateway calls an empty selector valid and never judges selectors. Revised (user, 2026-11-07): 003's "no status from the controller" misreads a processed policy, so 3.5 brings back the computed 016 for this one case on 2.5, labelled UI-computed (queue S7). Exit: kgateway#14998 asks the controller to report it; the UI reads that status once it ships.
8. 023 evidence counts the larger address family of a dual-stack Service, and a port number on both TCP and UDP matches the TCP port.
9. New exported API: `computed.TargetStatusReporter` and `Selection.TargetStatusReporter()` (user, 2026-11-06). A rule set that wraps `kgw25` must forward it.
10. On 2.5, KGWUI-018 has no status-sync count: the controller no longer exports `status_syncs_total` (kgateway #14519). 018 already treats the family as absent. Revised (user, 2026-11-07): the status-sync count goes from the UI on every version; it is not useful (queue S8).
11. A controller whose version cannot be read, from the tag or from build_info, still selects the 2.4 rule set, as before 3.4. Revised (user, 2026-11-07): it selects the 2.5 rule set, the version the UI is positioned on (queue S9). Cost: an older controller whose version cannot be read gets no computed 016, since 2.5 relies on the controller's `TargetNotFound`.

**Consequences:** design §7.6, §8.6 and plan Task 76 state the as-built behaviour. Items 1 and 6 are carried to the phase review.

**Alternatives:** n/a.

## D-059 — Group IDs may hash values the resource's own status serves (2026-11-07, phase 3)
**Status:** accepted (user, 2026-11-07)

**Context:** The phase review (`phases/phase-3/reviews/phase-codex.md` #1) found that KGWUI-015's group ID hashes the replacing policy's name, which §14 rule 11 does not allow for a viewer who may not see that policy. The route's own status message already names the policy, and Phase 2 rule 8 serves that status to the same viewer.

**Decision:** amend §14 rule 11: a `group` may also hash a value the grouped resource's own status already serves to the caller. No code change.

**Consequences:** queue S6 closes without code. Rule 11 now depends on Phase 2 rule 8: if route status stops reaching restricted viewers, 015's group ID must change with it.

**Alternatives:** ordinal grouping: rejected, since a per-route ordinal cannot group routes across the policy, and a cross-route ordinal encodes the policy anyway.

## D-060 — Sub-phase 3.5 as built (2026-11-07, phase 3)
**Status:** confirmed by the user (2026-11-07); the rulings were made while the user was away

**Context:** Stabilization 3.5 (brief `phases/phase-3/phase-3.5-brief.md`) closes phase-review findings #2–#6 and D-058 items 7, 10 and 11. These choices were not fixed by the review or the decisions.

**Decision:**
1. S3: `withheld` (diagnostics), the overview row's `dataPlane: "withheld"` and the Gateway page's `dataPlane.configWithheld` (headline "Config withheld") count a KGWUI-024 **error** only. Its warning (config released early) still updates proxies, so the Data plane cell keeps ✓ or Rejects; the warning shows in the Gateway's state. 001 wins over 024 in the cell.
2. S2: `kinds.Change` splits list-only kinds into their own fields; the served kinds check stays OK with a note "Kinds the UI only lists changed (…); restart the UI to list them".
3. S7: `kgw25` gets a `PolicyTargeter` that judges selectors only (as kgw24's selector rule) and leaves every named targetRef unknown.
4. S8: the status-sync count leaves the exported `pkg/ctrlmetrics` API too, not only the UI; no consumer used it (kgwctl checked).
5. S5: no gated budget; the recorded benchmark (`BenchmarkEndpointsFanIn`) shows 251 → 44 ms at 10,000 routes on one Service port.

**Consequences:** README upgrade notes list the API changes. Design §7.6, §10, §13 and §10.2 state the as-built behaviour.

**Alternatives:** n/a.


## D-061 — Two new phases: the Snellius rebrand and a generic Gateway API core (2026-11-07, roadmap)
**Status:** accepted (user, 2026-11-07)

**Context:** Phase 3 is complete. About 60% of the code is already generic Gateway API. The Policies phase will add kgateway policy semantics, which makes a later split more expensive. The product also needs a name of its own that is not the name of one implementation.

**Decision:**
1. **New Phase 4 — Snellius rebrand.** The UI product is renamed Snellius, tagline "See the whole picture.", descriptor "Kubernetes Gateway Management & Observability". Scope is the UI identity plus the artifacts: GitHub repo, Go module path, container image, Helm chart and binary names.
   - kgateway stays the name of the observed implementation in all content about it.
   - Finding codes keep the `KGWUI-` prefix, so the API does not break.
   - This supersedes one bullet of D-008: "The default theme carries the kgateway identity" becomes "The default theme carries the Snellius identity". The rest of D-008 stands: all identity flows from theme tokens, and downstreams override them. The roadmap's UX requirement 3 ("kgateway identity") changes the same way.
2. **New Phase 5 — Generic Gateway API core.** The base becomes implementation-independent Kubernetes Gateway API. kgateway is plugin #1, on the same extension seam later editions use. No multi-implementation support is claimed. A core-only build is checked in a private compatibility CI, outside this repo, as proof the seam holds (wording amended 2026-11-08). Rough sub-phases:
   - G1: a neutral install and detector, and a default scope.
   - G2: controller metrics behind the collector seam; kgateway-only checks move into a kgateway pack.
   - G3: dedupe the kgw23, kgw24 and kgw25 rule sets; extract a generic view A; delegation becomes optional.
   - G4: a kgateway pack for checks, kinds and condition types.
   - G5: web vocabulary and the delegation tab as contributions.
   - G6: the private compatibility check of a core-only build.
3. **Renumbering.** The old Phases 4–11 become 6–13. Closed records (Phase 1–3 designs, plans, complete files, reviews, and D-001 … D-060) keep the old numbers. Read them with this map:

| Old | New | Phase |
|---|---|---|
| 4 | 6 | Traffic Flow & Backends |
| 5 | 7 | Policies & Filters |
| 6 | 8 | Search & Route Tester |
| 7 | 9 | Security Posture |
| 8 | 10 | Metrics & Insights |
| 9 | 11 | Runtime Filter Chain |
| 10 | 12 | App-Team Views |
| 11 | 13 | AI-Assisted Diagnosis |

**Alternatives:**
- Keep the kgateway-only base and split later: rejected, since the Policies phase would add kgateway semantics to the core first.
- Rename the finding codes: rejected, since `KGWUI-` codes are API v1.

**Consequences:**
- The refactor costs no measurable performance if hooks run per install or per stage, not per object.
- Memory is the tight budget (+39.3 of 48 MiB retained heap, D-057), so the core must own the shared cache.
- `roadmap.md` and `phase-status.md` use the new numbers.

## D-062 — Snellius identity supersedes the kgateway default identity (2026-11-07, phase 4)
**Status:** accepted (user pre-approval, 2026-11-07)

**Context:** D-008 gave the default theme the kgateway identity, so the header presented the UI as the gateway it observes. D-061 renames the product to Snellius.

**Decision:** The default theme and brand carry the Snellius identity. D-008's mechanism is unchanged: a downstream build supplies its own brand and tokens. The kgateway icon stays vendored with its attribution for factual use.

**Alternatives:**
- Keep the kgateway identity as the default: rejected, since the product is not the gateway.

**Consequences:**
- `brand.productName` and the default brand read `snellius`.
- Nothing in the UI uses the kgateway icon after Phase 4; the file stays for factual use.

## D-063 — Phase 4 gains user-testing follow-ups (2026-11-07, phase 4)
**Status:** accepted (user, 2026-11-07)

**Context:** The user tried Snellius on minikube with kgateway 2.5.0 and asked for three changes.

**Decision:** sub-phase 4.2 (planned) adds:
1. The stale banner waits for the first poll after a hidden tab is shown again.
2. A tooltip on a row's Error or Warning in the Gateways, Routes and ListenerSets lists and the overview, showing the deciding finding's code and message and how many more there are. Row DTOs gain a small optional reason; no extra request on hover. Detail and evidence never appear.
3. An About page: product name, descriptor, tagline, UI version, watched installs, and links.

**Consequences:** the row DTOs grow by an optional field (API v1, additive). Phase 4 design §12.

**Alternatives:** fetch the reason on hover: rejected, it costs a request per hover for data the backend already has.

## D-064 — Read-only means "never changes the cluster"; guarded test requests are allowed (2026-11-08, roadmap)
**Status:** accepted (user, 2026-11-08)

**Context:** The user wants to send a test request to a Gateway from the UI while debugging, without switching tools. D-001 says the UI never mutates cluster state. Sending traffic changes no cluster object, but it is an active action: the request must come from the backend (a browser cannot set `Host` or reach in-cluster addresses), and a request can have side effects in the application behind the route.

**Decision:** D-001 is read as "the UI never changes the cluster". The UI may send test requests through a Gateway, in the Search & Route Tester phase, with these guardrails:
1. Off by default; a chart value turns it on.
2. GET, HEAD and OPTIONS only by default; other methods need a separate chart value, and only once per-user login exists.
3. Targets are limited to listeners of Gateways the UI watches; no arbitrary URLs.
4. No redirects followed; fixed timeouts and response size caps.
5. Every request is audit-logged (who, target, method, path, status).

**Alternatives:** keep the tester prediction-only: rejected by the user, the actual result is what makes it useful. Embed an OSS HTTP client (Hoppscotch, Bruno): rejected, full separate apps for a small form.

**Consequences:** RBAC stays get/list/watch; the new surface is network egress from the UI pod to Gateway addresses. Saved test suites, re-runs and load testing stay out of scope (roadmap, Phase 8).


## D-065 — The core-only proof runs in a private compatibility CI (2026-11-08, phase 5)
**Status:** accepted (user, 2026-11-08)

**Context:** D-061 asked for a CI smoke test of a core-only build, as proof the seam holds. Snellius is a kgateway UI and claims no other implementation (D-061). A public CI job against another implementation would read as a support claim.

**Decision:**
1. The proof runs only in a private compatibility CI, outside this repo. Its workflow checks out Snellius and runs a core-only smoke test on kind. Nothing for it runs in this repo's CI.
2. Public docs name no implementation as a test target.
3. The core must not assume Envoy. A controller with a non-Envoy data plane is in scope of the private check, so proxy stats, xDS rejects and Envoy names belong to the kgateway pack.
4. This repo ships what the private CI needs, with no implementation names: a core-only build and a generic smoke test it can run against any cluster (Phase 5 design §12).

**Alternatives:** a public CI job against another implementation: rejected by the user, since it reads as a support claim.

**Consequences:** Setting up the private repo is a Phase 5 G6 task; creating it needs the user's go. A failure there is reported to this repo's maintainers by hand, not by an automated issue.


## D-066 — Phase 5 as built (2026-11-09, phase 5)
**Status:** accepted; each item came from a cross-model review triage

**Context:** Phase 5 (design `phases/phase-5/design.md`) moved kgateway behind a pack. Three choices differ from the design text or were not fixed by it.

**Decision:**
1. `Impl.Version` keeps its signature; `Impl.Reported(install, snapshot)` reads the reported version, and the engine keeps the last one when a scrape fails (design §4.2, 5.2 review).
2. API v1 `features` on installs and `packs` in `/meta` are always sent, `[]` when empty, so the SPA can tell an older server (field absent) from a current one (5.5 review).
3. The compatibility smoke test reports the last complete pass when its deadline cuts one short (5.6, first private run).

**Alternatives:** n/a.

**Consequences:** Design §4.2 and plan Tasks 6 and 13 state the as-built behaviour. README upgrade notes list the v0.6.0 API changes.


## D-067 — The shared flags are a public package (2026-11-09, between phases 5 and 6)
**Status:** accepted (user, 2026-11-09)

**Context:** D-003 has a downstream build bring its own `main`. The flags both binaries share lived in `internal/cli`, which another module cannot import, so a downstream `main` would have to copy them and drift.

**Decision:** The flags move to `pkg/cli`, unchanged. `cli.Parse` still sets the embedded SPA as `Options.UI`; a build from the module cache embeds only the placeholder, so a downstream build sets `Options.UI` to its own web build.

**Alternatives:** Downstream copies the flags: rejected, every new flag would need a downstream change.

**Consequences:** `pkg/cli` is public API (D-003): new flags are additive, and a removed or renamed flag is a breaking change.

## D-068 — Checks declare their holds (2026-11-10, between phases 5 and 6)
**Status:** accepted (user, 2026-11-10; program edge E9, #33)

**Context:** Several checks wait before they decide. Some report OK while they wait, so "What was checked" shows them green, and the pending ones give no due time. kgwctl's `check --live` and the UI after a restart both need to tell "fine" from "still deciding". `WakeAt` cannot tell them: it also schedules the decay of raised findings and input staleness deadlines.

**Decision:** A check declares a hold explicitly. `CheckResult` gains an optional `hold` with `until`, `count` and `reason`. `ok` and `pending` keep their meaning, and the rollup is unchanged. Holds carry counts only, never object refs. They count toward the report fingerprint. The UI shows a third "deciding" state. The work is sub-phase 5.7, before Phase 6.

**Alternatives:**
- Infer holds from `WakeAt`: rejected, because it would mark checks with live findings as deciding.
- Set `ok: false` during a hold: rejected, because one held object would grey out the whole check.
- Derive times from cluster timestamps: rejected by kgwctl, since deletions, retries and webhooks leave none.

**Consequences:** `hold` is public API from the release that carries it. The per-collector next-run time stays out unless a later edge asks for it.

## D-069 — Proxy endpoint health moves after GA (2026-11-10, phase 6)
**Status:** accepted (user, 2026-11-10; #35)

**Context:** The roadmap asked Phase 6 to work with `Backend` objects and Envoy cluster health alone (D-016). Field reports show the proxy side is where the hardest backend problems sit: stale or diverging endpoints per replica, ejected endpoints, limits nobody set. Showing it needs data Snellius doesn't read today. Per-endpoint data is on the proxy admin port, which kgateway binds to localhost. Per-cluster counters need a cluster-to-backend mapping that D-058 deferred. Phase 6 also carries the topology graph and the backend inventory.

**Decision:** Phase 6 covers backends from Kubernetes and from kgateway `Backend` status. Envoy cluster and endpoint health per proxy, and drift between Kubernetes, the controller and the proxies, move to an opt-in proxy endpoint view after GA (#35). Phase 6 keeps its seams open: runtime identity per install, Gateway and proxy; a cluster-mapping hook that may return several results or "unknown"; endpoints modelled by source with completeness; per-proxy sections in backend detail; scoped, time-limited collectors; backend health that can take a later proxy input.

**Alternatives:** Per-cluster counters from the stats Snellius already reads, in Phase 6: rejected for now, since the mapping to backends is the hard part and it would grow Phase 6.

**Consequences:** A backend without Kubernetes endpoints shows `Backend` status only until #35. The Phase 6 design checks each seam above against #35.

## D-070 — Three views on one path model; path list scope and entry filters (2026-11-10, phase 6)
**Status:** accepted (user, 2026-11-10; Phase 6 design §3, §5)

**Context:** Phase 6 answers "where does this traffic go, and is it getting there?" for three people: an operator at scale, an application owner, and someone giving an overview or demo.

**Decision:** One path model (a row per attachment, rule and backendRef) feeds three views: a path list, a route trace in route detail, and a per-Gateway map. The path list opens on every Gateway of the install, problems first, and narrows by server-side filters. The page it opens from sets the starting filter (`gateway=`, `backend=`, `route=`), and every filter lives in the URL.

**Consequences:** All three views and backend detail agree, since they read one model. One broken shared backend reads as one backend with many routes, not many failures.

**Alternatives:** A whole-cluster graph: rejected (roadmap principle 5). A path list per Gateway only: rejected, because the operator needs every affected Gateway at once.

## D-071 — Topology and health memoised separately; delegation from view C; problems over the whole chain (2026-11-10, phase 6)
**Status:** accepted (user, 2026-11-10; Phase 6 design §4.2, §4.3, §4.5)

**Context:** A path joins view A, decoded rules and delegation. Its health changes with collected values and staleness, not only with the snapshot.

**Decision:** Topology is derived from view A, the Delegator's view C and decoded rules, and memoised per install for one snapshot generation. Health is projected onto it per model publication and not reused past its earliest pending deadline. Delegated rows come from view C, and view C's unknown or truncated states carry over. A row's problem is the most severe existing signal along its whole chain; an unknown never hides an error.

**Consequences:** Neither memo outlives one generation. Phase 6 adds no delegation evaluator and no new check.

**Alternatives:** One memo for topology and health: rejected, because health changes far more often than topology.

## D-072 — All route kinds decode rules; route detail for all four, additive DTO (2026-11-10, phase 6)
**Status:** accepted (user, 2026-11-10; Phase 6 design §4.1, §7.2)

**Context:** GRPCRoute, TCPRoute and TLSRoute keep only `{Ref, Mirror}` today, and route detail serves HTTPRoute only.

**Decision:** The three kinds decode their rules: GRPCRoute matches, and backendRefs with port and weight for all three. Route detail and the route trace serve all four kinds. New DTO fields are optional; HTTPRoute responses keep their shape and meaning, and `MatchDTO.Method` stays HTTP-only.

**Consequences:** More retained decoded rules, counted against D-057. API v1 stays additive.

**Alternatives:** HTTPRoute only in Phase 6: rejected, because paths through the other kinds would show no rule or weight.

## D-073 — Share only where Gateway API defines it; failing share only when attributed (2026-11-10, phase 6)
**Status:** accepted (user, 2026-11-10; Phase 6 design §4.4)

**Context:** Gateway API defines weights as proportional within one rule. Delegation splits and unattributed `ResolvedRefs` failures are controller semantics.

**Decision:** Share is weight over the rule's weight sum, shown as "% of this rule's requests". It is not shown in a rule with a delegation ref. A share shows as failing only when KGWUI-013/014 attributes the failure to that ref; other candidates show "may fail". Mirror rows show their percent.

**Consequences:** No share of Gateway traffic is ever shown. Failure wording follows the protocol and promises no status code.

**Alternatives:** Shares across delegation or of the whole Gateway: rejected, as they re-derive translation (principle 4).

## D-074 — Backend detail reads EndpointSlices through a bounded, neutral scoped reader (2026-11-10, phase 6)
**Status:** accepted (user, 2026-11-10; Phase 6 design §9.3)

**Context:** The cached Service and EndpointSlice facts strip addresses and serving state (D-057), and backend detail needs them per endpoint.

**Decision:** A `ScopedReader` interface in the core, implemented by the Kubernetes provider, reads one Service's EndpointSlices on request: a paged, label-selected LIST of at most 10 pages of 10 slices. At most 4 reads run at once, each times out after 2 s, and a memo keeps 32 Services for 5 s. Over a bound the result is partial, timed out or busy. The caller is authorised before any read.

**Consequences:** No watch and no retained state beyond the memo. The reader is the seam #35 reuses (D-069).

**Alternatives:** Keep addresses in the cached facts: rejected by the memory budget. A Pod watch: rejected for the same reason.

## D-075 — Backend judgement and GatewayExtension consumers move behind the kgateway pack (2026-11-10, phase 6)
**Status:** accepted (user, 2026-11-10; Phase 6 design §11)

**Context:** Phase 5 left Backend judgement in the core and promised to move it. Backend detail also needs to show GatewayExtensions that use a backend.

**Decision:** In 6.3, `backendCheck` moves to the kgateway pack's checks with the same ID and findings. The badge goes behind an optional `computed.BackendJudge` hook. `health.BackendState` keeps its signature. GatewayExtension backend refs come from a new pack hook, `extension.Impl.BackendConsumers`, with role and field. Wrapping rule sets forward the new hook (D-058 item 9).

**Consequences:** Without the pack, a Backend shows conditions and no badge. kgwctl keeps compiling.

**Alternatives:** Keep the judgement in the core: rejected, as it is kgateway-specific.

## D-076 — `cache.ListOnce` and namespace-scoped inputs, additive (2026-11-10, phase 6)
**Status:** accepted (user, 2026-11-10; Phase 6 design §12; kgwctl #18, #19)

**Context:** A kind is usable only after a WATCH succeeds, and every input is cluster-wide. A kgwctl user with `list` but not `watch`, or with namespace-scoped RBAC, gets nothing (D-056).

**Decision:** `cache.ListOnce(ctx, Config)` fills the same `Snapshot` from LISTs only. A denied LIST is `denied`, any other error `failed`, and `Mode` says "list" or "watch". The error return is for configuration errors and a cancelled context only. `Config.Namespaces` reads namespaced inputs per namespace; nil or empty means cluster-wide. `Access` holds the worst state over the namespaces, and a new `NamespaceAccess` holds the detail; fingerprints include it. A check denied in a namespace reports "unknown" there, never healthy. A scoped install whose controller is not observed says "controller not observed".

**Consequences:** Snellius itself keeps cluster-wide informers and sees no change. The next tag after 6.1 is a minor.

**Alternatives:** A separate snapshot type for list-only reads: rejected, as kgwctl would need two code paths.

## D-077 — Visible-only rows and counts on the Phase 6 pages (2026-11-10, phase 6)
**Status:** accepted (user, 2026-11-10; Phase 6 design §13)

**Context:** A path exposes its Gateway, ListenerSet, listener, hostnames and delegation ancestors, not only its route and backend. The Authorizer is allow-all today (D-013).

**Decision:** Every new endpoint authorises each row on its whole dependency set per request, memo hits included, before counting and paging. A row the viewer may not fully see is left out, not shown as a placeholder. Summaries, counts and filter options count visible rows only, and the summary says "some paths are hidden from you" when any were.

**Consequences:** This supersedes D-013's count rule on the new pages only. Existing pages keep their rules until Phase 10, and D-013's restricted-finding rule stays on the findings pages.

**Alternatives:** Placeholders for hidden rows, as D-013 counts: rejected, because a path's dependencies would leak through its placeholder.

## D-078 — Phase 6 as built: deviations from the design (2026-11-12, phase 6)
**Status:** rulings made while the user was away; pending user review

**Context:** Phase 6 ran largely while the user was away. Where the build met a question the design did not settle, a ruling was made and logged; the design (`docs/phases/phase-6/design.md`) now describes the result.

**Decision:** These rulings stand until the user reviews them:
1. A zero-ready port takes its severity from KGWUI-023 (warning), not the counts; unknown during the hold (§4.5). If wrong: a broken backend shows as a warning, as on the findings page.
2. Any weight-0 ref is "no traffic", not only when all weights are 0 (§4.4). If wrong: one test changes.
3. Delegated rows take the root's unattributed `ResolvedRefs` failure without the root's 013/014 candidates (§4.5). If wrong: a false error on a delegated path, never a hidden one.
4. Rule decoding is opt-in (`objects.DecodeRouteRules`), off the recompute hot path, to protect the heap (D-039).
5. The topology memo reuses on snapshot `Source` and views generation together, and holds no model or snapshot pointers (§4.3). If wrong: a stale topology until the next change.
6. Summaries gain `facets` and `notComputed`; a class-only install gets an explanation, not paths (§5). If wrong: those installs see no paths.
7. The path and backend lists page on the server (≤ 200 rows) instead of a virtualised table (§5). If wrong: a later virtualisation pass.
8. The scoped-reader memo has a 1 MiB byte budget (§9.3). If wrong: fewer Services kept warm for 5 s.
9. D-057 gates the settled heap after a publication, measured in-child with the engine figure, world built with GC off; Extreme is reported, not gated (§14). At phase close the settled worst world is +46.6 of 48 MiB (warm again +47.4, reported). If wrong: a real process's heap fragmentation can pass the budget.
10. The map chunk budget is 80 kB gzipped, not ~50 kB; React Flow alone is ≈ 60 kB (§6.2). If wrong: 20 kB more on the map tab only.
11. Delegated children show at rest; a delegating route collapses (`collapse`); the rule column is always reserved so backends never move (§6.1). If wrong: a wider resting map.
12. Edge state is the worst row, a lit edge the worst shared row; broken only when every row fails, never under a state filter; partial error has a hollow ring (§6.1). If wrong: one styling rule to revisit.
13. Export covers the whole drawn graph, not the viewport (§6.1).
14. Events stay cluster-wide under `Config.Namespaces` (§12.2). If wrong: a namespace-only user sees Events "denied".
15. No `@axe-core/playwright` scan (a new dependency needs approval); role, name and focus assertions stand in for it.
16. Reversed in 6.7: the Backends `used` filter and its facets count visible routes and consumers only. A Backend only hidden objects use is listed under `used=no` ("no visible consumers"); excluding it there revealed the hidden use (D-077).

**Consequences:** Nothing here changes a budget, a finding code or the meaning of API v1. Each item can be reversed on its own.

**Alternatives:** Wait for the user at each question: rejected under the away rule; only pushes, posts and approvals were queued.

## D-079 — A `backend` link opens backend detail (2026-11-13, 0.7.1)
**Status:** accepted (user, 2026-11-13)

**Context:** Phase 6 added backend detail, but `link` (design §7.1) knew only `detail`, `yaml` and `none`. A group caused by a missing or unready Service read `none`, though its backend page opened from the Backends list.

**Decision:** `link` gains `backend`: the ref is not `detail`, and backend detail serves it to this caller, absent or not. The link and the endpoint decide by the same listing (`paths.Backends` over `backendsInput`). `detail` wins over `backend`; `backend` wins over `yaml` and `none`. The resource endpoint and the reads that need an admitted object still use `admit`. A Needs attention row opens as a whole: its cause, else its one affected object, else its findings (`findings?group=`); a restricted group never opens. A findings list row keeps its two links, the resource and the finding page.

**Consequences:** Adding an enum value to API v1 `link` is additive. Clients treat an unknown value like `none`, as the SPA does. A listed kgateway Backend now opens its backend page, whose YAML tab keeps `admit`'s rule.

**Alternatives:** Derive the page from the kind in the SPA: rejected, links come from the server (§7.1).

## D-080 — Detail pages carry their row's reason (2026-11-13, 0.7.1)
**Status:** accepted (user, 2026-11-13)

**Context:** From 1600 px a ListenerSet's conditions sit in the side column, so its Error badge has no cause in the column read first. The SPA derives no state (R62), and the detail responses had no reason.

**Decision:** Gateway, ListenerSet and route detail gain an optional `reason`: the list row's reason from the same `explore.Worst.Reason`, plus `finding`, the deciding finding's id, on kind `finding`. A problem strip under the header shows it while the state is not healthy, with the first condition the condition list shows as failing (display only) and, on a ListenerSet, the parent Gateway. The header badge links to the strip. Backend detail keeps its status line as the strip.

**Consequences:** API v1 grows by an optional field on three detail bodies (additive). List rows keep D-063's four keys.

**Alternatives:** Pick a condition in the SPA as the cause: rejected, R62. Add the id to the list rows' reason: rejected, the lists have no use for it.

## D-081 — Routes show their rules as a compact table (2026-11-13, 0.7.1)
**Status:** accepted (user, 2026-11-13)

**Context:** A route's detail page drew every rule open. With dozens of rules, finding one meant scrolling past all the others.

**Decision:** Every route with rules shows them as a table: each rule is one fixed-height row (number and name, match summary, filter count, backends, state) that opens in place to the full rule. A rule's state is the worst `problem.state` of its backendRefs, as the map's rule node shows it; a rule with no problem data shows none. Error and warning rules, and a route's only rule, start open; the other rules start closed, for short routes too. Above the rows: a Problems only chip, a search box (paths, header and query names and values, methods, filter types, backends) and Expand all / Collapse all. The URL keeps `problems=1`, `q=` and `open=` (1-based rule numbers, `none` when all are closed; absent means the default). `rule=N` opens rule N and scrolls to it, on either layout; the map's rule nodes, Traffic's route cells and a backend's explanations link with it. While `rule=N` is in the URL, rule N shows even when Problems only or the search would hide it.

**Consequences:** No API change. The detail frame shares its URL params through a context, so a section never adds a second `useUrlParams`.

**Alternatives:** Draw short routes open and only long ones as a table: rejected by the user. Start every rule closed: rejected by the user, a problem rule should show why without a click. Keep the open rules in local state: rejected, reload and back would lose the place.

## D-082 — A route with a backend problem is at least warning (2026-11-13, 0.7.1)
**Status:** accepted (user, 2026-11-13); the user may revert it

**Context:** A row's state came only from findings on its own object (Phase 2 design §6.3). KGWUI-023 sits on the Service, so a route sending to a Service without ready endpoints showed healthy, while its rule table showed that rule as Warning. A route to a missing Service showed error, because KGWUI-013 is on the route.

**Decision:** A route (HTTPRoute, GRPCRoute, TCPRoute, TLSRoute) whose rule backendRefs name a backend with an active error or warning finding carries the flag `backend-problem` and is at least `warning`, whatever the finding's severity and the traffic share. An error of its own still shows `error`. The targets are those of the backends view (`Index.ByBackend`): never delegation refs or mirror targets. Info findings never count. It copies `gateway-rejecting` (Phase 3 design §8.4). `explore.Build` sets it once, and the route lists, route detail, the `state=backend-problem` filter and the Gateway and ListenerSet route tables read it from the row. Its reason is `{kind: "backend-problem", code, message, backend}`: the first such backend in rule order and its deciding finding. When both flags apply, the reason is `gateway-rejecting`. A caller who may not view the backend gets the same state and the code, without `message` or `backend` (D-013).

**Consequences:** API v1, additive: a new flag and filter value, a reason kind, and `backend` on route reasons. Gateway and ListenerSet states are unchanged. A route to an idle Service now reads warning.

**Alternatives:** Raise the route to the backend's severity: not taken, an error backend may carry only a small share of the traffic. Two signals per route, its own state and a separate traffic-path state (as the Gateway table's Data plane column): cleaner, since one badge now answers both "is it configured right" and "does its traffic work", but more UI work; a Phase 7 design question, covering `gateway-rejecting` too.

## D-083 — Map route nodes follow D-082 (2026-11-14, 0.7.1)
**Status:** accepted (user, 2026-11-14)

**Context:** After D-082 a route to an idle Service reads warning on its page and in the lists, but its map node read healthy: a map node took only the signals that name it, and KGWUI-023 names the Service.

**Decision:** On the map, a route node whose rows send to a backend with an error or warning finding is at least warning; a mirror target does not count. Its side panel lists each such finding as "Backend has a problem: …". A collapsed route takes its hidden routes' backend problems, listed under the hidden route. The map computes it from the backend signals on the path rows it loads. Those leave out a weight-0 Service ref's findings and findings on another port of the Service, and a row the caller may not view or a state filter hides; D-082 counts them all, so in those cases the map route node stays healthy while its page reads warning. The Phase 7 two-signal design takes this up.

**Consequences:** No API change. The map and the route page agree except in the cases above.

**Alternatives:** Send each route's row state on path rows: exact, but a `/paths` API change in a patch release; left to Phase 7.

## D-084 — New Phase 7: Identity & Access; Phases 7–13 become 8–14 (2026-11-14, roadmap)
**Status:** accepted (user, 2026-11-14)

**Context:** Snellius watches cluster state, and today whoever reaches it sees everything its ServiceAccount reads (D-013). For a release that large organisations can adopt, the user ranks authentication and authorisation above any new feature. Research (Kubernetes Dashboard, Headlamp, Kiali, Argo CD, Grafana, Rancher) and a Codex brainstorm agree on in-app OIDC plus Kubernetes SubjectAccessReview against the shared cache. The `Authorizer` seam and visible-only rows (D-077) already exist.

**Decision:**
1. **New Phase 7 — Identity & Access**, before Policies. Scope: local and secure modes (D-086), OIDC login with identity from TokenReview, per-object SubjectAccessReview behind the `Authorizer`, strict visibility on every page and computed view (D-085), two signals per route (D-087), sessions and an audit log. OpenShift's built-in OAuth follows after Phase 7, once a test cluster exists. Phase 7 ships as `v0.8.0`.
2. **Renumbering.** Policies & Filters 7→8, Search & Route Tester 8→9, Security Posture 9→10, Metrics & Insights 10→11, Runtime Filter Chain 11→12, App-Team Views 12→13, AI-Assisted Diagnosis 13→14. As with D-061, closed records, older designs and earlier decisions keep the old numbers; this entry maps them. The program file's references to UI phases (E7 "UI Phase 7", E4/E5 "UI Phase 11") need the same shift; that is a separate commit in the coordination repo.
3. "Per-user authentication and authorisation" leaves "Deferred". App-Team Views (now Phase 13) keeps only what goes beyond RBAC-driven visibility.

**Consequences:** Policies, Search, Posture and the later phases each move one slot later. No code changes.

**Alternatives:** A new number with a "Sequence: next" line, as Phase 14 has: no references break, but numbers stop showing the order; rejected by the user, since nothing after Phase 6 has started.

## D-085 — Least privilege: visibility follows Kubernetes RBAC exactly (2026-11-14, Phase 7)
**Status:** accepted (user, 2026-11-14); supersedes D-013 for secure mode

**Context:** D-013 lets whoever reaches the UI see everything it shows. A stolen app-team session, or an agent driving it, would then read more than that user's RBAC allows. Several states derive from objects the viewer may not read: `gateway-rejecting`, and `backend-problem` (D-082), which today still gives a restricted viewer the warning and the finding code.

**Decision:**
1. New product principle 9, **least privilege**: in secure mode a person, or an agent acting for them, sees nothing beyond what their Kubernetes RBAC lets them read. Snellius has no permission model of its own and no curated summaries; platform teams control visibility with Roles and ClusterRoles only.
2. **The rule:** with the viewer's readable objects and permissions unchanged, a change to an object they cannot read never changes what they see. It covers pages, lists, counts, facets, search, the map, exports, the API and every MCP form.
3. A name written in an object the viewer can read (a backendRef in their route) stays visible as a reference. Snellius never confirms that the named object exists, nor shows its state.

**Consequences:** D-013's allow-all model remains only as local mode (D-086). D-082 and D-083 change for restricted viewers through D-087; nothing changes for viewers who can read everything. Pages from before Phase 6 need the D-077 treatment.

**Alternatives:** Curated health summaries for objects a team cannot read (for example the Gateway their route attaches to): rejected by the user. It overrides the platform team's RBAC implicitly and surprises them, and a compromised account would learn more than its RBAC allows.

## D-086 — Local mode by default, secure mode for production (2026-11-14, Phase 7)
**Status:** accepted (user, 2026-11-14)

**Context:** Closed by default would cost the five-minute demo; open by default on a Service lets any pod or agent in the cluster read everything Snellius reads.

**Decision:**
1. **Local mode (default).** The UI and API listen only on 127.0.0.1 inside the pod, so only `kubectl port-forward` reaches them; that needs `pods/portforward` in the Snellius namespace. The binary enforces this, including against `extraArgs`; it refuses `hostNetwork` and stays out of a mesh by default. Probes get a separate listener with no data. A permanent banner, the Helm NOTES, a startup warning and a mode metric state what this mode exposes. Visibility is D-013's: everything Snellius reads.
2. **Secure mode (production).** OIDC login (D-084) and visibility per D-085. It fails closed: missing configuration or an unavailable permission check gives "unavailable", never an open fallback. A Service-exposed listener, the `httpRoute` values or an ingress require it; the chart refuses them in local mode.
3. Tests prove direct pod and Service access is refused in local mode, and pod and Service port-forward work.

**Consequences:** The docs say plainly that anyone allowed to port-forward to Snellius sees everything it can read, including credentials kept outside Secrets.

**Alternatives:** Refuse to run until an identity provider is configured: the safest, but it loses the demo. A `kubectl snellius` helper that passes the user's own token: least privilege without an IdP, but extra setup and no client-certificate kubeconfigs; not taken.

## D-087 — Two signals per route move into Phase 7 (2026-11-14, Phase 7)
**Status:** accepted (user, 2026-11-14)

**Context:** Under D-085, a state that rolls up hidden objects leaks them, while a state from visible inputs alone can show green over broken traffic (D-006).

**Decision:** The two-signal design item moves from Policies (now Phase 8) into Phase 7. Each route shows **route configuration**, from its own status and the objects the viewer can read, and **traffic path**, from the whole path (Gateway, listener, backends). When required evidence is unreadable, the traffic path reads unknown with "You don't have permission to check the whole path."; a fault the viewer can see still shows warning or error, with "Assessment incomplete with your current permissions." The note appears whether the hidden object exists, is healthy or has findings. `gateway-rejecting` and `backend-problem` move into the traffic path.

**Consequences:** API v1 gains the path signal; the D-082 reason fields and the D-083 map rule follow the new contract for restricted viewers. Policies (Phase 8) adds inherited policy problems to the same signal.

**Alternatives:** One state with the cause hidden (today): leaks hidden health. One state from visible inputs only: false green. Unknown for the whole route: nearly every app-team route, whose Gateway sits in an infra namespace.

## D-088 — One operator app; features live where their question is asked (2026-11-14, roadmap)
**Status:** accepted (user, 2026-11-14)

**Context:** Later phases add policies, a route tester, posture, versions and CVEs, metrics, the filter chain and AI diagnosis. The user fears an overloaded dashboard. OpenShift merged its perspectives back in 4.19; Elastic users rejected its split navigation.

**Decision:**
1. Snellius stays one app for one audience: the platform operator. Security and compliance teams are not a target audience; they get machine-readable exports (#45), not UI.
2. Each feature answers an operator question on the page where that question comes up. The overview keeps only what needs action now.
3. Each phase design states its overview footprint. More than one new overview line needs a decision entry.
4. A feature without data is hidden, not shown empty or disabled.

**Consequences:** Versions and CVEs (Security Posture, now Phase 10) are an upgrade decision for kgateway, its Envoy and Snellius; image scanning stays with existing scanners.

**Alternatives:** A second app with an app switcher, or one nav section per module: moves the overload instead of removing it; split only when audience, workflow or security boundary really differs.

## D-089 — Agents: local MCP in kgwctl first, remote MCP after Phase 7 (2026-11-14, roadmap)
**Status:** accepted (user, 2026-11-14)

**Decision:**
1. Every MCP form shares one tool set over the same Go packages and follows D-085: an agent never sees more than the person or identity it acts for, and its calls are audited.
2. **Local MCP** in kgwctl (stdio) comes first: it reads with the user's kubeconfig, so the API server enforces their RBAC.
3. **Remote MCP** on the Snellius server follows Phase 7: OAuth 2.1 resource server per the MCP spec, audience-bound tokens, never forwarded. It serves hosted agents without Kubernetes credentials, web-based AI clients, people with SSO but no kubectl, and data only the server holds.
4. kgwctl itself stays on kubeconfig (exec plugins such as kubelogin). It reports forbidden reads and never turns missing evidence into healthy. A browser or device-code login comes only if it ever calls a Snellius server.

**Consequences:** The MCP server milestone splits into the two forms above.

## D-090 … D-096 — Phase 7 design decisions (2026-11-14, Phase 7)
**Status:** accepted under the user's AFK instruction (2026-11-14), after the Codex design and plan reviews (`phases/phase-7/reviews/design-codex.md`, `plan-codex.md`). Details in `phases/phase-7/design.md`.

- **D-090** Identity comes from TokenReview with `audiences` set to Snellius's client ID, after full OIDC client validation (§4.1–4.2). The claim-mapping fallback needs a JWT library; its scope for `v0.8.0` and the dependency wait for the user (§4.3).
- **D-091** A SubjectAccessReview authoriser: list then get, 30 s TTL never extended, a full-read fast path, hard bounds, `ErrAuthorizer` and a buffered response so an unavailable check answers 503, never 404 or a partial view (§6).
- **D-092** Findings and object-derived check results carry a basis; a restricted viewer sees them only when the resource and the whole basis are readable. No permission beyond object RBAC; one permissions note per viewer (§7).
- **D-093** Two signals in the API; legacy `health` keeps the D-082 lift and is at least unknown over a path that is incomplete for the viewer; incompleteness comes only from readable refs and permissions (§8).
- **D-094** Audit as JSON lines on stdout with a fixed marker, the agreed levels and fields; OTLP later (§9).
- **D-095** A probe listener with `/healthz`, `/readyz` (no install IDs) and a dependency-free `/metrics` (§3.3).
- **D-096** Sessions in memory, one replica in secure mode; secure mode answers `503 secure-mode-incomplete` until 7.5 (§3.2, §5).

## D-097 — TokenReview sets no audiences (2026-11-15, Phase 7, amends D-090)
**Status:** accepted; found by the first `kind-secure` CI run.

**Context:** D-090 set the TokenReview's `spec.audiences` to Snellius's client ID. The API server treats JWT authenticators as audience-agnostic: it matches `spec.audiences` only against its own ServiceAccount audiences (`--api-audiences`), so every review of an OIDC token came back unauthenticated.

**Decision:** Snellius sends the TokenReview without `spec.audiences`. The API server checks the token against the audiences in its own JWT configuration. Snellius's binding to its client is its own `aud` (and `azp`) check, which it trusts once the API server has verified the signature. The `audience` sign-in failure reason goes; a refused review is `unauthenticated`.

**Consequences:** The API server must accept the token through one of its configured audiences. The setups in the README do that with Snellius's client ID: the same client ID as the cluster, or an extra audience. A token whose `aud` lists both Snellius and an audience the cluster accepts, with `azp` naming Snellius, also works.

## D-098 — No claim-mapping fallback in v0.8.0; managed clusters through #51 (2026-11-15, Phase 7, amends D-090)
**Status:** accepted by the user (2026-11-15).

**Context:** Secure mode needs an API server that accepts a token issued to Snellius. GKE, AKS with Entra ID and OpenShift's built-in sign-in do not accept one. The claim-mapping fallback (design §4.3) would cover them by having Snellius verify the token and rebuild the identity from its own settings. That copies the cluster's identity rules, so drift gives a user someone else's permissions, and it needs a JWT library.

**Decision:** `v0.8.0` ships without claim mapping; sub-phase 7.7 is dropped. Clusters that cannot accept Snellius's token use local mode in `v0.8.0`. #51 explores sending the token those clusters already accept (a Google or Entra access token, or an OpenShift OAuth token) to TokenReview, which keeps the API server as the identity authority. Claim mapping stays the last resort if #51 and the infrastructure options (Pinniped, Identity Service for GKE) fail.

**Consequences:** In `v0.8.0`, GKE and AKS users get no sign-in, no per-user view and no HTTPRoute exposure. The README says so.

## D-099 — Permission cache: 30 s TTL for every decision, no RBAC watch (2026-11-15, Phase 7, amends D-091)
**Status:** accepted by the user (2026-11-15), after two Codex rounds (`phases/phase-7/reviews/d099-codex.md`).

**Context:** D-091 decided the full-read fast path only at sign-in and identity refresh, so a full reader who lost cluster-wide read kept the allow-all view for up to 15 min. An RBAC watch to invalidate the cache, with a 5 min TTL, was proposed to cut load. A watch event says RBAC changed, not that every API server has applied it, and a SubjectAccessReview cannot ask for a decision at a given version. A stale allow fetched just after the clear would then live for the whole TTL. Platforms that use RBAC watches safely (Rancher's steve, OpenShift's project cache) evaluate RBAC themselves from their own copy, which Snellius does not do (the API server is the only evaluator).

**Decision:**
1. Every permission decision, including the full-read fast path, expires after the TTL, anchored at the SAR's start and never extended. The fast path is rechecked lazily, when the identity next makes a request.
2. TTL default 30 s, one setting: chart `auth.authz.cacheTTL`, flag `--authz-cache-ttl`, range 30 s to 15 min. Cache sizes and per-request limits stay internal.
3. No RBAC watch in `v0.8.0`. 7.3's bench measures the check load; a watch with the same 30 s TTL (faster typical revocation, same worst case) is a later option. A longer TTL is the operator's explicit trade of freshness for load.

**Consequences:** A revoked permission stays visible in Snellius for at most the TTL after the API server answers with the revocation. Load is about 25 checks per 30 s per active full reader.

## D-100 — Permission checks scale with what a viewer can see (2026-11-15, Phase 7, amends D-057, D-091, D-099)
**Status:** accepted by the user (2026-11-15), after the 7.3 bench and two Codex rounds (`phases/phase-7/reviews/sar-cost-codex.md`).

**Context:** The 7.3 bench (Large: 100 namespaces, viewer allowed 10) showed list pages needing up to ~2,700 SARs per TTL, 503 at the 500-check cap, ~4,900 SARs/user/min against a target of 50, and cache bounds allowing ~6.5 GiB. Most checks were named `get`s on hidden objects, which D-091 used to honour `resourceNames` grants.

**Decision:**
1. **Lists enumerate by `list` permission.** An object appears in a list, count, facet or aggregate only when the viewer may `list` its resource in its namespace (cluster-wide for cluster-scoped kinds). Named `get` checks remain for detail pages and for objects named in a readable object, including targets that do not exist. A server flag (`--authz-named-get-scan`, chart `auth.authz.namedGetScan`, default off) restores scanning hidden objects with named `get` for clusters that rely on `resourceNames` read grants; the per-request cap still applies.
2. **Asymmetric TTLs.** Allowed answers: default 60 s (`auth.authz.cacheTTL`, range 30 s to 15 min). Denied answers: 5 min. Both anchored at the SAR's start, never extended; errors are never cached. A cached full-read "false" keeps the expiry of a denying constituent; "true" expires at the earliest allowing constituent.
3. **Fast path is lazy.** The full-read check runs only for requests whose handler needs a population, and a negative result is cached as in 2.
4. **Validity at commit.** A response carries the earliest expiry of the allows it used; if that passed before commit, it is rebuilt once, else `503 authz-unavailable`.
5. **Memory.** D-057's retained-heap budget rises from 48 to 64 MiB over the 2.1 baseline, with an 8 MiB sub-budget for the permission cache, enforced as a global byte bound (decisions, identity metadata, full-read entries) with LRU eviction; flights and queues bounded separately. The bench confirms the real number.
6. **Load.** SAR resolution runs in parallel per request (8 workers), with a global limit of 32 concurrent SARs and 100 SAR/s, configurable (rate 1 to 10,000/s, burst default 500, amended 2026-11-15). SARs use their own client with no client-side throttle, so this limiter is the only one. The per-request cap is 1,000 distinct uncached SARs (amended 2026-11-15 from 500: `/backends` needs about 500 cold on Large unscoped once hidden routes add no checks; the global limiter protects the API server, the cap only bounds one request). `view` stays single-threaded: checks resolve into a request-local table first, then the handler renders.
7. **Targets.** The 50 SARs/user/min target is replaced by measured targets on the Large fixture for a viewer allowed 10 namespaces: `/routes` at most 400 SARs cold, at most 150/min warm, every poll 200 without contention; every other list page at most 400 SARs cold, `/backends` at most 550 (amended 2026-11-15: `/paths` and `/backends` ask route roots before their dependencies, which keeps hidden routes from adding checks, and cost more than `/routes`; the 7.4 namespace scope cuts all of them about tenfold).
8. **Namespace scope selector (7.4).** A persistent selector limits rows, counts and facets to chosen namespaces, so checks run only there. Cross-namespace dependencies keep their own checks; restricted ones stay unknown or incomplete.
9. **README.** The defaults are the secure choice; the README explains how to tighten (`cacheTTL: 30s`, shorter session lifetimes) and how to relax (`cacheTTL` up to 15 min) and what each costs.

**Consequences:** `resourceNames`-only read grants no longer make objects appear in lists by default. A removed RoleBinding stays effective in Snellius for up to 60 s, a new grant shows within 5 min. Fixed in 7.4 regardless: `deniedInInstall` counts and hidden findings in health aggregates (D-085), and EndpointSlices join the full-read set when they become an authorised population.

## D-101 — At most 1,000 sessions by default, configurable; sessions hold only the refresh token (2026-11-16, Phase 7, amends D-096)
**Status:** accepted by the user (2026-11-16), after the 7.3 memory bench.

**Context:** The 7.3 bench measured the D-057 retained heap at +81.1 MiB against 64 MiB with 5,000 sessions (25.4 MiB, about 5.2 KiB each). Each session also held the ID token and access token, which nothing reads. A Snellius install serves a platform team and some application teams: dozens of people, not thousands.

**Decision:**
1. A session stores the identity, the refresh token and its timestamps, not the ID token or access token.
2. At most 1,000 sessions by default: chart `auth.session.max`, flag `--session-max`, at least 1. Past it, the session unused for longest ends (audited, as before).
3. `auth.session.idle` (30 min) and `auth.session.absolute` (8 h) stay as they are. The README and site docs say that the IdP's refresh-token lifetime can end a session sooner.

**Consequences:** About 2 KiB per session, about 2 MiB at the default bound. An install with more concurrent browsers raises `auth.session.max` and accepts the memory.

## D-102 — Install IDs keep the controller's namespace and name in secure mode (2026-11-16, Phase 7, exception to design §7.4)
**Status:** accepted by the user (2026-11-16), after the 7.4 plan review (`reviews/plan-7.4-codex.md` #1).

**Context:** An install's ID is `<namespace>.<name>` of its controller Deployment. It is the key in every install URL (`/i/{id}/…`, `/api/v1/installs/{id}/…`) and in `--install`, and the first release froze it as part of API v1. A restricted viewer who reaches an install through one readable object sees the ID even when they cannot read the Deployment. A hash of the Deployment's UID would hide the name, but changes on every reinstall or delete-and-recreate, which breaks bookmarks and shared links, and gives one install two URL schemes depending on the mode.

**Decision:** The install ID stays `<namespace>.<name>` in every mode, for every viewer. Anyone who can see any object of an install learns its controller's namespace and name, and nothing more: edition, version, readiness, GatewayClass names and scope stay hidden per design §7.4.

**Consequences:** The ID is a known disclosure, recorded here, not a D-085 leak: it never changes with hidden objects (`helm upgrade` patches the Deployment in place). A restricted viewer's responses contain no other field from the controller Deployment, and a test checks that.

## D-103 — Every signed-in viewer sees every install (2026-11-16, Phase 7, amends D-102 and design §7.4)
**Status:** accepted by the user (2026-11-16), after the Codex re-review of the 7.4 plan (`reviews/plan-7.4-codex.md`, re-review #N1, #N4).

**Context:** Design §7.4 lists an install only when the viewer can read an object Snellius attributes to it. Deciding that needs a scan over the install's (kind, namespace) buckets. A bounded scan leaks: whether an install URL answers 404 or 200 depends on how many hidden buckets exist, and on a wide install the scan may never settle, because denials expire after 4–5 min.

**Decision:** In secure mode every signed-in viewer sees every install's ID (D-102) and a neutral name, whatever they can read in it. No reachability check runs. Everything else about an install stays per viewer (design §7.4): GatewayClass names, controller readiness and version, scope details, and every row, count and finding.

**Consequences:** Creating or removing a controller install is visible to every signed-in viewer: a stated exception to D-085, like D-102. An install with nothing the viewer can read shows empty pages, never a 404. No permission checks are spent on reachability.

## D-104 — A restricted viewer sees a check's result only with read access to everything it reads (2026-11-16, Phase 7, implements design §7.6)
**Status:** our call (2026-11-16), after four Codex passes over the 7.4 plan (`reviews/plan-7.4-codex.md`). The user may override.

**Context:** Design §7.6 shows an object-derived check result to a restricted viewer only when they can read its whole basis. The plan tried to project each result piece by piece: stable basis, held items, re-rendered text, per-note bases. Each review pass found more text, counts, timers and branches that hidden objects still decide (proxy stats, xDS, delegation grace, Events cap, extension checks).

**Decision:**
1. Every check declares, statically, the kinds it reads. A viewer without the full read sees a check's result (state, text, notes, holds, deadlines) only when they may `list` every one of those kinds cluster-wide. Otherwise the result is "Not checked", whatever its state.
2. Collection and access failures (a watch denied, the cache not synced) stay visible to every viewer, with fixed text.
3. A check that declares nothing, extensions included, is "Not checked" for such a viewer.
4. Findings keep their per-finding basis (design §7.3). Anything decided by history or a threshold (grace timers, `Since`, deadlines, global caps such as the Events cap) has its whole population in the basis, as a permission, never derived from which objects exist.

**Consequences:** The decision depends only on permissions, so hidden objects never change it. Restricted viewers mostly see "Not checked" in "What was checked"; full-read viewers and local mode are unchanged. The per-result projection machinery is not built.

## D-105 — Two classes of finding, and reads checked by the tests (2026-11-16, Phase 7, amends D-104 item 4)
**Status:** our call (2026-11-16), after the fifth Codex pass over the 7.4 plan. The user may override.

**Context:** Five review passes found inputs missing from hand-written declarations: kinds a check reads, and the populations behind persistence windows, timers and representatives selected over many objects (listener counts, computed delegation, CRD bundles, proxy stats).

**Decision:**
1. **Own-object findings** are decided only by their resource and the objects it names (its status, spec and named refs, including their grace by first sight). They keep the per-finding basis of design §7.3.
2. **Derived findings** are every other finding: computed views, aggregates, skew, process, probes, proxy stats, anything selected over a population or gated by a population's timer. A viewer without the full read sees one only when they may `list` every kind its analyzer declares, cluster-wide, as D-104 does for check results.
3. Declarations are checked by the tests, not by review: every check and analyzer runs over a recording snapshot, and a test fails when one reads a kind it does not declare, or when an own-object analyzer reads anything other than its resource and the objects it names.

**Consequences:** A restricted application-team viewer sees the findings about their own objects (not accepted, ref not found, conflicts on their routes) and not the platform-wide derived ones (listener-count disagreement, version skew, proxy stats). Full-read viewers and local mode are unchanged. A missing declaration fails a test instead of leaking.

## D-106 — Controller settings are install context; restricted viewers see own-object findings only (2026-11-16, Phase 7, amends D-104 and D-105)
**Status:** accepted by the user (2026-11-16), after the sixth Codex pass over the 7.4 plan.

**Context:** Six review passes kept finding inputs that hidden objects decide. Two sources remain however the declarations are refined. (1) The controller's settings, read from its Deployment and Pods, decide which objects belong to an install, its version and its rule set; nearly every finding depends on them. (2) Findings that look like they concern one object scan others: policies chosen by selectors, a Backend's consumer routes, computed triggers merged into status triggers. A test that perturbs inputs cannot prove a declaration complete.

**Decision:**
1. **Install context.** The controller's settings (scope, which objects belong to the install, version, rule set) are install context, like the install ID (D-102) and the install list (D-103). A change to them may change what every viewer sees: a stated exception to D-085.
2. **Own-object findings** are produced by analyzers that receive only the finding's resource and a reader that resolves the objects it names, given the install context. The type of that reader is the boundary: nothing else is reachable. A viewer sees such a finding when they can read its resource and every object it named.
3. **Everything else** (every other finding and every check result other than collection failures) is shown only to a viewer with the full read (design §6.4). Others see "Not checked" for results and do not see those findings.
4. D-104's per-check kind lists and D-105's kind probe are not built.

**Consequences:** D-085 holds by construction, apart from items 1 and D-102/D-103. Application teams see findings about their own objects; platform-wide findings and "What was checked" need the full read. Full-read viewers and local mode are unchanged.

## D-107 — Install membership is install context (2026-11-16, Phase 7, extends D-106 item 1)
**Status:** accepted by the user (2026-11-16), after the seventh Codex pass over the 7.4 plan.

**Context:** Which objects belong to an install is decided not only by the controller's settings but by GatewayClasses (`controllerName`), the Gateway or ListenerSet a route attaches to, and Namespace labels when the controller watches selected namespaces (`pkg/install/assign.go`). A restricted viewer may be unable to read these. Lists already depend on membership since 7.3.

**Decision:** Install membership (which Gateways, ListenerSets, routes and policies belong to an install, and which namespaces are in its scope) is install context, like the controller's settings (D-106 item 1). A change to a GatewayClass, a parent Gateway or ListenerSet, or Namespace labels may move a viewer's readable objects into or out of an install, and change their rows and findings accordingly: a stated exception to D-085.

**Consequences:** The UI shows the same membership the controller acts on. The D-085 rule tests treat membership changes as an explicit, named mask. Backend membership through consumer routes is not install context: Backend findings stay derived (D-106 item 3).

## D-108 — Own-object inputs and basis granularity (2026-11-16, Phase 7, clarifies D-106)
**Status:** our call, from the Task 31 review.

**Context:** Keeping today's own-object findings unchanged needed inputs the plan did not list, and the review asked where they sit against D-085.

**Decision:**
1. The served and experimental kinds (from API discovery and Snellius's configuration) and the rule set's target-not-found flag are install context (D-106 item 1).
2. Whether Snellius collected a kind in a namespace comes from Snellius's own RBAC and configured namespaces. A change to Snellius's Roles or RoleBindings may change it, and so switch a 013 explanation on a visible route. This is the same exposure already accepted for collection failures (D-106 item 3).
3. The endpoints result for a partial read lists namespaces that routes reference, so it is a derived result (D-106 item 3), not a collection failure.
4. The basis is recorded per resource and analyzer, not per finding. A viewer who can read parent A but not parent B does not see the 002 about A. This is stricter than D-106 item 2, never looser.

**Consequences:** A restricted viewer may miss an own-object finding they could in principle read (item 4). Task 32's rule tests expect this.

## D-109 — The response time may move on a hidden change (2026-11-16, Phase 7, exception to D-085)
**Status:** accepted by the user (2026-11-16), from the Task 32 review.

**Context:** A response's `collectedAt` is the time of the snapshot it was computed from. Snellius recomputes on a source change or a due timer, and a change to an object the viewer cannot read triggers both. A viewer without the full read can therefore see that something in the install changed, though never what or where. Per-result times are already set to the response's time for such viewers.

**Decision:** The response's `collectedAt` (and its header) stays the real snapshot time for every viewer: a stated exception to D-085, like collection failures (D-108 item 2). Serving restricted viewers an older tick time would show their own changes as older than they are and could read as stale. Per-result times and `/installs` `computedAt` are the same confirmation time for a viewer without the full read, so the surfaces agree: the model's compute time would mark the last hidden change. This narrows the earlier rejection of redefining `computedAt` to secure mode without the full read, which no existing client uses.

**Consequences:** Restricted viewers keep an accurate time. Rounding it to a confirm-tick grid stays possible later without a design change.

## D-110 — A listener check shows below the full read when its population is readable (2026-11-16, Phase 7, refines D-106 item 3)
**Status:** our call, from the Task 33 review.

**Context:** The listener-count check compares a listener's whole computed route population with its `attachedRoutes`. D-106 item 3 shows such results only to the full read. A viewer who can read every route the listener admits can assess it without seeing anything hidden.

**Decision:**
1. A viewer without the full read sees the listener check when they may `list` every route kind in every namespace the listener admits: its own namespace for `Same`, cluster-wide for `All` and `Selector`. A `Selector` listener also needs cluster-wide `list` on Namespaces, since membership depends on their labels.
2. Otherwise the listener shows its visible count with no check, and counts, sort and member state use visible members only.
3. Process sets show counts only with `list` on Deployments and Pods in their namespace, and probe facts only with cluster-wide `list` on Events, since Events are capped across the cluster.

**Consequences:** Route owners with wide read access keep the listener check. No hidden object can change it, because the check runs only when its whole input is readable.

## D-111 — Path incompleteness reads only the readable objects themselves (2026-11-16, Phase 7, refines design §8.1)
**Status:** our call, from the Task 36 review.

**Context:** The plan computed a route's parent chain from the index's parent-route edges. Those edges exist only when a parent route exists and is reachable from an owned route, so a hidden parent's deletion could flip a readable child between complete and incomplete. The plan also left the Gateway behind a ListenerSet unchecked.

**Decision:**
1. Parent routes come from the readable route's own `spec.parentRefs` and `status.parents` entries of kind HTTPRoute (status entries only for the install's controller names). A parent is walked only when `get` admits it, and is read from its own object whether or not it has a row or belongs to the install.
2. A readable ListenerSet parent, of any served ListenerSet kind, also needs `get` on the Gateway its own `spec.parentRef` names and `list` on Gateways in that namespace.
3. Every route kind is decided, not only HTTPRoutes. RequestMirror targets are not path rows (D-082) and are not checked.
4. With delegation off, an HTTPRoute backendRef is an ordinary target.

**Consequences:** Incompleteness depends only on readable objects, install context and the viewer's permissions. `ix.ParentRoutes` must not feed it.

## D-112 — Snellius's own size limits are install-wide state (2026-11-17, Phase 7, exception to D-085)
**Status:** accepted by the user (2026-11-17), from the 7.4 Codex review (findings 3 and 5).

**Context:** Snellius bounds work per install (computed delegation contexts and edges) and per request (at most 1,000 permission checks, D-100). Hidden objects count toward both. A hidden route can use up a shared compute bound, so a restricted viewer's delegation contexts are cut or read "too large". Enough hidden objects can push a cold request past the check cap, so a page answers `503` instead of `200`.

**Decision:** These limits are install-wide state, like collection failures (D-108): a stated exception to D-085. Hidden objects can change a restricted viewer's responses through these limits: how many there are, which namespaces they sit in and how their delegation is configured decide whether and where a limit is hit. A response never names or counts a hidden object.

**Consequences:** 7.4 closes without per-viewer bounds. Making them viewer-independent stays possible later, at the cost of per-viewer recomputes and more checks per cold page.

## D-113 — D-024 holds only outside secure mode (2026-11-17, Phase 7, amends D-024)
**Status:** our call, from the 7.4 Codex review (finding 1).

**Context:** D-024 lets computed delegation facts ignore which HTTPRoutes lie on the path. In secure mode a hidden route's matcher then reaches a readable route's delegation contexts, effective matches and dropped flag.

**Decision:** In secure mode, for a viewer without the full read, delegation rows, contexts, effective matches and the dropped flag are omitted when they pass through a route the viewer cannot read. Outside secure mode D-024 is unchanged.

**Consequences:** A restricted viewer can miss a context that a fully readable chain also reaches. Routes on a delegation path are authorised with `list`, while path incompleteness (D-111) walks parents with `get`.

## D-114 — Delegation analysis is derived (2026-11-17, Phase 7, supersedes D-113's per-viewer rule)
**Status:** accepted by the user (2026-11-17), after five fix rounds on the 7.4 Codex review's finding 1.

**Context:** The delegation traversal computes contexts, effective matches, outcomes, notes, the dropped flag, uncertainty and child-entry checks over every route in the install. Five rounds of projecting these per viewer each closed one input and Codex found the next one computed install-wide (sibling selections, scope occupancy, uncertainty seeds, the unconfirmable note, child-entry classes).

**Decision:** Delegation analysis is a derived result (D-106 item 3). In secure mode, a viewer without the full read gets none of it: no delegation contexts, effective matches, outcomes, notes, dropped flag or computed child-entry checks, and no path signals derived from them. Where the UI needs a value it shows "Not checked", decided by permissions alone. Outside secure mode and for full readers nothing changes (D-024).

**Consequences:** Safe by construction: nothing the traversal computes reaches a restricted viewer. Application teams lose delegation analysis in secure mode until a per-viewer computation is designed. The per-viewer delegation projection from the fix rounds is removed where it becomes unused.

## D-115 — 7.4's engine cost is accepted; PR #50's timing-regression gate is waived (2026-11-17, Phase 7)
**Status:** accepted by the user (2026-11-17): "Yes, accept and waive". Codex recommended the same (`reviews/7.4-perf-codex.md`, decision consult).

**Context:** On PR #50, D-044's timing-regression gate compares the whole of Phase 7 with `main`. 7.4's own-object boundary (D-106, D-108) made warm recompute at Large 20–71 % slower, and the analyzer stage's allocations broke their budget. Most of that was the own-object registry printing each finding up to eight times; [`f6a9011`](https://github.com/DuncanDoyle/snellius/commit/f6a90118ca70395e571e42c1259c2909fddb8546) removed it and the allocation and reference budgets pass again. What remains is spread over the own-object analyzers (each walks every route's parents and status blocks once per analyzer), the registry and confine, and the explore viewer data. Local A/B against `main` (Apple M5 Max, five interleaved runs each): Compute/large +14 %, large-contradicting +22–24 %, large-contradicting-worst +26 %, large-hit +24 %; ColdCompute/large +10 %, large-contradicting +19 %. Warm recompute on the reference machine: 42.7, 60.2 and 68.9 ms for large, contradicting and worst (`main`: 35.4, 48.0, 52.8 ms), against D-044's 150 ms budget.

**Decision:** Accept this cost for 7.4. The timing-regression gate is waived for PR #50 only; it stays at +15 % for every later PR, measured against `main` after the merge. Reducing the cost is a tracked follow-up: one shared route walk inside package `own` that keeps each analyzer's findings and wake times separate, then a cheaper provenance check than content hashing, only with equivalent enforcement.

**Consequences:** About 10–16 ms more per warm recompute at Large on the reference machine, within the absolute budgets. Later PRs compare against the slower `main`, so this cost no longer shows in an A/B; the follow-up carries acceptance criteria instead: the four benchmarks above within +15 % of `main` before Phase 7 ([`39c47c9`](https://github.com/DuncanDoyle/snellius/commit/39c47c93e494fbf7012e4e77eeebb08d2411cbbd)) on the reference machine. The registry stays: it stops a changed or copied finding from keeping own-object visibility.

**Follow-up (2026-11-18, 7.5):** done. The four own route analyzers share one walk per route, and an own-object finding carries its registry entry, so confine and rekey no longer search; confine still compares content and key (`phases/phase-7/reviews/7.5-d115-codex.md`). A/B against `39c47c9` on the reference machine (7 interleaved runs, medians): Compute/large +5.5 %, large-contradicting +10.8 %, large-contradicting-worst +12.6 %, large-hit +8.3 %, all within the +15 % target.

## D-116 — Permission checks admit a few requests at a time (2026-11-17, Phase 7)
**Status:** accepted by the user (2026-11-17): "Few loads at a time (Recommended)". Codex recommended it (`phases/phase-7/reviews/7.5-load-codex.md`).

**Context:** D-100 item 6 queues permission checks (SARs) one by one, FIFO, under one global rate. Each request sends its checks from 8 workers, so concurrent cold requests share the rate about evenly and none finishes before the whole backlog drains. On the load bench (50 cold namespace-grants viewers, Large, default limits) no viewer got a 200 from `/paths` (all `503 expired`) or `/backends` (all `503 check-limit`) in 6 minutes; `/routes` survived at 97 %. Allowed answers live 60 s from the check's start (item 2), so a request's first answers expire before its last check.

**Decision:**
1. A request that needs at least one uncached check waits for admission. Requests are admitted in arrival order, at most K at a time; K is the in-flight limit divided by the per-request parallelism (32 ÷ 8 = 4 by default), so admitted requests can fill every permit. No new setting.
2. A request whose checks are all cached is never queued. Neither is a request that joins a full-read evaluation another request is already running: it sends no checks of its own.
3. An admitted request keeps its admission until its response is final: full read, dependency rounds and the one rebuild at commit, which admission does not reset. Writing the response to the client happens after release, so a slow client holds no place. Answers read before the wait are not relied on; validity at commit (D-100 item 4) is unchanged. A GET or HEAD is first built without admission, and that build is discarded if it needs an uncached check; any other method is admitted before its first build, so it is never built twice for admission. Its body is read first, up to 1 MiB within 10 s (larger answers `413`; unreadable or stalled answers `400` and closes the connection), so a stalled upload holds no place or buffer for long, and every build reads the same body.
4. Waiting requests are bounded globally and per viewer; above either bound the answer is `503 authz-busy`, audited `authz-unavailable` with reason `queue-full`, and the UI says Snellius is busy and retries on its next poll (user, 2026-11-18). The 1,024-waiter check backstop stays a check failure: `503 authz-unavailable`, audited `check-failed`. A cancelled request leaves the queue at once.
5. Unchanged: both TTLs, the 1,000-check cap per request across rebuilds, 32 in flight, the rate and burst.

**Consequences:** Under a cold storm, page loads finish one after another instead of all failing: the last of 50 cold viewers waits about their total checks ÷ the rate. A poll that needs a refresh (its allows are older than 60 s) queues behind cold loads and is slower meanwhile, but answers. Sustained demand above the rate still sheds load with `503 authz-unavailable`. Items 2–4 were made precise after the implementation review (`phases/phase-7/reviews/7.5-d116-codex.md`).

## D-117 — The permission cache holds 50 restricted viewers within 8 MiB (2026-11-18, Phase 7)
**Status:** accepted by the user (2026-11-18): "Shrink entries first (Recommended)". Codex advised profiling entry cost before any budget change (`phases/phase-7/reviews/7.5-d116-codex.md`, gate decision 1).

**Context:** With D-116, every one of 50 cold viewers gets a first page, but on `/paths` and `/backends` their later polls stay slow. The cache's 8 MiB budget (D-100 item 5) holds about 17,900 answers at 468 B each; 50 viewers need about 19,750 (`/paths`) and 24,850 (`/backends`). Viewers poll in a cycle, so least-recently-used eviction drops each answer just before it is needed: about 48,000 evictions per page and no hits after the first page. `/routes` (17,500 answers) fits.

**Decision:**
1. Keep the 8 MiB budget. Profile an entry's cost and make entries smaller.
2. If that is not enough, change eviction so a cache that is slightly too small keeps most of its hits instead of almost none.
3. Raise the budget only if both fall short, and only with the user's approval and a fresh memory measurement against D-100's 64 MiB.

**Consequences:** The load bench's per-viewer assertions (`pkg/api/sar_bench_test.go`) are the acceptance test.

## D-118 — The default check rate's capacity is accepted and documented (2026-11-18, Phase 7)
**Status:** accepted by the user (2026-11-18): "Accept and document (your recommendation), but I do want to think about this some more: Do other platforms have the same capacity, and do they hit the same kind of limits? Or is this due to Snellius architecture and how we approach access control and visibility. [...] I think we can finish phase 7 first, and release v0.8.0, and after that think about this some more".

**Context:** With D-116 and D-117 ([`c479b13`](https://github.com/DuncanDoyle/snellius/commit/c479b13): an answer costs about 210 B, 0 evictions in the load bench), every target confirmed for 7.5 passes on `/routes`, `/paths` and `/backends`. But 50 restricted viewers polling `/backends` every 5 s need about 95 refresh checks/s against the default 100/s (deny refreshes about 32,800, allow refreshes about 14,800 after the first pages), so their polls take about 12 s and each scores about 35 polls in 7 minutes.

**Decision:** Keep the default rate (D-100 item 6). The load bench requires each viewer to be sampled at least one deny TTL after its first 200, with at least one deny refresh and at least 20 scored polls, instead of a fixed 60 polls. The README says when to raise `auth.authz.rate` (`docs/documentation-notes.md`).

**Consequences:** Near the default rate, polls slow down but answer. After `v0.8.0`: compare how other Kubernetes UIs and platforms authorise per user, whether they meet the same limits, and whether Snellius's per-object visibility model (D-085) is the cause; tracked in `phase-status.md`, Carry-over.

## D-119 — In secure mode a build's authoriser only narrows SAR (2026-11-18, Phase 7)
**Status:** decided by the author to fix a P1 from Codex's review (`phases/phase-7/reviews/7.5-web-gate-codex.md`, G1); reported to the user the same day. Replaces the 7.3 plan's "a registry authoriser is kept".

**Context:** Opening the gate (7.5) made secure mode serve data. A downstream build that registered its own authoriser kept it in place of SubjectAccessReview, so a viewer could see objects their Kubernetes RBAC does not allow (the bundled example authorises by namespace alone).

**Decision:** Secure mode always builds the SAR authoriser. A registered authoriser becomes a policy over it (`api.Narrowed`): every decision (named, list, batch, full read) needs both to allow; admission and caching stay SAR's. A policy that cannot answer list questions denies them. Local mode is unchanged. Extension helpers (`ViewerOf`, `Visible`) deny everything when given no authoriser in secure mode, including an extension mounted on its own (`Registry.Mounts` without one). A request keeps one full-read answer per authoriser, so one authoriser's answer never stands in for another's.

**Consequences:** A downstream build can restrict what users see further, never widen it. A policy without list support hides everything gated on list permission (for example Pod and Event checks); a downstream build that wants those must answer list questions.

## D-120 — The full read does not cover Events or CRDs (2026-11-19, Phase 7)
**Status:** decided by the author (user away; release approved) to fix the phase review's P1s (`phases/phase-7/reviews/phase-codex.md`, PH2, Q1–Q3).

**Context:** The full-read proof (D-100 item 3) leaves out Events and CustomResourceDefinitions, so it stays cheap. But probe facts (KGWUI-020, the probe check) come from Events, and CRD bundle skew (KGWUI-022, the skew check) from CRDs. A full reader without access to them could see those facts, or see pages change when they changed, against D-085 and D-110.

**Decision:** Under the full read, Snellius also asks cluster-wide `list` on Events and on CRDs (one cached check each). A reader without them gets what a restricted viewer gets for those inputs: no KGWUI-020 and no KGWUI-022 on a CRD, the probe check reads "Not checked", check text and admission do not depend on them, and timestamps follow D-109. Collection status is the exception, as for every viewer: a failing or recovered Events or CRD watch still shows in the check's availability and in `/meta`.

**Consequences:** Full-read `/routes` costs 24 cold checks instead of 22. A full reader needs cluster-wide `list` on CRDs to see CRD bundle skew; the README's RBAC section says so.

## D-121 — Phase 8 is declared policy visibility; Snellius never resolves policy (2026-11-22, Phase 8)
**Status:** accepted (user, 2026-11-23: "Approved"); from (Phase 8 design §12), from the user's Phase 8 brief (2026-11-22) and program P-008.

**Context:** The roadmap promised "the direct, inherited and effective policy for a route, with provenance" and merge and override conflicts. kgateway reports policy status per Gateway, not per route, and never names the winning policy (Phase 8 design §4). Its only per-field provenance is level-local `merge.*` xDS metadata. The user: "Snellius must NEVER become a second implementation of kgateway's policy resolution and translation logic."

**Decision:** Phase 8 shows declared policy (targets, annotations, spec sections) and controller-reported status, each labelled with its source. No code infers attachment, inheritance, precedence, merge, override or conflicts. The term "effective policy" is not used.

**Supersedes:** the roadmap's Phase 8 scope text; D-005's consequence "effective policy must build on policy ancestor status". The rest of D-005 stands.

**Consequences:** "Which policies apply to route R" stays unanswered until the controller reports it (design §10). The gap is raised upstream through the program (U-asks), when the owner decides.

## D-122 — Every policy value carries its source (2026-11-22, Phase 8)
**Status:** accepted (user, 2026-11-23: "Approved"); from (Phase 8 design §3.2; program P-008 point 4).

**Decision:** One of `declared`, `controller-reported`, `controller-reported-contribution`, `inferred`, `unknown`, on every value in the policy model, API and UI. Raw status conditions are `controller-reported` whatever they say. The program's "controller-reported attached" is a relation built only from a current `Attached=True` condition, with source `controller-reported`. Summaries over reported status (worst accepted, has problems) are `inferred`. A later source (such as a registered policy mirror, P-008 point 7) adds a constant, not a field. (Revised after Codex design review #2.)

## D-123 — `pkg/policy` is an exported contract (E7) (2026-11-22, Phase 8)
**Status:** accepted (user, 2026-11-23: "Approved"); from (Phase 8 design §5; program handoff 2026-11-22).

**Decision:** kgwctl Phase 6 imports `pkg/policy` (`Read`, `Relations`, section-aware `Subject`, the source constants) for `describe`. The caller supplies the objects and a target lookup: `pkg/api` passes viewer-scoped ones, kgwctl a `cache.ListOnce` snapshot. The package knows nothing of viewers. This is Snellius's part of E7; route-level xDS evidence comes from xdsview. Changes are additive within a minor.

## D-124 — The runtime policy view belongs to Phase 12 (2026-11-22, Phase 8)
**Status:** accepted (user, 2026-11-23: "Agree, Phase 12"); from Phase 8 design §9; program P-008, P-009).

**Context:** Showing `merge.*` contributions or the runtime filter chain needs Envoy or controller admin access, which the chart forbids (`pods/portforward`, `pods/proxy`), redaction of raw filter config, and xdsview `v0.5.0` (E13). P-009 withdrew comparing the controller's snapshot with the config Envoy accepted.

**Decision:** Phase 12 builds the runtime view and decides access, transport and redaction. Runtime evidence is a separate xdsview-backed result joined on the policy ref, not a field of the Phase 8 model. Phase 12 inherits one rule now: a runtime block is shown only when the viewer may read its full evidence scope (Gateway, routes and every reported policy); otherwise the whole block is withheld, identically whether hidden configuration exists or not (Codex design review #3). Snellius works without xDS (P-008 point 6).

**Supersedes:** in principle 4 and D-006, the Phase 12 (earlier "Phase 9") signal "differences between the controller's xDS snapshot and the config Envoy accepted"; roadmap Phase 12 bullet 2. The rest of D-006 stands.

**Consequences:** Phase 12 = runtime filter chain (E4, E5, E13) plus M-1's optional xDS cross-check. Convergence findings, if any, come later through E14; Snellius stays the owner of findings.

## D-125 — Label selectors are never resolved (2026-11-22, Phase 8)
**Status:** accepted (user, 2026-11-23: "Approved"); from (Phase 8 design §5.3; program M-2).

**Decision:** targetSelectors are shown as written. Snellius never lists the objects a selector matches, since kgateway's choice depends on controller rules such as the global policy namespace. KGWUI-016's zero-candidate diagnostic stays (M-2) and is never presented as attachment. Retires with kgateway#14998 (U6).

## D-126 — Precedence annotations are shown, not evaluated (2026-11-22, Phase 8)
**Status:** accepted (user, 2026-11-23: "Approved"); from (Phase 8 design §5.2).

**Decision:** `kgateway.dev/inherited-policy-priority` and `kgateway.dev/policy-weight` appear as written, with a note that kgateway evaluates them. Policy lists are sorted by namespace and name and say so. This answers the Phase 2 concern "a list without precedence can mislead" (user, 2026-10-23) by not presenting any order as precedence.

## D-127 — Phase 8 adds no policy input to route signals (2026-11-22, Phase 8)
**Status:** accepted (user, 2026-11-23: "Approved"); from (Phase 8 design §6.4).

**Context:** D-087 said Policies would add "inherited policy problems" to the route's traffic-path signal. Without per-route status, deciding that a parent's policy problem affects a route is inference.

**Decision:** Route signals are unchanged in Phase 8. Policy findings stay on the policy (DirectResponse joins them, design §6.5). Revisit when the controller reports per route (U4).

**Supersedes:** D-087's consequence "Policies (Phase 8) adds inherited policy problems to the same signal". The rest of D-087 stands.

## D-128 — M-1's register entry, its conformance status and rule-set selection (2026-11-22, Phase 8)
**Status:** accepted (user, 2026-11-23: "Approved"); from (Phase 8 design §12); answers program open questions 1 and 3.

**Decision:**
1. **M-1 rule 1:** D-020's computed views mirror kgateway route→listener attachment (view A), delegation child selection (view B) and the delegated child's merged matcher, `pkg/kgateway/utils/delegation` `MergeParentChildRouteMatch` (view C), in rule sets `kgw23`–`kgw25` for kgateway 2.3–2.5. View C retires with U10.
2. **Open question 1:** rule 2 is not met for the matcher. The goldens (`pkg/computed/golden_test.go`, `testdata/kgateway-2.{3,4,5}`) are hand-transcribed; delegation cases cite kgateway's translator goldens per tag, but no test loads or compares them. The e2e matrix checks delegation against status only. A conformance test that compares the matcher with the cited upstream goldens per tag is tracked, outside Phase 8.
3. **Open question 3:** selection already goes through the pack (`Hooks.RulesFor`). The core keeps `pkg/engine`'s fallbacks (`rulesets.Select`, `IsVersion`, `ExpectedGatewayAPI`) and `pkg/api`'s Gateway CRD table. Moving them behind the pack is a separate refactor, outside Phase 8.

## D-129 — Parent joins are declared; DirectResponse gains status findings only (2026-11-22, Phase 8)
**Status:** accepted (user, 2026-11-23: "Approved"); from (Phase 8 design §5.3, §6.6), from Codex design review #4 and #9.

**Decision:**
1. "Targeting a parent" joins on the subject's own `spec.parentRefs`, never on status, computed attachment (D-020) or an up-chain walk. A sectioned parentRef relates the Gateway's unsectioned policies and that section's; an unsectioned or port-only one relates only unsectioned policies. A ListenerSet parent adds its Gateway's unsectioned policies (the only two-hop join). Every object on the path must be readable.
2. DirectResponse stays list-only (no ownership, freshness or route attribution change). Its ancestors feed only the policy ancestor findings. Amends D-058 item 6.

**Consequences:** A route whose parentRef names a whole Gateway shows no listener-level policies; the Gateway page does. Finding changes for DirectResponse update `docs/findings.md`, snellius.dev (P-006) and snellius-demo (P-007).

## D-130 — `policy.Read` takes the ancestor guards as a value (2026-11-23, Phase 8)
**Status:** accepted (user, 2026-11-23: "Yes"; sub-phase 8.1); from (Phase 8 design §5.1, §6.4).

**Decision:** `policy.Read(u, interp, g Guard)`. `Guard` carries the install's controller names and two functions, ownership and freshness, which callers build from the guards the policy findings use (`own.BlockFreshness`, `policyAncestors`). `Read` stays pure: no lookups. `pkg/policy` does not import `pkg/health`. A nil function makes no ancestor current. A non-current ancestor carries why: `other-controller`, `not-owned` or `not-fresh` (stale or pending).

**Consequences:** kgwctl (E7) builds a `Guard` too; a zero `Guard` gives verbatim ancestors with none current. The design's "stale" mark reads "not fresh" in the model; UI copy is decided in 8.2.

## D-131 — 8.1 review fixes: per-finding basis for policy ancestors; stricter target checks (2026-11-23, Phase 8)
**Status:** accepted (user, 2026-11-23: "Yes accepted"; sub-phase 8.1, from `phases/phase-8/reviews/8.1-codex.md` #1, #2, #3, #6, #8); amends D-108 item 4, D-130 and design §7 item 4.

**Decision:**
1. A policy ancestor finding (KGWUI-002) rests only on the ancestor it names. A hidden second ancestor no longer withholds the finding about a readable one. This predates Phase 8 for TrafficPolicy. Amends D-108 item 4 for policy ancestors only; route parent findings keep the shared basis, since parent Gateways are install membership (D-107).
2. A target check of "not found" needs `list` on the kind in the namespace and named `get` on the target, so a narrowing authoriser (D-119) gives `unknown` whether or not the target exists. Stricter than design §7 item 4.
3. An ancestor the viewer cannot `get` is never current for that viewer and carries the reason `unreadable` instead of an ownership reason. Extends D-130's reasons.
4. Snellius's judgments about an ancestor or target (current and its reason, summary marker, staleness, linked health) carry source `inferred`, apart from the controller's verbatim conditions (D-122).
5. Collection is checked in the namespace asked, not against the kind-wide aggregate. This also changes two existing callers: KGWUI-013's Service explanations, and KGWUI-003 "parent does not exist", which no longer fires for a parent in a namespace a scoped cache does not read.
6. Until 8.2 adds policy pages, policy links in API responses use the YAML path; detail targets carry a full ref in the policy's namespace. "Has problems" counts a section not found, as KGWUI-016 does.

**Consequences:** A restricted viewer can see more policy 002s than before (item 1) and fewer target verdicts (item 2). kgwctl builds a `Guard` and a `Lookup` with these rules (E7).

## D-132 — A policy ancestor finding's ID hashes its ancestor (2026-11-23, Phase 8)
**Status:** accepted (user, 2026-11-23: option 2, durable IDs; UID rejected after a Codex review, `phases/phase-8/reviews/8.1-ids-codex.md`); amends D-040 for policy-ancestor KGWUI-002 only.

**Context:** D-040 ranked status-only owners among the owners with findings. A hidden ancestor gaining a finding then shifted a readable finding's ID (`reviews/8.1-fix-codex.md`, first P1), against D-085.

**Decision:** A policy-ancestor KGWUI-002 ID hashes the install, the code, the policy (group, kind, namespace, name), the canonical ref of the ancestor whose condition was evaluated (section and port included) and the condition type. Since D-131 item 1 the finding is shown only to viewers who can read the policy and that ancestor, so every hashed value is visible to them (D-059's reasoning). Every other finding keeps D-040's ranks, including route parent KGWUI-002, whose shared basis withholds the set together. The ID uses namespace/name, not the object's UID: a finding names a diagnostic on a named resource, and it keeps its ID when the object is replaced or restored.

**Consequences:** No hidden sibling moves a policy-ancestor 002 ID, and neither does reordering entries for other ancestors. Existing links to these findings change once. Findings with the same install, code, policy and key (ancestor ref, section, port and condition type) get an `#n` ordinal after the first, in status order (`duplicateKeys`, 8.1 fix round 4). So reordering duplicate entries for the same ancestor can swap which finding has which ID.

## D-133 — Target and ancestor judgments need list first (2026-11-23, Phase 8)
**Status:** accepted (user, 2026-11-23: "List before get"); amends design §7 items 3 and 4.

**Decision:** A target check (found, section not found, not found) and an ancestor's currentness are judged only when the viewer may `list` the kind in that namespace, then named `get` as before. Otherwise the check is `unknown` and the ancestor `unreadable`. This keeps the policies list within the per-request check budget: a cold `/policies?limit=1` on the Large world with one policy per route takes 391 checks for a viewer who may list policies everywhere (was 1000, a 503).

**Consequences:** A viewer allowed only by `resourceNames` sees unknown target checks and unreadable ancestors. kgwctl's `Lookup` (E7) asks list before get.

## D-134 — Ownership of a policy's ancestors and targets is install membership (2026-11-23, Phase 8)
**Status:** accepted (user, 2026-11-23: "Yes, membership"); clarifies D-107 for Phase 8, from `phases/phase-8/reviews/8.1-fix2-codex.md`.

**Decision:** Whether a Gateway or ListenerSet belongs to the install is install context (D-107), also when it is a policy's ancestor or target and the policy stays in the install. A hidden change to that membership (a GatewayClass `controllerName`, a ListenerSet's parent Gateway) may change a readable policy's summaries, ancestor marks, target links and ancestor findings. The stricter checks built in 8.1 stay: an ancestor the viewer cannot read is `unreadable` (D-131), and a ListenerSet ancestor needs its parent Gateway readable.

**Consequences:** The byte tests treat these membership changes like the other D-107 changes. No GatewayClass checks are added to policy reads. A KGWUI-002 about a ListenerSet ancestor rests on the ListenerSet and its parent Gateway, and a policy-ancestor KGWUI-002 is shown only when the viewer may both list and `get` by name every object it rests on, matching the policy page (8.2 review #6 and re-review).

## D-135 — A policy ancestor's freshness is judged on Accepted alone (2026-11-23, Phase 8)
**Status:** accepted (bug fix found in sub-phase 8.2; our call, reported to the user); corrects phase-1 design §5.2 item 2.

**Context:** kgateway v2.3.11, v2.4.8 and v2.5.2 write `Accepted=False/Invalid` and `Attached=False/Pending` at the current generation for a policy they reject. `own.BlockFreshness` treated Pending on any condition as a pending block, so a rejected policy raised KGWUI-003 "Not yet processed" instead of KGWUI-002, and the policies API counted it as not current. Phase-1 design §5.2 item 2 assumed the Pending defaults exist only before translation; that holds for `Accepted`, not for `Attached`.

**Decision:** A policy ancestor block is pending only when `Accepted` is missing, Pending or Unknown, and stale only when `Accepted` describes an older generation; a Pending `Attached` neither makes it pending nor counts as a problem. An `Attached` condition older than the policy's generation is ignored: no attachment evidence, no problem, no KGWUI-002 (8.2 review #5 and re-review). Gateways, listeners and routes keep `BlockFreshness` (kgateway writes Pending only on policy ancestors). The model's non-current reason splits into `stale` and `pending` (amends D-130); `not-fresh` remains only for a `Guard` without a freshness function.

**Consequences:** Rejected policies raise KGWUI-002 on every supported version; accepted policies with a Pending `Attached` no longer raise KGWUI-003. `explore.StatusTrueFor` counts an Accepted policy whose `Attached` is Pending. `docs/findings.md` and snellius.dev follow in 8.3.

## D-136 — Policy links open the policy detail page (2026-11-23, Phase 8)
**Status:** accepted (user, 2026-11-24: "accept"; sub-phase 8.2); replaces D-131 item 6's interim YAML links.

**Decision:** Every policy link in API v1 responses is the policy endpoint path `/api/v1/installs/{install}/policies/{group}/{kind}/{ns}/{name}` (segments path-escaped, `-` for the core group), so a shell routes it without `/meta` (8.2 review #8); `/meta` `views` lists the policy kinds. Wherever a policy link appears (list rows, subject relations, findings, diagnostics, finding details) it is present only when the viewer may `get` the policy by name; otherwise rows and relations omit it and findings carry `"none"` (8.2 review #3 and re-review). This changes existing `link` values (findings, diagnostics, finding details, the policies endpoints), not only adds fields.

**Consequences:** Ten API goldens change (link values; `/meta` views). A downstream shell older than 8.2 does not know the new link value and shows policy refs without a link; the 8.3 upgrade notes say to upgrade the shell with the backend. A client that followed a policy's `yaml` link from those responses now gets a detail link; the YAML stays reachable from the detail page and the install-scoped YAML path.

**Consequence (2026-11-25, 8.4):** A policy link is the policy detail path only when the policy belongs to the linking install (owned or listed) and the viewer may `get` it by name. A policy that a route references from another install gets a YAML link (phase review finding 2).

## D-137 — An authorization outage may answer 503 to any viewer (2026-11-24, Phase 8)
**Status:** accepted (user, 2026-11-24: "Record an exception"); from `phases/phase-8/reviews/8.2-fix-codex.md`; an exception to D-085 next to D-112's size-limit exception.

**Context:** When a Kubernetes access check fails (the API server or a downstream authoriser returns an error, not a denial), the request answers `503 authz-unavailable`. Which checks a request runs can depend on objects the viewer cannot read, through the findings projection and the order of base and downstream authorisation (Phase 7). During such an outage, 503 instead of 200 or 404 can therefore reveal that a hidden object exists. Three review rounds each closed one path and found the next.

**Decision:** An authorization outage is an availability failure, not a visibility result. A response may become 503 whenever a check fails, including a check that a hidden object triggered. With every check answering, a hidden object never changes bytes or status (D-085 holds). Cheap orderings that avoid needless checks stay: a policy the downstream authoriser denies gets no SAR, and a named check runs before any broader probe where that is cheaper.

**Consequences:** No further work closes outage-only paths. A test shows that with all checks answering, hidden and downstream-denied policies change nothing on the policy list, policy detail and subject details. Reopen if a viewer can cause check failures on purpose.

## D-138 — `policy.Relations` owns the list-only rule (2026-11-25, Phase 8.4, amends D-123)
**Status:** accepted (8.4 stabilization; phase review finding 5)

**Context:** D-129 keeps a list-only kind's ancestors, such as DirectResponse's, out of subject relations. `pkg/api` applied that rule before it called `policy.Relations`, so a kgwctl caller that followed the README got an `attached-on-ancestor` relation the API never returns.

**Decision:** `policy.Inputs.ListOnlyKinds` carries the caller's list-only classification, and `Relations` makes no `attached-on-ancestor` relation for a policy of those kinds. Nil means no kind is list-only. The API passes its served list-only kinds and drops its own filter.

**Consequences:** Every consumer gets the same relations from the same inputs. The field is additive within the minor (D-123). The README's one-shot caller example names the field.

## D-148 — Detail pages: section cards, a sticky section nav and one reading order (2026-11-28, UI round 0.9.2)
**Status:** proposed (owner chose the layout; design awaiting approval)

**Context:** Detail page sections are plain headings at body size, so users cannot tell them apart, and policies come before rules. From 1600 px some sections move to a right-hand column, so the order depends on window width. Long rule lists push later sections out of view.

**Decision:** Every detail page shows its Overview as section cards in one column, in a fixed order by group (Where it sits, Status, What it does, Runtime, What acts on it, Related), with a sticky left nav that lists the sections with counts and highlights the current one. The right-hand column is folded into that order. No tabs per section and no collapsing. Design: `docs/phases/ui-0.9.2/design.md`.

**Alternatives:** one tab per section (Ctrl+F finds only the open tab); full-width collapsible bands with a jump bar (Codex's pick; weaker location signal); keeping the right-hand column (the hierarchy leaves the top and the order changes with width).

**Consequences:** Ships as `v0.9.2`, before Phase 9. Core pages stop using the two-column layout; `DetailColumns` stays exported for downstream builds. The Runtime group is where xdsview information lands in later phases. The Phase 9 branch uses D-139 … D-147, so this entry takes D-148.

## D-149 — The local MCP host is a downstream CLI build; remote MCP no longer waits for it (2026-11-29, roadmap, amends D-089)
**Status:** accepted (user, 2026-11-29)

**Context:** D-089 put the local stdio MCP in kgwctl, before the remote MCP on Snellius. The program's edge E10 and kgwctl D-023 put the local stdio host in a downstream CLI build on kgwctl `pkg/cli` instead.

**Decision:** Point 2 of D-089 changes: the local stdio MCP is hosted by a downstream CLI build on kgwctl `pkg/cli`, not by public kgwctl. The remote MCP on Snellius no longer waits for the local form. The shared read-only tool set stays a Snellius package that both hosts use (D-089 point 1).

**Consequences:** The roadmap's MCP milestone lists the remote MCP on Snellius as its public form. Points 1, 3 and 4 of D-089 stand.

## D-150 — E16 ships first as a library-only minor, `v0.10.0` (2026-12-04, bundle library design)
**Status:** accepted (owner, 2026-12-04, with design r8 and the plan) (owner, 2026-11-29: a library-only minor before the bundle-mode UI; owner 2026-12-04: `v0.10.0`, Phase 9 becomes `v0.11.0`)

**Context:** kgwctl Phase 4c.4 needs the Snellius engine to run once on a support bundle (edge E16, snellius#74). The owner wants the library before bundle mode, which comes after Phase 9. kgwctl's design guessed `v0.11.0`, assuming Phase 9 ships first. The Phase 9 design, not yet approved, names `v0.10.0`.

**Decision:** The bundle library ships alone as `v0.10.0`, the next minor after `v0.9.3`, with the snellius#79 fix. No UI, no API endpoint and no bundle-mode authorization. Design: `docs/phases/bundle-library/design.md`.

**Alternatives:** wait for Phase 9 and tag `v0.11.0` (kgwctl 4c.4 waits weeks for a small change); a patch tag (the release adds exported API, so it is a minor).

**Consequences:** Phase 9 ships as `v0.11.0`; its design's "Ships as" line changes when it is approved. The exported contract is listed in design §14.

## D-151 — Shared snapshot transforms; private offline assembly; one kgwbundle importer (2026-12-04, bundle library design r2)
**Status:** accepted (owner, 2026-12-04, with design r8 and the plan); amended in r2 after `phases/bundle-library/reviews/design-codex.md` #9

**Context:** An offline run needs the same snapshot facts a live one-shot gives: Pod and Deployment selection, Service, EndpointSlice and Event facts, CRD metadata and fingerprint. Those transforms are unexported in `pkg/cache`. r1 exported `cache.Assemble`, whose contract is not settled and which no consumer needs. `ListOnce` returns transformed facts, so a plain-input caller cannot build its input from it.

**Decision:** The transforms move to `internal/cachefacts`, used by the informers and by offline assembly. Assembly is unexported in `pkg/offline`. `pkg/offline` holds the input, the run, the result and the comparison, with no archive import. `pkg/offline/frombundle` is the only package that imports kgwbundle. The tagged contract is `pkg/offline`, `frombundle.Input` and the comparison key; `Access.NotCollected`, `ModeOffline`, `AvailNotCollected`, `Offline` wiring fields and `Finding.CompareKey` are exported wiring, not contract.

**Alternatives:** an exported `cache.Assemble` (r1; unsettled contract); `ListOnce` over client-go fake clients (test fakes in production; they ignore the Events field selector; an error cannot say "not collected"); one `pkg/bundle` (clashes with kgwctl's `pkg/bundle`); building facts in `pkg/offline` (copies the transforms).

**Consequences:** The transform move keeps the existing cache tests and fingerprints unchanged. A boundary test keeps kgwbundle in `frombundle` and client-go clients out of `pkg/offline`. A plain-input caller lists raw objects itself. (r8) `v0.10.0` has no overlay support; overlays come with kgwctl Phase 5 as an additive API change with their own design note (design §10).

## D-152 — Positive evidence kept; absence only from proven-complete listing domains (2026-12-04, bundle library design r2)
**Status:** accepted (owner, 2026-12-04, with design r8 and the plan); amended in r2 after review #3, #4, #10, #11

**Context:** kgwbundle `v0.2.1` records no list outcome: an empty resource list writes no item, so "no record" can mean "none" or "not listed" (kgwctl Phase 4c design §5.2). kgwctl D-037 and D-040 say missing data never reads as clean. r1 dropped usable objects of incomplete lists, folded three namespace domains into one bound, missed several manifest clipping counters, and replayed failed discovery as "not served".

**Decision:**
- Objects from usable items always enter the snapshot. Completeness only decides whether absence means "none".
- Three domains stay apart: the resource bound (`-n`, never a filter), per-input listing domains, and per-install discovery scope.
- A manifest is whole only when every omission counter (including `WorkloadNamespacesOmitted`, `InstallsOmitted` and the discovery-scope counters) is 0, `MemberLimit` is present with no refusals, it is not truncated, finalization is `complete`, and `Metadata(ManifestFile).Clipped` is false.
- Complete in `v0.2.1`: a validated workload `List` file per namespace; Namespaces only for a proven population; a resource kind with at least one record, all usable, in a whole manifest with the `resources` collector `ok`; proxy Pods when the inventory is valid, `ok`, reconciled with the listed replicas, and only in its own domain.
- Discovery maps client-free to served, absent or unknown per group version. The engine resolver falls back per resource within an answered group version, as `kinds.Resolve` does; unknown kinds stay in the served list with lists not collected and lower-version objects visible. The reference Catalog is built separately, with unknown groups unknown (r3, review N6).
- A not-collected input gives `AvailNotCollected`, not KGWUI-008.
- (r3, review N5; r4) Every observation keeps its source and list. Two observations of one object are one object when both carry a non-empty UID and `resourceVersion` and these are equal. When either tuple is empty, as in Namespace files with only name and labels, they are one object only if their content is equal; differing content is a conflict. Every branch that touches a conflicted object reads "could not check". An observation from another read never enters a population that a different list declared complete. Workload list items must have the expected kind, namespace, a name and a UID, without duplicates.
- (r5, review r4 #3; r6) A time-filtered list is `Filtered`, never `Complete`, with its filter in the listing domain (`List.Since`). Events lists are filtered by `Window.Since`, so an empty one never proves "no Events". (r7, review r6) The record-status mapping applies first (`denied` → `Denied`, `failed` → `Failed`, and so on). Only a usable record then passes the workload item checks (kind, namespace, name, UID, no duplicates); a usable record that fails decode or these checks is `NotCollected` and keeps no item.
- (r8, review r7) Every observation is a read; `v0.10.0` has no overlay support. The overlay rules of r6 and r7 are removed. Overlays come with kgwctl Phase 5, with a design note that settles status invalidation, detection from read against overlay copies, install identity for overlay-only objects, and `Pinned` matching (design §10).
- (r4) The ownership edges of r3 are moved to the promotion requirements (design §7.3); no decision in `v0.10.0` uses them.

**Alternatives:** treat a served registry kind as empty when the `resources` collector is `ok` (relies on writer behaviour the bundle does not record; open question 1); read the recorded "cluster access" result (mixes capture-time evidence into the recompute); keep the last observation of a duplicated object (hides disagreement).

**Consequences:** On `v0.2.1` bundles, conclusions over kinds with no objects read "could not check". Design §11 proposes list outcomes to kgwctl.

## D-153 — One offline run, evaluated in offline mode, with one assessment (2026-12-04, bundle library design r2)
**Status:** accepted (owner, 2026-12-04, with design r8 and the plan) (owner input 2 on snellius#74; kgwctl Phase 4c design §7); amended in r2 after review #5, #7, #8, #9

**Context:** Holds and grace periods decide over time; history branches count growth or Event deltas. r1 classified results after `Compute` and exported the raw model, so a renderer could show green where the result said "could not check". r1's four check classes did not describe real branches.

**Decision:** An offline run fixes `Now` and the clock at the manifest end, uses a fresh engine and computes once. `engine.Config.Offline` carries offline mode into `health.Evaluate`. Each registered check has an unexported branch matrix entry: decide-now or could-not-check, with prerequisite, positive evidence and unknown path. A decide-now branch marks the subjects it assessed. Any could-not-check branch, any check without an entry (every downstream check), and any pending or holding result never reads clean, and the roll-up never reads an offline install as healthy. No raw model is exported. (r3, r4) The fail-closed rewrite applies per branch inside `health.Evaluate`, before a check's output is stored for dependent checks and before roll-up, also where live code returns OK with no findings (`backend status` on an empty Backend set, `status progress` without 003 warnings, a fresh 024 release state). Offline, `RollUp` does not ignore not-available results: any could-not-check result makes the install `unknown`.

**Alternatives:** classify after `Compute` (two assessments); export the class metadata for downstream checks (unsettled; no consumer needs it); use creation times as first sight (not proof for a hold).

**Consequences:** A test requires a matrix entry for every registered check and code. Live behaviour does not change.

## D-154 — Comparison per finding on a comparison key (2026-12-04, bundle library design r2)
**Status:** accepted (owner, 2026-12-04, with design r8 and the plan); the owner confirmed that equality compares severity and the reason token, not facts (design §17 question 4) (owner input 1 on snellius#74; kgwctl Phase 4c design §7); amended in r2 after review #1, #2

**Context:** A bundle holds the check report from capture time, in kgwctl's schema. r1 cleared a recorded finding when its check decided as a whole, but one check can decide one branch or subject and not another (KGWUI-024 `withheld` and `released`; KGWUI-023 with a missing route list). Finding IDs rank siblings, so an ID can move to another condition.

**Decision:** Recorded and recomputed findings stay in separate lists. Matching uses a comparison key: install, code, branch, subject and a meaning key, computed before IDs are ranked. Equality is severity plus a reason token. (r3, reviews N3, N7) The producing branch sets both as explicit fields (`health.Finding.Compare`), never parsed from rendered text; 021 keys on the live subjects (the controller Deployment, or the Gateway for proxy rollouts). (r4) A recorded finding clears only when its exact key (code, branch, subject, meaning key) was assessed in this run. A recorded entry without enough identity is undecided, never cleared; legacy reports match on install, code and resource only for 005 and the controller case of 021 (design §8.1). Every other code is undecided in `v0.10.0`. (r5, review r4 #4; r6) A legacy match with the same severity and no recorded reason token is undecided offline, because its reason cannot be compared. There are four classes; r5's fifth class is dropped. The caller supplies recorded findings. The `Unestablished` link and the 004 first-parent rule return with their promotions.

**Alternatives:** match on finding ID (moves between siblings); check-wide clearing (r1); Snellius parses kgwctl's report (couples Snellius to another tool's schema).

**Consequences:** kgwctl reports should record the comparison key (design §11). Until they do, most recorded findings read undecided.

## D-155 — No cross-read join in `v0.10.0`; writer fields proposed (2026-12-04, bundle library design r2, amended r4)
**Status:** accepted (owner, 2026-12-04, with design r8 and the plan); the §11 request is filed as [kgwctl#24](https://github.com/DuncanDoyle/kgwctl/issues/24); amended in r2 after review #6, #10; in r3 after N4; in r4 after `reviews/design-codex-r3.md` #5

**Context:** Checks join metrics with objects, and routes with Services and EndpointSlices. In `v0.2.1`, `capturedAt` is staging time, not read time, so a bundle gives no defined path to a read window. r2 and r3 tried a tolerance on the capture span and a positive-only KGWUI-024 rule; both still needed an ownership chain and a time mapping the format does not record.

**Decision:** No decision in `v0.10.0` joins separate reads in time. `Observation.Observed` and `List.Observed` stay zero for `v0.2.1` bundles, and the join tolerance and controller-metrics input leave the API until the branches that need them are promoted. Design §11 proposes, as one `cross-repo` issue after owner approval: list outcomes with list IDs that keep `denied`, read windows per list and item, label and redaction provenance, install completeness, comparison data (key and reason) in the check report, and typed recorded findings.

**Alternatives:** a tolerance on the capture span (r2, r3; still no read window, and staging times are not reads); trust `capturedAt` as read time (it is not).

**Consequences:** KGWUI-024 and every other cross-read branch reads "could not check" until a promotion minor after the writer fields land.

## D-156 — `walk` observes each informer's access once (2026-12-04, snellius#79)
**Status:** accepted (owner, 2026-12-04, with design r8 and the plan) (kgwctl request); amended in r2 after review #13

**Context:** `(*Cache).walk` reads an informer's access for `Access`, then again for `Synced`. An informer that syncs in between gives `Synced` true while its kind still reads loading. kgwctl hit it in CI. Present in `v0.9.0` … `v0.9.3`.

**Decision:** Observe each informer's access once per walk and derive both values from it, for served kinds, Pods and Deployments. `Synced` comes from each required informer's observed state, not from the aggregate `Access`, which can hide one.

**Alternatives:** document the race (consumers rely on one pass being consistent).

**Consequences:** Ships in `v0.10.0`. Tests: a flipping `HasSynced`; a scoped or multi-selector input with one denied and one loading informer; list mode with a failed required informer; `Snapshot` and `Fingerprint` each on their own walk.

## D-157 — `v0.10.0` ships the framework and decides only KGWUI-005 and the controller case of KGWUI-021 (2026-12-04, bundle library design r2, amended r3 and r4)
**Status:** accepted (owner, 2026-12-04: option A of design §17 question 1); changes kgwctl 4c.4 acceptance. Earlier forms: parent ruling after `reviews/design-codex.md` (r2) and after `reviews/design-codex-r2.md` (r3).

**Context:** Three review rounds found P1s in every branch that needs an ownership chain checked at assignment time, a time join across separate reads, or labels that redaction may have rewritten (`reviews/design-codex-r3.md` #1–#6): KGWUI-004, 023, 024 and the proxy case of 021. A `v0.2.1` bundle cannot prove these: read windows, list outcomes, label provenance and install completeness are future writer fields. Patching branch by branch did not converge.

**Decision:** `v0.10.0` ships the framework: assembly with provenance and conflict handling, coverage, fail-closed per branch, comparison on exact keys, the result model, and the snellius#79 fix. It decides only branches that need no ownership chain, no cross-read time join and no label-based proof: KGWUI-005 and the controller case of KGWUI-021, both on the controller Deployment of an install listed in `Input.Installs` (from the manifest, or declared by a plain-input caller; design §6.2). (r5, review r4 #1, #2; r6) Both decide only from current status (`metadata.generation > 0` and `status.observedGeneration == metadata.generation`); `spec.replicas: 0` may decide 005 from spec alone, and a stale `ProgressDeadlineExceeded` never decides. The controller case of 021 decides only with the built-in `process.Kube` source; with a pack's own process source it reads "could not check", because that source says Deployments are not authoritative for its processes. Everything else, including 004, 023, 024 and the proxy case of 021, reads "could not check". Each of those is promoted in a later additive minor once kgwbundle carries the design §11 writer fields, with its own design note and Codex review. Design §7.3 keeps the promotion requirements, including the r2 and r3 findings. The "cleared offline" acceptance case uses 005.

**Alternatives:** keep 004, 023 and 024 positive with further proof work on `v0.2.1` data (r3's scope; more rounds, a later tag, and still mostly "could not check" on real bundles); model every branch now (r1).

**Consequences:** kgwctl 4c.4's acceptance cases for 004, 023 and 024, its skew case, and parity on those codes cannot pass on `v0.10.0`. kgwctl amends its acceptance or waits for the promotion minors. Promoting a branch is additive; narrowing what decides is a decision entry.

## D-158 — `v0.10.0` claims completeness only for the inputs its decisions read (2026-12-04, bundle library step 4)
**Status:** accepted by the parent during implementation; owner approval relayed by the program session on 2026-12-09, to be confirmed by the owner directly at the release gate. Narrows design §5.3 and §13.1, in the same direction as D-157.

**Context:** Two Codex rounds on step 4 (`phases/bundle-library/reviews/step4-codex.md`) found five, then three, P1s in the completeness rules for resource kinds (`resources/`) and the proxy inventory: namespace-list denials at the exact list path, scope taken from another version of the kind, aggregated exclusions, duplicate replica rows. Each fix exposed another case. No `v0.10.0` decision reads these populations: KGWUI-005 and the controller case of 021 read the controller Deployment from `install/` and `workloads/` (design §6.2).

**Decision:** In `v0.10.0`, completeness is claimed only for workload lists (Pods, Deployments, Services, EndpointSlices), Namespaces, and Events (`Filtered`, never `Complete`). Resource kinds, the proxy inventory and CRD metadata are never complete: their lists read `NotCollected` with the note "completeness not evaluated in this release", and snapshot access to them is not OK. Usable `resources/` members whose object matches its path, and whose own group version usable discovery serves, stay observations. CRD metadata is a coverage note only. The completeness rules, with the review findings, move to the promotion requirements (design §7.3) and land with the first promotion that reads those populations.

**Alternatives:** keep fixing the rules case by case (rejected: not converging, and nothing in this release reads the result).

**Consequences:** kgwctl's coverage view shows Gateway API resources as observed but not complete on every `v0.10.0` bundle. Format 0 bundles keep no resource observations, because nothing proves their versions. Step 4 shrinks: the removed completeness code is not shipped.

## D-159 — Offline threat model: buggy or partial writer output, not a hostile bundle (2026-12-04, bundle library step 5 and Q8)
**Status:** accepted by the parent during implementation; owner approval relayed by the program session on 2026-12-09, to be confirmed by the owner directly at the release gate. Item 6 is superseded by D-160.

**Context:** Step 5's seven Codex rounds and the Q8 review kept finding inputs that could clear a recorded finding, each crafted by hand: `-0.0` against `0`, a fractional `json.Number`, an `int32` overflow, an `items` array inside a single object, `.nan`. A bundle is one archive. It also holds the check report that the recorded findings come from, so whoever can craft its objects can also delete a recorded finding. No offline rule can protect a comparison against the author of the bundle.

**Decision:**
1. **In scope.** Offline runs defend against writer output whose gaps are observable: a cut, filtered, denied, failed, truncated or refused read, a member that does not decode, and copies of one object that disagree. Within the affected evidence domain (the list, or for the controller branches the Deployment copies of that namespace, design §6.2), such output never reads as complete, healthy or cleared (design §1). A read that failed without writing a copy leaves an independent read free to decide.
2. **Producer guarantee relied on.** For the fields a decision reads, a usable member holds the API server's response for that object, unchanged except for documented redaction and documented projections (such as Namespace files that hold only name and labels; kgwbundle evidence and redaction rules). An omission that leaves bytes identical to a valid API response, such as a field dropped from every copy, is not detectable offline; it is a writer bug for kgwctl to prevent, not a library rule.
3. **Out of scope.** A bundle crafted to deceive. Its author also controls the check report that recorded findings come from, so no offline rule protects the comparison. Integrity is the reader's job (`kgwbundle.Read`, including how it decodes YAML numbers) and the job of how the bundle was obtained.
4. **Two general rules** cover malformed encodings at Snellius's first decode of the reader's output, for bundle and plain input alike (design §5.4, §10): (a) an observation of a kind assembly converts is evidence only when every value at a path the typed schema knows reads back unchanged through raw → typed → raw, with null, empty and zero counted as absent and unknown paths ignored; the JSON read-back must also reach a fixed point; (b) an observation that is unusable for any reason keeps its UID as a claim that conflicts every other copy, recovered from the raw payload when the evidence gate rejects it, and where no bounded recovery is possible its list is not complete.
5. Findings that need a crafted encoding are out of scope for `v0.10.0` unless they break rule 4.
6. **Clean-capture gate (amended during Q8).** Routing every rejected copy to its namespace kept leaking at the edges (Q8 reviews r4–r6). So 005 and the controller case of 021 decide only on a clean capture: a whole manifest (except `InstallsOmitted` alone), no member unlisted, refused, uncommitted, rejected or unusable anywhere, usable discovery, no observation dropped at normalization, and no conflicted object. Any observable gap anywhere makes both branches read "could not check" for every install. Coverage and observations are reported as before.

**Alternatives:** keep patching each crafted case (rejected: not converging, and it buys no protection against an author who controls the recorded findings).

**Consequences:** kgwctl and Snellius bundle mode should state that offline results are only as trustworthy as the bundle's origin. A signed or checksummed bundle is a kgwctl topic, not a library one.

## D-160 — Structured rejections and a controller-scoped evidence rule (2026-12-05, bundle library phase review)
**Status:** accepted (owner, 2026-12-05: "Approve"); implemented in planned sub-phase B.1 (`phases/bundle-library/phase-B.1-brief.md`).

**Context:** The phase review (`phases/bundle-library/reviews/phase-codex.md`) found three false "cleared offline" paths and one design cost. All of them come from turning rejections into note text and fake observations and parsing them back. The design cost: the whole-capture gate of D-159 item 6 blocks valid captures such as `writer/outside-bound`, and lets coverage wording decide.

**Decision:**
1. `frombundle` and plain-input assembly record each rejection as one structured value: the reason, the affected listing domain, and any recoverable UID. Coverage notes, list completeness, conflict claims and the decision rule are all derived from these values. Nothing parses note text.
2. 005 and the controller case of 021 decide when the evidence domain of the selected controller Deployment is clean. That domain is: its qualifying read, every copy of a Deployment in its namespace, the requested reads of that namespace, and any manifest gap that could hide such a copy. Gaps outside that domain stay in coverage and do not block.
3. A check with no enabled branch offline does not run; it reads "could not check".
4. This supersedes D-159 item 6. D-159's threat model and its two general rules stay.

**Alternatives:** keep the whole-capture gate and patch the three paths (rejected: the review shows the duplication is the cause); ship `v0.10.0` with no decisions (rejected by the reviewer and by kgwctl D-041, which needs the 005 "cleared offline" case).

**Consequences:** `v0.10.0` waits for B.1 and its review. Valid captures with unrelated gaps decide again.

**Amendment (owner, 2026-12-05):** the rejection crosses from frombundle to `offline.Run` as exported API: `offline.Rejection`, `offline.Domain` and `Input.Rejections` join the tagged contract (design §4.1, §6.4.6). Adapters that rebuild an `Input` must keep `Rejections`.

## D-171 — Request-free reads for a given authority (S5r) (2026-12-23, API seams design)
**Status:** accepted (owner, 2026-12-24)

**Context:** A program that loads a snapshot itself, such as a CLI or a test harness, wants the results the API shows a given caller. Every permission decision goes through `*http.Request` today: the `Authorizer` interfaces take one, and the full read applies only when the request carries the commit wrapper's state. The functions that build the results (`findingRow`, `wireEvidence`, `routeDetail`, `routePaths`) are unexported. The full-read resource set is built by an unexported type in `pkg/app`.

**Decision:**
1. `pkg/api` exports `Authority`, with `MayGet`, `MayList` and `MayReadAll`, each taking a context. An unexported adapter answers the API's questions from it, as the SAR authoriser does. The named-get scan is off by default; `(*Reader).WithNamedGetScan()` turns it on, to match a server run with `--authz-named-get-scan` (owner, 2026-12-24).
2. The equivalence guarantee covers authorities that `Authority` expresses: list, named get and full read per caller. It does not cover a server that narrows SAR with a per-object policy (`api.Narrowed`, used only when a downstream build registers its own authoriser). Such a server can show less than the `Reader` shows for the same grants. The owner deferred an object-level veto (2026-12-24).
3. One internal package owns the reference checks and normalisation (unmapped kinds, overlong names, bad namespaces, cluster-scoped kinds). The SAR authoriser and the adapter both call it. The view applies the same object checks before it accepts a prefetched population answer. This corrects existing HTTP behaviour: a too-long object name is no longer admitted through a prefetched list answer. The owner acknowledged this correction on 2026-12-24. It is not a release-note item. A test comparing the adapter with `sar.Authorizer` over one fake checker is an acceptance criterion. It injects failures on one named permission question, with fresh checker and cache state per run.
4. `pkg/api` exports `Reader`, built by `NewReader(opts ...HandlerOption)`, with `InstallSummary`, `Findings`, `FindingDetail` and `RouteDetail`. Each takes a publication, an install ID and an `Authority`, and returns the existing exported result type. `ErrNotSynced` and `ErrNotFound` match the API's 503 and 404. An authority error is returned, never a partial result. Error equivalence covers only the permission questions the requested operation needs: a successful single summary equals its `/installs` entry whenever `/installs` succeeds, and another install's authorisation failure, which makes `/installs` answer 503, does not block reading the requested install. The owner chose this per-operation scope over endpoint-wide failure equivalence (2026-12-24).
5. Results are safe as Go values, not only as JSON (owner decision, 2026-12-23). Each read builds its result with the handler's shared builder, encodes it with the exact encoding the API writes, and decodes it into a fresh value of the exported result type. The caller gets what the HTTP API sends, by construction: no `json:"-"` field, slice storage and capacity independent of hidden source entries (ordinary decoder allocation, no clipping pass), nil for an absent or fully hidden `omitempty` collection, and no memory shared with the publication. Every result type decodes from its own JSON today, so nothing is withheld. Evidence is decoded by the exact `kind` member of the top-level JSON object (a `"Kind"` member is an ordinary field): a recognised kind uses its existing schema, an unknown string kind keeps its raw payload, and a representation that fails to decode returns `ErrEncoding`. A custom evidence type that reuses a recognised kind and adds fields is unsupported: its extra fields are not kept. Numbers in `any` fields decode as `json.Number`, as the `FilterDTO.Config` doc comment says. An encode or decode failure returns `ErrEncoding` and no result. The cost is one extra encode and decode per call, estimated at a few milliseconds at most, which suits a CLI or a local server.
6. The handlers and the `Reader` call the same unexported functions, including the route-kind gate, the finding row loop and the affected-object selection. Only the way the view is built differs. The `Reader` uses a small adapter: it masks the audit note in the caller's context, installs fresh state with `withAuthzState`, and builds the view with the existing constructor. It never touches an enclosing request's bookkeeping. Each `Reader` call uses its own path memo, because independently built publications can share every memo key and still differ.
7. `pkg/auth/sar` exports `NewKinds(served, catalog) Kinds`, the full-read resource set moved from `pkg/app`. A nil catalog acts as the zero catalog.
8. No exported name changes. The seams ship as `v0.11.0`, and Phase 9 becomes `v0.12.0` (owner, 2026-12-24). The work lands in two pull requests, S8 (D-172) first. Design: `docs/phases/api-seams/design.md` (r7).

**Alternatives:** change `Authorizer` to take a context instead of a request (rejected: it breaks every implementer). Copy the filtering into a library package (rejected: two paths drift, and a drift shows more than the API). Export `view` (rejected: far larger surface). Add an object-level veto now (deferred by the owner: the public build never narrows, and it adds a second interface). Copy each result field by field, with a capacity clip (design r3, replaced by the owner: it needs a complete type inventory and still left differences from the wire, such as nil against empty).

**Consequences:** The four result types become a library contract as well as wire output. A later result type that does not decode from its own JSON fails the round-trip test. The library offers secure-mode results only, and asks list questions one at a time. An equivalence test holds the library and the API to the same output for the same caller, and a second test holds the adapter to the production SAR authoriser.

## D-172 — Synchronous audit write (S8) (2026-12-23, API seams design)
**Status:** accepted (owner, 2026-12-24)

**Context:** A program that must know an audit record reached its sink cannot use `(*Logger).Emit`. It queues without blocking and drops on a full queue or a stopped writer. The schema 1 encoder `attrs` is unexported.

**Decision:** `pkg/audit` exports `(*Logger).EmitSync(ctx, rec) error`. It stamps the record as `Emit` does, writes it now through the logger's own handler and encoding, and returns the sink's error. A level that is off writes nothing and returns the new `ErrLevelDisabled`. It works before `Run` starts. Once `Run` has stopped, it writes nothing and returns the new `ErrStopped`, because the owner may then close the writer. `Run` waits for a synchronous write in progress before it returns, through a mutex that `Emit` never takes. The guarantee holds from the moment `Run` returns: while it drains, `Emit` already drops and `EmitSync` still writes. For a disabled record on a stopped logger, `ErrLevelDisabled` wins. `write` and `EmitSync` share one unexported write function, so the counters and the encoding stay the same. `Emit`, `Summarize` and `Collapse` do not change.

**Alternatives:** export `attrs` or an `Encode(io.Writer, Record)` function (rejected: a second writer outside the logger would bypass its counters and server name). Give `Emit` an error result (rejected: breaks callers and the non-blocking rule).

**Consequences:** A synchronous line may come before records still in the queue. `EmitSync` blocks on the sink, so the HTTP path keeps using `Emit`.
