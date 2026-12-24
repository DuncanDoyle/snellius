Reviewer: codex (gpt-6.3-astra)
Scope: implementation plan round 3 (ab42d6f)
Cross-model: yes

## Round 2 findings

All plan references below are to `docs/phases/api-seams/implementation-plan.md`.

| # | Status | File:line | Assessment |
|---|---|---|---|
| 1 | Partly | `implementation-plan.md:90,109–112` | All four tests and `upstreamCatalog` are inventoried. The moved full-read test still needs the app-local `listChecker`. |
| 2 | Resolved | `implementation-plan.md:142,196,225,276` | The external SAR tests have their own file. The existing internal test bridge and `WithPathMemoCap` are preserved. |
| 3 | Resolved | `implementation-plan.md:175–177` | The head retains the exact findings slice, index, publication, install and linker. The handler assigns cursors after constructing the body. |
| 4 | Resolved | `implementation-plan.md:97–111` | Mapping, population and ordinary list validation are separated. `TestEmptyNamespaceThreePaths` covers the distinction. |
| 5 | Partly | `implementation-plan.md:183–186` | The linker hook fixes the memoization problem. The malformed-cursor fixture still lacks a positive control establishing that its body-only questions actually occur. |
| 6 | Partly | `implementation-plan.md:146,154,255` | Both fixtures have usable constructors and public observation points. The comparison still omits parts of the projected report. |
| 7 | Partly | `implementation-plan.md:208–212` | Fresh per-question state and list-error handling are specified. The full-read checker expectation still overlooks early termination. |
| 8 | Resolved | `implementation-plan.md:231–235,248,295` | Encoding failure goes through a real read. Decoding exercises the production helper after partial population and requires a zero result. |
| 9 | Resolved | `implementation-plan.md:263` | The interpreter factory is observed directly. Install-specific command precedence and fallback are included. |
| 10 | Resolved | `implementation-plan.md:253–254` | The entire production equivalence table runs with both scan settings and fresh state. |
| 11 | Resolved | `implementation-plan.md:257` | The fixture requires matching topology components, computed views and different observable paths on a common route. |
| 12 | Resolved | `implementation-plan.md:288–295` | The evidence table drives all three comparisons. Whole-evidence null, malformed recognized evidence and nil collections have explicit assertions. |
| 13 | Resolved | `implementation-plan.md:142,208,254` | Production equivalence uses `sar.NewKinds` with the publication's served kinds. |
| 14 | Partly | `implementation-plan.md:173,231–235,276` | The row signature is complete. The raw test bridge specifies method values without identifying the receiver to which they are bound. |
| 15 | Resolved | `implementation-plan.md:54` | Every synchronous call must succeed and every unique synchronous ID must appear exactly once. |

**10 resolved, 5 partly resolved, 0 unresolved.**

## Round 3 findings

### P1

**1. P1 · Architecture — `implementation-plan.md:90,109–112` — Task 2 still leaves a moved test uncompilable.**

`TestFullReadWithoutInputKinds` constructs `listChecker` at `pkg/app/app_test.go:2206`. Its type and `Check` method are declared at `pkg/app/app_test.go:2192–2197`. The plan moves the test and `upstreamCatalog`, but omits this helper.

`package sar_test` cannot access the unexported app helper. There is no existing `listChecker` in that package.

The other moved test, `TestSARKindsCoverModelRefs`, uses `fixedSnap` at `pkg/app/app_test.go:2017`. Fortunately, `pkg/auth/sar/handler_test.go:53–56` already supplies that type in `sar_test`.

Move `listChecker` and its method with the full-read test. Reuse the existing SAR `fixedSnap` to avoid a duplicate declaration.

### P2

**2. P2 · Correctness — `implementation-plan.md:172,188` — Extracting `installSummary` can change authorization behavior for an empty publication.**

The current handler evaluates `v.projects()` and potentially `v.withholds()` **before** entering the install loop (`pkg/api/handlers.go:349–357`). Those calls can perform full-read and input authorization checks (`pkg/api/visible.go:214–221,324–348`).

The proposed builder takes an individual install and owns the `ComputedAt` rule. Moving that evaluation entirely into the builder means a synced publication with zero installs performs no such checks.

An authorization error that currently produces HTTP 503 can consequently become HTTP 200 with `[]`. The commit wrapper converts a recorded error to 503 at `pkg/api/commit.go:180–183`.

Preserve the handler's pre-loop evaluation, including the empty-install case. Add `TestCharInstallsEmptyAuthzError` before extraction, using a synced empty model and a failing `FullReader`. Assert the existing status, body and permission trace.

**3. P2 · Correctness — `implementation-plan.md:142,154,254` — The production SAR HTTP harness needs a matching commit clock and identity injection.**

The plan references the identity, clock and rate setup at `pkg/api/rule_test.go:848`. That line configures the SAR authorizer. Two additional pieces of the existing harness are essential:

- `api.WithCommitClock` at `pkg/api/rule_test.go:858` uses the same fixed time as the SAR clock.
- The server wrapper at `pkg/api/rule_test.go:861–864` populates the context consumed by `ruleIdentity` (`pkg/api/rule_test.go:773–776`).

Without the first, the commit wrapper defaults to `time.Now` (`pkg/api/commit.go:87–90`) and can reject every allowed decision as expired (`pkg/api/commit.go:199–207`). The rule clock is fixed at November 15, 2026 (`pkg/api/rule_test.go:88`). Without the second, SAR returns `ErrNoIdentity`.

Task 4 can therefore fail with an unrelated 503 before exercising the prefetched-name defect.

Define a shared production HTTP harness in Task 4 that includes the matching commit clock and a nonempty identity. Reuse it in Task 7, with the production mapping and selectable scan setting.

**4. P2 · Correctness — `implementation-plan.md:150–156,255` — The basis fixture can bypass the validation path, and the projected-report comparison remains incomplete.**

The prefetch implementation selects findings by their actual classification:

- `pkg/api/visible.go:715–739` prefetches basis refs only for `ClassOwn` findings with a resource and eligible basis.
- `pkg/health/finding.go:82–89,363–364` makes the classification private. A constructed `health.Finding` defaults to `ClassDerived`.
- `pkg/health/rollup.go:56–82` distinguishes ordinary basis checks, strict basis checks and collection findings.

In particular, a strict basis can use a separate named check that already denies an overlong name. A derived fixture can disappear independently of the change to `member`. Either setup can make a passing comparison uninformative.

There is also a remaining observation gap. `InstallSummary` exposes state, counts and a capped group count (`pkg/api/handlers.go:358–364`). `FindingRow` omits the report's check results and parts of its findings (`pkg/api/diag_types.go:13–26`). `health.Project` constructs separate projected `Checks` at `pkg/health/rollup.go:107–116`.

Design criterion 2 requires both projected reports to agree (`design.md:286`). The proposed comparisons establish only part of that equality.

Require a real `ClassOwn` finding with a readable resource and an ordinary, non-strict basis whose overlong ref is the sole reason for exclusion. Require both subtests to demonstrate the pre-fix disagreement independently. Extend the test bridge with a projection observation using the same view construction as the Reader, and compare the projected report through a common representation. Retain the public-result assertions.

**5. P2 · Correctness — `implementation-plan.md:209–212` — `TestAdapterFullRead` still specifies an invalid checker-call expectation for negative cases.**

The plan says SAR's checker saw list questions for the resources of `All()` and nothing else.

Production `FullRead` evaluates permissions concurrently and stops scheduling work after a denial or error (`pkg/auth/sar/fullread.go:125–131,162–218`). Consequently, a correct negative result need not have checked every resource. The subset can vary with scheduling.

The full-read comparison should distinguish three cases:

- **Allow** — exactly the complete resource set, cluster-wide.
- **Deny** — only members of that set, with at least one denying witness.
- **Error** — the injected failing question was reached, with no unrelated failure masking it.

Verify one `MayReadAll` call on the adapter for each case. Use fresh state for each full-read case as well.

**6. P2 · Architecture — `implementation-plan.md:224–226,253` — The golden-world extraction omits the helper that owns the effective handler options.**

The golden cases call `startWith` (`pkg/api/golden_test.go:72–77`), which returns an engine, server and update function (`pkg/api/api_test.go:330–339`).

The effective options are assembled inside `newHarness` at `pkg/api/api_test.go:278–289`. That includes default pack settings, class-only behavior, `WithInstallFeatures` and the fixture-specific options. The resulting harness does not expose that option slice.

Task 7 lists changes to `golden_test.go` and `export_test.go`, but gives no extraction step for the actual option assembly in `api_test.go`. Returning only `setup.opts` silently loses defaults. Reconstructing those defaults independently creates two fixture configurations that can drift.

Include `pkg/api/api_test.go` in Task 7. Extract the effective options into a helper used by both the existing HTTP harness and the golden-world constructors, or retain them on the harness. Preserve the existing golden cases' authorization and setup behavior.

### P3

**7. P3 · Correctness — `implementation-plan.md:183–186` — The malformed-cursor characterization can pass without detecting premature body construction.**

The literal question trace is an improvement. Its value depends on demonstrating that a successful request actually asks the selected body-only questions.

`findingRow` already checks `f.Evidence` at `pkg/api/findings.go:191`. `wireFix` only checks names when `diagnose.Fix` returns a suggestion (`pkg/api/findings.go:369–373`), and that function has fairly specific eligibility conditions (`pkg/diagnose/fix.go:55–78`).

An ineligible fix or a previously memoized evidence ref can leave the trace unchanged even when the body is constructed before cursor validation.

Add a successful request over the same fixture, with fresh request state, and assert that it asks the designated additional questions. Then assert their absence on the malformed request.

For `TestCharAffectedPageLinks`, use affected refs disjoint from any evidence and fix targets, or filter the hook's observations to the affected fixture set. Both evidence and fixes also call `linked` (`pkg/api/diagnostics.go:184,226,235`, `pkg/api/findings.go:373`).

**8. P3 · Architecture — `implementation-plan.md:231–235,276,285` — The raw test bridge should use method expressions or typed wrappers.**

A Go method value binds a particular receiver. Task 8 needs to invoke the raw operation against the Reader configured for each world, option set and scan setting.

The proposed exported package-level method values do not identify a receiver. Binding them to a default Reader would allow the raw comparison to exercise a different configuration from the public read.

Specify method expressions, for example:

```go
var InstallSummaryRawForTest = (*Reader).installSummaryRaw
var FindingsRawForTest = (*Reader).findingsRaw
var FindingDetailRawForTest = (*Reader).findingDetailRaw
var RouteDetailRawForTest = (*Reader).routeDetailRaw
```

Each external test can then pass its actual `*api.Reader`. Typed test-only wrappers would also work.

**9. P3 · Correctness — `implementation-plan.md:187–189` — Task 5's baseline comparison cannot establish unchanged HTTP output by itself.**

The same set of passing test names establishes that the same assertions succeeded. It does not record response bodies, permission traces or audit subjects for cases whose existing assertions cover only part of the output.

There is a second limitation. The existing golden machinery normalizes selected values (`pkg/api/golden_test.go:341–373`). Unchanged golden files therefore do not establish equality of every original response byte.

Task 8's HTTP comparisons are valuable, but both entry points will already share the extracted builders. A regression introduced into a shared builder can satisfy those comparisons.

Keep the test-name comparison and unchanged-golden check. Add pre-extraction characterization for the empty-install case in finding 2 and the positive control in finding 7. Pin representative successful raw HTTP bodies for each extracted handler, with deterministic fixture times and authorization.

**10. P3 · Correctness — `implementation-plan.md:50–58,68` — Audit stamping and counter assertions leave several incorrect implementations undetected.**

`TestEmitSyncStamps` specifies preservation of supplied time, ID and server, plus request ID propagation. It does not explicitly require generation of missing time, ID and server.

Those duties are divided between `stamp` and `write` in the current implementation (`pkg/audit/audit.go:155–164,266–277`). The byte-equivalence test uses an already stamped record. An implementation that skips `stamp` for synchronous records can consequently pass several proposed tests.

Add assertions for an initially unstamped record using a fixed clock and configured server. Require a generated ID, the configured server and the expected timestamp. Also require no increase in the written counter on sink failure or rejection after stop.

## Acceptance-criteria coverage

Every numbered criterion has a task and at least one named test. The remaining gaps concern whether those tests exercise the required behavior and whether their fixtures can be implemented as specified.

| Design §9 | Task | Named test coverage | Remaining findings |
|---|---|---|---|
| 1. Equivalence | 7 | `TestReaderEquivalence` | 6 |
| 2. Production SAR comparison | 2, 4, 6, 7 | `TestEmptyNamespaceThreePaths`, `TestAdapterMatchesSAR`, `TestAdapterFullRead`, `TestAdapterErrorOnOneQuestion`, `TestPrefetchedAnswerRejectsOverlongName`, `TestReaderEquivalenceSAR`, `TestReaderPrefetchFixtures`, `TestReaderThirdCallFails`, `TestReaderNamedGetScan` | 3, 4, 5 |
| 3. Round trip | 3, 8 | `TestDecodeEvidence*`, `TestRoundTrip*` | 8 |
| 4. Independent publications | 7 | `TestReaderIndependentPublications` | Covered |
| 5. Route-kind gate | 5, 7 | `TestCharRouteDetailMisses`, `TestReaderRouteKindGate` | Covered |
| 6. Affected list | 5, 7 | `TestCharAffectedPageLinks`, `TestReaderAffectedList` | 7 |
| 7. Negative visibility | 7, 8 | `TestReaderShowsNoMore`, `TestRoundTripHiddenRoute`, `TestRoundTripNilCollections` | Covered |
| 8. Isolation | 7 | `TestReaderIsolation` | Covered |
| 9. Errors | 7, 8 | `TestReaderErrors`, `TestReaderThirdCallFails`, `TestRoundTripEncodingError`, `TestRoundTripBadEvidence` | Covered |
| 10. Full-read set | 2 | `TestNewKindsNilCatalog`, `TestNewKindsExactOrderAndKey`, moved catalog and coverage tests | 1 |
| 11. Audit | 1 | `TestEmitSyncMatchesRun`, `TestEmitSyncWithoutRun`, `TestEmitSyncStamps`, `TestEmitSyncWhileDraining`, `TestEmitSyncConcurrentWithEmit`, `TestEmitSyncAfterStop`, `TestEmitSyncWriterError`, `TestEmitSyncLevelDisabled` | 10 |
| 12. Blocked shutdown | 1 | `TestEmitSyncBlockedShutdown` | Covered |
| Existing handler tests and goldens | 4, 5, 7, 8 | Existing suite, `TestChar*` | 2, 6, 7, 9 |

The design requirements outside §9 are assigned to the appropriate tasks. D-171's authority boundary, secure-mode projection, per-operation error scope, per-call memo and JSON ownership model are represented. D-172's synchronous write lifecycle, sentinel precedence and separation from `Emit` are represented.

The production package dependency direction is feasible. `internal/authref` is shared without importing `sar` into `api`. The external SAR fixtures and internal `export_test.go` bridge avoid the import cycle. Tasks 2–8 are ordered consistently with their production dependencies.

## Task 5 verdict

**Task 5 is not fully verifiable as written.**

The revised builder signatures are substantially more complete. The finding head now preserves the selected findings and publication, the route builder retains both miss reasons, and the handler owns affected pagination. The separate characterization commit is the right sequence.

Three issues remain:

1. Moving the summary computation risks changing the empty-install authorization outcome.
2. The malformed-cursor trace lacks a demonstrated positive control.
3. Comparing passing test names and normalized goldens leaves successful response changes outside the existing assertions undetected.

Address findings 2, 7 and 9 before treating Task 5 as a behavior-preserving refactor.

## Recommendation

**Revise before implementation.** One P1, five P2 and four P3 findings remain. The P1 is a small test-helper dependency. The most consequential correctness issue is preserving the current authorization behavior when `/installs` has no entries.

No tests were run. No files were edited.
## Triage

Round 2 findings marked "partly" are closed by the round 3 findings that name them (1 → 1; 5 → 7; 6 → 4; 7 → 5; 14 → 8).

| # | P | Dimension | Verdict | Where fixed |
|---|---|---|---|---|
| 1 | P1 | architecture | accept: `listChecker` moves; `sar_test` `fixedSnap` reused | Task 2 Files |
| 2 | P2 | correctness | accept: `installTimes` stays before the install loop in both paths | Task 5, Task 7, `TestCharInstallsEmptyAuthzError` |
| 3 | P2 | correctness | accept: one production-SAR HTTP harness with commit clock and identity | Task 4 `newSARServer`, Task 7 |
| 4 | P2 | correctness | accept: real `ClassOwn` findings, ordinary basis, each subtest fails before the fix; whole `health.Report` compared | Task 4, Task 7 `ReaderProjectForTest` |
| 5 | P2 | correctness | accept: full read checked per case (allow, deny, error) | Task 6 `TestAdapterFullRead` |
| 6 | P2 | architecture | accept: option assembly shared by `newHarness` and golden worlds | Task 7 Files |
| 7 | P3 | correctness | accept: positive control; page-link test uses named checks on policies (no hook, see plan-hooks-codex.md) | Task 5 |
| 8 | P3 | architecture | accept: method expressions | Task 8 |
| 9 | P3 | correctness | accept: pinned raw bodies per extracted handler | Task 5 `TestCharBodies` |
| 10 | P3 | correctness | accept | Task 1 `TestEmitSyncStamps`, `AfterStop`, `WriterError` |

Owner, 2026-12-24: no test-only hooks in production code. `plan-hooks-codex.md` is Codex's read on the two hooks the plan had. Both are replaced by the alternatives it names, and design §9 criterion 12 is amended to match.
