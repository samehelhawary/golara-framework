package queue

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/events"
)

// Jobs used by the tests.

type recordJob struct {
	Value string `json:"value"`
}

var (
	handledMu sync.Mutex
	handled   []string
)

func takeHandled() []string {
	handledMu.Lock()
	defer handledMu.Unlock()
	h := handled
	handled = nil
	return h
}

func (j recordJob) Handle(context.Context) error {
	handledMu.Lock()
	handled = append(handled, j.Value)
	handledMu.Unlock()
	return nil
}

type failingJob struct {
	Msg string `json:"msg"`
}

var failedCalls atomic.Int32
var lastFailed atomic.Pointer[error]

func (j failingJob) Handle(context.Context) error { return errors.New(j.Msg) }
func (failingJob) Failed(_ context.Context, err error) {
	failedCalls.Add(1)
	lastFailed.Store(&err)
}

type optionsJob struct {
	O jsonOptions `json:"o"`
}

type jsonOptions struct {
	Tries      int   `json:"tries"`
	Backoff    []int `json:"backoff"`
	Timeout    int   `json:"timeout"`
	FailOnTime bool  `json:"fail_on_timeout"`
	RetryUntil int64 `json:"retry_until"`
	Queue      string
	Connection string
	DelaySec   int
}

func (optionsJob) Handle(context.Context) error { return nil }
func (j optionsJob) Options() Options {
	o := Options{Tries: j.O.Tries, Timeout: time.Duration(j.O.Timeout) * time.Second, FailOnTimeout: j.O.FailOnTime,
		Queue: j.O.Queue, Connection: j.O.Connection, Delay: time.Duration(j.O.DelaySec) * time.Second}
	for _, b := range j.O.Backoff {
		o.Backoff = append(o.Backoff, time.Duration(b)*time.Second)
	}
	if j.O.RetryUntil != 0 {
		o.RetryUntil = time.Unix(j.O.RetryUntil, 0)
	}
	return o
}

// funcJob runs a function chosen by its key, so tests can script jobs.
type funcJob struct {
	Key string `json:"key"`
}

var scripts sync.Map // key → func(ctx) error

func script(t *testing.T, fn func(ctx context.Context) error) funcJob {
	t.Helper()
	k := t.Name() + time.Now().String()
	scripts.Store(k, fn)
	t.Cleanup(func() { scripts.Delete(k) })
	return funcJob{Key: k}
}

func (j funcJob) Handle(ctx context.Context) error {
	fn, ok := scripts.Load(j.Key)
	if !ok {
		return errors.New("no script " + j.Key)
	}
	return fn.(func(context.Context) error)(ctx)
}

type unregisteredJob struct{}

func (unregisteredJob) Handle(context.Context) error { return nil }

func init() {
	Register[recordJob]("Tests.RecordJob")
	Register[failingJob]("Tests.FailingJob")
	Register[optionsJob]("Tests.OptionsJob")
	Register[funcJob]("Tests.FuncJob")
}

// newTestManager returns a manager with sync, memory and null
// connections, its own event dispatcher and a fixed clock.
func newTestManager(t *testing.T, opts ...Option) (*Manager, *events.Dispatcher) {
	t.Helper()
	takeHandled()
	d := events.New()
	base := []Option{WithEvents(d), WithReporter(func(_ context.Context, err error) { t.Logf("reported: %v", err) })}
	m := NewManager(Config{Default: "sync", Connections: map[string]map[string]any{
		"sync":   {"driver": "sync"},
		"memory": {"driver": "memory"},
		"other":  {"driver": "memory", "queue": "others", "after_commit": true},
		"bg":     {"driver": "background", "limit": 2},
		"later":  {"driver": "deferred"},
	}}, append(base, opts...)...)
	return m, d
}

// record collects the events of type E.
func record[E any](d *events.Dispatcher) func() []E {
	var mu sync.Mutex
	var got []E
	events.Listen(d, func(_ context.Context, e E) error {
		mu.Lock()
		got = append(got, e)
		mu.Unlock()
		return nil
	})
	return func() []E {
		mu.Lock()
		defer mu.Unlock()
		return append([]E(nil), got...)
	}
}
