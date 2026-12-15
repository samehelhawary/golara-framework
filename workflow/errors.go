package workflow

import (
	"errors"
	"fmt"
	"time"
)

var (
	// ErrSuspended is returned by a durable call that cannot finish in
	// this advance: a sleep, a wait or a step's backoff. Handle returns
	// it like any error; the run goes on in a later advance.
	ErrSuspended = errors.New("workflow: suspended")
	// ErrNondeterministic fails a run whose Handle asks, at some
	// position, for another durable call than the one recorded there:
	// Handle is not deterministic, or its code changed under the run.
	ErrNondeterministic = errors.New("workflow: the run's history does not match its code")
	// ErrNotRegistered is returned for a workflow type or name that was
	// not registered.
	ErrNotRegistered = errors.New("workflow: not registered")
	// ErrNotFound is returned for an unknown run.
	ErrNotFound = errors.New("workflow: run not found")
	// ErrDuplicateStep fails a run that names two steps the same.
	ErrDuplicateStep = errors.New("workflow: two steps with the same name")
)

// NondeterminismError tells where the history and the code differ.
type NondeterminismError struct {
	Seq            int    // the position, from 1
	Recorded, Code string // kind and name of the recorded call, and of the code's
}

func (e *NondeterminismError) Error() string {
	return fmt.Sprintf("workflow: nondeterministic Handle: at durable call %d the run recorded %s, but Handle asked for %s", e.Seq, e.Recorded, e.Code)
}

// Is matches ErrNondeterministic.
func (e *NondeterminismError) Is(target error) bool { return target == ErrNondeterministic }

// StepError is returned by Step and Do for a step that failed for good:
// its tries are spent, or it returned Fatal. Handle may handle it, as a
// compensation, or return it, which fails the run.
type StepError struct {
	Name  string
	Tries int
	// Err is the step's last error, or its message when the error was
	// recorded by an earlier advance.
	Err error
}

func (e *StepError) Error() string {
	return fmt.Sprintf("workflow: step %q failed after %d %s: %v", e.Name, e.Tries, plural(e.Tries, "try", "tries"), e.Err)
}

func (e *StepError) Unwrap() error { return e.Err }

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

type fatalError struct{ err error }

func (e *fatalError) Error() string { return e.err.Error() }
func (e *fatalError) Unwrap() error { return e.err }

// Fatal makes a step fail for good at once, without its other tries.
func Fatal(err error) error {
	if err == nil {
		return nil
	}
	return &fatalError{err}
}

type retryError struct {
	err   error
	after time.Duration
	at    time.Time
}

func (e *retryError) Error() string { return e.err.Error() }
func (e *retryError) Unwrap() error { return e.err }

// RetryAfter fails the step's try and sets the wait before the next one,
// instead of its backoff, as for a 429 with Retry-After. The try counts.
func RetryAfter(wait time.Duration, err error) error {
	if err == nil {
		return nil
	}
	return &retryError{err: err, after: wait}
}

// RetryAt fails the step's try and retries it at t.
func RetryAt(t time.Time, err error) error {
	if err == nil {
		return nil
	}
	return &retryError{err: err, at: t}
}

// recordedError is a step error read back from the store.
type recordedError struct{ msg string }

func (e *recordedError) Error() string { return e.msg }
