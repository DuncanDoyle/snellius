Reviewer: codex (gpt-6.3-astra)
Scope: design r7 with owner answers (45c7823)
Cross-model: yes

# Design review r7 — approve for implementation

**D-171 (Reader)** and **D-172 (EmitSync)** are ready for implementation. Both round 6 findings are resolved. The named-get scan addition matches production SAR semantics.

I found one new P3 test gap and no P1 or P2 findings.

References to `design.md` below are to `docs/phases/api-seams/design.md`.

## 1. Round 6 findings

| # | Rank | Dimension | Verdict | Evidence |
|---|---|---|---|---|
| 28 | P2 | Correctness | **Resolved** | `design.md:97–99,287,375`, `docs/decisions.md:2051`. The view validates the object before accepting a prefetched population answer. The acceptance criterion exercises overlong references in both a finding's resource and its basis through production SAR. The owner acknowledged the HTTP behaviour correction. |
| 29 | P2 | Correctness | **Resolved** | `design.md:183–191,292–294`, `docs/decisions.md:2053`. Exact lookup of `"kind"` in `map[string]json.RawMessage` prevents `"Kind"` from selecting a different schema. The regression fixture exercises the original collision and requires raw payload preservation. |

Both changes address the underlying mechanisms identified in round 6.

## 2. Named-get scan verification

**The proposed adapter reproduces the production authorization decisions.**

The relevant design provisions are `design.md:66–75,81–95,117–119,286`.

| Question | Scan off | Scan on | Production source |
|---|---|---|---|
| Population | List | List, then named get on denial | `pkg/auth/sar/authorizer.go:175–180,188–205` |
| Named object | List, then named get on denial | Same | `pkg/auth/sar/authorizer.go:182–205` |
| Explicit list | List only | List only | `pkg/auth/sar/authorizer.go:244–259` |
| Prefetched population | List only during prefetch | List only during prefetch | `pkg/auth/sar/batch.go:13–18,66–76` |

The fallback occurs only on a successful list check returning denial. A list error terminates the decision, and a list allow avoids the get. The shared reference validation and normalization in §4.2 also apply before the fallback.

### How `ListScanner` affects the view

There is an important distinction between the two execution paths.

**Production SAR** implements both `BatchAuthorizer` and `ListScanner`.

- `pkg/api/visible.go:95–99` initializes the prefetched list table and sets `listFinal` to the inverse of `NamedGetScan()`.
- `pkg/auth/sar/batch.go:93–94` reports the configured scan setting.
- `pkg/api/visible.go:206–210` consumes a prefetched allow immediately. A prefetched denial is final only when `listFinal` is true.

Consequently, with scanning enabled, a prefetched denial falls through to `decide`, which reaches `AuthorizeErr` and its named-get fallback.

**The Reader adapter** implements `ListScanner` without `BatchAuthorizer`. The view therefore never consults its `ListScanner` implementation during construction. It has no prefetched answers, and population decisions go directly through the adapter.

| Prefetched production answer | Scan | Production outcome | Reader outcome |
|---|---|---|---|
| Allow | Either | Allow after object validation | List allows |
| Deny | Off | Deny | List denies |
| Deny | On | Fall through to population authorization | List denies, then get |
| No answer | Either | Direct population authorization | Direct population authorization |

The resulting decisions agree for the authority model covered by D-171. The adapter's `ListScanner` implementation is currently redundant but accurately reports its semantics.

### Prefetch optimizations

I also checked the places where a prefetched denial affects subsequent work.

- `pkg/api/visible.go:197–202,715–737` can omit a denied resource's basis from the next prefetch round. With scanning enabled, a resource admitted by named get can still have its basis checked directly.
- `pkg/api/visible.go:424–426` guards the dependency-table denial optimization with `listFinal`.
- `pkg/api/visible.go:350–365` preserves explicit list semantics independently of named-get fallback.

These optimizations do not introduce a conflicting population decision.

Criterion 2 covers both scan settings and compares against production SAR with fresh checker and cache state. The get-only authority in criterion 1 provides the relevant distinguishing grant.

## 3. New findings

### 30. P3 · Correctness — Missing regression case for a null evidence discriminator

**Evidence:** `design.md:185,190,295`; `pkg/health/evidence.go:305–350`.

The new contract requires a non-string `kind` to produce `ErrEncoding`. Criterion 3 tests a numeric discriminator.

Go's `encoding/json` treats JSON `null` specially when unmarshalling into a string. It returns no error and leaves the destination unchanged.

Consequently, an implementation that extracts the exact raw member and simply unmarshals it into a zero-valued string would accept:

```json
{"kind":null,"diagnostic":"example"}
```

It could then return `RawEvidence` with an empty discriminator.

**Why it matters:** Such an implementation would pass the proposed numeric-discriminator and case-collision fixtures while violating the explicit non-string contract.

**Recommendation:** Add a `kind: null` fixture requiring `ErrEncoding` and no result. Keep the existing behaviour for an entirely null evidence value, which is a separate representation.

This is a test gap. The design already specifies the required behaviour clearly enough to implement it.

## 4. Architecture and audit assessment

| Area | Assessment |
|---|---|
| Shared filtering path | Accept. The four reads retain the existing view and shared builders. |
| Named-get scan | Accept. The immutable Reader option matches the server configuration and decision semantics. |
| Reference validation | Accept. The prefetched-answer correction closes the round 6 discrepancy. |
| Evidence decoding | Accept. Exact discriminator dispatch resolves the collision. |
| JSON round trip | Accept. The ownership and wire-visibility guarantees remain intact. |
| `EmitSync` | Accept. Shared encoding, error propagation, independent shutdown synchronization and draining semantics remain consistent with D-172. |

For S8, `design.md:225–231` remains compatible with the existing enqueue, drain and write paths in `pkg/audit/audit.go:168–211,266–286`.

I found no new P1–P3 architecture findings or audit findings.

## 5. Recommendation

| Decision | Recommendation |
|---|---|
| **D-171** | Approve for implementation. Include finding 30 in the evidence tests. |
| **D-172** | Approve for implementation. |
| **Delivery** | Proceed with the owner's approved two-PR sequence, S8 first. |

**No further design review round is needed.**

Verification was limited to static design and source review. No tests were run. No files were edited.
## Triage

| # | P | Dimension | Verdict | Where fixed |
|---|---|---|---|---|
| 30 | P3 | correctness | accepted, null `kind` fixture | design §9 criterion 3 (`kind: null` returns `ErrEncoding`; whole-null evidence unchanged) |
