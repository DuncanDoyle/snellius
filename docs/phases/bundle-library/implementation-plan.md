# Bundle library (E16): Implementation plan

**Design:** `design.md` (this directory), r3. Read it first; §4 (API), §5 (coverage, conflicts, ownership edges), §6.2 (KGWUI-024), §7 (branch matrix) and §8 (comparison) are binding.
**Base:** `91e7d1c`
**Ships as:** `v0.10.0`, through the release gate after the phase review (design §14). Previous tag: `v0.9.3`.
**Sub-phases:** none planned. Each step is one reviewable PR into the phase branch `duncandoyle/bundleLibrary`, which merges into main after the phase review. An accepted architecture finding that changes the design becomes a planned sub-phase with an amended `decisions.md` entry and owner approval, never a fix inside a step.

## Global constraints

- Live behaviour does not change. Offline paths run only when `engine.Config.Offline` is set. Existing Go, web and e2e tests pass unchanged; a step that must change one says why in its PR.
- The tagged contract is design §4.1–§4.2 and §8.1. Everything else stays unexported or is documented as wiring (§4.3).
- One new dependency: `github.com/DuncanDoyle/kgwbundle` `v0.2.1`, imported only by `pkg/offline/frombundle` (boundary test).
- No package under `pkg/offline` imports a client-go client package or makes a network call.
- Only the decide-now branches of design §7.2 decide. Every other branch, and every downstream check, reads "could not check" (D-157). A reviewer rejects any default that turns missing data into an empty list, a clean check, a healthy install or a cleared finding.
- Change size: the release touches more than 5 files and adds more than 400 lines. Owner approval of this plan covers that; a step that grows past its estimate by half asks again.
- Comments 1–2 lines; Go doc comments on every exported name. Plain English. Public repo: no vendor or company names; write "downstream builds".
- Gates per step: `go build ./...`, `go vet ./...`, `golangci-lint run`, `go test ./...` with the race build CI runs. Steps touching engine, cache or health paths also trigger the `bench` workflow on their PR.

## Steps

Estimates are lines of Go including tests.

| Step | Outcome | Test boundary | Done when | Size |
|---|---|---|---|---|
| 1 | snellius#79 (design §12) | `pkg/cache`: flipping `HasSynced`; scoped or multi-selector with one denied and one loading informer; list mode with a failed required informer; `Snapshot` and `Fingerprint` separately | each test fails before the fix and passes after | ~150 |
| 2 | Move the snapshot transforms into `internal/cachefacts`; `pkg/cache` uses them; `Access.NotCollected`, `ModeOffline`, `AvailNotCollected` | existing cache tests unchanged; byte-equal snapshots and fingerprints before and after the move | no behaviour change; bench within its budgets | ~300, mostly moved |
| 3 | **Vertical slice.** `pkg/offline` with `Input` (observations with provenance), `Run` (assembly, fixed clock, one `Compute`, `engine.Config.Offline`), the matrix with fail-closed per branch and every branch could not check except 005, `Result`, `Compare` with 005's comparison data, and `frombundle` for workloads only, run on `writer/clean` | from the pinned fixture to a `Difference`: 005 decides; a recorded 005 on a ready Deployment clears; `backend status` and `status progress` read could not check; install state unknown; the matrix test lists every registered check and branch | the slice runs end to end; the API shape is reviewed before more branches land | ~650 |
| 4 | Coverage in `frombundle` and assembly: whole manifest, the three domains, the `v0.2.1` completeness rules with workload identity and duplicates, provenance and conflicts, proxy inventory reconciliation, the client-free resolver and Catalog, format 0, redaction marks (design §5.1–§5.6) | **coverage only** (design §13.1): every fixture in kgwbundle `testdata/conformance`, located with `go list -m`, and the six built cases. No decision is asserted here | every fixture class asserted; `go mod tidy` adds only kgwbundle and its YAML module | ~800 |
| 5 | KGWUI-021 (controller and proxy) with its live guards and comparison data; the ownership edges of design §5.7 | the 021 cases of design §13.2; a conflicted Deployment reads could not check | 021 decisions pass on plain inputs and on `writer/clean` | ~350 |
| 6 | KGWUI-004 and KGWUI-023 (corroborated) with assessed subjects, the time join, and the 004 first-parent clearing rule | the 004 and 023 cases of design §13.2, including `writer/outside-bound` end to end | kgwctl 4c.4 acceptance cases for 004 and 023 pass | ~550 |
| 7 | KGWUI-024 positive (design §6.2); negative and released branch could not check | the 024 cases of design §13.2 | kgwctl 4c.4 acceptance case for 024 passes | ~300 |
| 8 | Remaining tests and docs: redaction at the parser boundary (015), discovery fallback, overlay test (design §10), downstream check with a `Hold`, two runs equal; README "Offline runs (library)" with a runnable `Example`; `docs/findings.md` offline line per code; `docs/documentation-notes.md` | the `Example` test runs the README code | docs match the code | ~300 |

Order: 1 and 2 are independent. 3 needs 2. 4 needs 3. 5 needs 4, because the ownership edges read step 4's provenance and lists. 6 and 7 need 5 and can land in either order. 8 is last. Each step asserts only the decisions it adds; fixture decision checks live in the step that owns the branch.

## Review Focus

1. A recorded finding clears only when the recompute assessed the same branch and subject with proven edges (005 clears; 024 never clears; 023 with a missing route list stays undecided; 004 when another parent now comes first stays undecided).
2. Comparison data is explicit (`Finding.Compare`), never parsed from text; a recorded entry without it is undecided except where design §8.1 allows a legacy match.
3. `writer/outside-bound`: the controller and the `kgateway-system` Gateway survive; proxy Pods complete only in `default`; `backend` routes undecided.
4. Conflicting observations (`install/` against `workloads/`) close the branches they touch.
5. No offline install reads healthy, and nothing exported carries a second assessment.
6. A downstream check, or any branch not in the decide-now list, reads could not check, even where live code returns OK with no findings.
7. A live run after this release: unchanged results and wire shapes.

## Phase review and release

1. **Phase review.** A cross-model review of `91e7d1c..HEAD` against the design and this plan, both dimensions, to `reviews/phase-<reviewer>.md`, then triage. Accepted findings become stabilization sub-phases; architecture changes become a planned sub-phase with a decision amendment.
2. **Phase close.** Exit gates of the lifecycle skill; `bundle-library-complete.md`; `roadmap.md` and `phase-status.md` updated.
3. **Release gate.**
   - Name the release: `v0.10.0`, the candidate SHA, previous tag `v0.9.3`.
   - Review `v0.9.3..candidate`. The phase review covers `91e7d1c..candidate`; the four docs commits between `v0.9.3` and `91e7d1c` (`4c0effc`, `9003603`, `3f10901`, `91e7d1c`) are reviewed at the gate unless an existing review covers them.
   - Pre-release check before freeze: a clean module outside the repo requires the candidate (pseudo-version) and kgwbundle `v0.2.1`, as kgwctl will, and runs the README example on a pinned fixture. Compare the exported names with kgwctl's Phase 4c §7 needs. Settle every open owner question.
   - Freeze. Any change reopens the review and the pre-release check for it.
   - Candidate CI: `ci` and `e2e` on the exact SHA, and `bench` (it runs only on PRs that touch its paths, or by manual dispatch: dispatch it on the candidate when the last PR did not run it). Compare against the workflow list so a missing run blocks.
   - Owner approval of the exact SHA, then the tag.
4. **After the tag.** `release.yaml` runs only on the tag push: wait for it to pass. Then update E16 in the program file (its own commit in kgateway-tooling, approved like any commit), file one `cross-repo` issue in kgwctl naming E16 and `v0.10.0`, close snellius#79 with root cause and commit, and comment on snellius#74 with what the library covers.

## Out of this release (tracked in phase-status)

- Bundle mode: UI, API, upload and its authorization model, after Phase 9.
- Promoting could-not-check branches (design §7.2 "promotable"), each additive.
- The writer accounting request to kgwctl (design §11), once the owner approves.
- Controller logs, proxy stats, config dumps and listener evidence offline.
