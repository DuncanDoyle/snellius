# API seams (S5r, S8): Design

**Status:** r1, proposed. Not reviewed. The owner decides D-171, D-172 and §15.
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
- No local-mode (D-013 restricted rows) results from the library. It runs the secure-mode projection only (§4.2, open question 3).
- No filters, sorting or paging options for the finding list in this release (open question 4).
- No change to `Emit`. It stays non-blocking.

### Anti-goals
- **The library shows more than the API.** For the same caller and the same publication, a result never holds a field, row or object that the API hides.
- **An authority error reads as a deny.** The API answers 503. The library returns the error, never a partial result.

## 2. Requirements

1. One exported interface with the API's three questions: may get this ref, may list this kind in this namespace, full read.
2. A public constructor for the full-read resource set, built as `(*sarKinds).All` builds it (`pkg/app/kinds_sar.go:80`).
3. Four reads, each taking a publication, an install and an authority, and each returning the API's result: install summary, finding list, finding detail, route detail.
4. One public synchronous write of a schema 1 audit record that returns the write error and uses the logger's encoding.
5. Every exported name in `pkg/` keeps working.

## 3. Placement

The four reads live in `pkg/api`, next to the unexported code they call. The authority adapter lives there too: `pkg/auth/sar` imports `pkg/api` (for `api.ListQuery`), so `pkg/api` cannot import `sar`.

The full-read resource set moves from `pkg/app` to `pkg/auth/sar`, where `sar.Kind` and `sar.Kinds` live (`pkg/auth/sar/authorizer.go:22`, `:29`).

The audit write lives in `pkg/audit`.

## 4. Exported API

### 4.1 `pkg/api`: the authority

```go
// Authority answers the API's permission questions for one caller, without a request.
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

### 4.2 `pkg/api`: the reads

```go
// Reader returns what the API shows one caller, for a program that holds a publication itself.
// It is safe for concurrent use.
type Reader struct{ h *handler }

// NewReader takes the HandlerOptions that change results (commands, install features,
// backend consumers, policy interpreters, path memo). It ignores HTTP-only options.
func NewReader(opts ...HandlerOption) *Reader

func (*Reader) InstallSummary(ctx context.Context, p *engine.Published, install string, a Authority) (InstallSummary, error)
func (*Reader) Findings(ctx context.Context, p *engine.Published, install string, a Authority) ([]FindingRow, error)
func (*Reader) FindingDetail(ctx context.Context, p *engine.Published, install, findingID string, a Authority) (FindingDetail, error)
func (*Reader) RouteDetail(ctx context.Context, p *engine.Published, install string, route objects.Ref, a Authority) (RouteDetail, error)

var (
	// ErrNotSynced is the API's 503 "cache not synced": p is nil or its model is not synced.
	ErrNotSynced = errors.New("model not synced")
	// ErrNotFound is the API's 404: the install, finding or route is absent, hidden or not admitted.
	ErrNotFound = errors.New("not found")
)
```

`install` is the install ID that `/api/v1/installs` returns. An authority error comes back wrapped, testable with `errors.Is`. That is the API's 503 "authz-unavailable".

The result types already exist and are exported: `InstallSummary` (`pkg/api/types.go:16`), `FindingRow` and `FindingDetail` (`pkg/api/diag_types.go:13`, `:29`), `RouteDetail` (`pkg/api/explore_types.go:424`).

What each read returns:
- **InstallSummary:** one entry of `/installs`. Header fields are gated by `(*view).installHeader` (`pkg/api/handlers.go:379`). Health and group rows come from the report projection `(*view).project` (`pkg/api/visible.go:664`).
- **Findings:** every row `/findings` shows the caller with no filter, in the default rank order. Each row is built by `findingRow` (`pkg/api/findings.go:180`).
- **FindingDetail:** what `/findings/{id}` returns: the row, evidence through `wireEvidence` (`pkg/api/diagnostics.go:163`), the suggested fix, next steps and the related (affected) objects. `Affected` holds every visible object in one page, so `Next` and `Prev` are empty.
- **RouteDetail:** what `/routes/{group}/{kind}/{ns}/{name}` returns, with the config and path signals, per-backend state and policy relations (`pkg/api/details.go:509`).

### 4.3 `pkg/auth/sar`: the full-read resource set

```go
// NewKinds maps served and the core kinds to their resources. All lists the full-read set:
// the served kinds catalog does not drop, then the core kinds. A nil catalog keeps every served kind.
func NewKinds(served []kinds.Served, catalog func() kinds.Catalog) Kinds
```

It returns the existing `sar.Kinds` interface, so the only new name is the function. The `coreKinds` table and the `sarKinds` type move from `pkg/app/kinds_sar.go:24` and `:53` unchanged. `pkg/app` calls `sar.NewKinds`. A program with a snapshot passes `Model.Served` and a nil catalog.

### 4.4 `pkg/audit`: the synchronous write

```go
// EmitSync writes rec now, encoded as Run writes it, and returns the sink's error.
// It fills the time, server, ID and request ID as Emit does. It neither queues nor drops.
// A level that is off writes nothing and returns ErrLevelDisabled.
func (l *Logger) EmitSync(ctx context.Context, rec Record) error

// ErrLevelDisabled is EmitSync's answer for a record whose level is off.
var ErrLevelDisabled = errors.New("audit level disabled")
```

`write` (`pkg/audit/audit.go:266`) becomes a thin wrapper over a new `writeRecord(rec) error`, which `EmitSync` also calls. The counters stay as they are: written on success, dropped when the sink fails. The JSON handler locks around each record, so a synchronous write never interleaves with `Run`'s lines. `EmitSync` does not wait for queued records, so its line may come before them. It also works when `Run` is not running.

### 4.5 Name checks

None of `Authority`, `MayGet`, `MayList`, `MayReadAll`, `Reader`, `NewReader`, `ErrNotSynced`, `ErrNotFound` exists in `pkg/api` today. `NewKinds` is new in `pkg/auth/sar`. `EmitSync` and `ErrLevelDisabled` are new in `pkg/audit`. `Reader` shares its name with `io.Reader`, but only as `api.Reader` (open question 5).

## 5. One filtering path: the handler refactor

Each read is the handler's body after the view is built, moved into an unexported function that takes a view. The handler and the `Reader` call that function. Only how the view is built differs.

| Handler | Shared function (new, unexported) | Handler keeps |
|---|---|---|
| `installs` (`pkg/api/handlers.go:340`) | `(*handler).installSummary(v, p, i) InstallSummary` | the loop over installs, `writeJSON` |
| `findings` (`pkg/api/findings.go:209`) | none new: `v.findingsIn`, `ix.Page` and `findingRow` | query parsing, filters, paging |
| `findingDetail` (`pkg/api/findings.go:283`) | `(*handler).findingDetailOf(v, p, i, id, cursor) (FindingDetail, error)` | query parsing, `noteSubject`, status codes |
| `routeDetail` (`pkg/api/details.go:509`) | `(*detail).routeDetailOf(ref) (RouteDetail, error)` | path values, `writeErr` |

For the finding list the `Reader` calls the same functions the handler calls: `v.findingsIn(i, nil, false)`, then `ix.Page` with the default sort and `explore.MaxLimit`, page after page until `Next` is empty. No row logic is copied.

For details, `startDetail` (`pkg/api/details.go:122`) splits in two. `find` stays in the handler. A new `newDetail(v, p, i)` builds the rest. `(*detail).open` (`:139`) returns `ok` instead of writing the 404. The handler writes it.

**The view without a request.** `view` and the authz helpers read the request for three things: the `Authorizer` argument, the per-request state in its context (full read, first error, check count), and the audit note (`pkg/api/visible.go:24`, `pkg/api/authz.go:184`, `:339`). `Authorizer` takes `*http.Request` in its exported signature, so the request cannot leave the view without a breaking change. The `Reader` therefore builds an internal request value. It carries only `ctx` and fresh authz state from `withAuthzState` (`pkg/api/authz.go:290`), not gated. No HTTP is served. The view is built with `newView(r, adapter, true)`, so the projection is on, as under `WithSecureMode`. After the build, a recorded error is returned instead of the result. This is the commit wrapper's 503 rule (`pkg/api/commit.go:87`) without the rebuild loop. The rebuild handles admission and expiring allows. Neither exists here: the adapter never calls `SpendCheck` or `NoteAllow`.

## 6. What stays unexported

`view` and its methods, `findingRow`, `wireEvidence`, `routePaths`, `pathModel`, `linker`, the detail type, the adapter from `Authority` to `Authorizer`, `installHeader`, `project`, and `writeRecord` and `attrs` in `pkg/audit`. The result types are the public contract. The way they are computed is not.

## 7. Compatibility

No exported name in `pkg/` changes or goes away. `Authorizer`, `FullReader`, `ListAuthorizer`, `NamedAuthorizer`, `Viewer`, `ViewerOf`, `NewHandler` and every `HandlerOption` keep their signatures and behaviour. `Emit`, `Summarize` and `Collapse` keep theirs.

`newSARKinds` in `pkg/app` is unexported. Moving it changes no public API. The served-kinds monitor still drives the catalog in the server.

The four result types become library output as well as wire output. A later field added to them reaches both, which is the point. Removing a field is a breaking change for both, as it is today for the wire.

## 8. Engine and data-plane cost

None. No check, no watch, no computed view changes. A `Reader` call costs what the matching API request costs, without HTTP and without batching of list questions.

## 9. Testing

1. **Equivalence (`pkg/api/library_test.go`).** For each world of the golden cases (`pkg/api/golden_test.go:61`, `:96`, `:120`) and the secure rule worlds (`pkg/api/rule_test.go:191`), and for each authority in a table, serve the API with `WithSecureMode()` and the adapter as its `Authorizer`. Compare the JSON of each `Reader` result with the API body for the same caller: `/installs` entry, all `/findings` pages joined, `/findings/{id}` with all affected pages joined, and `/routes/…`. The authority table has five rows: full read, list in one namespace only, get by name only on one route, nothing, and an authority that fails on its third call.
2. **No more than the API (negative).** With a limited authority: a route in a hidden namespace is `ErrNotFound`, where the API answers 404. A finding on a hidden object is absent from `Findings` and `ErrNotFound` from `FindingDetail`. Without get on the controller Deployment, the summary has `DetailsHidden` and empty name, version and readiness. A backend the caller may not get has no state in the route detail. Each case also asserts the hidden name appears nowhere in the marshalled result.
3. **Errors.** An authority error is returned wrapped, never a partial result, and the API answers 503 for the same authority. A nil or unsynced publication is `ErrNotSynced`.
4. **Full-read set (`pkg/auth/sar`).** `NewKinds` keeps the order and key of today's `All`, drops watched kinds the catalog knows are no longer served, and keeps every kind under a nil catalog. The `pkg/app` tests of `sarKinds` move along.
5. **Audit.** `EmitSync` writes the same line as `Run` writes for the same stamped record. A failing writer returns its error and counts one drop. A disabled level returns `ErrLevelDisabled` and writes nothing. `Emit`'s tests stay unchanged and pass.

Each existing handler test and golden must pass unchanged. That shows the refactor kept the HTTP results.

## 10. Size estimate

| File | Change |
|---|---|
| `pkg/api/library.go` (new) | `Authority`, adapter, `Reader`, four reads, errors: ~200 lines |
| `pkg/api/handlers.go`, `findings.go`, `details.go` | extract three functions, split `startDetail`, `open` returns `ok`: ~90 lines changed |
| `pkg/api/library_test.go` (new) | equivalence and negative tests: ~350 lines |
| `pkg/auth/sar/kinds.go` (new), `pkg/app/kinds_sar.go` | move ~90 lines, `pkg/app` keeps a 3-line call |
| `pkg/auth/sar/kinds_test.go` (new or moved) | ~60 lines |
| `pkg/audit/audit.go`, `audit_test.go` | `EmitSync`, `writeRecord`, tests: ~90 lines |

About 9 files and 800 lines, most of it tests. It passes the change-size limit, so the owner approves the scope before code. S8 is small and independent and can be its own pull request.

## 11. Releases

Both seams add exported names, so they need a minor. Open question 1 asks which one.

## 12. Decisions

- **D-171** (S5r): request-free reads through `Authority` and `Reader`, one filtering path, secure-mode projection only, full-read set as `sar.NewKinds`.
- **D-172** (S8): `(*Logger).EmitSync` and `ErrLevelDisabled`, with `Emit` unchanged.

## 13. Version

Recommendation: these seams ship alone as `v0.11.0`, and Phase 9 becomes `v0.12.0`. This is the D-150 pattern. A small library minor goes first, so its consumers do not wait for a large phase. Phase 9's design is not approved yet, and both seams are ready to build now. The cost is one more renumbering of Phase 9 in the roadmap and its design branch.

## 14. Risks

- **The internal request value.** A later change may read more of the request inside the view, such as a header. The library would then see an empty value. Mitigation: the equivalence test runs every read under each authority, and a comment on `newView` names the `Reader` as a caller.
- **Adapter drift.** If the production authoriser changes its population rule (for example the named-get scan turns on by default), adapter answers differ from the server's. The equivalence test cannot see that, because both sides use the adapter. Mitigation: a test that runs `sar.Authorizer` and the adapter over the same fake checker and compares answers.
- **The result types become a library contract.** Changes to `RouteDetail` and friends now need a library review as well as a wire review.
- **No batching.** A limited authority over a large snapshot asks one question at a time. That is fine for a CLI and too slow for a server. Batching can come later as an optional interface on `Authority`.
- **`sar` dependencies.** A program that wants only `NewKinds` imports `pkg/auth/sar`, which pulls in the Kubernetes client. A program that holds a snapshot has it already.

## 15. Open questions for the owner

1. **Release number.** Seams as `v0.11.0` with Phase 9 as `v0.12.0` (recommended, §13), or the seams inside Phase 9's `v0.11.0`?
2. **"Basis" and "withheld reason" in the finding detail.** The API's finding detail has no basis field and no reason code. It has `Restricted`, `EvidenceRestricted`, the restricted detail text, and the fix's `Basis` text. The design returns exactly that. Exposing `health.Basis` would show more than the API, so it is left out. Is that enough?
3. **Secure mode only.** The library always projects as secure mode does. Is a local-mode variant (D-013 restricted rows) needed by any consumer?
4. **Finding-list options.** Is "every shown row, rank order" enough, or do consumers need the `/findings` filters (severity, code, kind, namespace, scope)?
5. **Names.** `Reader` and `MayGet`/`MayList`/`MayReadAll`, or other names, such as `Reads`?
6. **Named-get scan.** Should `NewReader` take the scan setting, so the adapter can match a server run with `--authz-named-get-scan`?
