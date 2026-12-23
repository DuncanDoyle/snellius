Reviewer: codex (gpt-6.3-astra)
Scope: design r3 (5b6214f)
Cross-model: yes

# Design review r3 — changes requested

**D-171 needs one more revision. D-172 is ready for implementation.**

R3 addresses the main architectural concerns from round 2. The smaller request adapter and operation-local path memo are both sound choices. The remaining problems center on the guarantees made about returned Go values.

I found **three P2s and three P3s**. No P1s.

All `design.md` references below refer to `docs/phases/api-seams/design.md`.

## 1. Round 2 findings

| # | Rank | Dimension | Verdict | Evidence |
|---|---|---|---|---|
| 11 | P2 | correctness | **Resolved** | `design.md:101,227,255`. Each operation gets its own handler copy and fresh path memo. Criterion 4 exercises independent publications with colliding memo keys. |
| 12 | P2 | correctness | **Partly resolved** | `design.md:159,254`. The capacity guarantee is explicit and tested. The evidence exception needs a more precise implementation rule, and clipping alone leaves another observable distinction. See findings 18–19. |
| 13 | P2 | correctness | **Resolved** | `design.md:147–157,253`. Recursive copying, raw bytes, mutation tests and unsupported evidence are addressed. The broader ownership promise has an additional problem outside evidence. See finding 17. |
| 14 | P3 | architecture | **Resolved** | `design.md:220–225,262`. The smaller adapter retains the existing view and decision helpers, installs fresh authorization state and masks audit observation. |
| 15 | P3 | correctness | **Resolved** | `design.md:266–272`. Criterion 12 exercises shutdown during an outstanding synchronous write, subsequent writer closure and sentinel precedence. |
| 16 | P3 | correctness | **Resolved** | `design.md:249–250`. Failure injection identifies a permission question, requires fresh checker and cache state, and confines the third-call failure to the adapter test. |

These verdicts concern the design. Implementation remains to be verified.

### Round 2 §3 architecture notes

| Topic | Dimension | Verdict | Evidence |
|---|---|---|---|
| Limited `Narrowed` equivalence | architecture | **Resolved** | `design.md:50–53,77,103–104`; `docs/decisions.md:2050`. The limitation is explicit in the decision and both public comments. |
| Named-get scan | architecture | **Resolved** | `design.md:66–75,325`; `docs/decisions.md:2049`. Default SAR semantics are specified, with configurability left to the owner. |
| `internal/authref` responsibilities | architecture | **Resolved** | `design.md:81–95`. Object and list validation remain distinct, core precedence is preserved, mapped and full-read kinds are distinguished, and public SAR contracts remain intact. |
| Nil catalog and invalidation | correctness | **Resolved** | `design.md:164–170,239,264`. The nil fallback and existing catalog behavior are covered. |
| Audit synchronization and shared encoder | architecture | **Resolved** | `design.md:189–191`. The separate mutex preserves the non-blocking `Emit` path and one implementation owns encoding and accounting. |
| Drain boundary and sentinel precedence | correctness | **Resolved** | `design.md:193–195,272`; `docs/decisions.md:2062–2071`. Both questions have explicit answers. |
| Independent delivery and estimate | architecture | **Resolved** | `design.md:276–292`. Two pull requests, S8 first, with production and test estimates separated. |

I agree with retaining the limited `Authority` contract. The downstream policy registration at `pkg/extension/extension.go:180–183` and composition at `pkg/app/app.go:371–378` establish a genuine distinction. Bundle mode's separate authorization model is a sensible point to revisit it (`docs/roadmap.md:155–170`).

## 2. New findings

### 17. P2 · correctness — Results outside evidence still share mutable publication memory

**`design.md:100–102,147–159,253`; `docs/decisions.md:2053`**

The public contract now promises that results share no mutable memory with the publication. The implementation plan establishes recursive ownership for evidence and clips other slices.

Several existing result builders retain publication-owned values directly.

| Result | Existing assignment | Consequence |
|---|---|---|
| Install summary | `pkg/api/handlers.go:360–364,379–400` | `ControllerNames` retains the header's slice, and `Scope` retains its pointer. |
| Route detail | `pkg/api/details.go:535–540,582–593,720–734` | Rules can come from the indexed route view. `FilterDTO.Config` receives `f.Config` directly. |
| Filter configuration | `pkg/api/explore_types.go:507–512` | `Config` is a `map[string]any`, potentially containing further mutable maps and slices. |

For example, changing `summary.ControllerNames[0]` can mutate the publication even after the result slice has been clipped. Changing a filter configuration map can likewise affect a subsequent route read.

A capacity clip changes a slice header. It does nothing to separate its backing array from the model.

The current mutation criterion at `design.md:253` covers evidence exclusively.

**Required change:** Extend the ownership audit and copying plan to all four result graphs. Specify how publication-derived slices, pointers, maps and interface-held values become independently owned.

Add mutation tests for at least:

- Install controller names and scope.
- Route filter configuration containing nested maps and slices.
- Other publication-derived mutable fields identified by the audit.

Check both the original publication and a subsequent read. Run concurrent mutation and independent reads under the race detector during implementation.

### 18. P2 · correctness — Clipping leaves an observable distinction between absent and entirely hidden collections

**`design.md:26,159,254`**

The route attachment builder provides a concrete example.

At `pkg/api/details.go:610–627`:

- No computed attachments returns `nil`.
- A nonempty computed population allocates a slice.
- Restricted attachments are omitted.
- An entirely restricted population can therefore return a non-nil, zero-length slice.

The omission is intentional in secure mode (`pkg/api/explain.go:109–114,189–194`).

`RouteDetail.Attachments` uses `omitempty` at `pkg/api/explore_types.go:437`. Both results disappear from HTTP JSON.

Clipping produces two Go values that still differ:

| Computed population | Length | Capacity after clip | `Attachments == nil` |
|---|---:|---:|---|
| Absent | 0 | 0 | true |
| Entirely omitted | 0 | 0 | false |

The caller can distinguish these cases even though HTTP communicates neither collection. Moreover, criterion 3's proposed `reflect.DeepEqual` comparison can fail despite a correct capacity clip.

**Required change:** Normalize empty, permission-filtered collections where the wire representation omits both forms. Audit the other `omitempty` collections constructed from pre-filter populations.

Extend criterion 3 to include zero visible entries, alongside the partially visible population cases already proposed.

Preserve distinctions on fields where `null` and `[]` have different HTTP representations.

### 19. P2 · correctness — The Evidence exception needs exact allocation after filtering and conversion

**`design.md:147–159,253–254`**

The reflection walk skips `Evidence` on the premise that evidence copies have exact-length allocations.

That is sufficient only if the final evidence value, including transformations performed by `wireEvidence`, satisfies the invariant.

The existing conversion creates several new slices independently of the source evidence copy:

- `visibleNames` clones the original names and deletes inaccessible entries (`pkg/api/diagnostics.go:149–157`).
- XDS conversion clones nested stats, filters resource names and appends visible recently changed objects (`pkg/api/diagnostics.go:163–194`).
- Process conversion appends permitted deployer errors (`pkg/api/diagnostics.go:202–212`).
- Conflict conversion builds a new listener slice (`pkg/api/diagnostics.go:229–238`).

These operations can introduce spare capacity after an exact-length source copy. `visibleNames` can specifically retain information about a hidden population.

There are also different concrete types on the two sides of conversion. For example, `*health.XDSRejectsEvidence` becomes `*api.XDSEvidence`, whose unexported embedded `xdsPlain` carries the converted fields (`pkg/api/diagnostics.go:40–51,165–194`).

The design does not establish whether the typed copier runs before or after those transformations.

**Required change:** Define the invariant on the **final converted evidence**. Either:

1. Finish filtering and linking, then recursively copy the resulting concrete evidence types at exact length.
2. Make each typed conversion responsible for exact-length allocation, including every newly constructed or filtered nested slice.

The capacity test must inspect evidence as well, including fields reached through the unexported embedded types. It should not inherit the production walk's exception.

Include a case where several inaccessible Envoy resource names are removed and one remains.

### 20. P3 · architecture — The proposed evidence completeness test has no enumerable source of types

**`design.md:157,241,310`; `pkg/health/evidence.go:304–350`**

The design says a reflection test will fail when `health.DecodeEvidence` knows an evidence type without a copier.

`DecodeEvidence` is a function containing a switch over evidence kind strings. Go reflection on the function exposes its signature. It cannot enumerate the switch cases or their concrete return types.

A handwritten table containing today's evidence types would test the known entries, but adding a new decoder case without updating that table would leave the test green.

There is a second distinction here. The decoder's concrete types and the API's transformed evidence types are different, as seen in finding 19.

**Suggested change:** Specify an actual completeness mechanism. A small source-level test that enumerates decoder cases is one option. A shared, enumerable decoder registration table is another, although that entails more production change.

Alternatively, retain a manual fixture table and explicitly describe the guarantee as coverage of registered fixtures, with unsupported types withheld at runtime.

The latter is reasonable for these issues. The design should avoid claiming automatic detection it cannot provide.

### 21. P3 · correctness — Unknown evidence withholding has no acceptance case or complete result contract

**`design.md:131,157,249–254`; `pkg/api/findings.go:180–198,324–335`**

Withholding an unsupported concrete type is a sensible failure mode. Its interaction with the existing finding result remains underspecified.

Today:

- `findingRow` sets `EvidenceRestricted`, replaces detail text and selects the restricted timestamp when evidence dependencies are unavailable.
- `findingDetail` assigns evidence and suggested fix together when the row permits them.
- Unknown concrete evidence falls through `wireEvidence` unchanged (`pkg/api/diagnostics.go:243`).

R3 says an unsupported type is withheld with `EvidenceRestricted` set. It does not say whether the accompanying detail, timestamp and suggested fix follow the existing restricted-row behavior.

It also needs to distinguish an unsupported Go implementation from `*health.RawEvidence`. The latter is a known concrete carrier for unknown encoded evidence kinds (`pkg/health/evidence.go:292–302,350`) and is explicitly included in the copying plan.

Finally, criterion 1 requires JSON equivalence even though the proposed unsupported-type behavior deliberately differs from HTTP.

**Suggested change:** Add a test with an otherwise permitted, custom `health.Evidence` implementation. Specify:

- Which fields are withheld or replaced.
- Whether the finding list and detail row retain consistent restriction flags.
- That the HTTP representation remains unchanged.
- That this case is an explicit exception to JSON equivalence.

Add a separate `RawEvidence` case with an unknown kind and mutable bytes, verifying the intended supported-carrier behavior.

### 22. P3 · correctness — The blocked-write shutdown test needs a synchronization point

**`design.md:266–272`; `pkg/audit/audit.go:187–209`**

Criterion 12 calls for a deterministic check that `Run` has not returned after cancellation.

A sink-entry channel establishes that `EmitSync` reached its write. Cancellation by itself does not establish that `Run` has processed cancellation and reached the shutdown barrier.

An implementation missing the final synchronization could pass an immediate non-blocking assertion because the `Run` goroutine has not yet been scheduled.

**Suggested change:** Establish that shutdown has progressed to the barrier while the sink remains blocked, then check that `Run` cannot finish. A package-private synchronization hook or an appropriately controlled concurrency test would suffice.

This is a test detail. The lifecycle design itself is sound.

## 3. Architecture assessment

### Recursive evidence copy and withholding

**Accept the approach, subject to findings 19–21.**

The recursive copy is justified by the exported ownership contract. Examples beyond the r3 table include `FreshnessEvidence.Observed`, `.Current` and `.Since`, and `RuleReplacedEvidence.MatchIndex` (`pkg/health/own/evidence.go:39–44,117–121`).

Consequently, a type-by-type copy needs a complete inventory. The examples in §4.3 should be treated as illustrative.

Withholding unsupported Go implementations is an appropriate conservative fallback. It also permits the owner to keep the shared HTTP conversion compatible with existing extensions.

I would keep evidence permission decisions in the shared conversion and isolate the Reader-specific ownership and unsupported-type handling at the result boundary. That makes the intentional difference between HTTP and library output easier to verify.

### Capacity clipping

**Accept the invariant. Reconsider how it interacts with ownership.**

A single reflective clip is understandable given the number of nested result types. However, the design now needs to traverse the same graph for independent ownership as well.

A combined copying and normalization pass could establish all three relevant properties:

- Independent mutable memory.
- Exact visible slice lengths and capacities.
- Consistent empty representations for omitted collections.

Typed evidence handling can remain separate where the concrete wire types require it.

The relevant security property is the final returned Go value. Testing that property independently of the implementation is more valuable than testing the presence of the reflection walk.

### Fresh path memo per operation

**Accept.**

`pkg/api/paths.go:116–134` shows why a shared memo is unsafe for independently supplied publications. The proposed handler copy has a replaceable `pathMemo` pointer and no embedded synchronization primitive requiring special copy semantics (`pkg/api/handlers.go:124–150`).

The operation-local lifetime is straightforward and covers indirect path consumers as well as `RouteDetail`.

The cost is defensible for the stated snapshot-loading consumer. Phase 9's search and route-testing requirements (`docs/roadmap.md:142–153`) do not establish a requirement for cross-operation Reader caching.

I would avoid adding publication identity machinery in this release.

### Smaller request adapter

**Accept.**

The design uses the existing mechanisms coherently:

- `withAuthzState` installs fresh request-associated state (`pkg/api/authz.go:290–304`).
- `newView` receives the adapter and obtains the masked audit note (`pkg/api/visible.go:89–102`).
- `noteOf` tolerates the absent note (`pkg/api/audit.go:246–251`).
- `ReportAuthzError` continues recording errors in the established state (`pkg/api/authz.go:339–347`).

This addresses the original isolation requirement without migrating the decision helpers.

Criterion 8 should remain mandatory. It protects against future changes to the implicit request dependencies identified in `design.md:309`.

### Synchronous audit writer

**Approve.**

The existing `Emit` path stamps and queues records (`pkg/audit/audit.go:108–116,157–180`). The existing writer owns ID creation, handler invocation and counters (`pkg/audit/audit.go:266–278`).

The proposed shared `writeRecord` preserves that division and makes the write error available to synchronous callers.

The separate mutex, lifecycle boundary, sentinel precedence and lack of FIFO ordering are all sufficiently specified at `design.md:189–195`.

Finding 22 can be handled during test implementation.

## 4. Is 2,300 lines proportionate?

**Yes, conditionally.** The estimate is plausible for the stated guarantees, although the ownership work is still underestimated.

The table at `design.md:280–292` adds up to approximately **970 production lines and 1,300 test lines**, or 2,270 total. About 180 production lines are relocations.

| Area | Assessment |
|---|---|
| S8, ~270 lines | Proportionate. Lifecycle and concurrency tests justify the test share. |
| Reader and adapter, ~300 production lines | Proportionate for four operations, authorization adaptation, errors and isolation. |
| Evidence copying, ~220 production lines | Plausible for current evidence types. Potentially low once final wire conversion and nested allocations are covered. |
| Shared builders, ~130 changed lines | Justified by the single-filtering-path requirement. |
| Reference checks and resource mapping, ~250 production lines | Reasonable given the estimated 180 moved lines and the existing import direction. |
| API, evidence and SAR tests, ~1,100 lines | Worth retaining. These establish the central visibility and ownership guarantees. |
| Non-evidence memory ownership | Missing from the estimate as a distinct implementation and testing responsibility. |

The increase from r2 is largely explained by the stronger Go-value guarantees and their tests. Removing the explicit view-state refactor was the right scope reduction.

The most useful remaining simplification would be to settle on one ownership mechanism for ordinary result values and a typed mechanism for evidence. I would avoid accumulating independent reflection passes, decoder registration machinery and field-specific copying without first deciding which mechanism owns each guarantee.

The two-PR plan is appropriate. Neither issue requires generalizing the Reader into Phase 9's search or route-testing API.

## Recommendation

| Decision | Recommendation |
|---|---|
| **D-171** | **Changes requested.** Resolve findings 17–19 before implementation approval. Clarify the unsupported evidence contract and its test coverage. |
| **D-172** | **Approve.** Retain the proposed lifecycle and encoding design. Strengthen criterion 12 during implementation. |
| **Delivery** | Proceed with S8 independently. Revise the S5r estimate after completing the non-evidence ownership audit. |

No files changed. No tests run, as requested for this docs-only review.
## Triage

| # | P | Dimension | Verdict | Where fixed |
|---|---|---|---|---|
| 17 | P2 | correctness | accept: superseded by the JSON round trip (owner decision 2026-12-23) | design §4.3 (results decoded into fresh values share no memory with the publication), §9 criterion 3 (mutation of summary, detail and route results under `-race`), D-171 item 5 |
| 18 | P2 | correctness | accept: superseded by the JSON round trip (owner decision 2026-12-23) | design §4.3 (absent and fully hidden `omitempty` collections both decode to nil), §9 criterion 3 (re-encode), D-171 item 5 |
| 19 | P2 | correctness | accept: superseded by the JSON round trip (owner decision 2026-12-23) | design §4.3 (the final converted evidence is encoded and decoded, so every nested slice is fresh), §9 criterion 3 (one fixture per evidence kind), D-171 item 5 |
| 20 | P3 | architecture | accept: superseded | no copier inventory remains. Design §4.3 lists the decode check per type, and §9 criterion 3 covers every evidence kind by fixture, a custom Go type included. |
| 21 | P3 | correctness | accept: superseded | nothing is withheld: an unknown Go evidence type decodes as `RawEvidence` with the API's bytes (§4.3). §9 criterion 3 covers both a custom Go type and a `RawEvidence` with an unknown kind. |
| 22 | P3 | correctness | accept, applied | design §9 criterion 12 step 3 (package-private hook at the `syncMu` barrier), §10 |
