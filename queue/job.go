package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/queue/phpserial"
)

// Handler is a job: a struct with JSON-serializable fields and a Handle
// method. It is dispatched with the bus and run by a worker, which
// decodes it from its payload. Dependencies come from the container
// scope in ctx (container.FromContext), not from Handle's parameters.
type Handler interface {
	Handle(ctx context.Context) error
}

// Unlimited as Options.Tries or WorkerOptions.MaxTries lets a job be
// attempted any number of times (the source framework's 0).
const Unlimited = -1

// Options are a job's queue settings, the properties and attributes of
// a source framework job class. Zero values mean "not set": the worker
// or the dispatch decides.
type Options struct {
	Connection string
	Queue      string
	Delay      time.Duration
	// Tries is the maximum number of attempts; Unlimited for no limit.
	Tries int
	// MaxExceptions fails the job after this many unhandled errors,
	// counted in the manager's cache store across attempts.
	MaxExceptions int
	// CountCrashesAsExceptions counts an attempt that never finished (the
	// worker died) as an exception toward MaxExceptions.
	CountCrashesAsExceptions bool
	// Backoff is the delay before each retry; the last value repeats.
	Backoff []time.Duration
	// Timeout bounds one attempt; the job's ctx is cancelled after it.
	Timeout       time.Duration
	FailOnTimeout bool
	// RetryUntil replaces Tries: the job is retried until this time.
	RetryUntil              time.Time
	DeleteWhenMissingModels bool
	// AfterCommit, when set, decides whether the job is pushed only
	// after the database transaction in ctx commits.
	AfterCommit *bool
}

// Configurable is a job with options.
type Configurable interface {
	Options() Options
}

// FailedHandler is a job notified when it fails for good (the source
// framework's failed() method).
type FailedHandler interface {
	Failed(ctx context.Context, err error)
}

// DisplayNamer is a job with its own display name.
type DisplayNamer interface {
	DisplayName() string
}

// ShouldQueueAfterCommit marks a job that is pushed only after the
// database transaction in ctx commits, unless its options say otherwise.
type ShouldQueueAfterCommit interface {
	ShouldQueueAfterCommit()
}

// Middleware wraps the handling of a job: call next to run it. Jobs list
// their middleware with a Middleware() []Middleware method.
type Middleware interface {
	Handle(ctx context.Context, job *Job, next func(ctx context.Context) error) error
}

// MiddlewareFunc adapts a function to Middleware.
type MiddlewareFunc func(ctx context.Context, job *Job, next func(ctx context.Context) error) error

// Handle calls f.
func (f MiddlewareFunc) Handle(ctx context.Context, job *Job, next func(ctx context.Context) error) error {
	return f(ctx, job, next)
}

// HasMiddleware is a job with middleware.
type HasMiddleware interface {
	Middleware() []Middleware
}

// ErrNotRegistered is returned for a job type or name without a
// registration.
var ErrNotRegistered = errors.New("queue: job not registered")

// ErrModelMissing is returned by a job decoder when a model the job
// refers to is gone; with DeleteWhenMissingModels the job is deleted
// instead of failed.
var ErrModelMissing = errors.New("queue: model missing")

// jobType is a registered job.
type jobType struct {
	name   string
	decode func(data []byte) (Handler, error)
	php    func(obj *phpserial.Object) (Handler, error)
	is     func(h Handler) bool
}

var registry = struct {
	sync.RWMutex
	byName map[string]*jobType
	byKey  map[any]*jobType
	list   []*jobType
}{byName: map[string]*jobType{}, byKey: map[any]*jobType{}}

func keyOf[J any]() any { return (*J)(nil) }

// Register registers the job type J under name, the stable name stored
// in payloads (the source framework's class name). Register it in an
// init function of the job's package; registering a name twice panics.
func Register[J Handler](name string) {
	t := &jobType{
		name: name,
		decode: func(data []byte) (Handler, error) {
			var j J
			if err := json.Unmarshal(data, &j); err != nil {
				return nil, err
			}
			return j, nil
		},
		is: func(h Handler) bool { _, ok := h.(J); return ok },
	}
	register(keyOf[J](), t)
}

// RegisterPHP makes payloads pushed by the PHP source framework for class
// (data.commandName, such as `App\Jobs\SendWelcomeEmail`) run as the Go job
// that decode builds from the unserialized PHP object.
func RegisterPHP(class string, decode func(obj *phpserial.Object) (Handler, error)) {
	registry.Lock()
	defer registry.Unlock()
	if t, ok := registry.byName[class]; ok {
		t.php = decode
		return
	}
	registry.byName[class] = &jobType{name: class, php: decode}
}

func register(key any, t *jobType) {
	registry.Lock()
	defer registry.Unlock()
	if old, ok := registry.byName[t.name]; ok && old.decode != nil {
		panic(fmt.Sprintf("queue: job %q registered twice", t.name))
	} else if ok {
		t.php = old.php
	}
	if _, ok := registry.byKey[key]; ok {
		panic(fmt.Sprintf("queue: job type of %q registered twice", t.name))
	}
	registry.byName[t.name] = t
	registry.byKey[key] = t
	registry.list = append(registry.list, t)
}

// Unregister removes the registration of name; for tests.
func Unregister(name string) {
	registry.Lock()
	defer registry.Unlock()
	t, ok := registry.byName[name]
	if !ok {
		return
	}
	delete(registry.byName, name)
	for k, v := range registry.byKey {
		if v == t {
			delete(registry.byKey, k)
		}
	}
	for i, v := range registry.list {
		if v == t {
			registry.list = append(registry.list[:i:i], registry.list[i+1:]...)
			break
		}
	}
}

// typeOf finds the registration of job's type: by key when the static
// type is known, else by trying each registered type.
func typeOf(key any, job Handler) (*jobType, error) {
	registry.RLock()
	defer registry.RUnlock()
	if key != nil {
		if t, ok := registry.byKey[key]; ok {
			return t, nil
		}
	}
	if f, ok := job.(*FuncJob); ok && f != nil {
		return registry.byName[funcJobName], nil
	}
	for _, t := range registry.list {
		if t.is != nil && t.is(job) {
			return t, nil
		}
	}
	return nil, fmt.Errorf("%w: %T (call queue.Register in the job's package)", ErrNotRegistered, job)
}

func typeByName(name string) (*jobType, bool) {
	registry.RLock()
	defer registry.RUnlock()
	t, ok := registry.byName[name]
	return t, ok
}

// NameOf returns the registered name of job.
func NameOf(job Handler) (string, error) {
	t, err := typeOf(nil, job)
	if err != nil {
		return "", err
	}
	return t.name, nil
}

// NameFor returns the registered name of the job type J.
func NameFor[J Handler]() (string, error) {
	var zero J
	t, err := typeOf(keyOf[J](), zero)
	if err != nil {
		return "", err
	}
	return t.name, nil
}

// funcJobName is the registered name of FuncJob.
const funcJobName = "Golara.Queue.Func"

// FuncJob runs a function registered with Func. Build one with Call.
type FuncJob struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

var funcs sync.Map // name → func(ctx, json.RawMessage) error

// Func registers fn under name, for small jobs that are not worth a type:
// the source framework's queued closures, which Go cannot serialize.
func Func(name string, fn func(ctx context.Context, args json.RawMessage) error) {
	funcs.Store(name, fn)
}

// Call returns a job running the function registered under name with
// args, encoded as JSON.
func Call(name string, args any) (*FuncJob, error) {
	j := &FuncJob{Name: name}
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			return nil, err
		}
		j.Args = b
	}
	return j, nil
}

// Handle runs the registered function.
func (j *FuncJob) Handle(ctx context.Context) error {
	fn, ok := funcs.Load(j.Name)
	if !ok {
		return fmt.Errorf("%w: function %q (call queue.Func)", ErrNotRegistered, j.Name)
	}
	return fn.(func(context.Context, json.RawMessage) error)(ctx, j.Args)
}

// DisplayName is the function's name.
func (j *FuncJob) DisplayName() string { return j.Name }

func init() { Register[*FuncJob](funcJobName) }

// optionsOf returns job's options, or zero options.
func optionsOf(job Handler) Options {
	if c, ok := job.(Configurable); ok {
		return c.Options()
	}
	return Options{}
}
