Cross-model: YES (author: anthropic/claude-opus-5-5, reviewer: openai/gpt-6.2-sol, command: codex)
Scope: design + plan r4
Dimensions: architecture, correctness
Diff: 15c2f6a..39e61f4
Timing: on time
cli: codex · resolved_model: gpt-6.2-sol · status: ok
Local file links rewritten to public links (Snellius at `39e61f4`; kgwctl at 117d76f; kgwbundle v0.2.1); text otherwise verbatim.

**Bundle library r4 review · `15c2f6a..39e61f4`**

Option A resolves the r3 ownership, attribution, and timing blockers for the deferred branches. I’d keep that scope and fix the following before implementation approval.

1. **[P1 · Correctness] Stale Deployment status can clear a finding.** An identified, unconflicted Deployment can have `generation: 2` with `status.observedGeneration: 1`. If generation 2 scales down to one replica and the previous status still reports one ready replica, 005 reads clean and can clear the recorded finding before the controller observes the change. For 021, the extractor also accepts an old `ProgressDeadlineExceeded` before checking the generation. Require current-generation status for decisions that use readiness or rollout status. The explicit `spec.replicas: 0` case can still decide from spec alone. [Design §7.2](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/docs/phases/bundle-library/design.md#L219) · [005 predicate](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/pkg/health/checks.go#L227) · [Rollout extractor](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/pkg/process/kube.go#L129)

2. **[P1 · Architecture] A custom process source can supply or erase the evidence for controller 021.** The API accepts a custom registry, and the proposed setup wiring preserves its `Process` hook. The live rollout check reads that hook’s rollout data. A source that returns no rollout can therefore produce an empty OK result even when the captured Deployment shows `ProgressDeadlineExceeded` with a ready replica. If the rewrite marks the matching Deployment as assessed, `Compare` can falsely clear 021. Require the built-in Deployment extractor for offline 021, or give other providers a `could-not-check` outcome. [Registry option](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/docs/phases/bundle-library/design.md#L120) · [Setup wiring](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/pkg/setup/setup.go#L195) · [Rollout check](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/pkg/health/process.go#L432)

3. **[P2 · Correctness] The coverage contract calls time-filtered Event lists complete.** The writer drops Events outside `Window.Since` before writing the list. An empty, valid `events.yaml` can therefore coexist with earlier Events in the same namespace. Mark a time-filtered list `Filtered`, or represent its filter explicitly in the listing domain. Add a coverage case for a list whose Events were all filtered out. [Design §5.3](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/docs/phases/bundle-library/design.md#L165) · [Event writer](https://github.com/DuncanDoyle/kgwctl/blob/117d76ff36b943d1bf68295590537e4f59012bc2/internal/bundle/collect/workloads.go#L132)

4. **[P2 · Correctness] Legacy matching establishes identity but leaves equality undefined.** A legacy 005 can match the recomputed finding by install, code, and resource, but its reason token is empty. Literal severity-plus-reason comparison then reports `changed` even when the same `not-ready` condition persists. Specify the result when severity matches and the legacy reason is unavailable. Test that case alongside legacy clearance. [Design §8.1](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/docs/phases/bundle-library/design.md#L261) · [Comparison classes](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/docs/phases/bundle-library/design.md#L314)

5. **[P2 · Architecture] Plain inputs lack a defined path to a controller decision.** Section 6.2 requires manifest selection and evidence from archive paths. Section 10 gives a changed Deployment an overlay source, and the plan requires controller 021 to decide on plain inputs. Define how a caller declares the selected install and supplies equivalent Deployment evidence through `Input.Installs` and `Observation.List`, including after an overlay replaces an observation. [Controller identification](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/docs/phases/bundle-library/design.md#L198) · [Plain observations](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/docs/phases/bundle-library/design.md#L328) · [Plan step 5](https://github.com/DuncanDoyle/snellius/blob/39e61f4359eb71a7b4a8bcb7239d8179539c6563/docs/phases/bundle-library/implementation-plan.md#L30)

`git diff --check` passed. This was a design-only review, so I ran no Go tests. The workspace is read-only, so the review is recorded here.
## Triage

| # | Finding | Dimension | Decision |
|---|---|---|---|
| 1 | Stale Deployment status can clear | correctness | accept: current-generation rule (r5, r6) |
| 2 | Custom process source can erase 021 evidence | architecture | accept: built-in source only, else could not check (r5) |
| 3 | Time-filtered Event lists called complete | correctness | accept: Filtered with Since (r5) |
| 4 | Legacy match equality undefined | correctness | accept: maps to UndecidedOffline (r6) |
| 5 | Plain-input path undefined | architecture | accept (r5) |
