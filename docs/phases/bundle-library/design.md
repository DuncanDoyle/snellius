# Bundle library (E16): Design

**Status:** r3, draft. r1 went to the Codex design review (`reviews/design-codex.md`, 13 findings, all accepted). r2 went to the re-review (`reviews/design-codex-r2.md`, N1–N8 plus partial items). r3 takes them and the amended parent ruling D-157. Awaiting owner approval. Calls marked (our call) are open to change.
**Date:** 2026-12-04
**Base:** `91e7d1c` (main after #77; the design adds no code)
**Edge:** E16 (program file at kgateway-tooling `386d436`); asks from [snellius#74](https://github.com/DuncanDoyle/snellius/issues/74) and kgwctl Phase 4c design r5 §2 DD-1, §5.2, §7 (kgwctl D-037 … D-040)
**Ships as:** `v0.10.0`, a library-only minor (D-150)
**Decisions:** D-150 … D-157 (§15)
**Code refs:** `file:line` at `91e7d1c`; kgwbundle at `v0.2.1`.

## 1. Intent

A support bundle is one capture of a cluster. kgwctl writes it, and `kgwctl bundle analyze` reads it. Its Phase 4c.4 ("offline recompute") needs the Snellius engine to run once on a bundle, with no cluster. Later, Snellius bundle mode shows a bundle in the UI.

This release gives other Go programs that engine run as a library:
1. Read a bundle through `github.com/DuncanDoyle/kgwbundle` `v0.2.1`, or take plain observations, and run the engine once under the offline rules.
2. Decide only what one snapshot provably decides (D-157): KGWUI-004, KGWUI-023 as "corroborated, not established", KGWUI-024's positive withheld signal, KGWUI-005 and KGWUI-021. Every other branch reads "could not check".
3. Return the recomputed results apart from the findings recorded at capture, and classify the differences per finding (§8).

It also fixes [snellius#79](https://github.com/DuncanDoyle/snellius/issues/79) (§12).

### Not in this release
- No UI, no API endpoint, no upload, no bundle-mode authorization. These come in bundle mode, after Phase 9.
- No config dump analysis. Listener evidence stays with kgwctl and xdsview (kgwctl §6.4). Route joins and convergence read `unknown` (E14).
- No controller logs, proxy stats or `clusters.txt` as decision inputs (§6.3).
- No new kgwbundle fields. §11 proposes them; nobody files them before the owner approves.
- No offline opt-in for downstream checks. They read "could not check" (§7.1).

### Anti-goals
- **Missing reads as clean.** Data that is absent, denied, cut, conflicting or not proven complete never reads as an empty list, a passing check, a healthy install or a cleared finding.
- **A hold matures by time.** One snapshot never proves a finding that needs time. The clock never advances.
- **Recorded and recomputed in one list.** They stay apart.
- **Two assessments.** The library publishes one result. No exported model can read green where the result says "could not check".
- **A second engine.** Offline runs the same checks, cache transforms and engine as live mode.

## 2. Requirements

| # | Input | Output |
|---|---|---|
| R1 | A readable format-1 bundle | Usable observations enter the snapshot with their provenance. Each input's completeness is stated per listing domain (§5) |
| R2 | A format-0 bundle (kgwctl `v0.1.x`) | Same; every input in `Missing()` is not complete |
| R3 | An input not proven complete | Its objects stay as positive evidence; any conclusion that needs absence reads "could not check" |
| R4 | Two usable observations of one object that disagree | The object is conflicted; every branch that touches it reads "could not check" (§5.4) |
| R5 | A run | `Now` = manifest capture end; fresh engine state; exactly one `Compute` |
| R6 | A decide-now branch (§7.2) | Decided; a subject is assessed only when its prerequisites, including proven ownership edges (§5.7), hold |
| R7 | Any other branch, and every downstream check | "could not check", applied before comparison and roll-up |
| R8 | Recorded findings, supplied by the caller | Per finding: changed, cleared offline, undecided offline, new offline (§8) |
| R9 | Any result | The Snellius module version; convergence `unknown`; install state never healthy |
| R10 | Plain observations, no archive | The same run (kgwctl Phase 5 overlay) |

## 3. Placement (D-151)

| Piece | Home | Why |
|---|---|---|
| Snapshot facts (Pod and Deployment selection, Service, EndpointSlice and Event facts, CRD metadata, fingerprint) | moved from `pkg/cache` into `internal/cachefacts`, used by the informers and by offline assembly | one copy of each transform; nothing new exported |
| Offline assembly, provenance and conflicts | `pkg/offline`, unexported, on `internal/cachefacts` | not part of the tagged contract |
| Offline rules and the branch matrix | `pkg/health`, unexported | each rule knows what one snapshot proves (kgwctl DD-1 (d)) |
| Offline mode through evaluation | one `engine.Config` field | the engine's own roll-up applies the rules, so there is one assessment |
| Input, run, result, comparison | `pkg/offline` | no archive import, so plain observations work (R10) |
| Bundle → input | `pkg/offline/frombundle` | the only package that imports kgwbundle |

Rejected: fake clients behind `cache.ListOnce` (test fakes in production; they ignore the Events field selector; an error cannot say "not collected"); one `pkg/bundle` (clashes with kgwctl's `pkg/bundle`); an exported `cache.Assemble` (unsettled contract; no consumer needs it).

## 4. Exported API (the E16 contract)

The tagged contract is §4.1 and §4.2. §4.3 lists exported names that exist only to wire offline mode; they are not part of the contract and may change in any minor.

### 4.1 `pkg/offline`

```go
// Input is one observation of a cluster. Completeness is per listing domain;
// anything not listed as complete is not complete (D-152).
type Input struct {
	// Start and End bound every observation; End is the engine's Now.
	Start, End time.Time
	// Observations are every usable object, each with where it came from.
	// They are positive evidence; a list's completeness is in Lists.
	Observations []Observation
	// Lists state, per input and listing domain, whether the observations
	// that name that list are the whole population (§5.1).
	Lists []List
	// Discovery is what the API server served, per group version (§5.5).
	Discovery Discovery
	// ResourceBound is the -n bound ("" for none); WorkloadNamespaces are the
	// namespaces whose workload lists were requested (nil for all);
	// OutsideBound are namespaces the bound left out.
	ResourceBound      string
	WorkloadNamespaces []string
	OutsideBound       []string
	// Installs carry the captured install and discovery scope per install.
	Installs []InstallScope
	// Excluded counts objects left out on purpose, per kind and reason.
	Excluded []Exclusion
	// ControllerMetrics are per controller Pod; Replicas is the captured Pod
	// inventory they join to (§6.2).
	ControllerMetrics []PodText
	Replicas          []Replica
	// UnreliableMessages are objects whose status messages redaction may
	// have rewritten (§5.6).
	UnreliableMessages map[objects.Ref]bool
	// Notes are inputs not complete, or not evaluated, shown as they are.
	Notes []CoverageNote
}

// Observation is one usable object and its provenance.
type Observation struct {
	Object *unstructured.Unstructured
	// Source names the read, such as a bundle path; List is the ID of the
	// list it belongs to, or "" when it belongs to none (an independent read).
	Source, List string
	Observed     Window
}

// List is one listing domain of one input.
type List struct {
	ID        string
	Kind      objects.GroupKind // a served kind, or core Pod, Deployment, Namespace, Service, EndpointSlice, Event, proxy Pod, CRD
	Namespace string            // the domain; "" for cluster-wide
	State     ListState         // Complete, Filtered, Denied, Failed, NotCollected
	Reason    string
	Observed  Window
}

// Window bounds one observation. A zero or reversed window proves nothing.
type Window struct{ Start, End time.Time }

// PodText is one Pod's Prometheus metrics.
type PodText struct {
	Namespace, Pod, UID string
	Observed            Window
	Data                []byte // nil when not usable; Reason says why
	Reason              string
}

type Options struct {
	Registry  *extension.Registry // nil means extension.New()
	Pinned    string              // one install ID; empty runs all
	Tolerance time.Duration       // zero means DefaultTolerance
}

const DefaultTolerance = 30 * time.Second

// Run checks in, assembles the snapshot, runs a fresh engine once in offline
// mode and returns its one assessment. It makes no network call.
func Run(ctx context.Context, in Input, o Options) (*Result, error)

// Compare classifies recorded against r per finding (§8).
func Compare(recorded []Recorded, r *Result) []Difference

// Version returns the Snellius module version of the running binary.
func Version() string
```

`Discovery`, `InstallScope`, `Replica`, `Exclusion` and `CoverageNote` are plain data types; their fields follow §5. `Result`, `Recorded` and `Difference` are in §8.

### 4.2 `pkg/offline/frombundle`

```go
// Input converts b under the coverage rules of design §5. It never refuses a
// readable bundle: every gap becomes not complete, with its reason in Notes.
func Input(b *kgwbundle.Bundle) (offline.Input, error)
```

The caller reads the archive with `kgwbundle.Read`. The error is for a programming fault only, such as a nil bundle.

### 4.3 Wiring, not contract
- `cache.Access` gains `NotCollected bool` (`json:"notCollected,omitempty"`), and `cache.ModeOffline`.
- `health.Input` and `engine.Config` gain `Offline *health.Offline`; the engine builds `health.Input` (`pkg/engine/engine.go:484`).
- `health.AvailNotCollected` ("not-collected").
- `health.Finding` gains `Compare *health.CompareData` (`json:"-"`): the comparison key and the reason token (§8.1), set by the producing branch before IDs are ranked. kgwctl reads it when it writes a report (§11).

Not exported: assembly, provenance handling, the branch matrix, the `RunContext` hooks the checks use, and any raw engine model.

## 5. Coverage (D-152)

### 5.1 Three domains, kept apart
- **Resource bound.** `Scope.Namespace` (`-n`). It says where resource lists were requested. It never filters observations: the `writer/outside-bound` Gateway and controller in `kgateway-system` stay in the snapshot.
- **Listing domains.** Each input's completeness is per namespace, or cluster-wide, from its own records: workload files per namespace, resource records per kind and namespace, the proxy inventory in its own domain (`proxies`, or `proxies/<ns>` under `-n`).
- **Discovery scope.** Per install, from `Scope.Installs[].Discovery`. It feeds the namespace-membership edge (§5.7).

### 5.2 Whole manifest
A manifest is whole when all hold: `ItemsOmitted`, `ReplicasOmitted`, `CollectorsOmitted`, `OutsideBoundOmitted`, `WorkloadNamespacesOmitted` and `InstallsOmitted` are 0; no install's discovery scope has `SelectorsOmitted` or `UnwatchedOmitted` above 0; `MemberLimit` is present (`Limit > 0`) with `Refused == 0`; `Truncated` is false; `Finalization` is `complete`; `Metadata(ManifestFile).Clipped` is false. An unlisted payload member is never evidence.

### 5.3 Completeness in `v0.2.1`

| Input | Complete in a namespace when | Notes |
|---|---|---|
| Workload lists (Pods, Deployments, Services, EndpointSlices, Events) | `workloads/<ns>/<file>.yaml` is usable and decodes as a `List`; every item has the expected kind, that namespace, a name and a UID; no two items share a name or a UID; the namespace is in a non-clipped `WorkloadNamespaces` (or that is nil and the manifest is whole) | the writer writes a `List` even when empty; a list file proves itself. A failed item check makes the list `NotCollected` and keeps no item |
| Namespaces | `WorkloadNamespaces` set and not clipped, and every listed namespace has a usable `namespace.yaml` whose name matches | proves the requested population only, never membership of any other namespace |
| A resource kind | the manifest is whole; the `resources` collector is `ok`; no record at `resources`, `resources/<group>`, `resources/<group>/<Kind>` or below is not `ok`; every record of the kind is usable and its object's kind, namespace and name match its path; the kind has at least one record | a served kind with no records is `NotCollected`; exclusions make it `Filtered` |
| Proxy Pods | `ProxyInventory.Valid()` with status `ok`, and `replicas` equals the proxy replicas listed in the manifest, each with its records; `{ok, 0}` is complete and empty | only in the inventory's own domain |
| CRDs | `DecodeCRDs` usable and no CRD has `ClippedAnnotations` | |

Record statuses map as: `denied` → `Denied`; `failed`, `timeout`, `dropped` → `Failed`; `skipped`, `disabled` and any evidence reason → `NotCollected`. Format 0: every input in `Missing()` is `NotCollected`.

### 5.4 Provenance, duplicates and conflicts (review N5)
The writer reads some objects twice: controller Deployments in `install/` and `workloads/`, GatewayClasses in `install/` and `resources/`. Each observation keeps its `Source` and `List`.
- **Same object.** Two observations with the same group, kind, namespace and name are one object when UID and `resourceVersion` are equal. The snapshot keeps one copy with both sources.
- **Conflict.** Otherwise the object is **conflicted**. The snapshot keeps the copy from the list that is complete for its domain (else the `workloads/` or `resources/` copy), so assembly is deterministic. Every branch whose subject or prerequisite touches a conflicted object reads "could not check".
- **Complete populations stay closed.** An observation that names no list, or another list, never enters a population that a list declared complete. If a complete list lacks an object that an independent read holds, the object is conflicted and that list's domain no longer counts as complete for absence conclusions.

### 5.5 Discovery, client-free (review N6)
`Discovery` holds, per group version: `Served` (with its resource list), `Absent` (discovery was complete and the group version was not served), or `Unknown`. A failure that names a group version makes it `Unknown`. A failure without group or version, or format 0, makes every group version `Unknown`.
- **Engine resolver.** For each registry descriptor, in its version order: a `Served` group version that lists the resource resolves the kind; a `Served` one without the resource, or an `Absent` one, moves to the next version, as `kinds.Resolve` does (`pkg/kinds/kinds.go:90`); an `Unknown` one makes the kind unknown. An unknown kind stays in the engine's served list with every list `NotCollected`. Its GVR is the version of its usable observations when there are any, so lower-version objects stay visible; else the preferred version.
- **Reference Catalog.** Built separately with `kinds.NewCatalog(served, unknown)` (`pkg/kinds/catalog.go:24`): the groups of `Unknown` group versions are unknown. Format 0 or an unattributed failure gives a Catalog that knows no group, so a "kind not served" explanation never fires (`pkg/health/own/refs.go:121`).

### 5.6 Redaction
`kgwbundle.UnreliableMessages` true puts the file's objects in `UnreliableMessages`. A branch that parses a message never decides from an unreliable one, and no comparison data or fact is derived from one. All message-parsing branches read "could not check" in this release; the rule is tested at the parser boundary so it holds when they are promoted.

### 5.7 Ownership edges (review N2)
The engine assigns objects to installs before any check runs (`pkg/engine/engine.go:370`, `pkg/install/assign.go`). Offline, each edge a decide-now branch relies on must be proven by these observations. Otherwise the branch reads "could not check" for that subject.

| Edge | Proven when |
|---|---|
| Install exists | its controller Deployment is observed, not conflicted, and detected by a pack; `InstallsOmitted` is 0 and every install in `Scope.Installs` is detected; no other detected install has the same controller name |
| GatewayClass → install | the GatewayClass is observed, not conflicted, and its `controllerName` is the install's |
| Gateway → class | the Gateway is observed, not conflicted, and names an owned GatewayClass |
| ListenerSet → Gateway | the ListenerSet is observed, not conflicted, and its parent Gateway is owned |
| Route → parent (direct) | the route is observed, not conflicted, and the parentRef names an owned Gateway or ListenerSet |
| Route → parent (delegation) | not proven in this release; routes reached only through delegation read "could not check" |
| Namespace in discovery scope | mode `all`: every namespace is in scope. Mode `selectors`: the namespace's `namespace.yaml` is usable, not conflicted, and the selectors are not clipped. Modes `unknown` and `namespaces-unreadable`: not proven |
| Observations joined in time | `End - Start` is at most the tolerance (30 s default), and every joined observation has a valid window inside `[Start, End]` (the route, the Service and its EndpointSlices for 023; the sample and its Gateway for 024) |

An edge needs only the observations it names. List completeness matters only for "no such object" claims, such as clearing a finding whose subject is gone (§8.3).

## 6. Engine configuration

### 6.1 One run (D-153)
- `Now` and a fixed clock at the manifest `End`. Fresh engine, one `Compute`; `Model.Next` and `Report.Next` are ignored.
- The engine config comes from `setup.Build`'s wiring (`pkg/setup/setup.go:114`), with the resolver and Catalog of §5.5 in place of the discovery client. If `setup.Build` needs clients it cannot get offline, the builder splits out a client-free part that both call; it never copies the wiring.
- `engine.Config.Offline` is set. Inside `health.Evaluate`, after each check runs, the matrix rewrites every could-not-check branch and every unassessed subject before findings reach comparison or roll-up (§7.1). The roll-up reads an install as `unknown` whenever any branch reads "could not check", so no offline install is healthy.
- The scope verifier is off.

### 6.2 Controller metrics: KGWUI-024 positive only (review N4)
A withheld sample decides the error when all hold:
1. **Source.** The Pod's `metrics.txt` has `ItemEvidence` usable and `UnreliableMessages` false. The Pod joins the replica inventory by namespace, Pod and UID, with role `controller` and the owner of a proven install (§5.7).
2. **Sample.** `kgateway_xds_snapshot_perclient_withheld_clients{state="warm_withheld"}` above 0, with gateway namespace and name labels.
3. **Attribution.** Those labels name a Gateway owned by the install (§5.7), and the Gateway's `creationTimestamp` is at or before `Start`. A Gateway created later may be a same-name replacement of the one the sample counted, so the sample is rejected.
4. **Timing.** The item's `capturedAt` is inside `[Start, End]`, and `End - Start` is at most the tolerance.

A sample that fails any rule is a coverage note; the branch reads "could not check" for that Gateway. **The negative ("not withheld") is never decided in this release.** Upstream deletes zero series, and the parser accepts any per-client family or `build_info` as presence (`pkg/ctrlmetrics/parse.go:178`), so a scrape without the series proves nothing. Positive samples from one Pod still decide while other Pods have gaps.

### 6.3 Not used offline
Controller logs, proxy stats, config dumps, `clusters.txt`, `certs.json`, `server_info.json`, `cluster/version.json`. They appear in coverage as "not evaluated by this version".

## 7. Offline rules (D-153, D-157)

### 7.1 Mechanism
- Each registered check has a matrix entry per branch (§7.2). A test fails when a registered check, a branch or a code it raises has no entry.
- **Fail closed per branch, before comparison and roll-up.** Offline, after a check runs, the matrix keeps only findings and OK results from decide-now branches whose prerequisites hold. Every other branch reads "could not check", even when the live code returned OK with no findings. Examples: `backend status` returns OK on an empty Backend set (`backend.go:43`); `status progress` returns OK when no 003 warning exists (`freshness.go:143`); a fresh `withheld config` state returns no release finding (`withheld.go:126`). None of these reads clean.
- A decide-now branch marks the subjects it **assessed** (code, branch, subject, meaning key). Only an assessed subject can clear a recorded finding (§8). A positive in one branch carries no verdict for another.
- A check without an entry, which includes every downstream check, reads "could not check".
- A `NotCollected` input gives `AvailNotCollected`, not KGWUI-008.

### 7.2 Branch matrix

Every registered check (`pkg/health/checks.go:27-30`), in run order. Edges are from §5.7.

| Check | Code · branch | Offline | Prerequisite for an assessed subject | Positive evidence | Promotion needs |
|---|---|---|---|---|---|
| cluster access | 008 · kind not readable | could not check | — | — | coverage notes replace it |
| served kinds | 008 · kinds changed | could not check | — | — | a watched list and a later one |
| controller scope | 008 · scope unreadable | could not check | — | — | the captured discovery scope as input |
| controller pods | 005 · not ready | **decide** | the install exists (edge); its Deployment not conflicted | `notReady` (`checks.go:227`): desired 0, or ready replicas below desired. Pods only add detail; incomplete Pods never block | — |
| resource status | 002 · condition false (status) | could not check | — | — | assessment of the exact current block: the listener, route parent or policy ancestor entry, current for the object's generation, written by the install's controller, through the pack's policy predicates (`own/status.go:176`), with proven ownership |
| resource status | 014 · ref not permitted | could not check | — | — | the same exact-block rule; the explanation's discovery facts (§5.5) |
| resource status | 017 · listener conflicted | could not check | — | — | the exact current listener block; a ListenerSet's current top-level block; a complete peer population for clearing |
| resource status | 013, 015, 016 (status), 003, 011 (declared) | could not check | — | — | message rules (§5.6), rule-set selection, grace |
| gateway proxies | 006 · not found, not ready; 010 | could not check | — | — | grace; proxy Deployment per Gateway |
| xDS rejects | 001 · gauge | could not check | — | — | a positive-only rule like §6.2; the restart hold (`xds.go:147`) |
| xDS rejects | 008 · metrics unavailable or stale | could not check | — | — | coverage notes replace it (`xds.go:126-135`) |
| watched namespaces | 004 | **decide** | the route → parent (direct) edge for the install's first named parent; the namespace edge for the route's namespace; the install exists; the time join | the route's namespace proven outside the install's discovery scope | delegation edges |
| gateway ownership | 009 | could not check | — | — | every install and GatewayClass observed |
| scope matches controller | 007, 008 | could not check | — | — | persistence |
| backend status | 002 · Backend not accepted | could not check | — | — | the owned Backend population |
| restarts | 019 | could not check | — | — | instant branch: last termination time |
| probes | 020 | could not check | — | — | Event deltas |
| rollouts | 021 · controller | **decide** | the install exists (edge); its Deployment not conflicted | the Progressing condition's reason is `ProgressDeadlineExceeded`, which the extractor reads as not progressing (`process/kube.go:130`), and the Deployment has at least one ready replica (`process.go:434`) | — |
| rollouts | 021 · proxy | **decide** | the Gateway owned (edge); its proxy Deployment found by `process.ProxyDeployment` in a complete Deployments list of the Gateway's namespace, not conflicted | the same predicate on the proxy Deployment | — |
| version skew | 022 | could not check | — | — | settle suppression (`skew.go:85`) |
| proxy stats | 025, 026 | could not check | — | — | an expected-Pod rule; signal presence (`proxystats.go:63`) |
| computed views | 012; 011 computed and orphan; 016 computed | could not check | — | — | persistence and `Mature` |
| status progress | 018 | could not check | — | — | a numerator from eligible 003 candidates, a complete denominator, and 5 min |
| backend endpoints | 023 | **corroborated** | route → parent (direct) edge to an owned parent with a current `ResolvedRefs=True` for the route's generation; a nonzero-weight core Service backendRef (`endpoints.go:227`); Services and EndpointSlices lists complete in the Service's namespace; the time join | the Service port, not `ExternalName`, has 0 ready endpoints: corroborated, not established, with Service, port, ready and total endpoints, routes. The evidence is captured before the live hold skips the finding (`endpoints.go:145`) | the 30 s hold |
| withheld config | 024 · withheld | **decide, positive only** | §6.2 | §6.2 | a scrape proof of "no series" |
| withheld config | 024 · released | could not check | — | — | counter growth |

The builder confirms each row against the code; a change is a `decisions.md` entry. Promoting a branch is additive: a matrix row, its tests and a release note.

### 7.3 Convergence
The result carries `Convergence: "unknown"` for every Gateway (E14).

## 8. Result and comparison (D-154)

### 8.1 Comparison data (reviews #2, N3, N7)
Finding IDs rank siblings, so an ID can move to another finding when a sibling clears (`pkg/health/identity.go:273`). The producing branch sets `Finding.Compare` instead: the **comparison key** (install, code, branch, subject ref, meaning key) and the **reason token**, as explicit fields, never parsed from rendered text. **Equality** is severity plus reason token. Facts such as counts are shown, not compared (our call; §17 question 5).

| Code · branch | Subject | Meaning key | Reason token | Legacy report (no comparison data) |
|---|---|---|---|---|
| 004 | the route | the install's first named parent | fixed | undecided |
| 005 | the controller Deployment | — | `scaled-to-zero` or `not-ready` | match on code and resource |
| 021 · controller | the controller Deployment | — | fixed | match on code and resource |
| 021 · proxy | the Gateway (`process.go:79`) | — | fixed | match on code and resource |
| 023 | the Service | port | fixed | undecided |
| 024 · withheld | the Gateway | `withheld` | fixed | the branch from severity (error) |
| 024 · released | the Gateway | `released` | fixed | the branch from severity (warning) |

A recorded entry without enough data to match one key is **undecided offline**, never cleared.

### 8.2 Types

```go
type Result struct {
	Snellius    string
	CapturedAt  time.Time
	Convergence string // "unknown"
	Installs    []InstallResult
	Coverage    []CoverageNote
}

type InstallResult struct {
	Install       string
	State         health.State     // never Healthy offline
	Findings      []health.Finding // decided offline
	Unestablished []Unestablished  // corroborated, not established
	Branches      []BranchOutcome
}

type Unestablished struct {
	Key     string         // comparison key
	Finding health.Finding // the severity it would get, with evidence
	Needs   string         // what would establish it: "no ready endpoint for 30 s"
}

type BranchOutcome struct {
	Check, Branch string
	Codes         []string
	State         string // "decided", "corroborated", "could-not-check"
	Reason        string // generic, names no object
}

// Recorded is one capture-time finding. The caller decodes its own report.
type Recorded struct {
	Install, ID, Code string
	Key, Reason       string // comparison data; empty in reports written before §11
	Severity          health.Severity
	Resource          *objects.Ref
}

type Difference struct {
	Class         DiffClass // Changed, ClearedOffline, UndecidedOffline, NewOffline
	Key           string
	Recorded      *Recorded
	Recomputed    *health.Finding
	Unestablished *Unestablished // the linked entry, for undecided offline
}
```

The assessed subjects stay unexported inside `Result`; only `Compare` reads them.

### 8.3 Classes

| Class | Rule |
|---|---|
| changed | the key matches a decided finding; severity or reason token differs |
| cleared offline | the key is not among the decided findings, **and** its branch and subject were assessed in this run |
| undecided offline | any other recorded entry: branch could not check, subject not assessed or conflicted, key missing or ambiguous, or an `Unestablished` entry matches (then linked) |
| new offline | a decided finding whose key no recorded entry has |

Clearing rules per branch:
- **005, 021:** the subject is assessed when its prerequisites hold; the predicate being false clears it. The acceptance case for "cleared offline" is 005.
- **004 (first matching parent):** the live assignment emits only the install's first named parent (`pkg/install/assign.go:219-235`). A recorded `(route, P)` that is no longer emitted clears only with proof that `P` no longer qualifies: the route is observed and no longer names `P`, or the route's namespace is proven inside the discovery scope (§5.7). If the route now emits another parent first, `P` may still qualify, so the entry is undecided. An absent route clears only when its kind's list is complete in its namespace.
- **023:** clears only when the Service is observed and its EndpointSlices, complete in its namespace, show a ready endpoint for the port, within the time join. A missing route list never clears.
- **024 withheld:** never cleared in this release, because the negative is not decided. **024 released:** always undecided.

## 9. Version
`Version()` reads the build info: the main module's version when the binary is Snellius, else the `github.com/DuncanDoyle/snellius` dependency's version, else `version.Version`, else `unknown`.

## 10. Plain observations (kgwctl Phase 5)
`offline.Input` takes observations and list outcomes directly. A live baseline does not come from `cache.ListOnce`, whose snapshot holds transformed facts. The caller lists the raw objects itself, gives each list an ID and outcome, and replaces the observations its overlay changes, with the overlay as their source. A test builds a baseline from plain lists, overlays one changed route, and runs.

## 11. Writer accounting: a cross-repo request to propose (D-155)

Not filed. After approval, one `cross-repo` issue to kgwctl naming E16. All fields are additive to format 1.
1. **List outcomes.** `Manifest.Lists []ListOutcome`, frozen at seal and kept when the manifest is bounded, with a `listsOmitted` counter. Each entry: `id`, `domain`, `kind`, `namespace`, `status` (`complete`, `filtered`, `incomplete`, `denied`, `failed`, `not-attempted`), `listed`, `written`, `excluded` per reason, and `observed {start, end}`. Each item records the list ID it belongs to.
2. **Read windows.** `Item.Observed {start, end}`: when the read was sent and answered.
3. **Comparison data.** The check report records, per finding, `compare: {key, reason}` from `health.Finding.Compare`, so the reason token is a field, not text.
4. **Recorded findings typed.** `DecodeCheckFindings(b)` in kgwbundle: install, ID, code, severity, resource, key, reason.

Snellius maps them onto `List`, `Observation.List`, `Observation.Observed` and `PodText.Observed`, so the tagged input needs no new shape. Bundles without them keep §5.3 and §6.2.

## 12. snellius#79 (D-156)

**Root cause.** `(*Cache).walk` reads an informer's access twice: `acc.put` reads it for `Access` (`pkg/cache/cache.go:678`, `687-688`), then `settled(access(t))` reads it again for `Synced` (`cache.go:680`, `699`). An informer that finishes syncing between the two reads gives `Synced == true` with its kind still loading.

**Fix.** Observe each informer's access once per walk. Derive the kind's `Access` and `Synced` from those observed values, for served kinds, Pods and Deployments. `Synced` comes from each required informer's own observed state, not from the aggregate, which can hide one.

**Observable result.** A snapshot with `Synced == true` never has a required informer that was loading in the same walk. Tests: an informer whose `HasSynced` flips between calls; a scoped or multi-selector input with one denied informer and one loading; list mode with a failed required informer; `Snapshot` and `Fingerprint` each checked on their own walk.

## 13. Testing

### 13.1 Conformance fixtures: coverage only (kgwbundle `v0.2.1`)
These assert coverage only: observations, provenance, conflicts, list states, discovery and notes. Decisions are asserted in §13.2, in the plan steps that own them (review N8).

| Fixture | Expected coverage |
|---|---|
| `writer/clean` | workloads complete in `default` and `kgateway-system`; Gateway, GatewayClass, HTTPRoute complete; other served kinds `NotCollected`; the controller Deployment and the GatewayClass observed twice, one object |
| `writer/no-endpoints`, `rejected-listener`, `listener-*`, `dump-*`, `dropped-oversize-dump`, `truncated-ok-log` | same as `clean`, plus notes for the inputs not evaluated |
| `writer/cut-manifest`, `bounded-manifest`, `reader/refused-members`, `reader/outside-bound-cut` | not whole: no resource kind complete; observations still present |
| `writer/outside-bound` | the controller, its Pods and the `kgateway-system` Gateway observed; proxy Pods complete and empty only in `default`; `backend` outside coverage |
| `writer/partial-discovery` | no resource kind complete; `batch/v1` unknown in the resolver and the Catalog |
| `writer/proxy-inventory-failed` | proxy Pods failed |
| `writer/proxy-list-empty` | proxy Pods complete and empty |
| `writer/reader-role-only` | denied captures as notes |
| `writer/identity-changed` | the changed Pod's text items unusable |
| `writer/v0.1.1` | format 0: missing inputs `NotCollected`; the Catalog knows no group |
| `payload/yaml-aliases` | `ok.yaml` HTTPRoute observed; HTTPRoute not complete (`Undecodable`) |
| `payload/deep-json` | `cluster/version.json` not evaluated, so no input changes; `ok.yaml` observed |
| `hostile/*` | `kgwbundle.Read` refuses each; pins the module version |

Built cases: one omitted workload namespace; one missing proxy replica record behind a nonzero `replicas`; one unlisted resource member; a workload list with a duplicate UID; a controller Deployment whose `install/` and `workloads/` copies differ (conflicted); a Deployment only in `install/` for a namespace whose `workloads/` list is complete (conflicted, list no longer complete for absence).

### 13.2 Decision tests
- Matrix: every registered check, branch and code has an entry. Offline, `backend status`, `status progress` and the 024 release branch read could not check, not OK.
- 005: not ready and scaled to zero decide; a recorded 005 on a now-ready Deployment clears (the "cleared offline" acceptance case); incomplete Pods do not block; a conflicted Deployment reads could not check; `writer/clean` decides 005.
- 021: controller and proxy cases; zero ready replicas give no finding; the proxy case keys on the Gateway; a Deployments list not complete in the Gateway's namespace leaves the proxy case undecided.
- 004: decides for a route in a namespace proven outside a selector scope; undecided for modes `unknown` and `namespaces-unreadable`, a missing or conflicted `namespace.yaml`, a delegated route, an unowned parent; a recorded `(route, P)` stays undecided when the route now emits another parent first; clears when the route no longer names `P`; `writer/outside-bound` leaves `backend` routes undecided.
- 023: corroborated with counts and linked to a recorded 023; a recorded 023 with a route list `NotCollected` stays undecided; clears on a ready endpoint; a span above the tolerance gives could not check.
- 024: a valid sample decides the error next to a gap on another Pod; a sample for a Gateway created after `Start` is rejected; a missing or out-of-range `capturedAt` is rejected; a recorded `withheld` with no sample stays undecided; a recorded `released` stays undecided.
- Comparison: the reason token comes from `Finding.Compare`, never from the message; legacy entries per §8.1.
- Discovery: a group version that answers without the resource falls back to the next version; lower-version objects stay visible when the preferred version is unknown; an unknown group gives no "kind not served" explanation.
- One assessment: no offline install reads `Healthy`; nothing exported carries a raw model.
- Redaction at the parser boundary: an unreliable KGWUI-015 message yields no comparison data or fact from the message.
- Overlay (§10); a downstream check with a `Hold` reads could not check; two runs on the same input are equal.
- Assembly against the informer path: the same objects give equal facts and `Source` fingerprint.
- Boundary: only `frombundle` imports kgwbundle; `pkg/offline` imports no client-go client package.
- #79 (§12).

## 14. Release and the exported contract (D-150)

**Tag:** `v0.10.0`, the next minor after `v0.9.3`, because it adds exported API. It ships before Phase 9: it is small, kgwctl 4c.4 waits on it, and Phase 9 is not approved. Phase 9 then ships as `v0.11.0`.

**Contract, additive within `v0.x` minors:** `pkg/offline` (`Input` and its data types, `Options`, `Run`, `Result`, `Compare`, `Recorded`, `Difference`, the four classes, `Version`, `DefaultTolerance`), `pkg/offline/frombundle.Input` on kgwbundle `v0.2.1`, the comparison data of §8.1, and the semantics of §5–§8. Promoting a branch to decide-now is additive. Narrowing what decides, or changing comparison data, is a `decisions.md` entry and a release note.

**Release gate.** See the plan: the review covers `v0.9.3..candidate`, a clean-module consumer test runs before freeze, and tag-triggered workflows are checked after the tag.

## 15. Decisions

| # | Decision | Marker |
|---|---|---|
| D-150 | Library-only minor `v0.10.0` for E16, before Phase 9 | (our call; owner 2026-11-29 for the library-only minor) |
| D-151 | Shared transforms in `internal/cachefacts`; offline assembly private; `frombundle` the only kgwbundle importer | (our call; review #9) |
| D-152 | Positive evidence with provenance; absence only from proven-complete listing domains; conflicts close branches; client-free resolver and Catalog; ownership edges | (our call; reviews #3, #4, #10, #11, N2, N5, N6) |
| D-153 | One run at the capture end; offline mode through engine evaluation; fail closed per branch before comparison and roll-up; never healthy | (owner input 2 on snellius#74; reviews #5, r2 partial items) |
| D-154 | Comparison per finding on explicit comparison data; clearing needs an affirmative assessment of the same branch and subject | (owner input 1 on snellius#74; reviews #1, #2, N3, N7) |
| D-155 | Join tolerance from the capture span; KGWUI-024 positive only, with timing and attribution; writer accounting proposed | (our call; reviews #6, #10, N4) |
| D-156 | `walk` observes each informer's access once | (kgwctl request; review #13) |
| D-157 | `v0.10.0` decides only 004, 023 (corroborated), 024 positive, 005 and 021; the rest read could not check | (parent ruling, 2026-12-04, amended after the r2 re-review) |

## 16. Risks

| Risk | Mitigation |
|---|---|
| `v0.2.1` bundles decide little | by design (D-157); §11 lifts the main limits at the source |
| kgwctl's v0.2.0 reports carry no comparison data | legacy rules in §8.1; everything else undecided, never cleared |
| A new check or branch forgets offline mode | no entry reads could not check; the matrix test fails |
| Live behaviour changes by accident | offline paths run only with `Offline` set; the transform move keeps the existing cache tests unchanged |

## 17. Open questions for the owner

1. **Empty kinds in `v0.2.1` bundles.** A served kind with no objects reads not collected. In r3 that mostly limits clearing: a recorded 004 whose route is gone stays undecided. The alternative treats a served registry kind as complete and empty when the `resources` collector is `ok`. That relies on writer behaviour the bundle does not record. Recommendation: keep the strict rule.
2. **Tag order.** `v0.10.0` for this release; Phase 9 moves to `v0.11.0`. Confirm.
3. **Join tolerance.** 30 s. A longer capture leaves KGWUI-004, 023 and 024 undecided where they need the time join. Confirm, or set another default.
4. **The cross-repo request (§11).** List outcomes with list IDs, read windows, comparison data in kgwctl's check report, and typed recorded findings. May it go to kgwctl as one issue after approval?
5. **Equality ignores facts.** `changed` compares severity and the reason token, not counts such as the number of withheld clients (§8.1). kgwctl's §7 says "a different result". Confirm that facts are shown but not compared.
