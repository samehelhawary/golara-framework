// Package support holds small general-purpose helpers: [Retry] with backoff,
// [Rescue], [Tap], [With], [Transform], [Blank] and [Filled], the [Option]
// type, memoization ([Once], [OnceErr], [Memo]), weighted random outcomes
// ([Lottery]), a fakeable [Sleep] and timing helpers ([Measure]).
//
// Sleeping goes through a package-level sleeper so tests can record sleeps
// instead of waiting:
//
//	fake := support.FakeSleep(t)
//	_, _ = support.Retry(ctx, 3, call, support.SleepFor(100*time.Millisecond))
//	fake.AssertSequence(t, 100*time.Millisecond, 100*time.Millisecond)
//
// Fakes installed with a testing.TB are removed when the test ends. They
// replace process-wide state, so such tests must not run in parallel with
// others that sleep or draw lotteries.
package support

// TB is the part of testing.TB the fakes and assertions in this package use.
type TB interface {
	Helper()
	Cleanup(func())
	Errorf(format string, args ...any)
}
