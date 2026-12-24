Reviewer: codex (gpt-6.3-astra)
Scope: implementation plan round 2 (3d7fd12)
Cross-model: yes

## Round 1 findings

Line references in this table are to `docs/phases/api-seams/implementation-plan.md`.

| # | Status | File:line | Assessment |
|---|---|---|---|
| 1 | Resolved | `implementation-plan.md:95–102,108` | The rules take resolved descriptors. SAR retains its existing `Kinds` interface and converts at its boundary. |
| 2 | Partly | `implementation-plan.md:172–176` | `lookup` preserves both results and affected refs remain unlinked. The finding head still omits inputs required by the body. |
| 3 | Resolved | `implementation-plan.md:170,175` | `newDetail` is a handler method and `findingRows` takes a `linker` value. |
| 4 | Resolved | `implementation-plan.md:177,181,251` | The path group and both miss reasons are preserved. Response bodies are covered. |
| 5 | Resolved | `implementation-plan.md:171–174` | The handler retains cursor validation before page-local linking and evidence construction. |
| 6 | Resolved | `implementation-plan.md:221–223,246` | Golden-world constructors and a test-only bridge make the publications and options available to `api_test`. |
| 7 | Partly | `implementation-plan.md:228,271,280,290` | Pre-decode bytes are accessible. The encoding-failure assertion still targets the wrong function. |
| 8 | Resolved | `implementation-plan.md:168,231–241,254` | Install selection, missing results, authorization-error precedence and absent cases are specified. |
| 9 | Resolved | `implementation-plan.md:153` | The correction is confined to prefetched answers. |
| 10 | Partly | `implementation-plan.md:179–186` | The baseline and characterization sequence are improved. Two characterization assertions cannot establish their stated properties as written. |
| 11 | Resolved | `implementation-plan.md:249` | The third-call failure now exercises actual Reader operations and requires zero results. |
| 12 | Partly | `implementation-plan.md:143–153,248` | Both fixtures are included, but the specified Reader interface cannot expose the projected report for comparison. |
| 13 | Resolved | `implementation-plan.md:106` | An explicit ordered list and literal key are required, including a core duplicate. |
| 14 | Partly | `implementation-plan.md:205–209` | Recorded calls and normalized namespaces are required. The comparison needs finer isolation of SAR cache state and separate full-read expectations. |
| 15 | Partly | `implementation-plan.md:255–261` | Copy semantics are covered. The interpreter assertion requires an output change the four reads do not expose, and install-specific commands are omitted. |
| 16 | Resolved | `implementation-plan.md:258` | Cancellation, deadline and caller values are explicitly covered alongside outer-request isolation. |
| 17 | Resolved | `implementation-plan.md:52–53,58,68` | Caller-supplied request ID, draining behavior and disabled-after-stop precedence are covered. |
| 18 | Resolved | `implementation-plan.md:219` | The `newView` documentation safeguard is included. |

**11 resolved, 7 partly resolved, 0 unresolved.**

## Round 2 findings

### P1

**1. P1 · Architecture — `docs/phases/api-seams/implementation-plan.md:90–92,106–109` — Task 2 leaves `pkg/app` tests uncompilable.**

The plan deletes `kinds_sar.go` and moves only `app_test.go:2158–2190`. Three other tests still call `newSARKinds`:

- `pkg/app/app_test.go:2033` — `TestSARKindsCoverModelRefs`
- `pkg/app/app_test.go:2203` — `TestFullReadWithoutInputKinds`
- `pkg/app/app_test.go:2217` — `TestSARKindsFullReadIncludesEndpointSlices`

The moved test also depends on the unexported `upstreamCatalog` helper at `pkg/app/app_test.go:2146`.

The prescribed package test cannot compile after the deletion. Inventory all four tests, move the catalog helper with its users, and update any retained app-level integration test to use `sar.NewKinds`. Use `package sar_test` where retaining the existing qualified `sar` references.

**2. P1 · Architecture — `docs/phases/api-seams/implementation-plan.md:139,143,193` — Two proposed new test files already exist, and one belongs to the opposite package.**

`pkg/api/prefetch_test.go:1` declares `package api` and contains existing prefetch tests through line 207. Task 4 calls for a new file at that path in `package api_test`. Production `sar` imports `api` at `pkg/auth/sar/authorizer.go:14`, so adding the SAR fixtures to the existing internal test package introduces an import cycle.

`pkg/api/export_test.go:1–8` also exists and exports `WithPathMemoCap`. Replacing it removes an existing test bridge.

Create a separate external file such as `prefetch_sar_test.go` and extend the existing `export_test.go`. Preserve the existing tests and exports.

**3. P1 · Correctness — `docs/phases/api-seams/implementation-plan.md:172–174` — `findingBody` cannot reconstruct the existing finding detail from the specified head.**

The head contains the row, linker, finding index and affected refs. The body also needs:

- The selected findings slice and `f.Facts` for `wireEvidence` and `diagnose.Fix`.
- The selected findings slice for `diagnose.Steps`.
- The publication confirmation time for both `CollectedAt` fields.

See `pkg/api/findings.go:325–334`. The linker contains the model, install and view, but no publication confirmation time (`pkg/api/link.go:17–27`).

Recovering the finding from `i.Health.Findings[k]` is incorrect. `findFinding` can return a projected slice or a standalone, named-only finding at index zero (`pkg/api/findings.go:360–364`).

Specify that the head retains the exact `fs` and `k` returned by `findFinding`, plus the confirmation time or publication. Explicitly assign the handler's affected cursors after constructing the body. Otherwise a named-only finding can acquire another finding's evidence or next steps.

### P2

**4. P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:97–99,105,108` — The reference-rule tests and batch instructions conflate three different checks.**

`Object` and `List` receive an already-resolved `Resource`. Neither can distinguish an unmapped kind from a supplied descriptor. Nevertheless, Task 2 requires testing an unmapped kind through those functions.

More importantly, `ResolveLists` uses `listAttrs` for a population question (`pkg/auth/sar/batch.go:66`), which rejects an empty namespace for a namespaced resource (`pkg/auth/sar/authorizer.go:218–230`). The proposed `authref.List` deliberately accepts that namespace for cluster-wide lists.

Specify the mapping check at `Lookup`, the population namespace rule for `listAttrs` and `ResolveLists`, and the ordinary list rule for `CanList`. Add a named regression test comparing all three paths for the same namespaced kind with an empty namespace.

**5. P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:180,183–186` — Task 5's authorization characterization is not a reliable measurement.**

`TestCharFindingDetailBadCursor` requires zero evidence questions. However, the existing handler builds `findingRow` before validating the cursor, and that function already calls `v.allOf(f.Evidence)` (`pkg/api/findings.go:191,308,316`). A fixture containing evidence refs can legitimately produce evidence permission questions before cursor validation.

`TestCharAffectedPageLinks` proposes counting linker calls through an authorizer. `visibleAffected` has already checked every affected ref with `v.can` (`pkg/api/findings.go:393–396`). The view memoizes those decisions (`pkg/api/visible.go:278–288`). Subsequent linking can reuse them without another authorizer call. An implementation linking every page can therefore pass.

Use distinct permission questions triggered exclusively by the body and by off-page link resolution, with fixtures demonstrating that those questions occur on the corresponding successful requests. Alternatively, instrument the linking boundary directly in tests. Require the exact existing error status and body for the malformed cursor.

**6. P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:143,151,222,248` — The projected-report comparison has no Reader-side observation point.**

The four public reads return `InstallSummary`, `[]FindingRow`, `FindingDetail` and `RouteDetail` (`design.md:121–124`). None returns `health.Report`. The HTTP `/health` response is separately constructed by `healthResponse` (`pkg/api/handlers.go:472–495`).

The proposed test bridge exposes golden worlds, the adapter and encoded Reader results. It does not expose a Reader-configured view's projection. Comparing finding rows alone cannot establish equal projected counts, state or other report fields, particularly for the basis fixture.

Add a test-only helper that obtains the actual Reader-configured projection and compares it with the HTTP projection using a common representation. Keep the public `Findings` absence assertions separate. Also define the shared fixture type in Task 4, or have the constructors return publications until Task 7 introduces `World`.

**7. P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:205–209` — Exact checker-call equality is incompatible with reused SAR state and full-read evaluation.**

The SAR cache returns decisions without calling the checker on a hit (`pkg/auth/sar/cache.go:122–132`). A population question followed by a named question for the same resource can therefore produce different recorded calls from the uncached adapter, even when both implementations are correct.

A full read compounds the problem. SAR evaluates multiple resource permissions concurrently and can stop early (`pkg/auth/sar/fullread.go:108–131,167–218`). The adapter calls `MayReadAll` once.

Specify a fresh SAR instance and recording state **per independent question case**, including repeated normalized inputs. Compare exact calls for population, named and list cases. Compare full-read answers separately, with explicit expectations for the Authority call and appropriate resource-set assertions for SAR. Include a list error that must prevent fallback to get.

**8. P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:228,241,271,290` — The encoding-error test bypasses the Reader's error mapping.**

Task 5 defines `encodeResult` as the shared JSON encoder. Task 7 assigns `ErrEncoding` wrapping to the Reader. Task 8 then expects `EncodeResultForTest` on a function-valued field to return `ErrEncoding`.

The shared encoder will ordinarily return `*json.UnsupportedTypeError`. Wrapping that error in the test bridge would let the test pass even if the Reader never wraps an encoding failure. The proposed decode test also needs to check the zero value after a decoder partially populates its target and fails.

Exercise the production Reader encoding boundary, either through a failing custom evidence marshaler in an actual read or through a shared production helper that performs encoding and error mapping. Assert `errors.Is(err, ErrEncoding)` and a zero result for both directions.

**9. P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:256–261` — The options test requires an unobservable interpreter effect and misses an observable command option.**

`RouteDetail` calls `policyRelations` (`pkg/api/details.go:597`). Route relations enable parent relations only (`pkg/api/relations.go:23`). Interpreter-derived condition notes are exposed by `attachedCondition` for attached relations (`pkg/api/relations.go:85–95,165–175`), which route results omit. Declared targets are decoded independently of the interpreter (`pkg/policy/policy.go:205–225`).

Requiring a policy interpreter to change Reader output cannot be satisfied through the stated route result in the current code. Use a recording interpreter or factory to verify that the configured interpreter is consulted and compare the resulting body with HTTP.

Also cover `WithInstallCommands` (`pkg/api/diagnostics.go:36`) and its precedence and fallback over `WithCommands` (`pkg/api/handlers.go:158–165`). The current test can pass with install-specific commands silently ignored.

**10. P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:246–247,255` — The production equivalence suite does not explicitly run the full authority matrix with scan enabled.**

Design §9 criterion 2 requires production SAR comparison with the named-get scan off and on. Task 6 varies the scan at question level. Task 7 names one production equivalence run and a separate get-only scan test.

That leaves the enabled path untested across the other worlds and authorities, including failures and mixed permissions. The production view changes how it handles prefetched denials according to `ListScanner.NamedGetScan()` (`pkg/api/visible.go:94–100,206–211`).

Parameterize `TestReaderEquivalenceSAR` over both scan settings and use matching Reader copies, production authorizers and fresh state for each run.

### P3

**11. P3 · Correctness — `docs/phases/api-seams/implementation-plan.md:250` — The independent-publication fixture can miss the memo collision entirely.**

Criterion 4 names matching install, fingerprint and computed generation. The actual topology key also contains `Snapshot.Source`, `Model.Seq` and delegation visibility (`pkg/api/paths.go:116–123`). The route path builder exits early without computed views (`pkg/api/routepath.go:35–39`).

A fixture with different sequence numbers, or without computed views, can pass with a wrongly shared memo. Require equal values for every actual topology-key component, non-nil computed views, and an observable path-dependent difference for a route opened in both publications.

**12. P3 · Correctness — `docs/phases/api-seams/implementation-plan.md:280–289` — Several round-trip requirements lack explicit assertions on the returned Go values.**

`design.md:156–159,292–295` requires fresh decoder-owned storage, nil omitted collections, evidence fixtures through all three comparisons, and unchanged whole-evidence `null` behavior.

The named tests do not explicitly require:

- Every evidence fixture to participate in all three comparisons.
- A whole-evidence `null` through `FindingDetail`, alongside the existing health decoder test.
- A recognized evidence kind with a field of the wrong JSON type.
- Absent and fully hidden `omitempty` collections to decode to nil.

JSON equality cannot distinguish nil from an empty omitted collection. Add direct Go-value checks and make the evidence fixture table drive all applicable comparisons.

**13. P3 · Correctness — `docs/phases/api-seams/implementation-plan.md:205–209,247` — The production SAR test setup does not pin the production resource mapping.**

The cited rule-test pattern uses `ruleKinds{}` (`pkg/api/rule_test.go:848`). Its `All` returns only `testutil.ServedUpstream()` (`pkg/api/rule_test.go:763–769`), whereas production includes the full-read core resources (`pkg/app/kinds_sar.go:24–32,87–95`).

Reusing that pattern unchanged can grant full read despite a denied core resource, bypassing the projection being tested. Require `sar.NewKinds(world.Pub.Model.Served, nil)` or the corresponding live catalog for production equivalence. Retain the rule fixture's identity, clock and rate-limit setup.

**14. P3 · Architecture — `docs/phases/api-seams/implementation-plan.md:170,228,271` — The shared-builder and test-bridge signatures remain underspecified.**

`findingRow` takes `*health.Finding` and a boolean (`pkg/api/findings.go:180`). Those are not the two missing parameter types for `findingRows`. The loop consumes `[]health.Finding` and `[]int` (`pkg/api/findings.go:239–243`, `pkg/diagnose/index.go:174–177`).

Similarly, `readRaw` accepts an unexported `readOp`, while `ReadRawForTest` has no specified external signature or exported operation selectors.

Write the complete row-builder signature and provide test-only operation selectors or typed wrappers. This removes ambiguity without enlarging the production API.

**15. P3 · Correctness — `docs/phases/api-seams/implementation-plan.md:50–58` — The concurrent audit test can pass after losing synchronous records.**

`TestEmitSyncConcurrentWithEmit` requires every emitted line to parse as JSON. That assertion also passes when some synchronous writes disappear or return errors. Asynchronous `Emit` may legitimately drop records on a full queue (`pkg/audit/audit.go:168–181`), so a combined line count alone is insufficient.

Give synchronous records unique IDs, require every synchronous call to succeed, and verify each synchronous ID occurs exactly once. Size the asynchronous queue for the fixture or account separately for its drops.

## Acceptance-criteria coverage

Every numbered criterion has a task and at least one named test. The remaining gaps concern feasibility and assertion strength.

| Design §9 | Task | Named test coverage | Remaining gap |
|---|---|---|---|
| 1. Equivalence | 7 | `TestReaderEquivalence` | Golden bridge is specified. |
| 2. Production SAR | 2, 4, 6, 7 | `TestAdapterMatchesSAR`, `TestAdapterErrorOnOneQuestion`, `TestPrefetchedAnswerRejectsOverlongName`, `TestReaderEquivalenceSAR`, `TestReaderPrefetchFixtures`, `TestReaderThirdCallFails`, `TestReaderNamedGetScan` | Findings 2, 4, 6, 7, 10, 13 |
| 3. Round trip | 3, 8 | `TestDecodeEvidence*`, `TestRoundTrip*` | Findings 8, 12, 14 |
| 4. Independent publications | 7 | `TestReaderIndependentPublications` | Finding 11 |
| 5. Route-kind gate | 5, 7 | `TestCharRouteDetailMisses`, `TestReaderRouteKindGate` | Covered |
| 6. Affected list | 5, 7 | `TestCharAffectedPageLinks`, `TestReaderAffectedList` | Findings 3, 5 |
| 7. Negative visibility | 7, 8 | `TestReaderShowsNoMore`, `TestRoundTripHiddenRoute` | Finding 12 |
| 8. Isolation | 7 | `TestReaderIsolation` | Covered |
| 9. Errors | 7 | `TestReaderErrors`, `TestReaderThirdCallFails` | Covered |
| 10. Full-read set | 2 | `TestNewKindsNilCatalog`, `TestNewKindsExactOrderAndKey`, moved catalog tests | Finding 1 |
| 11. Audit | 1 | `TestEmitSyncMatchesRun`, `TestEmitSyncWithoutRun`, `TestEmitSyncStamps`, `TestEmitSyncWhileDraining`, `TestEmitSyncConcurrentWithEmit`, `TestEmitSyncAfterStop`, `TestEmitSyncWriterError`, `TestEmitSyncLevelDisabled` | Finding 15 |
| 12. Blocked shutdown | 1 | `TestEmitSyncBlockedShutdown` | Covered |
| Existing handlers and goldens | 4, 5, 7, 8 | Existing suite, `TestChar*` | Findings 2, 5 |

The remaining design requirements outside §9 are generally assigned to tasks. The substantive exceptions are the Reader option contract in §4.3 (finding 9), the population/list distinction in §4.2 (finding 4), and the shared finding-detail construction in §5 (finding 3). The audit lifecycle and sentinel precedence conform to D-172.

## Task 5 verdict

**Task 5 is not yet verifiable as written.** The revised sequence correctly establishes a pre-refactor characterization commit and captures comparable test names. Those are worthwhile improvements.

The two authorization measurements in finding 5 still permit false positives or fail against correct existing behavior. The missing finding-head state in finding 3 also prevents a faithful extraction. Resolve those issues, then compare the same characterization cases before and after the extraction, including exact responses, audit subjects, permission traces and unchanged goldens.

**Overall recommendation — revise before implementation.** Three P1 findings remain.

No tests were run. No files were edited.
## Triage

Round 1 findings marked "partly" are closed by the round 2 findings below that name them (2 → 3; 7 → 8, 14; 10 → 5; 12 → 6; 14 → 7; 15 → 9).

| # | P | Dimension | Verdict | Where fixed |
|---|---|---|---|---|
| 1 | P1 | architecture | accept: all four `newSARKinds` tests and `upstreamCatalog` move to `sar_test` | Task 2 Files |
| 2 | P1 | architecture | accept: new `prefetch_sar_test.go`; `export_test.go` extended, `WithPathMemoCap` kept | Task 4, Task 6 Files |
| 3 | P1 | correctness | accept: `findingHead` keeps `fs`, `k` and the publication; handler sets cursors after `findingBody` | Task 5 |
| 4 | P2 | correctness | accept: mapping, population and list are three checks; `TestEmptyNamespaceThreePaths` | Task 2 |
| 5 | P2 | correctness | accept: literal question trace at HEAD with body-only refs; `linkedHook` at the linking boundary | Task 5 Step 1 |
| 6 | P2 | correctness | accept: the projection is observed through `InstallSummary` (health and group rows from `project`) and `Findings`; fixtures return publication and options | Task 4, Task 7 `TestReaderPrefetchFixtures` |
| 7 | P2 | correctness | accept: fresh SAR per question case; full read compared separately; list error blocks the get fallback | Task 6 |
| 8 | P2 | correctness | accept: encode failure through a real read; decode failure through the production `decodeResult` | Task 7 raw functions, Task 8 `TestRoundTripEncodingError` |
| 9 | P2 | correctness | accept: recording interpreter factory; `WithInstallCommands` precedence | Task 7 `TestReaderOptions` |
| 10 | P2 | correctness | accept | Task 7 `TestReaderEquivalenceSAR` |
| 11 | P3 | correctness | accept | Task 7 `TestReaderIndependentPublications` |
| 12 | P3 | correctness | accept | Task 8 `TestRoundTripEvidence`, `TestRoundTripBadEvidence`, `TestRoundTripNilCollections` |
| 13 | P3 | correctness | accept: `sar.NewKinds(pub.Model.Served, nil)` everywhere production SAR is used | Tasks 4, 6, 7 |
| 14 | P3 | architecture | accept: full `findingRows` signature; one raw function per read with exported test method values | Task 5, Task 7, Task 8 |
| 15 | P3 | correctness | accept | Task 1 `TestEmitSyncConcurrentWithEmit` |
