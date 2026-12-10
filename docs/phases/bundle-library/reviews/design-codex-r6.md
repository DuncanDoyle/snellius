Cross-model: YES (author: anthropic/claude-opus-5-5, reviewer: openai/gpt-6.2-sol, command: codex)
Scope: design + plan r6
Dimensions: architecture, correctness
Diff: 5aac454..c1b0234
Timing: on time
cli: codex · resolved_model: gpt-6.2-sol · status: ok
Local file links rewritten to public links (Snellius at `c1b0234`; kgwctl at 117d76f; kgwbundle v0.2.1); text otherwise verbatim.

| r5 finding | Disposition |
|---|---|
| P1 · Missing generations pass `0 == 0` | **Resolved.** Both status-based branches require a positive Deployment generation and a matching observed generation. The explicit `spec.replicas: 0` exception remains available for 005. [design.md:235](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/design.md#L235) · [D-157](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/decisions.md#L1992) |
| P1 · An overlay can reuse stale status | **Resolved.** An overlaid Deployment cannot support an assessment or clear a recorded finding, including through the 005 scale-to-zero exception. [design.md:208](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/design.md#L208) · [design.md:211](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/design.md#L211) · [implementation-plan.md:30](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/implementation-plan.md#L30) |
| P2 · Overlay deduplication can erase the overlay marker | **Resolved.** A read and an overlay with the same UID and `resourceVersion` are retained separately, and the object remains marked overlaid. [design.md:185](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/design.md#L185) · [D-152](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/decisions.md#L1936) |
| P2 · Events member validation | **Resolved.** The list must pass kind, namespace, name, UID, and duplicate checks before it becomes `Filtered`. A member validation failure discards every item. [design.md:175](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/design.md#L175) · [implementation-plan.md:29](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/implementation-plan.md#L29) |
| P2 · Fifth diff class has no consumer mapping | **Resolved.** The API has four classes. A same-severity legacy match with no reason token maps to `UndecidedOffline`. [design.md:319](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/design.md#L319) · [design.md:334](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/design.md#L334) · [D-154](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/decisions.md#L1959) |

### New P2 findings

- **P2 · Correctness — Retaining both copies leaves install detection underspecified.** When a read and its overlay name the same complete list, both qualify under the conflict rule’s copy preference. If assembly passes an overlay that removes a controller selector label to the detector, the install can disappear before either branch reports “could not check.” Specify which copy feeds detection and how a selected overlaid install is reported when no copy is detectable. [design.md:185](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/design.md#L185) · [design.md:209](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/design.md#L209) · [pkg/install/install.go:94](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/pkg/install/install.go#L94)
- **P2 · Correctness — The Events row gives denied and failed records conflicting outcomes.** The new row includes file usability among the checks that yield `NotCollected`, while the status mapping below requires `Denied` for a denied record and `Failed` for a failed one. Apply the record-status mapping first and reserve the validation outcome for usable records that fail decode or member checks. [design.md:175](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/design.md#L175) · [design.md:181](https://github.com/DuncanDoyle/snellius/blob/c1b0234795ca2d3da14934a80add4889543498da/docs/phases/bundle-library/design.md#L181)

**Ready for owner approval apart from §17? No.**
## Triage

| # | Finding | Dimension | Decision |
|---|---|---|---|
| 1 | Install detection with read plus overlay | correctness | accept (r7); overlays removed in r8 |
| 2 | Events status vs validation outcome | correctness | accept (r7) |
