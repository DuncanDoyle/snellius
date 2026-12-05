# Bundle library (E16): Design

**Status:** r8, approved by the owner 2026-12-04 (option A; §17 answered). Amended by D-160: §6.4, the evidence model, for sub-phase B.1. r8 follows `reviews/design-codex-r7.md`, whose two remaining items were overlay edge cases: `v0.10.0` has no overlay support, and every observation is a read (§10). r7 took the r6 findings (record status before Events checks, §5.3). Earlier: Reviews so far: `reviews/design-codex.md` (r1, 13 findings), `reviews/design-codex-r2.md` (N1–N8), `reviews/design-codex-r3.md` (7 findings), `reviews/design-codex-r4.md` (5 findings, keeps the scope), `reviews/design-codex-r5.md`. r5 fixed the r4 findings. r6 simplifies after r5: status decisions need `generation > 0` (§7.2), Events lists pass the item checks before they are `Filtered` (§5.3), and a legacy match without a reason is undecided (§8.3), so there are four classes. r4 followed the parent's recommendation in D-157: ship the offline framework and decide only branches that need no ownership chain, no cross-read time join and no label-based proof. **The owner decides this scope (§17 question 1); it changes kgwctl 4c.4's acceptance.** Calls marked (our call) are open to change.
**Date:** 2026-12-04
**Base:** `91e7d1c` (main after #77; the design adds no code)
**Edge:** E16 (program file at kgateway-tooling `386d436`); asks from [snellius#74](https://github.com/DuncanDoyle/snellius/issues/74) and kgwctl Phase 4c design r5 §2 DD-1, §5.2, §7 (kgwctl D-037 … D-040)
**Ships as:** `v0.10.0`, a library-only minor (D-150)
**Decisions:** D-150 … D-157 (§15)
**Code refs:** `file:line` at `91e7d1c`; kgwbundle at `v0.2.1`.

## 1. Intent

A support bundle is one capture of a cluster. kgwctl writes it, and `kgwctl bundle analyze` reads it. Its Phase 4c.4 ("offline recompute") needs the Snellius engine to run once on a bundle, with no cluster. Later, Snellius bundle mode shows a bundle in the UI.

Three review rounds showed that most branches need proof a `v0.2.1` bundle cannot give: an ownership chain checked at assignment time, read times to join separate reads, and labels that redaction cannot have rewritten. Adding proof rules branch by branch did not converge. So this release ships the **framework** and a small, safe decision set:
1. Assembly of one snapshot from a bundle read through `github.com/DuncanDoyle/kgwbundle` `v0.2.1`, or from plain observations, with provenance and conflict handling.
2. Coverage: what each list proves, and "not collected" where nothing is proven.
3. One engine run in offline mode, failing closed per branch.
4. Comparison of recorded and recomputed findings on stable keys, and the result model.
5. Decisions only for **KGWUI-005** and the **controller case of KGWUI-021**. Everything else reads "could not check".
6. The fix for [snellius#79](https://github.com/DuncanDoyle/snellius/issues/79) (§12).

KGWUI-004, 023, 024 and the proxy case of 021 are promoted in a later additive minor. That happens once kgwbundle carries the writer fields of §11. Each promotion gets its own design note and Codex review, starting from the requirements in §7.3.

### Not in this release
- No UI, no API endpoint, no upload, no bundle-mode authorization. These come in bundle mode, after Phase 9.
- No config dump analysis; route joins and convergence read `unknown` (E14).
- No decision that joins separate reads in time, follows an ownership chain or relies on labels.
- No new kgwbundle fields. §11 lists them; they are requested in [kgwctl#24](https://github.com/DuncanDoyle/kgwctl/issues/24).
- No offline opt-in for downstream checks. They read "could not check".

### Anti-goals
- **Missing reads as clean.** Data that is absent, denied, cut, conflicting or not proven never reads as an empty list, a passing check, a healthy install or a cleared finding.
- **A hold matures by time.** The clock never advances.
- **Recorded and recomputed in one list.** They stay apart.
- **Two assessments.** The library publishes one result.
- **A second engine.** Offline runs the same checks, cache transforms and engine as live mode.

## 2. Requirements

| # | Input | Output |
|---|---|---|
| R1 | A readable format-1 or format-0 bundle | Usable observations with provenance; completeness per listing domain (§5) |
| R2 | Two usable observations of one object that disagree | The object is conflicted; every branch that touches it reads "could not check" (§5.4) |
| R3 | A run | `Now` = manifest capture end; fresh engine; one `Compute` |
| R4 | An install the manifest selected, with an identified controller Deployment (§6.2) | KGWUI-005 and the controller case of KGWUI-021 decide for it |
| R5 | Any other branch, and every downstream check | "could not check", applied before dependent checks read the output and before roll-up |
| R6 | Recorded findings, supplied by the caller | Per finding: changed, cleared offline, undecided offline, new offline, on the exact comparison key (§8) |
| R7 | Any result | The Snellius module version; convergence `unknown`; install state never healthy |
| R8 | Plain observations (reads), no archive | The same run. Overlays are not supported in this release (§10) |

## 3. Placement (D-151)

| Piece | Home | Why |
|---|---|---|
| Snapshot facts (Pod and Deployment selection, Service, EndpointSlice and Event facts, CRD metadata, fingerprint) | moved from `pkg/cache` into `internal/cachefacts`, used by the informers and by offline assembly | one copy of each transform; nothing new exported |
| Offline assembly, provenance and conflicts | `pkg/offline`, unexported | not part of the tagged contract |
| Branch matrix and fail-closed rewrite | `pkg/health`, unexported | each rule knows what one snapshot proves |
| Offline mode through evaluation | one `engine.Config` field | one assessment |
| Input, run, result, comparison | `pkg/offline` | no archive import |
| Bundle → input | `pkg/offline/frombundle` | the only package that imports kgwbundle |

Rejected: fake clients behind `cache.ListOnce` (test fakes in production; they ignore the Events field selector; an error cannot say "not collected"); one `pkg/bundle` (clashes with kgwctl's `pkg/bundle`); an exported `cache.Assemble` (unsettled contract).

## 4. Exported API (the E16 contract)

The tagged contract is §4.1 and §4.2. §4.3 lists wiring names that are not part of the contract.

### 4.1 `pkg/offline`

```go
// Input is one observation of a cluster. Completeness is per listing domain;
// anything not listed as complete is not complete (D-152).
type Input struct {
	// Start and End bound the capture; End is the engine's Now.
	Start, End time.Time
	// Observations are every usable object, each with where it came from.
	Observations []Observation
	// Lists state, per input and listing domain, whether the observations
	// that name that list are the whole population (§5).
	Lists []List
	// Discovery is what the API server served, per group version (§5.5).
	Discovery Discovery
	// Installs are the installs the capture selected, with how (§6.2).
	Installs []InstallScope
	// ResourceBound is the -n bound; WorkloadNamespaces the requested
	// workload namespaces (nil for all); OutsideBound those -n left out.
	ResourceBound      string
	WorkloadNamespaces []string
	OutsideBound       []string
	Excluded           []Exclusion
	// UnreliableMessages are objects whose messages or label values redaction
	// may have rewritten (§5.6).
	UnreliableMessages map[objects.Ref]bool
	Notes              []CoverageNote
	// Rejections are the reads and members the run cannot use (§6.4).
	Rejections []Rejection
}

// Rejection is one read or member that holds, or may hold, an object the run
// cannot use. Coverage, list completeness, UID claims and the controller
// decisions read its fields; Reason is only for people (§6.4.1).
type Rejection struct {
	Source, Reason string
	// Domains are where an object it may hold could be; none means anywhere.
	Domains []Domain
	// NoObject marks a member whose content type holds no object, such as a
	// log: it hides no copy, and Domains are not read.
	NoObject bool
	// Lists are the IDs of the lists it leaves not complete.
	Lists []string
	// UIDs are the string metadata.uid values read from its raw bytes.
	UIDs []types.UID
}

// Domain is one place an object could be. A zero Kind is any kind; Cluster
// is cluster-scoped; an empty Namespace without Cluster is any namespace.
type Domain struct {
	Kind      objects.GroupKind
	Namespace string
	Cluster   bool
}

// Observation is one usable object and its provenance.
type Observation struct {
	Object *unstructured.Unstructured
	// Source names the read, such as a bundle path; List is the ID of the
	// list it belongs to, or "" for an independent read.
	Source, List string
	// Observed is when it was read; zero when the source does not say,
	// as in every v0.2.1 bundle.
	Observed Window
}

type List struct {
	ID        string
	Kind      objects.GroupKind
	Namespace string    // "" for cluster-wide
	State     ListState // Complete, Filtered, Denied, Failed, NotCollected
	Reason    string
	// Since is the domain's time filter: older objects were left out on
	// purpose. Non-zero only with State Filtered.
	Since    time.Time
	Observed Window
}

type Window struct{ Start, End time.Time }

type Options struct {
	Registry *extension.Registry // nil means extension.New()
	Pinned   string              // one install ID; empty runs all
}

// Run assembles the snapshot, runs a fresh engine once in offline mode and
// returns its one assessment. It makes no network call.
func Run(ctx context.Context, in Input, o Options) (*Result, error)

// Compare classifies recorded against r per finding (§8).
func Compare(recorded []Recorded, r *Result) []Difference

// Version returns the Snellius module version of the running binary.
func Version() string
```

`Discovery`, `InstallScope`, `Exclusion` and `CoverageNote` are plain data types; their fields follow §5 and §6.2. `Rejection`, `Domain` and `Input.Rejections` are in the contract because frombundle and plain callers must carry the same evidence (§6.4.6). An adapter that rebuilds or merges an `Input` must keep `Rejections`. Controller metrics and a join tolerance are left out of this release; they return additively with the branches that need them (§7.3).

### 4.2 `pkg/offline/frombundle`

```go
// Input converts b under the coverage rules of design §5 and §6.4. It never
// refuses a readable bundle: every gap becomes a list that is not complete,
// a Rejection or a note.
func Input(b *kgwbundle.Bundle) (offline.Input, error)
```

The caller reads the archive with `kgwbundle.Read`. The error is for a programming fault only.

### 4.3 Wiring, not contract
- `cache.Access.NotCollected` and `cache.ModeOffline`.
- `health.Input.Offline` and `engine.Config.Offline` (`*health.Offline`); the engine builds `health.Input` (`pkg/engine/engine.go:484`).
- `health.AvailNotCollected`.
- `health.Finding.Compare *health.CompareData` (`json:"-"`): comparison key and reason token (§8.1), set by the producing branch before IDs are ranked.
- `health.Offline` and its `Controllers` (`map[types.UID]install.Captured`): the identified controller Deployments as captured, by UID (§6.2). `install.NewCaptured` builds one; `install.Captured.Same` holds the comparison at the `pkg/install` boundary (D-016): 005 and the controller 021 decide only when the install's Deployment matches the captured copy in namespace, name, UID, `resourceVersion`, `metadata.generation`, `spec.replicas` and the whole status, so a detector's own copy is never evidence.
- `health.Offline.BuiltInProcess`: true when the install's process source is the built-in `process.Kube` (§6.3). The engine derives it per install from that install's `Hooks.Process`, on a copy of `Config.Offline`.
- `internal/comparekey`: the emitted keys and tokens as Go names (`Key`, `Parse`, `Parts`, `BranchControllerNotReady`, `ReasonScaledToZero`, `ReasonNotReady`, `BranchRolloutController`, `BranchRolloutProxy`, `ReasonProgressDeadline`). The names are implementation wiring; their string values are stable (§7.2, §8.1).
- `health.Report.Offline *health.OfflineReport` (`json:"-"`), nil live: the assessed keys and per-branch outcomes `pkg/offline` reads.
- `health.OfflineReport` and `health.OfflineBranch`: the types of that report.
- `setup.EngineConfig`: the client-free engine configuration Build and an offline run share (§6.1).
- `setup.Selectors`: the detectors' Pod, Deployment and proxy Pod selectors, for the cache and for offline selection.

## 5. Coverage (D-152)

### 5.1 Domains
- **Resource bound** (`-n`): where resource lists were requested. It never filters observations.
- **Listing domains:** completeness per namespace, or cluster-wide, from each list's own records.
- **Discovery scope:** per install, carried for later promotions (§7.3); no decision in this release reads it.

### 5.2 Whole manifest
A manifest is whole when `ItemsOmitted`, `ReplicasOmitted`, `CollectorsOmitted`, `OutsideBoundOmitted`, `WorkloadNamespacesOmitted` and `InstallsOmitted` are 0; no install's discovery scope has `SelectorsOmitted` or `UnwatchedOmitted` above 0; `MemberLimit` is present with `Refused == 0`; `Truncated` is false; `Finalization` is `complete`; `Metadata(ManifestFile).Clipped` is false. An unlisted payload member is never evidence.

### 5.3 Completeness in `v0.2.1`

| Input | Complete in a namespace when |
|---|---|
| Workload lists (Pods, Deployments, Services, EndpointSlices) | all hold (D-160): (1) the path's class is evidence (§6.4.1) and the member decodes as a `List`; every item has the expected kind, that namespace, a name and a UID; no two items share a name or a UID; (2) the domain was requested: the namespace is listed in `WorkloadNamespaces`, or that is nil and `workloads/<file>` has no record (the cluster-wide read succeeded); (3) no rejection touches the list's domain, kind · namespace (§6.4.1). Only rejections invalidate it: the manifest fields and collector outcomes of §6.4.3 that count are rejections, `CollectorsOmitted` among them; `InstallsOmitted`, `ReplicasOmitted`, `OutsideBoundOmitted`, discovery scope cuts, and `WorkloadNamespacesOmitted` for a listed namespace are not. A failed item check makes the list `NotCollected` and keeps no item |
| Events | never `Complete`. The record-status mapping below applies first: a `denied` record gives `Denied`, `failed`, `timeout` or `dropped` gives `Failed`, and so on, with no items (review r6). Only a usable record then goes through the workload item checks: it decodes as a `List`, every item is an Event of that namespace with a name and a UID, and no two items share a name or a UID. A usable record that fails decode or these checks is `NotCollected` and keeps no item. The writer drops Events whose latest time is before `Window.Since`, so a list that passes the checks, even an empty one, is `Filtered`, with the filter in the listing domain: `List.Since = Window.Since` (review r4 #3). An empty Events list never proves "no Events" |
| Namespaces | `WorkloadNamespaces` set and not clipped, and every listed namespace has a usable `namespace.yaml` whose name matches |
| A resource kind | **Not evaluated in `v0.10.0` (D-158): lists read `NotCollected`; usable members whose path matches and whose group version usable discovery serves are observations.** When a promotion needs it: the manifest is whole; the `resources` collector is `ok`; no record at `resources`, `resources/<group>`, `resources/<group>/<Kind>` or below is not `ok`; every record of the kind is usable and its object matches its path; the kind has at least one record. A served kind with no records is `NotCollected`; exclusions make it `Filtered` |
| Proxy Pods | **Not evaluated in `v0.10.0` (D-158).** When a promotion needs it: `ProxyInventory.Valid()` with status `ok`, and `replicas` equals the proxy replicas listed, each with its records; only in the inventory's own domain |
| CRDs | `DecodeCRDs` usable and no CRD has `ClippedAnnotations`; in `v0.10.0` a coverage note only, never a CRD list (D-158) |

Record statuses: `denied` → `Denied`; `failed`, `timeout`, `dropped` → `Failed`; `skipped`, `disabled` and any evidence reason → `NotCollected`. This mapping applies to a path whose records hold no response; a record that held a response and lost it is a rejection (§6.4.1). A failure record at a cluster-wide or namespace-list path also sets that listing domain, and a requested read with no record is a rejection (§6.4.2). Format 0: every input in `Missing()` is `NotCollected`. `Observed` stays zero: `capturedAt` is staging time, not a read window (review r3 #5).

### 5.4 Provenance, duplicates and conflicts
The writer reads some objects twice: controller Deployments in `install/` and `workloads/`, GatewayClasses in `install/` and `resources/`.
- **Same object.** Two observations of one group, kind, namespace and name are one object when both carry a non-empty UID and `resourceVersion`, these are equal, and the normalized objects (§10) are exactly equal: the same canonical JSON encoding. Any other difference, labels, annotations, condition messages and managedFields included, makes the object conflicted, whichever copy assembly would keep. A Deployment copy that does not decode as a Deployment also makes it conflicted. Every UID of a rejection (§6.4.1) conflicts every object claiming that UID. For a member `frombundle` cannot use, the UIDs are the string `metadata.uid` of the top-level object and of every item, read from the member's committed bytes under kgwbundle's YAML limits, whatever the evidence gate said, so a truncated or unverified member still claims its UIDs. For an observation assembly cannot use, it is the raw UID. The controller decisions do not depend on that recovery: a rejection in the controller's evidence domain blocks them by itself (§6.4.3). When either tuple is empty, as in the writer's Namespace files, which hold only name and labels, the observations are one object only if their content is equal (for Namespaces: name and labels). Two empty tuples are never equal by themselves (review r3 #4).
- **Conflict.** Otherwise the object is **conflicted**. Assembly keeps the copy from the list that is complete for its domain, else an independent read, else a list copy. So the snapshot, the detector, the captured copy and the freshness guards read the qualifying copy itself (§6.2); an install whose kept copy does not qualify is not identified. Every branch whose subject or prerequisite touches a conflicted object reads "could not check".
- **Complete populations stay closed.** An observation that names no list, or another list, never enters a population another list declared complete. If a complete list lacks an object an independent read holds, the object is conflicted and that list no longer counts as complete.

### 5.5 Discovery, client-free
`Discovery` holds, per group version: `Served` (with its resource list), `Absent`, or `Unknown`. A named failure makes its group version `Unknown`; an unattributed failure, or format 0, makes all of them `Unknown`.
- **Engine resolver.** Per registry descriptor, in version order: a `Served` group version that lists the resource resolves the kind; a `Served` one without it, or an `Absent` one, moves on, as `kinds.Resolve` does (`pkg/kinds/kinds.go:90`); an `Unknown` one makes the kind unknown. An unknown kind stays in the served list with its lists `NotCollected`, at the version of its usable observations when there are any.
- **Reference Catalog.** `kinds.NewCatalog(served, unknown)` (`pkg/kinds/catalog.go:24`), with the groups of `Unknown` group versions unknown; format 0 or an unattributed failure gives a Catalog that knows no group.

### 5.6 Redaction
`kgwbundle.UnreliableMessages` true puts the file's objects in `UnreliableMessages`. Its rule covers condition messages, label values and Prometheus samples. No decision in this release parses a message or a label. Promotions that do must treat those objects as unknown (§7.3).

## 6. Engine run

### 6.1 One run (D-153)
- `Now` and a fixed clock at the manifest `End`. Fresh engine, one `Compute`; `Model.Next` and `Report.Next` are ignored.
- The engine config comes from `setup.Build`'s wiring (`pkg/setup/setup.go:114`), with the resolver and Catalog of §5.5 in place of the discovery client. If `setup.Build` needs clients it cannot get offline, the builder splits out a client-free part that both call.
- `engine.Config.Offline` is set, and the fail-closed rewrite of §7.1 runs inside `health.Evaluate`.
- The scope verifier is off. No controller metrics, proxy stats or logs reach the collected values.

### 6.2 Identifying the controller Deployment (reviews r3 #1, #7; r4 #5)
005 and the controller case of 021 need the install's controller Deployment, and nothing else. They need no ownership chain: no class, Gateway or route edge, and no competing-install population. The rule is stated on `offline.Input`, so the archive path and the plain-input path are the same. The Deployment is identified when all hold:
1. **Selected.** `Input.Installs` lists the install by namespace and Deployment name (`InstallScope{Namespace, Deployment, Chosen}`). `frombundle` fills it from the manifest's `Scope.Installs`, `chosen` either `flag` (`--install`) or `detected`. A plain-input caller fills it itself with what it selected. An install the engine detects but `Input.Installs` does not list reads "could not check" with a note. `InstallsOmitted` above 0 does not block the listed installs; it only means others may exist, so the result says so. Incomplete writer detection works the same way.
2. **Observed and unconflicted.** At least one qualifying read of the Deployment exists: one in a `Complete` Deployments list of its namespace, or an independent read (`List == ""`), such as `install/<ns>/<name>.yaml` or a caller's own get. A Deployment seen only in an incomplete list is not identified, so 005 and controller 021 read "could not check" for it. All usable observations, including those from incomplete lists, still take part in conflict detection, and the object must not be conflicted (§5.4).
3. **Matched.** The engine's pack detector detects an install whose Deployment has that UID.
4. **Clean evidence domain.** No conflict and no rejection touches the controller evidence domain of the Deployment (§6.4.3). Gaps outside that domain stay in coverage and do not block.

The install ID in the result is the engine's, which is the same form kgwctl records (`<namespace>.<name>`).

### 6.3 Process data for controller 021 (review r4 #2)
The live rollout check reads the install's `process.Source` hook (`pkg/health/process.go:432`). A pack may supply its own source, which can report no rollout even when the captured Deployment shows one. Offline, the controller case of 021 decides only when the install's process source is the built-in `process.Kube`. Only the value type `process.Kube` counts: a pointer to it, a wrapper around it, or no source reads as another source. With any other source the branch reads "could not check".

Why could not check, and not "ignore the hook": a pack supplies its own source when Deployments do not describe its processes, for example on another platform. Reading the Deployment anyway would decide from evidence the pack says is not authoritative. Failing closed keeps the hook's meaning and cannot clear a finding by accident. A test registers a pack with a custom source that returns no rollout and checks that 021 reads "could not check" and a recorded 021 stays undecided.

### 6.4 Evidence model (D-160)
One structured value, the **rejection**, is the source for coverage, list completeness, UID claims and the controller decisions. Every rule below reads its fields. No rule reads note text, and no observation without an object stands for a gap.

#### 6.4.1 The rejection record
A rejection is one read or member that holds, or may hold, an object the run cannot use. Its type is in §4.1.

**Domain.** `Domains` and `NoObject` say where a copy it hides could be. The domains are the union of two sources:
- **Place:** the member path (table below), or for an observation, the domain of each list declared with the ID it names.
- **Content:** the objects read from the raw bytes: the top-level value unless its kind is `List`, and every entry of a top-level `items` array. Each gives one domain from its group and kind and its `metadata.namespace`.

A wildcard is used only for what is unknown: a kind that cannot be read is any kind, a namespace that cannot be read or is absent on a namespaced place is any namespace, and an absent namespace on a cluster-scoped place is cluster. A cluster-wide list of a namespaced kind is that kind in any namespace. When the bytes do not parse, the place alone sets the domains. A place this release does not know gives no domain, which means anywhere.

A rejection **touches** a domain, kind K in namespace N, when it is not `NoObject` and either it has no domains or one of its domains has kind K or any kind, and namespace N or any namespace.

| Place | Kind · namespace |
|---|---|
| `workloads/<ns>/<file>`, a workload or Events file | the file's kind · `<ns>` |
| `workloads/<ns>/namespace.yaml` | Namespace · cluster |
| `workloads/<file>` (the cluster-wide record) | the file's kind · any |
| `install/<ns>/<name>.yaml`; `install/_cluster/<name>.yaml` | Deployment · `<ns>`; GatewayClass · cluster |
| `resources/<group>/<Kind>/<ns>/<name>.yaml` | that kind · `<ns>`, cluster under `_cluster` |
| `cluster/served.json`, `cluster/crds.json`, and each opaque path (`cluster/version.json`, `check/check.json`, controller and proxy logs, metrics and admin files) | `NoObject` when the content types agree (below) |
| any other path; the manifest | no domain: anywhere |
| an observation | its raw kind and namespace, and the domains of the list ID it names |

**Rules that apply per record, first.** Before any class is chosen, frombundle emits these rejections. Each is independent of the class of its path and of every other rule.
- **A failed or denied Deployments LIST** blocks its domain, even when a usable member is committed at the same path. It applies only to request-error records: a record that is not `ok` and has no content type. A typed drop is handled only by the lost-response rule below, so one record never gives two rejections. The record's path decides its read domain first:

  | Path | Read domain |
  |---|---|
  | `workloads/<ns>/deployments.yaml`, `workloads/deployments.yaml`, `resources/apps/Deployment` and below | Deployments: the rule applies |
  | `workloads/<ns>/<file>` or `workloads/<file>` for another file; `resources/<group>/<Kind>` and below for another kind; `resources/<group>` for a group other than `apps` | that kind or group: not Deployments |
  | `install/_cluster` | GatewayClass (`collect/install.go:90-97`): not Deployments |
  | `proxies`, `proxies/<ns>` (the Pod inventory scoped by `-n`), `controller/<ns>`, and below each | the Pod inventory and per-Pod reads (`internal/bundle/inventory.go:73-97`): not Deployments |
  | `cluster/served.json` | API discovery (`collect/api.go:60-66`): not Deployments |
  | `cluster/crds.json` | the CRD metadata LIST (`collect/api.go:115-129`): not Deployments |
  | `resources` | partial API discovery or an invalid group or kind, before any Deployment object request (`collect/resources.go:127-136`, `213-228`): exempt |
  | `install` | file-name validation before the Deployment GET (`collect/install.go:71-83`): exempt |
  | `cluster` | incomplete API discovery, after a discovery request that cannot return Deployment objects (`collect/api.go:60-72`): exempt |
  | `install/<ns>/<name>.yaml` | a single GET whatever its `list` operation label says (`collect/install.go:71-83`): no LIST rule, so it keeps its fallback |
  | any other path | no known domain: the rule applies when `Source.Operation` is `list` |

  With these domains, `writer/proxy-inventory-failed` (a failed `list` at `proxies`) and `writer/partial-discovery` (failures at `resources`, `install/_cluster` and `cluster`) still decide. The domain is Deployment in the record's namespace (path or `Source.Namespace`), or in any namespace when that is cluster-wide or unknown. The reason: `collect.list` keeps the pages it read and returns only the error when a later page fails (`collect/resources.go:278-300`, used by `collect/workloads.go:48-72`), so a `v0.2.1` record cannot tell a first-page failure from a later one. The list state of §5.3 still applies. A writer signal "no page received" is a candidate writer field (§11).
- **A record that held a response and lost it** is one rejection per record: a record of any status with a content type that committed no usable member. The writer starts every object write with content type `object` (`sink.go:27`, `records.go:132`). It keeps that type when it drops the response at the size cap or structure limit (`sink.go:48-53`), or at the member limit or archive budget (`commit.go:92-111`). So two refused members at one path are two rejections. An untyped LIST error and a typed refusal at one path are exactly two: one LIST rejection and one refusal rejection.

**One class per archive path.** frombundle then reads every record of a path P, and P's payload member, once. It gives P exactly one class:
1. **Evidence:** exactly one `ok` record, committed and passing `kgwbundle.ItemEvidence`; every other record of P is not `ok`, has no content type and is not a Deployments LIST failure; a reader consumes the member and accepts it.
2. **No response:** every record of P is not `ok`, has no content type and is not a Deployments LIST failure, and P has no member. The writer records an API error this way: `sink.Error` writes a record with no content type (kgwctl `80e9817`, `internal/bundle/sink.go:186-199`). This is a list state (§5.3). It is no copy, so another qualifying read may decide (D-159). A failed or denied GET at `install/<ns>/<name>.yaml` is in this class.
3. **Rejection:** anything else that the per-record rules do not already cover, as one rejection whose `Reason` is the first that applies:
   - several `ok` records;
   - an `ok` record that fails `kgwbundle.ItemEvidence`: truncated, uncommitted, size mismatch, unverified source;
   - a member without a committed `ok` record of its size (`Bundle.Unlisted`);
   - a reader rejection: no decode, not one object or not a `List`, path mismatch, item checks (§5.3), first read-back not a fixed point (§10), not served (§5.5);
   - an `ok` member no reader consumes.

The rejection's domains come from P's place, and from the content of its committed bytes when there are any. `NoObject` needs affirmative evidence: P has at least one record, and every record of P carries a content type that holds no object (`text`, `prometheus`, `json` or `config-dump`; only `object` holds objects). The manifest records alone settle this, so a size-mismatched log with no committed bytes is still `NoObject`. A record with content type `object`, or with no content type, keeps the object-capable domain: the place's domain for a known object path, else anywhere. A known opaque path whose records carry a non-object type other than the one the path expects is still unconsumed and noted, but it hides no copy. Its `Lists` is P's one list, if frombundle builds one. Its `UIDs` come from one scan of P's committed bytes under kgwbundle's YAML limits, whatever the evidence gate said (§5.4). A `NoObject` rejection carries no UIDs.

**Other emitters.**

| Emitter | Rejection | `Lists` | `UIDs` |
|---|---|---|---|
| frombundle | a manifest field that can hide a copy (§6.4.3) | — | — |
| frombundle | collector outcomes: an unknown collector; a Deployment-capable collector that is late, failed or timed out (§6.4.3) | — | — |
| frombundle | a positive `Excluded` count for `apps/Deployment` or for the folded kind `other` (§6.4.3) | — | — |
| frombundle | a requested read with no outcome (§6.4.2) | the expected list | — |
| assembly | an observation with no object, kind or name | the list it names | raw UID |
| assembly | an observation that fails the JSON fixed point or the typed round-trip (§10) | its list | raw UID |
| assembly | list membership and list IDs (§6.4.5) | the lists involved | — |

**What derives from it.** Assembly takes `Input.Rejections`, adds its own, and then:
1. **Coverage:** one note per rejection, `{Input: Source, Reason: Reason}`. frombundle writes `Input.Notes` only for what is not a rejection: inputs not evaluated, outside-bound namespaces, `InstallsOmitted`, discovery failures, the CRD metadata state, format-0 inputs, and manifest cuts that hide no copy.
2. **Lists:** a rejection makes each list in `Lists` not complete, whatever its declared state. A complete list is also not complete when any rejection touches its domain (§5.3).
3. **Conflicts:** each UID conflicts every object that claims it (§5.4). A conflicted object makes its lists not complete, as before, and gets one coverage note.

#### 6.4.2 Expected reads (frombundle)
frombundle derives from the manifest's request which reads must have an outcome. An outcome is any record at the path; its class then decides (§6.4.1). A requested read with no record is a rejection whose `Lists` holds the expected ID, and frombundle adds that list as `NotCollected`, reason "requested, no outcome". A collector whose entry has status `skipped` expects no reads. Any other status, or no entry, expects them.

| Collector and request | Expected record |
|---|---|
| `workloads`, `WorkloadNamespaces` listed | `workloads/<ns>/<file>` for each listed namespace and each workload and Events file; `workloads/<ns>/namespace.yaml` for each listed namespace, the `-n` namespace and each install namespace |
| `workloads`, `WorkloadNamespaces` nil | `workloads/<ns>/deployments.yaml` for each selected install namespace, unless `workloads/deployments.yaml` has a record (the cluster-wide list failed). This is a conservative choice: the writer writes a file only for a namespace that held items (kgwctl `collect/workloads.go:48-72`), so a missing file cannot tell an empty partition from a lost record |
| `install` | `install/<ns>/<deployment>.yaml` for each `Scope.Installs` entry |
| `resources` | none: `v0.2.1` records no list of requested kinds, and an empty kind writes no record (D-158) |

A failure record also sets its listing domain (review finding 5). It is never `Complete`:
- With `WorkloadNamespaces` nil, a record at `workloads/<file>` is the cluster-wide list (`Namespace: ""`) of that kind, in the state §5.3 maps from its status.
- A record at `resources/<group>/<Kind>`, or under `-n` at `resources/<group>/<Kind>/<ns>`, is that domain's list in its mapped state, instead of `NotCollected` (D-158).

#### 6.4.3 The controller evidence domain
For a selected install whose controller Deployment `D` is in namespace `N` (§6.2), the evidence domain is:
1. D's qualifying read (§6.2 rule 2);
2. every Deployment object in N;
3. the Deployment reads requested in N (§6.4.2);
4. the manifest fields that could hide a copy of a Deployment in N.

005 and the controller 021 decide for that install only when both hold:
- no Deployment in N is conflicted: copies disagree, a UID is claimed twice or by a rejection, a complete list misses it, or it does not decode (§5.4);
- no rejection touches `apps/Deployment` in N (§6.4.1).

Otherwise `identify` does not identify D. Both branches read could not check (§7.2), and one coverage note names the install and the first blocking item by source. Other installs are not affected. A conflict of a Deployment in another namespace stays local to that namespace, unless a UID claim links it to D.

Manifest fields:

| Field | Blocks | Why |
|---|---|---|
| `ItemsOmitted > 0`, `Truncated` | yes, anywhere | an omitted record may be a copy, or the outcome of a read in N |
| `MemberLimit.Limit <= 0` (not recorded) | yes, anywhere | the writer's limits are unknown |
| `MemberLimit.Refused > 0` | not by itself | each refused member keeps its record, dropped with its content type, so its path is a rejection in its own domain (§6.4.1) |
| `Finalization` not `complete` | yes, anywhere | records may be missing |
| `WorkloadNamespacesOmitted > 0` | Deployment · N, for each install namespace N that `WorkloadNamespaces` does not list | the expected reads of N are unknown |
| `InstallsOmitted` | no | §6.2 rule 1 |
| a collector this release does not know (any name other than the ten built-ins below) | yes, anywhere, whatever it wrote | the guarantee covers only the built-in collectors (below) |
| `install`, `workloads` or `resources` with status `failed` or `timeout`, any status this release does not know, or `Late > 0` | yes, anywhere; `Finalization: complete` does not lift it | seal discards in-flight writes without a path record (kgwctl `internal/bundle/writer.go:155-161`, `run.go:150`), and a response that reaches seal before its sink call leaves no record and no late count (`staging.go:16-20`) |
| `install`, `workloads` or `resources` with status `partial` or `skipped` | not by itself | `partial` means the collector finished and each failed item has its own record, which the per-record rules classify |
| `version`, `api`, `check`, `logs`, `controller-metrics`, `proxy-metrics`, `proxy-admin` with any status or `Late` | no | they write no objects; a coverage note |
| `CollectorsOmitted > 0` | yes, anywhere | an omitted entry may be an unknown collector or carry a late count |
| a positive `Excluded` count of kind `other`, any reason | yes, anywhere | above 1,024 kind and reason entries the writer folds the tail, sorted by kind, into `kind: other` without setting `ItemsOmitted` or `Truncated` (kgwctl `internal/bundle/writer.go:192-205`, `manifest.go:351-384`), so it may hold Deployments; the `resources` collector can reach the cap from discovery alone (`collect/resources.go:56-60`, `246-252`) |
| an `Excluded` count of kind `apps/Deployment`, any reason | yes, anywhere | the writer keeps only a count by kind and reason, with no namespace (`sink.go:202-215`), and `Env.Keep` can drop a Deployment in the install namespace |
| `ReplicasOmitted`, `OutsideBoundOmitted`, discovery `SelectorsOmitted` and `UnwatchedOmitted` | no | they hold no Deployment copy |
| the manifest `Clipped` flag | not read | it only sums the counters above |

These do not block and stay in `Result.Coverage`: a namespace outside the `-n` bound (never requested); a clipped CRD annotation; an unusable `served.json`; a cut or size-mismatched log; an unverified proxy file; a rejected Pods list; a rejected Deployments list of another namespace whose bytes name only that namespace; a denied or failed GET of D (no response, so the workload copy decides).

These do block, even beside a usable copy: a Deployment response in N that the writer dropped after the read; a failed or denied Deployments LIST of N or of the whole cluster, even with a committed retry (a later page may have been lost); a Deployment-capable collector that failed, timed out or was late at seal; any excluded Deployment; any unknown collector. A capture whose role cannot list Deployments in N therefore reads could not check. `writer/reader-role-only` still decides, because its denied records are proxy files and the controller log.

**Scope of the guarantee.** A `v0.2.1` bundle does not account for every read, so the guarantee is narrowed with coarse rules instead of more path logic. It covers only kgwctl's built-in collectors at `80e9817`: `install`, `workloads`, `resources`, `version`, `api`, `check`, `logs`, `controller-metrics`, `proxy-metrics` and `proxy-admin`. A bundle from a downstream build that registers its own collectors does not decide 005 or the controller 021 in `v0.10.0`; its coverage is still reported. Per-collector read accounting is a candidate writer field (§11).

Writer fixtures: `bounded-manifest` and `cut-manifest` (items omitted and an unknown collector) and `v0.1.1` (no member limit) read could not check. Every other `writer/*` fixture decides, including `outside-bound`, `truncated-ok-log`, `identity-changed`, `reader-role-only` and `partial-discovery` (its `resources` and `install` are `partial`; its failure records are at the exempt `resources` path and at `install/_cluster`).

**The Q8 protections.**

| Protection | In this model |
|---|---|
| The kept copy is the qualifying copy, chosen once after list invalidation (§5.4, §6.2 rule 2) | stays as is |
| JSON fixed point, typed round-trip (§10), frombundle's first read-back check | stay; a failure is a rejection, not a UID stub observation |
| UID claims of unusable copies: top-level and items, from committed bytes | move into `Rejection.UIDs` |
| One `ok` record per path, committed and usable; every `ok` member consumed | stay, inside the one class per path |
| Content type for consumed opaque paths | stays; all records of the path decide between `NoObject` and an object-capable domain |
| Path-implied kind and namespace; raw kind and namespace of dropped observations | become the rejection domain |
| Namespace-wide Deployment evidence | becomes this domain rule |
| Whole-manifest gate | narrowed to the fields above |
| A record with no response wrote no copy; `InstallsOmitted` allowed | stay, narrowed to untyped records that are not a Deployments LIST |
| Whole-capture gate, its note allowlist, the unattributed-discovery gate | go away: notes never decide, and each member a discovery failure leaves unproven is its own rejection |

#### 6.4.4 Checks with no enabled branch
Offline, `health.Evaluate` does not call `Run` for a check without a decide-now branch: a matrix entry whose branches all could not check, or no entry, which includes every downstream and pack check. The pre-run test and the rewrite share one matrix lookup, with its check that the registered check has the entry's concrete type, so a pack check that reuses a built-in name is never eligible. It builds the result directly: no findings, the could-not-check result with `Required: true` and the matrix reason, and each branch recorded as could not check. Dependent checks read that output, and roll-up counts it (§7.1). Memo, Store, Hold and wake time are not touched. A check with a decide-now branch runs, and the rewrite of §7.1 applies.

#### 6.4.5 Plain input
The same model applies to an `offline.Input` the caller builds. The caller states each read as a list or an independent observation. A read that failed before any response is a list in state `Failed` or `Denied`. A response it could not use, including the pages of a LIST that failed on a later page, is a `Rejection`, with its domain and UIDs.

Assembly checks list membership before it uses completeness:
- An observation with an empty `List` is an independent read; no membership check applies.
- An object belongs to list L when its group and kind are L's and L is cluster-wide (`Namespace: ""`) or the object is in L's namespace. When L's kind is Namespace, a Namespace object belongs when its name is L's namespace (the projected Namespace files of §5.3). No other list has that exception.
- A member outside its list's domain is an assembly rejection. Its `Lists` holds L, and its domains are L's domain and the object's own. So L is not complete, none of its members qualify, and the object stays an observation for conflict detection. A Deployments list for A with a member from B blocks A and B and no other namespace. A cluster-wide Deployments list gives Deployment in any namespace.
- A list ID declared more than once, or empty, is a rejection with the domains of every declaration and every one of those lists in `Lists`. Input order never decides which install is blocked. Its members qualify nowhere.
- An observation naming an undeclared list ID is a rejection with the object's own domain. It qualifies nowhere.

#### 6.4.6 Public API
The rejection must cross from frombundle to `offline.Run`, so `offline.Input` gains `Rejections []Rejection` and `pkg/offline` gains `Rejection` and `Domain` (§4.1). The owner approved this API change on 2026-12-05. Exported, because:
1. frombundle and plain callers must express the same evidence (R8; review finding 1).
2. A hidden channel, such as an unexported field set through an internal package, fails open: a caller that rebuilds or merges an `Input` drops the rejections silently, and more could clear.
3. Observations without an object, the only channel without a new field, are what made coverage, conflicts and the gate disagree (review findings 2 and 3).

The domain representation is settled here: a list of `Domain` values, so a union of known places needs no wildcard, and none means anywhere. An adapter that rebuilds, filters or merges an `Input` must keep `Rejections`; dropping them can clear more. `Observation`, `List`, `CoverageNote` and the `frombundle.Input` signature do not change. An observation with a nil object is still accepted and becomes an assembly rejection. The change is additive and lands before `v0.10.0` is tagged. A new field breaks an unkeyed `Input` literal; callers use keyed literals.

#### 6.4.7 Where each finding is handled

| Finding or rule | Handled by |
|---|---|
| Review 1: a plain list with members from another namespace | §6.4.5 membership |
| Review 2: a requested Deployment read whose record vanished | §6.4.2 expected reads |
| Review 3: a blocked decision leaves its list complete; a `.yml` member's UID is not recovered | §6.4.1: one rejection sets `Lists` and `UIDs`; unconsumed members recover UIDs |
| Review 4: the whole-capture gate is too broad | §6.4.3 |
| Review 5: cluster-wide and `-n` list failures lose their domain | §6.4.2 failure records |
| Review 7: checks with no enabled branch still run | §6.4.4 |
| Q8 rules, rounds 1–10 | §6.4.3, the Q8 protections table |
| Design review 1: a response dropped after the read | §6.4.1 class 3: a record with a content type and no usable member |
| Design review 2: unrelated cuts take away the qualifying read | §5.3 workload row: completeness from rejections that touch its domain; the nil-scope choice in §6.4.2 |
| Design review 3: opaque classification over several records | §6.4.1: one class per archive path |
| Design review 4: a malformed plain list made global | §6.4.5: the union of known domains |
| Design review 5, 6: test expectations | the B.1 row of the plan |
| Design re-review 1: a LIST that fails after some pages | §6.4.1 class 3, the Deployments LIST rule |
| Design re-review 2: writes discarded at seal | §6.4.3 manifest table, `CollectorEntry.Late` |
| Design re-review 3: opaque and downstream artifacts | §6.4.1, affirmative `NoObject`; downstream collectors are outside the guarantee (§6.4.3) |
| Design re-review 4: two refusals at one path | §6.4.1 class 3, one rejection per lost response |
| Design re-review 5, 6: test contract | the B.1 row of the plan |
| Third review 1: a committed retry masks a failed LIST | §6.4.1, per-record rules before the class |
| Third review 2: a response lost at seal with `Late == 0` | §6.4.3, collector outcomes |
| Third review 3: downstream LIST failures and Deployment exclusions | §6.4.3, unknown collectors and `Excluded`; scope of the guarantee |
| Third review 4: `CollectorsOmitted` exemption | §5.3 workload row |
| Third review 5, 6: controls and refusal counts | §6.4.1; the B.1 row of the plan |

## 7. Offline rules (D-153, D-157)

### 7.1 Fail closed per branch
- Each registered check has a matrix entry per branch (§7.2). A test fails when a registered check, a branch or a code it raises has no entry.
- A check with no decide-now branch does not run offline; its could-not-check result is built without `Run` (§6.4.4).
- Inside `health.Evaluate`, after each check runs and **before its output is stored for dependent checks** (`RunContext.Output`, `pkg/health/rollup.go:189`) **and before roll-up**, the rewrite keeps only findings and OK results of decide-now branches whose prerequisites hold. Everything else becomes "could not check": no finding, not OK, `AvailNotCollected` or a matrix reason. This covers checks that return OK with no findings live, such as `backend status` on an empty Backend set (`backend.go:43`), `status progress` with no 003 warning (`freshness.go:143`), and a fresh 024 release state (`withheld.go:126`).
- **Roll-up offline.** `RollUp` ignores not-available results live (`pkg/health/rollup.go:30`). Offline, any could-not-check result makes the install `unknown`, so no offline install is healthy.
- A decide-now branch marks the exact subject it **assessed** (code, branch, subject, meaning key). Only that exact key can clear a recorded finding (§8.3).
- A check without an entry, which includes every downstream check, reads "could not check".

### 7.2 Branch matrix

Every registered check (`pkg/health/checks.go:27-30`), in run order.

| Check | Code · branch | `v0.10.0` | Prerequisite for an assessed subject | Positive evidence |
|---|---|---|---|---|
| controller pods | 005 · not ready | **decide** | the controller Deployment identified (§6.2); its status current: `metadata.generation > 0` and `status.observedGeneration == metadata.generation` (reviews r4 #1, r5). Exception: `spec.replicas: 0` decides "scaled to 0" from spec alone | `notReady` (`checks.go:227`): desired 0, or ready replicas below desired. Pods only add detail; incomplete Pods never block. Stale status: could not check, no finding and no clearance |
| rollouts | 021 · controller | **decide** | the controller Deployment identified (§6.2); its status current (`generation > 0` and `observedGeneration == generation`); the install's process source is the built-in `process.Kube` (§6.3) | the Progressing condition's reason is `ProgressDeadlineExceeded`, which the extractor reads as not progressing (`process/kube.go:130`), and at least one ready replica (`process.go:434`). A `ProgressDeadlineExceeded` on stale status never decides: the extractor accepts it before it checks the generation, so the offline guard runs first |
| rollouts | 021 · proxy | could not check | — | see §7.3 |
| watched namespaces | 004 | could not check | — | see §7.3 |
| backend endpoints | 023 | could not check | — | see §7.3 |
| withheld config | 024 · withheld, released | could not check | — | see §7.3 |
| cluster access, served kinds, controller scope | 008 | could not check | — | coverage notes replace it |
| resource status | 002, 003, 011 (declared, computed and orphan), 013, 014, 015, 016 (status and computed), 012 (policy-target verifier), 017 | could not check | — | see §7.3 |
| gateway proxies | 006, 010 | could not check | — | grace; proxy Deployment per Gateway |
| xDS rejects | 001 gauge; 001 growth (history, `xds.go:154`); restart hold (`xds.go:147`); 008 unavailable or stale (`xds.go:126-135`) | could not check | — | — |
| gateway ownership | 009 | could not check | — | — |
| scope matches controller | 007, 008 | could not check | — | persistence |
| backend status | 002 · Backend | could not check | — | — |
| restarts, probes | 019, 020 | could not check | — | history |
| version skew | 022 | could not check | — | settle suppression (`skew.go:85`) |
| proxy stats | 025, 026 | could not check | — | — |
| computed views | 012 | could not check | — | persistence and `Mature` |
| status progress | 018 | could not check | — | — |

The 021 branches carry the outcome labels `controller` and `proxy`, and each 021 finding has an internal tag for its producing branch, so a proxy 021 can never withdraw or join the controller assessment. Only the `controller` branch has a comparison key (§8.1); the proxy branch has its outcome label and internal tag only.

### 7.3 Promotion requirements (kept from the r2 and r3 reviews)
Each promotion is an additive minor with its own design note and Codex review. It starts only after kgwbundle carries the §11 fields it needs.

| Branch | Must prove before it decides |
|---|---|
| All cross-read branches | read windows per item and per list (§11), and a defined mapping from them to a join tolerance; never `capturedAt` |
| Ownership (004, 023, 024, proxy 021) | one scope and ownership proof used **at assignment**, matching the live order (`pkg/install/assign.go:144`, `219`): the install exists; GatewayClass → install; Gateway → class and the Gateway's own namespace in scope; ListenerSet → Gateway and its namespace in scope; direct route parent; competing installs ruled out from a complete install list (§11 install completeness), not only `InstallsOmitted == 0` under `--install` or incomplete detection. A post-check filter cannot recover a candidate the assignment discarded (r3 #1) |
| Labels (004, 023) | label provenance: no decision from a label that redaction may have rewritten (Namespace labels for selector scope; `kubernetes.io/service-name` on EndpointSlices) (r3 #4) |
| 004 | the gates of kgwctl §7: undecided when route lists are filtered or failed, or `-n` bounded the run (r3 #6); the first-matching-parent rule: a recorded `(route, P)` clears only with proof that `P` no longer qualifies |
| 023 | route membership and the status writer check (`endpoints.go:211`); the live `anyReady` predicate, not the display count from the larger address family (`endpoints.go:276`); slices joined to the Service by owner UID, not by name, so a recreated Service cannot clear or corroborate (r3 #2); the Service and slice populations as complete lists with read windows; the 30 s hold stays unestablished |
| 024 positive | a non-zero Gateway `creationTimestamp` at or before the sample's read window (Go's zero time precedes every start); proven Gateway attribution; the Pod's sample read window; the negative needs proof that a scrape without the series means "not withheld" |
| 021 proxy | the proxy Deployment proven to belong to this Gateway incarnation by owner UID; `LookupProxyDeployment` matches by name and label only (`pkg/process/kube.go:81`) (r3 #3) |
| 002, 014, 017 | the exact current block: listener, route parent or policy ancestor entry, current for the generation, written by the install's controller, through the pack's policy predicates (`own/status.go:176`); for 017 a complete peer population |
| 013, 015 | message rules (§5.6) |
| 018 | a numerator from eligible 003 candidates, a complete denominator, and 5 min |
| Resource kinds and proxy Pods (D-158) | completeness per §5.3, with the step 4 review findings: a record at the exact namespace-list path and its descendants; scope from usable discovery at the member's own group version and kind; overflow exclusions block every kind they could apply to; distinct replica identities, the inventory record itself, and both writer record forms (exact replica path with a matching UID, or a descendant) |

### 7.4 Convergence
The result carries `Convergence: "unknown"` for every Gateway (E14).

## 8. Result and comparison (D-154)

### 8.1 Comparison data
Finding IDs rank siblings and can move when a sibling clears (`pkg/health/identity.go:273`). The producing branch sets `Finding.Compare`: the **comparison key** (install, code, branch, subject ref, meaning key) and the **reason token**, as explicit fields, never parsed from text. **Equality** is severity plus reason token; facts are shown, not compared (§17 question 4).

| Code · branch | Subject | Meaning key | Reason token | Legacy report (no comparison data) |
|---|---|---|---|---|
| 005 · `not-ready` | the controller Deployment | — | `scaled-to-zero` or `not-ready` | match on install, code and resource; equality per §8.3 |
| 021 · `controller` | the controller Deployment | — | `progress-deadline-exceeded` | match on install, code and resource, for a resource that is a Deployment; equality per §8.3 |

Every other code has no comparison data in this release; a recorded entry for it is undecided offline.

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
	Install  string
	State    health.State     // never Healthy offline
	Findings []health.Finding // decided offline
	Branches []BranchOutcome
}

type BranchOutcome struct {
	Check, Branch string
	Codes         []string
	State         string // "decided", "could-not-check"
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
	Class      DiffClass // Changed, ClearedOffline, UndecidedOffline, NewOffline
	Key        string
	Recorded   *Recorded
	Recomputed *health.Finding
}
```

The assessed keys stay unexported inside `Result`; only `Compare` reads them. The "corroborated, not established" state and its `Unestablished` entries return additively with 023.

### 8.3 Classes

| Class | Rule |
|---|---|
| changed | the exact key matches a decided finding; severity differs, or both reason tokens are present and differ |
| cleared offline | the exact key (code, branch, subject, meaning key) is not among the decided findings, **and** that exact key was assessed in this run |
| undecided offline | any other recorded entry: branch could not check, subject not assessed or conflicted, key missing or ambiguous; and a legacy match (§8.1) with the same severity and no recorded reason token, whose reason cannot be compared (reviews r4 #4, r5) |
| new offline | a decided finding whose key no recorded entry has |

A match with the same severity and the same reason token is no difference. There are four classes; kgwctl renders no other.

The "cleared offline" acceptance case: a recorded 005 for an identified, unconflicted controller Deployment with current status that now has ready replicas equal to desired.

## 9. Version
`Version()` reads the build info: the main module's version when the binary is Snellius, else the `github.com/DuncanDoyle/snellius` dependency's version, else `version.Version`, else `unknown`.

## 10. Plain observations; no overlays in this release
`offline.Input` takes observations and list outcomes directly. Every observation is a read. A live baseline does not come from `cache.ListOnce`, whose snapshot holds transformed facts. The caller lists raw objects, gives each list an ID and outcome, and declares its selected installs in `Input.Installs`. Before assembly, every observation is normalized through JSON as Kubernetes reads it back (integers as `int64`); every later step reads only that form. The read-back must encode to the same bytes, so a value that reads back as another value, such as `json.Number("1.0")` or `-0`, makes the observation unusable. `frombundle` runs the same check at its first read-back of a member, before an integer conversion can hide `-0`. An object of a kind assembly converts to a typed form (Deployment, Pod, Namespace, Service, EndpointSlice) must also survive raw → typed → raw: every value at a path the typed schema knows reads back unchanged, with null, empty and zero values counted as absent. A known value the typed form would change, such as `spec.replicas: 4294967297` or a non-canonical quantity, makes it unusable. Paths the schema does not know, such as a newer cluster's status fields, are ignored. An unusable observation becomes an assembly rejection (§6.4.1): its raw UID conflicts its claimants, and its raw kind and namespace set its domain. Observations decide as in §6.2, and list membership is checked as in §6.4.5. Test: plain lists with a declared install decide 005 and 021.

**Overlays are not supported in `v0.10.0`** (review r7). They come with kgwctl Phase 5 as an additive API change, with their own design note. That note must settle:
1. **Status invalidation.** An overlay can change spec while it keeps the old status; which status-based decisions it invalidates.
2. **Detection.** Whether install detection reads the read copy or the overlay copy, and what happens when they differ (for example, an overlay that removes the controller selector label).
3. **Install identity for overlay-only objects.** How a selected install is identified when its controller Deployment exists only as an overlay.
4. **Pinned matching.** How `Options.Pinned` matches an install whose identity the overlay changes.

## 11. Writer fields: the cross-repo request (D-155)

Filed 2026-12-04 as [kgwctl#24](https://github.com/DuncanDoyle/kgwctl/issues/24), naming E16, additive to format 1. These are what the promotions in §7.3 need.
1. **List outcomes.** `Manifest.Lists []ListOutcome`, frozen at seal and kept when bounded, with a `listsOmitted` counter: `id`, `domain`, `kind`, `namespace`, `status` (`complete`, `filtered`, `incomplete`, `denied`, `failed`, `not-attempted`), `listed`, `written`, `excluded` per reason, `observed {start, end}`. Each item names its list ID.
2. **Read windows.** `Item.Observed {start, end}`: when the read was sent and answered.
3. **Label and redaction provenance.** Per file, which fields redaction rewrote, at least for labels; or a writer guarantee that the labels joins use (`kubernetes.io/service-name`, namespace labels) are never rewritten.
4. **Install completeness.** The detection outcome (complete or incomplete, and why) and the full list of installs found, apart from the ones selected with `--install`.
5. **Comparison data.** The check report records `compare: {key, reason}` per finding, from `health.Finding.Compare`.
6. **Recorded findings typed.** `DecodeCheckFindings(b)` in kgwbundle: install, ID, code, severity, resource, key, reason.

Candidates from D-160, not yet filed:
1. A LIST record that says whether any page was received, so a failure before the first page can allow fallback again (§6.4.1).
2. Per-collector read accounting: every read a collector started, with its kind, namespace and outcome, including reads lost at seal before a sink call. With it, a late, failed or timed-out collector blocks only its own domains, and a downstream collector can be inside the guarantee (§6.4.3).
3. A namespace on each `Excluded` count, so an excluded Deployment blocks only its namespace (§6.4.3).

## 12. snellius#79 (D-156)

**Root cause.** `(*Cache).walk` reads an informer's access twice: `acc.put` reads it for `Access` (`pkg/cache/cache.go:678`, `687-688`), then `settled(access(t))` reads it again for `Synced` (`cache.go:680`, `699`). An informer that finishes syncing between the two reads gives `Synced == true` with its kind still loading.

**Fix.** Observe each informer's access once per walk. Derive the kind's `Access` and `Synced` from those observed values, for served kinds, Pods and Deployments. `Synced` comes from each required informer's own observed state, not from the aggregate.

**Observable result.** A snapshot with `Synced == true` never has a required informer that was loading in the same walk. Tests: a flipping `HasSynced`; a scoped or multi-selector input with one denied and one loading informer; list mode with a failed required informer; `Snapshot` and `Fingerprint` each on their own walk.

## 13. Testing

### 13.1 Conformance fixtures: coverage only (kgwbundle `v0.2.1`)

| Fixture | Expected coverage |
|---|---|
| `writer/clean` | workloads complete in `default` and `kgateway-system`; Gateway, GatewayClass, HTTPRoute observed, their lists `NotCollected` (D-158); other served kinds `NotCollected`; the controller Deployment and the GatewayClass observed twice, one object; the controller Deployment identified |
| `writer/no-endpoints`, `rejected-listener`, `listener-*`, `dump-*`, `dropped-oversize-dump`, `truncated-ok-log` | same as `clean`, plus notes for the inputs not evaluated |
| `writer/cut-manifest`, `bounded-manifest`, `reader/refused-members`, `reader/outside-bound-cut` | not whole: no resource kind complete; observations still present |
| `writer/outside-bound` | the controller, its Pods and the `kgateway-system` Gateway observed; proxy Pods `NotCollected` (D-158); `backend` outside coverage |
| `writer/partial-discovery` | no resource kind complete; `batch/v1` unknown in the resolver and the Catalog |
| `writer/proxy-inventory-failed`, `proxy-list-empty` | proxy Pods `NotCollected` (D-158) |
| `writer/reader-role-only`, `identity-changed` | denied captures as notes; the changed Pod's items unusable |
| `writer/v0.1.1` | format 0: missing inputs `NotCollected`; the Catalog knows no group |
| `payload/yaml-aliases`, `payload/deep-json` | HTTPRoute not complete; nothing observed: `ok.yaml` has no apiVersion or namespace, so it does not match its path and is no evidence (step 4 review #1); `deep-json`'s `cluster/version.json` not evaluated |
| `hostile/*` | `kgwbundle.Read` refuses each; pins the module version |

Built cases: one omitted workload namespace; one missing proxy replica record; one unlisted resource member; a workload list with a duplicate UID; a controller Deployment whose `install/` and `workloads/` copies differ; a Deployment only in `install/` for a namespace whose `workloads/` list is complete; two Namespace files with equal names and different labels (conflicted); two with equal names and labels (one object); an `events.yaml` whose Events were all older than `Window.Since`, so the list is empty and `Filtered` with `Since` set, never `Complete`; an `events.yaml` with a wrong-kind item, and one with a duplicate UID, each `NotCollected` with no item kept; a `denied` events record, which reads `Denied`, not `NotCollected`.

### 13.2 Decision tests
- Matrix: every registered check, branch and code has an entry; offline, every branch other than 005 and the controller 021 reads could not check, including those that return OK with no findings live.
- Dependent outputs: a check that reads another check's output sees the rewritten output, not the live one.
- Roll-up: a could-not-check result makes the install `unknown`; no offline install reads `Healthy`.
- 005: not ready and scaled to zero decide; a recorded 005 on a now-ready Deployment with current status clears (acceptance case); `generation: 2` with `observedGeneration: 1`, and `generation: 0` with `observedGeneration: 0`, read could not check and do not clear, even when the old status shows all replicas ready; `spec.replicas: 0` with stale status still decides "scaled to 0"; a conflicted Deployment reads could not check; an install `Input.Installs` does not list reads could not check; `InstallsOmitted` above 0 still decides the listed installs; `writer/clean` decides 005.
- 021 controller: the deadline reason with one ready replica and current status decides; `generation: 2` with `observedGeneration: 1` and an old `ProgressDeadlineExceeded` reads could not check; zero ready replicas give no finding; a pack with a custom process source reads could not check and a recorded 021 stays undecided (§6.3); a recorded 021 clears only on its exact key.
- Comparison: exact keys; a legacy 005 with the same severity and no reason token is undecided offline, not changed; a legacy 005 on a now-ready Deployment with current status clears; a legacy 005 with a different severity is changed; any other code's recorded entry is undecided; the reason token comes from `Finding.Compare`.
- Plain inputs (§6.2, §10): a declared install in `Input.Installs` with its controller Deployment from a complete list or an independent read decides 005 and 021; an install the caller does not declare reads could not check.
- Generation: `metadata.generation` 0 or missing reads could not check for status-based decisions; `spec.replicas: 0` still decides "scaled to 0".
- Discovery: per-resource fallback; lower-version objects visible; unknown groups in the Catalog.
- A downstream check with a `Hold` reads could not check; two runs on the same input are equal.
- Assembly against the informer path: equal facts and `Source` fingerprint.
- Boundary: only `frombundle` imports kgwbundle; `pkg/offline` imports no client-go client package.
- #79 (§12).

## 14. Release and the exported contract (D-150)

**Tag:** `v0.10.0`, the next minor after `v0.9.3`. It ships before Phase 9, which then ships as `v0.11.0`.

**Contract, additive within `v0.x` minors:** `pkg/offline` (`Input` and its data types, `Options`, `Run`, `Result`, `Compare`, `Recorded`, `Difference`, the difference classes of §8.3, `Version`), `pkg/offline/frombundle.Input` on kgwbundle `v0.2.1`, the comparison data of §8.1, and the semantics of §5–§8. Promoting a branch is additive. Narrowing what decides, or changing comparison data, is a `decisions.md` entry and a release note.

**Release gate.** See the plan: the review covers `v0.9.3..candidate`, a clean-module consumer test runs before freeze, and tag-triggered workflows are checked after the tag.

## 15. Decisions

| # | Decision | Marker |
|---|---|---|
| D-150 | Library-only minor `v0.10.0` for E16, before Phase 9 | (our call; owner 2026-11-29 for the library-only minor) |
| D-151 | Shared transforms in `internal/cachefacts`; private assembly; `frombundle` the only kgwbundle importer | (our call) |
| D-152 | Positive evidence with provenance; completeness per listing domain; conflicts close branches; equal empty identities never merge; client-free resolver and Catalog | (our call; reviews r1–r3) |
| D-153 | One run at the capture end; fail closed per branch before dependent outputs and roll-up; offline roll-up never healthy | (owner input 2 on snellius#74; reviews r1–r3) |
| D-154 | Comparison on exact keys with explicit comparison data; clearing needs that exact key assessed | (owner input 1 on snellius#74; reviews r1–r3) |
| D-155 | No cross-read join in this release; the writer fields of §11 proposed | (our call; reviews r2, r3) |
| D-156 | `walk` observes each informer's access once | (kgwctl request) |
| D-157 | `v0.10.0` ships the framework and decides only 005 and the controller case of 021 | (recommended by the parent, owner to decide; changes kgwctl 4c.4 acceptance) |
| D-160 | Structured rejections; the controller branches decide on the evidence domain of the selected Deployment; checks with no enabled branch do not run offline (§6.4) | (owner 2026-12-05; supersedes D-159 item 6) |

## 16. Risks

| Risk | Mitigation |
|---|---|
| kgwctl 4c.4 gets little from `v0.10.0` | §17 question 1; promotions are additive minors once §11 lands |
| kgwctl's v0.2.0 reports carry no comparison data | legacy rules for 005 and 021; everything else undecided, never cleared |
| A new check or branch forgets offline mode | no entry reads could not check; the matrix test fails |
| Live behaviour changes by accident | offline paths run only with `Offline` set; the transform move keeps the cache tests unchanged |

## 17. Open questions for the owner

1. **Scope of `v0.10.0`.**
   - **A (parent's recommendation, this design):** the framework, plus 005 and the controller case of 021. For kgwctl 4c.4: its acceptance cases for 004, 023 and 024, its skew case, and parity on those codes cannot pass on `v0.10.0`. They read "could not check". kgwctl either ships 4c.4 with the framework (coverage, recorded against recomputed, the 005 "cleared offline" case) and amends its acceptance, or waits for the promotion minors after the §11 writer fields. Phase 4c stays open, or closes with a `decisions.md` entry in kgwctl that moves those cases.
   - **B (keep 004, 023 and 024 positive now):** more design rounds for the §7.3 proofs on `v0.2.1` data. That means an assignment-time scope proof, label provenance without writer support, and a time mapping from staging times. The tag comes later. On real `v0.2.1` bundles these branches would still often read "could not check", because the proofs need data the writer does not record.
2. **Tag order.** `v0.10.0` for this release; Phase 9 moves to `v0.11.0`. Confirm.
3. **The cross-repo request (§11).** List outcomes, read windows, label and redaction provenance, install completeness, comparison data in kgwctl's check report, and typed recorded findings. May it go to kgwctl as one issue after approval?
4. **Equality ignores facts.** `changed` compares severity and the reason token, not counts (§8.1). kgwctl's §7 says "a different result". Confirm that facts are shown but not compared.

**Answers (owner, 2026-12-04):**
1. Option A.
2. `v0.10.0` for this release; Phase 9 becomes `v0.11.0`.
3. Yes: filed as [kgwctl#24](https://github.com/DuncanDoyle/kgwctl/issues/24).
4. Yes: facts are shown but not compared.
