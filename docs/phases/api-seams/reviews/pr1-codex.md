Reviewer: codex (gpt-6.3-astra)
Scope: PR 1 diff, 49ad5f0..0847cd2 (S8, EmitSync, #100)
Cross-model: yes
cli: codex · resolved_model: gpt-6.3-astra · status: ok

### P2 — Correctness — `pkg/audit/audit_test.go:551`

**Criterion 12 step 5 is incomplete.** `TestEmitSyncBlockedShutdown` snapshots `gate.calls` and checks that it remains unchanged, but never closes the sink. The underlying `syncBuf` has no close operation. The call-count assertion verifies that the handler remains untouched, but the approved design explicitly requires closing the sink before the subsequent `EmitSync`.

### P3 — Correctness — `pkg/audit/audit_test.go:486`

**The writer-error test checks the message only.** An implementation returning `errors.New(err.Error())` would pass while losing the original sink error and breaking `errors.Is` for callers. Use a writer returning a known sentinel and assert error identity or `errors.Is`.

### P3 — Correctness — `pkg/audit/audit_test.go:511`

**No test verifies that `Emit` remains non-blocking during a blocked synchronous write.** `TestEmitSyncHoldsSyncMu` verifies mutex ownership, and `TestEmitSyncWhileDraining` blocks an asynchronous summary write. Neither catches a regression where `Emit` acquires `syncMu`. Such a regression would let a stalled synchronous sink block asynchronous producers, violating §4.5 and D-172.

### P3 — Correctness — `pkg/audit/audit_test.go:419`

**The concurrent-write test can mask missing sink serialization.** `syncBuf.Write` supplies its own mutex. A broken implementation using separate JSON handlers for synchronous and asynchronous writes could therefore pass both the JSON assertions and race detection, despite allowing concurrent calls into an ordinary, non-thread-safe writer. Use a test writer that detects overlapping `Write` calls.

## Triage

| # | Rank | Dimension | Decision |
|---|---|---|---|
| 1 | P2 | correctness | accept: fixed in c848d2c, the sink is closed and a later write is detected |
| 2 | P3 | correctness | accept: fixed in c848d2c, `errors.Is` against a sentinel |
| 3 | P3 | correctness | accept: fixed in c848d2c, new `TestEmitWhileSyncBlocked` |
| 4 | P3 | correctness | accept: fixed in c848d2c, unlocked sink with an overlap counter |
