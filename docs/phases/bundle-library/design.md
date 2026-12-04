# Bundle library (E16): Design

**Status:** draft, awaiting the cross-model design review and owner approval. Calls marked (our call) are open to change.
**Date:** 2026-12-04
**Base:** `91e7d1c` (main after #77; the design adds no code)
**Edge:** E16 (program file at kgateway-tooling `386d436`); asks from [snellius#74](https://github.com/DuncanDoyle/snellius/issues/74) and kgwctl Phase 4c design r5 §2 DD-1, §5.2, §7 (kgwctl D-037 … D-040)
**Ships as:** `v0.10.0`, a library-only minor (D-150)
**Decisions:** D-150 … D-156 (§15)
**Code refs:** `file:line` at `91e7d1c`; kgwbundle at `v0.2.1`.

## 1. Intent

A support bundle is one capture of a cluster. kgwctl writes it, and `kgwctl bundle analyze` reads it. Its Phase 4c.4 ("offline recompute") needs the Snellius engine to run once on a bundle, with no cluster. Later, Snellius bundle mode shows a bundle in the UI.

This release gives other Go programs that engine run as a library:
1. Build a `cache.Snapshot`, a `collect.Snapshot` and an `engine.Config` from a bundle read through `github.com/DuncanDoyle/kgwbundle` `v0.2.1`, or from plain objects and facts.
2. Run the engine once, under the offline single-snapshot rules (§7).
3. Return findings recomputed offline, kept apart from the findings the bundle recorded at capture, with the differences classified (§8).

It also fixes [snellius#79](https://github.com/DuncanDoyle/snellius/issues/79) (§12).

### Not in this release
- No UI, no API endpoint, no upload, no bundle-mode authorization. These come in bundle mode, after Phase 9.
- No config dump analysis. Listener evidence stays with kgwctl and xdsview (kgwctl §6.4). Route joins and convergence read `unknown` (E14).
- No controller log input offline (§6.3).
- No new kgwbundle fields. §11 proposes them; nobody files them before the owner approves.

### Anti-goals
- **Missing reads as clean.** Data that is absent, denied, cut or not proven complete must never read as an empty list, a passing check or a cleared finding.
- **A hold matures by time.** One snapshot never proves a finding that needs time. The clock never advances.
- **Recorded and recomputed in one list.** They come from different engine versions and different moments; they stay apart.
- **A second engine.** Offline runs the same checks, cache code and engine as live mode. Offline rules live in the checks, not in a copy.

## 2. Requirements

| # | Input | Output |
|---|---|---|
| R1 | A readable format-1 bundle | A snapshot whose objects come only from usable evidence (kgwbundle evidence rule), with an `Access` per input that says complete, denied, failed or not collected (§5) |
| R2 | A format-0 bundle (kgwctl `v0.1.x`) | Same, and every input in `Missing()` reads not collected |
| R3 | An input the bundle does not prove complete | `Access{OK: false, NotCollected: true}`, never an empty OK list |
| R4 | A run | `Now` = manifest capture end; fresh engine state; exactly one `Compute` |
| R5 | A held finding (a hold or a grace period) | "corroborated, not established", with the evidence that would establish it |
| R6 | A branch that needs history (count growth, event deltas, persistence) | "could not check"; instant branches of the same check still decide |
| R7 | A check that declares no offline rule (for example a downstream check) | "could not check", never clean |
| R8 | Recorded findings, supplied by the caller | Four difference classes: changed, cleared offline, undecided offline, new offline |
| R9 | Any result | The Snellius module version; convergence `unknown` |
| R10 | Plain objects and facts, no archive | The same run (kgwctl Phase 5 overlay) |

## 3. Placement (D-151)

| Piece | Home | Why |
|---|---|---|
| Snapshot from lists, without clients | `pkg/cache`: `Assemble` | The cache owns the snapshot's invariants and its transforms (Pod and Deployment selectors, Service and EndpointSlice facts, Event facts, CRD metadata, fingerprint). One place builds snapshots, so live and offline cannot drift. |
| Offline check rules | `pkg/health` | Each rule knows what one snapshot can prove (kgwctl DD-1 (d)). |
| Offline input, run, result and differences | new `pkg/offline` | Independent of the archive format, so plain objects work (R10). No kgwbundle import. |
| Bundle → offline input | new `pkg/offline/frombundle` | The only package that imports kgwbundle. |

Rejected:
- **Fake clients behind `cache.ListOnce`.** It reuses the cache, but production code would run on client-go's test fakes. They ignore field selectors (the Events watch uses one, `pkg/cache/events.go:44`), and an error from a fake cannot say "not collected".
- **One `pkg/bundle` package.** kgwctl already has a `pkg/bundle`, so the name would need an alias. And Phase 5's overlay has no archive.
- **Building the snapshot in `pkg/offline` by hand.** It would copy the cache's unexported transforms.

## 4. Exported API (the E16 contract)

Signatures and contracts. Names are final unless the review objects; bodies are the builder's.

### 4.1 `pkg/cache`

```go
// ModeOffline marks a snapshot that Assemble built from lists a caller
// supplied. No input is loading, so Synced is always true.
const ModeOffline = "offline"

// Access gains one additive field.
type Access struct {
	OK     bool   `json:"ok"`
	Err    string `json:"error,omitempty"`
	Denied bool   `json:"denied,omitempty"`
	// NotCollected marks an input the source does not hold completely:
	// neither denied nor failing at an API server. Err says why.
	NotCollected bool `json:"notCollected,omitempty"`
}

// Listed is one input as a one-shot source found it.
type Listed struct {
	// GVR is a served kind's GVR, or one of NamespacesGVR, PodsGVR,
	// DeploymentsGVR, ProxyPodsGVR, EventsGVR, ServicesGVR,
	// EndpointSlicesGVR or CRDsGVR.
	GVR schema.GroupVersionResource
	// Namespace is the namespace the list covers; "" for cluster-wide.
	Namespace string
	// Objects are unstructured objects, or the typed core objects of Pods,
	// Deployments, Namespaces, Services, EndpointSlices and Events.
	Objects []runtime.Object
	// Access is the list's outcome. A list that is not OK carries no objects.
	Access Access
}

// Assemble returns the snapshot a synced Cache over cfg would give for the
// inputs in lists, taken at at, without clients and without waiting. Objects
// pass the same selectors and transforms as in ListOnce. Every input cfg asks
// for that lists does not cover reads Access{NotCollected: true}: never an
// empty OK list. cfg's clients and Changes are ignored.
func Assemble(cfg Config, lists []Listed, at time.Time) (*Snapshot, error)
```

### 4.2 `pkg/health`

```go
// AvailNotCollected: the one-shot source does not hold the input completely.
const AvailNotCollected Availability = "not-collected"

// Offline holds the facts of a single-snapshot run; nil in live mode.
// Input gains: Offline *Offline.
type Offline struct {
	// Span is manifest end minus start: the most two observations can be apart.
	Span time.Duration
	// Tolerance is the most two joined observations may be apart (§6.2).
	Tolerance time.Duration
	// UnreliableMessages are the objects whose status messages redaction may
	// have rewritten; checks that parse messages treat them as unknown.
	UnreliableMessages map[objects.Ref]bool
}

// OfflineClass says what one snapshot can prove for a check.
type OfflineClass string

const (
	Instant OfflineClass = "instant" // decides from one snapshot
	Held    OfflineClass = "held"    // some items need a hold or grace
	History OfflineClass = "history" // needs observations over time
	Mixed   OfflineClass = "mixed"   // instant branches plus history branches
)

// OfflineRule is a check's offline behaviour; Codes are every code it raises.
type OfflineRule struct {
	Class OfflineClass
	Codes []string
}

// OfflineChecker is the optional interface a check implements to run offline.
// A check without it reads "could not check" offline.
type OfflineChecker interface{ Offline() OfflineRule }

// Unestablished records, in offline mode only, a finding the check would hold:
// f carries the severity it would get and its evidence; needs says what would
// establish it, such as "no ready endpoint for 30 s". Outside offline mode it
// panics, so a live run cannot use it.
func (c RunContext) Unestablished(f Finding, needs string)

// CouldNotCheck records, in offline mode only, a branch the snapshot cannot
// decide, in generic words that name no object (D-068).
func (c RunContext) CouldNotCheck(branch string)
```

`CheckResult` gains `Unestablished []Unestablished` and `Undecided []string`, both `json:"-"` until bundle mode designs their visibility. `Unestablished` is `{Finding Finding; Needs string}`.

### 4.3 `pkg/offline`

```go
// Input is one observation of a cluster. Anything it does not list as
// complete is not collected (D-152).
type Input struct {
	// Start and End bound every observation; End is the engine's Now.
	Start, End time.Time
	// Lists are the objects per input, with their outcome (cache.Listed).
	Lists []cache.Listed
	// Served is the API server's discovery answer per group version, the
	// shape kinds.Resolve reads; nil means not known. FailedGroupVersions are
	// the group versions whose discovery failed: their kinds are not known.
	Served              []*metav1.APIResourceList
	FailedGroupVersions []string
	// Namespaces bounds namespaced inputs, as -n does; nil means cluster-wide.
	Namespaces []string
	// Excluded counts objects left out on purpose, per kind and reason.
	Excluded []Exclusion
	// ControllerMetrics and ProxyStats are per Pod, with when each was read.
	ControllerMetrics []PodText
	ProxyStats        []PodText
	// UnreliableMessages: see health.Offline.
	UnreliableMessages map[objects.Ref]bool
	// Coverage notes for inputs the run does not evaluate, shown as they are.
	Notes []CoverageNote
}

// PodText is one Pod's text evidence: Prometheus or Envoy stats.
type PodText struct {
	Namespace, Pod, UID string
	At                  time.Time // when the source says it was read
	Data                []byte    // nil when not usable; Reason says why
	Reason              string
}

type Exclusion struct {
	Kind   objects.GroupKind
	Reason string // "ownership", "scope" or "other"
	Count  int
}

// CoverageNote is one input that is not complete, or not evaluated.
type CoverageNote struct {
	Input  string // such as "resources/gateway.networking.k8s.io/ListenerSet"
	State  string // "not-collected", "denied", "failed", "filtered", "not-evaluated"
	Reason string
}

// Options are the engine settings of a run.
type Options struct {
	// Registry holds the packs, kinds and checks; nil means extension.New().
	Registry *extension.Registry
	// Pinned restricts the run to one install ID; empty runs all.
	Pinned string
	// Tolerance is the most two joined observations may be apart; zero means
	// DefaultTolerance.
	Tolerance time.Duration
}

// DefaultTolerance is the live metrics max age at the default interval (30 s).
const DefaultTolerance = 30 * time.Second

// Built is what a caller needs to run the engine itself.
type Built struct {
	Snapshot  *cache.Snapshot
	Collected collect.Snapshot
	Engine    engine.Config // Snapshots, Now and Collected set; fixed clock
	Offline   *health.Offline
}

// Build checks in and returns the snapshot, collected values and engine
// config of one offline run. It makes no network call.
func Build(in Input, o Options) (*Built, error)

// Run is Build, a fresh engine, one Compute and the classification of §7.
func Run(ctx context.Context, in Input, o Options) (*Result, error)

// Compare classifies recorded against r (§8). Neither list is changed.
func Compare(recorded []Recorded, r *Result) []Difference

// Version returns the Snellius module version of the running binary: the
// module's build info version, else version.Version, else "unknown".
func Version() string
```

### 4.4 `pkg/offline/frombundle`

```go
// Input converts b into an offline input under the coverage rules of design
// §5. It never refuses a readable bundle: every gap becomes not collected,
// with its reason in the input's notes.
func Input(b *kgwbundle.Bundle) (offline.Input, error)
```

The caller reads the archive with `kgwbundle.Read`, so the archive limits stay in one place (kgwctl DD-1 (b)). The error is for a programming fault only, such as a nil bundle.

## 5. Coverage: from kgwbundle evidence to `Access` (D-152)

### 5.1 Rules for every input
1. **Evidence only.** An object enters the snapshot only from an item whose `DecodeEvidence` reason is empty. Any reason (`NoRecord`, `NotCommitted`, `Inconsistent`, `Truncated`, `SourceNotInventoried`, `IdentityNotVerified`, `Undecodable`, `ContentType`, `NoDecoder`, `InvalidPayload`) leaves its input not proven complete.
2. **Statuses.** A record `denied` maps to `Access{Denied: true}`. `failed`, `timeout` and `dropped` map to `Access{Err}`. `skipped` and `disabled` map to `NotCollected`. The reason text is kept.
3. **Whole manifest.** A manifest is whole when `ItemsOmitted`, `ReplicasOmitted`, `CollectorsOmitted`, `OutsideBoundOmitted` and `MemberLimit.Refused` are 0, `Truncated` is false and `Finalization` is `complete`. Unlisted payload members don't count as evidence.
4. **Never empty.** An input with no proof of completeness reads `NotCollected`, with the reason. A list that is not OK carries no objects.

### 5.2 What `v0.2.1` proves complete

kgwbundle `v0.2.1` has no list accounting (kgwctl §5.2). The writer writes no item for an empty resource list, so "no record" can mean "none" or "not listed". The rule below only uses positive evidence (our call):

| Input | Complete (`OK`) when | Otherwise |
|---|---|---|
| Workload lists: Pods, Deployments, Services, EndpointSlices, Events per namespace (`workloads/<ns>/<file>.yaml`) | that namespace's list file is usable. The writer writes a `List` even when it is empty (fixture `writer/clean`). | that namespace reads per its record status, or `NotCollected` |
| Namespaces (`workloads/<ns>/namespace.yaml`) | every namespace in the run's scope has a usable file | `NotCollected` |
| A resource kind (`resources/<group>/<Kind>/…`) | the manifest is whole, the `resources` collector is `ok`, no record at `resources`, `resources/<group>`, `resources/<group>/<Kind>` or below is not `ok`, every record of the kind is usable, and the kind has at least one record | `NotCollected` ("no proof the list was complete"), or per the failing record's status |
| A kind with exclusions | complete as above, and marked filtered | — |
| Served kinds (`cluster/served.json`) | `DecodeServed` usable and `Failures` empty | known for the group versions that answered; the rest not known |
| CRDs (`cluster/crds.json`) | `DecodeCRDs` usable and no CRD has `ClippedAnnotations` | `NotCollected` |
| Proxy Pods | `ProxyInventory.Valid()` with status `ok`; `{ok, 0}` is a complete empty list (kgwctl D-040) | per its status, or `NotCollected` when absent or invalid |
| Controller metrics, proxy stats (`controller/<ns>/<pod>/metrics.txt`, `proxies/<ns>/<pod>/stats.txt`) | `ItemEvidence` usable (Pod source inventoried by namespace, Pod and UID, identity `verified`) and `UnreliableMessages` false | that Pod's value reads failing, with the reason |

A served kind with no objects reads `NotCollected` in a `v0.2.1` bundle. Checks that need it read "could not check" (§7). This is the honest result until the writer records list outcomes (§11). Open question 1 asks whether to accept a weaker rule now.

### 5.3 Format 0
Every input in `Missing()` reads `NotCollected` with reason "not in format 0": Namespaces, EndpointSlices, backend Services, served kinds, Gateway API CRDs. Without `served.json`, `Served` holds only the registry kinds that have usable objects, and the Catalog is empty.

### 5.4 Scope and exclusions
- **Run bound.** `Scope.Namespace` (`-n`) or `WorkloadNamespaces` set `Input.Namespaces`, so the snapshot is scoped like a live `-n` run (`RequestedNamespaces`, `NamespaceAccess`). Namespaces outside it are outside the run, not absent.
- **`OutsideBound`.** A backend namespace the bound left out reads `NotCollected` with reason "outside the run's bound". A check that needs it treats it as unread (as `pkg/health/endpoints.go:89-90` does for a scoped live run).
- **Exclusions** (`ownership`, `scope`) are deliberate. They are shown and never a gap, but a check that needs the unfiltered list, such as KGWUI-004, reads "could not check" (§7.2).
- **Installs.** The engine detects installs from the Deployments and Pods, as live. The manifest's `Scope.Installs` is only shown. An install the manifest names but the engine cannot detect is a coverage note.

### 5.5 Redaction
For each resource file, `kgwbundle.UnreliableMessages` true puts the object in `UnreliableMessages`. KGWUI-013's explanation and KGWUI-015's detail read "message unknown" for it; the finding itself still decides, because its cause is the condition, not the message (kgwctl §5.5).

## 6. Engine configuration

### 6.1 One run (D-153)
- `Now` and the clock are fixed at the manifest `End`. `Engine.Clock` is a fixed clock; `Run` never starts the loop.
- Fresh state: a new `engine.Engine` per run, so every object is first seen at `Now` (`pkg/engine/engine.go:260-293`). Grace periods start at `Now`, as in a live one-shot.
- Exactly one `Compute`. `Model.Next` and every `Report.Next` are ignored.
- Engine config comes from `setup.Build`'s wiring (`pkg/setup/setup.go:114`), with a discovery answer served from `Input.Served`, so packs, checks, rule sets, hooks and registry validation are those of a live run. If `setup.Build` needs clients it cannot get offline, the builder splits out a client-free part that both call; it never copies the wiring.
- The scope verifier is off (KGWUI-007 needs persistence, §7.2).

### 6.2 Collected values and joins
- Controller metrics: each Pod's `metrics.txt` goes through the same parse and `ctrlmetrics.Publish` path as the one-shot sequence. An unusable Pod reads as a failed scrape of that Pod.
- Proxy stats: each proxy Pod's `stats.txt` through the proxy stats collector's parser.
- Each value is stamped with its item's `capturedAt`, the time the writer staged it. The read happened between the manifest `Start` and that time.
- **Join tolerance.** A check that joins observations of two sources (metrics or stats with objects) can only bound their distance by the capture span, `End - Start`. When the span is above the tolerance, those values are published unavailable with reason "capture took longer than the join tolerance", and their checks read "could not check" (our call). The default tolerance is the live metrics max age at the default 10 s interval: 30 s (`setup.MetricsMaxAge`).

### 6.3 Not used offline
Controller logs (they only add evidence: KGWUI-001 since, KGWUI-019 panic frame), config dumps, `clusters.txt`, `certs.json`, `server_info.json`, `cluster/version.json`. They appear in the result's coverage as "not evaluated by this version".

## 7. Offline check rules (D-153)

### 7.1 Mechanism
- Every core and kgateway pack check implements `OfflineChecker`. A test fails when one does not.
- In offline mode (`Input.Offline` set), a check calls `Unestablished` where it would call `Hold` or report an item in grace, and `CouldNotCheck` for a branch that needs history.
- **Safety net.** Offline, a check result that is `Pending`, has a `Hold`, has `Undecided` entries, or comes from a check without an offline rule never reads clean. `Run` reports it as corroborated (when it has `Unestablished` entries) or "could not check" (otherwise). A downstream check that knows nothing of offline mode therefore can't produce a false clean.
- A check whose input is `NotCollected` reads "could not check" with `AvailNotCollected`, not KGWUI-008. KGWUI-008 stays for inputs denied or failing at capture, as live.

### 7.2 Per code

| Code | Check | Class | Offline behaviour |
|---|---|---|---|
| 001 | xDS rejects | instant | the `rejects_active` gauge decides, within the join tolerance; "growth since first seen" evidence is left out (history) |
| 002, 009, 010, 014, 017, 021 | resource status, ownership, proxies, rollouts | instant | decide from the snapshot |
| 003 | resource status | held | an object not processed is in grace (`checks.go:309`): corroborated, not established; evidence: generation, observed generation |
| 004 | watched namespaces | instant | could not check when a route kind is not complete or filtered, the run was bounded (`-n`), the discovery scope mode is `unknown` or `namespaces-unreadable`, or Namespaces are not complete |
| 005 | controller pods | instant | decides |
| 006 | gateway proxies | held | "proxy Deployment not found" is in grace (`checks.go:710`): corroborated; a proxy Deployment that is not ready decides |
| 007 | scope matches controller | history | could not check (needs two metrics intervals) |
| 008 | cluster access | instant | as live for denied or failed inputs; `NotCollected` kinds are coverage, not 008 |
| 011 | resource status (delegation) | held | grace: corroborated; evidence: the parent route and the missing entry |
| 012 | computed views | held | the 30 s persistence: corroborated |
| 013, 015 | resource status | instant | decide; message-derived explanation unknown for unreliable messages (§5.5); 015's 10-minute hint is left out |
| 016 | resource status, computed views | instant on 2.5 (from status); held on 2.3 and 2.4 (60 s grace plus 30 s) | held: corroborated |
| 018 | status progress | held | 5 min (`freshness.go:159-166`): corroborated when the objects that are not processed (003 entries included) pass the threshold and the controller is ready; evidence: counts per kind |
| 019 | restarts | mixed | a last termination within 15 min before `End` decides; restart count growth: could not check |
| 020 | probes | history | could not check: it counts Event count increases it observed (`EventDeltas`) |
| 022 | version skew | instant | decides, using the rollout's settled time from Deployment conditions; quiet during a rollout, as live; the CRD part needs complete CRDs |
| 023 | backend endpoints | held | 30 s (`endpoints.go:158`): corroborated; evidence: Service, port, ready and total endpoints, routes |
| 024 | withheld config | mixed | the `warm_withheld` gauge decides, within the join tolerance; the release counter growth branch (`withheld.go:126-137`): could not check |
| 025, 026 | proxy stats | held | 60 s (`proxystats.go:113`): corroborated; evidence: Pod, stat and value |

The builder confirms each row against the code and records any change in `decisions.md`.

### 7.3 Convergence
The result carries `Convergence: "unknown"` for every Gateway (E14). The Gateway reading "Config accepted" needs 001, 024, 025 and 026 decided; offline it reads unknown whenever one of them is not decided.

## 8. Result and differences (D-154)

```go
type Result struct {
	Snellius    string    // Version()
	CapturedAt  time.Time // Input.End
	Convergence string    // always "unknown" (E14)
	Installs    []InstallResult
	Coverage    []CoverageNote // every input not complete, with its state and reason
}

type InstallResult struct {
	Install       string
	Findings      []health.Finding      // decided offline
	Unestablished []health.Unestablished // corroborated, not established
	Checks        []CheckOutcome
	Model         *engine.InstallModel  // the full model, for callers that render more
}

type CheckOutcome struct {
	Name   string
	State  CheckState // Decided, Corroborated, CouldNotCheck
	Reason string     // generic text, never an object name
	Codes  []string   // from the check's OfflineRule
}

// Recorded is one finding the capture-time check reported. The caller decodes
// it from its own report; kgwctl owns that schema.
type Recorded struct {
	Install, ID, Code string
	Severity          health.Severity
	Resource          *objects.Ref
}

type Difference struct {
	Class      DiffClass // Changed, ClearedOffline, UndecidedOffline, NewOffline
	Install    string
	ID, Code   string
	Recorded   *Recorded
	Recomputed *health.Finding
}
```

Matching is by install ID and finding ID. Finding IDs hash install, code, resource and key, and are stable across runs (`pkg/health/finding.go:328-329`).

| Class | Rule |
|---|---|
| changed | the ID is in both lists, decided, with a different severity |
| cleared offline | recorded; not recomputed; every check that owns the code read `Decided` |
| undecided offline | recorded; not among the decided findings; a check that owns the code read `Corroborated` or `CouldNotCheck`. A matching `Unestablished` entry is linked |
| new offline | decided offline and not recorded |

A recorded finding whose code no check owns (an older or newer engine) is undecided offline. Unestablished entries that match no recorded finding are no difference; they are shown in their own list. The two lists are never merged.

Recorded findings come from the caller because kgwctl owns the check report's schema ("kgwctl's own view; no Snellius type is marshalled"). §11 asks kgwbundle to type them for bundle mode.

## 9. Version
`Version()` reads the build info: the main module's version when the binary is Snellius, else the `github.com/DuncanDoyle/snellius` dependency's version, else `version.Version`, else `unknown`. kgwctl already writes `unknown` in `Producer.Snellius` when it cannot tell.

## 10. Plain objects and facts (kgwctl Phase 5)
`offline.Input` takes objects and outcomes directly, so a caller can lay manifests over a live baseline. That caller says what is complete: a live `cache.ListOnce` snapshot gives `cache.Listed` per input, and the overlay replaces objects in the lists it changes. Phase 5 owns that overlay; this release only keeps the input free of the archive.

## 11. Writer accounting: a cross-repo request to propose (D-155)

Not filed. After approval, it goes to kgwctl as one `cross-repo` issue naming E16. All fields are additive to format 1.

1. **List outcomes.** `Manifest.Lists []ListOutcome`, frozen at seal and kept when the manifest is bounded (as `proxyInventory` is), with a `listsOmitted` counter. Each entry: `domain` (`resources` or `workloads`), `kind` (group/kind), `namespace` ("" for cluster-wide), `status` (`complete`, `filtered`, `incomplete`, `failed`, `not-attempted`), `listed` (objects returned), `written` (objects committed), `excluded` per reason, and `observed` (§2).
2. **Observation times.** `Item.Observed {start, end}`: when the read was sent and answered, not staging time. Also on each list outcome.
3. **Recorded findings.** `DecodeCheckFindings(b)`: install ID, finding ID, code, severity and resource from `check/check.json`, so bundle mode does not parse kgwctl's view.

What Snellius would do with them:
- A kind is complete when every namespace in scope has a `complete` outcome with `written == listed - excluded`, `filtered` marks it filtered, and anything else, or a missing outcome, reads `NotCollected`, denied or failed.
- The join distance becomes the observed times of the joined items, not the capture span.
- Bundles without these fields keep §5.2.

## 12. snellius#79 (D-156)

**Root cause.** `(*Cache).walk` reads an informer's access twice: `acc.put` reads it for `Access` (`pkg/cache/cache.go:678`, `687-688`), then `settled(access(t))` reads it again for `Synced` (`cache.go:680`, `699`). An informer that finishes syncing between the two reads gives `Synced == true` with that kind still loading in `Access`. Namespaces already read once (`cache.go:686`, `689`).

**Fix.** Read each informer's access once per walk, and derive both the kind's `Access` and `Synced` from that one value, for served kinds, Pods and Deployments. `Fingerprint` shares `walk`, so it follows.

**Observable result.** A snapshot with `Synced == true` never has a required input whose `Access` is loading (`OK == false`, `Err == ""`). A test drives an informer whose `HasSynced` flips between calls and checks that invariant on every snapshot. Affects `v0.9.0` … `v0.9.3`.

## 13. Testing

### 13.1 Conformance fixtures (kgwbundle `v0.2.1` `testdata/conformance`)
`frombundle` tests read every fixture with `kgwbundle.Read` and run `offline.Run`. Expected outcomes are written by hand from this design, not regenerated from the code.

| Fixture class | Expected Snellius outcome |
|---|---|
| `writer/clean` | workloads complete; Gateway, GatewayClass and HTTPRoute complete; other served kinds `NotCollected`; no finding of warning or error; checks over `NotCollected` kinds read could not check; no difference against an empty recorded list |
| `writer/no-endpoints`, `rejected-listener`, `listener-*`, `dump-*`, `dropped-oversize-dump`, `truncated-ok-log` | same outcome as `clean`: Snellius reads no config dump or log in this release |
| `writer/cut-manifest`, `bounded-manifest`, `reader/refused-members`, `reader/outside-bound-cut` | manifest not whole: every resource kind `NotCollected`; usable workload lists still complete |
| `writer/partial-discovery` | the `resources` record failed: every resource kind reads failed; served kinds known except `batch/v1` |
| `writer/outside-bound` | scoped to `default`; namespace `backend` `NotCollected` ("outside the run's bound"); 004 could not check; 023 judges nothing in `backend` |
| `writer/proxy-inventory-failed` | proxy Pods failed; 006, 025 and 026 not decided |
| `writer/proxy-list-empty` | proxy Pods complete and empty; no proxy gap |
| `writer/reader-role-only` | proxy stats denied: 025 and 026 not available (denied); controller metrics usable |
| `writer/identity-changed` | the changed Pod's text items unusable: its stats or metrics read failing |
| `writer/v0.1.1` | format 0: Namespaces, EndpointSlices, backend Services, served kinds and CRDs `NotCollected`; 004, 022's CRD part and 023 could not check |
| `payload/deep-json`, `payload/yaml-aliases` | the failing item's input `NotCollected` (reason `Undecodable`); its valid sibling object is in the snapshot |
| `hostile/*` | `kgwbundle.Read` refuses each; `frombundle` is never reached. The test pins that the module version Snellius uses refuses them |

### 13.2 Engine-level tests (plain inputs, no archive)
- Every registered check has an offline rule; its `Codes` cover every code it raises in the existing check tests.
- 023: a Service port with 0 ready endpoints gives `Unestablished` with Service, port and counts, and the check reads corroborated, not clean.
- 024: withheld gauge above 0 decides an error; release growth reads could not check in the same run.
- 004: undecided when routes are filtered, when a route list is `NotCollected`, and when `-n` bounded the run; decides otherwise.
- 019 instant and growth branches; 020 could not check; 018 corroborated.
- A downstream check that calls `Hold` and implements no offline rule reads could not check.
- Cleared offline: recorded 002, condition now `True`, check decided → cleared offline. Undecided offline: recorded 023, offline corroborated → undecided offline, linked. Changed and new offline cases.
- Join tolerance: span above tolerance makes 001 and 024 could not check, while the snapshot's own checks still decide.
- Clock: two `Run`s on the same input give equal results; the engine's clock never moves.
- `Assemble` against `ListOnce`: the same objects through fake clients in a test give equal `Source` fingerprints and objects.
- Boundary (`internal/boundary`): only `pkg/offline/frombundle` imports kgwbundle; `pkg/offline` and `frombundle` import no client-go client package.
- #79 (§12).

## 14. Release and the exported contract (D-150)

**Tag:** `v0.10.0`, the next minor after `v0.9.3`. A minor, because it adds exported API: new packages and additive fields. kgwctl's design guessed `v0.11.0` on the assumption that Phase 9 ships first. This release ships first: it is small, kgwctl 4c.4 waits on it, and Phase 9 is not approved yet. Phase 9 then ships as `v0.11.0`; its design's "Ships as" line changes when it is approved.

**What consumers may rely on, additive within `v0.x` minors:**
- `cache.Assemble`, `cache.Listed`, `cache.ModeOffline`, `cache.Access.NotCollected`.
- `health.Offline`, `OfflineChecker`, `OfflineRule`, `OfflineClass`, `Unestablished`, `RunContext.Unestablished`, `RunContext.CouldNotCheck`, `AvailNotCollected`.
- `pkg/offline`: `Input`, `Options`, `Build`, `Run`, `Result`, `Compare`, `Recorded`, `Difference`, the four classes, `Version`, `DefaultTolerance`.
- `pkg/offline/frombundle.Input` on kgwbundle `v0.2.1`. A later kgwbundle minor is picked up in a Snellius minor, tested against its fixtures.
- The semantics: §5 coverage, §6.1 one run, §7 rules, §8 classes. A change to them is a `decisions.md` entry and is named in the release notes.

**Release gate.** The phase review covers `91e7d1c..candidate`. Then the release gate of the lifecycle skill: pre-release check (the README's offline example as a consumer, from a clean module), owner approval of the exact SHA with every CI workflow green, the tag, then the program file's E16 entry and one `cross-repo` issue in kgwctl naming E16 and the tag.

## 15. Decisions

| # | Decision | Marker |
|---|---|---|
| D-150 | Library-only minor `v0.10.0` for E16, before Phase 9; Phase 9 becomes `v0.11.0` | (our call; owner 2026-11-29 for the library-only minor) |
| D-151 | `cache.Assemble` builds offline snapshots; `pkg/offline` and `pkg/offline/frombundle` hold the rest; no fake clients | (our call) |
| D-152 | Not proven complete reads `NotCollected`, never empty; the `v0.2.1` positive-evidence rule | (our call; kgwctl D-037, D-040) |
| D-153 | One run at the capture end; checks declare offline classes; held → corroborated, not established; history → could not check; undeclared → could not check | (owner input 2 on snellius#74; kgwctl §7) |
| D-154 | Recorded and recomputed stay apart; four difference classes; recorded findings come from the caller | (owner input 1 on snellius#74; kgwctl §7) |
| D-155 | Join tolerance from the capture span until the writer records observation times; writer accounting proposed to kgwctl | (our call; kgwctl §5.2) |
| D-156 | `walk` reads each informer's access once (snellius#79) | (kgwctl request) |

## 16. Risks

| Risk | Mitigation |
|---|---|
| `v0.2.1` bundles decide little, because empty kinds are not proven | honest by design; §11 fixes it at the source; open question 1 |
| A new check forgets offline mode | the safety net (§7.1) and the "every check has a rule" test |
| Live behaviour changes by accident | offline paths run only when `Input.Offline` is set; the existing engine and check tests run unchanged; `Unestablished` panics outside offline mode |
| `Assemble` and the informers drift | they share the transforms; the `Assemble` against `ListOnce` test |
| Finding IDs change between the recording and the recomputing version | such findings read undecided or new offline, never cleared |

## 17. Open questions for the owner

1. **Empty kinds in `v0.2.1` bundles.** With §5.2, a served kind with no objects reads not collected, so many checks read "could not check" until kgwctl records list outcomes. The alternative accepts "served registry kind, `resources` collector `ok`, whole manifest" as a complete empty list. That relies on the writer's behaviour, which the bundle does not record. Recommendation: keep §5.2.
2. **Tag order.** `v0.10.0` for this release, and Phase 9 moves to `v0.11.0`. Confirm.
3. **Join tolerance.** 30 s by default; a capture that took longer leaves metric and stats joins undecided. Confirm 30 s, or set another default.
4. **The cross-repo request (§11).** May it go to kgwctl as one issue after approval, or should it wait for bundle mode?
