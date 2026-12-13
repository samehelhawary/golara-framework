package http

import (
	"fmt"
	"runtime"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http/internal/debugpage"
)

// maxReturnedDepth caps the frames recorded where an error was returned.
const maxReturnedDepth = 64

// returnedAtKey is the Ctx key (Set, Get) of the *returnedAt of the
// request's error.
type returnedAtKey struct{}

// returnedAt records where an error was returned to the framework, for the
// debug page.
type returnedAt struct {
	err error
	// handler is the code pointer of the handler that returned err, 0 when
	// unknown.
	handler uintptr
	pcs     []uintptr
	// rendered is set when the stack was captured by RenderError, after
	// the code that returned the error had finished.
	rendered bool
}

// recordReturn records that the handler whose code pointer is handler
// returned err to its caller. The router calls it (through httpkit) from
// the wrapper around a route's handler, only when it captures error stacks
// (debug mode). The stack starts at the wrapper's caller.
func recordReturn(c *Ctx, err error, handler uintptr) {
	// Skip runtime.Callers, captureReturn, recordReturn and the router's
	// wrapper.
	captureReturn(c, err, handler, 4, false)
}

// captureReturn stores the current stack as the place err was returned.
// skip is runtime.Callers' argument: 0 is runtime.Callers, 1 captureReturn,
// 2 its caller.
func captureReturn(c *Ctx, err error, handler uintptr, skip int, rendered bool) {
	var buf [maxReturnedDepth]uintptr
	n := runtime.Callers(skip, buf[:])
	pcs := make([]uintptr, n)
	copy(pcs, buf[:n])
	c.Set(returnedAtKey{}, &returnedAt{err: err, handler: handler, pcs: pcs, rendered: rendered})
}

// returnedAtFor returns the record of where err (or an error it wraps)
// was returned to the framework, or nil.
func returnedAtFor(c *Ctx, err error) *returnedAt {
	v, _ := c.Get(returnedAtKey{})
	ra, _ := v.(*returnedAt)
	if ra == nil || !errors.Is(err, ra.err) {
		return nil
	}
	return ra
}

// ownStack reports whether err's tree carries a stack of its own: a
// recovered panic's, or one recorded with runtime.Callers (errors.WithStack).
func ownStack(err error) bool {
	if pe, ok := errors.AsType[*errors.PanicError](err); ok && len(pe.Stack) > 0 {
		return true
	}
	ce, ok := errors.AsType[callersError](err)
	return ok && len(ce.Callers()) > 0
}

// returnedFrames returns the frames of ra, the handler first.
func returnedFrames(ra *returnedAt) []debugpage.Frame {
	frames := debugpage.CallerFrames(ra.pcs)
	if f, ok := debugpage.FuncFrame(ra.handler); ok {
		f.Handler = true
		frames = append([]debugpage.Frame{f}, frames...)
	}
	return frames
}

// withoutStack removes the *errors.StackError annotations at the top of
// err, so type names describe the annotated error.
func withoutStack(err error) error {
	for {
		se, ok := err.(*errors.StackError) //nolint:errorlint // only the outermost annotations are removed
		if !ok || se.Err == nil {
			return err
		}
		err = se.Err
	}
}

// errorType returns the type name of err, ignoring errors.WithStack.
func errorType(err error) string { return fmt.Sprintf("%T", withoutStack(err)) }
