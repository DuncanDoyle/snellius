Cross-model: YES (author: anthropic/claude-opus-5-5, reviewer: openai/gpt-6.2-sol, command: codex)
Scope: design + plan r8
Dimensions: architecture, correctness
Diff: 6f6d63d..09923b1
Timing: on time
cli: codex · resolved_model: gpt-6.2-sol · status: ok
Local file links rewritten to public links (Snellius at `09923b1`; kgwctl at 117d76f; kgwbundle v0.2.1); text otherwise verbatim.

Both r7 overlay findings are resolved for `v0.10.0`. Removing overlays eliminates the detection fallback for disagreeing copies and the need to assign an install ID or match `Options.Pinned` for an overlay-only Deployment. The API, comparison rules, and planned tests contain no overlay behavior. §10 defers those decisions to kgwctl Phase 5. [r7 review](https://github.com/DuncanDoyle/snellius/blob/09923b138d5fc184a8c5da6bf143ac37a2218f3c/docs/phases/bundle-library/reviews/design-codex-r7.md) · [Design §10](https://github.com/DuncanDoyle/snellius/blob/09923b138d5fc184a8c5da6bf143ac37a2218f3c/docs/phases/bundle-library/design.md#L339)

Plain inputs still supply raw reads and declare selections through `Input.Installs`. Deduplication, conflict handling, and closed list populations require no overlay support. Plan step 3 retains the archive conflict case, and step 5 covers plain inputs. [Design §5.4](https://github.com/DuncanDoyle/snellius/blob/09923b138d5fc184a8c5da6bf143ac37a2218f3c/docs/phases/bundle-library/design.md#L180) · [Plan steps 3–5](https://github.com/DuncanDoyle/snellius/blob/09923b138d5fc184a8c5da6bf143ac37a2218f3c/docs/phases/bundle-library/implementation-plan.md#L28)

- **New P2 · Correctness.** §6.2 replaces “A read counts” with “Every observation is a read,” then names only complete-list and independent reads. D-152 also retains usable observations from incomplete lists. For a selected Deployment seen only in a usable incomplete list, the rewritten rule leaves it unclear whether the observation is enough to assess and potentially clear a recorded 005. State explicitly that at least one complete-list or independent read is required to identify the Deployment and that all usable observations still participate in conflict detection. [Design §6.2](https://github.com/DuncanDoyle/snellius/blob/09923b138d5fc184a8c5da6bf143ac37a2218f3c/docs/phases/bundle-library/design.md#L205) · [D-152](https://github.com/DuncanDoyle/snellius/blob/09923b138d5fc184a8c5da6bf143ac37a2218f3c/docs/decisions.md#L1927)

**Ready for owner approval apart from §17? No. Clarify the qualifying-read rule in §6.2 first.**
## Triage

| # | Finding | Dimension | Decision |
|---|---|---|---|
| 1 | Qualifying-read rule unclear for incomplete lists | correctness | accept: §6.2 names the qualifying reads; incomplete-list observations still count for conflicts (`e8a1517`, applied by the parent as the reviewer worded it) |
