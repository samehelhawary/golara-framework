package seed

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/strata"
)

// Namespace is the source framework's seeder namespace. Names are looked
// up with and without it.
const Namespace = `Database\Seeders\`

// DefaultSeeder is the seeder db:seed runs when none is named.
const DefaultSeeder = "DatabaseSeeder"

// Seeder seeds the database.
type Seeder interface {
	Run(ctx context.Context) error
}

// Func adapts a function to a Seeder.
type Func func(ctx context.Context) error

// Run calls f.
func (f Func) Run(ctx context.Context) error { return f(ctx) }

// Named is implemented by seeders that choose the name shown in the output
// and used by CallOnce. Seeders called by value otherwise show their Go
// type; seeders called by name show that name.
type Named interface {
	SeederName() string
}

// As returns s with the display name name (see Named).
func As(name string, s Seeder) Seeder { return namedAs{name, s} }

type namedAs struct {
	name string
	Seeder
}

func (n namedAs) SeederName() string { return n.name }

// WithoutModelEvents marks a seeder whose model events should be muted
// while it runs, the source framework's WithoutModelEvents trait: the
// runner gives its Run a context made with strata.WithoutEvents, and the
// seeders it calls with that context are muted too.
type WithoutModelEvents interface {
	WithoutModelEvents()
}

// mutesModelEvents reports whether s, or the seeder As renamed, is marked
// WithoutModelEvents.
func mutesModelEvents(s Seeder) bool {
	if n, ok := s.(namedAs); ok {
		s = n.Seeder
	}
	_, ok := s.(WithoutModelEvents)
	return ok
}

// ErrNotFound is returned for a seeder name that is not registered.
var ErrNotFound = errors.New("seed: seeder does not exist")

// NotFoundError names the missing seeder. It matches ErrNotFound.
type NotFoundError struct{ Name string }

func (e *NotFoundError) Error() string {
	return "seed: seeder [" + e.Name + "] does not exist"
}

// Is reports whether target is ErrNotFound.
func (e *NotFoundError) Is(target error) bool { return target == ErrNotFound }

var (
	registryMu sync.RWMutex
	registry   = map[string]Seeder{}
)

// Register makes a seeder available by name, replacing any seeder of that
// name. It panics on an empty name or a nil seeder.
func Register(name string, s Seeder) {
	name = strings.TrimLeft(name, `\`)
	if name == "" || s == nil {
		panic("seed: Register needs a name and a seeder")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	registry[name] = s
}

// Forget removes the seeder registered as name.
func Forget(name string) {
	registryMu.Lock()
	defer registryMu.Unlock()
	delete(registry, strings.TrimLeft(name, `\`))
}

// Lookup finds a seeder by name, with or without Namespace. It returns
// the name it was registered under.
func Lookup(name string) (string, Seeder, bool) {
	name = strings.TrimLeft(name, `\`)
	candidates := []string{name}
	if short, ok := strings.CutPrefix(name, Namespace); ok {
		candidates = append(candidates, short)
	} else {
		candidates = append(candidates, Namespace+name)
	}
	registryMu.RLock()
	defer registryMu.RUnlock()
	for _, c := range candidates {
		if s, ok := registry[c]; ok {
			return c, s, true
		}
	}
	return "", nil, false
}

// Names returns the registered seeder names, sorted.
func Names() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// Runner runs seeders, the source framework's Seeder base class: it
// prints progress to the console, remembers the seeders it ran for
// CallOnce, and carries the container and database to the seeders through
// the context.
type Runner struct {
	io        *console.IO
	container *container.Container
	db        *database.Manager

	mu     sync.Mutex
	called []string
}

// Option configures a Runner.
type Option func(*Runner)

// WithOutput prints "Name ...... RUNNING" and "Name ...... 12 ms DONE"
// lines for each seeder. Without it the runner is silent.
func WithOutput(io *console.IO) Option { return func(r *Runner) { r.io = io } }

// WithContainer exposes the application container to seeders (Container).
func WithContainer(c *container.Container) Option { return func(r *Runner) { r.container = c } }

// WithDatabase exposes the database manager to seeders (DB).
func WithDatabase(m *database.Manager) Option { return func(r *Runner) { r.db = m } }

// NewRunner returns a runner.
func NewRunner(opts ...Option) *Runner {
	r := &Runner{}
	for _, o := range opts {
		o(r)
	}
	return r
}

// Called returns the names of the seeders run so far, in order.
func (r *Runner) Called() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.called)
}

// Call runs the seeders with progress output. Each argument is a seeder
// name, a []string of names, or a Seeder.
func (r *Runner) Call(ctx context.Context, seeders ...any) error {
	return r.call(ctx, false, false, seeders)
}

// CallSilent runs the seeders without progress output.
func (r *Runner) CallSilent(ctx context.Context, seeders ...any) error {
	return r.call(ctx, true, false, seeders)
}

// CallOnce runs the seeders this runner has not run yet.
func (r *Runner) CallOnce(ctx context.Context, seeders ...any) error {
	return r.call(ctx, false, true, seeders)
}

type runnerKey struct{}

// WithRunner returns ctx carrying r for Call, CallSilent, CallOnce,
// Container and DB.
func WithRunner(ctx context.Context, r *Runner) context.Context {
	return context.WithValue(ctx, runnerKey{}, r)
}

// RunnerFrom returns the runner of ctx, or nil.
func RunnerFrom(ctx context.Context) *Runner {
	r, _ := ctx.Value(runnerKey{}).(*Runner)
	return r
}

// runnerOf returns the runner of ctx or a new silent one.
func runnerOf(ctx context.Context) *Runner {
	if r := RunnerFrom(ctx); r != nil {
		return r
	}
	return NewRunner()
}

// Call runs seeders with the runner of ctx (a silent one when ctx has
// none), the source framework's $this->call().
func Call(ctx context.Context, seeders ...any) error { return runnerOf(ctx).Call(ctx, seeders...) }

// CallSilent runs seeders without output, $this->callSilent().
func CallSilent(ctx context.Context, seeders ...any) error {
	return runnerOf(ctx).CallSilent(ctx, seeders...)
}

// CallOnce runs the seeders not run yet in this run, $this->callOnce().
func CallOnce(ctx context.Context, seeders ...any) error {
	return runnerOf(ctx).CallOnce(ctx, seeders...)
}

// Container returns the container of the runner in ctx, or nil.
func Container(ctx context.Context) *container.Container {
	if r := RunnerFrom(ctx); r != nil {
		return r.container
	}
	return nil
}

// DB returns the database manager of the runner in ctx, falling back to
// the manager of ctx (database.WithManager), then database.Default().
func DB(ctx context.Context) *database.Manager {
	if r := RunnerFrom(ctx); r != nil && r.db != nil {
		return r.db
	}
	return database.ManagerFrom(ctx)
}

type resolved struct {
	name   string
	seeder Seeder
}

// resolve turns the arguments into named seeders.
func resolve(seeders []any) ([]resolved, error) {
	out := make([]resolved, 0, len(seeders))
	for _, s := range seeders {
		switch x := s.(type) {
		case string:
			name, sd, ok := Lookup(x)
			if !ok {
				return nil, &NotFoundError{Name: x}
			}
			out = append(out, resolved{name, sd})
		case []string:
			more, err := resolve(stringsToAny(x))
			if err != nil {
				return nil, err
			}
			out = append(out, more...)
		case Seeder:
			out = append(out, resolved{nameOf(x), x})
		default:
			return nil, fmt.Errorf("seed: cannot call %T: want a seeder name or a Seeder", s)
		}
	}
	return out, nil
}

// nameOf returns the display name of a seeder value: its SeederName, or
// its Go type.
func nameOf(s Seeder) string {
	if n, ok := s.(Named); ok {
		return n.SeederName()
	}
	return strings.TrimPrefix(fmt.Sprintf("%T", s), "*")
}

func stringsToAny(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

func (r *Runner) call(ctx context.Context, silent, once bool, seeders []any) error {
	list, err := resolve(seeders)
	if err != nil {
		return err
	}
	ctx = WithRunner(ctx, r)
	for _, s := range list {
		if once && r.wasCalled(s.name) {
			continue
		}
		show := !silent && r.io != nil
		if show {
			r.io.Components().TwoColumnDetail(s.name, "<fg=yellow;options=bold>RUNNING</>")
		}
		start := time.Now()
		runCtx := ctx
		if mutesModelEvents(s.seeder) {
			runCtx = strata.WithoutEvents(ctx)
		}
		if err := s.seeder.Run(runCtx); err != nil {
			return err
		}
		if show {
			r.io.Components().TwoColumnDetail(s.name, "<fg=gray>"+formatMillis(time.Since(start))+" ms</> <fg=green;options=bold>DONE</>")
			r.io.NewLine()
		}
		r.mu.Lock()
		r.called = append(r.called, s.name)
		r.mu.Unlock()
	}
	return nil
}

func (r *Runner) wasCalled(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Contains(r.called, name)
}

// formatMillis renders d in whole milliseconds with thousands separators,
// like the source framework's number_format(ms).
func formatMillis(d time.Duration) string {
	ms := strconv.FormatInt(d.Round(time.Millisecond).Milliseconds(), 10)
	var b strings.Builder
	for i, c := range ms {
		if i > 0 && (len(ms)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}
