package http

import (
	"context"

	"github.com/samehelhawary/golara-framework/view"
)

// ViewObserver is told about each view a request renders: its name and
// its data. For a generated view function passed to RenderView the name
// is that of the registered view taking the same data type, or empty when
// none or several do. The
// testing package uses it for view assertions such as AssertViewIs.
type ViewObserver func(name string, data any)

type viewObserverKey struct{}

// WithViewObserver returns a copy of ctx whose requests report the views
// they render to fn.
func WithViewObserver(ctx context.Context, fn ViewObserver) context.Context {
	return context.WithValue(ctx, viewObserverKey{}, fn)
}

func observeView(c *Ctx, name string, data any) {
	if fn, ok := c.Context().Value(viewObserverKey{}).(ViewObserver); ok && fn != nil {
		fn(name, data)
	}
}

// observeTypedView reports a view rendered through its generated function,
// naming it from the registry only when an observer is listening.
func observeTypedView[D any](c *Ctx, data D) {
	if fn, ok := c.Context().Value(viewObserverKey{}).(ViewObserver); ok && fn != nil {
		fn(view.NameFor[D](), data)
	}
}
