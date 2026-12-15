package workflow

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Failer is implemented by a workflow that does something when a run
// fails (not when it is cancelled): Failed gets the run, its history and
// the cause, once. An error it returns is reported.
type Failer interface {
	Failed(ctx context.Context, run RunInfo, err error) error
}

// ErrNotFailed is returned by Retry for a run that did not fail.
var ErrNotFailed = errors.New("workflow: the run did not fail")

// Attribute sets an attribute of the run, to find it with
// List(Query{Attributes: ...}) and workflow:list --attribute=k=v.
func Attribute(key, value string) StartOption {
	return func(o *startOptions) {
		if o.attrs == nil {
			o.attrs = map[string]string{}
		}
		o.attrs[key] = value
	}
}

// PurgeWhenCompleted deletes the run, with its history, when it
// completes. A run that fails or is cancelled is kept.
func PurgeWhenCompleted() StartOption { return func(o *startOptions) { o.purge = true } }

// SetAttribute sets an attribute of the run. It is saved when its value
// changes, so a replay costs nothing.
func (r *Run) SetAttribute(key, value string) error {
	if r.attrs == nil {
		attrs, err := r.m.store.Attributes(r.ctx, r.rec.ID)
		if err != nil {
			return fmt.Errorf("workflow: reading the attributes of run %s: %w", r.rec.ID, err)
		}
		r.attrs = attrs
	}
	if v, ok := r.attrs[key]; ok && v == value {
		return nil
	}
	if err := r.m.store.SetAttributes(r.ctx, r.rec.ID, map[string]string{key: value}); err != nil {
		return fmt.Errorf("workflow: saving an attribute of run %s: %w", r.rec.ID, err)
	}
	r.attrs[key] = value
	return nil
}

// Cancel stops a run: it will not advance again, and a step in progress
// finishes but the run stops at its next step. Failed is not called.
// It returns ErrNotFound, or ErrRunFinished for a finished run.
func Cancel(ctx context.Context, id string) error { return managerFrom(ctx).Cancel(ctx, id) }

// Retry runs a failed run again: it replays with the results of its
// steps that succeeded, and its failed steps get new tries. A
// StartOnce run takes its key again (ErrKeyTaken when another run
// holds it). It returns ErrNotFound, or ErrNotFailed.
func Retry(ctx context.Context, id string) error { return managerFrom(ctx).Retry(ctx, id) }

// List returns runs, newest first.
func List(ctx context.Context, q Query) ([]RunRecord, error) {
	return managerFrom(ctx).store.List(ctx, q)
}

// Cancel is the package function Cancel with the manager.
func (m *Manager) Cancel(ctx context.Context, id string) error {
	ok, err := m.store.Cancel(ctx, id, m.now(ctx))
	if err != nil {
		return err
	}
	rec, found, err := m.store.Run(ctx, id)
	switch {
	case err != nil:
		return err
	case !found:
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	case !ok:
		return fmt.Errorf("%w: %s is %s", ErrRunFinished, id, rec.Status)
	}
	emit(ctx, m, RunCancelled{RunID: id, Name: rec.Name})
	return nil
}

// Retry is the package function Retry with the manager.
func (m *Manager) Retry(ctx context.Context, id string) error {
	ok, err := m.store.Reopen(ctx, id, m.now(ctx))
	if err != nil {
		return err
	}
	rec, found, err := m.store.Run(ctx, id)
	switch {
	case err != nil:
		return err
	case !found:
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	case !ok:
		return fmt.Errorf("%w: %s is %s", ErrNotFailed, id, rec.Status)
	}
	return m.dispatch(ctx, Dispatch{RunID: id, Connection: rec.Connection, Queue: rec.Queue})
}

// ResumeStalled queues an advance for each unfinished run that has been
// due for longer than overdue with no advance holding it: its queued
// advance was lost (a queue that dropped it, a failed dispatch). The
// command workflow:resume-stalled runs it; the application schedules it
// every minute. It returns the runs it queued.
func (m *Manager) ResumeStalled(ctx context.Context, overdue time.Duration) (int, error) {
	runs, err := m.store.Stalled(ctx, m.now(ctx).Add(-overdue), 500)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range runs {
		if err := m.dispatch(ctx, Dispatch{RunID: r.ID, Connection: r.Connection, Queue: r.Queue}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// Prune deletes runs that finished at or before before, with their
// history, and returns how many.
func (m *Manager) Prune(ctx context.Context, before time.Time) (int, error) {
	total := 0
	for {
		n, err := m.store.Prune(ctx, before, 500)
		total += n
		if err != nil || n < 500 {
			return total, err
		}
	}
}
