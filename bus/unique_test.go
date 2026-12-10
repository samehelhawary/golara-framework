package bus

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
)

type uniqueNote struct {
	note
	ID string `json:"id"`
}

func (uniqueNote) ShouldBeUnique()    {}
func (n uniqueNote) UniqueID() string { return n.ID }

func init() { queue.Register[uniqueNote]("Bus.UniqueNote") }

func uniqueSetup(t *testing.T) (*Dispatcher, *queue.Manager, *cache.Memory, func() []queue.UniqueJobSkipped) {
	t.Helper()
	take()
	store := cache.NewMemory()
	ev := events.New()
	m := queue.NewManager(queue.Config{Default: "memory", Connections: map[string]map[string]any{
		"sync":   {"driver": "sync"},
		"memory": {"driver": "memory"},
		"broken": {"driver": "broken"},
	}}, queue.WithEvents(ev), queue.WithCache(func() (cache.LockStore, error) { return store, nil }))
	m.Extend("broken", func(queue.DriverConfig) (queue.Driver, error) { return brokenDriver{}, nil })
	var skipped []queue.UniqueJobSkipped
	events.Listen(ev, func(_ context.Context, e queue.UniqueJobSkipped) error { skipped = append(skipped, e); return nil })
	return New(m), m, store, func() []queue.UniqueJobSkipped { return skipped }
}

var errPush = errors.New("push failed")

type brokenDriver struct{}

func (brokenDriver) Push(context.Context, string, []byte, time.Duration) (string, error) {
	return "", errPush
}
func (brokenDriver) Pop(context.Context, string) (queue.RawJob, error) { return nil, nil }
func (brokenDriver) Size(context.Context, string) (int64, error)       { return 0, nil }

func locked(t *testing.T, store *cache.Memory, job queue.Handler) bool {
	t.Helper()
	key, err := queue.UniqueLockKey(job)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := store.Lock(key, 0).IsLocked(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestDispatchUniqueJobs(t *testing.T) {
	// Source: UniqueJobTest::testUniqueJobsAreNotDispatched,
	// PendingDispatch::shouldDispatch
	d, m, store, skipped := uniqueSetup(t)
	ctx := context.Background()
	job := uniqueNote{note: note{Text: "u"}, ID: "1"}
	if err := d.Dispatch(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := Dispatch(WithDispatcher(ctx, d), job); err != nil {
		t.Fatal(err)
	}
	c, _ := m.Connection("memory")
	if n, _ := c.Size(ctx, ""); n != 1 || len(skipped()) != 1 {
		t.Fatalf("queued %d, skipped %d", n, len(skipped()))
	}
	// The worker releases the lock with the owner from the payload.
	w := queue.NewWorker(m, queue.WorkerOptions{Connection: "memory"})
	if err := w.RunNextJob(ctx); err != nil {
		t.Fatal(err)
	}
	if locked(t, store, job) {
		t.Fatal("lock kept after the job ran")
	}
	// Sync: the lock is held while it runs and released after.
	if err := d.Dispatch(ctx, job, OnConnection("sync")); err != nil {
		t.Fatal(err)
	}
	if locked(t, store, job) || len(take()) != 2 {
		t.Error("sync unique job")
	}
}

func TestDispatchSyncTakesNoUniqueLock(t *testing.T) {
	// Source: Dispatcher::dispatchSync skips PendingDispatch.
	d, _, store, _ := uniqueSetup(t)
	ctx := context.Background()
	job := uniqueNote{note: note{Text: "s"}, ID: "2"}
	key, _ := queue.UniqueLockKey(job)
	held := store.Lock(key, 0)
	if ok, _ := held.Get(ctx); !ok {
		t.Fatal("setup")
	}
	if err := d.DispatchSync(ctx, job); err != nil {
		t.Fatal(err)
	}
	if got := take(); len(got) != 1 {
		t.Errorf("DispatchSync skipped: %v", got)
	}
}

func TestUniqueLockReleasedWhenThePushFails(t *testing.T) {
	// Source: PendingDispatch::__destruct releases on a dispatch error.
	d, _, store, _ := uniqueSetup(t)
	job := uniqueNote{note: note{Text: "b"}, ID: "3"}
	if err := d.Dispatch(context.Background(), job, OnConnection("broken")); !errors.Is(err, errPush) {
		t.Fatalf("err %v", err)
	}
	if locked(t, store, job) {
		t.Error("lock kept after a failed push")
	}
}

func TestDispatchAfterResponseUnique(t *testing.T) {
	// Source: PendingDispatch::afterResponse with ShouldBeUnique.
	d, _, store, skipped := uniqueSetup(t)
	d.WithoutDispatchingAfterResponses()
	ctx := context.Background()
	job := uniqueNote{note: note{Text: "a"}, ID: "4"}
	d.DispatchAfterResponse(ctx, job)
	if got := take(); len(got) != 1 || locked(t, store, job) {
		t.Fatalf("ran %v, locked %v", got, locked(t, store, job))
	}
	key, _ := queue.UniqueLockKey(job)
	if ok, _ := store.Lock(key, 0).Get(ctx); !ok {
		t.Fatal("setup")
	}
	d.DispatchAfterResponse(ctx, job)
	if got := take(); len(got) != 0 || len(skipped()) != 1 {
		t.Errorf("ran %v while locked", got)
	}
}

func TestUniqueWithoutCacheFails(t *testing.T) {
	d, _, _ := setup(t)
	if err := d.Dispatch(context.Background(), uniqueNote{ID: "x"}); !errors.Is(err, queue.ErrNoCache) {
		t.Errorf("err %v", err)
	}
}
