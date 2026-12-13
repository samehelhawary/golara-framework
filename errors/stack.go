package errors

import "runtime"

// maxStackDepth caps the frames WithStack records.
const maxStackDepth = 64

// StackError annotates an error with the call stack where WithStack was
// called. It changes nothing else: Error returns the wrapped error's
// message, Is, As and AsType see through it, and the error Handler matches
// and logs the wrapped error (its error_type attribute names the wrapped
// type). The debug page shows its frames as the error's origin.
type StackError struct {
	// Err is the annotated error.
	Err error

	pcs []uintptr
}

// WithStack returns err annotated with the call stack of its caller, so the
// debug page can show where the error was created:
//
//	if err != nil {
//		return errors.WithStack(fmt.Errorf("load order %d: %w", id, err))
//	}
//
// It returns nil for a nil err, and err unchanged when its tree already
// carries a stack (a *StackError, a *PanicError, or an error with a
// Callers() []uintptr method), so wrapping again on the way up keeps the
// deepest origin.
func WithStack(err error) error {
	if err == nil || hasStack(err) {
		return err
	}
	var buf [maxStackDepth]uintptr
	n := runtime.Callers(2, buf[:])
	pcs := make([]uintptr, n)
	copy(pcs, buf[:n])
	return &StackError{Err: err, pcs: pcs}
}

// Error returns the wrapped error's message.
func (e *StackError) Error() string {
	if e.Err == nil {
		return "<nil>"
	}
	return e.Err.Error()
}

// Unwrap returns the wrapped error.
func (e *StackError) Unwrap() error { return e.Err }

// Callers returns the program counters of the stack recorded by WithStack,
// in the format of runtime.Callers. Use runtime.CallersFrames to read them.
func (e *StackError) Callers() []uintptr { return e.pcs }

// callersError is an error that recorded a stack with runtime.Callers.
type callersError interface {
	error
	Callers() []uintptr
}

// hasStack reports whether err's tree carries a stack.
func hasStack(err error) bool {
	if pe, ok := AsType[*PanicError](err); ok && len(pe.Stack) > 0 {
		return true
	}
	if ce, ok := AsType[callersError](err); ok && len(ce.Callers()) > 0 {
		return true
	}
	return false
}

// withoutStack removes the *StackError annotations at the top of err, so
// type names describe the annotated error.
func withoutStack(err error) error {
	for {
		se, ok := err.(*StackError) //nolint:errorlint // only the outermost annotations are removed
		if !ok || se.Err == nil {
			return err
		}
		err = se.Err
	}
}
