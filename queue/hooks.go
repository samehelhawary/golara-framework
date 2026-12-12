package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/internal/queuekit"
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

// withPayloadEdit returns ctx whose next push runs fn on the job's payload
// before the payload hooks: the bus adds a batch id or the rest of a chain
// with it. fn runs once: pushes made later with ctx, such as those of a
// job run at once on the sync connection, are left alone.
func withPayloadEdit(ctx context.Context, fn func(*Payload)) context.Context {
	return context.WithValue(ctx, payloadEditKey{}, &payloadEdit{fn: fn})
}

// applyPayloadEdit runs the payload edit in ctx on p, once, as the next
// push would: fakes use it to see the chain or batch a dispatch carries.
func applyPayloadEdit(ctx context.Context, p *Payload) {
	if e, ok := ctx.Value(payloadEditKey{}).(*payloadEdit); ok && e.used.CompareAndSwap(false, true) {
		e.fn(p)
	}
}

// jobHooks are the hooks the bus installs through the kit.
type jobHooks = queuekit.Hooks[*Job]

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

// encodeCommand returns job's registered name and its command as a
// payload stores it: JSON, encrypted for a ShouldBeEncrypted job.
func (m *Manager) encodeCommand(job Handler) (name string, cmd json.RawMessage, err error) {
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

// decodeCommand builds the job registered as name from a command written
// by encodeCommand.
func (m *Manager) decodeCommand(name string, cmd json.RawMessage) (Handler, error) {
	return decodeWith(m, &Payload{Data: JobData{CommandName: name, Command: cmd}})
}
