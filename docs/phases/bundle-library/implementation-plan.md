# Bundle library (E16): Implementation plan

**Design:** `design.md` (this directory), r8. Read it first; §4 (API), §5 (coverage and conflicts), §6.2 (controller Deployment and plain inputs), §6.3 (process source), §7 (fail-closed and the matrix) and §8 (comparison) are binding.
**Scope:** option A of design §17 question 1 (D-157). The owner approved the design r8 and this plan on 2026-12-04.
**Base:** `91e7d1c`
**Ships as:** `v0.10.0`, through the release gate after the phase review (design §14). Previous tag: `v0.9.3`.
**Sub-phases:** B.1 (D-160, design §6.4), after the phase review and before the release gate. Each step is one reviewable PR into the phase branch `duncandoyle/bundleLibrary`, which merges into main after the phase review. An accepted architecture finding that changes the design becomes a planned sub-phase with an amended `decisions.md` entry and owner approval, never a fix inside a step.

## Global constraints

- Live behaviour does not change. Offline paths run only when `engine.Config.Offline` is set. Existing Go, web and e2e tests pass unchanged; a step that must change one says why in its PR.
- The tagged contract is design §4.1–§4.2 and §8.1. Everything else stays unexported or is documented as wiring (§4.3).
- One new dependency: `github.com/DuncanDoyle/kgwbundle` `v0.2.1`, imported only by `pkg/offline/frombundle` (boundary test).
- No package under `pkg/offline` imports a client-go client package or makes a network call.
- Only KGWUI-005 and the controller case of KGWUI-021 decide. Every other branch, and every downstream check, reads "could not check" (D-157). A reviewer rejects any default that turns missing data into an empty list, a clean check, a healthy install or a cleared finding.
- Change size: the release touches more than 5 files and adds more than 400 lines. Owner approval of this plan covers that; a step that grows past its estimate by half asks again.
- Comments 1–2 lines; Go doc comments on every exported name. Plain English. Public repo: no vendor or company names; write "downstream builds".
- Gates per step: `go build ./...`, `go vet ./...`, `golangci-lint run`, `go test ./...` with the race build CI runs. Steps touching engine, cache or health paths also trigger the `bench` workflow on their PR.

## Steps

Estimates are lines of Go including tests.

| Step | Outcome | Test boundary | Done when | Size |
|---|---|---|---|---|
| 1 | snellius#79 (design §12) | `pkg/cache`: flipping `HasSynced`; scoped or multi-selector with one denied and one loading informer; list mode with a failed required informer; `Snapshot` and `Fingerprint` separately | each test of the fix fails before the fix and passes after; the list-mode case and the Namespaces case guard behaviour that is kept and may pass before the fix (step 1 review #1) | ~150 |
| 2 | Move the snapshot transforms into `internal/cachefacts`; `pkg/cache` uses them; `Access.NotCollected`, `ModeOffline`, `AvailNotCollected` | existing cache tests unchanged; byte-equal snapshots and fingerprints before and after the move | no behaviour change; bench within its budgets | ~300, mostly moved |
| 3 | **Vertical slice with KGWUI-005.** `pkg/offline` with `Input` (observations with provenance), the duplicate and conflict rules (design §5.4), `Run` (assembly, fixed clock, one `Compute`, `engine.Config.Offline`), the fail-closed rewrite before dependent outputs and roll-up, the offline roll-up, the matrix with every branch could not check except 005 with its current-generation guard, controller Deployment identification from `Input.Installs` (design §6.2), `Result`, `Compare` with 005's comparison data and the four classes. `frombundle` reads the manifest's installs, `workloads/` and `install/` | from `writer/clean`: 005 decides; a recorded 005 on a ready Deployment with current status clears; `generation: 2`, `observedGeneration: 1`, and `generation: 0`, read could not check and do not clear; a legacy 005 with the same severity and no reason is undecided offline; a built bundle whose `install/` and `workloads/` Deployment copies differ reads could not check and does not clear; an install `Input.Installs` does not list reads could not check; `backend status` and `status progress` read could not check; install state unknown; the matrix test lists every registered check and branch | the slice runs end to end, including the conflict case the clearance depends on (review r3 #7); the API shape is reviewed before more lands | ~750; landed ~2,700 lines of Go (about 40 % tests) with review fixes and step-4 pieces brought forward (resolver, Catalog, Service and EndpointSlice facts, redaction marks), whose coverage tests land in step 4. Owner approval of the larger step is pending (step 3 review #8) |
| 4 | Coverage in `frombundle` and assembly: whole manifest, domains, the `v0.2.1` completeness rules with workload identity, the Namespace content rule, Events lists through the record-status mapping, then the item checks for usable records, then `Filtered` with `Since` (a denied events record reads `Denied`), resource kinds, proxy inventory and CRD metadata never complete (D-158; members matching path, version and scope stay observations), the client-free resolver and Catalog, format 0, redaction marks (design §5) | **coverage only** (design §13.1): every fixture in kgwbundle `testdata/conformance`, located with `go list -m`, and the built cases. No decision is asserted here | every fixture class asserted; `go mod tidy` adds only kgwbundle and its YAML module | ~700 |
| 5 | KGWUI-021 controller case with its live guards, the current-generation guard and the built-in process source rule (design §6.3), and comparison data; proxy case could not check | the 021 cases of design §13.2, including stale status and a custom process source; the plain-input test of design §10: a declared install in `Input.Installs` with its controller Deployment from a complete list or an independent read decides 005 and 021; an undeclared install reads could not check | 021 decisions pass on plain inputs and on `writer/clean` | ~250 |
| 6 | Remaining tests and docs: discovery fallback, downstream check with a `Hold`, two runs equal; README "Offline runs (library)" with a runnable `Example`; `docs/findings.md` offline line per code; `docs/documentation-notes.md` | the `Example` test runs the README code | docs match the code | ~300 |
| B.1 | **Evidence model (design §6.4, D-160)**, a planned sub-phase after the phase review. `offline.Rejection`, `offline.Domain` and `Input.Rejections`. frombundle gives each archive path one class over all its records, emits rejections with their domains, lists and UIDs, derives expected reads and failure-record domains, and drops gap observations, the clean-capture gate and the note allowlist. Assembly adds its own rejections (unusable observations, list membership, list IDs), derives coverage, list completeness (§5.3) and UID claims from all of them, and applies the controller evidence domain in `identify`. `health.Evaluate` does not run checks with no decide-now branch, using the same matrix lookup as the rewrite. README: the clean-capture paragraph only | at `offline.Run` and `frombundle.Input`. **New, fail before and pass after:** phase review findings 1, 2, 3 and 5 as written there; `writer/outside-bound` decides 005; an install GET dropped after the read (content type `object`, status `dropped`) beside a usable workload copy reads could not check, while the same input with a denied GET (no content type) decides and clears; a workload-only qualifying read with an unrelated cut (`ReplicasOmitted` with nil scope; a cut `WorkloadNamespaces` that still lists N) decides; a plain Deployments list for A with a member from B blocks A and B while a clean install in C decides; a repeated list ID blocks the same installs in either input order; two installs: a Deployment rejection in A leaves A undecided and B cleared, with A's list not complete, then a rejected member that claims B's UID leaves B undecided too; a Deployment conflict in another namespace leaves the install decided; a pack check that would do I/O and the downstream bodies are not called, and an eligible dependent receives the built could-not-check output before roll-up. **Changed on purpose (they now decide):** the Q8 rows "controller log size mismatch", "CRD metadata invalid", "CRD annotation clipped", "unattributed discovery failure, no resources copies" and "installs omitted, nil workload scope, failed install GET"; the fixture sweep (`outside-bound`, `truncated-ok-log`, `identity-changed` now decide); the downstream Hold test in `run_test.go`, whose two downstream bodies no longer run. **Kept regressions:** every other negative case of steps 3–5 and Q8, including the redacted-boolean Deployment beside the controller, still reads could not check | each new test fails before and passes after, both reported; each changed expectation named in the PR; full suite; Codex review of `5f49716..HEAD` triaged; `phase-B.1-complete.md` written and `phase-status.md` updated | ~1,100, about half tests; removed gate code offsets part of it |

Order: 1 and 2 are independent. 3 needs 2. 4 and 5 need 3 and can land in either order. 6 is the last step. B.1 follows the phase review and its own review precedes the release gate. Each step asserts only the decisions it adds.

## Review Focus

1. A recorded finding clears only on its exact key, assessed in the run (005 clears; every other code stays undecided).
2. The controller Deployment is identified only from a manifest-selected install, unconflicted across `install/` and `workloads/`, and matched by UID to the engine's install.
3. Fail-closed runs before dependent checks read an output and before roll-up; a could-not-check result makes the install `unknown`.
4. Two Namespace observations with equal names but different labels are conflicted, never merged.
5. A downstream check, or any branch other than 005 and the controller 021, reads could not check, even where live code returns OK with no findings.
6. A live run after this release: unchanged results and wire shapes.

## Phase review and release

1. **Phase review.** A cross-model review of `91e7d1c..HEAD` against the design and this plan, both dimensions, to `reviews/phase-<reviewer>.md`, then triage. Accepted findings become stabilization sub-phases; architecture changes become a planned sub-phase with a decision amendment.
2. **Phase close.** Exit gates of the lifecycle skill; `bundle-library-complete.md`; `roadmap.md` and `phase-status.md` updated.
3. **Release gate.**
   - Name the release: `v0.10.0`, the candidate SHA, previous tag `v0.9.3`.
   - Review `v0.9.3..candidate`. The phase review covers `91e7d1c..candidate`; the four docs commits between `v0.9.3` and `91e7d1c` (`4c0effc`, `9003603`, `3f10901`, `91e7d1c`) are reviewed at the gate unless an existing review covers them.
   - Pre-release check before freeze: a clean module outside the repo requires the candidate (pseudo-version) and kgwbundle `v0.2.1`, as kgwctl will, and runs the README example on a pinned fixture. Compare the exported names with kgwctl's Phase 4c §7 needs, as amended by the owner's scope choice. Settle every open owner question.
   - Freeze. Any change reopens the review and the pre-release check for it.
   - Candidate CI: `ci` and `e2e` on the exact SHA, and `bench` (it runs only on PRs that touch its paths, or by manual dispatch: dispatch it on the candidate when the last PR did not run it). Compare against the workflow list so a missing run blocks.
   - Owner approval of the exact SHA, then the tag.
4. **After the tag.** `release.yaml` runs only on the tag push: wait for it to pass. Then update E16 in the program file (its own commit in kgateway-tooling, approved like any commit), file one `cross-repo` issue in kgwctl naming E16 and `v0.10.0` and what decides, close snellius#79 with root cause and commit, and comment on snellius#74 with what the library covers.

## Out of this release (tracked in phase-status)

- Bundle mode: UI, API, upload and its authorization model, after Phase 9.
- Overlays: an additive API change for kgwctl Phase 5, with its own design note (design §10).
- Promotions of KGWUI-004, 023, 024 and the proxy case of 021, each an additive minor with its own design note and Codex review, after the §11 writer fields land (design §7.3).
- The writer fields: requested in kgwctl#24 (design §11).
- Controller logs, proxy stats, config dumps and listener evidence offline.
