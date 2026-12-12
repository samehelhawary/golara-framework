package schedule

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support"
)

// pollInterval is how often sub-minute and work loops check the clock,
// the source framework's 100ms.
const pollInterval = 100 * time.Millisecond

// errTaskFailed marks a task FAIL in the console without a message of its
// own (the failure is reported).
var errTaskFailed = errors.New("schedule: task failed")

// runner is one schedule:run.
type runner struct {
	s         *Schedule
	io        *console.IO
	startedAt time.Time
	eventsRan bool
	checked   map[*Event]time.Time
}

// RunDueOptions configure RunDue.
type RunDueOptions struct {
	// Whisper leaves out the "No scheduled commands are ready to run."
	// line when nothing is due.
	Whisper bool
}

// RunDue runs the events due now, then repeats sub-minute events until
// the end of the minute, the source framework's schedule:run. Output goes
// to io; with opts.Whisper, "No scheduled commands are ready to run." is not
// written. It waits for events run in the background before returning.
func (s *Schedule) RunDue(ctx context.Context, io *console.IO, opts RunDueOptions) error {
	whisper := opts.Whisper
	r := &runner{s: s, io: io, startedAt: s.now(ctx), checked: map[*Event]time.Time{}}
	events := s.DueEvents(ctx, r.startedAt)
	var repeatable []*Event
	for _, e := range events {
		if e.IsRepeatable() {
			repeatable = append(repeatable, e)
		}
	}
	if len(repeatable) > 0 {
		r.clearInterrupt(ctx)
	}
	for _, e := range events {
		r.consider(ctx, e)
	}
	if len(repeatable) > 0 {
		if err := r.repeat(ctx, repeatable); err != nil {
			s.Wait()
			return err
		}
	}
	s.Wait()
	if !r.eventsRan && !whisper {
		io.Components().Info("No scheduled commands are ready to run.")
	}
	return nil
}

func (r *runner) clearInterrupt(ctx context.Context) {
	if st, err := r.s.Store(""); err == nil {
		if _, err := st.Forget(ctx, InterruptKey); err != nil {
			r.s.reportErr(ctx, err)
		}
	}
}

// consider runs e unless it is paused, filtered out or taken by another
// server.
func (r *runner) consider(ctx context.Context, e *Event) {
	r.checked[e] = r.s.now(ctx)
	if r.s.IsPaused(ctx) && !e.RunsWhenPaused() {
		r.s.dispatch(ctx, TaskSkipped{Task: e, Reason: SkipPaused})
		return
	}
	if !e.FiltersPass(ctx) {
		r.s.dispatch(ctx, TaskSkipped{Task: e, Reason: ConditionNotMet})
		return
	}
	if e.OnOneServerEnabled() {
		ok, err := r.s.ServerShouldRun(ctx, e, r.startedAt)
		if err != nil {
			r.s.reportErr(ctx, err)
		}
		if !ok {
			r.io.Components().Info(fmt.Sprintf("Skipping [%s] because the command already ran on another server.", e.Summary()))
			r.s.dispatch(ctx, TaskSkipped{Task: e, Reason: RanOnAnotherServer})
			return
		}
	}
	r.run(ctx, e)
	r.eventsRan = true
}

// repeat runs the repeatable events each time their interval has passed
// until the end of the minute, an interrupt, or ctx ends.
func (r *runner) repeat(ctx context.Context, events []*Event) error {
	end := r.startedAt.Truncate(time.Minute).Add(time.Minute)
	down := false
	for r.s.now(ctx).Before(end) {
		for _, e := range events {
			if r.s.HasBeenInterruptedSince(ctx, r.startedAt) {
				return nil
			}
			last, ok := r.checked[e]
			if ok && r.s.now(ctx).Sub(last) < time.Duration(e.a.repeatSeconds)*time.Second {
				continue
			}
			down = down || r.s.isDown(ctx)
			if down && !e.RunsInMaintenanceMode() {
				continue
			}
			r.consider(ctx, e)
		}
		if err := support.Sleep(ctx, pollInterval); err != nil {
			return err
		}
	}
	return nil
}

// run runs e as a console task and dispatches its events.
func (r *runner) run(ctx context.Context, e *Event) {
	bg := ""
	if e.a.background {
		bg = " in background"
	}
	desc := fmt.Sprintf("<fg=gray>%s</> Running [%s]%s",
		r.s.now(ctx).In(r.s.location()).Format(time.DateTime), e.Summary(), bg)
	_ = r.io.Components().Task(desc, func() error {
		r.s.dispatch(ctx, TaskStarting{Task: e})
		start := time.Now()
		x, err := e.Run(ctx)
		runtime := roundRuntime(time.Since(start))
		if err == nil && !e.a.background && x.ExitCode != 0 { // a background run is still going
			err = fmt.Errorf("scheduled command [%s] failed with exit code [%d]", e.Summary(), x.ExitCode)
		}
		if err != nil {
			r.s.dispatch(ctx, TaskFailed{Task: e, Err: err, Runtime: runtime})
			r.s.reportErr(ctx, err)
			r.longRunning(e, runtime)
			return errTaskFailed
		}
		r.s.dispatch(ctx, TaskFinished{Task: e, Runtime: runtime})
		r.longRunning(e, runtime)
		return nil
	})
	if e.kind == KindCommand || e.kind == KindExec {
		r.io.Components().BulletList(e.Summary())
	}
}

func (r *runner) longRunning(e *Event, d time.Duration) {
	for _, l := range r.s.longRunning {
		if d > l.threshold {
			l.fn(e, d)
		}
	}
}

// roundRuntime rounds to hundredths of a second, as the source framework
// reports runtimes.
func roundRuntime(d time.Duration) time.Duration {
	return time.Duration(math.Round(d.Seconds()*100)) * 10 * time.Millisecond
}

// Work runs run at the start of every minute, given the minute, until
// ctx ends, then waits for the runs still going: the source framework's
// schedule:work, with runs in goroutines instead of processes.
func (s *Schedule) Work(ctx context.Context, run func(ctx context.Context, minute time.Time)) {
	done := make(chan struct{}, 1)
	running := 0
	var last time.Time
	runCtx := context.WithoutCancel(ctx)
	for ctx.Err() == nil {
		now := s.now(ctx)
		minute := now.Truncate(time.Minute)
		if now.Second() == 0 && !minute.Equal(last) {
			last = minute
			running++
			go func() {
				defer func() { done <- struct{}{} }()
				run(runCtx, minute)
			}()
		}
		for drained := false; !drained; {
			select {
			case <-done:
				running--
			default:
				drained = true
			}
		}
		if support.Sleep(ctx, pollInterval) != nil {
			break
		}
	}
	for ; running > 0; running-- {
		<-done
	}
}
