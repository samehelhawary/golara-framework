package queue

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Concurrent calls share batches of at most max calls, and each call gets
// its own result.
func TestCoalescer(t *testing.T) {
	var batches, calls atomic.Int64
	var biggest atomic.Int64
	c := &coalescer[int, int]{max: 8, run: func(_ context.Context, in []int) ([]int, error) {
		batches.Add(1)
		calls.Add(int64(len(in)))
		for {
			b := biggest.Load()
			if int64(len(in)) <= b || biggest.CompareAndSwap(b, int64(len(in))) {
				break
			}
		}
		time.Sleep(time.Millisecond) // let the next batch gather
		out := make([]int, len(in))
		for i, v := range in {
			out[i] = v * 2
		}
		return out, nil
	}}
	var wg sync.WaitGroup
	for i := range 200 {
		wg.Go(func() {
			if got, err := c.do(context.Background(), i); err != nil || got != i*2 {
				t.Errorf("do(%d) = %d, %v", i, got, err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 200 {
		t.Errorf("%d calls ran", calls.Load())
	}
	if b := biggest.Load(); b < 2 || b > 8 {
		t.Errorf("largest batch %d, want 2..8", b)
	}
	if batches.Load() >= 200 {
		t.Errorf("%d batches: no call was grouped", batches.Load())
	}
	if c.leading || len(c.waiting) != 0 {
		t.Error("coalescer not idle")
	}
}

// A batch error is every call's error; a short result leaves the zero
// value.
func TestCoalescerErrorsAndShortResults(t *testing.T) {
	boom := errors.New("boom")
	c := &coalescer[int, string]{max: 4, run: func(context.Context, []int) ([]string, error) { return nil, boom }}
	if _, err := c.do(context.Background(), 1); !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
	short := &coalescer[int, string]{max: 4, run: func(context.Context, []int) ([]string, error) { return nil, nil }}
	if got, err := short.do(context.Background(), 1); got != "" || err != nil {
		t.Errorf("short = %q, %v", got, err)
	}
}
