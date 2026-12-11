// Package timebox runs a function for at least a minimum duration, so
// that how long it takes does not reveal what it did: the source
// framework's Illuminate\Support\Timebox. The authentication guards use it
// to make failed and successful credential checks take the same time.
package timebox

import (
	"context"
	"time"

	"github.com/samehelhawary/golara-framework/support"
)

// Timebox is passed to the boxed function, which can let the call return
// as soon as it is done. Each call gets its own Timebox.
type Timebox struct{ early bool }

// ReturnEarly lets the call return without waiting out the minimum
// duration: for results that reveal nothing, such as a successful login.
func (t *Timebox) ReturnEarly() *Timebox {
	t.early = true
	return t
}

// DontReturnEarly undoes ReturnEarly.
func (t *Timebox) DontReturnEarly() *Timebox {
	t.early = false
	return t
}

// EarlyReturn reports whether ReturnEarly is in effect.
func (t *Timebox) EarlyReturn() bool { return t.early }

// Call runs fn and, unless fn called ReturnEarly, sleeps until at least
// minimum has passed since the call started. It waits after errors and
// panics too, then returns the error or re-panics. The wait goes through
// support.Sleep, which support.FakeSleep records in tests, and ends early
// when ctx is done.
func Call[T any](ctx context.Context, minimum time.Duration, fn func(*Timebox) (T, error)) (v T, err error) {
	tb := &Timebox{}
	start := time.Now()
	defer func() {
		r := recover()
		if remainder := minimum - time.Since(start); !tb.early && remainder > 0 {
			_ = support.Sleep(ctx, remainder)
		}
		if r != nil {
			panic(r)
		}
	}()
	return fn(tb)
}

// Run is Call for a function that returns only an error.
func Run(ctx context.Context, minimum time.Duration, fn func(*Timebox) error) error {
	_, err := Call(ctx, minimum, func(tb *Timebox) (struct{}, error) { return struct{}{}, fn(tb) })
	return err
}
