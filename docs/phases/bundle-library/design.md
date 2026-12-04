# Bundle library (E16): Design

**Status:** r2, draft. r1 went to the Codex design review (`reviews/design-codex.md`, 13 findings, all accepted by the parent session). r2 takes all 13 and the parent ruling recorded as D-157. Awaiting owner approval. Calls marked (our call) are open to change.
**Date:** 2026-12-04
**Base:** `91e7d1c` (main after #77; the design adds no code)
**Edge:** E16 (program file at kgateway-tooling `386d436`); asks from [snellius#74](https://github.com/DuncanDoyle/snellius/issues/74) and kgwctl Phase 4c design r5 §2 DD-1, §5.2, §7 (kgwctl D-037 … D-040)
**Ships as:** `v0.10.0`, a library-only minor (D-150)
**Decisions:** D-150 … D-157 (§15)
**Code refs:** `file:line` at `91e7d1c`; kgwbundle at `v0.2.1`.

## 1. Intent

A support bundle is one capture of a cluster. kgwctl writes it, and `kgwctl bundle analyze` reads it. Its Phase 4c.4 ("offline recompute") needs the Snellius engine to run once on a bundle, with no cluster. Later, Snellius bundle mode shows a bundle in the UI.

This release gives other Go programs that engine run as a library:
1. Read a bundle through `github.com/DuncanDoyle/kgwbundle` `v0.2.1`, or take plain objects and facts, and run the engine once under the offline rules.
2. Decide only what one snapshot provably decides. In this release that is a small set of branches (§7, D-157). Everything else reads "could not check".
3. Return the recomputed results apart from the findings recorded at capture, and classify the differences per finding (§8).

It also fixes [snellius#79](https://github.com/DuncanDoyle/snellius/issues/79) (§12).

### Not in this release
- No UI, no API endpoint, no upload, no bundle-mode authorization. These come in bundle mode, after Phase 9.
- No config dump analysis. Listener evidence stays with kgwctl and xdsview (kgwctl §6.4). Route joins and convergence read `unknown` (E14).
- No controller logs, proxy stats or `clusters.txt` as decision inputs (§6.3).
- No new kgwbundle fields. §11 proposes them; nobody files them before the owner approves.
- No offline opt-in for downstream checks. They read "could not check" (§7.1).

### Anti-goals
- **Missing reads as clean.** Data that is absent, denied, cut or not proven complete never reads as an empty list, a passing check, a healthy install or a cleared finding.
- **A hold matures by time.** One snapshot never proves a finding that needs time. The clock never advances.
- **Recorded and recomputed in one list.** They come from different engine versions and moments; they stay apart.
- **Two assessments.** The library publishes one result. No exported model can read green where the result says "could not check".
- **A second engine.** Offline runs the same checks, cache transforms and engine as live mode.

## 2. Requirements

| # | Input | Output |
|---|---|---|
| R1 | A readable format-1 bundle | Objects from usable evidence enter the snapshot. Each input's completeness is stated per listing domain (§5) |
| R2 | A format-0 bundle (kgwctl `v0.1.x`) | Same; every input in `Missing()` is not complete |
| R3 | An input not proven complete | Its objects stay as positive evidence; any conclusion that needs absence reads "could not check" |
| R4 | A run | `Now` = manifest capture end; fresh engine state; exactly one `Compute` |
| R5 | A branch the matrix marks decide-now (§7.2) | Decided, with its subjects marked assessed when its prerequisites hold |
| R6 | Any other branch, and every downstream check | "could not check" |
| R7 | KGWUI-023 offline | "corroborated, not established", with Service, port and endpoint counts |
| R8 | Recorded findings, supplied by the caller | Per finding: changed, cleared offline, undecided offline, new offline (§8) |
| R9 | Any result | The Snellius module version; convergence `unknown`; install state never healthy |
| R10 | Plain objects and facts, no archive | The same run (kgwctl Phase 5 overlay) |

## 3. Placement (D-151)

| Piece | Home | Why |
|---|---|---|
| Snapshot facts (Pod and Deployment selection, Service, EndpointSlice and Event facts, CRD metadata, fingerprint) | moved from `pkg/cache` into `internal/cachefacts`, used by the informers and by offline assembly | one copy of each transform; nothing new exported |
| Offline assembly | `pkg/offline`, unexported, on `internal/cachefacts` | not part of the tagged contract (review #9) |
| Offline rules and the branch matrix | `pkg/health`, unexported | each rule knows what one snapshot proves (kgwctl DD-1 (d)) |
| Offline mode through evaluation | one `engine.Config` field | the engine's own roll-up applies the rules, so there is one assessment (review #5) |
| Input, run, result, comparison | `pkg/offline` | no archive import, so plain objects work (R10) |
| Bundle → input | `pkg/offline/frombundle` | the only package that imports kgwbundle |

Rejected: fake clients behind `cache.ListOnce` (test fakes in production; they ignore the Events field selector; an error cannot say "not collected"); one `pkg/bundle` (clashes with kgwctl's `pkg/bundle`); an exported `cache.Assemble` (its contract is not settled and no consumer needs it, review #9).

## 4. Exported API (the E16 contract)

The tagged contract is §4.1 and §4.2. §4.3 lists exported names that exist only so packages can wire offline mode; they are not part of the contract and may change in any minor.

### 4.1 `pkg/offline`

```go
// Input is one observation of a cluster. Completeness is per listing domain;
// anything not listed as complete is not complete (D-152).
type Input struct {
	// Start and End bound every observation; End is the engine's Now.
	Start, End time.Time
	// Objects are every object the source holds as usable evidence, whether
	// its list is complete or not. They are positive evidence only.
	Objects []*unstructured.Unstructured
	// Lists state, per input and listing domain, whether the objects of that
	// domain are the whole population (§5.1).
	Lists []List
	// Discovery is what the API server served, per group version (§5.5).
	Discovery Discovery
	// ResourceBound is the namespace bound of resource collection ("" for
	// none); WorkloadNamespaces are the namespaces whose workload lists were
	// requested (nil for all); OutsideBound are namespaces the bound left out.
	ResourceBound      string
	WorkloadNamespaces []string
	OutsideBound       []string
	// Installs carry the captured discovery scope per install (§5.1).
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

// List is one listing domain of one input.
type List struct {
	Kind      objects.GroupKind // a served kind, or core Pod, Deployment, Namespace, Service, EndpointSlice, Event, proxy Pod, CRD
	Namespace string            // the domain; "" for cluster-wide
	State     ListState         // Complete, Filtered, Denied, Failed, NotCollected
	Reason    string
	Observed  Window // when the list was read; zero when the source does not say
}

// Window bounds one observation. A zero or reversed window proves nothing.
type Window struct{ Start, End time.Time }

// PodText is one Pod's text evidence (Prometheus metrics).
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

// Run checks in, builds the snapshot, runs a fresh engine once in offline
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

The caller reads the archive with `kgwbundle.Read`, so the archive limits stay in one place. The error is for a programming fault only, such as a nil bundle.

### 4.3 Wiring, not contract
- `cache.Access` gains `NotCollected bool` (`json:"notCollected,omitempty"`), and `cache.ModeOffline`. They are visible in any snapshot, so they are documented; consumers may read them.
- `health.Input` and `engine.Config` gain `Offline *health.Offline`, because the engine builds `health.Input` (`pkg/engine/engine.go:484`). The type's fields are documented as internal wiring.
- `health.AvailNotCollected` ("not-collected").
- `health.Finding` gains `CompareKey string` (`json:"-"`), set before IDs are ranked (§8.1). kgwctl reads it when it writes a report (§11).

Not exported: assembly, the offline classes, the branch matrix, the `RunContext` hooks the checks use, and any raw engine model.

## 5. Coverage (D-152)

### 5.1 Three domains, kept apart (review #3)
- **Resource bound.** `Scope.Namespace` (`-n`). It says where resource lists were requested. It never filters objects: an object the bundle holds as usable evidence enters the snapshot wherever it lives (the `writer/outside-bound` Gateway and controller are in `kgateway-system`, outside `-n default`).
- **Listing domains.** Each input's completeness is per namespace, or cluster-wide, from its own records: workload files per namespace, resource records per kind and namespace, the proxy inventory in its own domain (`proxies`, or `proxies/<ns>` under `-n`).
- **Discovery scope.** Per install, from `Scope.Installs[].Discovery`: which namespaces the controller watches. It feeds KGWUI-004 only.

### 5.2 Whole manifest (review #4)
A manifest is whole when all hold: `ItemsOmitted`, `ReplicasOmitted`, `CollectorsOmitted`, `OutsideBoundOmitted`, `WorkloadNamespacesOmitted` and `InstallsOmitted` are 0; no install's discovery scope has `SelectorsOmitted` or `UnwatchedOmitted` above 0; `MemberLimit` is present (`Limit > 0`) with `Refused == 0`; `Truncated` is false; `Finalization` is `complete`; `Metadata(ManifestFile).Clipped` is false. An unlisted payload member is never evidence. A manifest that is not whole makes no list complete, except where §5.3 says a list proves itself.

### 5.3 Completeness in `v0.2.1`

Objects from usable items always enter the snapshot (review #11). Completeness only decides whether absence means "none".

| Input | Complete in a namespace when | Notes |
|---|---|---|
| Workload lists (Pods, Deployments, Services, EndpointSlices, Events) | `workloads/<ns>/<file>.yaml` is usable, decodes as a `List`, every item has the expected kind and that namespace, and the namespace is in a non-clipped `WorkloadNamespaces` (or that is nil and the manifest is whole) | the writer writes a `List` even when empty (`writer/clean`); a list file proves itself |
| Namespaces | only for a proven population: `WorkloadNamespaces` set and not clipped, and every listed namespace has a usable `namespace.yaml` | with `WorkloadNamespaces` nil, never complete |
| A resource kind | the manifest is whole; the `resources` collector is `ok`; no record at `resources`, `resources/<group>`, `resources/<group>/<Kind>` or below is not `ok`; every record of the kind is usable; the kind has at least one record | a served kind with no records is `NotCollected` ("no proof the list was complete"); exclusions make it `Filtered` |
| Proxy Pods | `ProxyInventory.Valid()` with status `ok`, and `replicas` equals the proxy replicas listed in the manifest, each with its records; `{ok, 0}` is complete and empty | complete only in the inventory's own domain: the `-n` namespace when bounded |
| CRDs | `DecodeCRDs` usable and no CRD has `ClippedAnnotations` | |
| Controller metrics | see §6.2 | |

Record statuses map as: `denied` → `Denied`; `failed`, `timeout`, `dropped` → `Failed`; `skipped`, `disabled` and any evidence reason → `NotCollected`. Format 0: every input in `Missing()` is `NotCollected` ("not in format 0").

### 5.4 Installs
The engine detects installs from the Deployments and Pods, as live. An install the manifest names but the engine cannot detect is a coverage note.

### 5.5 Discovery, client-free (review #10)
`Discovery` holds, per group version: `Served` (with its resource list), `Absent` (discovery was complete and the group version was not served), or `Unknown`. A failure that names a group version makes it `Unknown`. A failure without group or version, or format 0, makes every group version `Unknown`, except those with usable objects, which are `Served` for the kinds seen. A registry kind resolves against its versions in preference order: the first `Served` wins; an `Unknown` before it makes the kind unknown; only all `Absent` makes it not served. An unknown kind is in the engine's served list with every list `NotCollected`, so a reference to it never reads "not served". This mapping replaces the discovery call of `kinds.Resolve` (`pkg/kinds/kinds.go:90`) for offline runs; the registry descriptors and their order stay the same.

### 5.6 Redaction (review #11)
`kgwbundle.UnreliableMessages` true puts the file's objects in `UnreliableMessages`. A branch that parses a message (KGWUI-013, 015) never decides from an unreliable message, and no comparison key or fact is derived from one. In this release both read "could not check" anyway (§7.2). The rule is still tested at the parser boundary, so it holds when they are promoted.

## 6. Engine configuration

### 6.1 One run (D-153)
- `Now` and a fixed clock at the manifest `End`. Fresh engine, one `Compute`; `Model.Next` and `Report.Next` are ignored.
- The engine config comes from `setup.Build`'s wiring (`pkg/setup/setup.go:114`), with the discovery of §5.5 in place of the discovery client. If `setup.Build` needs clients it cannot get offline, the builder splits out a client-free part that both call; it never copies the wiring.
- `engine.Config.Offline` is set, so `health.Evaluate` applies the matrix inside the engine, and the roll-up reads an install as `unknown` whenever any branch read "could not check" (review #5). In this release that is every install: offline, the best state is unknown; errors and warnings still show.
- The scope verifier is off.

### 6.2 Controller metrics (review #6)
KGWUI-024's withheld branch is the only decision that reads metrics in this release.
- **Expected set.** The ready controller Pods of the install, from a complete Pods list, each joined to the manifest replica inventory by namespace, Pod and UID, with role `controller` and the install's owner.
- **Usable value.** A Pod's `metrics.txt` with `ItemEvidence` usable, `UnreliableMessages` false, and the per-client family (`kgateway_xds_snapshot_perclient_withheld_clients`) present.
- **Time.** Each read lies in `[Start, capturedAt]`. A missing `capturedAt`, or one before `Start` or after `End`, proves nothing. Two reads are within tolerance only if `End - Start` is at most the tolerance; §11 replaces this with read windows.
- **Positive decides alone.** A usable value above 0 for a Gateway decides the error, even when other Pods have gaps.
- **Negative needs everything.** "Not withheld" for a Gateway is assessed only when every expected Pod has a usable value within tolerance. Otherwise the subject is not assessed.

### 6.3 Not used offline
Controller logs, proxy stats, config dumps, `clusters.txt`, `certs.json`, `server_info.json`, `cluster/version.json`. They appear in coverage as "not evaluated by this version".

## 7. Offline rules (D-153, D-157)

### 7.1 Mechanism
- Each registered check has a matrix entry per branch (§7.2): decide-now or could-not-check, with its prerequisite, positive evidence and unknown path. A test fails when a registered check, or a code it raises, has no entry.
- Offline, a decide-now branch runs as live and, when its prerequisites hold for a subject, marks that subject **assessed** (code, branch, subject, meaning key). Only an assessed subject can clear a recorded finding (§8).
- A could-not-check branch emits no finding and reads "could not check", with generic text (D-068).
- A check without an entry, which includes every downstream check, reads "could not check".
- A result that is pending or holds never reads clean.
- A `NotCollected` input gives `AvailNotCollected`, not KGWUI-008.

### 7.2 Branch matrix

Every registered check (`pkg/health/checks.go:27-30`), in run order. "Prerequisite" is what must hold for a subject to be assessed. "Positive evidence" decides a finding on its own.

| Check | Code · branch | Offline | Prerequisite | Positive evidence | Unknown path |
|---|---|---|---|---|---|
| cluster access | 008 · kind not readable | could not check | — | — | coverage notes show denied, failed and not collected inputs |
| served kinds | 008 · kinds changed | could not check | needs a watched list and a later one | — | — |
| controller scope | 008 · scope unreadable | could not check | — | — | promotable |
| controller pods | 005 · not ready | **decide** | the controller Deployment usable; Pods complete in its namespace | Deployment and Pod status | Pods not complete: not assessed |
| resource status | 002 · condition false | **decide** | the object present from usable evidence | a current `False` condition | — (a present object is its own subject) |
| resource status | 014 · ref not permitted | **decide** | the object present | current `ResolvedRefs=False`, `RefNotPermitted` | — |
| resource status | 017 · listener conflicted | **decide** | the Gateway or ListenerSet present | current `Conflicted=True` | — |
| resource status | 013 · ref unresolved | could not check | the explanation reads the message and the Catalog | — | promotable with §5.5 and §5.6 |
| resource status | 015 · rule replaced | could not check | parses the message (`pkg/health/own/rules.go:45`) | — | promotable with §5.6 |
| resource status | 016 · target not found (status, 2.5) | could not check | rule-set selection needs the controller version | — | promotable |
| resource status | 003 · not processed | could not check | grace (`checks.go:309`) | — | promotable as corroborated |
| resource status | 011 · delegated, declared trigger | could not check | grace | — | promotable |
| gateway proxies | 006 · not found, not ready; 010 | could not check | grace; Deployment and Pod domains | — | promotable |
| xDS rejects | 001 | could not check | gauge join, restart hold (`xds.go:147`), growth | — | promotable |
| watched namespaces | 004 | **decide** | every route kind complete and not filtered in the route's namespace; the run not bounded by `-n`; discovery mode not `unknown` or `namespaces-unreadable`; Namespaces complete | a route in an unwatched namespace targeting the install | otherwise not assessed |
| gateway ownership | 009 | could not check | all GatewayClasses and installs | — | promotable |
| scope matches controller | 007, 008 | could not check | persistence over two intervals | — | — |
| backend status | 002 · Backend not accepted | could not check | returns OK on an empty Backend set (`backend.go:31`) | — | promotable |
| restarts | 019 | could not check | instant branch promotable; growth needs history | — | — |
| probes | 020 | could not check | Event deltas | — | — |
| rollouts | 021 | **decide** | the Deployment present | `Progressing=False`, `ProgressDeadlineExceeded` | — |
| version skew | 022 | could not check | rollout and settle suppression (`skew.go:85`) | — | promotable |
| proxy stats | 025, 026 | could not check | 60 s hold; signal presence per Pod (`proxystats.go:63`) | — | promotable with an expected-Pod rule like §6.2 |
| computed views | 012; 011 computed and orphan triggers; 016 computed (2.3, 2.4) | could not check | persistence and `Mature` (`delegation.go:66`, `computed.go:27`, `targets.go:90`) | — | — |
| status progress | 018 | could not check | needs 003's held entries and 5 min (`freshness.go:142`) | — | promotable with a dependency rule (review #8) |
| backend endpoints | 023 | **corroborated** | every route kind complete for the install; the Service and its EndpointSlices complete in the Service's namespace | a route with `ResolvedRefs=True` naming a Service port with 0 ready endpoints: corroborated, not established, with Service, port, ready and total endpoints, routes | a missing route list or Service domain: subject not assessed |
| withheld config | 024 · withheld | **decide** | §6.2 expected set and tolerance | gauge above 0 (§6.2) | otherwise not assessed |
| withheld config | 024 · released | could not check | counter growth (`withheld.go:126-137`) | — | — |

The builder confirms each row against the code; a change is a `decisions.md` entry. Promoting a branch later is additive: a new matrix row, its tests, and a release note.

### 7.3 Convergence
The result carries `Convergence: "unknown"` for every Gateway (E14).

## 8. Result and comparison (D-154)

### 8.1 Comparison key (review #2)
Finding IDs rank siblings, so an ID can move to another condition when a sibling clears (`pkg/health/identity.go:273`). Comparison uses a **comparison key** instead: install, code, branch, subject ref, and a meaning key, computed from the finding's own key before ranking. **Equality** is severity plus a reason token (the condition reason, the branch, or a fixed token). Facts such as counts are shown, not compared.

| Code | Subject | Meaning key | Reason token | Legacy report (no key) |
|---|---|---|---|---|
| 002, 014 | the object | owner (listener, parent or ancestor) and condition type | condition reason | undecided |
| 017 | Gateway or ListenerSet | listener name | condition reason | undecided |
| 004 | the route | the targeted parent | fixed | undecided |
| 005, 021 | the Deployment | — | fixed | match on code and resource |
| 023 | the Service | port | fixed | undecided |
| 024 | the Gateway | `withheld` or `released` | the branch | the branch from severity (withheld is error, released is warning) |

A recorded entry without enough identity to match one key is **undecided offline**, never cleared.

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
	Key               string // comparison key; empty in reports written before §11
	Severity          health.Severity
	Resource          *objects.Ref
	Reason            string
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

### 8.3 Classes (review #1)

| Class | Rule |
|---|---|
| changed | the key matches a decided finding; severity or reason token differs |
| cleared offline | the key is not among the decided findings, **and** its code, branch, subject and meaning were assessed in this run |
| undecided offline | any other recorded entry: branch could not check, subject not assessed, key missing or ambiguous, or an `Unestablished` entry matches (then linked) |
| new offline | a decided finding whose key no recorded entry has |

Clearing is per finding. A decided instant finding stays next to an undecided branch of the same check: a recorded 024 `withheld` can clear while a recorded 024 `released` stays undecided.

## 9. Version
`Version()` reads the build info: the main module's version when the binary is Snellius, else the `github.com/DuncanDoyle/snellius` dependency's version, else `version.Version`, else `unknown`.

## 10. Plain objects and facts (kgwctl Phase 5)
`offline.Input` takes objects and list outcomes directly. A live baseline does not come from `cache.ListOnce`, whose snapshot holds transformed facts (review #9). The caller lists the raw objects itself, states each list's outcome, and replaces the objects its overlay changes. A test builds a baseline from plain lists, overlays one changed route, and runs.

## 11. Writer accounting: a cross-repo request to propose (D-155)

Not filed. After approval, one `cross-repo` issue to kgwctl naming E16. All fields are additive to format 1.
1. **List outcomes.** `Manifest.Lists []ListOutcome`, frozen at seal and kept when the manifest is bounded, with a `listsOmitted` counter. Each entry: `domain`, `kind`, `namespace`, `status` (`complete`, `filtered`, `incomplete`, `denied`, `failed`, `not-attempted`), `listed`, `written`, `excluded` per reason, and `observed {start, end}`.
2. **Read windows.** `Item.Observed {start, end}`: when the read was sent and answered.
3. **Comparison keys.** The check report records each finding's `compareKey` (§8.1), from `health.Finding.CompareKey`.
4. **Recorded findings typed.** `DecodeCheckFindings(b)` in kgwbundle: install, ID, key, code, severity, resource, reason token.

Snellius maps them onto `offline.List` (state and `Observed`) and `PodText.Observed`, so the tagged input needs no new shape. Bundles without them keep §5.3 and §6.2.

## 12. snellius#79 (D-156)

**Root cause.** `(*Cache).walk` reads an informer's access twice: `acc.put` reads it for `Access` (`pkg/cache/cache.go:678`, `687-688`), then `settled(access(t))` reads it again for `Synced` (`cache.go:680`, `699`). An informer that finishes syncing between the two reads gives `Synced == true` with its kind still loading.

**Fix.** Observe each informer's access once per walk. Derive the kind's `Access` and `Synced` from those observed values, for served kinds, Pods and Deployments. `Synced` comes from each required informer's own observed state, not from the aggregate, which can hide one.

**Observable result.** A snapshot with `Synced == true` never has a required informer that was loading in the same walk. Tests (review #13): an informer whose `HasSynced` flips between calls; a scoped or multi-selector input with one denied informer and one loading; list mode with a failed required informer; `Snapshot` and `Fingerprint` each checked on their own walk.

## 13. Testing

### 13.1 Conformance fixtures (kgwbundle `v0.2.1`)
Expectations are written by hand from this design.

| Fixture | Expected Snellius outcome |
|---|---|
| `writer/clean` | workloads complete in `default` and `kgateway-system`; Gateway, GatewayClass, HTTPRoute complete; other served kinds `NotCollected`; 005 and 021 decide; 004 not assessed while any route kind is `NotCollected`; install state unknown |
| `writer/no-endpoints`, `rejected-listener`, `listener-*`, `dump-*`, `dropped-oversize-dump`, `truncated-ok-log` | same as `clean` |
| `writer/cut-manifest`, `bounded-manifest`, `reader/refused-members`, `reader/outside-bound-cut` | not whole: no resource kind complete; 004 and 023 not assessed; objects still present |
| `writer/outside-bound` | the controller, its Pods and the `kgateway-system` Gateway are in the snapshot; proxy Pods complete and empty only in `default`; `backend` outside coverage; 004 could not check (bounded); 023 does not assess the `backend` Service |
| `writer/partial-discovery` | the `resources` record failed: no resource kind complete; `batch/v1` unknown |
| `writer/proxy-inventory-failed` | proxy Pods failed |
| `writer/proxy-list-empty` | proxy Pods complete and empty |
| `writer/reader-role-only` | denied captures in coverage; the 024 negative assessed only if every expected controller Pod's metrics are usable |
| `writer/identity-changed` | the changed Pod's text items unusable |
| `writer/v0.1.1` | format 0: missing inputs `NotCollected`; all discovery unknown; 004 and 023 not assessed |
| `payload/yaml-aliases` | `ok.yaml` HTTPRoute in the snapshot; HTTPRoute not complete (`Undecodable`) |
| `payload/deep-json` | `cluster/version.json` is not evaluated, so no input changes; `ok.yaml` in the snapshot |
| `hostile/*` | `kgwbundle.Read` refuses each; pins the module version |

Built cases (review #4): one omitted workload namespace; one missing proxy replica record behind a nonzero `replicas`; one unlisted resource member.

### 13.2 Engine-level tests (plain inputs)
- Matrix: every registered check and every code it raises has an entry; every could-not-check branch emits no finding offline.
- 024 both directions: recorded `withheld`, gauge 0 on every expected Pod → cleared; recorded `withheld`, one expected Pod without a scrape → undecided; recorded `released` → undecided while `withheld` decides; gauge above 0 next to a gap → decided error.
- 023: recorded 023 with a route list `NotCollected` → undecided, not cleared; 0 ready endpoints with complete inputs → `Unestablished` with counts, linked.
- 004: undecided when routes are filtered, a route list is `NotCollected`, `-n` bounded the run, or discovery mode is unknown; decides otherwise.
- Comparison identity: two 002 conditions on one Gateway, the first clears → the second unchanged, the first cleared; a legacy recorded 002 → undecided.
- Metrics (review #6): two ready controller replicas with one missing scrape; a missing or reversed capture time; a stats file without `connected_state` keeps 026 could not check.
- One assessment: no offline install reads `Healthy`; the result exposes no raw model.
- Redaction at the parser boundary: an unreliable 015 message yields no decided 015 and no key from the message.
- Overlay (§10); a downstream check with a `Hold` reads could not check.
- Clock: two runs on the same input give equal results.
- Assembly against the informer path: the same objects give equal facts and `Source` fingerprint.
- Boundary: only `frombundle` imports kgwbundle; `pkg/offline` imports no client-go client package.
- #79 (§12).

## 14. Release and the exported contract (D-150)

**Tag:** `v0.10.0`, the next minor after `v0.9.3`, because it adds exported API. It ships before Phase 9: it is small, kgwctl 4c.4 waits on it, and Phase 9 is not approved. Phase 9 then ships as `v0.11.0`.

**Contract, additive within `v0.x` minors:** `pkg/offline` (`Input` and its data types, `Options`, `Run`, `Result`, `Compare`, `Recorded`, `Difference`, the four classes, `Version`, `DefaultTolerance`), `pkg/offline/frombundle.Input` on kgwbundle `v0.2.1`, the comparison key of §8.1, and the semantics of §5–§8. Promoting a branch to decide-now is additive. Narrowing what decides, or changing a key, is a `decisions.md` entry and a release note.

**Release gate.** See the plan: the review covers `v0.9.3..candidate`, a clean-module consumer test runs before freeze, and tag-triggered workflows are checked after the tag.

## 15. Decisions

| # | Decision | Marker |
|---|---|---|
| D-150 | Library-only minor `v0.10.0` for E16, before Phase 9 | (our call; owner 2026-11-29 for the library-only minor) |
| D-151 | Shared transforms in `internal/cachefacts`; offline assembly private in `pkg/offline`; `frombundle` the only kgwbundle importer | (our call; review #9) |
| D-152 | Positive evidence kept; absence only from proven-complete listing domains; three domains apart; strict whole-manifest rule; client-free discovery | (our call; reviews #3, #4, #10, #11) |
| D-153 | One run at the capture end; offline mode through engine evaluation; one assessment, never healthy | (owner input 2 on snellius#74; review #5) |
| D-154 | Comparison per finding on a comparison key; clearing needs an affirmative assessment | (owner input 1 on snellius#74; reviews #1, #2) |
| D-155 | Join tolerance from the capture span; the expected-Pod rule; writer accounting proposed | (our call; reviews #6, #10) |
| D-156 | `walk` observes each informer's access once | (kgwctl request; review #13) |
| D-157 | `v0.10.0` decides only the branches the matrix proves; the rest read could not check | (parent ruling, 2026-12-04) |

## 16. Risks

| Risk | Mitigation |
|---|---|
| `v0.2.1` bundles decide little | by design (D-157); §11 lifts the main limit at the source |
| kgwctl's v0.2.0 reports carry no comparison keys | legacy rules in §8.1; everything else undecided, never cleared |
| A new check forgets offline mode | no entry reads could not check; the matrix test fails |
| Live behaviour changes by accident | offline paths run only with `Offline` set; the transform move keeps the existing cache tests unchanged |

## 17. Open questions for the owner

1. **Empty kinds in `v0.2.1` bundles.** A served kind with no objects reads not collected, so KGWUI-004 and 023 are often not assessed until kgwctl records list outcomes. The alternative treats a served registry kind as complete and empty when the `resources` collector is `ok`. That relies on writer behaviour the bundle does not record. Recommendation: keep the strict rule.
2. **Tag order.** `v0.10.0` for this release; Phase 9 moves to `v0.11.0`. Confirm.
3. **Join tolerance.** 30 s; a longer capture leaves KGWUI-024's negative undecided. Confirm, or set another default.
4. **The cross-repo request (§11).** It now also asks kgwctl to record comparison keys in its check report. May it go to kgwctl as one issue after approval?
