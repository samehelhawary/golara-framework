package session_test

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/session"
)

func TestHooks(t *testing.T) {
	st := session.NewStore("s", session.NewMemoryHandler(120), "")
	st.Put("old", 1)
	ctx := context.Background()
	session.ApplyStart(ctx, st) // no hooks: nothing happens
	session.ApplySaved(ctx, st)
	if !st.Has("old") {
		t.Fatal("ApplyStart without hooks changed the session")
	}

	var saved *session.Store
	h := &session.Hooks{Flush: true, Seed: map[string]any{"a": "b"}, Saved: func(s *session.Store) { saved = s }}
	ctx = session.WithHooks(ctx, h)
	if session.HooksFrom(ctx) != h {
		t.Fatal("HooksFrom")
	}
	session.ApplyStart(ctx, st)
	if st.Has("old") || st.GetOr("a", nil) != "b" || !h.Started {
		t.Errorf("ApplyStart: %v started=%v", st.All(), h.Started)
	}
	session.ApplySaved(ctx, st)
	if saved != st {
		t.Errorf("ApplySaved")
	}
}
