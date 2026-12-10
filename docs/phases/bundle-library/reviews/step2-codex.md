Cross-model: YES (author: anthropic/claude-opus-5-5, reviewer: openai/gpt-6.2-sol, command: codex)
Scope: bundle library step 2 (internal/cachefacts, offline wiring names) + two fix rounds
Dimensions: correctness, architecture
Diff: 65c1648..efdd085 (review), efdd085..9e29500 (re-review), 9e29500..fd412d1 (re-review 2)
Timing: on time
cli: codex · resolved_model: gpt-6.2-sol · status: ok (three runs)
Local file links rewritten to public links at `fa9c916`; text otherwise verbatim.

## Review

Step 2 preserves the live transforms and the #79 fix by inspection. It adds all three requested wiring names. The downstream build compatibility claim has one exception.

1. **P1 · correctness — Existing positional `cache.Access` literals fail to compile.** `cache.Access{true, "", false}` compiled against the three-field struct at the base commit. The alias now resolves to a four-field struct, so the same code fails with “too few values in struct literal.” This is separate from the `go vet` warnings for positional literals of types such as `cache.CRDMeta`, which still compile. The required `Access.NotCollected` field and full positional-literal compatibility cannot both be preserved with this struct. [cache.go:38](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/cache.go#L38) · [internal/cachefacts/fingerprint.go:15](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/internal/cachefacts/fingerprint.go#L15)

2. **P2 · architecture — Plain-object workload selection is still missing from the shared boundary.** Design §3 includes Pod and Deployment selection in `internal/cachefacts`. The live path still applies those selectors only through LIST and WATCH options. Step 3 has to apply the detector’s selectors to plain objects or use a broader population. That can change KGWUI-005’s Pod detail when a captured Pod matches the Deployment’s selector but falls outside the detector’s Pod selector. Keep the informer wiring and `podSet` in `pkg/cache`. Share the selection rule for plain objects while applying the offline conflict rules before selecting evidence. [design.md:56](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/docs/phases/bundle-library/design.md#L56) · [cache.go:392](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/cache.go#L392) · [install.go:124](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/install/install.go#L124)

3. **P2 · architecture — The alias exposes `cache.KindPrint.Add` as an undocumented public method.** The method was private before the move and has no caller outside `internal/cachefacts`. Because `cache.KindPrint` is an alias, downstream callers can now invoke it. That exceeds the plan’s documented wiring surface. The shared `Printer.Add` already accepts plain Kubernetes objects. [internal/cachefacts/fingerprint.go:31](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/internal/cachefacts/fingerprint.go#L31) · [pkg/cache/fingerprint.go:11](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/fingerprint.go#L11) · [implementation-plan.md:12](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/docs/phases/bundle-library/implementation-plan.md#L12)

4. **P3 · correctness — The goldens leave denied and failed access JSON untested.** Both fixtures contain only `{"ok":true}` access entries. They cover successful snapshot bytes in cluster-wide and scoped modes, but a regression in the moved `error` or `denied` JSON tags could pass both. The two fixture scopes are proportionate to the parity requirement. A focused serialization assertion for denied and failed entries would close the gap without a third golden. [golden_test.go:51](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/golden_test.go#L51) · [internal/cachefacts/fingerprint.go:15](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/internal/cachefacts/fingerprint.go#L15)

The Service, EndpointSlice, Event and CRD projections and fingerprint calculation match the base code. Both snapshot paths still use the same single-read walk, and the #79 regression tests are unchanged. `AccessAvailability` mapping and the web label are outside step 2. `git diff --check` passed. The build, vet, lint, test and benchmark results are the author’s reported results.
## Re-review (fix round 1)

**#2, #3, and #4 are resolved. No P1 or P2 findings.** The live LIST and WATCH behavior matches `efdd085` by inspection.

**P3 · Correctness · The new parity test can miss a shared selector regression.** Both sides use `LabelSelector`, so a valid rewrite such as changing `tier!=canary` to `tier=canary` would change which Pods are selected on both sides and still pass the comparison. The test exercises LIST through `ListOnce`. Its coverage does not extend to the WATCH callbacks. [selection_test.go:29](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/selection_test.go#L29) · [selection_test.go:51](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/selection_test.go#L51) · [selection_test.go:64](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/selection_test.go#L64)

- **#2** `Selection` parses the same selector strings the live callbacks send and matches plain objects by namespace and any configured selector. Live UID deduplication remains in `walk`. [selection.go:34](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/internal/cachefacts/selection.go#L34) · [cache.go:666](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/cache.go#L666)
- **#3** `KindPrint.Add` became a package-private function. The alias gains no method, and the count and hash updates are identical. [fingerprint.go:26](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/internal/cachefacts/fingerprint.go#L26)
- **#4** `TestAccessJSON` asserts the exact wire output for failed and denied access, along with success, zero value, and `notCollected`. [golden_test.go:22](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/golden_test.go#L22)

All four live callbacks still send `sel.String()` verbatim through the helper. Namespace normalization retains the same copy, empty-name removal, sort, and deduplication. An empty result still gives one cluster-wide scope. [selection.go:12](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/internal/cachefacts/selection.go#L12) · [cache.go:392](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/cache.go#L392) · [cache.go:452](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/cache.go#L452)

`git diff --check` passed. Build, lint, and test results are from the author.
## Re-review (fix round 2)

**Prior P3 resolved.** The hand-written expected object names independently anchor the LIST and `Selection` comparison in both namespace configurations. A shared `tier!=canary` → `tier=canary` rewrite now fails the expected-name assertion even when both paths agree. [selection_test.go:51](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/selection_test.go#L51) · [selection_test.go:96](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/selection_test.go#L96)

**New P3 · Correctness.** The comment “LIST stands for both” overstates WATCH coverage. The test exercises the shared selector helper through LIST. If either WATCH callback stopped assigning `ListOptions.LabelSelector`, this test would still pass. [selection_test.go:21](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/selection_test.go#L21) · [cache.go:400](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/cache.go#L400) · [cache.go:421](https://github.com/DuncanDoyle/snellius/blob/fa9c9165be6548677b3343c74e8b75f20054fc0b/pkg/cache/cache.go#L421)

No P1 or P2 findings. `git diff --check` passed. Test gates and mutation results were reported by the author.
## Triage

| # | Finding | Dimension | Decision |
|---|---|---|---|
| 1 | Positional `cache.Access` literals no longer compile | correctness | reject: adding a struct field is an additive change under Go module rules, and design §4.3 requires `Access.NotCollected`; positional literals of another package's struct already draw a `go vet` warning |
| 2 | Plain-object Pod and Deployment selection not shared | architecture | accept: `cachefacts.Selection`, live LIST/WATCH options from one helper ([`9e29500`](https://github.com/DuncanDoyle/snellius/commit/9e29500f15fa00b216dbb4eb64ebae2fa68417ba)) |
| 3 | `cache.KindPrint.Add` exposed through the alias | architecture | accept: package function instead of a method ([`92a3027`](https://github.com/DuncanDoyle/snellius/commit/92a302768560b5ce7146672527e421ad514325d0)) |
| 4 | Denied and failed access JSON untested | correctness | accept: `TestAccessJSON` ([`21b3fe0`](https://github.com/DuncanDoyle/snellius/commit/21b3fe051c43d2f91d0c7cd0ed79458b5ca83782)) |
| r2-1 | Parity test cannot catch a shared selector regression | correctness | accept: hand-written expected objects ([`fd412d1`](https://github.com/DuncanDoyle/snellius/commit/fd412d1ffbbd643210d71fcf4a351c24bfa87be3)) |
| r3-1 | Test comment overstates WATCH coverage | correctness | accept: comment says LIST only ([`fa9c916`](https://github.com/DuncanDoyle/snellius/commit/fa9c9165be6548677b3343c74e8b75f20054fc0b)); WATCH option building is unchanged by this step |
