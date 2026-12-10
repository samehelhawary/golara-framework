package events

import (
	"context"
	"testing"
)

type listeningEvent struct{}

func TestListening(t *testing.T) {
	if Listening[listeningEvent](nil) || (*Dispatcher)(nil).HasNamedListeners() {
		t.Fatal("a nil dispatcher listens")
	}
	d := New()
	if Listening[listeningEvent](d) || d.HasNamedListeners() {
		t.Fatal("an empty dispatcher listens")
	}
	Listen(d, func(context.Context, listeningEvent) error { return nil })
	if !Listening[listeningEvent](d) || d.HasNamedListeners() {
		t.Error("typed listener")
	}
	d = New()
	ListenName(d, "x.*", func(context.Context, string, any) error { return nil })
	if !Listening[listeningEvent](d) || !d.HasNamedListeners() {
		t.Error("wildcard listener")
	}
	d = New()
	ListenName(d, "x", func(context.Context, string, any) error { return nil })
	if !d.HasNamedListeners() {
		t.Error("named listener")
	}
	d = New()
	Fake(t, d)
	if !Listening[listeningEvent](d) || !d.HasNamedListeners() {
		t.Error("fake")
	}
	d = New()
	_ = d.Defer(context.Background(), func(context.Context) error {
		if !Listening[listeningEvent](d) || !d.HasNamedListeners() {
			t.Error("deferral")
		}
		return nil
	})
}
