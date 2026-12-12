package schedule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http/client"
	"github.com/samehelhawary/golara-framework/process"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// The cache keys of the scheduler's signals, the source framework's.
const (
	PausedKey    = "illuminate:schedule:paused"
	InterruptKey = "illuminate:schedule:interrupt"
)

// ErrNoCache is returned when a cache is needed (pause, interrupt,
// overlap and one-server locks) and the schedule has none.
var ErrNoCache = errors.New("schedule: no cache store")

// CommandRunner runs a console command of the application with its
// arguments and returns its output and exit code.
type CommandRunner func(ctx context.Context, args []string) (output string, code int, err error)

// Schedule holds the scheduled events, the source framework's Schedule.
// Define events at boot; a defined schedule can be run from several
// goroutines.
type Schedule struct {
	mu     sync.Mutex
	events []*Event

	pending    *PendingAttributes
	groupStack []*PendingAttributes

	tz          *time.Location // the default time zone of events
	base        *time.Location // where events without a zone are read
	clock       chrono.Clock
	env         func() string
	down        func(ctx context.Context) bool
	caches      func(name string) (cache.LockStore, error)
	cacheName   string
	dispatcher  func() *events.Dispatcher
	report      func(ctx context.Context, err error)
	commands    CommandRunner
	httpFactory func() *client.Factory
	procFactory func() *process.Factory
	busFn       func(ctx context.Context) *bus.Dispatcher
	mailer      func() OutputMailer
	basePath    string
	storagePath string

	evMutex    EventMutex
	schedMutex SchedulingMutex

	pausable          bool
	interruptible     bool
	alwaysOnOneServer bool

	longRunning []longRunning

	bg sync.WaitGroup
}

type longRunning struct {
	threshold time.Duration
	fn        func(e *Event, runtime time.Duration)
}

// Option configures a Schedule.
type Option func(*Schedule)

// New returns an empty schedule.
func New(opts ...Option) *Schedule {
	s := &Schedule{pausable: true, interruptible: true}
	for _, o := range opts {
		o(s)
	}
	return s
}

// WithTimezone sets the default time zone of events, the source
// framework's app.schedule_timezone.
func WithTimezone(loc *time.Location) Option { return func(s *Schedule) { s.tz = loc } }

// WithLocation sets the zone events without a time zone are read in, the
// application's time zone (time.Local by default).
func WithLocation(loc *time.Location) Option { return func(s *Schedule) { s.base = loc } }

// WithClock sets the clock; by default the clock in ctx, else chrono's.
func WithClock(c chrono.Clock) Option { return func(s *Schedule) { s.clock = c } }

// WithEnvironment sets the function giving the application environment.
func WithEnvironment(fn func() string) Option { return func(s *Schedule) { s.env = fn } }

// WithMaintenance sets the function reporting maintenance mode.
func WithMaintenance(fn func(ctx context.Context) bool) Option {
	return func(s *Schedule) { s.down = fn }
}

// WithCache sets the cache stores used for locks and signals; name "" is
// the default store.
func WithCache(fn func(name string) (cache.LockStore, error)) Option {
	return func(s *Schedule) { s.caches = fn }
}

// WithEventsResolver sets the event dispatcher scheduler events go to; by default
// the dispatcher in ctx or the events package default.
func WithEventsResolver(fn func() *events.Dispatcher) Option {
	return func(s *Schedule) { s.dispatcher = fn }
}

// WithReporter sets where errors that do not stop a run are reported
// (failed tasks, pings, locks); by default they are logged with slog.
func WithReporter(fn func(ctx context.Context, err error)) Option {
	return func(s *Schedule) { s.report = fn }
}

// WithCommands sets how console commands run.
func WithCommands(r CommandRunner) Option { return func(s *Schedule) { s.commands = r } }

// WithHTTP sets the HTTP client factory used by pings.
func WithHTTP(fn func() *client.Factory) Option { return func(s *Schedule) { s.httpFactory = fn } }

// WithProcesses sets the process factory used by exec events.
func WithProcesses(fn func() *process.Factory) Option {
	return func(s *Schedule) { s.procFactory = fn }
}

// WithBus sets the bus jobs are dispatched with; by default the bus in
// ctx or the bus package default.
func WithBus(fn func(ctx context.Context) *bus.Dispatcher) Option {
	return func(s *Schedule) { s.busFn = fn }
}

// WithPaths sets the directory exec events run in and the storage
// directory captured output goes to (storage/logs).
func WithPaths(base, storage string) Option {
	return func(s *Schedule) { s.basePath, s.storagePath = base, storage }
}

// WithMutexes replaces the overlap and one-server mutexes (cache locks by
// default).
func WithMutexes(ev EventMutex, sched SchedulingMutex) Option {
	return func(s *Schedule) { s.evMutex, s.schedMutex = ev, sched }
}

func (s *Schedule) now(ctx context.Context) time.Time {
	if s.clock != nil {
		return s.clock.Now()
	}
	return chrono.Now(ctx)
}

func (s *Schedule) location() *time.Location {
	if s.base != nil {
		return s.base
	}
	return time.Local
}

func (s *Schedule) environment() string {
	if s.env == nil {
		return ""
	}
	return s.env()
}

func (s *Schedule) isDown(ctx context.Context) bool { return s.down != nil && s.down(ctx) }

// Store returns the cache store named name ("" for the default).
func (s *Schedule) Store(name string) (cache.LockStore, error) {
	if s.caches == nil {
		return nil, ErrNoCache
	}
	return s.caches(name)
}

// EventMutex returns the overlap mutex.
func (s *Schedule) EventMutex() EventMutex { return s.eventMutex() }

func (s *Schedule) eventMutex() EventMutex {
	if s.evMutex != nil {
		return s.evMutex
	}
	return &CacheEventMutex{s: s}
}

func (s *Schedule) schedulingMutex() SchedulingMutex {
	if s.schedMutex != nil {
		return s.schedMutex
	}
	return &CacheSchedulingMutex{s: s}
}

// UseCache uses the named cache store for the overlap and one-server
// locks.
func (s *Schedule) UseCache(store string) *Schedule {
	s.cacheName = store
	return s
}

func (s *Schedule) reportErr(ctx context.Context, err error) {
	if s.report != nil {
		s.report(ctx, err)
		return
	}
	slog.ErrorContext(ctx, "schedule: "+err.Error())
}

func (s *Schedule) dispatch(ctx context.Context, e any) {
	var d *events.Dispatcher
	if s.dispatcher != nil {
		d = s.dispatcher()
	}
	if d == nil {
		d = events.From(ctx)
	}
	if d == nil {
		return
	}
	if err := d.Dispatch(ctx, e); err != nil {
		s.reportErr(ctx, err)
	}
}

func (s *Schedule) processes() *process.Factory {
	if s.procFactory != nil {
		return s.procFactory()
	}
	return process.Default()
}

func (s *Schedule) ping(ctx context.Context, url string) error {
	f := client.Default()
	if s.httpFactory != nil {
		f = s.httpFactory()
	}
	_, err := f.New().ConnectTimeout(10*time.Second).Timeout(30*time.Second).Get(ctx, url)
	return err
}

func (s *Schedule) dispatchJob(ctx context.Context, e *Event) error {
	var d *bus.Dispatcher
	if s.busFn != nil {
		d = s.busFn(ctx)
	}
	if d == nil {
		d = bus.From(ctx)
	}
	if d == nil {
		return bus.ErrNoDispatcher
	}
	var opts []bus.Option
	if e.jobQueue != "" {
		opts = append(opts, bus.OnQueue(e.jobQueue))
	}
	if e.jobConn != "" {
		opts = append(opts, bus.OnConnection(e.jobConn))
	}
	return d.Dispatch(ctx, e.job, opts...)
}

// --- defining events ---

func (s *Schedule) add(e *Event) *Event {
	if s.tz != nil {
		e.a.timezone = s.tz
	}
	s.mergePending(e)
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
	return e
}

// Command schedules a console command of the application: line is the
// command and its arguments as typed ("emails:send --force"); args are
// added as they are.
func (s *Schedule) Command(line string, args ...string) *Event {
	e := newEvent(s, KindCommand)
	e.args = append(console.SplitCommandLine(line), args...)
	e.command = joinCommand(line, args)
	return s.add(e)
}

// Exec schedules a shell command line; args are quoted and added.
func (s *Schedule) Exec(command string, args ...string) *Event {
	e := newEvent(s, KindExec)
	e.command = joinCommand(command, args)
	return s.add(e)
}

func joinCommand(line string, args []string) string {
	if len(args) == 0 {
		return line
	}
	parts := []string{line}
	for _, a := range args {
		if strings.HasPrefix(a, "-") || isNumeric(a) {
			parts = append(parts, a)
		} else {
			parts = append(parts, EscapeArgument(a))
		}
	}
	return strings.Join(parts, " ")
}

func isNumeric(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// Call schedules a Go function, the source framework's call(); an error
// it returns fails the run. Name it to prevent overlapping or to run it
// on one server.
func (s *Schedule) Call(fn func(ctx context.Context) error) *Event {
	e := newEvent(s, KindCallback)
	e.callback = fn
	return s.add(e)
}

// Job schedules dispatching a queued job, on queue and connection when
// given (queue first). The event is named after the job.
func (s *Schedule) Job(job queue.Handler, queueAndConnection ...string) *Event {
	e := newEvent(s, KindJob)
	e.job = job
	if len(queueAndConnection) > 0 {
		e.jobQueue = queueAndConnection[0]
	}
	if len(queueAndConnection) > 1 {
		e.jobConn = queueAndConnection[1]
	}
	name, err := queue.NameOf(job)
	if err != nil {
		name = fmt.Sprintf("%T", job)
	}
	if d, ok := job.(interface{ DisplayName() string }); ok {
		name = d.DisplayName()
	}
	e.Describe(name)
	return s.add(e)
}

// Events returns the scheduled events.
func (s *Schedule) Events() []*Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*Event(nil), s.events...)
}

// EventsForEnvironments returns the events that run in any of envs.
func (s *Schedule) EventsForEnvironments(envs ...string) []*Event {
	var out []*Event
	for _, e := range s.Events() {
		for _, env := range envs {
			if e.RunsInEnvironment(env) {
				out = append(out, e)
				break
			}
		}
	}
	return out
}

// DueEvents returns the events due at now.
func (s *Schedule) DueEvents(ctx context.Context, now time.Time) []*Event {
	var out []*Event
	for _, e := range s.Events() {
		if e.IsDue(ctx, now) {
			out = append(out, e)
		}
	}
	return out
}

// Wait waits for the events running in the background.
func (s *Schedule) Wait() { s.bg.Wait() }

// --- pending attributes and groups ---

// PendingAttributes are attributes applied to the next event defined, or
// to every event of a group: the source framework's Schedule::daily()
// and friends, and PendingEventAttributes.
type PendingAttributes struct {
	Attrs[*PendingAttributes]
}

// With starts attributes for the next event or group:
// s.With().Daily().Command("x") or s.With().Hourly().Group(fn).
func (s *Schedule) With() *PendingAttributes {
	if s.pending == nil {
		p := &PendingAttributes{}
		a := newAttrs()
		if n := len(s.groupStack); n > 0 {
			a = s.groupStack[n-1].a.clone()
		}
		p.Attrs = Attrs[*PendingAttributes]{a: a, self: p, s: s}
		s.pending = p
	}
	return s.pending
}

// Group defines events that share these attributes; groups nest.
func (p *PendingAttributes) Group(fn func(s *Schedule)) {
	s := p.s
	s.groupStack = append(s.groupStack, p)
	s.pending = nil
	fn(s)
	s.groupStack = s.groupStack[:len(s.groupStack)-1]
}

// Command defines a command event with these attributes.
func (p *PendingAttributes) Command(line string, args ...string) *Event {
	return p.s.Command(line, args...)
}

// Exec defines an exec event with these attributes.
func (p *PendingAttributes) Exec(command string, args ...string) *Event {
	return p.s.Exec(command, args...)
}

// Call defines a callback event with these attributes.
func (p *PendingAttributes) Call(fn func(ctx context.Context) error) *Event { return p.s.Call(fn) }

// Job defines a job event with these attributes.
func (p *PendingAttributes) Job(job queue.Handler, queueAndConnection ...string) *Event {
	return p.s.Job(job, queueAndConnection...)
}

func (s *Schedule) mergePending(e *Event) {
	var p *PendingAttributes
	switch {
	case s.pending != nil:
		p, s.pending = s.pending, nil
	case len(s.groupStack) > 0:
		p = s.groupStack[len(s.groupStack)-1]
	default:
		return
	}
	a := p.a
	e.a.expression = a.expression
	e.a.repeatSeconds = a.repeatSeconds
	if a.hasDescription {
		e.Describe(a.description)
	}
	if len(a.attributes) > 0 {
		e.WithAttributes(a.attributes)
	}
	if a.timezone != nil {
		e.a.timezone = a.timezone
	}
	if a.user != "" {
		e.a.user = a.user
	}
	if len(a.environments) > 0 {
		e.Environments(a.environments...)
	}
	if a.evenInMaintenance {
		e.EvenInMaintenanceMode()
	}
	if a.evenWhenPaused {
		e.EvenWhenPaused()
	}
	if a.withoutOverlapping {
		e.WithoutOverlapping(a.expiresAt)
	}
	if a.onOneServer {
		e.OnOneServer()
	}
	if a.background {
		e.RunInBackground()
	}
	e.a.filters = append(e.a.filters, a.filters...)
	e.a.rejects = append(e.a.rejects, a.rejects...)
	e.a.befores = append(e.a.befores, a.befores...)
	e.a.afters = append(e.a.afters, a.afters...)
	if a.output != "" {
		e.a.output, e.a.append = a.output, a.append
	}
	e.a.capture = e.a.capture || a.capture
}

// --- schedule-wide settings ---

// AlwaysOnOneServer runs every event on one server, except unnamed
// callbacks, the source framework's Schedule::alwaysOnOneServer.
func (s *Schedule) AlwaysOnOneServer(on ...bool) *Schedule {
	s.alwaysOnOneServer = len(on) == 0 || on[0]
	return s
}

// WithoutInterruptionPolling turns pausing and interrupting off.
func (s *Schedule) WithoutInterruptionPolling() *Schedule {
	s.pausable, s.interruptible = false, false
	return s
}

// Pausable reports whether schedule:pause is honoured.
func (s *Schedule) Pausable() bool { return s.pausable }

// Interruptible reports whether schedule:interrupt is honoured.
func (s *Schedule) Interruptible() bool { return s.interruptible }

// WhenTaskRunsLongerThan calls fn after a task that ran longer than
// threshold, finished or failed.
func (s *Schedule) WhenTaskRunsLongerThan(threshold time.Duration, fn func(e *Event, runtime time.Duration)) *Schedule {
	s.longRunning = append(s.longRunning, longRunning{threshold, fn})
	return s
}

// ServerShouldRun reports whether this server takes event's run at t,
// acquiring the one-server lock.
func (s *Schedule) ServerShouldRun(ctx context.Context, e *Event, t time.Time) (bool, error) {
	return s.schedulingMutex().Create(ctx, e, t)
}

// --- pause and interrupt ---

// Pause pauses the scheduler (until Resume) in every process sharing
// the cache.
func (s *Schedule) Pause(ctx context.Context) error {
	st, err := s.Store("")
	if err != nil {
		return err
	}
	if err := st.Put(ctx, PausedKey, []byte("1"), 0); err != nil {
		return err
	}
	s.dispatch(ctx, Paused{})
	return nil
}

// Resume resumes a paused scheduler.
func (s *Schedule) Resume(ctx context.Context) error {
	st, err := s.Store("")
	if err != nil {
		return err
	}
	if _, err := st.Forget(ctx, PausedKey); err != nil {
		return err
	}
	s.dispatch(ctx, Resumed{})
	return nil
}

// IsPaused reports whether the scheduler is paused; always false when it
// is not pausable or has no cache.
func (s *Schedule) IsPaused(ctx context.Context) bool {
	if !s.pausable {
		return false
	}
	st, err := s.Store("")
	if err != nil {
		return false
	}
	v, ok, err := st.Get(ctx, PausedKey)
	return err == nil && ok && truthy(v)
}

// Interrupt asks running schedule:run processes to stop repeating
// sub-minute events.
func (s *Schedule) Interrupt(ctx context.Context) error {
	st, err := s.Store("")
	if err != nil {
		return err
	}
	ms := s.now(ctx).UnixMilli()
	return st.Put(ctx, InterruptKey, []byte(strconv.FormatInt(ms, 10)), 0)
}

// HasBeenInterruptedSince reports whether Interrupt was called at or
// after t.
func (s *Schedule) HasBeenInterruptedSince(ctx context.Context, t time.Time) bool {
	if !s.interruptible {
		return false
	}
	st, err := s.Store("")
	if err != nil {
		return false
	}
	v, ok, err := st.Get(ctx, InterruptKey)
	if err != nil || !ok {
		return false
	}
	ms, err := strconv.ParseInt(phpInt(string(v)), 10, 64)
	return err == nil && ms >= t.UnixMilli()
}

// phpInt reads an integer stored by PHP ("i:123;") or as text.
func phpInt(v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "i:") && strings.HasSuffix(v, ";") {
		return v[2 : len(v)-1]
	}
	return v
}

// truthy reads a cached flag: PHP stores true as "b:1;", Go as "1".
func truthy(v []byte) bool {
	switch strings.TrimSpace(string(v)) {
	case "", "0", "b:0;", "false", "N;":
		return false
	}
	return true
}
