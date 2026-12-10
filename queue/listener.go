package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/events"
)

// CallQueuedListenerName is the registered name of the job that runs a
// queued listener, the source framework's class.
const CallQueuedListenerName = `Illuminate\Events\CallQueuedListener`

// ErrListenerNotRegistered is returned when a ShouldQueue listener is
// dispatched without RegisterListener.
var ErrListenerNotRegistered = errors.New("queue: queued listener not registered (queue.RegisterListener or golara gen events)")

// The optional methods of a queued listener L handling events E, the
// source framework's listener methods; the static settings come from
// Options() (Configurable).
type (
	// ListenerCondition decides per event whether the listener is queued
	// at all (the source framework's shouldQueue): false skips it.
	ListenerCondition[E any] interface {
		ShouldQueueEvent(e E) bool
	}
	// ConnectionChooser chooses the connection per event (viaConnection).
	ConnectionChooser[E any] interface {
		ViaConnection(e E) string
	}
	// ListenerQueueChooser chooses the queue per event (viaQueue).
	ListenerQueueChooser[E any] interface {
		ViaQueue(e E) string
	}
	// DelayChooser chooses the delay per event (withDelay).
	DelayChooser[E any] interface {
		WithDelay(e E) time.Duration
	}
	// EventOptions gives the options per event (the source framework's
	// tries(), backoff(), retryUntil() with the event); it replaces
	// Options().
	EventOptions[E any] interface {
		OptionsFor(e E) Options
	}
	// EventFailedHandler is notified when the queued listener fails for
	// good, with its event (failed($event, $e)).
	EventFailedHandler[E any] interface {
		Failed(ctx context.Context, e E, err error)
	}
)

// listenerType is a registered queued listener.
type listenerType struct {
	name string
	// is reports whether l is a listener of this type.
	is func(l any) bool
	// prepare decides, for the dispatched listener l and event, whether
	// and how the listener is queued.
	prepare func(l, event any) (queued bool, data []byte, o listenerPush, err error)
	// decode decodes the event.
	decode func(data json.RawMessage) (any, error)
	// run handles the event with a new listener.
	run func(ctx context.Context, ev any) error
	// options returns the job options for the event (nil when it does
	// not decode).
	options func(ev any) Options
	failed  func(ctx context.Context, ev any, err error)
	mw      func() []Middleware
}

// listenerPush is where a queued listener goes.
type listenerPush struct {
	connection, queue string
	delay             time.Duration
	afterCommit       *bool
}

var listenerRegistry = struct {
	sync.RWMutex
	byName map[string]*listenerType
	list   []*listenerType
}{byName: map[string]*listenerType{}}

// RegisterListener registers the queued listener type L, which handles
// events E, under name: a stable name stored in payloads (the source
// framework's listener class). The worker builds the listener with
// newListener and decodes the event from JSON, so E must be
// JSON-serializable (hold models with ModelRef). golara gen events
// registers the ShouldQueue listeners it finds. Registering a name twice
// panics.
func RegisterListener[L events.Handler[E], E any](name string, newListener func() L) {
	decode := func(data json.RawMessage) (E, error) {
		var e E
		err := json.Unmarshal(data, &e)
		return e, err
	}
	optionsFor := func(l L, e E) Options {
		if o, ok := any(l).(EventOptions[E]); ok {
			return o.OptionsFor(e)
		}
		if c, ok := any(l).(Configurable); ok {
			return c.Options()
		}
		return Options{}
	}
	t := &listenerType{
		name: name,
		is:   func(l any) bool { _, ok := l.(L); return ok },
		prepare: func(la, ev any) (bool, []byte, listenerPush, error) {
			l, _ := la.(L)
			e, ok := ev.(E)
			if !ok {
				return false, nil, listenerPush{}, fmt.Errorf("queue: listener %s got event %T", name, ev)
			}
			if c, ok := any(l).(ListenerCondition[E]); ok && !c.ShouldQueueEvent(e) {
				return false, nil, listenerPush{}, nil
			}
			data, err := json.Marshal(e)
			if err != nil {
				return false, nil, listenerPush{}, fmt.Errorf("queue: event of listener %s: %w", name, err)
			}
			o := optionsFor(l, e)
			p := listenerPush{connection: o.Connection, queue: o.Queue, delay: o.Delay, afterCommit: o.AfterCommit}
			if c, ok := any(l).(ConnectionChooser[E]); ok {
				p.connection = c.ViaConnection(e)
			}
			if c, ok := any(l).(ListenerQueueChooser[E]); ok {
				p.queue = c.ViaQueue(e)
			}
			if c, ok := any(l).(DelayChooser[E]); ok {
				p.delay = c.WithDelay(e)
			}
			if p.afterCommit == nil {
				_, a := any(l).(ShouldQueueAfterCommit)
				_, b := any(l).(events.ShouldHandleEventsAfterCommit)
				if a || b {
					yes := true
					p.afterCommit = &yes
				}
			}
			return true, data, p, nil
		},
		decode: func(data json.RawMessage) (any, error) {
			e, err := decode(data)
			if err != nil {
				return nil, fmt.Errorf("queue: decoding the event of listener %s: %w", name, err)
			}
			return e, nil
		},
		run: func(ctx context.Context, ev any) error {
			e, _ := ev.(E)
			return newListener().Handle(ctx, e)
		},
		options: func(ev any) Options {
			e, _ := ev.(E)
			return optionsFor(newListener(), e)
		},
		failed: func(ctx context.Context, ev any, err error) {
			if f, ok := any(newListener()).(EventFailedHandler[E]); ok {
				e, _ := ev.(E)
				f.Failed(ctx, e, err)
			}
		},
		mw: func() []Middleware {
			if m, ok := any(newListener()).(HasMiddleware); ok {
				return m.Middleware()
			}
			return nil
		},
	}
	listenerRegistry.Lock()
	defer listenerRegistry.Unlock()
	if _, dup := listenerRegistry.byName[name]; dup {
		panic("queue: listener " + name + " registered twice")
	}
	listenerRegistry.byName[name] = t
	listenerRegistry.list = append(listenerRegistry.list, t)
}

// UnregisterListener removes a listener registration, for tests.
func UnregisterListener(name string) {
	listenerRegistry.Lock()
	defer listenerRegistry.Unlock()
	t := listenerRegistry.byName[name]
	delete(listenerRegistry.byName, name)
	for i, x := range listenerRegistry.list {
		if x == t {
			listenerRegistry.list = append(listenerRegistry.list[:i:i], listenerRegistry.list[i+1:]...)
			break
		}
	}
}

func listenerByName(name string) (*listenerType, bool) {
	listenerRegistry.RLock()
	defer listenerRegistry.RUnlock()
	t, ok := listenerRegistry.byName[name]
	return t, ok
}

func listenerOf(l any) (*listenerType, bool) {
	listenerRegistry.RLock()
	defer listenerRegistry.RUnlock()
	for _, t := range listenerRegistry.list {
		if t.is(l) {
			return t, true
		}
	}
	return nil, false
}

// QueueListener pushes a ShouldQueue listener and its event as a
// CallQueuedListener job (the source framework's queueHandler): on the
// listener's connection and queue, with its delay and options. A
// listener whose ShouldQueueEvent returns false is skipped. The
// application installs it on its event dispatcher (Dispatcher.UseQueue).
func (m *Manager) QueueListener(ctx context.Context, listener, event any) error {
	t, ok := listenerOf(listener)
	if !ok {
		return fmt.Errorf("%w: %T", ErrListenerNotRegistered, listener)
	}
	queued, data, p, err := t.prepare(listener, event)
	if err != nil || !queued {
		return err
	}
	conn, err := m.Connection(p.connection)
	if err != nil {
		return err
	}
	delay := p.delay
	if delay == 0 {
		delay = -1 // no delay: the listener's options were already read
	}
	_, err = conn.PushJob(ctx, &CallQueuedListener{Class: t.name, Method: "handle", Data: data},
		PushOptions{Queue: p.queue, Delay: delay, AfterCommit: p.afterCommit, Key: keyOf[*CallQueuedListener]()})
	return err
}

// CallQueuedListener is the job of a queued listener (the source
// framework's CallQueuedListener): the listener's registered name and the
// event's JSON.
type CallQueuedListener struct {
	Class  string          `json:"class"`
	Method string          `json:"method"`
	Data   json.RawMessage `json:"data"`

	ev     any // the decoded event
	evErr  error
	evDone bool
}

func (j *CallQueuedListener) listener() (*listenerType, error) {
	t, ok := listenerByName(j.Class)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrListenerNotRegistered, j.Class)
	}
	return t, nil
}

// event decodes the event once.
func (j *CallQueuedListener) event() (*listenerType, any, error) {
	t, err := j.listener()
	if err != nil {
		return nil, nil, err
	}
	if !j.evDone {
		j.ev, j.evErr = t.decode(j.Data)
		j.evDone = true
	}
	return t, j.ev, j.evErr
}

// LoadModels loads the model references of an event that implements
// ModelLoader, before the listener runs.
func (j *CallQueuedListener) LoadModels(ctx context.Context) error {
	_, ev, err := j.event()
	if err != nil {
		return err
	}
	if ml, ok := ev.(ModelLoader); ok {
		return ml.LoadModels(ctx)
	}
	return nil
}

// Handle builds the listener and handles the event.
func (j *CallQueuedListener) Handle(ctx context.Context) error {
	t, ev, err := j.event()
	if err != nil {
		return err
	}
	return t.run(ctx, ev)
}

// Options are the listener's options.
func (j *CallQueuedListener) Options() Options {
	t, ev, err := j.event()
	if err != nil {
		return Options{}
	}
	return t.options(ev)
}

// DisplayName is the listener's name, as the source framework shows it.
func (j *CallQueuedListener) DisplayName() string { return j.Class }

// Failed calls the listener's Failed with the event.
func (j *CallQueuedListener) Failed(ctx context.Context, err error) {
	if t, ev, lerr := j.event(); lerr == nil {
		t.failed(ctx, ev, err)
	}
}

// Middleware is the listener's middleware.
func (j *CallQueuedListener) Middleware() []Middleware {
	if t, err := j.listener(); err == nil {
		return t.mw()
	}
	return nil
}

func init() { Register[*CallQueuedListener](CallQueuedListenerName) }
