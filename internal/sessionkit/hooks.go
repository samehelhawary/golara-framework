// Package sessionkit holds the hooks the testing package uses to take
// part in the sessions the StartSession middleware starts. It is internal
// so the session package's API has no test plumbing.
package sessionkit

import (
	"context"

	"github.com/samehelhawary/golara-framework/session"
)

// Hooks lets a test client take part in the sessions StartSession starts
// for its requests: seed or flush the session before the handler runs,
// and see the session once it is saved (the testing package's withSession
// and session assertions). A Hooks value belongs to one request.
type Hooks struct {
	// Flush empties the session before Seed is applied.
	Flush bool
	// Seed is stored in the session before the handler runs.
	Seed map[string]any
	// Started is set by StartSession once it applied Flush and Seed.
	Started bool
	// Saved, when not nil, receives the session after it is saved.
	Saved func(s *session.Store)
}

type hooksKey struct{}

// WithHooks returns a copy of ctx carrying h.
func WithHooks(ctx context.Context, h *Hooks) context.Context {
	return context.WithValue(ctx, hooksKey{}, h)
}

// HooksFrom returns the hooks ctx carries, or nil.
func HooksFrom(ctx context.Context) *Hooks {
	h, _ := ctx.Value(hooksKey{}).(*Hooks)
	return h
}

// ApplyStart applies the hooks in ctx to a session that has just started.
func ApplyStart(ctx context.Context, s *session.Store) {
	h := HooksFrom(ctx)
	if h == nil {
		return
	}
	if h.Flush {
		s.Flush()
	}
	if h.Seed != nil {
		s.PutMany(h.Seed)
	}
	h.Started = true
}

// ApplySaved reports a saved session to the hooks in ctx.
func ApplySaved(ctx context.Context, s *session.Store) {
	if h := HooksFrom(ctx); h != nil && h.Saved != nil {
		h.Saved(s)
	}
}
