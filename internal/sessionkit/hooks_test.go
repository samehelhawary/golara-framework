package sessionkit_test

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/internal/sessionkit"
	"github.com/samehelhawary/golara-framework/session"
)

func TestHooks(t *testing.T) {
	st := session.NewStore("s", session.NewMemoryHandler(120), "")
	st.Put("old", 1)
	ctx := context.Background()
	sessionkit.ApplyStart(ctx, st) // no hooks: nothing happens
	sessionkit.ApplySaved(ctx, st)
	if !st.Has("old") {
		t.Fatal("ApplyStart without hooks changed the session")
	}

	var saved *session.Store
	h := &sessionkit.Hooks{Flush: true, Seed: map[string]any{"a": "b"}, Saved: func(s *session.Store) { saved = s }}
	ctx = sessionkit.WithHooks(ctx, h)
	if sessionkit.HooksFrom(ctx) != h {
		t.Fatal("HooksFrom")
	}
	sessionkit.ApplyStart(ctx, st)
	if st.Has("old") || st.GetOr("a", nil) != "b" || !h.Started {
		t.Errorf("ApplyStart: %v started=%v", st.All(), h.Started)
	}
	sessionkit.ApplySaved(ctx, st)
	if saved != st {
		t.Errorf("ApplySaved")
	}
}
