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
- No code in production files that exists only for tests, such as test hooks (owner, 2026-12-24). Tests use exported API, existing fields from inside the package, or test-only wrappers in `_test.go` files.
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
- Produces: `func (l *Logger) EmitSync(ctx context.Context, rec Record) error`; `var ErrLevelDisabled, ErrStopped error` with the texts of design §4.5; unexported `func (l *Logger) writeRecord(rec Record) error`; fields `syncMu sync.Mutex`, `syncStopped bool`. No test-only code in production files (owner, 2026-12-24). The tests are in `package audit` and use the existing `Logger.handler` field and the fields above.

- [ ] **Step 1: Write the failing tests** (criteria 11 and 12)

```go
func TestEmitSyncMatchesRun(t *testing.T)          // same stamped record: EmitSync line == Run line, byte for byte
func TestEmitSyncWithoutRun(t *testing.T)          // Run never started: line written, written counter +1
func TestEmitSyncStamps(t *testing.T)              // unstamped record, fixed clock, WithServer: time, generated ID, configured server; request ID from ctx when empty; caller's Request.ID, Time, ID, Server kept
func TestEmitSyncWhileDraining(t *testing.T)       // test slog.Handler wrapper holds an open Summarize record during Run's drain (fake clock): Emit drops (dropped +1, queue empty), EmitSync writes (written +1); then release, Run returns
func TestEmitSyncConcurrentWithEmit(t *testing.T)  // N goroutines each, Run running, queue sized for the async records: every line parses as JSON; every EmitSync returns nil and its unique ID appears exactly once (-race)
func TestEmitSyncAfterStop(t *testing.T)           // after Run returns: errors.Is(err, ErrStopped), sink untouched, dropped +1, written unchanged
func TestEmitSyncWriterError(t *testing.T)         // failing writer: its error returned, dropped +1, written unchanged
func TestEmitSyncLevelDisabled(t *testing.T)       // ErrLevelDisabled, nothing written, no counter change; nil *Logger too
func TestEmitSyncHoldsSyncMu(t *testing.T)         // criterion 12 step 2: while EmitSync is blocked in the sink, l.syncMu.TryLock() fails (if it succeeds, unlock and fail)
func TestEmitSyncBlockedShutdown(t *testing.T)     // criterion 12 steps 1-5: after stopped is set, Run does not return within 100ms; release; both finish; later EmitSync -> ErrStopped; disabled record -> ErrLevelDisabled
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./pkg/audit/ -run EmitSync -race`
Expected: FAIL to compile, `l.EmitSync undefined`.

- [ ] **Step 3: Implement**

`write` becomes `_ = l.writeRecord(rec)`. `writeRecord` holds today's body and returns the handler error. `EmitSync` order: level check (`ErrLevelDisabled`), request ID from ctx, `stamp`, take `syncMu`, check `syncStopped` (count a drop, return `ErrStopped`), `writeRecord`, release. `Run`'s `ctx.Done()` branch, after the drain loop finds the queue empty: take `syncMu`, set `syncStopped`, release, return. `Emit` never takes `syncMu`.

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
- Create: `pkg/auth/sar/kinds.go`, `pkg/auth/sar/kinds_test.go` (`package sar_test`). Move every user of `newSARKinds` from `pkg/app/app_test.go`: `TestSARKindsCoverModelRefs` (`:2033`), the catalog test at `:2158-2190`, `TestFullReadWithoutInputKinds` (`:2203`) and `TestSARKindsFullReadIncludesEndpointSlices` (`:2217`). Move them with the `upstreamCatalog` helper (`:2146`) and `listChecker` with its `Check` method (`:2192-2197`). Reuse the `fixedSnap` that `pkg/auth/sar/handler_test.go:53-56` already declares; do not copy `pkg/app`'s. A test that needs `pkg/app` internals stays and calls `sar.NewKinds`.
- Modify: `pkg/auth/sar/authorizer.go:188-259` (`authorize`, `listAttrs`, `CanList`) and `pkg/auth/sar/batch.go:66-76` (`ResolveLists`)
- Modify: `pkg/app/kinds_sar.go` (deleted), the `pkg/app/app.go` call site

**Interfaces:**
- Produces, in `internal/authref`. The rules take a resolved descriptor, so every `sar.Kinds` implementation keeps working: `sar` resolves through its own `Kinds.Lookup` and converts the `sar.Kind` at its boundary.
  - `type Resource struct { Group, Resource string; Namespaced bool }`
  - `func ObjectChecks(ref objects.Ref) bool`: the checks a list question cannot make (name ≤ 253 bytes).
  - There are three separate checks. Mapping belongs to `Lookup`. The rules below assume a mapped kind.
  - `func Population(r Resource, namespace string) (string, bool)`: the population namespace rule. A namespaced kind needs a namespace of 1 to 63 bytes, and a cluster-scoped kind gets `""`. It is used by `listAttrs`, and so by `authorize` and `ResolveLists` (`batch.go:66`).
  - `func Object(r Resource, ref objects.Ref) (string, bool)`: `ObjectChecks`, then `Population(r, ref.Namespace)`.
  - `func List(r Resource, namespace string) (string, bool)`: the ordinary list rule, used by `CanList`. A namespaced kind with a namespace over 63 bytes is false, and `""` stays a cluster-wide question. A cluster-scoped kind gets `""`.
  - `type Table struct{…}`; `func NewTable(served []kinds.Served) *Table`; `func (t *Table) Lookup(group, kind string) (Resource, bool)`: false for an unmapped kind. Core kinds win over a served duplicate (`pkg/app/kinds_sar.go:53-70`). Used by `sar.NewKinds` and by the adapter (Task 6).
  - `func (t *Table) FullRead(catalog kinds.Catalog) []Resource`: the served kinds the catalog does not drop, then the core kinds. Events and CRDs are mapped but not full-read (`pkg/app/kinds_sar.go:21-32`).
- Produces, in `pkg/auth/sar`: `func NewKinds(served []kinds.Served, catalog func() kinds.Catalog) Kinds`. A nil catalog acts as `kinds.Catalog{}`. `sar.Kind` and `sar.Kinds` are unchanged.

- [ ] **Step 1: Write the failing tests**
  - `authref_test.go`: an unmapped kind is false from `Lookup`. A table test of `Population`, `Object` and `List` covers a 254-byte name, a namespaced ref with `""` and with a 64-byte namespace, a cluster-scoped kind with and without a namespace, and a namespaced list with `""`.
  - In `pkg/auth/sar`, `TestEmptyNamespaceThreePaths` takes a namespaced kind with namespace `""`. `AuthorizeErr` and `ResolveLists` deny it without a SAR. `CanList` asks one cluster-wide list SAR.
  - `kinds_test.go`: the moved tests, plus `TestNewKindsNilCatalog` (`All` does not panic and keeps every kind). Add `TestNewKindsExactOrderAndKey`: an explicit ordered resource list and the literal key string that `All` returns today, with a served duplicate of a core kind. Capture both from `newSARKinds` at HEAD before the move.
- [ ] **Step 2: Run to verify they fail.** `go test ./internal/authref/ ./pkg/auth/sar/ -run 'Object|List|NewKinds'`. Expected: FAIL to compile.
- [ ] **Step 3: Implement.** Move the code. `authorize`, `listAttrs`, `CanList` and `ResolveLists` keep their answers. `authorize` calls `authref.Object`, `listAttrs` calls `authref.Population`, and `CanList` calls `authref.List`.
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
- Test: `pkg/api/prefetch_sar_test.go` (new, `package api_test`). The existing `pkg/api/prefetch_test.go` (`package api`) stays as it is.
- Test: `pkg/api/sarharness_test.go` (new, `package api_test`). `func newSARServer(t *testing.T, pub *engine.Published, opts []api.HandlerOption, c sar.Checker, scan bool) *httptest.Server` is the one production-SAR HTTP harness, which Task 7 reuses. It holds:
  - `sar.New` with `sar.NewKinds(pub.Model.Served, nil)`, `NamedGetScan: scan`, and the identity, clock and rate setup of `pkg/api/rule_test.go:848`;
  - `api.WithCommitClock` with the same fixed time (`rule_test.go:858`);
  - the identity-injecting server wrapper (`rule_test.go:861-864`).

**Interfaces:**
- Consumes: `authref.ObjectChecks` and `sar.NewKinds` (Task 2).
- Produces: two fixture constructors in `prefetch_sar_test.go`, `prefetchOverlongResource()` and `prefetchOverlongBasis()`, each returning `(*engine.Published, []api.HandlerOption)`. Task 7 reuses them.

- [ ] **Step 1: Write the failing test** (the HTTP half of criterion 2's prefetch case)

`TestPrefetchedAnswerRejectsOverlongName` has two subtests. Each uses a real `ClassOwn` finding produced by a check, not a constructed `health.Finding`, which defaults to `ClassDerived` (`pkg/health/finding.go:82-89`). Each must show the disagreement on its own before the fix:
1. The finding's resource has a 254-byte name, in a namespace the caller may list.
2. The finding has a readable resource and an ordinary, non-strict basis (`pkg/health/rollup.go:56-82`), and its one overlong basis ref is the only reason for exclusion.

Serve with `WithSecureMode()` and `sar.Authorizer`, so the view prefetches. Each subtest compares the projection with the same fixture served by a wrapper that hides `BatchAuthorizer`, so every check is direct. The projected `health.Report` (checks, findings, state and counts) is compared through `ProjectForTest(az api.Authorizer, r *http.Request, pub *engine.Published, install string) health.Report`. That is a new `export_test.go` helper, which builds `newView(r, az, true)` and returns `project` for the install. For subtest 1, the finding is also absent from `/findings`.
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
  - `func installTimes(v *view, p *engine.Published) (computed time.Time, confirmed *time.Time)`: the rule of `handlers.go:346-357`. Both the handler and the `Reader` call it once, before any install, as the handler does today, so a model with no installs still asks `projects` and `withholds`.
  - `func (h *handler) installSummary(v *view, i *engine.InstallModel, computed time.Time, confirmed *time.Time) InstallSummary`: the loop body of `handlers.go:358-364`.
  - `func findingRows(v *view, l linker, fs []health.Finding, items []int) []FindingRow`: the row loop of `findings.go:239-243`.
  - Finding detail splits in two, so the handler keeps its order: row, then cursor check, then linking of one page, then evidence.
    1. `func (h *handler) findingHead(v *view, p *engine.Published, i *engine.InstallModel, id string) (findingHead, bool)`. It runs `findFinding` and builds the row and `noteSubject`, as `findings.go:300-317` does. `type findingHead struct { v *view; p *engine.Published; i *engine.InstallModel; l linker; fs []health.Finding; k int; row FindingRow; refs []objects.Ref }`. It keeps the exact `fs` and `k` that `findFinding` returned, because a projected or named-only finding is not `i.Health.Findings[k]` (`findings.go:360-364`). `refs` is `affectedOf(…)` when the row is not restricted.
    2. `func (h *handler) findingBody(fh findingHead, affected []LinkedRef) FindingDetail`. It builds evidence, fix and next steps from `fh.fs[fh.k]`, and both `CollectedAt` fields from `fh.p.ConfirmedAt`, as `findings.go:325-334` does. `Affected.Total` is `len(fh.refs)`. `Next` and `Prev` stay empty.
    The handler runs `findingHead`, then `pageAffected` (a bad cursor fails here, as today), then links that page, then `findingBody`, and then sets `Affected.Next` and `Prev` from the page. The `Reader` links all the refs.
  - `func (h *handler) newDetail(v *view, p *engine.Published, i *engine.InstallModel, r *http.Request) *detail`. It is a handler method, because it builds `h.linker` and the detail keeps `h` for `d.h.routePaths` (`details.go:530`). Each entry point uses its own handler value and path memo. `startDetail` becomes `find`, then `h.view(r)`, then `newDetail`.
  - `func (d *detail) lookup(ref objects.Ref) (*unstructured.Unstructured, *Candidate)`: the body of `open`, which returns nil instead of writing. `open(w, ref)` keeps its signature and writes `notFoundInScope` on nil, so its four callers (`details.go:263`, `:466`, `:520`, `:1079`) do not change.
  - `type detailMiss int` with `missNone`, `missNoView` and `missNotInScope`. Then `func (d *detail) routeDetailOf(group string, ref objects.Ref) (RouteDetail, detailMiss)`. It gates on `explore.IsDetailRoute(group, ref.Kind)` with the path's group, before `lookup`. The handler maps `missNoView` to `noDetailView` and `missNotInScope` to `notFoundInScope`.

- [ ] **Step 1: Characterize, before any extraction.** Add `characterize_test.go` (`package api`) and commit it on its own. It must pass at HEAD:
  - `TestCharInstallsEmptyAuthzError`: a synced model with no installs and a failing `FullReader` gives today's status, body and question trace.
  - `TestCharFindingDetailBadCursor`: the fixture's fix is eligible (`pkg/diagnose/fix.go:55-78`) and names refs that nothing else asks about. With fresh request state, a successful request asks those named questions; this is the positive control. A malformed `affectedCursor` then gives today's exact status and body, and none of those questions.
  - `TestCharRouteDetailMisses`: a wrong group, an unsupported kind and an invisible route give the exact `noDetailView`, `noDetailView` and `notFoundInScope` bodies.
  - `TestCharFindingDetailAuditSubject`: the audit note's subject after `/findings/{id}`.
  - `TestCharAffectedPageLinks`: on page 2, only that page's affected objects are linked. It uses no test hook (owner, 2026-12-24). The test is built as follows:
    - Use the `affectedSource` pattern of `findings_test.go:323` with 51 stored, admitted policy objects of a served policy kind.
    - Use a recording `NamedAuthorizer` that allows population and named reads, without full read.
    - Policy links ask a named question (`admitWith`, `link.go`) that the earlier population pass does not cache (`seenNamed`, `visible.go`).
    - Page 2 must ask exactly one named question among those policies. The finding's own resource, evidence and fix must not name them.
  - `TestCharBodies`: one successful request per extracted handler (`/installs`, `/findings`, `/findings/{id}`, `/routes/…`), with fixed times and authorisation. Each raw body is pinned as a literal in the test.
- [ ] **Step 2: Baseline.** `go test ./pkg/api/ -count=1 -json > .agents-tmp/api-before.json`.
- [ ] **Step 3: Refactor.** Each handler calls its builders. Query parsing, paging and status codes stay in the handler.
- [ ] **Step 4: Compare.** `go test ./pkg/api/ -race -count=1 -json > .agents-tmp/api-after.json`. Expected: the same set of passing test names (compare the `"Action":"pass"` lines by `Test`), and `git status pkg/api/testdata` clean.
- [ ] **Step 5: Commit**: `api: handlers call shared result builders`

### Task 6: `Authority` and its adapter

**Files:**
- Create: `pkg/api/library.go`
- Modify: `pkg/api/export_test.go` (`package api`, exists with `WithPathMemoCap`, which stays). It is the one test bridge for `api_test`. This task adds `NewAdapterForTest`, and Tasks 7 and 8 add more.
- Test: `pkg/api/adapter_sar_test.go` (new, `package api_test`)

**Interfaces:**
- Produces: `type Authority interface { MayGet(ctx context.Context, ref objects.Ref) (bool, error); MayList(ctx context.Context, gk objects.GroupKind, namespace string) (bool, error); MayReadAll(ctx context.Context) (bool, error) }`, with the doc comment of design §4.1.
- Produces: unexported `type authorityAdapter struct { a Authority; t *authref.Table; scan bool }`, as follows:
  - It implements `Authorizer`, `ErrAuthorizer`, `NamedAuthorizer`, `ListAuthorizer`, `FullReader` and `ListScanner`, per the table in design §4.1.
  - It resolves through `t.Lookup`, then `authref.Object` or `authref.List`. It never asks the `Authority` about a ref those rules deny, and it passes the normalised namespace.
  - It does not implement `BatchAuthorizer` or `Admitter`, and it never calls `SpendCheck` or `NoteAllow`.
- Produces: `func NewAdapterForTest(a Authority, served []kinds.Served, scan bool) Authorizer` in `export_test.go`.

- [ ] **Step 1: Write the failing tests** (criterion 2, question level)
  - `TestAdapterMatchesSAR`: for `scan` in {false, true}, ask population, named and list questions over the design §4.2 cases, plus a ref that the list denies and a get allows. Use `sar.NewKinds(served, nil)` as the SAR mapping.
    - Each question case gets a fresh recording checker and a fresh `sar.Authorizer` (`NamedGetScan: scan`), with an empty cache. The adapter gets an `Authority` backed by its own fresh checker of the same rules.
    - Both sides return the same `(bool, error)`. Their recorded calls are equal. Invalid inputs make zero calls, and valid ones carry the exact normalised namespace.
  - `TestAdapterFullRead`: three cases, each with fresh state. In each, the adapter calls `MayReadAll` once and gives the same answer as `sar.Authorizer` over the same grants. SAR stops early on a deny or an error (`fullread.go:125-218`), so its recorded calls are checked per case:
    - Allow: exactly the cluster-wide list questions for `sar.NewKinds(served, nil).All()`.
    - Deny: only members of that set, with at least one denied.
    - Error: the injected failing question was asked, and its error is the one returned.
  - `TestAdapterErrorOnOneQuestion`: a checker that fails `list` of HTTPRoutes in one namespace. Both sides return an error for that question, with no fallback `get` asked, and answer the others.
- [ ] **Step 2: Run to verify they fail.** `go test ./pkg/api/ -run Adapter`. Expected: FAIL to compile.
- [ ] **Step 3: Implement** the interface and the adapter in `library.go`.
- [ ] **Step 4: Run** `go test ./pkg/api/ -run Adapter -race`. Expected: PASS.
- [ ] **Step 5: Commit**: `api: Authority and a request-free authoriser adapter (D-171)`

### Task 7: `Reader` and the four reads

**Files:**
- Modify: `pkg/api/library.go`
- Modify: `pkg/api/visible.go:89` (`newView` comment: the `Reader` is a caller; the view reads only the request's context, its authz state and its audit note, design §14)
- Modify: `pkg/api/explore_types.go:512` (`FilterDTO.Config` doc comment, exact text in design §4.3)
- Modify: `pkg/api/api_test.go:278-289` and `pkg/api/golden_test.go:48-120`. `newHarness` assembles the effective options: default packs, class-only behaviour, `WithInstallFeatures` and the fixture's options. That assembly moves into one helper. `newHarness` and the golden-world constructors both call it, so the two configurations cannot drift. The existing golden tests keep their setup and results.
- Modify: `pkg/api/export_test.go`: `type World struct { Name string; Pub *engine.Published; Opts []HandlerOption }`, `func GoldenWorlds(t *testing.T) []World`, and `func ReaderProjectForTest(r *Reader, ctx context.Context, pub *engine.Published, install string, a Authority) (health.Report, error)`, which builds the view exactly as a read does and returns `project` for the install
- Test: `pkg/api/library_test.go` (new, `package api_test`; it also uses the secure rule worlds of `rule_test.go:191` and the Task 4 fixtures), `pkg/api/library_internal_test.go` (new, `package api`, criterion 8)

**Interfaces:**
- Consumes: Tasks 2, 3, 5 and 6.
- Produces: `Reader`, `NewReader(opts ...HandlerOption) *Reader`, `(*Reader).WithNamedGetScan() *Reader` (returns a copy and leaves `r` unchanged), `InstallSummary`, `Findings`, `FindingDetail` and `RouteDetail` with the exact signatures and doc comments of design §4.3, and `ErrNotSynced`, `ErrNotFound` and `ErrEncoding`.
- Produces, unexported: one raw function per read, which returns the `encodeResult` bytes before decoding and wraps an encode failure as `ErrEncoding`:
  - `func (r *Reader) installSummaryRaw(ctx context.Context, p *engine.Published, install string, a Authority) ([]byte, error)`
  - `findingsRaw` and `findingDetailRaw` (which adds `findingID string`) follow the same pattern.
  - `routeDetailRaw` adds `route objects.Ref`.
  Also `func decodeResult[T any](b []byte) (T, error)`. It decodes with `UseNumber` into a fresh `T`. On failure it returns the zero `T` and an error wrapping `ErrEncoding`. Each public read is its raw function, then `decodeResult`.

**Each read, in order:**
1. A nil `p`, or a model that is not synced, is `ErrNotSynced`.
2. `installByID(p, install)`. If it is nil, return `ErrNotFound`.
3. Mask the audit note in a context derived from `ctx`, so cancellation, deadline and caller values stay. Wrap it in a request value and call `withAuthzState`.
4. Copy the handler value with `paths.NewMemo(nil)`. Build `newView(r, adapter, true)`. The adapter's table is `authref.NewTable(p.Model.Served)`, and the adapter's `scan` is the `Reader`'s setting.
5. Call the Task 5 builder:
   - `InstallSummary` calls `installTimes`, then `installSummary`.
   - `Findings` follows design §5: `v.findingsIn(i, nil, false)`, then one `ix.Page` call with the default sort and limit `max(1, len(fs))`, then `findingRows`.
   - `FindingDetail` runs `findingHead`, links every affected ref, then runs `findingBody`. The result has one page with empty `Next` and `Prev`.
   - `RouteDetail` uses `routeDetailOf(route.Group, route)`.
6. A recorded authz error wins: return it wrapped and no result, even when the builder also missed. Otherwise a builder miss (finding absent, `missNoView`, `missNotInScope`) is `ErrNotFound`.
7. `encodeResult`. A failure is `ErrEncoding`.

- [ ] **Step 1: Write the failing tests**

```go
func TestReaderEquivalence(t *testing.T)             // criterion 1: GoldenWorlds + secure rule worlds x five authorities
func TestReaderEquivalenceSAR(t *testing.T)          // criterion 2: same table for scan off and on; HTTP served by newSARServer (Task 4) with matching scan, Reader copy matching; fresh checker and cache per run
func TestReaderPrefetchFixtures(t *testing.T)        // criterion 2 prefetch: both Task 4 fixtures; ReaderProjectForTest == ProjectForTest over sar.Authorizer (whole health.Report); Reader InstallSummary and Findings == HTTP; overlong resource absent from Findings
func TestReaderThirdCallFails(t *testing.T)          // an Authority failing its third call: wrapped error and zero result from every read
func TestReaderIndependentPublications(t *testing.T) // criterion 4: A and B equal in every topology-key component (install ID, Snapshot.Source, computed generation, Model.Seq, delegation visibility; paths.go:116-123), non-nil computed views; one route opened in both has different paths
func TestReaderRouteKindGate(t *testing.T)           // criterion 5: Gateway as route, unsupported kind, wrong group -> ErrNotFound and the HTTP 404 bodies
func TestReaderAffectedList(t *testing.T)            // criterion 6: > 50 visible plus hidden
func TestReaderShowsNoMore(t *testing.T)             // criterion 7, all three bullets
func TestReaderErrors(t *testing.T)                  // criterion 9 incl. two installs; absent install, finding and route -> ErrNotFound; authz error beats a miss
func TestReaderNamedGetScan(t *testing.T)            // get-only authority: hidden on the original Reader, shown on WithNamedGetScan(), original still hides after the copy is used; matches HTTP with sar NamedGetScan
func TestReaderOptions(t *testing.T)                 // WithCommands, WithInstallCommands (precedence and fallback, handlers.go:158-165), WithInstallFeatures and WithBackendConsumers change Reader output as they change HTTP; a recording WithPolicyInterpreters factory is consulted and bodies equal HTTP; an HTTP-only option (WithRequestAudit) changes nothing
// library_internal_test.go
func TestReaderIsolation(t *testing.T)               // criterion 8: outer note, denial flag, check count, error unchanged; Authority sees ctx's deadline, cancellation and a caller value; many goroutines, -race
```

- [ ] **Step 2: Run to verify they fail.** `go test ./pkg/api/ -run Reader`. Expected: FAIL to compile.
- [ ] **Step 3: Implement** per the order above.
- [ ] **Step 4: Run** `go test ./pkg/api/ -race -count=1`. Expected: PASS, goldens unchanged.
- [ ] **Step 5: Commit**: `api: Reader returns what the API shows one caller, without a request (D-171)`

### Task 8: round-trip suite

**Files:**
- Modify: `pkg/api/export_test.go`. It exports `InstallSummaryRawForTest`, `FindingsRawForTest`, `FindingDetailRawForTest` and `RouteDetailRawForTest`, which are method expressions such as `var InstallSummaryRawForTest = (*Reader).installSummaryRaw`, so each test passes its own configured `*Reader`. It also exports `EncodeResultForTest` (`encodeResult`) and `func DecodeResultForTest[T any](b []byte) (T, error)` (`decodeResult[T]`).
- Test: `pkg/api/roundtrip_test.go` (new, `package api_test`)

**Interfaces:**
- Consumes: Task 7's raw functions and `decodeResult` through `export_test.go`.

- [ ] **Step 1: Write the tests** (criterion 3, three assertions plus the listed fixtures)

```go
func TestRoundTripReader(t *testing.T)         // assertion 1: *RawForTest bytes == EncodeResultForTest(decoded Reader result), every op and fixture of criterion 1
func TestRoundTripAgainstHTTP(t *testing.T)    // assertion 2: generic canonicalisation (UseNumber into any, sorted keys); HTTP side extracts envelope and joins pages
func TestRoundTripDirectBody(t *testing.T)     // assertion 3: route detail; finding detail with one affected page
func TestRoundTripEvidence(t *testing.T)       // one table drives assertions 1-3 per row: 11 health kinds, 3 API kinds, unknown RawEvidence, custom type with own kind, kind+Kind collision (-> *health.RawEvidence)
func TestRoundTripReusedKind(t *testing.T)     // documented loss: *health.ProcessEvidence without the extra field; HTTP keeps it
func TestRoundTripBadEvidence(t *testing.T)    // via FindingDetail: kind number, kind null, a recognised kind with a field of the wrong JSON type -> ErrEncoding, zero result; whole-evidence null -> today's result
func TestRoundTripHiddenRoute(t *testing.T)    // KGWUI-023: EndpointsEvidence.Routes empty; model evidence still holds the route
func TestRoundTripBigNumber(t *testing.T)      // FilterDTO.Config integer above 2^53 keeps its digits as json.Number
func TestRoundTripNilCollections(t *testing.T) // Go-value checks: an absent and a fully hidden omitempty collection are both nil
func TestRoundTripMutation(t *testing.T)       // mutate every reachable field; publication and a second read unchanged; concurrent, -race
func TestRoundTripEncodingError(t *testing.T)  // a FindingDetail read whose custom evidence MarshalJSON fails -> errors.Is(ErrEncoding), zero result; DecodeResultForTest on a type whose UnmarshalJSON fills a field then fails -> ErrEncoding, zero T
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
