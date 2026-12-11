package http

import "context"

// ViewObserver is told about each view a request renders: its name (empty
// for a generated view function passed to RenderView) and its data. The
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
