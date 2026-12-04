# Bundle library (E16): Implementation plan

**Design:** `design.md` (this directory). Read it first; §4 (API), §5 (coverage), §7 (offline rules) and §8 (differences) are binding.
**Base:** `91e7d1c`
**Ships as:** `v0.10.0`, through the release gate after the phase review (design §14).
**Sub-phases:** none planned. Each step below is one reviewable PR into a phase branch, `duncandoyle/bundleLibrary`, which merges into main after the phase review.

## Global constraints

- Live behaviour does not change. Every new path runs only when `health.Input.Offline` is set, or through `cache.Assemble`. The existing Go, web and e2e tests pass unchanged; a step that has to change an existing test explains why in its PR.
- API changes are additive only: new packages, new exported names, new fields with `omitempty`. No existing exported name changes shape.
- One new dependency: `github.com/DuncanDoyle/kgwbundle` `v0.2.1`, imported only by `pkg/offline/frombundle` (boundary test).
- No package under `pkg/offline` imports a client-go client package or makes a network call.
- Offline never turns missing data into an empty list or a clean check (design §1 anti-goals). A reviewer rejects any default that does.
- Change size: the release touches more than 5 files and adds more than 400 lines. Owner approval of this plan covers that; a step that grows past its row asks again.
- Comments 1–2 lines; Go doc comments on every exported name. Plain English. Public repo: no vendor or company names; write "downstream builds".
- Gates per step: `go build ./...`, `go vet ./...`, `golangci-lint run`, `go test ./...` (race build as CI runs it). Web gates only if a step touches `web/` (none is planned).

## Steps

| Step | Outcome | Test boundary | Done when |
|---|---|---|---|
| 1 | snellius#79: `walk` reads each informer's access once; `Access` and `Synced` come from that read (design §12) | `pkg/cache` test with an informer whose `HasSynced` flips between calls: every snapshot with `Synced` has no loading required input; the same for `Fingerprint` | test fails before the fix and passes after; all cache tests pass |
| 2 | `cache.Assemble`, `cache.Listed`, `cache.ModeOffline`, `Access.NotCollected`; `health.AvailNotCollected` and `AccessAvailability` reading it (design §4.1) | `pkg/cache` tests: the same objects through `Assemble` and through `ListOnce` over fake clients give equal objects and `Source`; an input the config asks for and the lists omit reads `NotCollected`; a denied list reads denied with no objects; `Synced` is true; scoped lists fill `NamespaceAccess` | parity and never-empty tests pass |
| 3 | Offline mechanism in `pkg/health`: `Input.Offline`, `OfflineChecker`, `OfflineRule`, `RunContext.Unestablished`, `RunContext.CouldNotCheck`, `CheckResult.Unestablished` and `Undecided`, and the safety net (design §4.2, §7.1) | `pkg/health` tests: `Unestablished` panics outside offline mode; a check with a `Hold` and no rule reads could not check offline; a live run is byte-identical with and without the new fields | mechanism tests pass; existing health tests unchanged |
| 4 | Offline rules for every core and kgateway pack check, per design §7.2: classes, codes, `Unestablished` evidence, `CouldNotCheck` branches, the `NotCollected` → could not check rule, message-derived text unknown for unreliable messages | per-code tests on plain snapshots (design §13.2): 003, 006, 011, 012, 016 (2.3/2.4), 018, 023, 025, 026 corroborated with evidence; 007, 020 could not check; 019 and 024 both branches in one run; 004's four undecided cases; a test that every registered check has a rule whose codes cover what it raises | every row of design §7.2 has a test; any deviation recorded in `decisions.md` |
| 5 | `pkg/offline`: `Input`, `Options`, `Build`, `Run`, `Result`, `Version`, `DefaultTolerance`; fixed clock at `End`, fresh engine, one `Compute`; controller metrics and proxy stats through the existing parse and publish paths; join tolerance (design §4.3, §6) | `pkg/offline` tests on plain inputs: two runs give equal results; span above tolerance makes 001 and 024 could not check while instant checks decide; `Version` from build info; convergence `unknown`; a downstream registry's checks run | tests pass; external-package test builds a run with no archive (design §10) |
| 6 | `offline.Compare` and the four difference classes (design §8) | table tests: changed, cleared offline, undecided offline (linked to its `Unestablished` entry), new offline, a recorded code no check owns | tests pass |
| 7 | `pkg/offline/frombundle.Input` on kgwbundle `v0.2.1`: evidence rule, statuses, whole manifest, the `v0.2.1` completeness rule, format 0, scope and `OutsideBound`, exclusions, proxy inventory, redaction (design §5) | every fixture in kgwbundle `testdata/conformance`, located in the pinned module with `go list -m`, with the hand-written expectations of design §13.1; boundary test in `internal/boundary` | every fixture class has its expectation; `go mod tidy` adds only kgwbundle and its YAML module |
| 8 | Docs: README section "Offline runs (library)" with a runnable example (`Example` test), `docs/findings.md` offline line per code, `docs/documentation-notes.md` entry; `decisions.md` updated for any change found while building | the `Example` test runs the README code | docs match the code; README example compiles and runs |

Steps 1 and 2 are independent of each other. Step 3 comes before 4. Step 5 needs 2 and 3. Step 6 needs 5. Step 7 needs 5. Step 8 is last.

## Review Focus

1. A served kind with no objects in a `v0.2.1` bundle: `NotCollected`, and the checks that need it read could not check, not clean (design §5.2).
2. KGWUI-023 offline: corroborated, not established, with Service, port and endpoint counts; never a finding, never clean.
3. KGWUI-024 offline: the withheld gauge decides and the release branch reads could not check in the same result.
4. A recorded finding whose check could not decide offline is undecided offline, never cleared offline.
5. A downstream check that only knows `Hold`: could not check offline.
6. A live run after this release: unchanged results and wire shapes (the existing API and engine tests).

## Phase review and release

1. **Phase review.** A cross-model review of `91e7d1c..HEAD` against the design and this plan, both dimensions, to `reviews/phase-<reviewer>.md`, then triage. Accepted findings become stabilization sub-phases.
2. **Phase close.** Exit gates of the lifecycle skill; `bundle-library-complete.md`; `roadmap.md` and `phase-status.md` updated.
3. **Release gate** (design §14): name the release (`v0.10.0`, candidate SHA, previous tag `v0.9.3`); reuse the phase review if it covers the whole range, else review the rest; pre-release check (the README example from a clean module with `go get`, changed names against kgwctl's Phase 4c §7 needs, every open owner question settled); freeze; owner approval of the exact SHA with every CI workflow green; tag.
4. **After the tag** and its checks: update E16 in the program file (its own commit in kgateway-tooling, approved like any commit), and file one `cross-repo` issue in kgwctl naming E16 and `v0.10.0`. Close snellius#79 with the root cause and the commit. Comment on snellius#74 with what the library covers and what waits for bundle mode.

## Out of this release (tracked in phase-status)

- Bundle mode: UI, API, upload and its authorization model, after Phase 9.
- The writer accounting request to kgwctl (design §11), once the owner approves.
- Controller logs, config dumps and listener evidence offline.
