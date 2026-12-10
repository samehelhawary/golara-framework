package queue

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/concurrency"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/events"
)

func TestRegistry(t *testing.T) {
	if n, err := NameOf(recordJob{}); err != nil || n != "Tests.RecordJob" {
		t.Errorf("NameOf = %q %v", n, err)
	}
	if n, err := NameFor[failingJob](); err != nil || n != "Tests.FailingJob" {
		t.Errorf("NameFor = %q %v", n, err)
	}
	if _, err := NameOf(unregisteredJob{}); !errors.Is(err, ErrNotRegistered) || !strings.Contains(err.Error(), "queue.unregisteredJob") {
		t.Errorf("unregistered: %v", err)
	}
	if _, err := NameFor[unregisteredJob](); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("NameFor unregistered: %v", err)
	}
	mustPanic(t, "same name", func() { Register[unregisteredJob]("Tests.RecordJob") })
	mustPanic(t, "same type", func() { Register[recordJob]("Tests.Other") })
	Unregister("Tests.Nothing")
	// A PHP decoder survives a later Go registration.
	RegisterPHP("Tests.Both", nil)
	Register[unregisteredJob]("Tests.Both")
	RegisterPHP("Tests.Both", nil)
	if n, _ := NameOf(unregisteredJob{}); n != "Tests.Both" {
		t.Errorf("NameOf = %q", n)
	}
	Unregister("Tests.Both")
	if _, err := NameOf(unregisteredJob{}); err == nil {
		t.Error("still registered")
	}
}

func mustPanic(t *testing.T, name string, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s: no panic", name)
		}
	}()
	fn()
}

func TestFuncJobs(t *testing.T) {
	var got string
	Func("greet", func(_ context.Context, args json.RawMessage) error {
		var s string
		if err := json.Unmarshal(args, &s); err != nil {
			return err
		}
		got = s
		return nil
	})
	m, _ := newTestManager(t)
	c, _ := m.Connection()
	j, err := Call("greet", "hi")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Push(context.Background(), j, ""); err != nil || got != "hi" {
		t.Errorf("Push: %v, got %q", err, got)
	}
	if j.DisplayName() != "greet" {
		t.Error("display name")
	}
	if _, err := Call("x", make(chan int)); err == nil {
		t.Error("bad args accepted")
	}
	if err := (&FuncJob{Name: "missing"}).Handle(context.Background()); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("missing func: %v", err)
	}
	none, _ := Call("greet", nil)
	if none.Args != nil {
		t.Error("nil args encoded")
	}
}

// Source: QueueManagerTest::testDefaultConnectionCanBeResolved,
// testOtherConnectionCanBeResolved, testNullConnectionCanBeResolved
func TestManagerConnections(t *testing.T) {
	m, _ := newTestManager(t)
	c, err := m.Connection()
	if err != nil || c.Name() != "sync" || c.Manager() != m {
		t.Fatalf("default: %v %v", c, err)
	}
	if again, _ := m.Connection("sync"); again != c || !m.Connected("sync") {
		t.Error("connections are not cached")
	}
	other, err := m.Connection("other")
	if err != nil || other.DefaultQueue() != "others" || !other.afterCommit || other.QueueName("x") != "x" || other.QueueName("") != "others" {
		t.Fatalf("other: %+v %v", other, err)
	}
	null, err := m.Connection("null")
	if err != nil || null.Name() != "null" {
		t.Fatalf("null: %v", err)
	}
	if id, err := null.Push(context.Background(), recordJob{Value: "x"}, ""); err != nil || id != "" || len(takeHandled()) != 0 {
		t.Error("null connection ran the job")
	}
	if _, err := m.Connection("missing"); !errors.Is(err, ErrNotConfigured) || !strings.Contains(err.Error(), "[missing]") {
		t.Errorf("missing: %v", err)
	}
	m.SetDefaultConnection("memory")
	if c, _ := m.Connection(); c.Name() != "memory" || m.DefaultConnection() != "memory" {
		t.Error("SetDefaultConnection")
	}
	m.Extend("broken", func(DriverConfig) (Driver, error) { return nil, errors.New("boom") })
	m.cfg.Connections["broken"] = map[string]any{"driver": "broken"}
	if _, err := m.Connection("broken"); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("broken: %v", err)
	}
	m.cfg.Connections["unknown"] = map[string]any{"driver": "nope"}
	if _, err := m.Connection("unknown"); err == nil {
		t.Error("unknown driver accepted")
	}
	// The sync connection exists even when not configured.
	bare := NewManager(Config{})
	if c, err := bare.Connection("sync"); err != nil || c.Name() != "sync" {
		t.Errorf("unconfigured sync: %v", err)
	}
	if bare.Failer() == nil || bare.Routes() == nil {
		t.Error("defaults")
	}
	if err := m.Close(); err != nil {
		t.Error(err)
	}
}

func TestDriverConfig(t *testing.T) {
	c := DriverConfig{Options: map[string]any{"s": "v", "i": 3, "i64": int64(4), "f": 5.0, "b": true, "empty": ""}}
	if c.String("s", "d") != "v" || c.String("empty", "d") != "d" || c.String("x", "d") != "d" {
		t.Error("String")
	}
	if c.Int("i", 0) != 3 || c.Int("i64", 0) != 4 || c.Int("f", 0) != 5 || c.Int("x", 9) != 9 {
		t.Error("Int")
	}
	if !c.Bool("b", false) || !c.Bool("x", true) {
		t.Error("Bool")
	}
}

// Source: QueueSyncQueueTest::testPushShouldFireJobInstantly
func TestSyncPushFiresJobInstantly(t *testing.T) {
	m, d := newTestManager(t)
	processing, processed, attempted := record[JobProcessing](d), record[JobProcessed](d), record[JobAttempted](d)
	c, _ := m.Connection("sync")
	if _, err := c.Push(context.Background(), recordJob{Value: "now"}, ""); err != nil {
		t.Fatal(err)
	}
	if got := takeHandled(); len(got) != 1 || got[0] != "now" {
		t.Errorf("handled %v", got)
	}
	if len(processing()) != 1 || len(processed()) != 1 || len(attempted()) != 1 || attempted()[0].Err != nil {
		t.Errorf("events %d %d %d", len(processing()), len(processed()), len(attempted()))
	}
	// Delays are ignored by the sync connection.
	if _, err := c.Later(context.Background(), time.Hour, recordJob{Value: "later"}, ""); err != nil || len(takeHandled()) != 1 {
		t.Errorf("Later: %v", err)
	}
	if n, _ := c.Size(context.Background(), ""); n != 0 {
		t.Error("sync size")
	}
}

// Source: QueueSyncQueueTest::testFailedJobGetsHandledWhenAnExceptionIsThrown,
// testFailedJobHasAccessToJobInstance, testDurationIsPassedToJobEvents
func TestSyncFailedJob(t *testing.T) {
	m, d := newTestManager(t)
	failed, occurred, attempted := record[JobFailed](d), record[JobExceptionOccurred](d), record[JobAttempted](d)
	c, _ := m.Connection("sync")
	before := failedCalls.Load()
	_, err := c.Push(context.Background(), failingJob{Msg: "broken"}, "")
	if err == nil || err.Error() != "broken" {
		t.Fatalf("err = %v", err)
	}
	if failedCalls.Load() != before+1 || (*lastFailed.Load()).Error() != "broken" {
		t.Error("Failed was not called")
	}
	if len(failed()) != 1 || len(occurred()) != 1 || attempted()[0].Err == nil || attempted()[0].Duration < 0 {
		t.Errorf("events: %d failed, %d occurred", len(failed()), len(occurred()))
	}
	j := failed()[0].Job
	if !j.HasFailed() || !j.IsDeleted() || j.Instance() == nil || j.ResolveName() != "Tests.FailingJob" || j.Attempts() != 1 {
		t.Errorf("job state %+v", j)
	}
	// A panic is an error.
	_, err = c.Push(context.Background(), script(t, func(context.Context) error { panic("kaboom") }), "")
	if err == nil || !strings.Contains(err.Error(), "kaboom") {
		t.Errorf("panic: %v", err)
	}
}

type afterCommitJob struct{ recordJob }

func (afterCommitJob) ShouldQueueAfterCommit() {}

// Source: QueueSyncQueueTest::testItAddsATransactionCallbackForAfterCommitJobs,
// testItAddsATransactionCallbackForInterfaceBasedAfterCommitJobs;
// BeforeCommitContractTest
func TestAfterCommit(t *testing.T) {
	Register[afterCommitJob]("Tests.AfterCommitJob")
	t.Cleanup(func() { Unregister("Tests.AfterCommitJob") })
	var pending []func(context.Context)
	UseAfterCommit(func(_ context.Context, fn func(context.Context)) { pending = append(pending, fn) })
	t.Cleanup(func() { UseAfterCommit(nil) })
	commit := func() {
		for _, fn := range pending {
			fn(context.Background())
		}
		pending = nil
	}
	m, _ := newTestManager(t)
	ctx := context.Background()
	sync, _ := m.Connection("sync")
	tr, fa := true, false

	// The interface defers; an explicit false runs now.
	if _, err := sync.Push(ctx, afterCommitJob{recordJob{"iface"}}, ""); err != nil || len(takeHandled()) != 0 || len(pending) != 1 {
		t.Fatalf("interface job ran before commit: %v", err)
	}
	commit()
	if got := takeHandled(); len(got) != 1 {
		t.Errorf("after commit: %v", got)
	}
	if _, err := sync.PushJob(ctx, afterCommitJob{recordJob{"before"}}, PushOptions{AfterCommit: &fa}); err != nil || len(takeHandled()) != 1 {
		t.Error("BeforeCommit did not run now")
	}
	if _, err := sync.PushJob(ctx, recordJob{"explicit"}, PushOptions{AfterCommit: &tr}); err != nil || len(pending) != 1 {
		t.Error("AfterCommit did not wait")
	}
	commit()
	takeHandled()

	// A connection with after_commit defers stored jobs; the id is known
	// when the hook runs at once.
	other, _ := m.Connection("other")
	id, err := other.Push(ctx, recordJob{"stored"}, "")
	if err != nil || id != "" || len(pending) != 1 {
		t.Fatalf("stored job: %q %v", id, err)
	}
	commit()
	if n, _ := other.Size(ctx, ""); n != 1 {
		t.Errorf("size after commit = %d", n)
	}
	UseAfterCommit(func(ctx context.Context, fn func(context.Context)) { fn(ctx) })
	if id, err := other.Push(ctx, recordJob{"now"}, ""); err != nil || id == "" {
		t.Errorf("no transaction: %q %v", id, err)
	}
	if _, err := other.PushJob(ctx, recordJob{"no"}, PushOptions{AfterCommit: &fa}); err != nil {
		t.Error(err)
	}
	opt := optionsJob{}
	if other.shouldAfterCommit(opt, PushOptions{}) != true {
		t.Error("connection default")
	}
}

func TestStoredConnection(t *testing.T) {
	m, d := newTestManager(t)
	queueing, queued := record[JobQueueing](d), record[JobQueued](d)
	c, _ := m.Connection("memory")
	ctx := context.Background()
	id, err := c.Push(ctx, recordJob{"a"}, "")
	if err != nil || id == "" {
		t.Fatal(err)
	}
	if len(queueing()) != 1 || len(queued()) != 1 || queued()[0].ID != id || queued()[0].Payload.DisplayName != "Tests.RecordJob" {
		t.Errorf("events %+v", queued())
	}
	if _, err := c.Later(ctx, time.Hour, recordJob{"b"}, "high"); err != nil {
		t.Fatal(err)
	}
	if err := c.Bulk(ctx, []Handler{recordJob{"c"}, recordJob{"d"}}, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Bulk(ctx, []Handler{unregisteredJob{}}, ""); err == nil {
		t.Error("Bulk accepted an unregistered job")
	}
	if n, _ := c.Size(ctx, "default"); n != 3 {
		t.Errorf("size = %d", n)
	}
	if n, _ := c.Size(ctx, "high"); n != 1 {
		t.Errorf("delayed size = %d", n)
	}
	j, err := c.Pop(ctx, "high")
	if err != nil || j != nil {
		t.Error("a delayed job was popped")
	}
	j, _ = c.Pop(ctx, "")
	if j == nil || j.Queue() != "default" || j.ConnectionName() != "memory" || j.ID() != id || j.Name() != HandlerMarker {
		t.Fatalf("popped %+v", j)
	}
	if _, err := c.PushRaw(ctx, []byte("raw"), "raw", 0); err != nil {
		t.Fatal(err)
	}
	if j, _ := c.Pop(ctx, "raw"); string(j.Body()) != "raw" || j.UUID() != "" {
		t.Error("PushRaw")
	}
	if c.Driver() == nil || c.Close() != nil {
		t.Error("driver")
	}
}

func TestBackgroundAndDeferred(t *testing.T) {
	m, _ := newTestManager(t)
	ctx := context.Background()
	bg, _ := m.Connection("bg")
	for _, v := range []string{"1", "2", "3"} {
		if _, err := bg.Push(ctx, recordJob{v}, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := bg.Push(ctx, failingJob{"bg failure"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := bg.Close(); err != nil {
		t.Fatal(err)
	}
	if got := takeHandled(); len(got) != 3 {
		t.Errorf("background ran %v", got)
	}
	bd := bg.Driver().(*backgroundDriver)
	bd.Wait()
	if _, err := bd.Push(ctx, "", nil, 0); err != nil {
		t.Error(err)
	}
	if j, _ := bd.Pop(ctx, ""); j != nil {
		t.Error("pop")
	}
	if n, _ := bd.Size(ctx, ""); n != 0 {
		t.Error("size")
	}

	// Without an application, concurrency.Defer runs at once on a goroutine.
	later, _ := m.Connection("later")
	done := make(chan struct{})
	if _, err := later.Push(concurrency.WithSync(ctx), script(t, func(context.Context) error { close(done); return nil }), ""); err != nil {
		t.Fatal(err)
	}
	<-done
	for _, d := range []Driver{deferredDriver{}, nullDriver{}, syncDriver{}} {
		if id, err := d.Push(ctx, "", nil, 0); id != "" || err != nil {
			t.Error("push")
		}
		if j, err := d.Pop(ctx, ""); j != nil || err != nil {
			t.Error("pop")
		}
		if n, err := d.Size(ctx, ""); n != 0 || err != nil {
			t.Error("size")
		}
	}
}

func TestJobState(t *testing.T) {
	m, d := newTestManager(t)
	released := record[JobReleased](d)
	c, _ := m.Connection("memory")
	ctx := context.Background()
	job := optionsJob{O: jsonOptions{Tries: 2, Backoff: []int{5, 7}, Timeout: 9, FailOnTime: true, RetryUntil: 1800000000}}
	if _, err := c.Push(ctx, job, ""); err != nil {
		t.Fatal(err)
	}
	j, _ := c.Pop(ctx, "")
	if n, ok := j.MaxTries(); !ok || n != 2 {
		t.Error("MaxTries")
	}
	if j.Timeout() != 9*time.Second || !j.ShouldFailOnTimeout() || j.RetryUntil().Unix() != 1800000000 || j.MaxExceptions() != 0 {
		t.Error("options")
	}
	if b := j.Backoff(); len(b) != 2 || backoffFor(b, 1) != 5*time.Second || backoffFor(b, 9) != 7*time.Second || backoffFor(nil, 1) != 0 {
		t.Errorf("backoff %v", b)
	}
	if err := j.ReleaseUsingBackoff(ctx); err != nil || !j.IsReleased() || !j.IsDeletedOrReleased() {
		t.Fatal("release")
	}
	if len(released()) != 1 || released()[0].Delay != 5*time.Second {
		t.Errorf("released %+v", released())
	}
	// A job without backoff falls back to its delay.
	delayed := &Job{raw: &syncRaw{body: []byte(`{"delay":4,"maxExceptions":2,"displayName":"","data":{"commandName":"N"}}`)}, conn: c}
	if b := delayed.Backoff(); len(b) != 1 || b[0] != 4*time.Second || delayed.MaxExceptions() != 2 || delayed.ResolveName() != "N" {
		t.Error("delay as backoff")
	}
	bad := &Job{raw: &syncRaw{body: []byte(`{`)}, conn: c}
	if _, ok := bad.MaxTries(); ok || bad.UUID() != "" || bad.Timeout() != 0 || !bad.RetryUntil().IsZero() || bad.Backoff() != nil {
		t.Error("bad payload")
	}
	if err := bad.fire(ctx); err == nil {
		t.Error("bad payload fired")
	}
	bad.MarkAsFailed()
	if !bad.HasFailed() || bad.Fail(ctx, nil) != nil {
		t.Error("MarkAsFailed")
	}
	if Current(ctx) != nil {
		t.Error("Current outside a job")
	}
}

type modelJob struct {
	Delete bool `json:"delete"`
}

func (modelJob) Handle(context.Context) error { return nil }
func (j modelJob) Options() Options           { return Options{DeleteWhenMissingModels: j.Delete} }

func TestMissingModels(t *testing.T) {
	registry.Lock()
	registry.byName["Tests.ModelJob"] = &jobType{name: "Tests.ModelJob", decode: func([]byte) (Handler, error) {
		return nil, ErrModelMissing
	}}
	registry.Unlock()
	t.Cleanup(func() { Unregister("Tests.ModelJob") })
	m, d := newTestManager(t)
	failed := record[JobFailed](d)
	c, _ := m.Connection("memory")
	ctx := context.Background()
	for _, del := range []bool{true, false} {
		p, raw, _ := c.payload(ctx, modelJob{Delete: del}, &jobType{name: "Tests.ModelJob"}, "", 0, false)
		_ = p
		if _, err := c.PushRaw(ctx, raw, "", 0); err != nil {
			t.Fatal(err)
		}
		j, _ := c.Pop(ctx, "")
		if err := j.fire(ctx); err != nil {
			t.Fatal(err)
		}
		if !j.IsDeleted() || j.HasFailed() == del {
			t.Errorf("delete=%v: deleted %v failed %v", del, j.IsDeleted(), j.HasFailed())
		}
	}
	if len(failed()) != 1 {
		t.Errorf("failed events %d", len(failed()))
	}
}

type middlewareJob struct{ recordJob }

var order []string

func (middlewareJob) Middleware() []Middleware {
	return []Middleware{
		MiddlewareFunc(func(ctx context.Context, j *Job, next func(context.Context) error) error {
			order = append(order, "outer:"+j.ResolveName())
			return next(ctx)
		}),
		MiddlewareFunc(func(ctx context.Context, j *Job, next func(context.Context) error) error {
			order = append(order, "inner")
			if Current(ctx) != j {
				return errors.New("no current job")
			}
			return next(ctx)
		}),
	}
}

func TestJobMiddleware(t *testing.T) {
	order = nil
	Register[middlewareJob]("Tests.MiddlewareJob")
	t.Cleanup(func() { Unregister("Tests.MiddlewareJob") })
	m, _ := newTestManager(t)
	c, _ := m.Connection("sync")
	if _, err := c.Push(context.Background(), middlewareJob{recordJob{"m"}}, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Join(order, ",") != "outer:Tests.MiddlewareJob,inner" || len(takeHandled()) != 1 {
		t.Errorf("order %v", order)
	}
}

// Each job a worker runs gets a container scope.
func TestContainerScope(t *testing.T) {
	type counter struct{ _ int }
	ctr := container.New()
	made := 0
	container.Scoped(ctr, func(container.Resolver) (*counter, error) { made++; return &counter{}, nil })
	m, _ := newTestManager(t, WithContainer(ctr))
	c, _ := m.Connection("memory")
	ctx := context.Background()
	job := script(t, func(ctx context.Context) error {
		a, err := container.Make[*counter](container.FromContext(ctx))
		if err != nil {
			return err
		}
		b, _ := container.Make[*counter](container.FromContext(ctx))
		if a != b {
			return errors.New("not the same scoped instance")
		}
		return nil
	})
	for range 2 {
		if _, err := c.Push(ctx, job, ""); err != nil {
			t.Fatal(err)
		}
	}
	w := NewWorker(m, WorkerOptions{Connection: "memory", StopWhenEmpty: true})
	if _, err := w.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if made != 2 {
		t.Errorf("made %d scoped instances, want one per job", made)
	}
}

func TestReportWithoutReporter(t *testing.T) {
	var m *Manager
	m.report(context.Background(), errors.New("logged"))
	m.report(context.Background(), nil)
	if m.clock().IsZero() || (&Manager{}).clock().IsZero() {
		t.Error("clock")
	}
	if m.dispatcher(context.Background()) != events.Default() {
		t.Error("dispatcher")
	}
}
