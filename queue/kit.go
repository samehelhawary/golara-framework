package queue

import (
	"context"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/internal/queuekit"
)

// The bus reaches the queue's plumbing through this kit (see package
// queuekit); none of it is part of the queue's API.
func init() {
	queuekit.Install(queuekit.Kit[*Manager, Handler, *Payload, *Job, *events.Dispatcher]{
		WithPayloadEdit:  withPayloadEdit,
		ApplyPayloadEdit: applyPayloadEdit,
		SetHooks:         func(m *Manager, h jobHooks) { m.jobHooks.Store(&h) },
		HooksOwner: func(m *Manager) any {
			if h := m.jobHooks.Load(); h != nil {
				return h.Owner
			}
			return nil
		},
		EncodeCommand: (*Manager).encodeCommand,
		DecodeCommand: (*Manager).decodeCommand,
		Dispatcher:    func(ctx context.Context, m *Manager) *events.Dispatcher { return m.dispatcher(ctx) },
		AcquireUniqueLock: func(ctx context.Context, m *Manager, job Handler) (any, bool, error) {
			l, ok, err := m.acquireUniqueLock(ctx, job)
			if l == nil {
				return nil, ok, err
			}
			return l, ok, err
		},
		ReleaseUniqueLock: func(ctx context.Context, m *Manager, job Handler, lock any) error {
			l, _ := lock.(*uniqueLock)
			return m.releaseUniqueLock(ctx, job, l)
		},
		WithUniqueLock: func(ctx context.Context, lock any) context.Context {
			l, _ := lock.(*uniqueLock)
			return withUniqueLock(ctx, l)
		},
		SameJob: sameJob,
	})
}
