Reviewer: codex (gpt-6.3-astra)
Scope: design r1 (e6cc569)
Cross-model: yes

## Design review — changes requested

I found **two P1s, five P2s and three P3s**. The most important issue is that returning the existing Go result types can expose information that the HTTP API never serializes. The proposed JSON equivalence tests would miss it.

The overall direction of D-171 and D-172 is sound. I would resolve the following before approving implementation.

## P1

### 1. P1 · correctness — Finding evidence exposes hidden route identities

**`docs/phases/api-seams/design.md:105,171`**

`wireEvidence` returns the original evidence for types without a dedicated conversion (`pkg/api/diagnostics.go:163–244`). That includes `*health.EndpointsEvidence`, whose exported `Routes` field is explicitly excluded from JSON (`pkg/health/evidence.go:266–277`).

KGWUI-023 populates that slice with routes referencing the affected Service port (`pkg/health/endpoints.go:139–166`). A caller permitted to see the Service finding can inspect `FindingDetail.Evidence.(*health.EndpointsEvidence).Routes` directly, including route identities withheld from the affected-object list.

The HTTP response never contains this field. Comparing marshalled JSON will report equivalence even when the Reader leaks it.

**Required change:** Make the shared evidence conversion produce a safe Go value, copying endpoint evidence and clearing `Routes`. Audit the other returned types for equivalent serialization-only protections. Add a direct Go-field assertion with a visible Service and hidden referring route.

### 2. P1 · correctness — The documented snapshot constructor panics with a nil catalog

**`docs/phases/api-seams/design.md:112–116,174`**

The design explicitly recommends `sar.NewKinds(Model.Served, nil)` and says the implementation moves unchanged.

`pkg/app/kinds_sar.go:80–81` calls `s.catalog()` unconditionally inside `All()`. Moving it unchanged makes the recommended snapshot usage panic on its first full-read resource-set lookup.

**Required change:** Normalize a nil callback to one returning a zero-value `kinds.Catalog`, or handle nil explicitly in `All`. The zero catalog already has the desired unknown-group semantics.

## P2

### 3. P2 · architecture — The Authority contract cannot reproduce every existing secure-mode policy

**`docs/phases/api-seams/design.md:51–72,151`**

The design models default SAR semantics. The existing HTTP API also supports `api.Narrowed`, which independently intersects base and policy decisions for population membership, named access, list access and full read (`pkg/api/authz.go:363–399`, `pkg/api/visible.go:214–237,284–304,360`).

For example, a downstream policy can permit listing a kind while denying a particular object. The proposed adapter treats a successful `MayList` as sufficient for both population membership and named access. `MayGet` cannot veto it.

Consequently, a program implementing the same list and get permissions can see an object withheld by the HTTP deployment.

**Required change:** Decide whether equivalence covers the existing downstream policy model. If it does, provide an independent object-level restriction or population decision. Otherwise explicitly constrain the equivalence guarantee to authorities representable by the proposed interface, including in D-171.

### 4. P2 · correctness — The adapter omits production SAR’s resource validation

**`docs/phases/api-seams/design.md:63–72,208`**

Production SAR rejects unmapped kinds, overlong names and invalid namespaces for namespaced object checks. It also normalizes cluster-scoped resources to an empty namespace (`pkg/auth/sar/authorizer.go:188–237`).

The proposed adapter forwards the raw group-kind and namespace. In particular, a namespaced reference without a namespace becomes a cluster-wide `MayList` question, which can succeed where production SAR rejects the reference.

The proposed equivalence suite uses the adapter on both sides, so it cannot detect this difference.

**Required change:** Specify which layer owns these checks and normalization. Make the production-SAR comparison in §14 an acceptance criterion, including unmapped kinds, malformed references and cluster-scoped resources.

### 5. P2 · correctness — Route detail must share the route-kind gate

**`docs/phases/api-seams/design.md:145,149`**

The HTTP handler checks `explore.IsDetailRoute` before opening the object (`pkg/api/details.go:509–522`). That predicate accepts only four Gateway API route kinds (`pkg/explore/explore.go:528–534`).

`detail.open` performs generic detail admission. It does not enforce that the object is a route. The new Reader accepts an arbitrary `objects.Ref`.

Leaving the route-kind check with HTTP path handling would allow the library to attempt route decoding on an admitted non-route object that the route endpoint rejects.

**Required change:** Put the group-kind gate inside `routeDetailOf`, before `open`. Test an admitted Gateway, an unsupported route kind and a valid kind in the wrong group against both entry points.

### 6. P2 · architecture — The synthetic request inherits unrelated request state

**`docs/phases/api-seams/design.md:151,207`**

`withAuthzState` replaces the authorization bookkeeping while retaining the supplied context (`pkg/api/authz.go:290–300`). `newView` independently retrieves the audit note from that context (`pkg/api/visible.go:89–92`).

A Reader invoked with an existing API request context can therefore inherit its mutable audit note. `detail.open` calls `noteSubject`, which writes into that note (`pkg/api/details.go:139–142`, `pkg/api/audit.go:246–259`). Nested reads can overwrite the enclosing request’s audit subject, and concurrent reads can share mutable state.

The assertion that the internal request carries only the caller context and fresh authorization state overlooks this dependency.

**Required change:** Explicitly isolate Reader audit bookkeeping while preserving cancellation and deadlines. Prefer constructing a view with explicit authorization state and an optional audit observer, keeping the request adapter at the compatibility boundary. At minimum, mask the inherited audit note and test nested and concurrent reads.

### 7. P2 · correctness — Finding detail’s shared function cannot deliver the specified affected list in one call

**`docs/phases/api-seams/design.md:105,144`**

The proposed `findingDetailOf(..., cursor)` retains HTTP pagination. `pageAffected` always passes the fixed `affectedLimit` to `pageRefs` (`pkg/api/findings.go:432–438`).

An empty cursor therefore yields only the first page. The design specifies every visible affected object in one page but gives no implementation step for obtaining that result.

Repeatedly invoking the entire detail builder would also repeat evidence, fix and next-step construction.

**Required change:** Separate shared detail construction and authorized affected-reference selection from page slicing, or parameterize the shared pagination limit. Exercise a finding with more than `affectedLimit` visible objects and hidden objects interspersed.

## P3

### 8. P3 · architecture — Paging through an already materialized finding list adds quadratic work

**`docs/phases/api-seams/design.md:143–147,167`**

`diagnose.Index.Page` builds the complete matching-position slice on every call (`pkg/diagnose/index.go:376–384,407–415`). Repeating that operation for every `explore.MaxLimit` page incurs approximately `O(n² / MaxLimit)` work for an unfiltered list.

The Reader already holds the projected findings and needs every row. It gains nothing from constructing and decoding intermediate cursors.

**Suggested change:** Call the existing `Page` once with `max(1, len(fs))`, then share the row-building loop with the handler. This also reduces the chance of list assembly drifting between entry points.

### 9. P3 · correctness — Two negative acceptance assertions conflict with existing HTTP behavior

**`docs/phases/api-seams/design.md:172`**

- `installHeader` permits Deployment-derived fields through population access and permits class-only install details through GatewayClass listing. Hidden readiness is represented by `ReadinessUnknown` (`pkg/api/handlers.go:379–403`).
- Route details preserve backend references written in a readable route, including the referenced name, even when backend state is unavailable (`pkg/api/details.go:742–758`).

The blanket assertion that every hidden name is absent from marshalled output would incorrectly reject an existing legitimate route response. Lack of a direct get grant also does not necessarily mean the controller is unreadable.

**Suggested change:** Assert denied derived information separately from references disclosed by readable source objects. Include list-only Deployment access and a class-only install.

### 10. P3 · correctness — Audit acceptance coverage omits the synchronous write’s concurrency and lifecycle guarantees

**`docs/phases/api-seams/design.md:130,175`**

The design promises synchronous operation without `Run`, serialization against queued writes and consistent accounting. The acceptance criteria cover encoding, sink failure and disabled levels only.

The existing logger has a stopped state, asynchronous queue draining and separate stamping and ID generation (`pkg/audit/audit.go:108–116,157–180,187–206,266–280`). These are precisely where the two paths could diverge.

**Suggested change:** Add acceptance cases for writing without `Run`, concurrent `EmitSync` and `Run` writes, request-ID propagation, caller-supplied stamps and behavior after shutdown. Specify whether a stopped logger still accepts synchronous writes.

## Compatibility and roadmap assessment

- **Existing exported names:** I found no direct naming or signature collision. Keeping the request-bound authorization interfaces intact and adding distinct `May*` methods is compatible. Moving the unexported SAR resource-set implementation is also reasonable.
- **Shared filtering:** Extracting the install, finding-detail and route-detail builders is the right boundary. The finding-list implementation should share row assembly as well. The shared install builder must retain the timestamp suppression at `pkg/api/handlers.go:349–357`, which protects information about hidden cluster changes.
- **Audit:** D-172’s shared `writeRecord` design fits the existing logger. I would keep it independent of the Reader work.
- **Later phases:** Secure-mode projection is a reasonable initial scope. Bundle mode explicitly anticipates its own offline authorization model, making the Authority expressiveness issue worth settling now. Phase 9 does not require adding speculative search or route-testing methods to this release.

**Recommendation:** Revise D-171 and the acceptance criteria before implementation. D-172 can proceed independently once its lifecycle semantics are explicit.

No files changed. No tests run, as requested for this docs-only review.
## Triage

| # | P | Dimension | Verdict | Where fixed |
|---|---|---|---|---|
| 1 | P1 | correctness | accepted | design §4.3 (Go-value audit, evidence copies, reflection test), §9 criterion 3, D-171 item 5 |
| 2 | P1 | correctness | accepted | design §4.4 (nil catalog acts as zero catalog), §9 criterion 9, D-171 item 7 |
| 3 | P2 | architecture | accepted, option a | design §4.1 (guarantee limited to what `Authority` expresses), §15 question 2 (option b), D-171 item 2 |
| 4 | P2 | correctness | accepted | design §3, §4.2 (`internal/authref` owns the checks), §9 criterion 2, D-171 item 3 |
| 5 | P2 | correctness | accepted | design §5 (gate inside `routeDetailOf`), §9 criterion 4, D-171 item 6 |
| 6 | P2 | architecture | accepted | design §5 (explicit authz state and audit observer, masked context), §9 criterion 7, D-171 item 6 |
| 7 | P2 | correctness | accepted | design §5 (affected selection apart from paging), §9 criterion 5 |
| 8 | P3 | architecture | accepted | design §5 (one `Page` call, shared `findingRows`) |
| 9 | P3 | correctness | accepted | design §9 criterion 6 |
| 10 | P3 | correctness | accepted | design §4.5 (lifecycle, `ErrStopped`), §9 criterion 10, D-172 |
