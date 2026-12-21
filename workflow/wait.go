package workflow

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrTimedOut is returned by a wait whose timeout (Within) passed
	// before a resume came.
	ErrTimedOut = errors.New("workflow: the wait timed out")
	// ErrWaitClosed is returned by Resume for a wait that timed out.
	ErrWaitClosed = errors.New("workflow: the wait is closed")
	// ErrRunFinished is returned by Resume for a run that finished.
	ErrRunFinished = errors.New("workflow: the run finished")
	// ErrInvalidToken is returned by ResumeToken for a token that no
	// run made.
	ErrInvalidToken = errors.New("workflow: invalid resume token")
)

type waitOptions struct{ within time.Duration }

// WaitOption configures a wait.
type WaitOption func(*waitOptions)

// Within gives the wait a timeout: when d passes without a resume, the
// wait returns ErrTimedOut.
func Within(d time.Duration) WaitOption { return func(o *waitOptions) { o.within = d } }

// WaitFor suspends the run until Resume (or ResumeToken) delivers a
// payload for the wait name, and returns it decoded into T. A resume
// that came before the run got to the wait is kept, and returned at
// once. The run holds no worker while it waits. name must be unique
// among the run's waits.
//
//	approval, err := workflow.WaitFor[Approval](run, "manager approval", workflow.Within(7*24*time.Hour))
//	if errors.Is(err, workflow.ErrTimedOut) {
//		return run.Do("escalate", escalate)
//	}
func WaitFor[T any](run *Run, name string, opts ...WaitOption) (T, error) {
	var zero T
	raw, err := run.wait(name, opts)
	if err != nil {
		return zero, err
	}
	var out T
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &out); err != nil {
			return zero, fmt.Errorf("workflow: decoding the resume of wait %q: %w", name, err)
		}
	}
	return out, nil
}

// Wait is WaitFor for a resume whose payload does not matter.
func (r *Run) Wait(name string, opts ...WaitOption) error {
	_, err := r.wait(name, opts)
	return err
}

func (r *Run) wait(name string, opts []WaitOption) (json.RawMessage, error) {
	if name == "" {
		return nil, r.failWith(errors.New("workflow: a wait needs a name"))
	}
	if err := r.checkWaited(fmt.Sprintf("the wait %q", name)); err != nil {
		return nil, err
	}
	var o waitOptions
	for _, f := range opts {
		f(&o)
	}
	seq, rec, recorded, err := r.next(KindWait, name)
	if err != nil {
		return nil, err
	}
	now := r.now()
	if recorded {
		switch rec.Status {
		case StepCompleted:
			return rec.Result, nil
		case StepTimedOut:
			return nil, ErrTimedOut
		}
	} else {
		rec = StepRecord{Seq: seq, Name: name, Kind: KindWait, Status: StepWaiting, StartedAt: now}
		if o.within > 0 {
			rec.WakeAt = now.Add(o.within)
		}
		if err := r.save(rec); err != nil {
			return nil, err
		}
	}
	payload, ok, err := r.m.store.Resume(r.ctx, r.rec.ID, name)
	if err != nil {
		return nil, r.abortWith(fmt.Errorf("workflow: reading the resumes of run %s: %w", r.rec.ID, err))
	}
	if ok {
		rec.Status, rec.Result, rec.WakeAt, rec.FinishedAt = StepCompleted, payload, time.Time{}, now
		if err := r.save(rec); err != nil {
			return nil, err
		}
		return payload, nil
	}
	if !rec.WakeAt.IsZero() && !rec.WakeAt.After(now) {
		rec.Status, rec.FinishedAt = StepTimedOut, now
		if err := r.save(rec); err != nil {
			return nil, err
		}
		return nil, ErrTimedOut
	}
	r.mu.Lock()
	r.waiting = name
	r.mu.Unlock()
	return nil, r.suspend(StatusWaiting, rec.WakeAt)
}

// NewToken returns a token that resumes the run's wait name through
// ResumeToken or the URL of ResumeURL, for a service or a person who
// does not know the run. It is made once and recorded, so every advance
// gets the same token; give it out in a step. Anyone holding it can
// resume the wait: treat it as a secret.
func (r *Run) NewToken(name string) (string, error) {
	if name == "" {
		return "", r.failWith(errors.New("workflow: a token needs a wait name"))
	}
	seq, rec, recorded, err := r.next(KindToken, name)
	if err != nil {
		return "", err
	}
	if recorded {
		var tok string
		if err := json.Unmarshal(rec.Result, &tok); err == nil {
			return tok, nil
		}
	}
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return "", fmt.Errorf("workflow: making a token: %w", err)
	}
	tok := r.rec.ID + "." + base64.RawURLEncoding.EncodeToString(secret)
	b, _ := json.Marshal(tok)
	now := r.now()
	if err := r.save(StepRecord{Seq: seq, Name: name, Kind: KindToken, Status: StepCompleted, Result: b, StartedAt: now, FinishedAt: now}); err != nil {
		return "", err
	}
	return tok, nil
}

// Resume delivers payload, encoded as JSON, to the wait name of the run
// with id, and wakes the run if it is waiting there. A resume that comes
// before the run gets to the wait is kept for it. Only the first resume
// of a wait counts: later ones return nil and change nothing, so a
// webhook can be delivered twice. It returns ErrNotFound, ErrRunFinished
// or ErrWaitClosed (the wait timed out).
func Resume(ctx context.Context, id, name string, payload any) error {
	return managerFrom(ctx).Resume(ctx, id, name, payload)
}

// ResumeToken resumes the wait a token of NewToken was made for.
func ResumeToken(ctx context.Context, token string, payload any) error {
	return managerFrom(ctx).ResumeToken(ctx, token, payload)
}

// Resume is the package function Resume with the manager.
func (m *Manager) Resume(ctx context.Context, id, name string, payload any) error {
	rec, ok, err := m.store.Run(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	steps, err := m.store.Steps(ctx, id)
	if err != nil {
		return err
	}
	return m.resume(ctx, rec, steps, name, payload)
}

func (m *Manager) resume(ctx context.Context, rec RunRecord, steps []StepRecord, name string, payload any) error {
	if Finished(rec.Status) {
		return fmt.Errorf("%w: %s", ErrRunFinished, rec.ID)
	}
	for _, s := range steps {
		if s.Kind == KindWait && s.Name == name && s.Status == StepTimedOut {
			return fmt.Errorf("%w: %q of run %s timed out", ErrWaitClosed, name, rec.ID)
		}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("workflow: encoding the resume of %q: %w", name, err)
	}
	added, err := m.store.AddResume(ctx, rec.ID, name, b, m.now(ctx))
	if err != nil || !added {
		return err
	}
	// Wake the run if it waits. A run that is advancing checks again
	// for resumes when it suspends on a wait; one that has not got to
	// the wait finds the resume there.
	//
	// The status is read again, now that the resume is saved: rec was
	// read before, and the run may have suspended in between, after
	// its check found nothing. Either this read sees it waiting, or the
	// run suspends after the resume was saved and its check finds it.
	now, ok, err := m.store.Run(ctx, rec.ID)
	if err != nil || !ok {
		return err
	}
	if now.Status == StatusWaiting {
		return m.dispatch(ctx, Dispatch{RunID: rec.ID, Connection: rec.Connection, Queue: rec.Queue})
	}
	return nil
}

// ResumeToken is the package function ResumeToken with the manager.
func (m *Manager) ResumeToken(ctx context.Context, token string, payload any) error {
	id, _, ok := strings.Cut(token, ".")
	if !ok || id == "" {
		return ErrInvalidToken
	}
	rec, found, err := m.store.Run(ctx, id)
	if err != nil {
		return err
	}
	if !found {
		return ErrInvalidToken
	}
	steps, err := m.store.Steps(ctx, id)
	if err != nil {
		return err
	}
	for _, s := range steps {
		if s.Kind != KindToken {
			continue
		}
		var tok string
		if json.Unmarshal(s.Result, &tok) == nil && subtle.ConstantTimeCompare([]byte(tok), []byte(token)) == 1 {
			return m.resume(ctx, rec, steps, s.Name, payload)
		}
	}
	return ErrInvalidToken
}
