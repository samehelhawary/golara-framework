package timebox_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/timebox"
)

const box = 10 * time.Millisecond

func TestCallExecutesCallback(t *testing.T) {
	got, err := timebox.Call(context.Background(), 0, func(*timebox.Timebox) (int, error) { return 42, nil })
	if got != 42 || err != nil {
		t.Fatalf("Call = %d, %v", got, err)
	}
}

func TestCallWaitsForTheRemainder(t *testing.T) {
	sleep := support.FakeSleep(t)
	_ = timebox.Run(context.Background(), box, func(*timebox.Timebox) error { return nil })
	slept := sleep.Slept()
	if len(slept) != 1 || slept[0] <= 0 || slept[0] > box {
		t.Fatalf("slept %v", slept)
	}
}

func TestCallReallyWaits(t *testing.T) {
	start := time.Now()
	_ = timebox.Run(context.Background(), box, func(*timebox.Timebox) error { return nil })
	if d := time.Since(start); d < box {
		t.Fatalf("returned after %v", d)
	}
}

func TestCallDoesNotSleepWhenReturningEarly(t *testing.T) {
	sleep := support.FakeSleep(t)
	_ = timebox.Run(context.Background(), box, func(tb *timebox.Timebox) error {
		tb.ReturnEarly()
		return nil
	})
	sleep.AssertNeverSlept(t)
}

func TestCallSleepsWhenEarlyReturnIsUndone(t *testing.T) {
	sleep := support.FakeSleep(t)
	_ = timebox.Run(context.Background(), box, func(tb *timebox.Timebox) error {
		if !tb.ReturnEarly().DontReturnEarly().EarlyReturn() {
			return nil
		}
		return errors.New("EarlyReturn should be false")
	})
	sleep.AssertSleptTimes(t, 1)
}

func TestCallWaitsWhenTheCallbackFails(t *testing.T) {
	sleep := support.FakeSleep(t)
	boom := errors.New("exception within the Timebox callback")
	if err := timebox.Run(context.Background(), box, func(*timebox.Timebox) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	sleep.AssertSleptTimes(t, 1)
}

func TestCallWaitsWhenTheCallbackPanics(t *testing.T) {
	sleep := support.FakeSleep(t)
	defer func() {
		if r := recover(); r != "boom" {
			t.Fatalf("recovered %v", r)
		}
		sleep.AssertSleptTimes(t, 1)
	}()
	_ = timebox.Run(context.Background(), box, func(*timebox.Timebox) error { panic("boom") })
}

func TestCallDoesNotSleepWhenReturningEarlyAndFailing(t *testing.T) {
	sleep := support.FakeSleep(t)
	boom := errors.New("boom")
	err := timebox.Run(context.Background(), box, func(tb *timebox.Timebox) error {
		tb.ReturnEarly()
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	sleep.AssertNeverSlept(t)
}

func TestCallStopsWaitingWhenTheContextIsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_ = timebox.Run(ctx, time.Minute, func(*timebox.Timebox) error { return nil })
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("waited %v", d)
	}
}
