Cross-model: YES (author: anthropic/claude-opus-5-5, reviewer: openai/gpt-6.2-sol, command: codex)
Scope: design + plan r7
Dimensions: architecture, correctness
Diff: c1b0234..6f6d63d
Timing: on time
cli: codex · resolved_model: gpt-6.2-sol · status: ok
Local file links rewritten to public links (Snellius at `6f6d63d`; kgwctl at 117d76f; kgwbundle v0.2.1); text otherwise verbatim.

- **Install detection with overlays — Partly resolved.** Detection now uses the read copy, so an overlay that removes the controller selector label cannot make a detected install disappear. The fallback covers an overlay-only Deployment and a change in detection outcome. It still leaves a selected install without a required result when both copies exist and both fail detection, since neither fallback condition applies. [design.md:207](https://github.com/DuncanDoyle/snellius/blob/6f6d63d78d003ba582f80cfdd6cf2afd49b27cd6/docs/phases/bundle-library/design.md#L207) · [design.md:213](https://github.com/DuncanDoyle/snellius/blob/6f6d63d78d003ba582f80cfdd6cf2afd49b27cd6/docs/phases/bundle-library/design.md#L213) · [D-152](https://github.com/DuncanDoyle/snellius/blob/6f6d63d78d003ba582f80cfdd6cf2afd49b27cd6/docs/decisions.md#L1936)
- **Events record status versus validation — Resolved.** Record status is mapped first. A denied record yields `Denied`, and failed, timed-out, or dropped records yield `Failed`. Only a usable record proceeds to decoding and item validation, where failure yields `NotCollected` and discards all items. A valid list remains `Filtered` with `Since` set. The plan and D-152 agree. [design.md:175](https://github.com/DuncanDoyle/snellius/blob/6f6d63d78d003ba582f80cfdd6cf2afd49b27cd6/docs/phases/bundle-library/design.md#L175) · [design.md:181](https://github.com/DuncanDoyle/snellius/blob/6f6d63d78d003ba582f80cfdd6cf2afd49b27cd6/docs/phases/bundle-library/design.md#L181) · [implementation-plan.md:29](https://github.com/DuncanDoyle/snellius/blob/6f6d63d78d003ba582f80cfdd6cf2afd49b27cd6/docs/phases/bundle-library/implementation-plan.md#L29) · [D-152](https://github.com/DuncanDoyle/snellius/blob/6f6d63d78d003ba582f80cfdd6cf2afd49b27cd6/docs/decisions.md#L1935)

**New P2 · Correctness — The overlay-only result has no defined install ID.** R7 requires a result entry for a selected overlay-only Deployment, but read-only detection produces no engine install for it. The next paragraph requires the engine’s ID, and the engine permits detector-defined IDs. The design needs a fallback identity for that result and a rule for how `Options.Pinned` matches it. [design.md:128](https://github.com/DuncanDoyle/snellius/blob/6f6d63d78d003ba582f80cfdd6cf2afd49b27cd6/docs/phases/bundle-library/design.md#L128) · [design.md:213](https://github.com/DuncanDoyle/snellius/blob/6f6d63d78d003ba582f80cfdd6cf2afd49b27cd6/docs/phases/bundle-library/design.md#L213) · [design.md:215](https://github.com/DuncanDoyle/snellius/blob/6f6d63d78d003ba582f80cfdd6cf2afd49b27cd6/docs/phases/bundle-library/design.md#L215) · [install.go:48](https://github.com/DuncanDoyle/snellius/blob/6f6d63d78d003ba582f80cfdd6cf2afd49b27cd6/pkg/install/install.go#L48)

**Ready for owner approval apart from §17? No.**
## Triage

| # | Finding | Dimension | Decision |
|---|---|---|---|
| 1 | Both copies fail detection | correctness | accept: overlays removed from v0.10.0 (r8) |
| 2 | Overlay-only result has no install ID | correctness | accept: overlays removed (r8) |
