package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
)

// This file holds what the bus needs from the queue for chains and
// batches: per-push payload edits, hooks run when a job finishes, and the
// encoding of a job's command on its own (chained jobs and callbacks).

// payloadEdit changes the payload of the next push made with its ctx.
type payloadEdit struct {
	fn   func(*Payload)
	used atomic.Bool
}

type payloadEditKey struct{}

// WithPayloadEdit returns ctx whose next push runs fn on the job's payload
// before the payload hooks: the bus adds a batch id or the rest of a chain
// with it. fn runs once: pushes made later with ctx, such as those of a
// job run at once on the sync connection, are left alone.
func WithPayloadEdit(ctx context.Context, fn func(*Payload)) context.Context {
	return context.WithValue(ctx, payloadEditKey{}, &payloadEdit{fn: fn})
}

// ApplyPayloadEdit runs the payload edit in ctx on p, once, as the next
// push would: fakes use it to see the chain or batch a dispatch carries.
func ApplyPayloadEdit(ctx context.Context, p *Payload) { applyPayloadEdit(ctx, p) }

func applyPayloadEdit(ctx context.Context, p *Payload) {
	if e, ok := ctx.Value(payloadEditKey{}).(*payloadEdit); ok && e.used.CompareAndSwap(false, true) {
		e.fn(p)
	}
}

// JobHooks are run when a job of the manager finishes; the bus installs
// them to continue chains and to count batch jobs, the source framework's
// CallQueuedHandler::ensureNextJobInChainIsDispatched,
// ensureSuccessfulBatchJobIsRecorded and failed.
type JobHooks struct {
	// Owner is the value that installed the hooks (the bus dispatcher).
	Owner any
	// Succeeded runs after a job ran without an error and was neither
	// released nor failed.
	Succeeded func(ctx context.Context, j *Job)
	// MissingModel runs when a job is deleted because a model it carries
	// is gone (DeleteWhenMissingModels).
	MissingModel func(ctx context.Context, j *Job)
	// Failed runs when a job fails for good, before its Failed method.
	Failed func(ctx context.Context, j *Job, err error)
}

// UseJobHooks installs h, replacing the hooks installed before.
func (m *Manager) UseJobHooks(h JobHooks) { m.jobHooks.Store(&h) }

// JobHooks returns the installed hooks.
func (m *Manager) JobHooks() JobHooks {
	if h := m.jobHooks.Load(); h != nil {
		return *h
	}
	return JobHooks{}
}

func (m *Manager) jobSucceeded(ctx context.Context, j *Job) {
	if h := m.jobHooks.Load(); h != nil && h.Succeeded != nil {
		h.Succeeded(ctx, j)
	}
}

func (m *Manager) jobMissingModel(ctx context.Context, j *Job) {
	if h := m.jobHooks.Load(); h != nil && h.MissingModel != nil {
		h.MissingModel(ctx, j)
	}
}

func (m *Manager) jobFailed(ctx context.Context, j *Job, err error) {
	if h := m.jobHooks.Load(); h != nil && h.Failed != nil {
		h.Failed(ctx, j, err)
	}
}

// EncodeCommand returns job's registered name and its command as a
// payload stores it: JSON, encrypted for a ShouldBeEncrypted job.
func (m *Manager) EncodeCommand(job Handler) (name string, cmd json.RawMessage, err error) {
	t, err := typeOf(nil, job)
	if err != nil {
		return "", nil, err
	}
	b, err := json.Marshal(job)
	if err != nil {
		return "", nil, fmt.Errorf("queue: failed to serialize job of type [%s]: %w", t.name, err)
	}
	if b, err = m.encryptCommand(job, b); err != nil {
		return "", nil, fmt.Errorf("queue: failed to serialize job of type [%s]: %w", t.name, err)
	}
	return t.name, b, nil
}

// DecodeCommand builds the job registered as name from a command written
// by EncodeCommand.
func (m *Manager) DecodeCommand(name string, cmd json.RawMessage) (Handler, error) {
	return decodeWith(m, &Payload{Data: JobData{CommandName: name, Command: cmd}})
}

// Emit dispatches e through m's event dispatcher; listener errors are
// reported, not returned.
func Emit[E any](ctx context.Context, m *Manager, e E) { emit(ctx, m, e) }
