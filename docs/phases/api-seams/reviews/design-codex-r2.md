Reviewer: codex (gpt-6.3-astra)
Scope: design r2 (2241385)
Cross-model: yes

# Design review r2 — changes requested

R2 addresses all ten round 1 findings at the design level. I found **three new P2s and three P3s**. The principal remaining concerns are the safety of reusing a Reader across independent snapshots, information observable through Go slice capacities, and the ownership of mutable evidence.

I would approve the direction of D-171, subject to the changes below. D-172 can proceed independently.

All `design.md` references below are to `docs/phases/api-seams/design.md`.

## 1. Round 1 findings

| # | Rank | Dimension | Verdict | Evidence |
|---|---|---|---|---|
| 1 | P1 | correctness | **Resolved** | `design.md:122–135,219` explicitly clears `EndpointsEvidence.Routes`, also identifies `RefsEvidence.Group` and `.Unknown`, and requires direct Go-value assertions. There are additional Go-value concerns below. |
| 2 | P1 | correctness | **Resolved** | `design.md:140–146,228` normalizes a nil catalog callback to the zero catalog and requires a regression test. |
| 3 | P2 | architecture | **Resolved** | `design.md:64–75,273` and `docs/decisions.md:2043–2060` explicitly choose the narrower equivalence guarantee permitted by the original finding. |
| 4 | P2 | correctness | **Resolved** | `design.md:77–86,218` gives reference validation and normalization a shared owner and requires comparison against production SAR. |
| 5 | P2 | correctness | **Resolved** | `design.md:182,188,220` puts `explore.IsDetailRoute` before admission in the shared builder and names all three negative cases. |
| 6 | P2 | architecture | **Resolved** | `design.md:192–197,226` specifies fresh authorization state, no audit observer, context masking and nested/concurrent read tests. |
| 7 | P2 | correctness | **Resolved** | `design.md:181,186,221` separates affected-object selection from pagination and tests beyond the HTTP page limit. |
| 8 | P3 | architecture | **Resolved** | `design.md:180,184` uses one `Index.Page` call and shares row assembly. |
| 9 | P3 | correctness | **Resolved** | `design.md:222–225` distinguishes readable source references from denied derived information and covers list-only and class-only headers. |
| 10 | P3 | correctness | **Resolved** | `design.md:151–167,229` defines synchronous lifecycle, stamping, failure accounting, concurrency and shutdown behavior. One additional shutdown test is warranted below. |

The author's triage accurately describes the changes. Resolution here means the revised design answers the original finding. Implementation remains to be verified.

## 2. New findings

### 11. P2 · correctness — A Reader can reuse another snapshot's path topology

**`design.md:90–102,120,213`**

The Reader holds a handler and accepts independently supplied publications on successive calls. The design includes the path memo among the result-affecting options.

The existing memo makes assumptions that are reasonable for a continuously running engine:

- `pkg/api/paths.go:116–134` looks up topology by install ID, snapshot source, computed generation and delegation visibility.
- `pkg/paths/memo.go:19–34,105–118` considers keys equivalent without comparing publication identity or sequence.
- `internal/cachefacts/fingerprint.go:41–52,107` fingerprints objects using UID and resourceVersion, together with counts and access states.
- `pkg/offline/assemble.go:458–462,502,555` permits objects without UIDs and constructs the snapshot fingerprint using the same printer.
- `pkg/engine/views.go:51` supplies a generation belonging to that engine's computed views.

Two independently assembled snapshots can have the same install, access states, object counts, absent UID/resourceVersion metadata and computed generation, while containing different route specifications.

A Reader used first with publication A and then with B can consequently retrieve A's topology while building B's route detail. `pkg/api/routepath.go:35–51` then uses that topology for path selection and authorization dependencies.

This can produce incorrect path signals and dependency decisions. Equivalence with an HTTP handler created afresh for B is no longer assured.

**Required change:** Define the memo's ownership across independently supplied publications. The simplest safe initial design is a fresh path memo for each Reader operation that needs it. Alternatively, scope reuse to a demonstrated common publication or engine identity.

Add a regression case using one Reader, two independently assembled snapshots with equal fingerprints and generations, and different route/backend topology. Compare the second result with a fresh handler over the second publication.

### 12. P2 · correctness — Go slice capacities can disclose filtered population sizes

**`design.md:26,122–135,219,225`**

The Go-value audit concentrates on `json:"-"` and custom serialization. Go callers can also observe the capacity of returned slices.

For example, `pkg/api/details.go:610–627` constructs route attachments with:

```go
out := make([]RouteAttachment, 0, len(fs))
```

It then omits restricted attachments. `pkg/api/explain.go:189–206` similarly preallocates listener results using the unfiltered listener population and conditionally appends visible results.

A caller can inspect `cap(detail.Attachments)` or the capacity of a nested listener slice. The HTTP representation communicates only the retained elements. The Go representation preserves information about the input population, including entries removed by permission checks.

There is a similar issue in `pkg/api/diagnostics.go:149–158`: `visibleNames` clones the original names and deletes inaccessible entries. When some names remain, the resulting capacity can retain information about the original population.

These examples do not establish that the caller can recover a hidden object's name. They do establish that the proposed Go-value guarantee is stronger than the audit performed in §4.3.

**Required change:** Audit slices constructed from pre-filter populations. Clip their capacity to the visible length at the shared result boundary, or construct independently sized visible results. Include a direct Go test comparing otherwise equivalent visible results with different hidden populations.

### 13. P2 · correctness — Copying evidence structs does not establish the promised memory isolation

**`design.md:92,125–135,219`**

The proposed public comment promises that results share no mutable memory with publication evidence. The design requires copies of evidence values, but several evidence types contain nested mutable values.

Examples include:

| Evidence | Mutable data |
|---|---|
| `ProcessEvidence` | `DeployerError.Object` is a pointer (`pkg/health/evidence.go:34,57`). The existing conversion copies the error struct while retaining that pointer (`pkg/api/diagnostics.go:204–212`). |
| `VersionSkewEvidence` | Proxies and replicas contain nested pod-name slices (`pkg/health/evidence.go:95–108`). |
| `XDSRejectsEvidence` | Nested `Classes` and `ReportedBy` slices (`pkg/health/evidence.go:158,188`) survive the existing outer slice copies in `pkg/api/diagnostics.go:163–195`. |
| `RefsEvidence` | `Candidates` and `Ports` are slices (`pkg/health/own/evidence.go:84–96`). |
| `RawEvidence` | The underlying JSON is mutable byte data (`pkg/health/evidence.go:293–302`). |

Clearing the newly identified hidden fields is necessary. A shallow struct copy still allows a library consumer to mutate the publication's evidence, potentially changing subsequent reads or creating a race with another consumer.

The proposed reflection test checks serialization exclusions. It cannot establish independent ownership.

**Required change:** Specify recursive copying for the supported evidence types, including pointers, nested slices, maps and raw bytes. Add mutation tests that modify the returned evidence and then inspect the publication and a second read.

Alternatively, reconsider the public ownership promise explicitly. Given that the design already advertises concurrent Reader use and independent evidence, I recommend retaining the promise.

### 14. P3 · architecture — The view refactor is larger than the isolation requirement needs

**`design.md:192–197,237–241`**

R2 combines two mechanisms:

1. Moving authorization state and audit observation into explicit view fields, changing the decision helpers.
2. Continuing to construct a synthetic request carrying a masked context.

The existing mechanisms already provide much of the required isolation:

- `pkg/api/authz.go:290–304` installs fresh authorization state on a derived request.
- `pkg/api/authz.go:230–251` and the other decision helpers consistently consult request-associated state.
- `pkg/api/visible.go:89–92` obtains the audit note separately.
- `pkg/api/details.go:139–142` identifies the audit subject through that request.

A smaller design could mask the inherited audit note, install fresh authorization state using `withAuthzState`, construct the secure view through the existing constructor, and expose the caller's masked context to the Authority.

That would satisfy the original isolation requirement while retaining the existing decision helpers and their HTTP semantics. It would also keep the current mechanism by which `ReportAuthzError` records errors.

The larger refactor has architectural merit if removing request dependence from the view is an independent goal. R2 still retains the request internally, so the proposed change pays much of the migration cost without completing that separation.

**Suggested change:** Use the smaller compatibility adapter for this release. Keep criterion 7 unchanged. If explicit view state is retained, explain the additional requirement it satisfies and ensure every error-reporting path writes to the same state.

### 15. P3 · correctness — Audit tests do not exercise shutdown during a blocked synchronous write

**`design.md:167,229`**

The proposed mutex addresses an important lifecycle guarantee. After `Run` has returned, the owner can close the sink without racing an outstanding synchronous write.

Criterion 10 checks concurrency while running and subsequent calls after shutdown. Both can pass when `Run` incorrectly returns during an already-started synchronous write.

The current shutdown sequence sets `stopped`, closes the windows and drains the queue at `pkg/audit/audit.go:187–206`. The new synchronization must cover the final return from that sequence.

**Suggested change:** Add a deterministic blocking-writer test:

1. Start `Run` and enter an `EmitSync` write.
2. Block the sink after it reports entry.
3. Cancel `Run` and verify it cannot return.
4. Release the sink and verify both operations finish.
5. Close the sink and verify a subsequent `EmitSync` returns `ErrStopped` without touching it.

This tests the specific reason for introducing `syncMu`.

### 16. P3 · correctness — The production equivalence suite needs deterministic failure injection

**`design.md:217–218,227`**

The equivalence table includes an authority that fails on its third call. Criterion 2 then requires the table to run against production SAR.

The adapter intentionally omits batching. Production SAR performs parallel list resolution (`pkg/auth/sar/batch.go:18–66`), caches decisions, and has admission and full-read behavior that differs from the adapter's execution schedule. The view also takes different paths depending on batch support (`pkg/api/visible.go:89–118,205–210`).

The third invocation can represent a different permission question, or never occur on one side. A call-count failure therefore does not reliably establish equivalent handling of the same authorization failure.

**Suggested change:** Inject the error on a particular permission question with a known reachable resource and namespace. Use independent fresh checker/cache state for each run. Retain the third-call case as an adapter-specific test of partial-result suppression if useful.

## 3. Architecture decisions

### `Narrowed` — accept the limited guarantee

The revised choice is coherent for the public build.

`pkg/app/app.go:360,371–378` obtains the registered authorizer and installs plain SAR when none is provided. It constructs `api.Narrowed` when a downstream authorizer exists. `pkg/extension/extension.go:180–183` is the registration mechanism.

The distinction is real. `pkg/api/visible.go:214–237` independently applies downstream policy to full-read, named and population decisions. A list/get/full-read authority cannot reproduce every such policy.

D-171 now acknowledges this limitation. I would defer the optional veto interface until a consumer requires it. The roadmap's bundle UI anticipates its own offline authorization model (`docs/roadmap.md:155–170`), so that phase is a reasonable point to revisit the decision.

I would make the limitation explicit in the exported `Authority` and `Reader` documentation as well. The proposed public comment at `design.md:91–92` currently sounds unconditional.

The same applies to the default named-get scan setting. The existing production setting is selectable at `pkg/app/app.go:371–373`. Matching default SAR semantics is a defensible initial scope.

### `internal/authref` — accept, with a narrow dependency boundary

The package solves a genuine dependency problem. SAR already depends on `pkg/api`, so the API cannot reuse SAR's checks directly.

The shared package should own the concrete reference rules and the common resource mapping. In particular:

- Preserve the distinction between an object question and a cluster-wide list question.
- Preserve the built-in precedence and duplicate handling in `pkg/app/kinds_sar.go:53–70`.
- Preserve the distinction between mapped kinds and full-read kinds. Events and CRDs are mapped but excluded from the full-read proof (`pkg/app/kinds_sar.go:21–32`). `pkg/api/visible.go:324–348` depends on that distinction.
- Keep the existing exported `sar.Kind` and `sar.Kinds` contracts intact (`pkg/auth/sar/authorizer.go:22–34`).

An internal resource descriptor with conversion at the SAR boundary is sufficient. There is no need to move the authorization interfaces or full-read caching machinery into the new package.

The nil-catalog fix and the existing catalog invalidation behavior are compatible.

### `EmitSync` and `ErrStopped` — accept

The separate mutex is justified.

The existing `Logger.mu` participates in `enqueue` and `collect` (`pkg/audit/audit.go:139–180`). Holding that lock across a potentially blocking sink write would compromise the existing asynchronous API.

The proposed `syncMu` avoids that problem. The JSON handler already serializes writes, while the additional mutex establishes when the owner may safely close the writer. Those are distinct responsibilities.

I would retain:

- `ErrStopped` as a sentinel.
- `ErrLevelDisabled` for distinguishing disabled records from successful writes.
- One shared `writeRecord` implementation for ID generation, encoding and accounting.
- The explicit absence of FIFO ordering between synchronous and queued records.

One detail should be settled before implementation. During draining, the existing `stopped` flag becomes true before the proposed `syncStopped` flag. Consequently, synchronous writes can still succeed after asynchronous submissions begin dropping. That is consistent with the stated **after `Run` returns** guarantee. Document that boundary and specify which sentinel wins for a disabled record on a stopped logger.

## 4. Is 1,500 lines proportionate?

**The total is defensible for both issues, but the production refactor could be smaller.**

The estimate at `design.md:233–246` includes approximately 700 lines of explicitly identified API and SAR tests, plus the test portion of the 170-line audit change. It also includes moved code. The claim that two thirds is tests is somewhat higher than the itemization demonstrates.

| Area | Assessment |
|---|---|
| Reader and Authority | Proportionate for four public operations, error handling and adapter semantics. |
| Shared result builders | Necessary to meet the single-filtering-path requirement. |
| Reference checks and resource-set move | Justified, mostly relocation. |
| Explicit view state and observer | Strongest opportunity to reduce scope. |
| Evidence copying | Potentially underestimated once recursive ownership is included. |
| Equivalence and negative tests | Worth retaining. They protect the main security requirement. |
| Audit | Small and independently deliverable. |

I would split the work into two pull requests, beginning with S8. For S5r, use the smaller request adapter, isolate the path memo, and put the saved implementation effort into Go-value and independent-snapshot tests.

There is no requirement in Phase 9 (`docs/roadmap.md:142–153`) to generalize this Reader into search, route testing or a wider query API. The proposed four-operation scope is appropriate.

## Recommendation

- **D-171 — changes requested.** Address findings 11–13 before implementation approval. Retain the limited `Authority` guarantee and shared reference validation.
- **D-172 — approve the design direction.** Add the in-flight shutdown test and clarify lifecycle precedence.
- **Scope — keep the two issues independent.** Reduce the view refactor where practical and preserve the equivalence tests.

No files changed. No tests run, as requested for this docs-only review.
## Triage

| # | P | Dimension | Verdict | Where fixed |
|---|---|---|---|---|
| 11 | P2 | correctness | accepted | design §4.3 (`NewReader` takes no memo), §5 (fresh path memo per call), §9 criterion 4, D-171 item 6 |
| 12 | P2 | correctness | accepted | design §4.3 (capacity clip at the result boundary), §9 criterion 3, D-171 item 5 |
| 13 | P2 | correctness | accepted | design §4.3 (recursive evidence copy, ownership promise kept, unknown types withheld), §9 criterion 3, §10, D-171 item 5 |
| 14 | P3 | architecture | accepted | design §5 (small adapter: masked note, `withAuthzState`, existing `newView`), §10, D-171 item 6 |
| 15 | P3 | correctness | accepted | design §9 criterion 12 |
| 16 | P3 | correctness | accepted | design §9 criteria 1 and 2 (failure on one named question, fresh state per run), D-171 item 3 |
| §3 | n/a | architecture | accepted | Narrowed limit in the `Authority` and `Reader` doc comments (§4.1, §4.3); `authref` boundary (§4.2); draining boundary and sentinel order (§4.5, D-172); two pull requests, S8 first (§10, D-171 item 8); size table matches the test share (§10) |
