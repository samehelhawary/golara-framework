// Package queuekit gives the bus access to queue plumbing that package
// queue does not export: per-push payload edits, the hooks run when a job
// finishes, the encoding of a job's command on its own, the lock of a
// unique job and the manager's event dispatcher. Applications never need
// it; they dispatch jobs through the bus.
//
// Package queue installs its Kit when it is initialised. The bus loads it
// once, with queue's types:
//
//	var kit = queuekit.Load[*queue.Manager, queue.Handler, *queue.Payload, *queue.Job, *events.Dispatcher]()
package queuekit

import (
	"context"
	"encoding/json"
	"fmt"
)

// Hooks are run when a job of a manager finishes; the bus installs them
// to continue chains and to count batch jobs, the source framework's
// CallQueuedHandler::ensureNextJobInChainIsDispatched,
// ensureSuccessfulBatchJobIsRecorded and failed. J is the job type.
type Hooks[J any] struct {
	// Owner is the value that installed the hooks (the bus dispatcher).
	Owner any
	// Succeeded runs after a job ran without an error and was neither
	// released nor failed.
	Succeeded func(ctx context.Context, j J)
	// MissingModel runs when a job is deleted because a model it carries
	// is gone (DeleteWhenMissingModels).
	MissingModel func(ctx context.Context, j J)
	// Failed runs when a job fails for good, before its Failed method.
	Failed func(ctx context.Context, j J, err error)
}

// Kit is the plumbing of package queue, for a manager type M, a handler
// type H, a payload type P, a job type J and an event dispatcher type D.
// A unique job's lock is passed as an opaque value.
type Kit[M, H, P, J, D any] struct {
	// WithPayloadEdit returns ctx whose next push runs fn on the job's
	// payload before the payload hooks. fn runs once.
	WithPayloadEdit func(ctx context.Context, fn func(P)) context.Context
	// ApplyPayloadEdit runs the payload edit in ctx on p, once, as the
	// next push would.
	ApplyPayloadEdit func(ctx context.Context, p P)
	// SetHooks installs h, replacing the hooks installed before.
	SetHooks func(m M, h Hooks[J])
	// HooksOwner returns the Owner of the installed hooks, or nil.
	HooksOwner func(m M) any
	// EncodeCommand returns job's registered name and its command as a
	// payload stores it: JSON, encrypted for a ShouldBeEncrypted job.
	EncodeCommand func(m M, job H) (name string, cmd json.RawMessage, err error)
	// DecodeCommand builds the job registered as name from a command
	// written by EncodeCommand.
	DecodeCommand func(m M, name string, cmd json.RawMessage) (H, error)
	// Dispatcher returns m's event dispatcher, else the one in ctx.
	Dispatcher func(ctx context.Context, m M) D
	// AcquireUniqueLock takes the lock of a ShouldBeUnique job before it
	// is dispatched. lock is nil for a job that is not unique; acquired
	// is false when another holds the lock.
	AcquireUniqueLock func(ctx context.Context, m M, job H) (lock any, acquired bool, err error)
	// ReleaseUniqueLock releases a lock from AcquireUniqueLock.
	ReleaseUniqueLock func(ctx context.Context, m M, job H, lock any) error
	// WithUniqueLock returns ctx carrying lock to the payload of the
	// next job pushed with it.
	WithUniqueLock func(ctx context.Context, lock any) context.Context
	// SameJob reports whether a and b are jobs of the same type that
	// encode to the same JSON.
	SameJob func(a, b H) bool
}

var installed any

// Install stores the kit of package queue. Package queue calls it from an
// init function.
func Install[M, H, P, J, D any](k Kit[M, H, P, J, D]) { installed = k }

// Load returns the kit package queue installed. It panics when the type
// arguments are not queue's.
func Load[M, H, P, J, D any]() Kit[M, H, P, J, D] {
	k, ok := installed.(Kit[M, H, P, J, D])
	if !ok {
		panic(fmt.Sprintf("queuekit: Load[%T]: package queue installed %T", Kit[M, H, P, J, D]{}, installed))
	}
	return k
}
