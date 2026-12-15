package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// KindChanged is the kind of the marker Changed records.
const KindChanged = "changed"

// ErrUnwaited fails a run that sleeps or waits, or whose Handle returns
// nil, while a future of Go has not been waited for.
var ErrUnwaited = errors.New("workflow: a future of workflow.Go was not waited for")

// Future is a step that Go runs in parallel with the rest of Handle.
type Future[T any] struct {
	run    *Run
	done   chan struct{}
	raw    json.RawMessage
	err    error
	name   string
	waited bool
}

// Go runs the step name in parallel: it returns at once, and the step's
// tries run in their own goroutine while Handle goes on. Wait returns
// its result. Each future is a step of its own in the run's history,
// with its own tries and retries, so a replay finds its result as for
// Step.
//
// Wait for every future before a sleep or a wait, and before Handle
// returns nil; otherwise the run fails with ErrUnwaited.
//
//	a := workflow.Go(run, "price from A", priceFrom(a))
//	b := workflow.Go(run, "price from B", priceFrom(b))
//	pa, errA := a.Wait()
//	pb, errB := b.Wait()
func Go[T any](run *Run, name string, fn func(ctx context.Context) (T, error), opts ...StepOption) *Future[T] {
	f := &Future[T]{run: run, done: make(chan struct{}), name: name}
	rec, needed, raw, err := run.prepare(name)
	run.mu.Lock()
	run.unwaited++
	run.mu.Unlock()
	if !needed {
		f.raw, f.err = raw, err
		close(f.done)
		return f
	}
	run.wg.Add(1)
	go func() {
		defer run.wg.Done()
		defer close(f.done)
		f.raw, f.err = run.try(rec, func(ctx context.Context) (json.RawMessage, error) {
			v, err := fn(ctx)
			if err != nil {
				return nil, err
			}
			b, err := json.Marshal(v)
			if err != nil {
				return nil, Fatal(fmt.Errorf("encoding the result: %w", err))
			}
			return b, nil
		}, opts)
	}()
	return f
}

// Wait waits for the step and returns its result, as Step does: a
// *StepError when its tries are spent, ErrSuspended when it must wait
// for its next try (return it from Handle).
func (f *Future[T]) Wait() (T, error) {
	<-f.done
	f.run.mu.Lock()
	if !f.waited {
		f.waited = true
		f.run.unwaited--
	}
	f.run.mu.Unlock()
	var out T
	if f.err != nil {
		return out, f.err
	}
	if len(f.raw) > 0 && string(f.raw) != "null" {
		if err := json.Unmarshal(f.raw, &out); err != nil {
			return out, fmt.Errorf("workflow: decoding the result of step %q: %w", f.name, err)
		}
	}
	return out, nil
}

// checkWaited fails the run when a future is not waited for, at a
// sleep or a wait.
func (r *Run) checkWaited(at string) error {
	r.mu.Lock()
	n := r.unwaited
	r.mu.Unlock()
	if n > 0 {
		return r.failWith(fmt.Errorf("%w: %d before %s", ErrUnwaited, n, at))
	}
	return nil
}

// Changed reports whether the run takes the code path of a change made
// while runs were in flight. It is true for runs that get to the call
// after the change was deployed (it records that once), and false for
// runs that had passed this point before: their history goes on with
// what the old code did there.
//
//	if run.Changed("sms receipt") {
//		if err := run.Do("send sms", sendSMS); err != nil {
//			return err
//		}
//	}
//
// name must be unique among the run's changes. Once no run that passed
// the point before the change is left, remove the old path; the call
// itself may stay or go, as a replay passes over a marker the code no
// longer asks for.
func (r *Run) Changed(name string) bool {
	r.mu.Lock()
	if r.abort != nil || r.fault != nil || r.suspended || r.lost.Load() {
		r.mu.Unlock()
		return false
	}
	key := KindChanged + "\x00" + name
	if _, dup := r.names[key]; dup {
		r.mu.Unlock()
		_ = r.failWith(fmt.Errorf("%w: %s", ErrDuplicateStep, describe(KindChanged, name)))
		return false
	}
	seq := r.seq + 1
	rec, recorded := r.steps[seq]
	switch {
	case recorded && rec.Kind == KindChanged && rec.Name == name:
		// Recorded by an earlier advance after the change.
		r.seq, r.names[key] = seq, seq
		r.mu.Unlock()
		return true
	case recorded:
		// The run passed this point before the change: its history
		// goes on with something else, and the marker takes no place.
		r.names[key] = 0
		r.mu.Unlock()
		return false
	}
	r.seq, r.names[key] = seq, seq
	r.mu.Unlock()
	now := r.now()
	return r.save(StepRecord{Seq: seq, Name: name, Kind: KindChanged, Status: StepCompleted, StartedAt: now, FinishedAt: now}) == nil
}
