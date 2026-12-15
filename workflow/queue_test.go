package workflow_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/workflow"
)

// queues returns a context with a bus over a memory queue and a sync
// one, a worker for the memory queue, and the clock they share.
func queues(t *testing.T) (context.Context, func(), *chrono.Fake) {
	t.Helper()
	clock := chrono.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	qm := queue.NewManager(queue.Config{Default: "memory", Connections: map[string]map[string]any{
		"memory": {"driver": "memory"},
		"sync":   {"driver": "sync"},
	}}, queue.WithClock(clock))
	m := workflow.New(workflow.NewMemory(), workflow.WithClock(clock))
	ctx := workflow.WithManager(bus.WithDispatcher(context.Background(), bus.New(qm)), m)
	work := func() {
		t.Helper()
		w := queue.NewWorker(qm, queue.WorkerOptions{StopWhenEmpty: true})
		if _, err := w.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, work, clock
}

func TestRunsOnTheQueue(t *testing.T) {
	reset()
	ctx, work, clock := queues(t)
	id, err := workflow.Start(ctx, Onboard{UserID: 9})
	if err != nil {
		t.Fatal(err)
	}
	work()
	info, _ := workflow.Find(ctx, id)
	if info.Status != workflow.StatusSleeping || count("load user") != 1 {
		t.Fatalf("after the first job: %s, %v", info.Status, calls)
	}
	work() // nothing is due
	if count("welcome") != 0 {
		t.Fatal("ran before the sleep ended")
	}
	clock.Set(clock.Now().Add(72 * time.Hour))
	work()
	if info, _ := workflow.Find(ctx, id); info.Status != workflow.StatusCompleted || count("welcome") != 1 || count("load user") != 1 {
		t.Fatalf("after the sleep: %s, %v", info.Status, calls)
	}
}

func TestSyncQueueCannotDelay(t *testing.T) {
	ctx, _, _ := queues(t)
	_, err := workflow.Start(ctx, Onboard{UserID: 1}, workflow.OnConnection("sync"))
	if !errors.Is(err, workflow.ErrQueueCannotDelay) {
		t.Fatalf("err = %v", err)
	}
}
