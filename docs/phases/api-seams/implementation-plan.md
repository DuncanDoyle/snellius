# API seams (S5r, S8) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Export a synchronous audit write (`(*audit.Logger).EmitSync`, #98) and permission-filtered reads without an HTTP request (`api.Reader`, #97), sharing one filtering path with the HTTP handlers.

**Architecture:** S8 adds `EmitSync` next to `Emit` and shares one unexported write function. S5r moves the reference checks into `internal/authref`, splits each handler's body into an unexported builder that takes a view, and adds a `Reader` that builds the view from an `Authority` adapter. It returns each result through the API's own JSON encoding.

**Tech Stack:** Go (module `github.com/DuncanDoyle/snellius`), `encoding/json`, `log/slog`, `k8s.io/apimachinery`.

**Spec:** `docs/phases/api-seams/design.md` (r7, owner-approved 2026-12-24; Codex round 7 approved). Decisions D-171 (S5r) and D-172 (S8) in `docs/decisions.md`. Code refs in the design are at `49ad5f0`.

## Global Constraints

- Two pull requests, S8 first. PR 1 is Task 1. PR 2 is Tasks 2 to 8. Each PR branches from `main` (`duncandoyle/auditSync`, `duncandoyle/apiReader`). These branch names are the plan's call.
- No exported name in `pkg/` changes or goes away (design §7). New exported names are exactly: `api.Authority`, `api.Reader`, `api.NewReader`, `(*api.Reader).WithNamedGetScan`, the four read methods, `api.ErrNotSynced`, `api.ErrNotFound`, `api.ErrEncoding`, `sar.NewKinds`, `(*audit.Logger).EmitSync`, `audit.ErrLevelDisabled`, `audit.ErrStopped`.
- No new endpoint, UI change, wire-format change or new dependency (design §1).
- Every existing handler test and golden passes unchanged (design §9, last line). A changed golden is a defect, except in the two prefetch fixtures that Task 4 adds.
- Public repo: no vendor or product names other than kgateway and Gateway API in code, comments or test data. No local paths.
- Go doc comments on every new exported name, per go.dev/doc/comment. Code comments are 1 or 2 lines.
- Scratch files go in `.agents-tmp/`, never `/tmp`.
- Commit trailer: `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Run `go test ./... -race` and `go vet ./...` before each commit that ends a task.

## Review Focus

The five inputs most likely to break a user, each pinned by a test in the task named:
1. A `Reader` call made inside an HTTP handler, with that request's context: the outer request's audit note and authz state must be unchanged (Task 7, criterion 8).
2. Two publications built independently with the same install ID and generation: the second read must not see the first one's routes (Task 7, criterion 4).
3. An `Authority` that returns an error on one question only: no partial result, and the API answers 503 (Task 7, criterion 9).
4. Evidence whose top-level object has no `kind` member at all: it keeps today's behaviour (`*health.RawEvidence` with the bytes), not `ErrEncoding` (Task 3).
5. `EmitSync` on a nil `*Logger`: it returns `ErrLevelDisabled`, as `Enabled` treats nil as off, and does not panic (Task 1).

---

## PR 1: S8

### Task 1: `(*Logger).EmitSync`

**Files:**
- Modify: `pkg/audit/audit.go` (`Logger` struct :27, `Run` :188, `write` :266)
- Test: `pkg/audit/audit_test.go`

**Interfaces:**
- Produces: `func (l *Logger) EmitSync(ctx context.Context, rec Record) error`; `var ErrLevelDisabled, ErrStopped error` with the texts of design §4.5; unexported `func (l *Logger) writeRecord(rec Record) error`; fields `syncMu sync.Mutex`, `syncStopped bool`; package-private test hook `var syncBarrierHook func()` (nil in production), called by `Run` just before it takes `syncMu`.

- [ ] **Step 1: Write the failing tests** (criteria 11 and 12)

```go
func TestEmitSyncMatchesRun(t *testing.T)          // same stamped record: EmitSync line == Run line, byte for byte
func TestEmitSyncWithoutRun(t *testing.T)          // Run never started: line written, written counter +1
func TestEmitSyncStamps(t *testing.T)              // request ID from ctx when empty; caller's Request.ID, Time, ID, Server kept
func TestEmitSyncWhileDraining(t *testing.T)       // in syncBarrierHook (after stopped, before syncStopped): Emit drops, EmitSync writes
func TestEmitSyncConcurrentWithEmit(t *testing.T)  // N goroutines each, Run running: every line parses as JSON (-race)
func TestEmitSyncAfterStop(t *testing.T)           // after Run returns: errors.Is(err, ErrStopped), sink untouched, dropped +1
func TestEmitSyncWriterError(t *testing.T)         // failing writer: its error returned, dropped +1
func TestEmitSyncLevelDisabled(t *testing.T)       // ErrLevelDisabled, nothing written, no counter change; nil *Logger too
func TestEmitSyncBlockedShutdown(t *testing.T)     // criterion 12, steps 1-5, via syncBarrierHook; then a disabled record returns ErrLevelDisabled
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./pkg/audit/ -run EmitSync -race`
Expected: FAIL to compile, `l.EmitSync undefined`.

- [ ] **Step 3: Implement**

`write` becomes `_ = l.writeRecord(rec)`. `writeRecord` holds today's body and returns the handler error. `EmitSync` order: level check (`ErrLevelDisabled`), request ID from ctx, `stamp`, take `syncMu`, check `syncStopped` (count a drop, return `ErrStopped`), `writeRecord`, release. `Run`'s `ctx.Done()` branch, after the drain loop finds the queue empty: call `syncBarrierHook` if set, take `syncMu`, set `syncStopped`, release, return. `Emit` never takes `syncMu`.

- [ ] **Step 4: Run the package tests**

Run: `go test ./pkg/audit/ -race -count=3`
Expected: PASS, the existing `Emit`, `Summarize` and `Collapse` tests unchanged.

- [ ] **Step 5: Commit, then open PR 1**

```bash
git add pkg/audit/audit.go pkg/audit/audit_test.go
git commit -m "audit: EmitSync writes one record now and returns the sink's error (D-172)"
```

---

## PR 2: S5r

### Task 2: `internal/authref` and `sar.NewKinds`

**Files:**
- Create: `internal/authref/authref.go`, `internal/authref/authref_test.go`
- Create: `pkg/auth/sar/kinds.go`, `pkg/auth/sar/kinds_test.go` (tests moved from `pkg/app/app_test.go:2158-2190`)
- Modify: `pkg/auth/sar/authorizer.go:188-259` (`authorize`, `listAttrs`, `CanList`) and `pkg/auth/sar/batch.go:66-76` (`ResolveLists`)
- Modify: `pkg/app/kinds_sar.go` (deleted), the `pkg/app/app.go` call site

**Interfaces:**
- Produces, in `internal/authref`. The rules take a resolved descriptor, so every `sar.Kinds` implementation keeps working: `sar` resolves through its own `Kinds.Lookup` and converts the `sar.Kind` at its boundary.
  - `type Resource struct { Group, Resource string; Namespaced bool }`
  - `func ObjectChecks(ref objects.Ref) bool`: the checks a list question cannot make (name ≤ 253 bytes).
  - `func Object(r Resource, ref objects.Ref) (namespace string, ok bool)`: `ObjectChecks`, then the population namespace rule. A namespaced kind needs a namespace of 1 to 63 bytes. A cluster-scoped kind gets `""`.
  - `func List(r Resource, namespace string) (string, bool)`: a namespaced kind with a namespace over 63 bytes is false, and `""` stays cluster-wide. A cluster-scoped kind gets `""`.
  - `type Table struct{…}`; `func NewTable(served []kinds.Served) *Table`; `func (t *Table) Lookup(group, kind string) (Resource, bool)`. Core kinds win over a served duplicate (`pkg/app/kinds_sar.go:53-70`). Used by `sar.NewKinds` and by the adapter (Task 6).
  - `func (t *Table) FullRead(catalog kinds.Catalog) []Resource`: the served kinds the catalog does not drop, then the core kinds. Events and CRDs are mapped but not full-read (`pkg/app/kinds_sar.go:21-32`).
- Produces, in `pkg/auth/sar`: `func NewKinds(served []kinds.Served, catalog func() kinds.Catalog) Kinds`. A nil catalog acts as `kinds.Catalog{}`. `sar.Kind` and `sar.Kinds` are unchanged.

- [ ] **Step 1: Write the failing tests**
  - `authref_test.go`: a table test of `Object` and `List` over the design §4.2 cases. The cases are an unmapped kind, a 254-byte name, a namespaced ref with `""` and with a 64-byte namespace, a cluster-scoped kind with and without a namespace, and a namespaced list with `""`.
  - `kinds_test.go`: the moved tests, plus `TestNewKindsNilCatalog` (`All` does not panic and keeps every kind). Add `TestNewKindsExactOrderAndKey`: an explicit ordered resource list and the literal key string that `All` returns today, with a served duplicate of a core kind. Capture both from `newSARKinds` at HEAD before the move.
- [ ] **Step 2: Run to verify they fail.** `go test ./internal/authref/ ./pkg/auth/sar/ -run 'Object|List|NewKinds'`. Expected: FAIL to compile.
- [ ] **Step 3: Implement.** Move the code. `authorize`, `listAttrs`, `CanList` and `ResolveLists` keep their answers and call `authref.Object` and `authref.List`.
- [ ] **Step 4: Run** `go test ./internal/authref/ ./pkg/auth/sar/ ./pkg/app/ ./pkg/api/ -race`. Expected: PASS. No existing test changes, except the moved ones.
- [ ] **Step 5: Commit**: `auth: reference checks in internal/authref; sar.NewKinds (D-171)`

### Task 3: exact `kind` in `health.DecodeEvidence`

**Files:**
- Modify: `pkg/health/evidence.go:305-350`
- Test: `pkg/health/evidence_test.go`

**Interfaces:**
- Produces: `DecodeEvidence` keeps its signature. A `"kind"` value that is not a JSON string returns an error, which Task 7 wraps as `ErrEncoding`.

- [ ] **Step 1: Write the failing tests**

```go
func TestDecodeEvidenceExactKind(t *testing.T) // {"kind":"example.test/diagnostic","Kind":"process",...} -> *RawEvidence, same bytes
func TestDecodeEvidenceBadKind(t *testing.T)   // {"kind":1,...} and {"kind":null,...} -> error, nil evidence
func TestDecodeEvidenceNoKind(t *testing.T)    // {"diagnostic":"x"} -> *RawEvidence{Kind:""}, same bytes (today's result, evidence.go:350)
func TestDecodeEvidenceNull(t *testing.T)      // "null" and empty input -> nil, nil (unchanged)
```

- [ ] **Step 2: Run to verify `ExactKind` and `BadKind` fail.** `go test ./pkg/health/ -run DecodeEvidence`. Expected: `ExactKind` gets `*ProcessEvidence`, and `BadKind` gets no error for `null`.
- [ ] **Step 3: Implement.** Decode the top level into `map[string]json.RawMessage` and read the `"kind"` key exactly. If it is present, its raw value must start with `"`, so `null` fails too. Then decode it into a string. A missing key gives `""`, as today.
- [ ] **Step 4: Run** `go test ./pkg/health/ ./pkg/api/ -race`. Expected: PASS.
- [ ] **Step 5: Commit**: `health: evidence dispatch reads the exact kind member (D-171)`

### Task 4: object checks before a prefetched population answer

**Files:**
- Modify: `pkg/api/visible.go:206-211` (`(*view).member`)
- Test: `pkg/api/prefetch_test.go` (new, `package api_test`, production `sar.Authorizer` as in `pkg/api/rule_test.go:848`)

**Interfaces:**
- Consumes: `authref.ObjectChecks` (Task 2).
- Produces: two fixture constructors, `prefetchOverlongResource()` and `prefetchOverlongBasis()`, in `prefetch_test.go`. Task 7 reuses them through the shared world type.

- [ ] **Step 1: Write the failing test** (the HTTP half of criterion 2's prefetch case)

`TestPrefetchedAnswerRejectsOverlongName` has two subtests:
1. A projected finding whose resource has a 254-byte name, in a namespace the caller may list.
2. The overlong ref in a finding's basis.

Serve with `WithSecureMode()` and `sar.Authorizer`, so the view prefetches. Each subtest compares the projected report with the same fixture served by an authoriser without `BatchAuthorizer`, which makes a direct check. For subtest 1, the finding is also absent from `/findings`.
- [ ] **Step 2: Run to verify it fails.** `go test ./pkg/api/ -run PrefetchedAnswer`. Expected: FAIL, the prefetched side admits the ref.
- [ ] **Step 3: Implement.** Change only the prefetched path of `member`. A prefetched allow for a ref that fails `authref.ObjectChecks` becomes a deny. Without a prefetched answer, `member` still calls `decide` directly, so a custom authoriser sees no change.
- [ ] **Step 4: Run** `go test ./pkg/api/ -race`. Expected: PASS, all goldens unchanged.
- [ ] **Step 5: Commit**: `api: a prefetched list answer no longer admits an overlong object name (D-171)`

### Task 5: shared builders (refactor, no behaviour change)

**Files:**
- Modify: `pkg/api/handlers.go:168-173` (`writeJSON`), `:340-366` (`installs`), `:406-419` (`find`)
- Modify: `pkg/api/findings.go:209-243` (`findings`), `:283-336` (`findingDetail`)
- Modify: `pkg/api/details.go:122-133` (`startDetail`), `:139-159` (`open`), `:509-520` (`routeDetail`)
- Test: `pkg/api/characterize_test.go` (new, `package api`)

**Interfaces:**
- Produces (all unexported, design §5; types copied from the code at HEAD):
  - `func encodeResult(v any) ([]byte, error)`: `json.NewEncoder(&buf).Encode(v)`, the only encode call. `writeJSON` uses it.
  - `func installByID(p *engine.Published, id string) *engine.InstallModel`: the loop of `find`, which `find` then calls.
  - `func (h *handler) installSummary(v *view, p *engine.Published, i *engine.InstallModel) InstallSummary`, with the `ComputedAt` rule of `handlers.go:349-357`.
  - `func findingRows(v *view, l linker, fs …, items …) []FindingRow`: the row loop of `findings.go:239-243`, with the parameter types of `findingRow` (`:180`).
  - Finding detail splits in two, so the handler keeps its order: cursor check first, then linking of one page, then evidence.
    1. `func (h *handler) findingHead(v *view, p *engine.Published, i *engine.InstallModel, id string) (findingHead, bool)` returns the row, the linker, the finding index and the unlinked affected refs (`[]objects.Ref` from `affectedOf`). It also calls `noteSubject`.
    2. `func (h *handler) findingBody(fh findingHead, affected []LinkedRef, total int) FindingDetail` builds evidence, fix and next steps.
    The handler runs `findingHead`, then `pageAffected` (a bad cursor fails here, before any evidence permission question), then links that page, then `findingBody`. The `Reader` links all the refs.
  - `func (h *handler) newDetail(v *view, p *engine.Published, i *engine.InstallModel, r *http.Request) *detail`. It is a handler method, because it builds `h.linker` and the detail keeps `h` for `d.h.routePaths` (`details.go:530`). Each entry point uses its own handler value and path memo. `startDetail` becomes `find`, then `h.view(r)`, then `newDetail`.
  - `func (d *detail) lookup(ref objects.Ref) (*unstructured.Unstructured, *Candidate)`: the body of `open`, which returns nil instead of writing. `open(w, ref)` keeps its signature and writes `notFoundInScope` on nil, so its four callers (`details.go:263`, `:466`, `:520`, `:1079`) do not change.
  - `type detailMiss int` with `missNone`, `missNoView` and `missNotInScope`. Then `func (d *detail) routeDetailOf(group string, ref objects.Ref) (RouteDetail, detailMiss)`. It gates on `explore.IsDetailRoute(group, ref.Kind)` with the path's group, before `lookup`. The handler maps `missNoView` to `noDetailView` and `missNotInScope` to `notFoundInScope`.

- [ ] **Step 1: Characterize, before any extraction.** Add `characterize_test.go` (`package api`) and commit it on its own. It must pass at HEAD:
  - `TestCharFindingDetailBadCursor`: a malformed `affectedCursor` gives today's status and body, and the authoriser saw zero evidence questions.
  - `TestCharRouteDetailMisses`: a wrong group, an unsupported kind and an invisible route give `noDetailView`, `noDetailView` and `notFoundInScope` bodies.
  - `TestCharFindingDetailAuditSubject`: the audit note's subject after `/findings/{id}`.
  - `TestCharAffectedPageLinks`: on page 2 of affected objects, only that page's refs are linked (count linker calls through a test authoriser).
- [ ] **Step 2: Baseline.** `go test ./pkg/api/ -count=1 -json > .agents-tmp/api-before.json`.
- [ ] **Step 3: Refactor.** Each handler calls its builders. Query parsing, paging and status codes stay in the handler.
- [ ] **Step 4: Compare.** `go test ./pkg/api/ -race -count=1 -json > .agents-tmp/api-after.json`. Expected: the same set of passing test names (compare the `"Action":"pass"` lines by `Test`), and `git status pkg/api/testdata` clean.
- [ ] **Step 5: Commit**: `api: handlers call shared result builders`

### Task 6: `Authority` and its adapter

**Files:**
- Create: `pkg/api/library.go`
- Create: `pkg/api/export_test.go` (`package api`). It is the one test bridge for `api_test`. This task adds `NewAdapterForTest`, and Tasks 7 and 8 add more.
- Test: `pkg/api/adapter_sar_test.go` (new, `package api_test`)

**Interfaces:**
- Produces: `type Authority interface { MayGet(ctx context.Context, ref objects.Ref) (bool, error); MayList(ctx context.Context, gk objects.GroupKind, namespace string) (bool, error); MayReadAll(ctx context.Context) (bool, error) }`, with the doc comment of design §4.1.
- Produces: unexported `type authorityAdapter struct { a Authority; t *authref.Table; scan bool }`, as follows:
  - It implements `Authorizer`, `ErrAuthorizer`, `NamedAuthorizer`, `ListAuthorizer`, `FullReader` and `ListScanner`, per the table in design §4.1.
  - It resolves through `t.Lookup`, then `authref.Object` or `authref.List`. It never asks the `Authority` about a ref those rules deny, and it passes the normalised namespace.
  - It does not implement `BatchAuthorizer` or `Admitter`, and it never calls `SpendCheck` or `NoteAllow`.
- Produces: `func NewAdapterForTest(a Authority, served []kinds.Served, scan bool) Authorizer` in `export_test.go`.

- [ ] **Step 1: Write the failing tests** (criterion 2, question level)
  - `TestAdapterMatchesSAR`: for `scan` in {false, true}, use one recording fake checker. Build a `sar.Authorizer` with `NamedGetScan: scan`, and the adapter over an `Authority` that is backed by the same checker and records its calls.
    - Ask every question type over the design §4.2 cases, plus a ref that the list denies and a get allows. Both sides return the same `(bool, error)`.
    - The recorded calls must match. Invalid inputs make zero calls, and valid ones carry the exact normalised namespace.
    - Each run gets a fresh checker and a fresh SAR cache.
  - `TestAdapterErrorOnOneQuestion`: a checker that fails `list` of HTTPRoutes in one namespace. Both sides return an error for that question and answer the others.
- [ ] **Step 2: Run to verify they fail.** `go test ./pkg/api/ -run Adapter`. Expected: FAIL to compile.
- [ ] **Step 3: Implement** the interface and the adapter in `library.go`.
- [ ] **Step 4: Run** `go test ./pkg/api/ -run Adapter -race`. Expected: PASS.
- [ ] **Step 5: Commit**: `api: Authority and a request-free authoriser adapter (D-171)`

### Task 7: `Reader` and the four reads

**Files:**
- Modify: `pkg/api/library.go`
- Modify: `pkg/api/visible.go:89` (`newView` comment: the `Reader` is a caller; the view reads only the request's context, its authz state and its audit note, design §14)
- Modify: `pkg/api/explore_types.go:512` (`FilterDTO.Config` doc comment, exact text in design §4.3)
- Modify: `pkg/api/golden_test.go:48-120`, so the golden worlds come from constructors that return a publication and handler options. The existing golden tests call them unchanged.
- Modify: `pkg/api/export_test.go`: `type World struct { Name string; Pub *engine.Published; Opts []HandlerOption }` and `func GoldenWorlds(t *testing.T) []World`
- Test: `pkg/api/library_test.go` (new, `package api_test`; it also uses the secure rule worlds of `rule_test.go:191` and the Task 4 fixtures), `pkg/api/library_internal_test.go` (new, `package api`, criterion 8)

**Interfaces:**
- Consumes: Tasks 2, 3, 5 and 6.
- Produces: `Reader`, `NewReader(opts ...HandlerOption) *Reader`, `(*Reader).WithNamedGetScan() *Reader` (returns a copy and leaves `r` unchanged), `InstallSummary`, `Findings`, `FindingDetail` and `RouteDetail` with the exact signatures and doc comments of design §4.3, and `ErrNotSynced`, `ErrNotFound` and `ErrEncoding`.
- Produces: unexported `func (r *Reader) readRaw(ctx context.Context, op readOp, p *engine.Published, install string, key any, a Authority) ([]byte, error)`, which returns the `encodeResult` bytes before decoding. Also `func decodeResult[T any](b []byte) (T, error)`, which decodes with `UseNumber` and wraps failures as `ErrEncoding`. Each public read is `readRaw`, then `decodeResult`.

**Each read, in order:**
1. A nil `p`, or a model that is not synced, is `ErrNotSynced`.
2. `installByID(p, install)`. If it is nil, return `ErrNotFound`.
3. Mask the audit note in a context derived from `ctx`, so cancellation, deadline and caller values stay. Wrap it in a request value and call `withAuthzState`.
4. Copy the handler value with `paths.NewMemo(nil)`. Build `newView(r, adapter, true)`. The adapter's table is `authref.NewTable(p.Model.Served)`, and the adapter's `scan` is the `Reader`'s setting.
5. Call the Task 5 builder:
   - `InstallSummary` uses `installSummary`.
   - `Findings` follows design §5: `v.findingsIn(i, nil, false)`, then one `ix.Page` call with the default sort and limit `max(1, len(fs))`, then `findingRows`.
   - `FindingDetail` runs `findingHead`, links every affected ref, then runs `findingBody`. The result has one page with empty `Next` and `Prev`.
   - `RouteDetail` uses `routeDetailOf(route.Group, route)`.
6. A recorded authz error wins: return it wrapped and no result, even when the builder also missed. Otherwise a builder miss (finding absent, `missNoView`, `missNotInScope`) is `ErrNotFound`.
7. `encodeResult`. A failure is `ErrEncoding`.

- [ ] **Step 1: Write the failing tests**

```go
func TestReaderEquivalence(t *testing.T)             // criterion 1: GoldenWorlds + secure rule worlds x five authorities
func TestReaderEquivalenceSAR(t *testing.T)          // criterion 2: same table with sar.Authorizer serving HTTP, fresh checker and cache per run
func TestReaderPrefetchFixtures(t *testing.T)        // criterion 2 prefetch: both Task 4 fixtures; Reader and HTTP projections equal; overlong resource absent from Findings
func TestReaderThirdCallFails(t *testing.T)          // an Authority failing its third call: wrapped error and zero result from every read
func TestReaderIndependentPublications(t *testing.T) // criterion 4
func TestReaderRouteKindGate(t *testing.T)           // criterion 5: Gateway as route, unsupported kind, wrong group -> ErrNotFound and the HTTP 404 bodies
func TestReaderAffectedList(t *testing.T)            // criterion 6: > 50 visible plus hidden
func TestReaderShowsNoMore(t *testing.T)             // criterion 7, all three bullets
func TestReaderErrors(t *testing.T)                  // criterion 9 incl. two installs; absent install, finding and route -> ErrNotFound; authz error beats a miss
func TestReaderNamedGetScan(t *testing.T)            // get-only authority: hidden on the original Reader, shown on WithNamedGetScan(), original still hides after the copy is used; matches HTTP with sar NamedGetScan
func TestReaderOptions(t *testing.T)                 // WithCommands, install features, backend consumers, policy interpreters change Reader output as HTTP; an HTTP-only option does not
// library_internal_test.go
func TestReaderIsolation(t *testing.T)               // criterion 8: outer note, denial flag, check count, error unchanged; Authority sees ctx's deadline, cancellation and a caller value; many goroutines, -race
```

Before writing `TestReaderOptions`, find each option's exported name in `pkg/api` (the design lists commands, install features, backend consumers and policy interpreters).

- [ ] **Step 2: Run to verify they fail.** `go test ./pkg/api/ -run Reader`. Expected: FAIL to compile.
- [ ] **Step 3: Implement** per the order above.
- [ ] **Step 4: Run** `go test ./pkg/api/ -race -count=1`. Expected: PASS, goldens unchanged.
- [ ] **Step 5: Commit**: `api: Reader returns what the API shows one caller, without a request (D-171)`

### Task 8: round-trip suite

**Files:**
- Modify: `pkg/api/export_test.go`: `ReadRawForTest` (calls `readRaw`), `EncodeResultForTest` (`encodeResult`), and `DecodeResultForTest[T]` (`decodeResult[T]`)
- Test: `pkg/api/roundtrip_test.go` (new, `package api_test`)

**Interfaces:**
- Consumes: Task 7's `readRaw` and `decodeResult` through `export_test.go`.

- [ ] **Step 1: Write the tests** (criterion 3, three assertions plus the listed fixtures)

```go
func TestRoundTripReader(t *testing.T)         // assertion 1: ReadRawForTest bytes == EncodeResultForTest(decoded Reader result), every op and fixture of criterion 1
func TestRoundTripAgainstHTTP(t *testing.T)    // assertion 2: generic canonicalisation (UseNumber into any, sorted keys); HTTP side extracts envelope and joins pages
func TestRoundTripDirectBody(t *testing.T)     // assertion 3: route detail; finding detail with one affected page
func TestRoundTripEvidenceKinds(t *testing.T)  // 11 health kinds, 3 API kinds, unknown RawEvidence, custom type with own kind
func TestRoundTripExactKind(t *testing.T)      // kind + Kind collision -> *health.RawEvidence, same bytes as HTTP
func TestRoundTripReusedKind(t *testing.T)     // documented loss: *health.ProcessEvidence without the extra field; HTTP keeps it
func TestRoundTripBadKind(t *testing.T)        // kind number and kind null -> ErrEncoding, no result
func TestRoundTripHiddenRoute(t *testing.T)    // KGWUI-023: EndpointsEvidence.Routes empty; model evidence still holds the route
func TestRoundTripBigNumber(t *testing.T)      // FilterDTO.Config integer above 2^53 keeps its digits as json.Number
func TestRoundTripMutation(t *testing.T)       // mutate every reachable field; publication and a second read unchanged; concurrent, -race
func TestRoundTripEncodingError(t *testing.T)  // EncodeResultForTest on a func-valued field and DecodeResultForTest on a type with a failing UnmarshalJSON -> ErrEncoding
```

- [ ] **Step 2: Run** `go test ./pkg/api/ -run RoundTrip -race`. Expected: PASS. A failure here is a defect in Task 3 or Task 7. Fix it there, and do not weaken the test.
- [ ] **Step 3: Full suite.** `go test ./... -race` and `go vet ./...`. Expected: PASS.
- [ ] **Step 4: Commit and open PR 2**: `api: round-trip tests for Reader results (D-171)`

---

## After both PRs

1. Update `docs/phase-status.md`: the seams are done, and the release gate for `v0.11.0` is next.
2. Run the release gate (AGENTS §23):
   1. A Codex review of the diff since `v0.10.0`.
   2. A pre-release check.
   3. All CI green on the exact SHA.
   4. Owner approval of that SHA.
3. Tag `v0.11.0`.
4. Notify the downstream session only after the tag is out and CI is green.
