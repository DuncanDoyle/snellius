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
func TestEmitSyncStamps(t *testing.T)              // request ID from ctx; caller's Time, ID, Server kept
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
- Create: `pkg/auth/sar/kinds.go`, `pkg/auth/sar/kinds_test.go` (tests moved from `pkg/app`)
- Modify: `pkg/auth/sar/authorizer.go:188-259` (`authorize`, `listAttrs`, `CanList` call authref)
- Modify: `pkg/app/kinds_sar.go` (reduced to a call of `sar.NewKinds`, or deleted), `pkg/app/app.go` call site

**Interfaces:**
- Produces, in `internal/authref`:
  - `type Resource struct { Group, Resource string; Namespaced bool }`
  - `type Table struct{…}`; `func NewTable(served []kinds.Served) *Table`: core kinds win over a served duplicate (`pkg/app/kinds_sar.go:53-70`).
  - `func (t *Table) Lookup(group, kind string) (Resource, bool)`
  - `func (t *Table) Object(ref objects.Ref) (Resource, string, bool)`: the normalised namespace; false for an unmapped kind, `ObjectChecks` failing, or a namespaced kind with an empty or over-63-byte namespace.
  - `func (t *Table) List(gk objects.GroupKind, namespace string) (Resource, string, bool)`: false for an unmapped kind or a namespaced kind with a namespace over 63 bytes. `""` stays cluster-wide.
  - `func ObjectChecks(ref objects.Ref) bool`: the checks a list question cannot make (name ≤ 253 bytes).
  - `func (t *Table) FullRead(catalog kinds.Catalog) []Resource`: the served kinds the catalog does not drop, then the core kinds. Events and CRDs are mapped but not full-read (`pkg/app/kinds_sar.go:21-32`).
- Produces, in `pkg/auth/sar`: `func NewKinds(served []kinds.Served, catalog func() kinds.Catalog) Kinds`. A nil catalog acts as `kinds.Catalog{}`. `sar.Kind` and `sar.Kinds` are unchanged.

- [ ] **Step 1: Write the failing tests**

`authref_test.go`: a table test of `Object` and `List` over the design §4.2 cases (unmapped kind, 254-byte name, namespaced ref with `""` and with a 64-byte namespace, cluster-scoped kind with and without a namespace, namespaced list with `""`). `kinds_test.go`: the moved `sarKinds` tests against `NewKinds`, plus `TestNewKindsNilCatalog` (`All` does not panic and keeps every kind).

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/authref/ ./pkg/auth/sar/ -run 'Table|NewKinds'`
Expected: FAIL to compile.

- [ ] **Step 3: Implement.** Move the code; keep the existing order and key of `All`. `authorize`, `listAttrs` and `CanList` keep their answers and now ask authref.

- [ ] **Step 4: Run**

Run: `go test ./internal/authref/ ./pkg/auth/sar/ ./pkg/app/ ./pkg/api/ -race`
Expected: PASS, with no existing test changed apart from the moved `sarKinds` tests.

- [ ] **Step 5: Commit**: `auth: reference checks in internal/authref; sar.NewKinds (D-171)`

### Task 3: exact `kind` in `health.DecodeEvidence`

**Files:**
- Modify: `pkg/health/evidence.go:305-350`
- Test: `pkg/health/evidence_test.go`

**Interfaces:**
- Produces: `DecodeEvidence` keeps its signature. A `"kind"` value that is not a JSON string returns an error that Task 7 wraps as `ErrEncoding`.

- [ ] **Step 1: Write the failing tests**

```go
func TestDecodeEvidenceExactKind(t *testing.T)   // {"kind":"example.test/diagnostic","Kind":"process",...} -> *RawEvidence, same bytes
func TestDecodeEvidenceBadKind(t *testing.T)     // {"kind":1,...} and {"kind":null,...} -> error, nil evidence
func TestDecodeEvidenceNoKind(t *testing.T)      // {"diagnostic":"x"} -> today's result (*RawEvidence, same bytes)
func TestDecodeEvidenceNull(t *testing.T)        // "null" and empty input -> nil, nil (unchanged)
```

- [ ] **Step 2: Run to verify `ExactKind` and `BadKind` fail**

Run: `go test ./pkg/health/ -run DecodeEvidence`
Expected: `ExactKind` gets `*ProcessEvidence`; `BadKind` gets no error for `null`.

- [ ] **Step 3: Implement.** Decode the top level into `map[string]json.RawMessage`. Read the `"kind"` key exactly. If present, its raw value must start with `"`, so `null` fails as well. Then `json.Unmarshal` it into a string. A missing key gives kind `""`, as today.

- [ ] **Step 4: Run** `go test ./pkg/health/ ./pkg/api/ -race`. Expected: PASS.

- [ ] **Step 5: Commit**: `health: evidence dispatch reads the exact kind member (D-171)`

### Task 4: object checks before a prefetched population answer

**Files:**
- Modify: `pkg/api/visible.go:206-211` (`(*view).member`)
- Test: `pkg/api/prefetch_test.go` (new, `package api_test`, production `sar.Authorizer` as in `pkg/api/rule_test.go:848`)

**Interfaces:**
- Consumes: `authref.ObjectChecks` (Task 2).

- [ ] **Step 1: Write the failing test** (the HTTP half of criterion 2's prefetch case)

`TestPrefetchedAnswerRejectsOverlongName`: a projected finding whose resource has a 254-byte name, in a namespace the caller may list. Serve with `WithSecureMode()` and `sar.Authorizer`, so the view prefetches. Assert the finding is absent from `/findings`. Then a second fixture puts the overlong ref in a finding's basis, and the projected report matches a direct check.

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./pkg/api/ -run PrefetchedAnswer`
Expected: FAIL, the finding is present.

- [ ] **Step 3: Implement.** In `member`, a ref that fails `authref.ObjectChecks` is denied before the prefetched table is read.

- [ ] **Step 4: Run** `go test ./pkg/api/ -race`. Expected: PASS, all goldens unchanged.

- [ ] **Step 5: Commit**: `api: a prefetched list answer no longer admits an overlong object name (D-171)`

### Task 5: shared builders (refactor, no behaviour change)

**Files:**
- Modify: `pkg/api/handlers.go:168-173` (`writeJSON`), `:340-366` (`installs`)
- Modify: `pkg/api/findings.go:209-243` (`findings`), `:283` (`findingDetail`), `:378` (`affectedOf` unchanged)
- Modify: `pkg/api/details.go:122` (`startDetail`), `:139` (`open`), `:509` (`routeDetail`)

**Interfaces:**
- Produces (all unexported, design §5):
  - `func encodeResult(v any) ([]byte, error)`: `json.NewEncoder(&buf).Encode(v)`, the only encode call. `writeJSON` uses it.
  - `func (h *handler) installSummary(v *view, p *engine.Published, i *engine.InstallModel) InstallSummary`, with the `ComputedAt` rule of `handlers.go:349-357`.
  - `func findingRows(v *view, l *linker, fs []…, items […]) []FindingRow`: the row loop of `findings.go:239-243`. Copy the exact parameter types from the loop.
  - `func (h *handler) findingDetailOf(v *view, p *engine.Published, i *engine.InstallModel, id string) (FindingDetail, []LinkedRef, bool)`: the detail without paging, and the full sorted affected list.
  - `func newDetail(v *view, p *engine.Published, i *engine.InstallModel) *detail`; `(*detail).open(ref) bool` returns `ok` and the handler writes the 404.
  - `func (d *detail) routeDetailOf(ref objects.Ref) (RouteDetail, bool)`, with the `explore.IsDetailRoute(ref.Group, ref.Kind)` gate before `open`.

If a type above differs from the code at HEAD, keep the code's type and record it in the task report.

- [ ] **Step 1: Run the baseline.** Run `go test ./pkg/api/ -count=1`. Expected: PASS. Record the count of tests.
- [ ] **Step 2: Refactor.** Each handler calls its builder. Only view construction, query parsing, paging and status codes stay in the handler.
- [ ] **Step 3: Run** `go test ./pkg/api/ -race -count=1`. Expected: PASS with the same count, and no golden file changed (`git status pkg/api/testdata` clean).
- [ ] **Step 4: Commit**: `api: handlers call shared result builders`

### Task 6: `Authority` and its adapter

**Files:**
- Create: `pkg/api/library.go` (this task adds the interface and the adapter)
- Test: `pkg/api/adapter_sar_test.go` (new, `package api_test`)
- Modify: `pkg/api/export_test.go` (create if absent) to expose the adapter to `api_test` for this test only

**Interfaces:**
- Produces: `type Authority interface { MayGet(ctx, objects.Ref) (bool, error); MayList(ctx, objects.GroupKind, string) (bool, error); MayReadAll(ctx) (bool, error) }`, with the doc comment of design §4.1.
- Produces: unexported `type authorityAdapter struct { a Authority; t *authref.Table; scan bool }`. It implements `Authorizer`, `ErrAuthorizer`, `NamedAuthorizer`, `ListAuthorizer`, `FullReader` and `ListScanner`, per the table in design §4.1. It does not implement `BatchAuthorizer` or `Admitter`. It never calls `SpendCheck` or `NoteAllow`. It reads the context from the request it is given.

- [ ] **Step 1: Write the failing test** (criterion 2, question level)

`TestAdapterMatchesSAR`: for `scan` in {false, true}, build one fake checker, a `sar.Authorizer` with `NamedGetScan: scan`, and the adapter over an `Authority` backed by the same checker. Ask every question type over the design §4.2 cases, plus a ref that the list denies and a get allows. Both sides return the same `(bool, error)`. Each run gets a fresh checker and SAR cache. `TestAdapterErrorOnOneQuestion`: a checker that fails `list` of HTTPRoutes in one namespace. Both sides return an error for that question only. `TestAdapterThirdCallFails`: an `Authority` that fails its third call; no partial result reaches the caller.

- [ ] **Step 2: Run to verify it fails.** `go test ./pkg/api/ -run Adapter`. Expected: FAIL to compile.
- [ ] **Step 3: Implement** the interface and the adapter in `library.go`.
- [ ] **Step 4: Run** `go test ./pkg/api/ -run Adapter -race`. Expected: PASS.
- [ ] **Step 5: Commit**: `api: Authority and a request-free authoriser adapter (D-171)`

### Task 7: `Reader` and the four reads

**Files:**
- Modify: `pkg/api/library.go`
- Modify: `pkg/api/explore_types.go:512` (`FilterDTO.Config` doc comment, exact text in design §4.3)
- Test: `pkg/api/library_test.go` (new, `package api_test`), `pkg/api/library_internal_test.go` (new, `package api`, criterion 8 only)

**Interfaces:**
- Consumes: Tasks 2, 3, 5 and 6.
- Produces: `Reader`, `NewReader(opts ...HandlerOption) *Reader`, `(*Reader).WithNamedGetScan() *Reader` (returns a copy), `InstallSummary`, `Findings`, `FindingDetail` and `RouteDetail` with the exact signatures and doc comments of design §4.3, and `ErrNotSynced`, `ErrNotFound`, `ErrEncoding`.

Each read does the following:
1. Return `ErrNotSynced` for a nil or unsynced publication.
2. Mask the audit note in a context derived from `ctx`.
3. Wrap the context in a request value and call `withAuthzState`.
4. Copy the handler value with `paths.NewMemo(nil)`.
5. Build `newView(r, adapter, true)`. The adapter's table is `authref.NewTable(p.Model.Served)`.
6. Call the Task 5 builder.
7. Return the recorded authz error, wrapped, if there is one.
8. Run `encodeResult`, then decode into a fresh value with `UseNumber`. Wrap any failure as `ErrEncoding`.

For `Findings`, follow design §5: call `v.findingsIn(i, nil, false)`, then make one `ix.Page` call with the default sort and limit `max(1, len(fs))`. For `FindingDetail`, link the whole affected list into one page with empty `Next` and `Prev`.

- [ ] **Step 1: Write the failing tests**

```go
func TestReaderEquivalence(t *testing.T)            // criterion 1: golden + secure rule worlds x five authorities; also with sar.Authorizer serving HTTP (criterion 2)
func TestReaderIndependentPublications(t *testing.T) // criterion 4
func TestReaderRouteKindGate(t *testing.T)           // criterion 5: Gateway as route, unsupported kind, wrong group -> ErrNotFound and HTTP 404
func TestReaderAffectedList(t *testing.T)            // criterion 6: > 50 visible plus hidden
func TestReaderShowsNoMore(t *testing.T)             // criterion 7, all three bullets
func TestReaderErrors(t *testing.T)                  // criterion 9, including the two-install case
func TestReaderNamedGetScan(t *testing.T)            // get-only authority: hidden without the scan, shown with WithNamedGetScan, as HTTP with sar NamedGetScan
func TestReaderPrefetchOverlongName(t *testing.T)    // criterion 2 prefetch case: 254-byte name absent from Findings, as from /findings (Task 4)
// library_internal_test.go
func TestReaderIsolation(t *testing.T)               // criterion 8: outer note, denial flag, check count, error unchanged; many goroutines, -race
```

- [ ] **Step 2: Run to verify they fail.** `go test ./pkg/api/ -run Reader`. Expected: FAIL to compile.
- [ ] **Step 3: Implement** per the order above.
- [ ] **Step 4: Run** `go test ./pkg/api/ -race -count=1`. Expected: PASS, goldens unchanged.
- [ ] **Step 5: Commit**: `api: Reader returns what the API shows one caller, without a request (D-171)`

### Task 8: round-trip suite

**Files:**
- Test: `pkg/api/roundtrip_test.go` (new, `package api_test`)

**Interfaces:**
- Consumes: Task 7 and `api.EncodeResultForTest` (an `export_test.go` alias of `encodeResult`).

- [ ] **Step 1: Write the tests** (criterion 3, three assertions plus the listed fixtures)

```go
func TestRoundTripReader(t *testing.T)       // assertion 1, every Reader result over criterion 1's fixtures
func TestRoundTripAgainstHTTP(t *testing.T)  // assertion 2: generic canonicalisation (UseNumber into any, sorted keys); HTTP side extracts envelope and joins pages
func TestRoundTripDirectBody(t *testing.T)   // assertion 3: route detail; finding detail with one affected page
func TestRoundTripEvidenceKinds(t *testing.T) // 11 health kinds, 3 API kinds, unknown RawEvidence, custom type with own kind
func TestRoundTripExactKind(t *testing.T)    // kind + Kind collision -> *health.RawEvidence, same bytes as HTTP
func TestRoundTripReusedKind(t *testing.T)   // documented loss: *health.ProcessEvidence without the extra field; HTTP keeps it
func TestRoundTripBadKind(t *testing.T)      // kind number and kind null -> ErrEncoding, no result
func TestRoundTripHiddenRoute(t *testing.T)  // KGWUI-023: EndpointsEvidence.Routes empty; model evidence still holds the route
func TestRoundTripBigNumber(t *testing.T)    // FilterDTO.Config integer above 2^53 keeps its digits as json.Number
func TestRoundTripMutation(t *testing.T)     // mutate every reachable field; publication and a second read unchanged; concurrent, -race
func TestRoundTripEncodingError(t *testing.T) // a test result type that fails to encode or decode -> ErrEncoding
```

- [ ] **Step 2: Run** `go test ./pkg/api/ -run RoundTrip -race`. Expected: PASS. A failure here is a defect in Tasks 3 or 7: fix it there and do not weaken the test.
- [ ] **Step 3: Full suite.** Run `go test ./... -race` and `go vet ./...`. Expected: PASS.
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
