# API seams (S5r, S8): Design

**Status:** r3, proposed. r3 takes the six round 2 findings of `reviews/design-codex-r2.md`, r2 took the ten of `reviews/design-codex.md` (triage at the end of each). The owner decides D-171, D-172 and §15.
**Date:** 2026-12-23
**Base:** `49ad5f0` (tag `v0.10.0`, the design adds no code)
**Ships as:** a new-export minor (§13, open question 1)
**Decisions:** D-171 (S5r), D-172 (S8)
**Code refs:** `path:line` at `49ad5f0`.

## 1. Intent

Two requests from programs that use Snellius as a Go library.

**S5r: reads without a request.** A program that loads a snapshot itself, such as a CLI or a test harness, wants the results the API shows a given caller. Today every permission decision goes through `*http.Request`. The `Authorizer` interfaces take one (`pkg/api/authz.go:17`, `:46`), and the full read only applies when the request carries the commit wrapper's state (`pkg/api/authz.go:184`). So the program cannot get the filtered results without serving HTTP to itself.

**S8: a synchronous audit write.** A program that must know an audit record reached its sink wants to write one schema 1 record and get the error. `(*Logger).Emit` queues and may drop (`pkg/audit/audit.go:108`, `:168`). The encoder `attrs` is unexported (`pkg/audit/audit.go:286`).

### Non-goals
- No new endpoint, no UI change, no change to any wire format.
- No second filtering path. The library and the HTTP handlers call the same unexported functions (§5).
- No local-mode (D-013 restricted rows) results from the library. It runs the secure-mode projection only (open question 3).
- No filters, sorting or paging options for the finding list in this release (open question 4).
- No change to `Emit`. It stays non-blocking.

### Anti-goals
- **The library shows more than the API.** For the same caller and the same publication, a result never holds a field, row or object that the API hides. This holds for the Go values, not only for their JSON (§4.3).
- **An authority error reads as a deny.** The API answers 503. The library returns the error, never a partial result.

## 2. Requirements

1. One exported interface with the API's three questions: may get this ref, may list this kind in this namespace, full read.
2. A public constructor for the full-read resource set, built as `(*sarKinds).All` builds it (`pkg/app/kinds_sar.go:80`).
3. Four reads, each taking a publication, an install and an authority, and each returning the API's result: install summary, finding list, finding detail, route detail.
4. One public synchronous write of a schema 1 audit record that returns the write error and uses the logger's encoding.
5. Every exported name in `pkg/` keeps working.

## 3. Placement

The four reads and the authority adapter live in `pkg/api`, next to the code they call. `pkg/auth/sar` imports `pkg/api` (for `api.ListQuery`), so `pkg/api` cannot import `sar`.

The full-read resource set moves from `pkg/app` to `pkg/auth/sar`, where `sar.Kind` and `sar.Kinds` live (`pkg/auth/sar/authorizer.go:22`, `:29`). The core-kind table and the reference checks move to a new internal package, `internal/authref`, that both `pkg/api` and `pkg/auth/sar` import (§4.2). It adds no public name.

The audit write lives in `pkg/audit`.

## 4. Exported API

### 4.1 `pkg/api`: the authority

```go
// Authority answers the API's permission questions for one caller, without a request.
// It sees only questions that passed the reference checks (§4.2). It cannot deny one
// object inside a kind and namespace it may list: a server that narrows SAR with a
// per-object policy (Narrowed) can show less than a Reader shows for the same grants.
type Authority interface {
	// MayGet reports whether the caller may get ref by name.
	MayGet(ctx context.Context, ref objects.Ref) (bool, error)
	// MayList reports whether the caller may list gk in namespace, "" meaning cluster-wide.
	MayList(ctx context.Context, gk objects.GroupKind, namespace string) (bool, error)
	// MayReadAll reports whether the caller may list every kind of the full-read set cluster-wide.
	MayReadAll(ctx context.Context) (bool, error)
}
```

The method names differ from `ListAuthorizer.CanList` and `FullReader.FullRead`. One type can then implement both `Authority` and the request-bound interfaces without a clash.

An unexported adapter turns an `Authority` into an `Authorizer`. It answers as the production SAR authoriser does with the named-get scan off, the default (`pkg/auth/sar/authorizer.go:188`, `pkg/cli/flags.go:38`):

| API question | Adapter answer |
|---|---|
| population (`ErrAuthorizer`) | `MayList(kind, ref.Namespace)` |
| named (`NamedAuthorizer`) | `MayList(kind, ref.Namespace)`, else `MayGet(ref)` |
| list (`ListAuthorizer`) | `MayList` |
| full read (`FullReader`) | `MayReadAll` |

It implements neither `BatchAuthorizer` nor `Admitter`. The view then asks each question in turn, as it does for any authoriser without them (`pkg/api/visible.go:89`).

**What the guarantee covers.** The public build's secure mode uses the SAR authoriser alone. `api.Narrowed` (`pkg/api/authz.go:367`) is used only when a downstream build registers its own authoriser through `extension.WithAuthorizer` (`pkg/app/app.go:377`, `pkg/extension/extension.go:183`). Its policy can allow a list and still deny one object. `Authority` cannot express that: a `MayList` allow admits every object of that kind in that namespace. So the equivalence guarantee covers authorities the interface expresses: list, named get and full read per caller. A server that narrows with a per-object policy can show less than the `Reader` shows for the same list and get grants. D-171 states this limit. An object-level veto is open question 2.

### 4.2 Reference checks: one owner

`internal/authref` owns the checks and normalisation that production SAR applies before it asks anything (`pkg/auth/sar/authorizer.go:188-237`, `:246-257`). Both the SAR authoriser and the adapter call it, so there is one copy:

| Question | Denied without asking | Normalised |
|---|---|---|
| object (population or named) | unmapped kind, name over 253 bytes, namespaced kind with an empty namespace or one over 63 bytes | cluster-scoped kind: namespace `""` |
| list | unmapped kind, namespaced kind with a namespace over 63 bytes | cluster-scoped kind: namespace `""`. For a namespaced kind, `""` stays a cluster-wide list question. |

The boundary of the package:
1. It keeps the object question and the cluster-wide list question apart, as the table shows.
2. It owns the resource mapping: the core kinds and the served kinds, with the core kinds winning over a served duplicate, as `pkg/app/kinds_sar.go:53-70` does today.
3. It keeps mapped kinds apart from full-read kinds. Events and CRDs are mapped, so they can be asked about, but they are not in the full-read set (`pkg/app/kinds_sar.go:21-32`). `pkg/api/visible.go:324-348` depends on that.
4. It uses its own internal resource descriptor. `pkg/auth/sar` converts it to `sar.Kind` at its boundary, so `sar.Kind` and `sar.Kinds` stay as they are (`pkg/auth/sar/authorizer.go:22-34`).
5. It holds no authorisation interface, cache or full-read machinery. Those stay in `pkg/auth/sar`.

The adapter's lookup is built from the publication's served kinds plus the core kinds. An `Authority` therefore never sees an unmapped kind, an overlong name or a bad namespace.

### 4.3 `pkg/api`: the reads

```go
// Reader returns what the API shows one caller, for a program that holds a publication itself.
// Each call may use a different, independently built publication. It is safe for concurrent use.
// Results share no mutable memory with the publication, and no slice has spare capacity.
// It matches the API for authorities that Authority can express. A server that narrows SAR
// with a per-object policy (Narrowed) shows less, unless the Authority applies that policy too.
type Reader struct{ h *handler }

// NewReader takes the HandlerOptions that change results (commands, install features,
// backend consumers, policy interpreters). It ignores HTTP-only options.
func NewReader(opts ...HandlerOption) *Reader

func (*Reader) InstallSummary(ctx context.Context, p *engine.Published, install string, a Authority) (InstallSummary, error)
func (*Reader) Findings(ctx context.Context, p *engine.Published, install string, a Authority) ([]FindingRow, error)
func (*Reader) FindingDetail(ctx context.Context, p *engine.Published, install, findingID string, a Authority) (FindingDetail, error)
func (*Reader) RouteDetail(ctx context.Context, p *engine.Published, install string, route objects.Ref, a Authority) (RouteDetail, error)

var (
	// ErrNotSynced is the API's 503 "cache not synced": p is nil or its model is not synced.
	ErrNotSynced = errors.New("model not synced")
	// ErrNotFound is the API's 404: the install, finding or route is absent, hidden, not admitted, or not a route kind with a detail view.
	ErrNotFound = errors.New("not found")
)
```

`install` is the install ID that `/api/v1/installs` returns. An authority error comes back wrapped, testable with `errors.Is`. That is the API's 503 "authz-unavailable".

The result types exist and are exported: `InstallSummary` (`pkg/api/types.go:16`), `FindingRow` and `FindingDetail` (`pkg/api/diag_types.go:13`, `:29`), `RouteDetail` (`pkg/api/explore_types.go:424`).

What each read returns:
- **InstallSummary:** one entry of `/installs`. Header fields are gated by `(*view).installHeader` (`pkg/api/handlers.go:379`). Health and group rows come from the projection `(*view).project` (`pkg/api/visible.go:664`). `ComputedAt` is the confirmation time when the view projects or withholds (`pkg/api/handlers.go:349-357`).
- **Findings:** every row `/findings` shows the caller with no filter, in the default rank order, built by `findingRow` (`pkg/api/findings.go:180`).
- **FindingDetail:** what `/findings/{id}` returns: the row, evidence, the suggested fix, next steps and every visible affected object in one page (`Next` and `Prev` empty).
- **RouteDetail:** what `/routes/{group}/{kind}/{ns}/{name}` returns, with config and path signals, per-backend state and policy relations (`pkg/api/details.go:509`).

**Go values, not only JSON.** Some fields are kept off the wire only by `json:"-"`. A Go caller can read them. Audit of the four result types and everything they reach:

| Field (`json:"-"` unless noted) | Reached by the `Reader`? | Rule |
|---|---|---|
| `health.EndpointsEvidence.Routes` (`pkg/health/evidence.go:277`) | yes: `wireEvidence` passes this type through (`pkg/api/diagnostics.go:243`) | copy, clear `Routes` |
| `own.RefsEvidence.Group`, `.Unknown` (`pkg/health/own/evidence.go:93`, `:96`) | yes: passed through | copy, clear both |
| `health.XDSRejectsEvidence` and its stats' `Objects` (`pkg/health/evidence.go:161`, `:180`) | yes | already cleared by `wireEvidence` (`pkg/api/diagnostics.go:163-195`) |
| `health.Finding.Key`, `.Evidence`, `.ResourceSince`, `.Compare`, `.Basis` (`pkg/health/finding.go:345-368`) | no: `FindingRow` copies named fields only | none |
| `health.CheckResult.Gaps`, `.Withheld`, `.ControllerLogs` (`pkg/health/finding.go:396-402`) | no: only `/health` and diagnostics carry check results | none |
| `objects.RouteParentStatus.Written` (`pkg/objects/objects.go:235`) | no: `RouteDetail` uses API DTOs | none |
| `kinds.Descriptor.ListOnly` (`pkg/kinds/kinds.go:54`) | no: only `/meta` | none |
| custom `MarshalJSON` (`pkg/health`, `pkg/health/own`, `pkg/computed`) | checked: they add a kind tag or flatten a path, and drop nothing | none |

**Owned memory.** The promise is kept: a result shares no mutable memory with the publication. `wireEvidence` changes in the shared code. Every evidence type gets a deep copy, written per type in a new `pkg/api/evidence_copy.go`: pointers, nested slices, maps and raw bytes are copied, not only the outer struct. Known nested data today:

| Evidence | Nested mutable data |
|---|---|
| `ProcessEvidence` | `DeployerError.Object` pointer (`pkg/health/evidence.go:34`, `:57`), kept by today's struct copy (`pkg/api/diagnostics.go:204-212`) |
| `VersionSkewEvidence` | pod-name slices inside proxies and replicas (`pkg/health/evidence.go:95-108`) |
| `XDSRejectsEvidence` | `Classes` and `ReportedBy` slices (`pkg/health/evidence.go:158`, `:188`) under today's outer copies |
| `own.RefsEvidence` | `Candidates` and `Ports` slices (`pkg/health/own/evidence.go:84-96`) |
| `RawEvidence` | the JSON bytes (`pkg/health/evidence.go:293-302`) |

An evidence type the copy does not know is withheld from the `Reader` result, with `EvidenceRestricted` set, rather than passed through. The HTTP path keeps encoding it, so the JSON does not change. Two reflection tests guard this: one fails when a type `health.DecodeEvidence` knows has no copier, the other fails when a copied result shares a pointer, slice array or map with its source.

**No spare capacity.** Go callers can read `cap`. Several builders size a slice from the population before filtering, for example `make([]RouteAttachment, 0, len(fs))` (`pkg/api/details.go:615`), the listener results in `pkg/api/explain.go:189-206`, the ancestors and effective edges (`pkg/api/details.go:830`, `:983`), and `visibleNames` (`pkg/api/diagnostics.go:150`). Its capacity could tell how many entries were hidden. Rather than fix each builder, the `Reader` clips every slice in its result to its length, once, at the result boundary. A reflection walk does it over every exported field, nested slices included. Evidence copies are allocated at exact length, so the walk skips the `Evidence` field, whose types embed unexported structs that reflection cannot set. The HTTP path does not need it: JSON shows only the elements. A test checks that no slice in a result has `cap > len`.

### 4.4 `pkg/auth/sar`: the full-read resource set

```go
// NewKinds maps served and the core kinds to their resources. All lists the full-read set:
// the served kinds the catalog does not drop, then the core kinds. A nil catalog acts as the
// zero kinds.Catalog, which drops nothing.
func NewKinds(served []kinds.Served, catalog func() kinds.Catalog) Kinds
```

It returns the existing `sar.Kinds` interface, so the only new name is the function. The `sarKinds` type moves from `pkg/app/kinds_sar.go:53`. One change: a nil `catalog` becomes `func() kinds.Catalog { return kinds.Catalog{} }`, because `All` calls it unconditionally (`pkg/app/kinds_sar.go:81`). `pkg/app` calls `sar.NewKinds`. A program with a snapshot passes `Model.Served` and nil.

### 4.5 `pkg/audit`: the synchronous write

```go
// EmitSync writes rec now, encoded as Run writes it, and returns the sink's error.
// It fills the time, server, ID and request ID as Emit does, keeping any the caller set.
// It works before Run starts. After Run has stopped it writes nothing and returns ErrStopped.
// A level that is off writes nothing and returns ErrLevelDisabled.
func (l *Logger) EmitSync(ctx context.Context, rec Record) error

var (
	// ErrLevelDisabled is EmitSync's answer for a record whose level is off.
	ErrLevelDisabled = errors.New("audit level disabled")
	// ErrStopped is EmitSync's answer once Run has stopped.
	ErrStopped = errors.New("audit logger stopped")
)
```

`write` (`pkg/audit/audit.go:266`) becomes a thin wrapper over a new `writeRecord(rec) error`. `EmitSync` calls it too. One function then does ID generation, encoding and counting. The counters stay: written on success, dropped when the sink fails or the logger has stopped. A disabled record is not counted, as `Emit` does not count it.

**Lifecycle.** A stopped logger refuses `EmitSync`, as it drops `Emit`. After `Run` returns, the owner may close the writer, so a later write could race with that close. `EmitSync` holds a new mutex `syncMu` while it checks a `syncStopped` flag and writes. `Run` takes `syncMu` and sets the flag after it drains the queue, as its last step before it returns. So `Run` returns only after any synchronous write in progress has finished. `Emit` never takes `syncMu`, so it stays non-blocking. The existing `Logger.mu` is not held across a sink write. The JSON handler locks around each record, so a synchronous line never interleaves with `Run`'s lines. `EmitSync` does not wait for queued records, so its line may come before them. There is no FIFO order between the two paths.

**Boundary during draining.** `Run` sets the existing `stopped` flag before it drains (`pkg/audit/audit.go:197-206`), and `syncStopped` only after. Between the two, `Emit` drops and `EmitSync` still writes. The guarantee is about the moment `Run` returns, not the moment shutdown starts.

**Which sentinel wins.** The level check runs first. A disabled record on a stopped logger returns `ErrLevelDisabled`: it would never be written, whatever the lifecycle.

### 4.6 Name checks

None of `Authority`, `MayGet`, `MayList`, `MayReadAll`, `Reader`, `NewReader`, `ErrNotSynced`, `ErrNotFound` exists in `pkg/api` today. `NewKinds` is new in `pkg/auth/sar`. `EmitSync`, `ErrLevelDisabled` and `ErrStopped` are new in `pkg/audit`. `Reader` shares its name with `io.Reader`, but only as `api.Reader` (open question 6).

## 5. One filtering path: the handler refactor

Each read is the handler's body after the view is built, moved into an unexported function that takes a view. The handler and the `Reader` call that function. Only how the view is built differs.

| Handler | Shared function (new, unexported) | Handler keeps |
|---|---|---|
| `installs` (`pkg/api/handlers.go:340`) | `(*handler).installSummary(v, p, i)`, with the `ComputedAt` rule of `:349-357` | the loop over installs, `writeJSON` |
| `findings` (`pkg/api/findings.go:209`) | `findingRows(v, l, fs, items)`: the row loop of `:239-243` | query parsing, filters, paging |
| `findingDetail` (`pkg/api/findings.go:283`) | `(*handler).findingDetailOf(v, p, i, id)`: the detail and the full sorted affected list | query parsing, paging of affected, status codes |
| `routeDetail` (`pkg/api/details.go:509`) | `(*detail).routeDetailOf(ref)`, route-kind gate included | path values, `writeErr` |

**Finding list.** The `Reader` calls `v.findingsIn(i, nil, false)`, then `ix.Page` once with the default sort and a limit of `max(1, len(fs))`, then `findingRows`. One `Page` call avoids building the match slice once per page (`pkg/diagnose/index.go:376-383`).

**Finding detail.** `affectedOf` (`pkg/api/findings.go:378`) already returns every visible affected object, sorted. `findingDetailOf` returns that list next to the detail, without paging. The handler pages it with `pageAffected` and the request's cursor. The `Reader` links all of it into one page. Evidence, fix and next steps are built once.

**Route detail.** `routeDetailOf` checks `explore.IsDetailRoute(ref.Group, ref.Kind)` (`pkg/explore/explore.go:528`) before `open`. Any other kind is `ErrNotFound` before anything about the ref is read. The handler keeps passing the path's group, so its answers do not change.

For details, `startDetail` (`pkg/api/details.go:122`) splits in two. `find` stays in the handler. A new `newDetail(v, p, i)` builds the rest. `(*detail).open` (`:139`) returns `ok` instead of writing the 404, and the handler writes it.

**The view without a request: a small adapter.** The view reads three things from the request: the `Authorizer` argument, the per-request authz state in its context, and the audit note (`pkg/api/visible.go:89-92`, `pkg/api/authz.go:184`, `:339`). The `Reader` keeps all of that machinery and only builds the request value differently:
1. It derives a context from the caller's `ctx` with the audit note key set to a nil note. `noteOf` (`pkg/api/audit.go:246`) then finds none, so `noteSubject` and `deniedNamed` (`pkg/api/details.go:141`) write nothing. An enclosing API request's note is never touched.
2. It wraps that context in a request value and calls `withAuthzState` (`pkg/api/authz.go:290`). That installs fresh, ungated state, which hides any state of an enclosing request.
3. It builds the view with the existing `newView(r, adapter, true)`. The decision helpers and `ReportAuthzError` keep reading and writing the request's state, as they do for HTTP.

The adapter passes the masked context to the `Authority`. Cancellation and deadlines of `ctx` still apply. The view's fields and the helpers' signatures do not change.

**A fresh path memo per call.** The handler's path memo (`pkg/api/paths.go:116-134`) keys topologies by install ID, snapshot source, computed generation and delegation visibility. That fits one engine. It does not fit independently built publications: two of them can share all of those, and even the snapshot fingerprint (`internal/cachefacts/fingerprint.go:41-52`, `pkg/offline/assemble.go:458-462`), and still hold different routes. So each `Reader` call that reads paths (`RouteDetail`, and the linker's backend links in every read) works on a per-call copy of the `Reader`'s handler value with its own `paths.NewMemo(nil)`, dropped at the end. No memo is shared across calls, and `NewReader` takes no path memo. The cost is one topology build per call. That is what a fresh handler pays.

After the build, a recorded error is returned instead of the result. This is the commit wrapper's 503 rule (`pkg/api/commit.go:87`) without the rebuild loop. The rebuild handles admission and expiring allows. Neither exists here: the adapter never calls `SpendCheck` or `NoteAllow`.

## 6. What stays unexported

`view` and its methods, `findingRow`, `findingRows`, `wireEvidence`, the evidence copiers, the capacity clip, `routePaths`, `pathModel`, `linker`, the detail type, the adapter, `installHeader`, `project`, `internal/authref`, and `writeRecord` and `attrs` in `pkg/audit`. The result types are the public contract. The way they are computed is not.

## 7. Compatibility

No exported name in `pkg/` changes or goes away. `Authorizer`, `FullReader`, `ListAuthorizer`, `NamedAuthorizer`, `Narrowed`, `Viewer`, `ViewerOf`, `NewHandler` and every `HandlerOption` keep their signatures and behaviour. `Emit`, `Summarize` and `Collapse` keep theirs.

`newSARKinds` in `pkg/app` is unexported. Moving it changes no public API. The served-kinds monitor still drives the catalog in the server. The SAR authoriser's reference checks move to `internal/authref` with the same rules.

The four result types become library output as well as wire output. A later field added to them reaches both. A later field with `json:"-"` needs the same review as §4.3, and the reflection test catches it for evidence.

## 8. Engine and data-plane cost

None. No check, no watch, no computed view changes. A `Reader` call costs what the matching API request on a fresh handler costs: no batching of list questions, no shared path memo, plus the evidence copy and the capacity clip.

## 9. Testing (acceptance criteria)

1. **Equivalence (`pkg/api/library_test.go`).** For each world of the golden cases (`pkg/api/golden_test.go:61`, `:96`, `:120`) and the secure rule worlds (`pkg/api/rule_test.go:191`), and for each authority in a table, serve the API with `WithSecureMode()` and the adapter as its `Authorizer`. Compare the JSON of each `Reader` result with the API body for the same caller: `/installs` entry, all `/findings` pages joined, `/findings/{id}` with all affected pages joined, and `/routes/…`. The table has five rows: full read, list in one namespace only, get by name only on one route, nothing, and an authority that fails on one named question (criterion 2).
2. **Production SAR comparison.** Over one fake checker, `sar.Authorizer` and the adapter on an `Authority` backed by that checker give the same answer to every question. Cases: unmapped kinds, names over 253 bytes, namespaced refs with an empty or overlong namespace, and cluster-scoped kinds with and without a namespace. A run of the equivalence table with `sar.Authorizer` serving the API gives the same bodies. Failures are injected on one permission question, not by call count: the checker fails `list` of HTTPRoutes in a namespace that holds a reachable route. SAR batches, caches and orders its questions differently from the adapter, so a call count would hit different questions. Each run, HTTP and `Reader` alike, gets a fresh checker and a fresh SAR cache. A third-call failure stays as an adapter-only test that no partial result comes back.
3. **Go values.**
   - A KGWUI-023 finding on a visible Service, with a hidden route that names the port: `FindingDetail.Evidence.(*health.EndpointsEvidence).Routes` is empty, and the model's evidence still holds the route.
   - Mutation: for each evidence type, change every field of the returned evidence (pointers, nested slices, maps, raw bytes). The publication's evidence and a second read are unchanged. The two reflection tests of §4.3 pass.
   - Capacity: two worlds with the same visible objects and different hidden populations (hidden route attachments, listeners, ancestors, envoy resource names). The results are equal with `reflect.DeepEqual`, and every slice has `cap == len`.
4. **Independent publications.** One `Reader` reads publication A, then B. A and B are assembled on their own, with the same install, fingerprint and computed generation, and different routes and backends. The route detail for B equals a fresh handler's answer over B, and differs from A's.
5. **Route-kind gate.** Through both entry points: an admitted Gateway asked as a route, an unsupported route kind, and a valid route kind in the wrong group. Each is `ErrNotFound` and HTTP 404.
6. **Affected list.** A finding with more than `affectedLimit` (50) visible affected objects and hidden ones mixed in. The `Reader` returns every visible one in order and no hidden one. The joined HTTP pages equal it.
7. **No more than the API (negative).** Denied derived information is asserted apart from references a readable source discloses:
   - Install header: with list on the Deployment's namespace and no get, the header fields show (population access is enough). For a class-only install, the name comes from the GatewayClass list. With neither, `DetailsHidden` is set and readiness is `ReadinessUnknown`.
   - Route detail: a backend name written in the readable route stays, as on the wire (`pkg/api/details.go:742-758`). Its `Backend` state is absent when the caller may not get it.
   - A route in a hidden namespace is `ErrNotFound`. A finding on a hidden object is absent from `Findings` and `ErrNotFound` from `FindingDetail`. Names that only derived data could reveal (affected entries, evidence routes) appear nowhere in the Go value.
8. **Isolation.** A `Reader` call inside an HTTP handler with the request's context leaves the outer request's audit subject, denial flag, check count and error unchanged. Many `Reader` calls on goroutines that share one context pass under `-race`.
9. **Errors.** An authority error is returned wrapped, never a partial result, and the API answers 503 for the same authority. A nil or unsynced publication is `ErrNotSynced`.
10. **Full-read set (`pkg/auth/sar`).** `NewKinds` keeps the order and key of today's `All` and drops watched kinds the catalog knows are no longer served. With a nil catalog, `All` does not panic and keeps every kind. The `pkg/app` tests of `sarKinds` move along.
11. **Audit.** `EmitSync` writes the same line as `Run` for the same stamped record. It works with `Run` never started. It fills the request ID from the context and keeps a caller's time, ID and server. Concurrent `EmitSync` and `Emit` under a running `Run` give whole lines only, under `-race`. After `Run` returns, `EmitSync` returns `ErrStopped`, writes nothing and counts a drop. A failing writer returns its error and counts a drop. A disabled level returns `ErrLevelDisabled`. `Emit`'s tests pass unchanged.
12. **Shutdown during a blocked synchronous write.** Deterministic, with a sink that blocks on a channel:
    1. Start `Run` and enter an `EmitSync` write.
    2. Block the sink after it reports entry.
    3. Cancel `Run`, and check that it has not returned.
    4. Release the sink, and check that both `EmitSync` and `Run` finish.
    5. Close the sink, and check that a later `EmitSync` returns `ErrStopped` without touching it.
    A disabled record on the stopped logger returns `ErrLevelDisabled`.

Each existing handler test and golden must pass unchanged. That shows the refactor kept the HTTP results.

## 10. Size estimate and pull requests

The work lands in two pull requests, S8 first. S8 is small, independent and approved in direction by the round 2 review.

| PR | File | Production lines | Test lines |
|---|---|---|---|
| 1 (S8) | `pkg/audit/audit.go`, `audit_test.go` | ~70 | ~200 (criteria 11, 12) |
| 2 (S5r) | `pkg/api/library.go` (new): `Authority`, adapter, `Reader`, four reads, errors, context masking, per-call memo, capacity clip | ~300 | |
| 2 | `pkg/api/evidence_copy.go` (new): deep copy per evidence type | ~220 | |
| 2 | `pkg/api/handlers.go`, `findings.go`, `details.go`, `diagnostics.go`: shared builders, `startDetail` split, `open` returns `ok` | ~130 changed | |
| 2 | `internal/authref` (new): resource mapping and reference checks | ~130 (~90 moved) | |
| 2 | `pkg/auth/sar/kinds.go` (new), `authorizer.go`, `pkg/app/kinds_sar.go` | ~120 (~90 moved) | |
| 2 | `pkg/api/library_test.go` (new) | | ~700 (criteria 1, 3 to 9) |
| 2 | `pkg/api/evidence_copy_test.go` (new) | | ~200 (mutation and reflection) |
| 2 | `pkg/auth/sar` and `pkg/app` tests | | ~200 (criteria 2, 10) |

PR 1: 2 files, about 270 lines. PR 2: about 16 files, about 2,000 lines, of which ~900 production (~180 of it moved) and ~1,100 tests. In total about 18 files and 2,300 lines, a little over half of it tests. r3 is larger than r2 because of the recursive evidence copy, the capacity clip and their tests. It drops r2's view refactor. Both pull requests pass the change-size limit, so the owner approves the scope before code.

## 11. Releases

Both seams add exported names, so they need a minor. Open question 1 asks which one.

## 12. Decisions

- **D-171** (S5r): request-free reads through `Authority` and `Reader`, one filtering path, secure-mode projection only, results that own their memory and carry no spare capacity, a fresh path memo per call, a guarantee limited to what `Authority` expresses, full-read set as `sar.NewKinds`.
- **D-172** (S8): `(*Logger).EmitSync`, `ErrLevelDisabled` and `ErrStopped`. A stopped logger refuses synchronous writes, and `ErrLevelDisabled` wins over `ErrStopped`. `Emit` is unchanged.

## 13. Version

Recommendation: these seams ship alone as `v0.11.0`, and Phase 9 becomes `v0.12.0`. This is the D-150 pattern. A small library minor goes first, so its consumers do not wait for a large phase. Phase 9's design is not approved yet, and both seams can be built now. The cost is one more renumbering of Phase 9 in the roadmap and its design branch.

## 14. Risks

- **The request value at the boundary.** A later change may read more of the request inside the view, such as a header. The library would then see an empty value. Mitigation: the equivalence test runs every read under each authority, and a comment on `newView` names the `Reader` as a caller. Removing the request from the view is a separate goal, not part of this design.
- **New evidence types.** A new evidence type needs a copier. The reflection test fails until it has one, and until then the `Reader` withholds that evidence.
- **Adapter drift.** If the production authoriser changes its population rule, adapter answers differ from the server's. Criterion 2 catches it, because it runs `sar.Authorizer` itself with fresh state per run.
- **New serialisation-only fields.** A later `json:"-"` field outside evidence is not caught by the reflection test. Mitigation: §7 makes it a review rule.
- **The result types become a library contract.** Changes to `RouteDetail` and friends now need a library review as well as a wire review.
- **No batching.** A limited authority over a large snapshot asks one question at a time. That is fine for a CLI and too slow for a server. Batching can come later as an optional interface on `Authority`.
- **`sar` dependencies.** A program that wants only `NewKinds` imports `pkg/auth/sar`, which pulls in the Kubernetes client. A program that holds a snapshot has it already.

## 15. Open questions for the owner

1. **Release number.** Seams as `v0.11.0` with Phase 9 as `v0.12.0` (recommended, §13), or the seams inside Phase 9's `v0.11.0`?
2. **Object-level veto (option b of review finding 3).** Recommended: no veto in this release, and D-171 limits the guarantee (§4.1). The other option adds an optional interface that an `Authority` may also implement, answering one object as a population member or by name. The `Reader` would then build `Narrowed{Base: adapter, Policy: veto}`, the server's own path. A downstream build that registers its own authoriser narrows its HTTP results. Its Reader results are not narrowed unless its Authority applies the same policy. Does a consumer need to reproduce a narrowed downstream build now? The review suggests revisiting this with bundle mode, which plans its own authorisation model.
3. **Secure mode only.** Is a local-mode variant (D-013 restricted rows) needed by any consumer?
4. **Finding-list options.** Is "every shown row, rank order" enough, or do consumers need the `/findings` filters (severity, code, kind, namespace, scope)?
5. **"Basis" and "withheld reason" in the finding detail.** The API's finding detail has no basis field and no reason code. It has `Restricted`, `EvidenceRestricted`, the restricted detail text, and the fix's `Basis` text. The design returns exactly that. Is that enough?
6. **Names.** `Reader`, `MayGet`/`MayList`/`MayReadAll`, `internal/authref`, or other names?
7. **Named-get scan.** Should `NewReader` take the scan setting, so the adapter can match a server run with `--authz-named-get-scan`?
