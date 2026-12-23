Reviewer: codex (gpt-6.3-astra)
Scope: design r6 (a7e4b60)
Cross-model: yes

# Design review r6 — changes requested

**D-171 (Reader)** — Both round 5 findings are resolved. The JSON round-trip architecture is sound. I found two new P2 correctness issues involving production SAR equivalence and custom evidence decoding.

**D-172 (EmitSync)** — Approve for implementation independently.

No P1 findings. I would retain the owner's serialization decision.

References to `design.md` below are to `docs/phases/api-seams/design.md`.

## 1. Round 5 findings

| # | Rank | Dimension | Verdict | Evidence |
|---|---|---|---|---|
| 26 | P2 | Correctness | **Resolved** | `design.md:130–135,294–295,357`, `docs/decisions.md:2052`. The contract explicitly limits failure equivalence to the questions required by the requested operation. The two-install fixture exercises both successful and failing individual reads. |
| 27 | P3 | Correctness | **Resolved** | `design.md:275–278`. Both representations undergo identical generic canonicalization with `UseNumber`. Envelope extraction and page reconstruction apply only to HTTP. The other two assertions retain literal byte equality. |

The corrections address the substance of both findings.

## 2. Round-trip verification

### 2.1 Encoding and HTTP response shapes

`pkg/api/handlers.go:168–173` uses `json.NewEncoder(w).Encode(v)`. The proposed shared `encodeResult` at `design.md:145` matches that call.

This preserves:

- Default HTML escaping, including `<`, `>` and `&`.
- Compact output and the encoder's trailing newline.
- Struct field ordering, JSON tags and `omitempty`.
- Existing custom marshalers.

`noteReturned(w, v)` records audit information before encoding. The commit wrapper forwards the buffered bytes without re-encoding them (`pkg/api/commit.go:258–270`).

| Operation | HTTP success response | Reader result | Comparison |
|---|---|---|---|
| InstallSummary | `[]InstallSummary` | One `InstallSummary` | Extract the matching entry. |
| Findings | `Page[FindingRow]` | `[]FindingRow` | Join pages and remove page metadata. |
| FindingDetail | `FindingDetail` with paginated `Affected` | `FindingDetail` with complete `Affected` | Direct equality for one page. Reconstruct multiple pages. |
| RouteDetail | `RouteDetail` | `RouteDetail` | Direct body equality. |

Sources are `pkg/api/handlers.go:340–366`, `pkg/api/findings.go:209–245,283–335` and `pkg/api/details.go:509–598`.

Neither detail endpoint adds another success envelope.

**Conclusion:** The proposed encoder matches HTTP. Criterion 3 now correctly distinguishes literal encoding equality from endpoint equivalence.

### 2.2 Result types

| Result or component | Assessment |
|---|---|
| `InstallSummary` | Concrete fields, controller names, scope, readiness, health counts, features and timestamps decode normally. |
| `FindingRow` | Concrete fields, optional linked reference and timestamp decode normally. |
| `FindingDetail` | Its existing custom decoder handles the evidence interface. Remaining fields use concrete representations. |
| `Page[LinkedRef]` | Concrete generic instantiation. Items, totals, cursors and timestamps survive decoding. |
| `NextStep`, `SuggestedFix` | Concrete strings, booleans, linked references and slices. |
| `RouteDetail` | Reachable DTOs support ordinary decoding. Dynamic filter configuration requires `UseNumber`. |

Relevant definitions are in `pkg/api/types.go:16–39`, `pkg/api/diag_types.go:13–56` and `pkg/api/explore_types.go:34–37,102–113,424–512`.

The custom marshaler on `computed.Path` is outside the result graph. Route detail exposes its own DTOs.

I found no missing decoder for the current built-in result representations.

### 2.3 Evidence and converted evidence

The existing decoding sequence is appropriate for the built-in schemas.

1. `(*FindingDetail).UnmarshalJSON`, `pkg/api/diagnostics.go:134–145`, extracts evidence into `json.RawMessage`.
2. `decodeEvidence`, `pkg/api/diagnostics.go:114–130`, delegates to `health.DecodeEvidence`.
3. `health.DecodeEvidence`, `pkg/health/evidence.go:305–350`, selects the concrete type by discriminator.
4. The API decoder substitutes the three linked-reference representations.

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
| Unknown string discriminator | `*health.RawEvidence`, subject to finding 29 |
| Absent or JSON null | `nil` |

There are eleven recognized discriminators. The three converted API types reuse existing discriminators.

#### Converted API types

| Type | Evidence |
|---|---|
| `XDSEvidence` | `pkg/api/diagnostics.go:40–60,163–195`. The outer `RecentlyChanged` field retains linked references. |
| `RuleEvidence` | `pkg/api/diagnostics.go:62–81,218–228`. The outer `Policy` pointer retains the linked representation. |
| `ConflictEvidence` | `pkg/api/diagnostics.go:83–110,229–237`. The outer `Others` slice retains linked owners and listener fields. |

The embedded plain types are non-pointer structs. The decoder can populate their exported fields. Field selection favors the outer fields carrying the API-specific information.

The preliminary health decode also succeeds for these representations. `LinkedRef` embeds `objects.Ref` (`pkg/api/explore_types.go:34–37`), allowing the health decoder to consume the reference fields while ignoring the link.

For the built-in output representations, the converted evidence can therefore re-encode to the same bytes.

#### Unknown and custom evidence

`RawEvidence` copies the encoded payload and returns it through `MarshalJSON` (`pkg/health/evidence.go:293–302,350`). The initial API encoding has already applied compaction and escaping.

The documented exception for custom implementations extending recognized schemas is appropriate. One additional discriminator collision remains in finding 29.

### 2.4 Go typing and ownership

`FilterDTO.Config` is the material change in dynamic Go typing (`pkg/api/explore_types.go:507–512`, `pkg/api/details.go:720–723`).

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

The proposed exported comment at `design.md:153–160` describes this correctly.

`FindingDetail.UnmarshalJSON` internally calls `json.Unmarshal`, which does not inherit the outer decoder's `UseNumber` setting. This is safe for the current concrete evidence schemas and raw fallback.

The complete round trip also establishes the intended ownership properties:

- `EndpointsEvidence.Routes` and internal reference-grouping fields decode to zero values.
- Omitted collections cannot disclose whether their source was absent or entirely filtered.
- Pointers, maps, slices and raw evidence bytes are newly allocated.
- Decoder spare capacity depends on the visible representation.
- Mutation of a returned value cannot mutate the publication through those fields.

**I found no proposed successful result path that bypasses encoding.** This depends on following `design.md:145` literally and decoding the complete final result into a zero-valued destination, after building the affected page, evidence, fixes, commands and linked references.

Authority errors and sentinel errors remain separate error paths, as required.

## 3. New findings

### 28. P2 · Correctness — Production SAR prefetch can bypass object-name validation

**Evidence:** `design.md:75,81–95,274`; `pkg/api/visible.go:105–108,112–133,146–159,205–210,715–737`; `pkg/auth/sar/authorizer.go:188–201`; `pkg/auth/sar/batch.go:66–76`; `pkg/health/rollup.go:56–75,90–103`.

The design assumes that production SAR and the adapter reject the same invalid references before asking permission questions.

That holds for direct object authorization. It does not hold for every population decision made by the production view.

The production path works as follows.

1. `prefetchFindings` collects population references.
2. `prefetch` turns each reference into a `ListQuery`, discarding the object name.
3. `sar.Authorizer.ResolveLists` checks the kind and namespace through `listAttrs`. It has no object name to validate.
4. `view.member` accepts an affirmative prefetched list answer directly, bypassing `Authorizer.authorize` and its 253-byte name check.

The proposed Reader adapter does not implement `BatchAuthorizer`, so its population decisions always pass through the object checks.

Consider a projecting caller with list access to a namespace and a finding whose resource has a 254-byte name.

| Path | Population decision |
|---|---|
| Direct `sar.Authorizer` | Denied by the name-length check. |
| Production HTTP view with prefetched list allow | Admitted through `view.member`. |
| Proposed Reader | Denied by `internal/authref`. |

The discrepancy can also affect derived results. An overlong reference in a finding's basis can change whether that finding contributes to the projected report.

**Why it matters:** D-171 promises equivalent filtering for supported authorities. Criterion 2 explicitly includes overlong names, but comparing direct authorizer answers will pass while missing the enclosing view's behavior.

This discrepancy exists in the current production path. Moving the checks into `internal/authref` alone does not resolve it.

**Recommendation:** Apply the relevant object validation before accepting a prefetched population answer, and exercise an overlong reference through a real projected finding fixture with production SAR serving HTTP.

The owner should explicitly acknowledge the resulting correction to existing HTTP behavior. Alternatively, limit the equivalence contract to well-formed publication references and document the exception. I prefer consistent validation.

### 29. P2 · Correctness — An unknown wire kind can still select a recognized evidence schema

**Evidence:** `design.md:102–104,175–179,279–281`; `docs/decisions.md:2053`; `pkg/health/evidence.go:305–350`; `pkg/api/diagnostics.go:114–145`.

The new evidence contract promises raw payload preservation for a custom type using its own unknown string kind.

The existing decoder extracts the discriminator through a struct field:

```go
var tag struct {
    Kind string `json:"kind"`
}
if err := json.Unmarshal(b, &tag); err != nil {
    return nil, err
}
```

Go's `encoding/json` accepts case-insensitive matches for struct field names. Multiple matching members are processed in input order.

A custom evidence implementation can therefore produce this valid JSON:

```json
{
  "kind": "acme.example/diagnostic",
  "Kind": "process",
  "diagnostic": "additional evidence"
}
```

The exact `kind` member is an unknown discriminator. The distinct `Kind` member is an application-specific field.

The existing decoder processes both members into `tag.Kind`. The second value wins, selecting `*health.ProcessEvidence`. Its decoder ignores `diagnostic`, and re-encoding produces the recognized process representation.

The proposed Reader consequently loses the custom payload without returning `ErrEncoding`.

**Why it matters:** This falls outside the documented unsupported case. The custom evidence uses its own unknown wire kind and still loses data. The HTTP handler transmits the original payload, so both raw preservation and byte equivalence fail.

**Recommendation:** Define the discriminator unambiguously.

Either:

- Dispatch on the exact JSON member `kind`, preserving unknown payloads through `RawEvidence`.
- Explicitly exclude ambiguous discriminator representations, including case-insensitive collisions, and return `ErrEncoding` for them.

Add a custom evidence fixture containing both `kind` and `Kind`. Retain the existing recognized-kind extension test.

This requires a localized adjustment to discriminator handling or its supported-input contract. It does not require replacing the round trip or introducing recursive copying.

## 4. Architecture assessment

| Area | Assessment |
|---|---|
| JSON round trip | **Accept.** Establishes the intended visibility and ownership guarantees for built-in results. |
| Shared builders | **Accept.** Preserves a single filtering path. |
| Authority adapter | **Accept in direction.** Finding 28 requires reconciliation with production prefetch behavior. |
| `internal/authref` | **Accept.** Appropriate dependency boundary, provided validation covers the relevant decision paths. |
| Per-operation failure scope | **Accept.** The contract and two-install acceptance case now agree. |
| Fresh path memo | **Accept.** Necessary for independent publications that share memo keys. |
| `json.Number` | **Accept.** The proposed public documentation describes the dynamic types correctly. |
| Evidence compatibility | **Changes requested.** Address finding 29. |
| `EmitSync` | **Accept.** The shared writer, separate shutdown mutex and lifecycle semantics fit the existing logger. |

The later MCP and AI-assisted diagnosis work in `docs/roadmap.md:240–255` reinforces the importance of consistent filtering and faithful evidence delivery. I would retain the documented limitation concerning downstream object-level authorization.

For S8, the proposed `writeRecord` extraction preserves the existing `slog` encoding and fixed attribute ordering (`pkg/audit/audit.go:266–286`). The shutdown barrier remains independent of the enqueue mutex (`pkg/audit/audit.go:168–181,187–211`). The draining boundary, disabled-level precedence and blocked-write test are sufficiently specified at `design.md:213–219,297–304`.

I found no new P1–P3 architecture findings or audit findings.

## 5. Recommendation

| Decision | Recommendation |
|---|---|
| **D-171** | **Changes requested.** Resolve production prefetch validation and the custom discriminator collision. |
| **D-172** | **Approve for implementation.** |
| **Delivery** | Proceed with S8 independently as proposed. Retain the r6 Reader architecture. |

Both remaining issues are localized. I would keep the owner's JSON round-trip decision, the four exported reads, the authority interface and the shared-builder approach.

**Verification:** Static design and source review only. No tests were run. No files were edited.
## Triage

| # | P | Dimension | Verdict | Where fixed |
|---|---|---|---|---|
| 28 | P2 | correctness | accepted, consistent validation | design §4.2 (object checks before a prefetched answer, stated as a correction of existing HTTP behaviour), §9 criterion 2 (overlong ref in a real projected finding with production SAR serving HTTP), §10, §15 question 9, D-171 item 3 |
| 29 | P2 | correctness | accepted, exact `kind` member | design §4.3 (`health.DecodeEvidence` reads the exact `"kind"` key from `map[string]json.RawMessage`), §9 criterion 3 (`kind` plus `Kind` fixture, recognised-kind extension test kept), §10, D-171 item 5 |
