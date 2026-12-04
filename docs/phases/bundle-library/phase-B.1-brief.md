# Sub-phase B.1 — Structured evidence for the controller decisions

Kind: planned (accepted architecture findings from the phase review; needs D-160 and owner approval before any code)
Base: the top of the step stack, `5f49716` (PR #88)
Issues: phase review findings 1–5 and 7 (`reviews/phase-codex.md`) | Plan steps: replaces the clean-capture gate of Q8 (D-159 item 6)

## Problem / goal
`v0.10.0` decides KGWUI-005 and the controller case of KGWUI-021 offline. The phase review found that the evidence behind those decisions is assembled in three passes that disagree:
1. frombundle writes human-readable coverage notes and fake observations;
2. a gate parses the note texts back;
3. assembly scans the records again.

That duplication causes three false "cleared offline" paths:
- a plain-input list with members from another namespace;
- a requested Deployment read whose record vanished;
- a gate that blocks a decision but leaves the list "complete".

The same gate is also too broad: a valid capture with an excluded namespace (`writer/outside-bound`) can never decide.

Reproductions are in `reviews/phase-codex.md` (findings 1–5).

## Expected behaviour

| Input | Expected |
|---|---|
| `writer/clean` | 005 and controller 021 decide; a recorded 005 on the ready controller clears |
| `writer/outside-bound` | 005 and controller 021 decide for the selected install, unless a copy of its controller Deployment could be hidden |
| A gap or conflict that touches the selected controller Deployment, its namespace's Deployment reads, or a manifest cut that could hide such a copy | both branches read could not check; the recorded finding stays undecided |
| A gap that touches nothing the controller branches read (an unrelated CRD annotation clipped, a log size mismatch) | both branches still decide; the gap stays in `Result.Coverage` |
| A plain-input list whose members fall outside its domain | the list is not complete; its members are not qualifying reads |
| A requested namespace read that has no record | that domain is not collected, with a reason; in the controller's namespace, both branches read could not check |
| A rejection that blocks a decision | the same rejection makes its list not complete and its UID a conflict claim |
| A check with no enabled branch offline | its body does not run; it reads could not check |

## Root cause
`frombundle` reports rejections as note text and synthetic observations, and the clean-capture gate reinterprets that text (`frombundle.go` around 587 and 668, `assemble.go` around 250). Coverage, conflicts and the decision gate are computed separately from the same events.

## Acceptance tests
At the `offline.Run` / `frombundle.Input` boundary, each failing before the change:
- phase review findings 1, 2, 3 and 5, as written there;
- `writer/outside-bound` decides 005;
- an unrelated CRD clip and an unrelated log size mismatch still decide;
- a registered check that would do I/O is not run offline;
- the existing negative cases from steps 3–5 and Q8 keep reading could not check.

## Scope
In: `pkg/offline`, `pkg/offline/frombundle`, `pkg/health` (offline rewrite: skip disabled bodies), design §5 and §6.2, D-159 item 6 (superseded by D-160).
Out: new decide-now branches; kgwbundle changes; live behaviour; the README beyond the clean-capture paragraph.

## Plan / design impact
- **D-160 (proposed):** a structured rejection record replaces note text as the source for coverage, conflicts and decisions. The controller branches use an evidence domain scoped to the selected Deployment: its qualifying read, every copy that could contradict it, and the manifest gaps that could hide one. This supersedes D-159 item 6.
- **Design:** §5.4 and §6.2 are amended. The plan gets a B.1 step before the release gate.

## Definition of done
- [ ] acceptance tests fail before, pass after (report both)
- [ ] full test suite passes
- [ ] cross-model review of `git diff 5f49716..HEAD` + triage
- [ ] phase-B.1-complete.md written; phase-status.md updated
