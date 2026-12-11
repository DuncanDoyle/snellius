# Phase status

## Phase
Phase: Bundle library (E16) — library-only minor `v0.10.0`
Base: 91e7d1c
Author: anthropic (claude-opus-5-5): design, plan and code (implementer subagents, opus); reviews by Codex (openai)
Advisory: none
Docs: docs/phases/bundle-library/
Status: design r8 and plan approved by the owner 2026-12-04 (option A; D-150 … D-157 accepted). Implementation on branch `duncandoyle/bundleLibrary`, one PR per step. Reviews: reviews/design-codex.md (r1), design-codex-r2.md (r2), design-codex-r3.md (r3), design-codex-r4.md (r4, keeps option A; taken in r5), design-codex-r5.md (r5; simplified in r6), design-codex-r6.md (r6; two P2s taken in r7), design-codex-r7.md (r7; overlays cut in r8). r4 to r8 follow the parent's recommendation in D-157: the framework plus KGWUI-005 and the controller case of 021. The owner chose that scope (option A); it changes kgwctl 4c.4 acceptance. Phase 9's design is pending owner approval on its own branch (`duncandoyle/phase9Design`, `6bdfd5d`; D-139 … D-147, edge E17); this file tracks the bundle library until that branch merges.

### Queue
- [x] Q0a cross-model design review (reviews/design-codex.md): 13 findings accepted; r2 written
- [x] Q0b re-review (reviews/design-codex-r2.md): N1–N8 accepted; r3 written
- [x] Q0c r3 review (reviews/design-codex-r3.md): scope narrowed per the parent's recommendation; r4 written
- [x] Q0d r4 review (reviews/design-codex-r4.md): five findings accepted; r5 written
- [x] Q0e r5 review (reviews/design-codex-r5.md): four items simplified; r6 written
- [x] Q0f r6 review (reviews/design-codex-r6.md): two P2s taken; r7 written
- [x] Q0g r7 review (reviews/design-codex-r7.md): overlay support cut from `v0.10.0`; r8 written
- [x] Q0h r8 review (reviews/design-codex-r8.md): one P2 wording fix applied (`e8a1517`); no open P1/P2
- [x] Q0 owner decision (2026-12-04): option A, `v0.10.0` with Phase 9 as `v0.11.0`, the §11 request filed as kgwctl#24, equality without facts; design r8 and plan approved
- [x] Q1 (step 1) snellius#79: `walk` observes each informer's access once (D-156) — PR #82 (stacked into the phase branch), reviews/step1-codex.md
- [x] Q2 (step 2) transforms to `internal/cachefacts`; `Access.NotCollected`, `ModeOffline`, `AvailNotCollected` — PR #83, stacked on #82, reviews/step2-codex.md; also a shared plain-object Pod and Deployment selection rule (review #2)
- [x] Q3 (step 3) vertical slice with KGWUI-005, including the `install/` against `workloads/` conflict rule — PR #84, stacked on #83, reviews/step3-codex.md (three P1s fixed). About 2,700 lines of Go against ~750 planned: owner approval relayed 2026-12-09, to be confirmed at the release gate (review #8)
- [x] Q4 (step 4) `frombundle` coverage only: every conformance fixture plus built cases; also coverage tests for the step-4 pieces step 3 brought forward — PR #85, stacked on #84, reviews/step4-codex.md; D-158 narrowed resource, proxy and CRD completeness (owner to confirm). About 1,370 lines of Go against ~700 planned: owner approval relayed 2026-12-09, to be confirmed at the release gate
- [x] Q5 (step 5) KGWUI-021 controller case; proxy case could not check; tag both 021 branches (controller and proxy) with their producing branch (step 3 re-review r2-3) — PR #86, stacked on #85, reviews/step5-codex.md (six fix rounds)
- [x] Q8a (P1 correctness, from step 5 re-review 6) plain input: a fractional `json.Number` survives one normalization pass; evidence must come from the qualifying observation itself — src: reviews/step5-codex.md r6-1 — PR #87
- [x] Q8b (P1 correctness, from step 5 re-review 6) a bundle list that fails to re-encode (`.nan`) loses its UID claims before assembly; also ask kgwbundle to reject NaN — src: reviews/step5-codex.md r6-2 — PR #87; with D-159 (threat model, two rules, clean-capture gate; owner to confirm) after ten review rounds
- [x] Q6 (step 6) remaining tests; README offline example, findings and documentation notes — PR #88, reviews/step6-codex.md
- Later minors: offline promotions by their writer-field dependencies (024 and proxy 021 with kgwbundle v0.3.0; 023 and 004 also need field 3; then the status checks) after the design §11 writer fields (kgwctl#24; design §7.3)
- [x] Q7 deferred to the first promotion minor (carry-over) — (P3 correctness, from step 3 review) the matrix test checks a hand-written table; checks should declare their codes, with a test that findings stay inside them — src: reviews/step3-codex.md r2 P3s
- [x] Q9a phase review (reviews/phase-codex.md): keep 005 and controller 021; three P1s and the gate design go to planned sub-phase B.1 (D-160, proposed)
- [x] B.1 structured evidence for the controller decisions — PR #89; reviews/B.1-design-codex.md (6 rounds), reviews/B.1-codex.md (3 rounds); phase-B.1-complete.md
- [x] Q10 deferred to the first promotion minor (carry-over) — (P3, from B.1 re-check 2) a regression test that the per-path rejection scan stays lazy — src: reviews/B.1-codex.md
- [ ] Q9 close, release gate ← CURRENT (after the owner merges the stack), tag `v0.10.0`, program E16 update, kgwctl notice

### Exit gates
- [x] tests/vet pass (observed 2026-12-09 on the candidate; CI on PR #80)
- [x] all queue items done or deferred (Q7, Q10 deferred)
- [x] design+plan cross-model review + triage: reviews/design-codex*.md (r1–r8), reviews/B.1-design-codex.md
- [x] phase cross-model review + triage: reviews/phase-codex.md; findings fixed in B.1 (reviews/B.1-codex.md)
- [x] decisions.md / design / plan in sync with code (D-150 … D-160; design §6.4)
- [ ] bundle-library-complete.md written and roadmap updated (done 2026-12-09); snellius#79 closed and a comment on snellius#74 after the tag (no issue posts before the release)

## Sub-phase
none

## Program
Program file: https://github.com/DuncanDoyle/kgateway-tooling/blob/main/program.md (read 2026-12-04 at `386d436`).
Waiting on: nothing. kgwbundle `v0.2.1` (E16, 2026-12-02) is the input format; kgwctl `v0.2.0` ships `bundle analyze` on it.
Consumers: E16 to kgwctl Phase 4c.4 (offline recompute), which waits on this tag. At close: update E16 in the program file, then one `cross-repo` issue in kgwctl naming E16 and `v0.10.0`, after the tag's checks pass. Earlier: E2, E3, E8 through `v0.8.0`; E7 through `v0.9.0`.
Open `cross-repo` issues here: #79 (fixed in this release), #74 (E16; the library covers kgwctl's needs, bundle mode follows Phase 9), #63, #21, #15 (E4/E5, for Phase 12).
Waiting on, for the later promotions only: [kgwctl#24](https://github.com/DuncanDoyle/kgwctl/issues/24) (design §11 writer fields, filed 2026-12-04).

## Carry-over (deferred to later phases)
- (P4) Phase 8 and 9 (phase review PH6): extensions receive the raw publication beside per-object visibility helpers; policy relations (Phase 8, no inherited policy, D-121) and winning-route predictions must use viewer-scoped computations so a hidden input cannot change a readable result (D-085) — src: phases/phase-7/reviews/phase-codex.md
- (P3) After `v0.8.0` (user, 2026-11-18, D-118): compare how other Kubernetes UIs and platforms authorise per user, whether they hit the same check-rate limits, and whether Snellius's per-object visibility (D-085) causes them; what could be learned from their architecture. Include (user, 2026-11-18) an implicit namespace scope: derive the namespaces a viewer can read (cached SAR list answers, or SelfSubjectRulesReview as a hint only) and scope pages to them by default, SAR still deciding every object, shown in the UI with a way to widen; OpenShift's Projects API is the precedent
- (P3) After `v0.8.0` (user, 2026-11-18): poll every 10 s instead of 5 s, pause while the tab is hidden and refresh on return (saves server work; check load follows answer lifetimes, not polls); a quiet "checking what you can see" hint after a few seconds of waiting; fairness between viewers in admission. No session cap for restricted viewers: idle sessions cost little, and D-116 already bounds concurrent work
- (P3) Mirror M-4 (`pkg/install` discovery scope, incl. `Scope.Excluded` for kgwctl) retires with [kgateway#15070](https://github.com/kgateway-dev/kgateway/issues/15070) (program U12, filed 2026-11-22; H9, D-009 §7). At each phase start, check its state; when it lands, read the endpoint, keep the env parsing only as a fallback for older controllers, and switch KGWUI-007 to the enabled kinds (D-017 §4). Stale status after deselection was confirmed on v2.5.1 (2026-11-22).
- (P4) Guideline (user, 2026-11-21): keep `pkg/auth/oidc` and `pkg/auth/session` free of new imports from other Snellius packages, so a downstream can later extract them cheaply (program edge E12, deferred). Today they import only `pkg/audit` and `pkg/obs` (and `session` imports `oidc`); where it fits, take those through small interfaces instead
- (P3) Scope verification for experimental Gateway API kinds: switch KGWUI-007 to the controller's enabled kinds once the upstream scope endpoint exists (D-017 §4) — src: phases/phase-1/reviews/phase-codex.md#5
- (P3) Watch CRDs added or removed after startup without a restart — https://github.com/DuncanDoyle/kgateway-ui/issues/1
- (P3) Per-user AuthN/AuthZ behind `api.Authorizer` (D-013) — now Phase 7 scope (D-084) — src: phases/phase-1/phase-1.4-complete.md
- (P3) kgateway#14998 (upstream): once the controller reports a selector that matches nothing, the 3.5 S7 computed rule can go — src: phases/phase-3/phase-3.5-complete.md
- (P3) R59: proxy Pod ownership by UID needs a ReplicaSet watch; the name check (R50) stays until then — src: phases/phase-3/phase-3.2-complete.md
- (P3) D-058 item 1: 023 proxy membership evidence needs a port-aware reverse mapping (xdsview `origin`, Phase 12) — src: phases/phase-3/phase-3.4-complete.md
- (P3) D-058 item 6: DirectResponse status is not judged — Phase 8.1 (design §6.5) — src: phases/phase-3/phase-3.4-complete.md
- (P3) Dense memory: peak live memory at the default edge cap is logged, not gated (D-039). Retained heap is +39.3 of 48 MiB (D-057); Phase 5 must keep the shared cache in the core — src: phases/phase-3/reviews/3.0-gate-codex.md#2
- (P3) A live `warm_withheld` capture for KGWUI-024's error; on kind the gauge never outlasts a scrape — src: phases/phase-3/phase-3.4-complete.md
- (P3) README Install: say that installing the chart needs rights to create a ClusterRole and ClusterRoleBinding (usually cluster-admin), since Kubernetes only lets you bind permissions you hold. Next release (2026-11-09)
- (P4) Watch upstream kgateway#14815 (open, checked 2026-11-10 at Phase 6 start): GatewayExtension gains an `Accepted` condition with observedGeneration. No phase waits on it. At each phase start, check whether it merged; if so, read the condition when present (an error finding for an in-use extension, as KGWUI-002 does for Backends), and show "not available" when absent
- (P4) Neutral `Install` and `Detector` (design §14.4 refactors) — Phase 5 G1 (D-061)
- (P4) kgateway policy ownership, ListenerPolicy CA refs and Backend judgement stay in core packages, inert without kgateway kinds; move behind pack hooks in Phases 6 and 7 — src: phases/phase-5/design.md §4.1, reviews/design-codex.md#4
- (P4) Optional `kind-main` e2e job: run on manual dispatch with `kgw_main_version`; chart source unverified. Its 016-from-status expectation (3.5 S9) is unverified too — src: phases/phase-1/phase-1.4-complete.md, phases/phase-3/phase-3.5-complete.md
- (P4) 2.5 controller log captures; 2.5 TLSRoute SNI conflict handling in view A — src: phases/phase-3/phase-3.4-complete.md
- Smaller Phase 2 and Phase 3 items (parked tasks, test gaps, layout at 720 px, P4 polish) — src: phases/phase-2/phase-2-complete.md and phases/phase-3/phase-3-complete.md, Deferred / open

## Carry-over added 2026-11-25 (8.2)
- (P1) moved to the 8.4 queue (Q8.4-1)
- (P2, phase review) Base authorization runs before the downstream authoriser outside the policy paths; prefetch of downstream-denied refs pays needless checks (cost and order; D-137 covers the outage leak) — src: phases/phase-8/phase-8.2-complete.md
- (P3) Measure the `/findings` cost of policy links and strict bases in a bench world with policy findings — src: phases/phase-8/phase-8.2-complete.md
- (P4) A downstream ListenerSet kind is covered in `pkg/policy` only, not in the API rule world — src: phases/phase-8/phase-8.2-complete.md
- [x] (P3, flake) KGWUI-026 e2e timing: test bug (proxies kept the disconnect onset from earlier controller restarts); fixed in PR #69, merged 2026-11-25
- The 8.3 upgrade notes say that a downstream shell older than v0.9.0 shows policy refs without a link, so upgrade the shell with the backend

## Carry-over added 2026-11-23 (8.1)
- (P4) Route parent KGWUI-002s keep a shared basis and D-040 ranks (D-131 item 1); revisit at the phase review — src: phases/phase-8/phase-8.1-complete.md
- (P4) Exact duplicate status entries: ID follows status order among the duplicates (D-132) — src: phases/phase-8/phase-8.1-complete.md
- At phase close, the E7 notice to kgwctl names D-130, D-131 and D-133 (Guard, collection per namespace, list before get)

## Carry-over added 2026-11-22
- (P3) M-1 rule 2: compare the delegated child's matcher with kgateway's cited translator goldens per tag (D-128) — program order "next"
- (P4) Move engine's rule-set fallbacks and the Gateway CRD table behind the pack (D-128, program open question 3)

## Notes
- 2026-12-11: xdsview notices #70 (Phase 9 design review), #71 (`v0.7.0`) and #78 (`v0.9.0`) closed; this line keeps what Phase 12 needs. Target xdsview `v0.9.0` or later. `v0.9.0` links the remaining kgateway TrafficPolicy fields to their filters (xdsview#30, D-026), with no API change: routes using them gain `FilterLink` claims, and link evidence names `policy field table v2.5.2`, so goldens carrying it change. Still unlinked: two-codec `compression` (xdsview#34). `Dependencies` and `Inputs` results may change in an xdsview minor until Phase 12 is designed; recheck at each bump.
- 2026-12-05: step 5 and Q8 took 17 Codex rounds. Each round found narrower paths to a false "cleared offline" on malformed bundles. D-159 (owner to confirm) settles the threat model and ends the pattern with a clean-capture allowlist gate: 005 and controller 021 decide only when a bundle has no observable gap. The phase review must check whether that gate is sound or whether `v0.10.0` should ship with no decisions at all.
- 2026-12-04: kgwctl D-041 (owner): 4c.4 ships the framework on `v0.10.0`; its 004, 023, 024, skew and parity cases move to a later kgwctl sub-phase after our promotion minors. kgwbundle `v0.3.0` (no date) carries kgwctl#24 fields 1, 2, 4, 5 and 6 (D-041 amended); field 3 later. Every ownership promotion (004, 023, 024, proxy 021) needs field 4; 023 and 004 also need field 3. D-158 (step 4, owner to confirm): resource kinds, proxy inventory and CRD metadata never complete in `v0.10.0`.
- 2026-12-04: implementation steps land as stacked draft PRs (#82 → phase branch, #83 → #82, …), because only the owner merges. Merge them in order; after each squash merge the next PR is rebased onto the phase branch. The phase branch (#80) goes to main after the phase review.
- 2026-12-04: this file was reset from Phase 8 to the bundle library. Phase 8 closed 2026-11-25 (phases/phase-8/phase-8-complete.md); tags `v0.9.0` (Phase 8), `v0.9.1`, `v0.9.2` (UI round 0.9.2, D-148) and `v0.9.3` exist on main. Decision numbers: main ends at D-149, the Phase 9 branch uses D-139 … D-147, the bundle library uses D-150 … D-157.
- Bundle library tag order (D-150): `v0.10.0` ships before Phase 9; Phase 9 becomes `v0.11.0` (its design still says `v0.10.0`).
- 2026-11-25: xdsview Phase 9 (E15, snellius#70): Snellius review posted (1 P1, 2 P2, 3 P3); xdsview accepted all six. For Phase 12: `Dependencies(block).Objects` is `[]Dependent{Object, Kind}`; new gaps `policyRecord`, dropped Compose claims and `gatewaySource` (a consumer may close it with its captured Gateway; ListenerSet listeners show the gap); ambiguous candidates complete; `kgateway.Names()` names its checked minors; an empty `Gaps` means every expected input is attributed. Lands in xdsview `v0.7.0`. Update 2026-11-25: `Dependencies` is fail-closed. On the kgateway OSS corpus these always give gaps: routes whose names read several ways without `route_source` metadata, listeners without Gateway metadata (close with the captured Gateway), static bootstrap listeners, non-HCM network filters, mirror clusters. Expect Phase 12 to withhold more than it shows until kgateway emits route source metadata. Gap gains `Slot`, `Level`, `Cluster` (xdsview design §5, branch `duncandoyle/phase9`). Confirmed at xdsview `a348b52` (2026-11-26, snellius#70; one P2: direct-response route action needs an input). Phase 12 rules from that review: add the captured Gateway to every block (bootstrap inputs add no object); closing `gatewaySource` also requires every ListenerSet on that Gateway; never render raw `Metadata`, index warnings or any part of a withheld block; never pass hidden HTTPRoutes to `Query.Known`; review result changes at each xdsview bump. Phase 8 design §9 still names `origin.Policies` and `v0.5.0`: update at the Phase 12 design.
- 2026-11-25: snellius#68 (from xdsview, E14): make "Config accepted" also require no KGWUI-025 or 026, or reword it; optional proxy-only version differences. User ruling 2026-11-25: keep the "Config accepted" label, show it only when 001, 024, 025 and 026 are all absent, no tooltip; document in the docs and site that Snellius does not compare config versions, so a connected proxy on old config still reads as accepted. Version differences wait for Phase 12. After the `v0.9.0` tag. Program read at kgateway-tooling `70fda55`.
- 2026-11-25: KGWUI-026 e2e flake fixed in its own PR #69 (test bug: proxies kept the disconnect onset from earlier controller restarts).
- 2026-11-22: `Scope.Excluded` (#66, PR #67) is for kgwctl Phase 4 task 4.2.2, which it does not block. kgwctl expects it in `v0.9.0` (owner's decision, 2026-11-23); send kgwctl the tag (`cross-repo` issue naming E2), or tell kgwctl if `v0.9.0` ships without it.
- 2026-11-23: Phase 12 targets the xdsview Phase 9 tag (P-010, E15). xdsview will ask for a review of its Phase 9 design (`cross-repo` issue, program open question 7): check it against roadmap Phase 12.
- 2026-11-14: `v0.7.1` released (walkthrough fixes, #42 and #43, D-079 … D-083; phases/phase-6/phase-6-complete.md, Patch release v0.7.1). API v1 changes are additive. The snellius.dev sync now covers `v0.7.0` and `v0.7.1`.
- 2026-11-12: Phase 6 closed (phases/phase-6/phase-6-complete.md), merged in #36 and released as `v0.7.0`. Its snellius.dev gate is still open: sync the site for `v0.7.0`. Open items from the record's Deferred / open: the KGWUI-023 title, the map's reserved rule column, export scope, the D-078 review. The user decides when Phase 7 starts; read the program file and set Base then.
- 2026-11-13: axe scans of the main pages, light and dark, run in every e2e row (#37, `@axe-core/playwright`). Only serious and critical violations fail.
- [x] Q 5.7 (planned, before Phase 6): checks report what they are waiting on (E9, #33, D-068) — closed 2026-11-10, merged in #34, pre-release `v0.7.0-alpha.1`, phases/phase-5/phase-5.7-complete.md. snellius.dev syncs at `v0.7.0`
- 2026-11-09: Phase 5 closed (phases/phase-5/phase-5-complete.md), merged in #31 and released as `v0.6.0`. Phase 6 is next; read the program file and set Base when it starts.
- [x] Q 4.3 (Phase 4 stabilization, v0.5.1): data age reads the server's clock, so cluster clock skew no longer fakes or hides staleness — closed 2026-11-08, phases/phase-4/phase-4.3-complete.md
- 2026-11-07: Phase 3 closed (phases/phase-3/phase-3-complete.md). D-061 adds Phase 4 (Snellius rebrand) and Phase 5 (Generic Gateway API core); the old Phases 4–11 are now 6–13. Phase 4 is pre-approved; set Base when it starts, then write its design.
- The first release tag freezes API v1, install IDs and SPA URLs; make the ghcr packages public first (phase-1-complete.md).
- The repo is public: per the public-repo hygiene rules, vendor and commercial edition names must not appear in code, file names, commit messages or PR text. Refer to them as "downstream distributions".

## Carry-over from Phase 8.4
- Phase 10 design: an empty declared-policy group is not evidence that a route lacks auth — src: phases/phase-8/phase-8.4-complete.md

## Program rules added 2026-11-25 (kgateway-tooling `dbf7140`)
- P-011 (identity): at the Phase 9 start, audit the remaining D-040 rank-based IDs against P-011 rule 2 (D-102 and D-132 comply)
- P-012 (version bumps): any move to a later kgateway, Gateway API or Envoy version diffs the CRDs, checks kind lists (Helm RBAC test, kind registry), version-keyed tables and mirrors in the same change
- Protocol step 7: every review prompt links the program's "Architecture guidelines" (from the 8.4 reviews on; the Phase 8 phase review predates it)
