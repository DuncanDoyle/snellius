# Bundle library (E16) complete

Ships as `v0.10.0` (previous tag `v0.9.3`). Phase branch `duncandoyle/bundleLibrary`, PR #80. Base `91e7d1c`.

## What shipped
- `pkg/offline` and `pkg/offline/frombundle`: run the Snellius health checks once on a kgwctl support bundle (kgwbundle `v0.2.1`) or on plain reads, with no cluster and no network call, and compare recorded and recomputed findings in four classes.
- KGWUI-005 and the controller case of KGWUI-021 decide offline. Both decide only when no rejected, lost or conflicting read touches the selected controller Deployment's evidence (design §6.4, D-160). Every other check reads "could not check"; an offline install is never healthy; convergence is unknown.
- The guarantee covers kgwctl's ten built-in collectors at `80e9817`. A bundle with another collector, or one whose capture could not list Deployments in the controller's namespace, reads "could not check" for both.
- snellius#79 fixed: a snapshot's `Synced` and `Access` come from one read per informer.

## Steps and sub-phases

| Step | Outcome | Review |
|---|---|---|
| 1 | snellius#79 | reviews/step1-codex.md |
| 2 | shared snapshot transforms (`internal/cachefacts`), offline wiring names | reviews/step2-codex.md |
| 3 | offline run end to end, KGWUI-005 | reviews/step3-codex.md |
| 4 | coverage; D-158 narrows what can read complete | reviews/step4-codex.md |
| 5 | controller KGWUI-021 | reviews/step5-codex.md |
| Q8 | evidence hardening; D-159 threat model | reviews/q8-codex.md |
| 6 | README offline section, upgrade note, findings lines | reviews/step6-codex.md |
| Phase review | keep the two decisions; three P1s and the gate design → B.1 | reviews/phase-codex.md |
| B.1 | structured rejections and the controller evidence domain (D-160) | reviews/B.1-design-codex.md, reviews/B.1-codex.md |
| Release gate | invalid Deployment apiVersion, memo print, docs, vendor name | reviews/release-codex.md |

## Decisions
D-150 … D-160. D-158 (completeness only for workloads, Namespaces and Events) and D-159 (threat model: buggy or partial writer output, not a crafted bundle) were approved by the owner through the program session on 2026-12-09; the owner confirmed them directly on 2026-12-10, with the merge approval. D-161 (offline trusts the writer) amends D-159 from the first promotion minor. D-160 and its API amendment were approved by the owner directly on 2026-12-05.

## Size
About 8,100 lines of Go including tests, against a plan of ~2,450. Steps 3 and 4 went far past their estimates; the owner confirmed the overrun directly on 2026-12-10.

## Deferred
- Q7 (P3): the matrix test checks a hand-written table; checks should declare their codes. First promotion minor.
- Q10 (P3): a regression test that the per-path rejection scan stays lazy. First promotion minor.
- Offline promotions of KGWUI-024 and the proxy case of 021 (kgwbundle `v0.3.0` fields 1, 2, 4), then 023 and 004 (also field 3). Candidate writer fields from design §11: "no page received" on a failed LIST, per-collector read accounting, a namespace on exclusion counts.
- kgwctl's redaction turns `automountServiceAccountToken` into a string; such Deployments are unusable offline until kgwctl ships its fix.

## After the tag
Close snellius#79 with root cause and commit; comment on snellius#74 with what the library covers; update E16 in the program file; one `cross-repo` issue in kgwctl naming E16 and `v0.10.0`.

## Waivers
none
