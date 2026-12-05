# Sub-phase B.1 complete — Structured evidence for the controller decisions

Kind: planned (D-160, owner-approved 2026-12-05; the exported `offline.Rejection`, `offline.Domain` and `Input.Rejections` approved the same day)
Base: `5f49716` · Brief: `phase-B.1-brief.md` · Design: `design.md` §6.4

## Outcome
- frombundle classifies each archive path once, over all its records, and emits structured rejections. Assembly derives coverage notes, list completeness and conflict claims from them. Nothing parses note text, and no synthetic observation carries a signal.
- KGWUI-005 and the controller case of KGWUI-021 decide when the evidence domain of the selected controller Deployment is clean. That domain is its reads, the Deployment copies and requested reads of its namespace, and the manifest gaps that could hide a copy. Gaps outside it stay in coverage.
- The guarantee covers kgwctl's ten built-in collectors at `80e9817`. A bundle with any other collector reads "could not check" for both.
- A check with no enabled branch does not run offline.
- Fixture sweep: `bounded-manifest`, `cut-manifest` and `v0.1.1` read "could not check"; every other `writer/*` fixture decides, including `outside-bound`.

## Reviews
- Design: `reviews/B.1-design-codex.md`, six rounds; the last found no way for the built-in collectors to hide a Deployment response without a rejection.
- Implementation: `reviews/B.1-codex.md`, three rounds; no P1 or P2 left. Codex found no realistic path under D-159 to a false "cleared offline".

## Deferred
- Q10 (P3): a regression test that the per-path rejection scan stays lazy. Behaviour is covered; only performance is untested.

## Waivers
none
