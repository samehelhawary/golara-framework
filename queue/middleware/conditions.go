package middleware

import (
	"context"
	"errors"
	"time"

	"github.com/samehelhawary/golara-framework/queue"
)

// Skip is the source framework's Skip: a skipped job is deleted without
// running.
type Skip struct{ skip bool }

// SkipWhen skips the job when cond is true.
func SkipWhen(cond bool) Skip { return Skip{skip: cond} }

// SkipUnless skips the job unless cond is true.
func SkipUnless(cond bool) Skip { return Skip{skip: !cond} }

// SkipWhenFunc skips the job when fn returns true; fn runs when the
// middleware is built, as the source's closure.
func SkipWhenFunc(fn func() bool) Skip { return Skip{skip: fn()} }

// Handle runs the job unless it is skipped.
func (s Skip) Handle(ctx context.Context, _ *queue.Job, next func(ctx context.Context) error) error {
	if s.skip {
		return nil
	}
	return next(ctx)
}

// Release is the source framework's Release: a released job goes back on
// the queue, available after its delay, without running.
type Release struct {
	release bool
	after   time.Duration
}

// ReleaseWhen releases the job when cond is true.
func ReleaseWhen(cond bool, after time.Duration) Release { return Release{release: cond, after: after} }

// ReleaseUnless releases the job unless cond is true.
func ReleaseUnless(cond bool, after time.Duration) Release {
	return Release{release: !cond, after: after}
}

// Handle runs the job unless it is released.
func (r Release) Handle(ctx context.Context, job *queue.Job, next func(ctx context.Context) error) error {
	if r.release {
		return job.Release(ctx, r.after)
	}
	return next(ctx)
}

// FailOn is the source framework's FailOnException: a job whose error
// matches is failed at once instead of retried.
type FailOn struct {
	match func(err error, job *queue.Job) bool
}

// FailOnException fails the job when fn reports true for its error.
func FailOnException(fn func(err error, job *queue.Job) bool) FailOn { return FailOn{match: fn} }

// FailOnErrors fails the job when its error is (errors.Is) one of
// targets, the source framework's list of exception classes.
func FailOnErrors(targets ...error) FailOn {
	return FailOn{match: func(err error, _ *queue.Job) bool {
		for _, t := range targets {
			if errors.Is(err, t) {
				return true
			}
		}
		return false
	}}
}

// Handle runs the job and fails it for a matching error.
func (f FailOn) Handle(ctx context.Context, job *queue.Job, next func(ctx context.Context) error) error {
	err := next(ctx)
	if err != nil && f.match(err, job) {
		if ferr := job.Fail(ctx, err); ferr != nil {
			job.Manager().Report(ctx, ferr)
		}
	}
	return err
}
