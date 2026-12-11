package bus

import (
	"context"
	"errors"
	"testing"
)

func TestExtendBatches(t *testing.T) {
	// Source: BusServiceProvider::registerBatchServices picks the
	// repository by queue.batching.driver; Golara drivers register here.
	want := NewMemoryBatchRepository()
	var got BatchConfig
	ExtendBatches("test-batches", func(_ context.Context, cfg BatchConfig) (BatchRepository, error) {
		got = cfg
		return want, nil
	})
	t.Cleanup(func() { batchDrivers.Delete("test-batches") })
	f, ok := BatchDriver("test-batches")
	if !ok {
		t.Fatal("driver not registered")
	}
	r, err := f(context.Background(), BatchConfig{Driver: "test-batches", Application: "app"})
	if err != nil || r != want || got.Application != "app" {
		t.Fatalf("factory = %v, %v, %+v", r, err, got)
	}
	if _, ok := BatchDriver("missing"); ok {
		t.Fatal("missing driver found")
	}
}

func TestBatchRepositoryError(t *testing.T) {
	boom := errors.New("boom")
	var r BatchRepository = BatchRepositoryError{Err: boom}
	ctx := context.Background()
	_, e1 := r.Get(ctx, 1, "")
	_, e2 := r.Find(ctx, "x")
	_, e3 := r.Store(ctx, "n", BatchOptions{})
	e4 := r.IncrementTotalJobs(ctx, "x", 1)
	_, e5 := r.DecrementPendingJobs(ctx, "x", "j")
	_, e6 := r.IncrementFailedJobs(ctx, "x", "j")
	e7 := r.MarkAsFinished(ctx, "x")
	e8 := r.Cancel(ctx, "x")
	e9 := r.Delete(ctx, "x")
	ran := false
	e10 := r.Transaction(ctx, func(context.Context) error { ran = true; return nil })
	for i, err := range []error{e1, e2, e3, e4, e5, e6, e7, e8, e9, e10} {
		if !errors.Is(err, boom) {
			t.Errorf("call %d: %v", i+1, err)
		}
	}
	if ran {
		t.Error("transaction ran fn")
	}
}
