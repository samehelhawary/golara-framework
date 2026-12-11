package middleware

import (
	"context"
	"errors"
	"time"

	"github.com/samehelhawary/golara-framework/queue"
)

// Throttle is the source framework's ThrottlesExceptions: after
// maxAttempts errors within decay, the job is released until the window
// ends instead of running; each error releases it after its backoff.
type Throttle struct {
	maxAttempts int
	decay       time.Duration
	key         string
	byJob       bool
	backoff     func(err error) time.Duration
	when        func(err error) bool
	report      func(err error) bool
	deleteWhen  []func(err error) bool
	failWhen    []func(err error) bool
	prefix      string
	redis       bool   // ThrottlesExceptionsWithRedis
	connection  string // its Redis connection
}

// ThrottlesExceptions returns the middleware allowing maxAttempts errors
// per decay (the source's defaults are 10 and 10 minutes).
func ThrottlesExceptions(maxAttempts int, decay time.Duration) *Throttle {
	return &Throttle{maxAttempts: maxAttempts, decay: decay, prefix: "laravel_throttles_exceptions:"}
}

// By counts errors under key instead of per job type.
func (t *Throttle) By(key string) *Throttle {
	t.key = key
	return t
}

// ByJob counts errors per job (its uuid).
func (t *Throttle) ByJob() *Throttle {
	t.byJob = true
	return t
}

// Backoff releases the job after d when it fails.
func (t *Throttle) Backoff(d time.Duration) *Throttle {
	t.backoff = func(error) time.Duration { return d }
	return t
}

// BackoffFunc releases the job after fn(err) when it fails.
func (t *Throttle) BackoffFunc(fn func(err error) time.Duration) *Throttle {
	t.backoff = fn
	return t
}

// When throttles only the errors fn accepts; others are returned as is.
func (t *Throttle) When(fn func(err error) bool) *Throttle {
	t.when = fn
	return t
}

// DeleteWhen deletes the job instead of releasing it for errors fn
// accepts.
func (t *Throttle) DeleteWhen(fn func(err error) bool) *Throttle {
	t.deleteWhen = append(t.deleteWhen, fn)
	return t
}

// DeleteOn deletes the job for errors that are (errors.Is) target.
func (t *Throttle) DeleteOn(target error) *Throttle {
	return t.DeleteWhen(func(err error) bool { return errors.Is(err, target) })
}

// FailWhen fails the job instead of releasing it for errors fn accepts.
func (t *Throttle) FailWhen(fn func(err error) bool) *Throttle {
	t.failWhen = append(t.failWhen, fn)
	return t
}

// FailOn fails the job for errors that are (errors.Is) target.
func (t *Throttle) FailOn(target error) *Throttle {
	return t.FailWhen(func(err error) bool { return errors.Is(err, target) })
}

// Report reports the throttled errors fn accepts (all without fn).
func (t *Throttle) Report(fn ...func(err error) bool) *Throttle {
	if len(fn) > 0 {
		t.report = fn[0]
	} else {
		t.report = func(error) bool { return true }
	}
	return t
}

// WithPrefix replaces the counter key prefix.
func (t *Throttle) WithPrefix(prefix string) *Throttle {
	t.prefix = prefix
	return t
}

func (t *Throttle) counterKey(job *queue.Job) string {
	switch {
	case t.key != "":
		return t.prefix + t.key
	case t.byJob:
		return t.prefix + job.UUID()
	}
	return t.prefix + job.ResolveName()
}

func anyMatch(fns []func(error) bool, err error) bool {
	for _, fn := range fns {
		if fn(err) {
			return true
		}
	}
	return false
}

// Handle runs the job unless its errors are throttled.
func (t *Throttle) Handle(ctx context.Context, job *queue.Job, next func(ctx context.Context) error) error {
	if t.redis {
		return t.handleRedis(ctx, job, next)
	}
	rl, err := limiterFor(job)
	if err != nil {
		return err
	}
	key := t.counterKey(job)
	over, err := rl.TooManyAttempts(ctx, key, t.maxAttempts)
	if err != nil {
		return err
	}
	if over {
		in, err := rl.AvailableIn(ctx, key)
		if err != nil {
			return err
		}
		return job.Release(ctx, in+3*time.Second)
	}
	jerr := next(ctx)
	if jerr == nil {
		return rl.Clear(ctx, key)
	}
	if t.when != nil && !t.when(jerr) {
		return jerr
	}
	if t.report != nil && t.report(jerr) {
		job.Manager().Report(ctx, jerr)
	}
	if anyMatch(t.deleteWhen, jerr) {
		return job.Delete(ctx)
	}
	if anyMatch(t.failWhen, jerr) {
		return job.Fail(ctx, jerr)
	}
	if _, err := rl.Hit(ctx, key, t.decay); err != nil {
		return err
	}
	var delay time.Duration
	if t.backoff != nil {
		delay = t.backoff(jerr)
	}
	return job.Release(ctx, delay)
}
