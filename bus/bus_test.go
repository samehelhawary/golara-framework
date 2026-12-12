package bus

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/concurrency"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
)

type note struct {
	Text string `json:"text"`
}

var (
	mu   sync.Mutex
	seen []string
)

func take() []string { mu.Lock(); defer mu.Unlock(); s := seen; seen = nil; return s }

func (n note) Handle(context.Context) error {
	mu.Lock()
	seen = append(seen, n.Text)
	mu.Unlock()
	if n.Text == "fail" {
		return errors.New("failed note")
	}
	return nil
}

// queuedNote has queue options, like a job class with $connection,
// $queue and $delay.
type queuedNote struct {
	note
	Conn, Q string
	Wait    int
}

func (n queuedNote) Options() queue.Options {
	return queue.Options{Connection: n.Conn, Queue: n.Q, Delay: time.Duration(n.Wait) * time.Second}
}

type reportJob struct{ note }

type unregistered struct{}

func (unregistered) Handle(context.Context) error { return nil }

func init() {
	queue.Register[note]("Bus.Note")
	queue.Register[queuedNote]("Bus.QueuedNote")
	queue.Register[reportJob]("Bus.ReportJob")
}

// setup returns a dispatcher over sync, memory ("redis" and "cloud" are
// memory too) connections, and the JobQueued events.
func setup(t *testing.T) (*Dispatcher, *queue.Manager, func() []queue.JobQueued) {
	t.Helper()
	take()
	d := events.New()
	m := queue.NewManager(queue.Config{Default: "memory", Connections: map[string]map[string]any{
		"sync":   {"driver": "sync"},
		"memory": {"driver": "memory"},
		"redis":  {"driver": "memory"},
		"cloud":  {"driver": "memory"},
	}}, queue.WithEvents(d))
	var qmu sync.Mutex
	var queued []queue.JobQueued
	events.Listen(d, func(_ context.Context, e queue.JobQueued) error {
		qmu.Lock()
		queued = append(queued, e)
		qmu.Unlock()
		return nil
	})
	return New(m), m, func() []queue.JobQueued {
		qmu.Lock()
		defer qmu.Unlock()
		return append([]queue.JobQueued(nil), queued...)
	}
}

func size(t *testing.T, m *queue.Manager, conn, q string) int64 {
	t.Helper()
	c, err := m.Connection(conn)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := c.Size(context.Background(), q)
	return n
}

// Source: BusDispatcherTest::testCommandsThatShouldQueueIsQueued,
// testCommandsThatShouldQueueIsQueuedUsingCustomQueueAndDelay,
// testOnConnectionOnJobWhenDispatching; BusPendingDispatchTest
func TestDispatchQueues(t *testing.T) {
	d, m, queued := setup(t)
	ctx := context.Background()
	if err := d.Dispatch(ctx, note{"a"}); err != nil {
		t.Fatal(err)
	}
	if len(take()) != 0 || size(t, m, "memory", "default") != 1 {
		t.Error("not queued on the default connection")
	}
	if err := d.Dispatch(ctx, queuedNote{Conn: "redis", Q: "emails", Wait: 30}); err != nil {
		t.Fatal(err)
	}
	q := queued()[1]
	if q.Connection != "redis" || q.Queue != "emails" || q.Delay != 30*time.Second || size(t, m, "redis", "emails") != 1 {
		t.Errorf("job options: %+v", q)
	}
	// Dispatch options win over the job's.
	if err := d.Dispatch(ctx, queuedNote{Conn: "redis", Q: "emails", Wait: 30}, OnConnection("cloud"), OnQueue("high"), WithoutDelay()); err != nil {
		t.Fatal(err)
	}
	q = queued()[2]
	if q.Connection != "cloud" || q.Queue != "high" || q.Delay != 0 {
		t.Errorf("dispatch options: %+v", q)
	}
	if err := d.Dispatch(ctx, note{"b"}, Delay(time.Minute)); err != nil || queued()[3].Delay != time.Minute {
		t.Errorf("Delay: %v", err)
	}
	if err := d.Dispatch(ctx, note{}, OnConnection("missing")); err == nil {
		t.Error("missing connection")
	}
	if err := d.Dispatch(ctx, unregistered{}); !errors.Is(err, queue.ErrNotRegistered) {
		t.Errorf("unregistered: %v", err)
	}
	if d.Queues() != m {
		t.Error("Queues")
	}
}

// Source: BusDispatcherTest::testCommandsAreDispatchedWithQueueRoute,
// testCommandsAreForwardedToConnectionByQueueName, testExplicitConnectionWinsOverForwardedQueue
func TestDispatchRoutes(t *testing.T) {
	d, m, queued := setup(t)
	ctx := context.Background()
	queue.Route[reportJob](m.Routes(), "high-priority")
	m.Routes().Forward("reports", "processing", "cloud")
	if err := d.Dispatch(ctx, reportJob{}); err != nil || queued()[0].Queue != "high-priority" || queued()[0].Connection != "memory" {
		t.Errorf("route: %v %+v", err, queued())
	}
	if err := d.Dispatch(ctx, note{}, OnQueue("reports")); err != nil || queued()[1].Connection != "cloud" || queued()[1].Queue != "reports" {
		t.Errorf("forward: %+v", queued()[1])
	}
	if err := d.Dispatch(ctx, queuedNote{Q: "reports"}); err != nil || queued()[2].Connection != "cloud" {
		t.Errorf("forward by job queue: %+v", queued()[2])
	}
	if err := d.Dispatch(ctx, note{}, OnConnection("redis"), OnQueue("reports")); err != nil || queued()[3].Connection != "redis" {
		t.Errorf("explicit connection: %+v", queued()[3])
	}
}

// Source: BusDispatcherTest::testDispatchNowShouldNeverQueue;
// QueueSyncQueueTest via DispatchSync
func TestDispatchSyncAndNow(t *testing.T) {
	d, m, queued := setup(t)
	ctx := context.Background()
	if err := d.DispatchSync(ctx, note{"sync"}, OnQueue("x")); err != nil || strings.Join(take(), ",") != "sync" {
		t.Errorf("DispatchSync: %v", err)
	}
	if err := d.DispatchSync(ctx, note{"fail"}); err == nil || err.Error() != "failed note" {
		t.Errorf("DispatchSync error: %v", err)
	}
	take()
	var trail []string
	d.PipeThrough(func(ctx context.Context, job queue.Handler, next func(context.Context) error) error {
		trail = append(trail, "pipe")
		return next(ctx)
	})
	if err := d.DispatchNow(ctx, unregistered{}); err != nil || len(trail) != 1 {
		t.Errorf("DispatchNow: %v %v", err, trail)
	}
	if err := d.DispatchNow(ctx, note{"now"}); err != nil || len(queued()) != 0 || size(t, m, "memory", "") != 0 || take()[0] != "now" {
		t.Error("DispatchNow queued")
	}
}

// Source: JobDispatchingTest::testDispatchesConditionallyWithBoolean,
// testDoesNotDispatchConditionallyWithBoolean
func TestDispatchConditionally(t *testing.T) {
	d, m, _ := setup(t)
	ctx := context.Background()
	_ = d.DispatchIf(ctx, false, note{})
	_ = d.DispatchUnless(ctx, true, note{})
	if size(t, m, "memory", "") != 0 {
		t.Error("dispatched on a false condition")
	}
	_ = d.DispatchIf(ctx, true, note{})
	_ = d.DispatchUnless(ctx, false, note{})
	if size(t, m, "memory", "") != 2 {
		t.Error("not dispatched on a true condition")
	}
}

// Source: JobDispatchingTest::testCanDisableDispatchingAfterResponse
func TestDispatchAfterResponse(t *testing.T) {
	d, _, _ := setup(t)
	var reported []error
	d.ReportTo(func(_ context.Context, err error) { reported = append(reported, err) })
	ctx := concurrency.WithSync(context.Background())
	d.DispatchAfterResponse(ctx, note{"after"})
	if got := take(); len(got) != 1 {
		t.Errorf("after response: %v", got)
	}
	d.WithoutDispatchingAfterResponses()
	d.DispatchAfterResponse(context.Background(), note{"fail"})
	if len(take()) != 1 || len(reported) != 1 {
		t.Errorf("without after response: %v", reported)
	}
	d.WithDispatchingAfterResponses()
	d.DispatchAfterResponse(ctx, note{"fail"})
	if len(reported) != 2 {
		t.Error("deferred error not reported")
	}
	(&Dispatcher{}).report(ctx, errors.New("dropped"))
}

// Source: BusDispatcherTest::testDispatchBulk
func TestBulk(t *testing.T) {
	d, m, _ := setup(t)
	ctx := context.Background()
	if err := d.Bulk(ctx, []queue.Handler{note{}, note{}, queuedNote{Q: "high"}}); err != nil {
		t.Fatal(err)
	}
	if size(t, m, "memory", "default") != 2 || size(t, m, "memory", "high") != 1 {
		t.Error("bulk")
	}
	if err := d.Bulk(ctx, []queue.Handler{unregistered{}, note{}}); err == nil {
		t.Error("bulk error hidden")
	}
}

// Source: QueueConnectionTest (after-commit dispatches)
func TestCommitOptions(t *testing.T) {
	var pending []func(context.Context)
	queue.UseAfterCommit(func(_ context.Context, fn func(context.Context)) { pending = append(pending, fn) })
	t.Cleanup(func() { queue.UseAfterCommit(nil) })
	d, m, _ := setup(t)
	ctx := context.Background()
	_ = d.Dispatch(ctx, note{}, AfterCommit())
	if size(t, m, "memory", "") != 0 || len(pending) != 1 {
		t.Fatal("AfterCommit pushed at once")
	}
	pending[0](ctx)
	_ = d.Dispatch(ctx, note{}, BeforeCommit())
	if size(t, m, "memory", "") != 2 {
		t.Error("BeforeCommit waited")
	}
}

func TestPackageFunctions(t *testing.T) {
	if Default() != nil {
		SetDefault(nil)
	}
	ctx := context.Background()
	if err := Dispatch(ctx, note{}); !errors.Is(err, ErrNoDispatcher) {
		t.Errorf("no dispatcher: %v", err)
	}
	if err := DispatchAfterResponse(ctx, note{}); !errors.Is(err, ErrNoDispatcher) {
		t.Error("no dispatcher")
	}
	if err := DispatchNow(ctx, note{"bare"}); err != nil || take()[0] != "bare" {
		t.Error("DispatchNow without dispatcher")
	}
	d, m, _ := setup(t)
	SetDefault(d)
	t.Cleanup(func() { SetDefault(nil) })
	if From(ctx) != d {
		t.Error("default")
	}
	other, _, _ := setup(t)
	if From(WithDispatcher(ctx, other)) != other {
		t.Error("ctx dispatcher")
	}
	if err := Dispatch(ctx, note{"q"}); err != nil || size(t, m, "memory", "") != 1 {
		t.Errorf("Dispatch: %v", err)
	}
	if err := DispatchSync(ctx, note{"s"}); err != nil || take()[0] != "s" {
		t.Errorf("DispatchSync: %v", err)
	}
	_ = DispatchIf(ctx, false, note{})
	_ = DispatchUnless(ctx, false, note{})
	if size(t, m, "memory", "") != 2 {
		t.Error("conditional")
	}
	if err := DispatchNow(ctx, note{"n"}); err != nil || take()[0] != "n" {
		t.Error("DispatchNow")
	}
	if err := DispatchAfterResponse(concurrency.WithSync(ctx), note{"ar"}); err != nil || take()[0] != "ar" {
		t.Error("DispatchAfterResponse")
	}
}

func BenchmarkBusDispatchSync(b *testing.B) {
	m := queue.NewManager(queue.Config{Default: "sync"}, queue.WithEvents(events.New()))
	d := New(m)
	ctx := WithDispatcher(context.Background(), d)
	b.ReportAllocs()
	for b.Loop() {
		if err := Dispatch(ctx, note{"x"}); err != nil {
			b.Fatal(err)
		}
		take()
	}
}
