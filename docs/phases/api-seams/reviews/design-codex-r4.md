Reviewer: codex (gpt-6.3-astra)
Scope: design r4 (0931fa7)
Cross-model: yes

# Design review r4 — changes requested

**D-171 (Reader)** — One more design revision before implementation approval. The JSON round trip is a sound replacement for the recursive copying proposed in r3. Two parts of its stated contract exceed what the proposed mechanism guarantees.

**D-172 (EmitSync)** — Approve for implementation independently.

I found three new findings, two P2 and one P3. No P1 findings.

## 1. Round 3 findings

References to `design.md` below are to `docs/phases/api-seams/design.md`.

| # | Rank | Dimension | Verdict | Evidence |
|---|---|---|---|---|
| 17 | P2 | Correctness | **Resolved** | `design.md:137–145,259`. Decoding the complete result into a fresh value removes publication aliases in headers, route rules, filter configuration and evidence. The mutation test covers all three relevant result families. |
| 18 | P2 | Correctness | **Resolved** | `design.md:139–143`. An absent and a fully filtered `omitempty` collection produce the same JSON and decode into the same zero value. This removes the observable nil distinction. |
| 19 | P2 | Correctness | **Moot** | `design.md:137–143,253–259`. Filtering and wire conversion precede decoding. The decoder allocates from the visible representation, so the capacity of a source collection cannot disclose its hidden population. The stronger capacity promise needs correction in finding 23. |
| 20 | P3 | Architecture | **Moot** | `design.md:147–158,256`. There is no recursive evidence copier whose completeness needs proving. The remaining decoder inventory corresponds to the existing dispatch in `pkg/health/evidence.go:315–350` and `pkg/api/diagnostics.go:114–130`. |
| 21 | P3 | Correctness | **Moot** | `design.md:156–160,256`. The withholding mechanism is gone. Unknown wire kinds have an existing raw representation and explicit acceptance cases. The distinction between an unknown Go type and an unknown wire kind matters in finding 24. |
| 22 | P3 | Correctness | **Resolved** | `design.md:272–278`. The barrier hook establishes that shutdown reached the synchronization point before the test checks that `Run` has not returned. |

All six original concerns are addressed or superseded. I would retain the owner's round-trip decision.

## 2. Round-trip verification

### 2.1 Encoding and HTTP response shapes

`pkg/api/handlers.go:168–173` uses `json.NewEncoder(w).Encode(v)`. It does not configure indentation or disable HTML escaping. `pkg/api/commit.go:258–270` buffers and forwards the response bytes without re-encoding them.

The proposed shared `encodeResult` at `design.md:137` therefore matches the existing JSON encoder, including default HTML escaping and the trailing newline.

The distinction is between identical **encoding** and identical **response bodies**.

| Operation | Actual HTTP encoding | Reader encoding | Assessment |
|---|---|---|---|
| InstallSummary | `[]InstallSummary`, `pkg/api/handlers.go:352–366` | One `InstallSummary` | Same entry encoding, without the enclosing array. |
| Findings | `Page[FindingRow]`, `pkg/api/findings.go:239–245` | `[]FindingRow` across all pages | Same row encoding, without page metadata or cursors. |
| FindingDetail | `FindingDetail` with a paginated `Affected`, `pkg/api/findings.go:312–335` | `FindingDetail` with all affected entries | Same shape and encoding, with deliberately different pagination when more than one page exists. |
| RouteDetail | `RouteDetail`, `pkg/api/details.go:509–598` | `RouteDetail` | Direct body equivalence is achievable. |

There is no additional success envelope on either detail endpoint.

The shared encoder is appropriate. The acceptance criterion needs to distinguish these four comparisons, as discussed in finding 25.

### 2.2 Result types

| Result or component | Assessment |
|---|---|
| `InstallSummary` | Decodes into the existing concrete fields. Header pointers and controller-name slices are newly allocated. |
| `FindingRow` | Concrete fields, including linked references and timestamps, decode normally. |
| `FindingDetail` | Its custom decoder handles the evidence interface. The remaining fields use concrete DTOs. |
| `RouteDetail` | The reachable DTOs support ordinary JSON decoding. The dynamic filter configuration needs `UseNumber`. |
| `Page[LinkedRef]` | Concrete generic instantiation. Pagination metadata survives when present. |
| `SuggestedFix`, `NextStep` | Concrete fields. No additional decoder is needed. |

Relevant definitions are in `pkg/api/types.go:16–35`, `pkg/api/diag_types.go:13–56` and `pkg/api/explore_types.go:34–37,102–113,424–512`.

The important implementation condition is that decoding starts with a **zero-valued destination**. Decoding back into the builder's existing value would invalidate the ownership and omitted-field guarantees. The design already specifies a fresh value.

### 2.3 Evidence decoding

The existing decoding chain is suitable for the built-in evidence.

1. `(*FindingDetail).UnmarshalJSON`, `pkg/api/diagnostics.go:134–145`, extracts evidence as `json.RawMessage`.
2. `decodeEvidence`, `pkg/api/diagnostics.go:114–130`, calls `health.DecodeEvidence`.
3. `health.DecodeEvidence`, `pkg/health/evidence.go:305–350`, selects the concrete type by the JSON `kind` discriminator.
4. The API decoder substitutes its three linked-reference variants where required.

#### Health evidence kinds

| Wire kind, identified by constant | Result type |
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
| Unknown wire kind | `*health.RawEvidence` |
| Absent or JSON null | `nil` |

There are eleven recognized wire kinds. The three API variants reuse existing discriminators.

#### Converted API evidence

I agree with r4's assessment of the embedded structs.

- **XDSEvidence** — `pkg/api/diagnostics.go:40–60,163–195`. The outer `RecentlyChanged` field wins over the embedded field. Its linked references survive decoding.
- **RuleEvidence** — `pkg/api/diagnostics.go:62–81,218–228`. The outer `Policy` pointer wins and retains the link.
- **ConflictEvidence** — `pkg/api/diagnostics.go:83–110,229–237`. The outer `Others` slice wins and retains linked owners.

The embedded plain types are non-pointer structs. The JSON decoder can populate their exported fields. The additional API linking information survives the second decode.

The preliminary health decode also works for these representations. `LinkedRef` embeds `objects.Ref` (`pkg/api/explore_types.go:34–37`), so the health decoder can consume the reference fields while ignoring the additional link.

For the existing built-in output representations, I found no missing evidence decoder or converted field that prevents the proposed round trip.

The raw fallback has a narrower contract than r4 claims. See finding 24.

### 2.4 Go typing and ownership

`UseNumber` is the appropriate choice for `FilterDTO.Config`.

`pkg/api/explore_types.go:507–512` defines this as `map[string]any`. The route decoder copies unstructured configuration into that map at `pkg/objects/httproute.go:241`, using the recursive copy at `pkg/objects/decoder.go:74–91`.

After the round trip, callers receive the standard JSON dynamic types.

| Original dynamic value | Reader value |
|---|---|
| Integer, including values above 2^53 | `json.Number` with the encoded digits |
| Floating-point number | `json.Number` with the encoded representation |
| Object | `map[string]any` |
| Array | `[]any` |
| String, boolean, null | `string`, `bool`, `nil` |

The caller loses the original numeric Go type and any application-specific concrete container types. It gains a predictable representation and avoids the precision loss of decoding arbitrary numbers through `float64`.

`FindingDetail.UnmarshalJSON` internally calls `json.Unmarshal`, which does not inherit the outer decoder's `UseNumber` setting. That is harmless for the present concrete evidence fields and raw fallback. A future dynamic evidence field would need explicit consideration.

I found no proposed successful result path that bypasses encoding. Provided the implementation round-trips the **complete final result**, this includes affected entries, linked evidence, fixes, commands and nested filter configuration. Authority errors and the exported sentinel errors remain separate error paths, as required.

The round trip also correctly removes `EndpointsEvidence.Routes` and the internal reference-grouping fields. It eliminates the need for the separate recursive publication-memory audit from r3.

## 3. New findings

### 23. P2 · Correctness — JSON decoding does not guarantee zero spare slice capacity

**Evidence:** `design.md:139–143`; `docs/decisions.md:2053`; `pkg/health/evidence.go:350`.

D-171 explicitly promises **“no spare slice capacity.”** The proposed decoder does not establish that property.

`encoding/json` grows destination slices as it decodes arrays. A freshly decoded slice can have `cap(s) > len(s)`. A three-element array, for example, can decode into a slice with capacity four.

The raw evidence fallback independently uses:

```go
append(json.RawMessage(nil), b...)
```

That allocation may also have spare capacity.

**Why it matters:** The design's proposed implementation cannot establish the literal guarantee in D-171. The security objective is nevertheless satisfied because these allocations depend on the serialized visible data. They do not inherit storage or capacity from the filtered source collections.

**Recommendation:** Amend D-171 item 5 and `design.md:141` to guarantee that slice storage and capacity are independent of hidden source entries. Allow ordinary decoder allocation behavior.

Do not reintroduce a recursive capacity-clipping pass. It would restore complexity the owner deliberately removed without improving the stated visibility objective.

### 24. P2 · Correctness — An unknown Go evidence type does not necessarily decode as RawEvidence

**Evidence:** `design.md:153–158,256`; `pkg/health/evidence.go:11–15,305–350`; `pkg/api/diagnostics.go:114–145,163–244`.

The design claims that evidence of **any other Go type** decodes as `*health.RawEvidence`.

The decoder never receives the original Go type. It dispatches exclusively on the JSON discriminator.

Consider a custom evidence implementation that produces:

```json
{"kind":"process","extra":"visible diagnostic"}
```

`wireEvidence` passes an unrecognized concrete implementation through its default path. HTTP can emit that JSON. `health.DecodeEvidence` recognizes `"process"` and decodes it into `ProcessEvidence`, silently discarding the additional field. The operation can succeed while re-encoding different information.

There are other distinctions:

- An unknown string discriminator produces `RawEvidence`.
- JSON null becomes nil.
- An incompatible discriminator representation can produce a decoding error.
- A recognized discriminator with an incompatible field representation can also produce a decoding error.

**Why it matters:** The proposed guarantee of byte-preserving decoding for arbitrary evidence is broader than the existing public evidence interface and decoder support. A successful decode alone does not establish preservation of every visible field.

**Recommendation:** Define the supported contract in terms of wire kinds and schemas.

- Recognized kinds use their existing supported wire schemas.
- Unknown string kinds preserve the raw payload.
- Unsupported representations return `ErrEncoding` where decoding fails.
- Explicitly decide whether a custom implementation reusing a recognized kind with additional fields is unsupported or must be preserved.

Add an acceptance case for a custom type using an existing discriminator with an extra field. The existing unknown-kind fixture does not exercise this case.

I would keep the existing decoder and document the supported schemas if preserving arbitrary extensions is outside the requirement.

### 25. P3 · Correctness — The byte-equivalence acceptance criterion compares different response shapes

**Evidence:** `design.md:131–137,252–256,263`; `pkg/api/handlers.go:352–366`; `pkg/api/findings.go:239–245,312–335`.

Criterion 3 requires every Reader result to re-encode to the same bytes the API wrote.

That cannot literally hold for an individual summary against the `/installs` array, a finding slice against a `Page[FindingRow]`, or an unpaginated finding detail against an HTTP detail containing a cursor.

Criterion 1 already recognizes the normalization requirement, but criterion 3 does not specify how to preserve its byte-level assertion after normalization.

**Why it matters:** An implementation can either fail the stated test despite producing correct results or weaken the assertion by decoding both sides into general JSON values. The latter can conceal numeric changes and other round-trip differences.

**Recommendation:** Separate the assertions.

1. Compare the shared builder's encoded final Reader result with its decoded-and-re-encoded bytes.
2. Independently compare Reader results with HTTP results after extracting the install entry, joining finding pages and reconstructing the complete affected page.
3. Retain direct response-body byte equality for route detail and finding detail cases that need no pagination normalization.

Keep test-side normalization independent of the Reader's evidence decoder so that a lossy decoder cannot make both sides agree accidentally.

## 4. Architecture assessment

| Area | Assessment |
|---|---|
| JSON round trip | **Accept.** It establishes the important ownership and omitted-field guarantees with substantially less maintenance than recursive copying. |
| Shared builders | **Accept.** The proposed extraction preserves one filtering path and leaves HTTP transport concerns in the handlers. |
| Authority adapter | **Accept within D-171's stated scope.** The default SAR behavior, named-get scan limitation and downstream `Narrowed` limitation remain explicit. |
| `internal/authref` | **Accept.** The dependency direction and ownership of validation remain appropriate. |
| Fresh path memo | **Accept.** Necessary for independent publications with colliding memo keys. |
| `json.Number` | **Accept.** Prefer exact numeric representation for dynamic configuration. Document the concrete type in the exported API. |
| `EmitSync` | **Accept.** The independent shutdown mutex, shared writer and error accounting fit the existing logger. |

The later MCP and agent work described in `docs/roadmap.md:240–255` makes the visibility guarantee particularly important. The narrower equivalence boundary for downstream authorization remains a documented limitation to revisit when those consumers are designed. I see no reason to expand this release's authority interface solely for those future phases.

The proposed synchronous audit path continues to use the existing `slog` handler and fixed attribute ordering (`pkg/audit/audit.go:266–286`). Its shutdown design leaves the existing non-blocking enqueue path (`pkg/audit/audit.go:168–181`) independent of a blocked synchronous sink. The strengthened shutdown test addresses the remaining r3 concern.

## 5. Recommendation

| Decision | Recommendation |
|---|---|
| **D-171** | **Changes requested.** Correct the capacity promise and define the evidence compatibility boundary before implementation approval. Clarify criterion 3 at the same time. |
| **D-172** | **Approve for implementation.** |
| **Delivery** | Proceed with S8 independently as proposed. Retain the r4 Reader architecture. |

The remaining changes are localized contract and acceptance-criteria corrections. I would not reopen the choice between JSON round-tripping and recursive copying.

**Verification:** Static design and source review only. No tests were run. No files were edited.
## Triage

| # | P | Dimension | Verdict | Where fixed |
|---|---|---|---|---|
| 23 | P2 | correctness | accepted | design §4.3 (storage and capacity independent of hidden source entries, ordinary decoder allocation, no clipping pass), D-171 item 5 |
| 24 | P2 | correctness | accepted | design §4.3 (evidence contract by wire kind and schema, reused kind with extra fields unsupported, `Reader` doc comment), §9 criterion 3 (reused-kind and bad-representation cases), D-171 item 5 |
| 25 | P3 | correctness | accepted | design §9 criterion 3 split into Reader round trip, Reader against normalised HTTP, and direct body equality, with normalisation independent of the `Reader`'s evidence decoder |
| §2.4 | n/a | architecture | accepted | `FilterDTO.Config` doc comment names the concrete types (§4.3), open question 8 closed |
