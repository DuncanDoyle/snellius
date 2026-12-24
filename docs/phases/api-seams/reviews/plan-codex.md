Reviewer: codex (gpt-6.3-astra)
Scope: implementation plan (0825e55)
Cross-model: yes

## P1

1. **P1 · Architecture — `docs/phases/api-seams/implementation-plan.md:95–113` — The proposed reference-check API cannot serve the existing SAR authorizer.**  
   `sar.Authorizer` receives a `sar.Kinds` interface, whose `Lookup` returns `sar.Kind` (`pkg/auth/sar/authorizer.go:22–34,218–237`). The plan puts `Object` and `List` exclusively on `*authref.Table`. An arbitrary `sar.Kinds` implementation has no such table. Requiring one would break existing implementations, contrary to design §§4.2 and 7. Specify shared validation functions that accept an already-resolved internal resource descriptor, with SAR converting its lookup result at the boundary. Preserve the population namespace rules for `batch.go:66` as well.

2. **P1 · Correctness — `docs/phases/api-seams/implementation-plan.md:187–189` — The proposed detail builders discard information their callers require.**  
   `detail.open` returns the stored object and candidate (`pkg/api/details.go:139–159`). Four callers consume those results at lines 263, 466, 520 and 1079. A boolean alone cannot support them. Similarly, `affectedOf` returns `[]objects.Ref` and `pageAffected` consumes that type (`pkg/api/findings.go:378,432`), whereas the proposed builder returns `[]LinkedRef`. Specify `open` with its existing results plus `ok`, and return unlinked affected refs for paging. The fallback at plan line 191 does not resolve these conflicting contracts.

## P2

3. **P2 · Architecture — `docs/phases/api-seams/implementation-plan.md:188` — `newDetail` lacks the handler it needs.**  
   `startDetail` constructs a linker through `h.linker` and stores `h` in the detail (`pkg/api/details.go:122–133`). Route rendering subsequently calls `d.h.routePaths` (`:530`). The proposed free function receives no handler. Make it a handler method so both entry points use their own configured handler and path memo. Also correct `findingRows` at line 186 to accept a `linker` value, matching `pkg/api/findings.go:180,239`.

4. **P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:189–195` — The route refactor loses the distinction between two existing 404 responses.**  
   An unsupported route group or kind produces `noDetailView`, while a failed `open` produces `notFoundInScope` (`pkg/api/details.go:145–149,514–520`). A single `bool` cannot tell the handler which response to write. The existing handler also constructs the ref with a constant group after validating the path group. Moving the gate requires passing the actual path group into the builder. Preserve both failure reasons and test the response bodies as well as status codes.

5. **P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:187,194` — The finding-detail extraction changes when authorization work happens.**  
   Today `pageAffected` validates the cursor before affected links, evidence, fixes and next steps are built (`pkg/api/findings.go:313–336`). The proposed builder completes that work before the handler pages. This can introduce permission questions on malformed requests and, if one fails, turn an existing client error into a 503. Linking the entire affected list also performs work beyond the requested HTTP page. Specify how to retain cursor validation and page-local linking in their existing order.

6. **P2 · Architecture — `docs/phases/api-seams/implementation-plan.md:223–244` — The equivalence suite cannot directly reuse the golden worlds from `api_test`.**  
   `golden_test.go` belongs to `package api`. Its unexported `wireCases`, `listCases` and `detailCases` return cases containing an already-started server and path, without the publication or configurable authority (`pkg/api/golden_test.go:48–75,96,120`). The secure rule fixtures belong to `api_test`. Task 6 exposes only the adapter. Task 7 needs an explicit test-only bridge or shared fixture constructors that supply publications and matching handler options for both suites. Otherwise criterion 1 can silently become a smaller set of reconstructed examples.

7. **P2 · Architecture — `docs/phases/api-seams/implementation-plan.md:264–282` — Task 8 cannot perform its first assertion or inject its stated failure type through the specified test API.**  
   `EncodeResultForTest` exposes encoding only. External tests cannot obtain the shared builder's pre-decode result or invoke the unexported round trip with an artificial failing type. Re-encoding a Reader result twice would pass even if the first decode discarded fields. Add test-only access to the pre-decode bytes and round-trip helper, or put those assertions in `package api`. Include `export_test.go` in Task 8's file list.

8. **P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:229–239` — The Reader algorithm omits install selection and not-found handling.**  
   The sequence goes directly from checking synchronization to constructing the view and calling a builder with an unspecified `i`. HTTP looks up the resolved install ID and rejects an absent install (`pkg/api/handlers.go:406–419`). The plan also never specifies how a builder's failed lookup becomes `ErrNotFound`, including when the same lookup recorded an authorization error. Specify install resolution, zero-result returns and authorization-error precedence over a failed lookup. Add absent-install, absent-finding and absent-route cases to `TestReaderErrors`.

9. **P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:169` — The name check can change non-prefetched authorization behavior.**  
   The instruction denies an invalid ref before reading the table. `view.member` also handles views without a batch authorizer, where it delegates directly to `decide` (`pkg/api/visible.go:89–103,206–211`). An unconditional check changes the behavior of existing custom authorizers. Design §4.2 scopes the correction to acceptance of a prefetched answer. Put the check on that path and retain direct delegation otherwise.

10. **P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:193–195` — Task 5's no-behavior-change claim is not verifiable as written.**  
    Neither prescribed `go test` command prints the individual passing tests or their count by default. Even equal counts and unchanged golden files establish only that the existing assertions still pass. They do not establish parity for the changed error responses, cursor handling, audit subjects or authorization work described above. Capture a comparable baseline with `go test -json`, and add characterization tests before extraction for those behaviors. Compare the same named cases before and after the refactor.

11. **P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:211–216` — The third-call failure test precedes the operation whose partial result it must detect.**  
    Task 6 builds an adapter that answers individual permission questions. It has no aggregate result to discard. The Reader arrives in Task 7. Move `TestAdapterThirdCallFails` there and exercise an actual read with an adapter-backed authority, asserting the wrapped error and zero result. Keep this separate from production SAR equivalence, as criterion 2 requires.

12. **P2 · Correctness — `docs/phases/api-seams/implementation-plan.md:162,251` — The second prefetch fixture lacks the required Reader comparison.**  
    Task 4 compares the overlong basis ref with a direct check on HTTP. Task 7 names only the overlong resource case and checks absence from `Findings`. Criterion 2 requires agreement of the projected reports, including the basis fixture. A Reader that mishandles basis visibility could pass both planned tests. Run both fixtures through both entry points and compare the resulting projections.

## P3

13. **P3 · Correctness — `docs/phases/api-seams/implementation-plan.md:106` — The moved tests do not establish the exact full-read order and key.**  
    `TestSARKindsKeyFollowsCatalog` checks membership and relative key changes (`pkg/app/app_test.go:2158–2190`). A consistently reordered list or changed key format would pass. Criterion 10 requires preservation of both. Add a named test with an explicit ordered resource list and literal key, including a served duplicate of a core kind.

14. **P3 · Correctness — `docs/phases/api-seams/implementation-plan.md:211` — Matching permission answers does not establish that invalid questions were never asked.**  
    Both sides could consult the checker for an invalid ref and still return the expected denial. Likewise, a permissive checker can conceal incorrect cluster-scope normalization. Design §4.2 requires denial without asking and normalization before asking. Assert the recorded checker and Authority calls, including zero calls for invalid inputs and the exact normalized namespace for valid ones.

15. **P3 · Correctness — `docs/phases/api-seams/implementation-plan.md:227,244–253` — Reader configuration and copy semantics lack named coverage.**  
    Design §4.3 requires result-affecting handler options to work, HTTP-only options to be ignored and `WithNamedGetScan` to return a copy. The stated scan test can pass if it checks the original only before enabling the scan. Add `TestReaderOptions` with observable command, feature, consumer and interpreter output, and recheck the original Reader after creating and using its scan-enabled copy.

16. **P3 · Correctness — `docs/phases/api-seams/implementation-plan.md:231–234,253` — The isolation test can pass without preserving caller cancellation and deadlines.**  
    A replacement context derived from `context.Background()` could satisfy all the listed outer-state assertions while losing cancellation, deadlines and caller values. Design §5 explicitly preserves cancellation and deadlines. Have the Authority inspect the received context and assert that masking removes only the intended request bookkeeping.

17. **P3 · Correctness — `docs/phases/api-seams/implementation-plan.md:50–57,67` — Audit stamping and draining have uncovered boundaries.**  
    `Emit` fills `Request.ID` only when empty (`pkg/audit/audit.go:108–115`). The stamping test names caller-supplied record ID, time and server, but omits an existing request ID that conflicts with the context. The blocked-write test also does not establish D-172's distinct draining behavior. Add a request-ID preservation case and a named draining test demonstrating that `Emit` drops while `EmitSync` still writes before the shutdown barrier.

18. **P3 · Architecture — `docs/phases/api-seams/implementation-plan.md:220–239` — The planned `newView` documentation safeguard is missing.**  
    Design §14 explicitly calls for a comment naming the Reader as a caller. Task 7 omits `visible.go` from its files and has no corresponding step. Document the minimal request assumptions at `pkg/api/visible.go:89` so future changes to request handling account for library reads.

No tests were run. No files were edited.
## Triage

| # | P | Dimension | Verdict | Where fixed |
|---|---|---|---|---|
| 1 | P1 | architecture | accept: rules take a resolved descriptor; `sar` converts its own `Kinds.Lookup` result; `batch.go` included | Task 2 |
| 2 | P1 | correctness | accept: `lookup` returns object and candidate, `open` keeps its signature; finding head returns unlinked refs | Task 5 |
| 3 | P2 | architecture | accept: `newDetail` is a handler method; `findingRows` takes a `linker` | Task 5 |
| 4 | P2 | correctness | accept: `detailMiss` keeps both 404 reasons; gate takes the path group; bodies tested | Task 5, Task 7 `TestReaderRouteKindGate` |
| 5 | P2 | correctness | accept: finding detail split into head and body; handler order kept | Task 5 |
| 6 | P2 | architecture | accept: golden worlds become constructors exported through `export_test.go` | Task 7 |
| 7 | P2 | architecture | accept: `readRaw` and `decodeResult` exported for tests | Task 7, Task 8 |
| 8 | P2 | correctness | accept: install lookup, miss mapping, authz error precedence, absent cases | Task 5 `installByID`, Task 7 |
| 9 | P2 | correctness | accept: check only on the prefetched path | Task 4 |
| 10 | P2 | correctness | accept: characterization tests first, `go test -json` name comparison | Task 5 |
| 11 | P2 | correctness | accept: moved to a real read | Task 7 `TestReaderThirdCallFails` |
| 12 | P2 | correctness | accept: both fixtures through both entry points | Task 4, Task 7 `TestReaderPrefetchFixtures` |
| 13 | P3 | correctness | accept | Task 2 `TestNewKindsExactOrderAndKey` |
| 14 | P3 | correctness | accept: recorded calls compared, zero for invalid inputs | Task 6 |
| 15 | P3 | correctness | accept | Task 7 `TestReaderOptions`, `TestReaderNamedGetScan` |
| 16 | P3 | correctness | accept | Task 7 `TestReaderIsolation` |
| 17 | P3 | correctness | accept | Task 1 `TestEmitSyncStamps`, `TestEmitSyncWhileDraining` |
| 18 | P3 | architecture | accept | Task 7 (`visible.go:89` comment) |
