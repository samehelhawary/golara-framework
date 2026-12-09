package seq

import (
	"context"
	"iter"
	"time"

	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// TakeUntilTimeout yields items until the clock in ctx reaches deadline, or
// ctx is done. The deadline is checked after each item is yielded, so the
// item during which it passes is still delivered, as in the source.
//
// onTimeout, if not nil, is called when the deadline stops the sequence: with
// the last item and its 0-based index, or with the zero value and -1 when the
// deadline had already passed before the first item.
func TakeUntilTimeout[T any](ctx context.Context, s iter.Seq[T], deadline time.Time, onTimeout func(last T, index int)) iter.Seq[T] {
	return func(yield func(T) bool) {
		if !chrono.Now(ctx).Before(deadline) {
			if onTimeout != nil {
				var zero T
				onTimeout(zero, -1)
			}
			return
		}
		i := 0
		for v := range s {
			if !yield(v) || ctx.Err() != nil {
				return
			}
			if !chrono.Now(ctx).Before(deadline) {
				if onTimeout != nil {
					onTimeout(v, i)
				}
				return
			}
			i++
		}
	}
}

// Throttle spaces items at least every apart. After each item is consumed it
// sleeps for every minus the time the item took, so slow consumers are not
// slowed further. It stops when ctx is done.
func Throttle[T any](ctx context.Context, s iter.Seq[T], every time.Duration) iter.Seq[T] {
	return func(yield func(T) bool) {
		for v := range s {
			fetched := chrono.Now(ctx)
			if !yield(v) {
				return
			}
			if support.Sleep(ctx, every-chrono.Now(ctx).Sub(fetched)) != nil {
				return
			}
		}
	}
}

// WithHeartbeat calls beat whenever at least interval has passed since the
// sequence started or since the last beat. The check runs as each item is
// pulled, before it is yielded.
func WithHeartbeat[T any](ctx context.Context, s iter.Seq[T], interval time.Duration, beat func()) iter.Seq[T] {
	return func(yield func(T) bool) {
		start := chrono.Now(ctx)
		for v := range s {
			if now := chrono.Now(ctx); now.Sub(start) >= interval {
				beat()
				start = now
			}
			if !yield(v) {
				return
			}
		}
	}
}
