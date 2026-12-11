package testing

import (
	"context"
	stderrors "errors"
	"fmt"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/errors"
)

// exceptionState is the WithoutExceptionHandling state of an App. It is
// kept beside the App so the client installs its hook once.
type exceptionState struct {
	mu        sync.Mutex
	installed bool
	enabled   bool
	except    []func(error) bool
}

var exceptionStates sync.Map // *App → *exceptionState

func (a *App) exceptions() *exceptionState {
	v, _ := exceptionStates.LoadOrStore(a, &exceptionState{})
	return v.(*exceptionState)
}

// WithoutExceptionHandling makes errors that requests end with fail the
// test, with their causal chain (and stack, for panics), instead of only
// turning into error responses: the source framework's
// withoutExceptionHandling, whose exceptions are rethrown into the test.
// The response is still rendered and returned, so assertions on it run.
// Errors matching an except matcher (see errors.Matches) are handled as
// usual.
func (a *App) WithoutExceptionHandling(except ...func(error) bool) *App {
	st := a.exceptions()
	st.mu.Lock()
	st.enabled, st.except = true, except
	install := !st.installed
	st.installed = true
	st.mu.Unlock()
	if install {
		a.t.Cleanup(func() { exceptionStates.Delete(a) })
		a.WithContext(func(ctx context.Context) context.Context {
			return errors.WithRenderHook(ctx, a.unhandled)
		})
	}
	return a
}

// WithExceptionHandling undoes WithoutExceptionHandling.
func (a *App) WithExceptionHandling() *App {
	st := a.exceptions()
	st.mu.Lock()
	st.enabled = false
	st.mu.Unlock()
	return a
}

func (a *App) unhandled(err error) {
	st := a.exceptions()
	st.mu.Lock()
	enabled, except := st.enabled, st.except
	st.mu.Unlock()
	if !enabled {
		return
	}
	for _, m := range except {
		if m(err) {
			return
		}
	}
	a.t.Errorf("testing: the request failed with an unhandled error: %s", describeError(err))
}

// describeError formats err with its causal chain and, for a panic, the
// stack it was recovered with.
func describeError(err error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%v (%T)", err, err)
	for cause := stderrors.Unwrap(err); cause != nil; cause = stderrors.Unwrap(cause) {
		fmt.Fprintf(&b, "\n  caused by: %v (%T)", cause, cause)
	}
	if pe, ok := errors.AsType[*errors.PanicError](err); ok && len(pe.Stack) > 0 {
		b.WriteString("\n\n")
		b.Write(pe.Stack)
	}
	return b.String()
}
