Reviewer: codex (gpt-6.3-astra)
Scope: design r5 (f5c2fb9)
Cross-model: yes

# Design review r5 — changes requested

**D-171 (Reader)** — The round-trip architecture is sound, and r5 resolves all three round 4 findings. I found one remaining P2 correctness issue concerning equivalence when authorization fails across multiple installs, and one P3 acceptance-test issue.

**D-172 (EmitSync)** — Approve for implementation independently.

No P1 findings. I would retain the owner's JSON round-trip decision.

References to `design.md` below are to `docs/phases/api-seams/design.md`.

## 1. Round 4 findings

| # | Rank | Dimension | Verdict | Evidence |
|---|---|---|---|---|
| 23 | P2 | Correctness | **Resolved** | `design.md:140–144`, `docs/decisions.md:2053`. The guarantee now concerns independence from hidden source entries. Ordinary decoder allocation and spare capacity are explicitly permitted. |
| 24 | P2 | Correctness | **Resolved** | `design.md:102–104,168–174,272–274`, `docs/decisions.md:2053`. The contract distinguishes recognized wire schemas, unknown kinds, incompatible representations and unsupported extensions of recognized kinds. The acceptance cases exercise each distinction. |
| 25 | P3 | Correctness | **Resolved** | `design.md:268–271`. Builder round-trip equality, normalized HTTP equivalence and direct response-body equality are separate assertions. The normalization is independent of evidence decoding. One test implementation detail remains in finding 27. |

All three corrections address the substance of the previous review. None requires revisiting the choice of serialization mechanism.

## 2. Round-trip verification

### 2.1 Encoding and HTTP response shapes

`pkg/api/handlers.go:168–173` uses `json.NewEncoder(w).Encode(v)`, with default options. The proposed `encodeResult` at `design.md:138` matches that call.

This preserves:

- Default HTML escaping, including `<`, `>` and `&`.
- Default compact output and the encoder's trailing newline.
- Struct field ordering, JSON tags and `omitempty` behavior.
- Existing custom marshalers.

`noteReturned(w, v)` records audit information before encoding. The commit wrapper buffers and forwards the response bytes without re-encoding them (`pkg/api/commit.go:258–270`).

The four success responses have the following shapes.

| Operation | HTTP response | Reader result | Assessment |
|---|---|---|---|
| InstallSummary | `[]InstallSummary` | One `InstallSummary` | Identical entry encoding after extraction. |
| Findings | `Page[FindingRow]` | `[]FindingRow` | Identical row encoding after joining pages and removing page metadata. |
| FindingDetail | `FindingDetail` with paginated `Affected` | `FindingDetail` with complete `Affected` | Direct equality for a single page. Multiple pages require reconstruction. |
| RouteDetail | `RouteDetail` | `RouteDetail` | Direct body equality. |

Source locations are `pkg/api/handlers.go:340–366`, `pkg/api/findings.go:239–245,305–335` and `pkg/api/details.go:509–598`.

Neither detail endpoint adds another success envelope.

**Conclusion:** The shared encoder is sufficient. The design correctly distinguishes the encoding of a value from the shape of the complete endpoint response.

### 2.2 Result types

| Result or component | Round-trip assessment |
|---|---|
| `InstallSummary` | Concrete fields, controller-name slices, readiness, scope, health counts, features and timestamps decode normally. |
| `FindingRow` | Concrete fields, optional linked reference and timestamp decode normally. |
| `FindingDetail` | The existing custom decoder handles the evidence interface. Remaining fields use concrete representations. |
| `Page[LinkedRef]` | Concrete generic instantiation. Items, totals, cursors and timestamps survive decoding. |
| `NextStep`, `SuggestedFix` | Concrete strings, booleans, linked references and slices. |
| `RouteDetail` | The reachable DTOs support ordinary decoding. Dynamic filter configuration needs `UseNumber`. |

Relevant definitions are in `pkg/api/types.go:16–39`, `pkg/api/diag_types.go:13–56` and `pkg/api/explore_types.go:34–37,102–113,424–512`.

The custom marshaler on `computed.Path` (`pkg/computed/delegation.go:347–348`) is outside the result graph. Route detail exposes its own DTOs.

I found no missing decoder for the current built-in result representations.

### 2.3 Evidence interface and converted evidence

The existing decoding sequence is appropriate.

1. `(*FindingDetail).UnmarshalJSON`, `pkg/api/diagnostics.go:134–145`, extracts evidence into `json.RawMessage`.
2. `decodeEvidence`, `pkg/api/diagnostics.go:114–130`, delegates to `health.DecodeEvidence`.
3. `health.DecodeEvidence`, `pkg/health/evidence.go:305–350`, selects the concrete type by the JSON discriminator.
4. The API decoder substitutes the three linked-reference representations.

The complete dispatch is as follows.

| Wire discriminator constant | Reader evidence type |
|---|---|
| `EvidenceProcess` | `*health.ProcessEvidence` |
| `EvidenceVersionSkew` | `*health.VersionSkewEvidence` |
| `EvidenceXDSRejects` | `*api.XDSEvidence` |
| `EvidenceProxyStats` | `*health.ProxyStatsEvidence` |
| `EvidenceFreshness` | `*health.FreshnessEvidence` |
| `EvidenceRefs` | `*health.RefsEvidence` |
| `EvidenceRuleReplaced` | `*api.RuleEvidence` |
| `EvidenceListenerConflict` | `*api.ConflictEvidence` |
| `EvidenceStatusProgress` | `*health.StatusProgressEvidence` |
| `EvidenceEndpoints` | `*health.EndpointsEvidence` |
| `EvidenceWithheld` | `*health.WithheldEvidence` |
| Unknown string discriminator | `*health.RawEvidence` |
| Absent or JSON null | `nil` |

There are eleven recognized discriminators. The three converted API types reuse existing discriminators.

#### Converted API types

| Type | Evidence |
|---|---|
| `XDSEvidence` | `pkg/api/diagnostics.go:40–60,163–195`. The outer `RecentlyChanged` field wins over the embedded field and retains linked references. |
| `RuleEvidence` | `pkg/api/diagnostics.go:62–81,218–228`. The outer `Policy` pointer retains the linked representation. |
| `ConflictEvidence` | `pkg/api/diagnostics.go:83–110,229–237`. The outer `Others` slice retains linked owners and listener fields. |

The embedded plain types are non-pointer structs. The decoder can populate their exported fields. Field selection favors the outer fields that carry the API-specific information.

The preliminary health decode also succeeds for these representations. `LinkedRef` embeds `objects.Ref` (`pkg/api/explore_types.go:34–37`), allowing the health decoder to consume the reference fields while ignoring the link.

For the built-in output representations, the converted evidence can therefore re-encode to the same bytes.

#### Unknown and custom evidence

The revised contract at `design.md:168–174` matches the existing decoder.

- An unknown string discriminator produces `RawEvidence`, which copies the encoded payload and returns it through `MarshalJSON` (`pkg/health/evidence.go:293–302,350`).
- A recognized discriminator selects its existing schema.
- A custom implementation extending a recognized schema can lose additional fields. R5 explicitly excludes that guarantee.
- An incompatible discriminator or field representation that causes decoding to fail produces `ErrEncoding` under the proposal.

The raw fallback preserves the payload after the API encoder has applied its compaction and escaping. It does not promise to reproduce a custom marshaler's original whitespace.

That is the right boundary for this API.

### 2.4 Go typing and ownership

`FilterDTO.Config` is the material change in dynamic Go typing (`pkg/api/explore_types.go:507–512`).

| Source value | Reader value |
|---|---|
| Integer, including above 2^53 | `json.Number` with encoded digits |
| Floating-point number | `json.Number` with encoded representation |
| Object | `map[string]any` |
| Array | `[]any` |
| String | `string` |
| Boolean | `bool` |
| JSON null | `nil` |

The caller loses the original numeric Go type and application-specific dynamic container types. It gains predictable JSON types and exact numeric digits without an intermediate `float64` conversion.

The proposed exported comment at `design.md:146–153` documents this correctly.

`FindingDetail.UnmarshalJSON` internally calls `json.Unmarshal`, which does not inherit the outer decoder's `UseNumber` setting. This is safe for the current concrete evidence schemas and raw fallback.

The complete round trip also establishes the important ownership properties:

- `EndpointsEvidence.Routes` and internal reference-grouping fields decode to zero values.
- Omitted collections cannot disclose whether their source was absent or entirely filtered.
- Pointers, maps, slices and raw evidence bytes are newly allocated.
- Decoder spare capacity depends on the visible representation.
- Mutation of a returned value cannot mutate the publication through those fields.

**I found no proposed successful result path that bypasses encoding.** This depends on following `design.md:138` literally and decoding the complete final result into a zero-valued destination, after building the affected page, evidence, fixes, commands and linked references.

Authority errors and sentinel errors remain separate error paths, as required.

## 3. New findings

### 26. P2 · Correctness — Single-install reads and `/installs` have different authorization failure scopes

**Evidence:** `design.md:25–27,113,133,224,246,266–267,287`; `docs/decisions.md:2052–2054`; `pkg/api/handlers.go:340–366,379–400`; `pkg/api/visible.go:664–676`; `pkg/api/commit.go:111–115,183`.

The HTTP install endpoint creates one view, iterates every install and builds every summary. An authorization error recorded while processing any install causes the commit wrapper to replace the entire response with a 503.

The proposed `Reader.InstallSummary` builds only the requested install's summary.

Consider a publication containing two installs:

- Install A has a controller deployment in namespace `a`.
- Install B has a controller deployment in namespace `b`.
- The authority permits the relevant reads in `a`, denies full read and returns an error when asked to list Deployments in `b`.

The outcomes are different.

| Operation | Outcome |
|---|---|
| HTTP `/installs` | Authorization failure while processing B. The complete response becomes 503. |
| `Reader.InstallSummary(..., "A", ...)` | A can be built successfully. No question about B's deployment is necessary. |

The shared builder does not eliminate this difference. The difference arises from the enclosing operation's scope.

**Why it matters:** The design promises both that a Reader result corresponds to what the HTTP API shows and that authorization failures produce an error instead of a partial result. The proposed equivalence and error criteria do not define what should happen when an unrelated install causes the HTTP failure.

A single-install fixture would miss this discrepancy.

**Recommendation:** Define the failure boundary explicitly and add a two-install acceptance case.

I recommend limiting error equivalence to authorization questions required by the requested Reader operation. A successful individual summary should match its entry whenever `/installs` succeeds. An unrelated install's authorization failure should not prevent a program from reading the requested install.

If the owner requires literal endpoint-wide failure equivalence, the Reader must evaluate the other installs too, with the corresponding cost.

This is a contract decision for D-171. It does not require changing the round-trip mechanism.

### 27. P3 · Correctness — HTTP normalization needs matching canonicalization on the Reader side

**Evidence:** `design.md:268–271`; `pkg/api/types.go:16–39`; `pkg/api/diag_types.go:13–37`.

Criterion 3.2 specifies generic decoding with `UseNumber` and re-encoding with sorted keys on the HTTP side.

The Reader's typed encoding uses struct declaration order. The generic HTTP representation uses sorted map keys.

For example, `FindingRow` begins with `id`, `code`, `slug`, `severity` in declaration order. A generic map re-encoding orders those keys alphabetically.

Consequently, a byte comparison between the typed Reader encoding and the generically normalized HTTP encoding can fail for equivalent results.

**Why it matters:** The acceptance test can reject correct implementations or encourage an ad hoc relaxation of the comparison. The latter risks weakening the intended numeric and evidence checks.

**Recommendation:** Specify that criterion 3.2 applies the same generic canonicalization to both sides, with envelope extraction and page reconstruction performed only on the HTTP side.

Alternatively, compare the two generic decoded trees with `UseNumber` on both sides.

Keep criteria 3.1 and 3.3 as literal byte comparisons. Those assertions already provide independent protection against lossy decoding and encoder drift.

## 4. Architecture assessment

| Area | Assessment |
|---|---|
| JSON round trip | **Accept.** Establishes the visibility and ownership guarantees without recursive copying. |
| Shared builders | **Accept.** Preserves a single filtering path. Finding 26 concerns the surrounding operation's scope. |
| Authority adapter | **Accept within D-171's documented scope.** The default SAR behavior, named-get scan limitation and downstream object-level policy limitation are explicit. |
| `internal/authref` | **Accept.** Shared validation and resource mapping preserve the dependency direction and avoid duplicated authorization rules. |
| Fresh path memo | **Accept.** Necessary for independent publications that can share memo keys. |
| `json.Number` | **Accept.** The public documentation now describes the concrete dynamic types. |
| Evidence compatibility | **Accept.** The revised wire-schema contract matches the existing decoder. |
| `EmitSync` | **Accept.** The shared writer, separate shutdown mutex and lifecycle semantics fit the existing logger. |

The later MCP and AI-assisted diagnosis work in `docs/roadmap.md:240–255` makes the visibility guarantee particularly important. The serialization boundary is a good fit for those consumers. I would retain the documented limitation concerning downstream object-level authorization and revisit it when those consumers' authorization models are designed.

For S8, the proposed `writeRecord` extraction preserves the existing `slog` encoding and fixed attribute ordering (`pkg/audit/audit.go:266–286`). The shutdown barrier remains independent of the enqueue mutex (`pkg/audit/audit.go:168–181,187–211`). The draining boundary, disabled-level precedence and blocked-write test are sufficiently specified at `design.md:206–212,289–296`.

I found no new architecture findings at P1–P3.

## 5. Recommendation

| Decision | Recommendation |
|---|---|
| **D-171** | **Changes requested.** Settle the multi-install authorization failure boundary and clarify test canonicalization. |
| **D-172** | **Approve for implementation.** |
| **Delivery** | Proceed with S8 independently as proposed. Retain the r5 Reader architecture. |

The remaining changes are localized to the equivalence contract and acceptance criteria. I would not reopen the serialization decision, introduce recursive copying, expand the authority interface or add another evidence decoder.

**Verification:** Static design and source review only. No tests were run. No files were edited.
## Triage

| # | P | Dimension | Verdict | Where fixed |
|---|---|---|---|---|
| 26 | P2 | correctness | accepted, recommendation taken | design §4.3 (equivalence contract and failure scope), §9 criterion 9 (two-install case), §15 question 8, D-171 item 4 |
| 27 | P3 | correctness | accepted | design §9 criterion 3.2 (same generic canonicalisation on both sides, envelope and pages only on the HTTP side), 3.1 and 3.3 stay literal |
