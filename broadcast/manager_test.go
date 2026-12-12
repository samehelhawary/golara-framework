package broadcast

import (
	"context"
	"encoding/json"
	stderrors "errors"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/routing"
)

// env is a manager whose default connection records, over a bus with a
// memory queue, and an events dispatcher that broadcasts through it.
type env struct {
	m      *Manager
	rec    *Recorder
	queues *queue.Manager
	bus    *bus.Dispatcher
	events *events.Dispatcher
	ctx    context.Context
}

func newEnv(t *testing.T) *env {
	t.Helper()
	d := events.New()
	qm := queue.NewManager(queue.Config{Default: "memory", Connections: map[string]map[string]any{
		"sync":   {"driver": "sync"},
		"memory": {"driver": "memory"},
		"other":  {"driver": "memory"},
	}}, queue.WithEvents(d), queue.WithCache(func() (cache.LockStore, error) { return cache.NewMemory(), nil }))
	b := bus.New(qm)
	m := NewManager(Config{Default: "rec", Connections: map[string]map[string]any{
		"log": {"driver": "log"},
	}}, WithBus(b))
	rec := NewRecorder()
	m.Set("rec", rec)
	d.UseBroadcast(IsBroadcast, m.Queue)
	ctx := events.WithDispatcher(WithManager(context.Background(), m), d)
	return &env{m: m, rec: rec, queues: qm, bus: b, events: d, ctx: ctx}
}

// size is the number of jobs waiting on a queue.
func (e *env) size(t *testing.T, conn, q string) int64 {
	t.Helper()
	c, err := e.queues.Connection(conn)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := c.Size(context.Background(), q)
	return n
}

// work runs the next job of a connection's queue.
func (e *env) work(t *testing.T, conn, q string) {
	t.Helper()
	w := queue.NewWorker(e.queues, queue.WorkerOptions{Connection: conn, Queues: []string{q}})
	if err := w.RunNextJob(e.ctx); err != nil {
		t.Fatal(err)
	}
}

// shipped is a broadcast event with every optional method.
type shipped struct {
	ID      int    `json:"id"`
	Secret  string `json:"-"`
	Skip    bool   `json:"-"`
	Now     bool   `json:"-"`
	Q       string `json:"-"`
	Conns   []string
	payload map[string]any
}

func (e shipped) BroadcastOn() []Channel {
	return []Channel{Private("orders." + string(rune('0'+e.ID))), Public("all")}
}
func (e shipped) BroadcastWhen() bool            { return !e.Skip }
func (e shipped) ShouldBroadcastNow() bool       { return e.Now }
func (e shipped) BroadcastQueue() string         { return e.Q }
func (e shipped) BroadcastConnections() []string { return e.Conns }
func (e shipped) BroadcastWith() map[string]any  { return e.payload }

// plain broadcasts its JSON.
type plain struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

func (plain) BroadcastOn() []Channel { return []Channel{Public("plain")} }

type named struct{ plain }

func (named) BroadcastAs() string { return "custom.name" }

// Source: BroadcastEventTest::testBasicEventBroadcastParameterFormatting,
// testManualParameterSpecification
func TestRender(t *testing.T) {
	name, ds, err := Render(&plain{Name: "a", Count: 1 << 60}, "", nil)
	if err != nil || name != "broadcast.plain" || len(ds) != 1 {
		t.Fatalf("render = %q %v %v", name, ds, err)
	}
	want := map[string]any{"name": "a", "count": json.Number("1152921504606846976"), "socket": nil}
	if !reflect.DeepEqual(ds[0].Payload, want) || !reflect.DeepEqual(ds[0].Channels, []string{"plain"}) || ds[0].Connection != "" {
		t.Errorf("delivery = %+v", ds[0])
	}
	_, ds, _ = Render(shipped{ID: 1, payload: map[string]any{"k": "v"}}, "1.2", nil)
	if !reflect.DeepEqual(ds[0].Payload, map[string]any{"k": "v", "socket": "1.2"}) ||
		!reflect.DeepEqual(ds[0].Channels, []string{"private-orders.1", "all"}) {
		t.Errorf("manual = %+v", ds[0])
	}
	if name, _, _ := Render(named{}, "", nil); name != "custom.name" {
		t.Errorf("BroadcastAs = %q", name)
	}
	// Without channels nothing is delivered.
	if _, ds, _ := Render(noChannels{}, "", nil); ds != nil {
		t.Errorf("no channels = %v", ds)
	}
	// A non-object event has an empty payload.
	if _, ds, _ := Render(scalar(3), "", nil); !reflect.DeepEqual(ds[0].Payload, map[string]any{"socket": nil}) {
		t.Errorf("scalar = %v", ds[0].Payload)
	}
	if _, _, err := Render(broken{}, "", nil); err == nil {
		t.Error("unencodable event rendered")
	}
}

type noChannels struct{}

func (noChannels) BroadcastOn() []Channel { return nil }

type scalar int

func (scalar) BroadcastOn() []Channel { return []Channel{Public("s")} }

type broken struct{ F func() }

func (broken) BroadcastOn() []Channel { return []Channel{Public("b")} }

// perConnection overrides channels and payload for one connection.
type perConnection struct{}

func (perConnection) BroadcastOn() []Channel         { return []Channel{Public("default")} }
func (perConnection) BroadcastConnections() []string { return []string{"", "log"} }
func (perConnection) BroadcastWith() map[string]any  { return map[string]any{"a": 1} }
func (perConnection) BroadcastOnConnection(c string) []Channel {
	if c == "log" {
		return []Channel{Public("logged")}
	}
	return nil
}
func (perConnection) BroadcastWithConnection(c string) map[string]any {
	if c == "log" {
		return map[string]any{"b": 2}
	}
	return nil
}

// Source: BroadcastEventTest::testSpecificBroadcasterGiven,
// testSpecificChannelsPerConnection, testSpecificPayloadPerConnection
func TestRenderConnections(t *testing.T) {
	_, ds, err := Render(perConnection{}, "9.9", nil)
	if err != nil || len(ds) != 2 {
		t.Fatalf("deliveries = %v %v", ds, err)
	}
	if ds[0].Connection != "" || !reflect.DeepEqual(ds[0].Channels, []string{"default"}) ||
		!reflect.DeepEqual(ds[0].Payload, map[string]any{"a": 1, "socket": "9.9"}) {
		t.Errorf("default = %+v", ds[0])
	}
	if ds[1].Connection != "log" || !reflect.DeepEqual(ds[1].Channels, []string{"logged"}) ||
		!reflect.DeepEqual(ds[1].Payload, map[string]any{"b": 2, "socket": "9.9"}) {
		t.Errorf("log = %+v", ds[1])
	}
	_, ds, _ = Render(perConnection{}, "", []string{"x"})
	if len(ds) != 1 || ds[0].Connection != "x" {
		t.Errorf("via = %+v", ds)
	}
}

// Source: BroadcastManagerTest::testEventCanBeBroadcastNow,
// testEventsCanBeBroadcast
func TestQueue(t *testing.T) {
	e := newEnv(t)
	if err := events.DispatchTo(e.ctx, e.events, shipped{ID: 1}); err != nil {
		t.Fatal(err)
	}
	if len(e.rec.Messages()) != 0 || e.size(t, "memory", "default") != 1 {
		t.Fatal("not queued")
	}
	e.work(t, "memory", "default")
	msgs := e.rec.Messages()
	if len(msgs) != 1 || msgs[0].Event != "broadcast.shipped" ||
		!reflect.DeepEqual(msgs[0].Channels, []string{"private-orders.1", "all"}) ||
		!reflect.DeepEqual(msgs[0].Payload, map[string]any{"id": json.Number("1"), "Conns": nil, "socket": nil}) {
		t.Errorf("messages = %+v", msgs)
	}
	e.rec.Reset()

	if err := e.events.Dispatch(e.ctx, shipped{ID: 2, Now: true}); err != nil {
		t.Fatal(err)
	}
	if msgs := e.rec.Messages(); len(msgs) != 1 || msgs[0].Channels[0] != "private-orders.2" {
		t.Errorf("now = %+v", msgs)
	}
	e.rec.Reset()

	// BroadcastWhen false: nothing.
	_ = e.events.Dispatch(e.ctx, shipped{Skip: true})
	if len(e.rec.Messages()) != 0 || e.size(t, "memory", "default") != 0 {
		t.Error("broadcast despite BroadcastWhen")
	}

	// BroadcastQueue.
	_ = e.events.Dispatch(e.ctx, shipped{ID: 3, Q: "broadcasts"})
	if e.size(t, "memory", "broadcasts") != 1 {
		t.Error("BroadcastQueue ignored")
	}

	// The listeners still run.
	ran := false
	events.Listen(e.events, func(context.Context, plain) error { ran = true; return nil })
	_ = events.DispatchTo(e.ctx, e.events, plain{Name: "x"})
	if !ran || e.size(t, "memory", "default") != 1 {
		t.Error("listener or broadcast missing")
	}
	if err := e.m.Queue(e.ctx, "not an event"); err == nil {
		t.Error("non-broadcast event queued")
	}
}

// configured has queue options.
type configured struct{ plain }

func (configured) Options() queue.Options {
	return queue.Options{Connection: "other", Queue: "q1", Tries: 3, Timeout: time.Minute, Backoff: []time.Duration{time.Second}, MaxExceptions: 2}
}
func (configured) DeleteWhenMissingModels() bool { return false }

// Source: BroadcastEventTest::testBroadcastEventProperties (tries, timeout,
// backoff, maxExceptions taken from the event), BroadcastManager::queue
// (connection and queue from the event)
func TestQueueOptions(t *testing.T) {
	e := newEnv(t)
	_ = e.events.Dispatch(e.ctx, configured{})
	if e.size(t, "other", "q1") != 1 {
		t.Fatal("event connection/queue ignored")
	}
	j, err := NewJob(configured{}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	o := j.(queue.Configurable).Options()
	if o.Tries != 3 || o.Timeout != time.Minute || o.MaxExceptions != 2 || len(o.Backoff) != 1 || o.DeleteWhenMissingModels {
		t.Errorf("options = %+v", o)
	}
	j, _ = NewJob(plain{}, "", nil)
	if o := j.(queue.Configurable).Options(); !o.DeleteWhenMissingModels || o.Tries != 0 {
		t.Errorf("default options = %+v", o)
	}
	if j.(queue.DisplayNamer).DisplayName() != "broadcast.plain" {
		t.Error("display name")
	}
	j, _ = NewJob(afterCommit{}, "", nil)
	if o := j.(queue.Configurable).Options(); o.AfterCommit == nil || !*o.AfterCommit {
		t.Errorf("after commit = %+v", o)
	}
}

type afterCommit struct{ plain }

func (afterCommit) ShouldQueueAfterCommit() {}

// unique is a ShouldBeUnique broadcast event.
type unique struct{ plain }

func (unique) ShouldBeUnique()          {}
func (unique) UniqueID() string         { return "u-1" }
func (unique) UniqueFor() time.Duration { return time.Hour }

// Source: BroadcastManagerTest::testUniqueEventsCanBeBroadcast
func TestUniqueJob(t *testing.T) {
	j, err := NewJob(unique{plain{Name: "x"}}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	u, ok := j.(*UniqueJob)
	if !ok || u.UniqueID() != "u-1" || u.UniqueFor() != time.Hour {
		t.Fatalf("job = %#v", j)
	}
	u.ShouldBeUnique()
	data, _ := json.Marshal(u)
	var back UniqueJob
	if err := json.Unmarshal(data, &back); err != nil || back.ID != "u-1" || back.For != time.Hour || back.Event != "broadcast.unique" {
		t.Errorf("round trip = %+v %v", back, err)
	}
	if err := back.UnmarshalJSON([]byte("{")); err == nil {
		t.Error("bad JSON accepted")
	}
	e := newEnv(t)
	for range 2 {
		if err := e.events.Dispatch(e.ctx, unique{}); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.size(t, "memory", "default"); n != 1 {
		t.Fatalf("queued %d unique broadcasts", n)
	}
	e.work(t, "memory", "default")
	if len(e.rec.Messages()) != 1 {
		t.Error("unique broadcast not sent")
	}
}

// failing broadcasts on a connection that is not defined.
type failing struct{ plain }

func (failing) BroadcastConnections() []string { return []string{"missing"} }
func (failing) ShouldBroadcastNow() bool       { return true }

type rescued struct{ failing }

func (rescued) ShouldRescue() {}

// Source: BroadcastManager::queue with ShouldRescue
func TestRescue(t *testing.T) {
	e := newEnv(t)
	if err := e.events.Dispatch(e.ctx, failing{}); err == nil || !strings.Contains(err.Error(), "Broadcast connection [missing] is not defined") {
		t.Errorf("err = %v", err)
	}
	var reported error
	e.m.report = func(_ context.Context, err error) { reported = err }
	if err := e.events.Dispatch(e.ctx, rescued{}); err != nil || reported == nil {
		t.Errorf("rescue: err %v reported %v", err, reported)
	}
	e.m.report = nil
	if err := e.events.Dispatch(e.ctx, rescued{}); err != nil {
		t.Error(err)
	}
	if err := e.m.Queue(e.ctx, broken{}); err == nil {
		t.Error("render error lost")
	}
}

// registered is re-rendered by the worker.
type registered struct {
	N int `json:"n"`
}

var (
	regMu     sync.Mutex
	regFailed []error
)

func (r registered) BroadcastOn() []Channel        { return []Channel{Public("reg")} }
func (r registered) BroadcastWith() map[string]any { return map[string]any{"n": r.N * 10} }
func (registered) Failed(_ context.Context, err error) {
	regMu.Lock()
	regFailed = append(regFailed, err)
	regMu.Unlock()
}
func (registered) Middleware() []queue.Middleware { return nil }

// Source: BroadcastEvent serializing the event (SerializesModels): the
// worker renders the registered event again.
func TestRegisteredEvent(t *testing.T) {
	RegisterEvent[registered]("App.Events.Registered")
	defer UnregisterEvent("App.Events.Registered")
	defer func() {
		if recover() == nil {
			t.Error("double registration accepted")
		}
	}()
	e := newEnv(t)
	_ = e.events.Dispatch(e.ctx, registered{N: 4})
	e.work(t, "memory", "default")
	if msgs := e.rec.Messages(); len(msgs) != 1 || msgs[0].Payload["n"] != 40 {
		t.Errorf("messages = %+v", msgs)
	}
	j, _ := NewJob(registered{N: 1}, "", nil)
	job := j.(*Job)
	if job.Type != "App.Events.Registered" || string(job.Data) != `{"n":1}` {
		t.Errorf("job = %+v", job)
	}
	job.decoded = nil
	job.Failed(context.Background(), stderrors.New("x"))
	if len(regFailed) != 1 || job.Middleware() != nil {
		t.Error("Failed not proxied")
	}
	bad := &Job{Type: "nope"}
	if err := bad.Handle(e.ctx); err == nil {
		t.Error("unknown type")
	}
	bad = &Job{Type: "App.Events.Registered", Data: json.RawMessage(`"x"`)}
	if err := bad.Handle(e.ctx); err == nil {
		t.Error("bad data")
	}
	if err := (&Job{}).Handle(context.Background()); err == nil {
		t.Error("no manager")
	}
	RegisterEvent[registered]("App.Events.Registered")
}

// Source: BroadcastManagerTest::testThrowExceptionWhenUnknownStoreIsUsed,
// testCustomDriverClosureBoundObjectIsBroadcastManager,
// BroadcastManager::getConfig (null)
func TestManagerConnections(t *testing.T) {
	m := NewManager(Config{Default: "log", Connections: map[string]map[string]any{
		"log":     {"driver": "log"},
		"alien":   {"driver": "alien"},
		"custom":  {"driver": "custom"},
		"broken":  {"driver": "broken"},
		"redis":   {"driver": "redis", "connection": "default"},
		"nullish": {"driver": "null"},
	}})
	b, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.(*LogBroadcaster); !ok {
		t.Errorf("default = %T", b)
	}
	if b2, _ := m.Driver("log"); b2 != b {
		t.Error("not cached")
	}
	m.Purge()
	if b3, _ := m.Connection("log"); b3 == b {
		t.Error("purge")
	}
	if _, err := m.Connection("undefined"); err == nil || !strings.Contains(err.Error(), "Broadcast connection [undefined] is not defined") {
		t.Errorf("undefined = %v", err)
	}
	if _, err := m.Connection("alien"); err == nil || !strings.Contains(err.Error(), "Driver [alien] is not supported") {
		t.Errorf("alien = %v", err)
	}
	if b, err := m.Connection("null"); err != nil || b != (NullBroadcaster{}) {
		t.Errorf("null = %v %v", b, err)
	}
	if b, err := m.Connection("nullish"); err != nil || b != (NullBroadcaster{}) {
		t.Errorf("nullish = %v %v", b, err)
	}
	var got *Manager
	m.Extend("custom", func(mm *Manager, name string, cfg map[string]any) (Broadcaster, error) {
		got = mm
		return NewRecorder(), nil
	}).Extend("broken", func(*Manager, string, map[string]any) (Broadcaster, error) {
		return nil, stderrors.New("nope")
	})
	if b, err := m.Connection("custom"); err != nil || got != m {
		t.Errorf("custom = %T %v", b, err)
	}
	if _, err := m.Connection("broken"); err == nil || !strings.Contains(err.Error(), `Failed to create broadcaster for connection "broken" with error: nope`) {
		t.Errorf("broken = %v", err)
	}
	if _, err := m.Connection("redis"); err == nil {
		t.Error("redis without manager")
	}
	m.SetDefaultDriver("")
	if m.DefaultDriver() != "null" {
		t.Error("empty default")
	}
	m.ForgetDrivers()
	if err := m.Broadcast(context.Background(), []string{"a"}, "e", nil); err != nil {
		t.Error(err)
	}
	m.SetDefaultDriver("undefined")
	if err := m.Broadcast(context.Background(), []string{"a"}, "e", nil); err == nil {
		t.Error("broadcast on undefined")
	}
	if m.Logger() == nil || m.Redis() != nil || m.Channels() == nil {
		t.Error("accessors")
	}
}

// Source: SendingBroadcastsViaAnonymousEventTest
func TestAnonymousEvent(t *testing.T) {
	e := newEnv(t)
	if err := e.m.On(Public("test-channel")).With(map[string]any{"some": "data"}).As("test-event").SendNow(e.ctx); err != nil {
		t.Fatal(err)
	}
	msgs := e.rec.Messages()
	if len(msgs) != 1 || msgs[0].Event != "test-event" || !reflect.DeepEqual(msgs[0].Channels, []string{"test-channel"}) ||
		!reflect.DeepEqual(msgs[0].Payload, map[string]any{"some": "data", "socket": nil}) {
		t.Errorf("now = %+v", msgs)
	}
	e.rec.Reset()

	// Default name and empty payload, queued.
	if err := e.m.Private("orders").Send(e.ctx); err != nil {
		t.Fatal(err)
	}
	if e.size(t, "memory", "default") != 1 {
		t.Fatal("anonymous event not queued")
	}
	e.work(t, "memory", "default")
	msgs = e.rec.Messages()
	if len(msgs) != 1 || msgs[0].Event != "AnonymousEvent" || msgs[0].Channels[0] != "private-orders" ||
		!reflect.DeepEqual(msgs[0].Payload, map[string]any{"socket": nil}) {
		t.Errorf("queued = %+v", msgs)
	}
	e.rec.Reset()

	// Via another connection, to others.
	other := NewRecorder()
	e.m.Set("other", other)
	ctx := WithSocket(e.ctx, "12.34")
	if err := e.m.Presence("room").Via("other").ToOthers().SendNow(ctx); err != nil {
		t.Fatal(err)
	}
	if msgs := other.Messages(); len(msgs) != 1 || msgs[0].Channels[0] != "presence-room" || msgs[0].Payload["socket"] != "12.34" {
		t.Errorf("via = %+v", msgs)
	}
	if len(e.rec.Messages()) != 0 {
		t.Error("default connection used")
	}
}

// Source: BroadcastManager::event and PendingBroadcast::toOthers, via.
func TestPendingBroadcast(t *testing.T) {
	e := newEnv(t)
	r := httptest.NewRequest(stdhttp.MethodPost, "/", nil)
	r.Header.Set(SocketHeader, "5.6")
	c := httpKit.Acquire(httptest.NewRecorder(), r)
	defer httpKit.Release(c)
	if Socket(c) != "5.6" || Socket(nil) != "" {
		t.Fatal("Socket")
	}
	if socketFrom(c) != "5.6" || takePending(ToOthers(c)).socket != "5.6" {
		t.Fatal("socket of the request")
	}
	// Past the request ctx, the socket travels with WithSocket.
	ctx := WithSocket(events.WithDispatcher(WithManager(c, e.m), e.events), Socket(c))
	if err := e.m.Event(ctx, shipped{ID: 1, Now: true}).ToOthers().Send(); err != nil {
		t.Fatal(err)
	}
	if msgs := e.rec.Messages(); len(msgs) != 1 || msgs[0].Payload["socket"] != "5.6" {
		t.Errorf("to others = %+v", msgs)
	}
	e.rec.Reset()

	// ToOthers on the ctx: the first broadcast event takes it.
	ctx = ToOthers(ctx)
	_ = e.events.Dispatch(ctx, shipped{ID: 1, Now: true})
	_ = e.events.Dispatch(ctx, shipped{ID: 2, Now: true})
	msgs := e.rec.Messages()
	if len(msgs) != 2 || msgs[0].Payload["socket"] != "5.6" || msgs[1].Payload["socket"] != nil {
		t.Errorf("ctx to others = %+v", msgs)
	}
	e.rec.Reset()

	other := NewRecorder()
	e.m.Set("other", other)
	if err := Event(e.ctx, shipped{ID: 1, Now: true}).Via("other").Send(); err != nil {
		t.Fatal(err)
	}
	if len(other.Messages()) != 1 || len(e.rec.Messages()) != 0 {
		t.Error("via")
	}
	if socketFrom(context.Background()) != "" {
		t.Error("socket without request")
	}
}

func TestDefaultManager(t *testing.T) {
	prev := Default()
	defer SetDefault(prev)
	m := NewManager(Config{})
	d := events.New()
	Install(d, m)
	if Default() != m || From(context.Background()) != m || From(nil) != m { //nolint:staticcheck // nil ctx is handled
		t.Error("default manager")
	}
	m2 := NewManager(Config{})
	if From(WithManager(context.Background(), m2)) != m2 {
		t.Error("ctx manager")
	}
	rec := NewRecorder()
	m.Set("null", rec)
	if err := d.Dispatch(context.Background(), shipped{ID: 1, Now: true}); err != nil {
		t.Fatal(err)
	}
	if len(rec.Messages()) != 1 {
		t.Error("installed dispatcher did not broadcast")
	}
	// Without a bus a queued broadcast is sent at once.
	rec.Reset()
	_ = d.Dispatch(context.Background(), shipped{ID: 1})
	if len(rec.Messages()) != 1 {
		t.Error("no bus")
	}
}

// routerEnv is a router with the broadcasting routes; "web" is replaced by
// a marker and "csrf" rejects.
func routerEnv(t *testing.T, m *Manager, opts ...RouteOption) *routing.Router {
	t.Helper()
	r := routing.New()
	r.AliasMiddleware("csrf", routing.Simple(func(http.Handler) http.Handler {
		return func(*http.Ctx) error { return errors.HTTP(419) }
	}))
	r.AliasMiddleware("marker", routing.Simple(func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error { c.SetHeader("X-Marker", "1"); return next(c) }
	}))
	r.MiddlewareGroup("web", "marker", "csrf")
	m.Routes(r, opts...)
	m.UserRoutes(r, opts...)
	if err := r.Compile(); err != nil {
		t.Fatal(err)
	}
	return r
}

func serve(r *routing.Router, method, uri string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, uri, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// Source: BroadcastManager::routes, userRoutes; BroadcastController
func TestRoutes(t *testing.T) {
	m := NewManager(Config{Default: "redis", Connections: map[string]map[string]any{"redis": {"driver": "redis"}}})
	m.Set("redis", NewRedisBroadcaster(nil, "", ""))
	m.Channels().ResolveUsersUsing(usersBy(map[string]any{"": &user{ID: 7}}, nil))
	m.Channel("orders.{id}", func(_ context.Context, _ any, p Params) (any, error) { return p.String("id") == "1", nil })
	r := routerEnv(t, m)

	for _, method := range []string{"GET", "POST"} {
		uri := "/broadcasting/auth"
		var form url.Values
		if method == "GET" {
			uri += "?channel_name=private-orders.1"
		} else {
			form = url.Values{"channel_name": {"private-orders.1"}}
		}
		w := serve(r, method, uri, form)
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "true" || w.Header().Get("X-Marker") != "1" {
			t.Errorf("%s auth = %d %q", method, w.Code, w.Body.String())
		}
	}
	if w := serve(r, "POST", "/broadcasting/auth", url.Values{"channel_name": {"private-orders.2"}}); w.Code != 403 {
		t.Errorf("denied = %d", w.Code)
	}
	// User auth without a resolver: 403.
	if w := serve(r, "POST", "/broadcasting/user-auth", url.Values{"socket_id": {"1.1"}}); w.Code != 403 {
		t.Errorf("user auth = %d", w.Code)
	}
	m.Channels().ResolveAuthenticatedUserUsing(func(*http.Ctx) (map[string]any, error) {
		return map[string]any{"id": "7"}, nil
	})
	if w := serve(r, "POST", "/broadcasting/user-auth", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"7"`) {
		t.Errorf("user auth = %d %s", w.Code, w.Body.String())
	}

	// A prefix and other middleware.
	r = routerEnv(t, m, RoutePrefix("/api/"), RouteMiddleware("marker"))
	if w := serve(r, "POST", "/api/broadcasting/auth", url.Values{"channel_name": {"private-orders.1"}}); w.Code != 200 {
		t.Errorf("prefixed = %d %s", w.Code, w.Body.String())
	}

	// A connection that does not authorize answers an empty 200.
	m.SetDefaultDriver("null")
	c, w := request(t, url.Values{"channel_name": {"private-orders.1"}}, nil)
	if err := m.AuthHandler(c); err != nil || w.Code != 200 || w.Body.Len() != 0 {
		t.Errorf("null auth = %v %d %q", err, w.Code, w.Body.String())
	}
	m.SetDefaultDriver("undefined")
	if err := m.AuthHandler(c); err == nil {
		t.Error("undefined connection")
	}
	if err := m.UserAuthHandler(c); err == nil {
		t.Error("undefined connection user auth")
	}
}

func TestWriteResponse(t *testing.T) {
	cases := []struct {
		res  any
		body string
	}{
		{nil, ""},
		{RawJSON(`{"a":1}`), `{"a":1}`},
		{json.RawMessage(`[1]`), `[1]`},
		{"text", "text"},
		{map[string]any{"b": 2}, `{"b":2}`},
		{JSONP{Callback: "cb", Data: map[string]any{"c": 3}}, `cb({"c":3})`},
	}
	for _, tc := range cases {
		c, w := request(t, nil, nil)
		if err := WriteResponse(c, tc.res); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(w.Body.String()); !strings.Contains(got, tc.body) || (tc.body == "" && got != "") {
			t.Errorf("%#v: body %q", tc.res, got)
		}
	}
}

// userAuthenticator signs user data.
type userAuthenticator struct{ NullBroadcaster }

func (userAuthenticator) AuthenticateUser(_ *http.Ctx, u map[string]any) (any, error) {
	return map[string]any{"signed": u["id"]}, nil
}

func TestResolveAuthenticatedUser(t *testing.T) {
	m := NewManager(Config{Default: "s"})
	m.Set("s", userAuthenticator{})
	c, _ := request(t, nil, nil)
	if res, err := m.ResolveAuthenticatedUser(c); res != nil || err != nil {
		t.Errorf("no resolver = %v %v", res, err)
	}
	m.Channels().ResolveAuthenticatedUserUsing(func(*http.Ctx) (map[string]any, error) { return map[string]any{"id": 1}, nil })
	if res, err := m.ResolveAuthenticatedUser(c); err != nil || !reflect.DeepEqual(res, map[string]any{"signed": 1}) {
		t.Errorf("signed = %v %v", res, err)
	}
}
