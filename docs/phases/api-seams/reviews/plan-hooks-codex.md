Reviewer: codex (gpt-6.3-astra), consult on test hooks (owner question 2026-12-24)
Scope: implementation plan Tasks 1 and 5 (ab42d6f)
Cross-model: yes

**I would drop both hooks**, but for different reasons. The audit shutdown guarantee deserves strong regression coverage. The linking test can use an existing authorisation distinction to detect unnecessary work.

## 1. `syncBarrierHook` — audit shutdown

### Is the property worth testing?

Yes, both properties are externally observable lifecycle guarantees.

- **Blocked shutdown** is a correctness and resource-safety guarantee. The owner may close the sink immediately after `Run` returns. An outstanding synchronous write makes that unsafe.
- **Behaviour during draining** is an explicit API contract in design §4.5. Callers can observe the difference through return values, sink output and counters.

I would keep both tests.

### `TestEmitSyncWhileDraining` — deterministic without the hook

There is an existing seam in `Logger.handler`. The tests are already in `package audit`, so they can install a test-only `slog.Handler` wrapper.

1. Wrap the real handler with one that intercepts a particular record, signals entry and waits on a release channel **before delegating** to the real handler.
2. Create an open summary window using `Summarize`.
3. Cancel `Run` and wait for the wrapper to intercept that summary. Use a fake clock so no periodic flush can occur.
4. Call `Emit` with an enabled record. Assert that the dropped counter increases and the queue remains empty.
5. Call `EmitSync` with a different record. Assert that it succeeds, appears in the sink and increments the written counter.
6. Release the summary and wait for `Run` to finish.

This works because `Run` sets `stopped` before closing the windows and calling `writeClosed`. The wrapper holds execution at a known point inside the drain.

**The placement of the blocking operation matters.** Blocking an ordinary `io.Writer` here would also block the synchronous write behind the JSON handler's internal mutex. Wrapping `Handle` before delegation avoids that problem.

A broken implementation that checks `stopped` in `EmitSync`, or sets `syncStopped` before draining, fails deterministically. An implementation that continues accepting asynchronous records fails the counter or queue assertion.

### `TestEmitSyncBlockedShutdown` — the harder case

A channel-blocking sink establishes deterministically that an `EmitSync` write is in progress. Cancellation is straightforward. The difficult part is establishing that `Run` has had an opportunity to return.

**The proposed hook does not fully solve that problem either.** Consider this broken implementation:

```go
if syncBarrierHook != nil {
    syncBarrierHook()
}
return // accidentally omitted the mutex barrier
```

The test can receive the hook signal, check that `Run` has not returned, and release the sink before the `Run` goroutine executes that return. The test passes despite the missing barrier. A hook that blocks until the test releases it makes this particular assertion even less informative.

I also checked `testing/synctest`, since the module targets Go 1.26. Its documentation explicitly excludes `sync.Mutex` acquisition from durably blocking operations. Consequently, `synctest.Wait()` cannot establish quiescence while `Run` is waiting for `syncMu`.

I would combine two tests instead.

**A behavioural test with a bounded negative wait**

- Block `EmitSync` inside the sink.
- Cancel `Run`.
- Observe `l.stopped` under `l.mu`, establishing shutdown progress without adding production instrumentation.
- Check that `Run` does not return within a short bounded interval.
- Release the sink and require both operations to complete.
- Close the sink and verify subsequent `EmitSync` behaviour, including counters and disabled-level precedence.

A missing barrier will normally cause an immediate failure. The remaining weakness is a possible false pass if the scheduler delays `Run` after setting `stopped`.

**A deterministic white-box test of the locking invariant**

While the synchronous write is blocked inside the sink, call `l.syncMu.TryLock()` from the test, with no other potential holder. It must fail. If it succeeds, unlock it and fail the test.

This catches an implementation that releases `syncMu` before writing or never acquires it. It does not independently prove that `Run` acquires the same mutex, which is why I would retain the behavioural test.

The `-race` runs in Task 1 provide additional coverage, although they cannot establish the lifecycle guarantee alone.

### Recommendation

**Remove `syncBarrierHook`.** Use the handler wrapper for deterministic draining coverage and combine the bounded shutdown test with the mutex invariant test. Amend criterion 12 to acknowledge the remaining scheduling limitation, since the proposed hook does not eliminate it either.

## 2. `linkedHook` — affected-object pagination

### Is the property worth testing?

There are two distinct properties here.

| Property | Value |
|---|---|
| Page 2 contains the correct visible refs, links, total and cursors | Observable API correctness |
| Only page 2 incurs linking work | Performance and potentially observable authorisation behaviour |

The first is already substantially covered by `TestFindingDetailAffectedPaging` in `pkg/api/findings_test.go:357`, which exercises 130 affected routes, visibility filtering and cursor traversal.

The second is worth protecting because linking can involve additional authorisation decisions and lazy backend topology construction. A refactor that links everything before slicing could preserve the entire HTTP response while increasing request cost considerably.

### Can it be tested deterministically without the hook?

**Yes, using affected policy objects and a recording `NamedAuthorizer`.**

An ordinary recording `Authorizer` is insufficient. The relevant call sequence is:

1. `affectedOf` calls `visibleAffected`, which calls `v.can` for every affected ref before pagination.
2. `v.can` memoises population decisions in `v.seen`.
3. `l.linked` eventually calls `admitWith`, whose ordinary population checks therefore hit that memo.

Consequently, counting ordinary authoriser calls cannot distinguish page-only linking from eager linking.

However, `pkg/api/link.go` contains a useful distinction in `admitWith`:

```go
if candidate && l.policy[gk] {
    switch {
    case !l.v.canNamed(ref):
        return LinkNone
```

Policy linking requires a **named** authorisation decision. `visible.go` deliberately maintains separate `seen` and `seenNamed` caches when the authoriser implements `NamedAuthorizer`.

I would build the characterization test around that distinction:

1. Reuse the `affectedSource` pattern from `findings_test.go:323`.
2. Construct 51 or more distinct, stored, admitted policy objects of a served policy kind, such as `TrafficPolicy`. They must be genuine admission candidates in the index. Synthetic refs alone will short-circuit before the named check.
3. Use a recording `NamedAuthorizer` that allows population reads and named reads without granting a full read.
4. Choose a finding whose resource, evidence and fix do not independently require named checks on those policies.
5. Request page 2 using a valid cursor. Record only the named checks for the fixture's policy refs during that request.
6. Assert that the named refs are exactly the expected page-2 refs, and verify the returned links.

With 51 visible policies and the existing page size of 50, exactly one affected policy should incur a named check on page 2.

A broken implementation that eagerly links all 51 policies before slicing will issue named checks for the first 50 as well. The test fails deterministically, even if the response JSON is identical.

### What coverage is lost?

The named-authorisation test establishes that off-page policies do not incur that additional work. It cannot prove the exact invocation count of `linked` across every kind of object, particularly when memoisation suppresses repeated checks.

That is a reasonable trade-off. The exact invocation count is an implementation detail. Avoiding unnecessary authorisation work has a concrete operational benefit.

There is also a maintenance cost to the proposed hook. `linked` is shared across multiple response-building paths, so a package-global callback can observe unrelated linking and complicate parallel tests.

### Recommendation

**Remove `linkedHook`.** Use the policy-specific `NamedAuthorizer` characterization test if preserving page-only work warrants the fixture complexity. Otherwise, retain and strengthen the existing pagination test and leave the exact linking loop to code review.

## Summary

| Proposed hook | Keep the property? | Deterministic alternative | Keep the hook? |
|---|---|---|---|
| `syncBarrierHook` for draining | Yes | Test-only `slog.Handler` wrapper | No |
| `syncBarrierHook` for blocked shutdown | Yes, strongly | Partial — mutex invariant plus bounded behavioural test | No |
| `linkedHook` | Yes, for unnecessary authorisation work | Recording `NamedAuthorizer` with admitted policy refs | No |

The audit hook is the only one I would even consider retaining, and its proposed placement falls short of the deterministic proof claimed by the design.

This was a read-only review. I did not edit files or execute the proposed tests.