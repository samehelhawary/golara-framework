package middleware

import (
	"context"
	"time"

	"github.com/samehelhawary/golara-framework/queue"
)

// Overlap is the source framework's WithoutOverlapping: a job runs only
// while it holds a lock on its key, so that two jobs with the same key
// never run at once. A job that cannot get the lock is released (after
// ReleaseAfter) unless DontRelease is set, in which case it is deleted.
type Overlap struct {
	key          string
	releaseAfter time.Duration
	release      bool
	expiresAfter time.Duration
	prefix       string
	shared       bool
}

// WithoutOverlapping returns the middleware for key ("" for one lock per
// job type).
func WithoutOverlapping(key string) *Overlap {
	return &Overlap{key: key, release: true, prefix: "laravel-queue-overlap:"}
}

// ReleaseAfter releases a job that did not get the lock after d.
func (o *Overlap) ReleaseAfter(d time.Duration) *Overlap {
	o.releaseAfter, o.release = d, true
	return o
}

// DontRelease deletes a job that did not get the lock instead of
// releasing it.
func (o *Overlap) DontRelease() *Overlap {
	o.release = false
	return o
}

// ExpireAfter bounds how long the lock is held, for jobs that may crash
// while holding it.
func (o *Overlap) ExpireAfter(d time.Duration) *Overlap {
	o.expiresAfter = d
	return o
}

// WithPrefix replaces the lock key prefix ("laravel-queue-overlap:").
func (o *Overlap) WithPrefix(prefix string) *Overlap {
	o.prefix = prefix
	return o
}

// Shared shares the lock between job types that use the same key.
func (o *Overlap) Shared() *Overlap {
	o.shared = true
	return o
}

// LockKey returns the lock key for job: the source framework's, with the
// job's registered name in place of its class.
func (o *Overlap) LockKey(job *queue.Job) string {
	if o.shared {
		return o.prefix + o.key
	}
	return o.prefix + job.CommandName() + ":" + o.key
}

// Handle runs the job while holding the lock.
func (o *Overlap) Handle(ctx context.Context, job *queue.Job, next func(ctx context.Context) error) error {
	store, err := job.Manager().Cache()
	if err != nil {
		return err
	}
	lock := store.Lock(o.LockKey(job), o.expiresAfter)
	ok, err := lock.Get(ctx)
	if err != nil {
		return err
	}
	if !ok {
		if o.release {
			return job.Release(ctx, o.releaseAfter)
		}
		return nil
	}
	defer func() {
		if _, rerr := lock.Release(context.WithoutCancel(ctx)); rerr != nil {
			job.Manager().Report(ctx, rerr)
		}
	}()
	return next(ctx)
}
