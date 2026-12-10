package schedule

import (
	"context"
	"crypto/sha1" //nolint:gosec // the source framework's mutex names are sha1 hashes
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	golaraerrors "github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/queue"
)

// Kind is what an event runs.
type Kind int

// The event kinds.
const (
	// KindCommand runs a console command of the application, in process.
	KindCommand Kind = iota
	// KindExec runs a shell command line.
	KindExec
	// KindCallback calls a Go function, the source framework's
	// CallbackEvent.
	KindCallback
	// KindJob dispatches a queued job.
	KindJob
)

// Execution is one run of an event, given to hooks: the exit code (0
// before the event ran) and, for command and exec events, the output.
type Execution struct {
	Event    *Event
	ExitCode int
	Output   string
	// Err is the error a callback or job returned, or the error running
	// a command or process.
	Err error
	// SkippedBecauseOverlapping is set when the run was skipped because a
	// previous run still holds the overlap lock.
	SkippedBecauseOverlapping bool
}

// Event is a scheduled task, the source framework's Event and
// CallbackEvent. Events are defined at boot; running them does not change
// them, so the same schedule can run in several goroutines.
type Event struct {
	Attrs[*Event]

	kind     Kind
	command  string   // command and exec: the command line shown and hashed
	args     []string // command: the console command and its arguments
	callback func(ctx context.Context) error
	job      queue.Handler
	jobQueue string
	jobConn  string

	mutexName func(e *Event) string
}

func newEvent(s *Schedule, kind Kind) *Event {
	e := &Event{kind: kind}
	e.Attrs = Attrs[*Event]{a: newAttrs(), self: e, s: s, guard: e.guard}
	return e
}

func (e *Event) guard(op string) {
	if e.kind != KindCallback && e.kind != KindJob {
		return
	}
	switch op {
	case "runInBackground":
		panic("schedule: scheduled closures can not be run in the background")
	case "withoutOverlapping":
		if !e.a.hasDescription {
			panic("schedule: a scheduled event name is required to prevent overlapping; use Name before WithoutOverlapping")
		}
	case "onOneServer":
		if !e.a.hasDescription {
			panic("schedule: a scheduled event name is required to only run on one server; use Name before OnOneServer")
		}
	}
}

// Kind returns what the event runs.
func (e *Event) Kind() Kind { return e.kind }

// Command returns the command line of a command or exec event, "" for
// callbacks and jobs.
func (e *Event) Command() string { return e.command }

// Schedule returns the schedule the event belongs to.
func (e *Event) Schedule() *Schedule { return e.s }

// IsRepeatable reports whether the event repeats within the minute.
func (e *Event) IsRepeatable() bool { return e.a.repeatSeconds > 0 }

// RunsInMaintenanceMode reports whether the event runs while the
// application is down.
func (e *Event) RunsInMaintenanceMode() bool { return e.a.evenInMaintenance }

// RunsWhenPaused reports whether the event runs while the scheduler is
// paused.
func (e *Event) RunsWhenPaused() bool { return e.a.evenWhenPaused }

// RunsInEnvironment reports whether the event runs in env.
func (e *Event) RunsInEnvironment(env string) bool {
	return len(e.a.environments) == 0 || slices.Contains(e.a.environments, env)
}

// OnOneServerEnabled reports whether the event runs on one server only:
// set on the event, or for every named event with AlwaysOnOneServer.
func (e *Event) OnOneServerEnabled() bool {
	if e.a.onOneServer {
		return true
	}
	unnamed := (e.kind == KindCallback || e.kind == KindJob) && !e.a.hasDescription
	return e.s.alwaysOnOneServer && !unnamed
}

// location is the zone the expression is read in.
func (e *Event) location() *time.Location {
	if e.a.timezone != nil {
		return e.a.timezone
	}
	return e.s.location()
}

func (e *Event) cron() *Cron {
	c, err := ParseCron(e.a.expression)
	if err != nil {
		panic(err)
	}
	return c
}

// IsDue reports whether the event is due at now: its expression matches
// in its time zone, the application is not down (unless
// EvenInMaintenanceMode) and the environment is one of the event's.
func (e *Event) IsDue(ctx context.Context, now time.Time) bool {
	if !e.RunsInMaintenanceMode() && e.s.isDown(ctx) {
		return false
	}
	return e.ExpressionPasses(now) && e.RunsInEnvironment(e.s.environment())
}

// ExpressionPasses reports whether the expression matches now, read in
// the event's time zone.
func (e *Event) ExpressionPasses(now time.Time) bool {
	return e.cron().Matches(now.In(e.location()))
}

// FiltersPass reports whether every When condition holds and no Skip
// condition does, including the overlap check of WithoutOverlapping.
func (e *Event) FiltersPass(ctx context.Context) bool {
	for _, f := range e.a.filters {
		if !f(ctx) {
			return false
		}
	}
	for _, r := range e.a.rejects {
		if r(ctx) {
			return false
		}
	}
	if e.a.withoutOverlapping && e.mutexExists(ctx) {
		return false
	}
	return true
}

func (e *Event) mutexExists(ctx context.Context) bool {
	ok, err := e.s.eventMutex().Exists(ctx, e)
	if err != nil {
		e.s.reportErr(ctx, err)
	}
	return ok
}

// NextRunDate returns the next time after now the expression matches, in
// the event's time zone; nth skips that many further matches and
// allowCurrent includes now's minute.
func (e *Event) NextRunDate(now time.Time, nth int, allowCurrent bool) time.Time {
	c := e.cron()
	t := c.Next(now.In(e.location()), allowCurrent)
	for range nth {
		if t.IsZero() {
			break
		}
		t = c.Next(t, false)
	}
	return t
}

// NextDueDate is the next run shown by schedule:list: NextRunDate, or for
// a repeatable event due this minute, the next multiple of its repeat
// seconds.
func (e *Event) NextDueDate(now time.Time) time.Time {
	local := now.In(e.location())
	if e.IsRepeatable() && e.cron().Matches(local) {
		n := e.a.repeatSeconds
		start := local.Truncate(time.Minute)
		return start.Add(time.Duration((local.Second()/n+1)*n) * time.Second)
	}
	return e.NextRunDate(now, 0, false)
}

// MutexName is the cache key of the event's overlap lock, the source
// framework's: framework/schedule-sha1(expression + command) with the
// command as "php artisan …" for console commands; for callbacks and
// jobs, framework/schedule-sha1(name).
func (e *Event) MutexName() string {
	if e.mutexName != nil {
		return e.mutexName(e)
	}
	if e.kind == KindCallback || e.kind == KindJob {
		return "framework/schedule-" + sha1Hex(e.a.description)
	}
	cmd := e.command
	if e.kind == KindCommand {
		cmd = "php artisan " + cmd
	}
	return "framework" + string(filepath.Separator) + "schedule-" + sha1Hex(e.a.expression+cmd)
}

func sha1Hex(s string) string {
	h := sha1.Sum([]byte(s)) //nolint:gosec // see the import
	return hex.EncodeToString(h[:])
}

// CreateMutexNameUsing sets the overlap lock's name.
func (e *Event) CreateMutexNameUsing(name string) *Event {
	e.mutexName = func(*Event) string { return name }
	return e
}

// CreateMutexNameWith computes the overlap lock's name.
func (e *Event) CreateMutexNameWith(fn func(e *Event) string) *Event {
	e.mutexName = fn
	return e
}

// Summary is what schedule:run and schedule:list show for the event: its
// description, else its command line ("Callback" for unnamed callbacks).
func (e *Event) Summary() string {
	if e.a.hasDescription {
		return e.a.description
	}
	if e.kind == KindCallback || e.kind == KindJob {
		return "Callback"
	}
	return e.command
}

// Run runs the event once, with its hooks, and returns the run (for a
// background run, the run is filled in by its goroutine: read it only
// after Schedule.Wait). A
// callback or job error is returned after the after hooks ran; a run
// skipped by the overlap lock returns with SkippedBecauseOverlapping. In
// the background the event runs in a goroutine the schedule waits for in
// Wait, and Run returns at once.
func (e *Event) Run(ctx context.Context) (*Execution, error) { return e.run(ctx, e.a.background) }

// RunNow runs the event in the foreground even when it runs in the
// background on schedule, as schedule:test does.
func (e *Event) RunNow(ctx context.Context) (*Execution, error) { return e.run(ctx, false) }

func (e *Event) run(ctx context.Context, background bool) (*Execution, error) {
	x := &Execution{Event: e}
	if e.a.withoutOverlapping {
		ok, err := e.s.eventMutex().Create(ctx, e)
		if err != nil {
			return x, err
		}
		if !ok {
			x.SkippedBecauseOverlapping = true
			return x, nil
		}
	}
	if err := e.callHooks(ctx, e.a.befores, x); err != nil {
		e.removeMutex(ctx)
		return x, err
	}
	if background {
		e.s.bg.Add(1)
		go func() {
			defer e.s.bg.Done()
			bctx := context.WithoutCancel(ctx)
			e.execute(bctx, x)
			if err := e.finish(bctx, x); err != nil {
				e.s.reportErr(bctx, err)
			}
			e.s.dispatch(bctx, BackgroundTaskFinished{Task: e})
		}()
		return x, nil
	}
	e.execute(ctx, x)
	if err := e.finish(ctx, x); err != nil {
		return x, err
	}
	if e.kind == KindCallback || e.kind == KindJob {
		return x, x.Err
	}
	return x, nil
}

// Finish runs the after hooks with an exit code and releases the overlap
// lock, the source framework's finish (used by schedule:finish).
func (e *Event) Finish(ctx context.Context, exitCode int) error {
	return e.finish(ctx, &Execution{Event: e, ExitCode: exitCode})
}

func (e *Event) finish(ctx context.Context, x *Execution) error {
	defer e.removeMutex(ctx)
	return e.callHooks(ctx, e.a.afters, x)
}

func (e *Event) callHooks(ctx context.Context, hooks []Hook, x *Execution) (err error) {
	defer golaraerrors.Recover(&err)
	for _, h := range hooks {
		if err := h(ctx, x); err != nil {
			return err
		}
	}
	return nil
}

func (e *Event) removeMutex(ctx context.Context) {
	if !e.a.withoutOverlapping {
		return
	}
	if err := e.s.eventMutex().Forget(ctx, e); err != nil {
		e.s.reportErr(ctx, err)
	}
}

// execute runs the task and records its exit code, output and error.
func (e *Event) execute(ctx context.Context, x *Execution) {
	var err error
	switch e.kind {
	case KindCallback:
		err = e.call(ctx, e.callback)
	case KindJob:
		err = e.call(ctx, func(ctx context.Context) error { return e.s.dispatchJob(ctx, e) })
	case KindCommand:
		x.ExitCode, x.Output, err = e.runCommand(ctx)
	case KindExec:
		x.ExitCode, x.Output, err = e.runExec(ctx)
	}
	x.Err = err
	if err != nil && x.ExitCode == 0 {
		x.ExitCode = 1
	}
	if e.kind == KindCommand || e.kind == KindExec {
		if werr := e.writeOutput(x.Output); werr != nil {
			e.s.reportErr(ctx, werr)
		}
	}
}

func (e *Event) call(ctx context.Context, fn func(ctx context.Context) error) (err error) {
	defer golaraerrors.Recover(&err)
	return fn(ctx)
}

func (e *Event) runCommand(ctx context.Context) (code int, out string, err error) {
	r := e.s.commands
	if r == nil {
		return 1, "", errors.New("schedule: no console to run commands")
	}
	defer golaraerrors.Recover(&err)
	out, code, err = r(ctx, e.args)
	if err != nil {
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += err.Error() + "\n"
		if code == 0 {
			code = 1
		}
		err = nil // a failed command is its exit code, as with a process
	}
	return code, out, err
}

func (e *Event) runExec(ctx context.Context) (int, string, error) {
	line := e.command
	if e.a.user != "" && runtime.GOOS != "windows" {
		line = "sudo -u " + e.a.user + " -- sh -c " + EscapeArgument(line)
	}
	p := e.s.processes().Shell(line).Forever()
	if dir := e.s.basePath; dir != "" {
		p = p.Dir(dir)
	}
	res, err := p.Run(ctx)
	if res == nil {
		return 1, "", err
	}
	return res.ExitCode(), res.Output() + res.ErrorOutput(), err
}

// outputPath is where the output is written: the event's file, or with
// output captured and no file, storage/logs/schedule-sha1(mutex).log.
func (e *Event) outputPath() string {
	if e.a.output != "" {
		return e.a.output
	}
	if e.a.capture && e.s.storagePath != "" {
		return filepath.Join(e.s.storagePath, "logs", "schedule-"+sha1Hex(e.MutexName())+".log")
	}
	return ""
}

func (e *Event) writeOutput(out string) error {
	path := e.outputPath()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("schedule: output: %w", err)
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if e.a.append {
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(path, flags, 0o600) //nolint:gosec // the path is the application's choice
	if err != nil {
		return fmt.Errorf("schedule: output: %w", err)
	}
	if _, err := f.WriteString(out); err != nil {
		_ = f.Close()
		return fmt.Errorf("schedule: output: %w", err)
	}
	return f.Close()
}

// EscapeArgument quotes s for a shell, the source framework's
// ProcessUtils::escapeArgument: single quotes on Unix, double quotes on
// Windows.
func EscapeArgument(s string) string {
	if runtime.GOOS == "windows" {
		if s == "" {
			return `""`
		}
		s = strings.ReplaceAll(s, `"`, `""`)
		return `"` + s + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
