package middleware_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/queue/middleware"
)

var (
	batchMu  sync.Mutex
	batchRan []string
)

// batchedJob skips when its batch was cancelled.
type batchedJob struct {
	Name string `json:"name"`
}

func (batchedJob) Middleware() []queue.Middleware {
	return []queue.Middleware{middleware.SkipIfBatchCancelled{}}
}

func (j batchedJob) Handle(context.Context) error {
	batchMu.Lock()
	batchRan = append(batchRan, j.Name)
	batchMu.Unlock()
	if j.Name == "fail" {
		return errors.New("failed")
	}
	return nil
}

func init() { queue.Register[batchedJob]("MwTests.BatchedJob") }

// Source: SkipIfBatchCancelledTest::testJobsAreSkippedOnceBatchIsCancelled.
func TestSkipIfBatchCancelled(t *testing.T) {
	batchMu.Lock()
	batchRan = nil
	batchMu.Unlock()
	m := queue.NewManager(queue.Config{Default: "memory", Connections: map[string]map[string]any{
		"memory": {"driver": "memory"},
	}})
	t.Cleanup(func() { _ = m.Close() })
	d := bus.New(m)
	ctx := context.Background()
	b, err := d.Batch(batchedJob{"fail"}, batchedJob{"skipped"}).Dispatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A job outside a batch runs.
	if err := d.Dispatch(ctx, batchedJob{"alone"}); err != nil {
		t.Fatal(err)
	}
	w := queue.NewWorker(m, queue.WorkerOptions{StopWhenEmpty: true, Sleep: time.Millisecond, Timeout: -1})
	if _, err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(batchRan, []string{"fail", "alone"}) {
		t.Fatalf("ran %q", batchRan)
	}
	if b, _ = b.Fresh(ctx); !b.Cancelled() || b.PendingJobs != 1 {
		t.Fatalf("batch = %+v", b)
	}
}
