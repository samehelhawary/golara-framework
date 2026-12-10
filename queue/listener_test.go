package queue

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/events"
)

// The events and listeners used by the queued listener tests.

type orderShipped struct {
	OrderID int    `json:"order_id"`
	Queue   string `json:"queue,omitempty"`
}

var (
	listenerMu   sync.Mutex
	listenerSeen []string
)

func takeListenerSeen() []string {
	listenerMu.Lock()
	defer listenerMu.Unlock()
	s := listenerSeen
	listenerSeen = nil
	return s
}

func seeListener(s string) {
	listenerMu.Lock()
	listenerSeen = append(listenerSeen, s)
	listenerMu.Unlock()
}

// queuedListener is a plain ShouldQueue listener.
type queuedListener struct{ Field string }

func (*queuedListener) ShouldQueue() {}
func (l *queuedListener) Handle(_ context.Context, e orderShipped) error {
	seeListener("handled " + itoa(e.OrderID) + " " + l.Field)
	return nil
}

// customListener chooses its connection, queue and delay per event and
// has options, middleware, a failed handler and a queue condition.
type customListener struct{}

func (customListener) ShouldQueue() {}
func (customListener) Handle(_ context.Context, e orderShipped) error {
	if e.OrderID < 0 {
		return errors.New("negative order")
	}
	seeListener("custom " + itoa(e.OrderID))
	return nil
}
func (customListener) ShouldQueueEvent(e orderShipped) bool { return e.OrderID != 0 }
func (customListener) ViaConnection(orderShipped) string    { return "memory" }
func (customListener) ViaQueue(e orderShipped) string       { return e.Queue }
func (customListener) WithDelay(e orderShipped) time.Duration {
	if e.OrderID == 99 {
		return 10 * time.Second
	}
	return 0
}
func (customListener) OptionsFor(e orderShipped) Options {
	if e.OrderID < 0 {
		return Options{Tries: 1}
	}
	return Options{Tries: 3, MaxExceptions: 2, CountCrashesAsExceptions: true, Backoff: []time.Duration{time.Second, 5 * time.Second},
		Timeout: 30 * time.Second, RetryUntil: time.Unix(1_900_000_000+int64(e.OrderID), 0)}
}
func (customListener) Failed(_ context.Context, e orderShipped, err error) {
	seeListener("failed " + itoa(e.OrderID) + ": " + err.Error())
}
func (customListener) Middleware() []Middleware {
	return []Middleware{MiddlewareFunc(func(ctx context.Context, j *Job, next func(context.Context) error) error {
		seeListener("middleware " + j.Payload1().DisplayName)
		return next(ctx)
	})}
}

// staticListener takes its settings from Options and runs after commit.
type staticListener struct{}

func (staticListener) ShouldQueue()            {}
func (staticListener) ShouldQueueAfterCommit() {}
func (staticListener) Handle(_ context.Context, e orderShipped) error {
	seeListener("static " + itoa(e.OrderID))
	return nil
}
func (staticListener) Options() Options {
	return Options{Connection: "memory", Queue: "listeners", Delay: 5 * time.Second}
}

type unregisteredListener struct{}

func (unregisteredListener) ShouldQueue()                               {}
func (unregisteredListener) Handle(context.Context, orderShipped) error { return nil }

func init() {
	RegisterListener[*queuedListener, orderShipped]("Tests.QueuedListener", func() *queuedListener { return &queuedListener{Field: "fresh"} })
	RegisterListener[customListener, orderShipped]("Tests.CustomListener", func() customListener { return customListener{} })
	RegisterListener[staticListener, orderShipped]("Tests.StaticListener", func() staticListener { return staticListener{} })
}

func itoa(n int) string {
	if n < 0 {
		return "-" + itoa(-n)
	}
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// Payload1 decodes the job's payload, for the tests.
func (j *Job) Payload1() *Payload {
	p, _ := j.Payload()
	return p
}

// queuedEvents returns a dispatcher whose ShouldQueue listeners go to m,
// and m's memory driver.
func queuedEvents(t *testing.T) (*Manager, *events.Dispatcher, *MemoryDriver) {
	t.Helper()
	takeListenerSeen()
	m, _ := newTestManager(t)
	d := events.New()
	d.UseQueue(m.QueueListener)
	c, err := m.Connection("memory")
	if err != nil {
		t.Fatal(err)
	}
	return m, d, c.driver.(*MemoryDriver)
}

func popPayload(t *testing.T, mem *MemoryDriver, queue string) *Payload {
	t.Helper()
	raw, err := mem.Pop(context.Background(), queue)
	if err != nil || raw == nil {
		t.Fatalf("pop %q: %v %v", queue, raw, err)
	}
	p, err := DecodePayload(raw.Body())
	if err != nil {
		t.Fatal(err)
	}
	if err := raw.Release(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestQueuedListenersAreQueued(t *testing.T) {
	// Source: QueuedEventsTest::testQueuedEventHandlersAreQueued
	m, d, mem := queuedEvents(t)
	m.SetDefaultConnection("memory")
	events.ListenHandler[orderShipped](d, &queuedListener{Field: "dispatch-time"})
	if err := events.DispatchTo(context.Background(), d, orderShipped{OrderID: 7}); err != nil {
		t.Fatal(err)
	}
	if got := takeListenerSeen(); len(got) != 0 {
		t.Fatalf("ran at dispatch: %v", got)
	}
	p := popPayload(t, mem, "default")
	if p.DisplayName != "Tests.QueuedListener" || p.Data.CommandName != CallQueuedListenerName ||
		string(p.Data.Command) != `{"class":"Tests.QueuedListener","method":"handle","data":{"order_id":7}}` {
		t.Errorf("payload %s %s %s", p.DisplayName, p.Data.CommandName, p.Data.Command)
	}
	workOnce(t, m, "memory")
	// The worker builds a new listener, as the source does.
	if got := takeListenerSeen(); len(got) != 1 || got[0] != "handled 7 fresh" {
		t.Errorf("handled %v", got)
	}
}

func TestQueuedListenerChoosesConnectionQueueAndDelay(t *testing.T) {
	// Source: QueuedEventsTest::testCustomizedQueuedEventHandlersAreQueued,
	// testQueueIsSetByGetQueueDynamically,
	// testQueueIsSetByGetConnectionDynamically,
	// testDelayIsSetByWithDelayDynamically
	m, d, mem := queuedEvents(t)
	events.ListenHandler[orderShipped](d, customListener{})
	ctx := context.Background()
	if err := events.DispatchTo(ctx, d, orderShipped{OrderID: 99, Queue: "custom"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := mem.Size(ctx, "custom"); n != 1 {
		t.Fatalf("custom queue size %d", n)
	}
	// Delayed by WithDelay: not available yet.
	if raw, _ := mem.Pop(ctx, "custom"); raw != nil {
		t.Error("the delayed listener was available at once")
	}
	if err := events.DispatchTo(ctx, d, orderShipped{OrderID: 5, Queue: "now"}); err != nil {
		t.Fatal(err)
	}
	p := popPayload(t, mem, "now")
	if p.Delay != nil {
		t.Errorf("delay %v", *p.Delay)
	}
	workOnceQueue(t, m, "memory", "now")
	if got := takeListenerSeen(); len(got) != 2 || got[0] != "middleware Tests.CustomListener" || got[1] != "custom 5" {
		t.Errorf("handled %v", got)
	}
}

func workOnceQueue(t *testing.T, m *Manager, conn, queue string) {
	t.Helper()
	w := NewWorker(m, WorkerOptions{Connection: conn, Queues: []string{queue}, Sleep: time.Nanosecond, MaxTries: Unlimited})
	if err := w.RunNextJob(context.Background()); err != nil {
		t.Logf("job error: %v", err)
	}
}

func TestQueuedListenerPropagatesOptions(t *testing.T) {
	// Source: QueuedEventsTest::testQueuePropagateRetryUntilAndMaxExceptions,
	// testQueuePropagatesCountCrashesAsExceptions, testQueuePropagateTries
	_, d, mem := queuedEvents(t)
	events.ListenHandler[orderShipped](d, customListener{})
	if err := events.DispatchTo(context.Background(), d, orderShipped{OrderID: 3, Queue: "opts"}); err != nil {
		t.Fatal(err)
	}
	p := popPayload(t, mem, "opts")
	if p.MaxTries == nil || *p.MaxTries != 3 || p.MaxExceptions == nil || *p.MaxExceptions != 2 || !p.CountCrashesAsExceptions ||
		p.Backoff == nil || *p.Backoff != "1,5" || p.Timeout == nil || *p.Timeout != 30 || p.RetryUntil == nil || *p.RetryUntil != 1_900_000_003 {
		t.Errorf("options: %+v", p)
	}
}

func TestQueuedListenerStaticOptionsAndAfterCommit(t *testing.T) {
	// Source: QueuedEventsTest::testQueueIsSetByGetQueue,
	// testQueueIsSetByGetConnection, testDelayIsSetByWithDelay;
	// ShouldDispatchAfterCommitEventTest (queued listeners after commit)
	_, d, mem := queuedEvents(t)
	var pending []func(context.Context)
	UseAfterCommit(func(ctx context.Context, fn func(context.Context)) { pending = append(pending, fn) })
	t.Cleanup(func() { UseAfterCommit(nil) })
	events.ListenHandler[orderShipped](d, staticListener{})
	ctx := context.Background()
	if err := events.DispatchTo(ctx, d, orderShipped{OrderID: 1}); err != nil {
		t.Fatal(err)
	}
	if n, _ := mem.Size(ctx, "listeners"); n != 0 || len(pending) != 1 {
		t.Fatalf("pushed before the commit: size %d, pending %d", n, len(pending))
	}
	pending[0](ctx)
	if n, _ := mem.Size(ctx, "listeners"); n != 1 {
		t.Errorf("size after commit %d", n)
	}
}

func TestQueuedListenerCondition(t *testing.T) {
	// Source: EventsDispatcherTest::testQueuedEventHandlersAreQueued with
	// shouldQueue returning false (the listener neither queues nor runs)
	_, d, mem := queuedEvents(t)
	events.ListenHandler[orderShipped](d, customListener{})
	if err := events.DispatchTo(context.Background(), d, orderShipped{OrderID: 0, Queue: "c"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := mem.Size(context.Background(), "c"); n != 0 {
		t.Errorf("queued %d", n)
	}
	if got := takeListenerSeen(); len(got) != 0 {
		t.Errorf("ran %v", got)
	}
}

func TestQueuedListenerFailed(t *testing.T) {
	// Source: CallQueuedListener::failed calls the listener's failed method
	// with the event
	m, d, _ := queuedEvents(t)
	events.ListenHandler[orderShipped](d, customListener{})
	if err := events.DispatchTo(context.Background(), d, orderShipped{OrderID: -4, Queue: "f"}); err != nil {
		t.Fatal(err)
	}
	w := NewWorker(m, WorkerOptions{Connection: "memory", Queues: []string{"f"}, Sleep: time.Nanosecond, MaxTries: 1})
	_ = w.RunNextJob(context.Background())
	got := takeListenerSeen()
	if len(got) != 2 || got[1] != "failed -4: negative order" {
		t.Errorf("seen %v", got)
	}
}

func TestQueuedListenerOnSyncConnection(t *testing.T) {
	// Source: QueuedEventsTest (the sync connection runs the listener at once)
	m, d, _ := queuedEvents(t)
	m.SetDefaultConnection("sync")
	events.ListenHandler[orderShipped](d, &queuedListener{})
	if err := events.DispatchTo(context.Background(), d, orderShipped{OrderID: 2}); err != nil {
		t.Fatal(err)
	}
	if got := takeListenerSeen(); len(got) != 1 || got[0] != "handled 2 fresh" {
		t.Errorf("seen %v", got)
	}
}

func TestQueuedListenerErrors(t *testing.T) {
	m, d, _ := queuedEvents(t)
	events.ListenHandler[orderShipped](d, unregisteredListener{})
	err := events.DispatchTo(context.Background(), d, orderShipped{OrderID: 1})
	if !errors.Is(err, ErrListenerNotRegistered) {
		t.Errorf("unregistered listener: %v", err)
	}
	if err := m.QueueListener(context.Background(), &queuedListener{}, "not an event"); err == nil {
		t.Error("a wrong event was queued")
	}
	if err := m.QueueListener(context.Background(), &queuedListener{}, orderShipped{}); err != nil {
		t.Errorf("default connection: %v", err)
	}
	// A job naming an unknown listener fails to run.
	j := &CallQueuedListener{Class: "Tests.Nope", Data: []byte(`{}`)}
	if err := j.Handle(context.Background()); !errors.Is(err, ErrListenerNotRegistered) {
		t.Errorf("Handle: %v", err)
	}
	if err := j.LoadModels(context.Background()); !errors.Is(err, ErrListenerNotRegistered) {
		t.Errorf("LoadModels: %v", err)
	}
	if o := j.Options(); o.Tries != 0 || j.Middleware() != nil || j.DisplayName() != "Tests.Nope" {
		t.Errorf("unknown listener: %+v", o)
	}
	j.Failed(context.Background(), errors.New("x")) // nothing to call
	// An event that does not decode.
	bad := &CallQueuedListener{Class: "Tests.QueuedListener", Data: []byte(`{"order_id":"x"}`)}
	if err := bad.Handle(context.Background()); err == nil || !strings.Contains(err.Error(), "decoding the event") {
		t.Errorf("bad event: %v", err)
	}
	// Registering twice panics; unregistering removes the listener.
	func() {
		defer func() {
			if recover() == nil {
				t.Error("no panic")
			}
		}()
		RegisterListener[*queuedListener, orderShipped]("Tests.QueuedListener", func() *queuedListener { return nil })
	}()
	RegisterListener[unregisteredListener, orderShipped]("Tests.Temp", func() unregisteredListener { return unregisteredListener{} })
	UnregisterListener("Tests.Temp")
	if _, ok := listenerByName("Tests.Temp"); ok {
		t.Error("still registered")
	}
}
