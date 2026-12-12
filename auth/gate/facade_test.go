package gate_test

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/auth/gate"
)

// The default gate is process-wide: these tests do not run in parallel.
func TestFacade(t *testing.T) {
	prev := gate.Default()
	t.Cleanup(func() { gate.SetDefault(prev) })

	gate.SetDefault(nil)
	if gate.Default() == nil || gate.Default() == prev {
		t.Fatal("Use(nil) did not install a fresh gate")
	}
	g := basicGate(false)
	gate.SetDefault(g)
	gate.Define("allow", allow)
	gate.Define("deny", deny)
	if gate.From(context.TODO()) != g || !gate.Allows(ctx, "allow") || !gate.Denies(ctx, "deny") {
		t.Fatal("default gate")
	}
	if !gate.Check(ctx, []string{"allow"}) || !gate.Any(ctx, []string{"deny", "allow"}) || !gate.None(ctx, []string{"deny"}) {
		t.Fatal("Check/Any/None")
	}
	if r, err := gate.Inspect(ctx, "allow"); err != nil || !r.Allowed() {
		t.Fatal("Inspect")
	}
	if gate.Authorize(ctx, "allow") != nil || gate.Authorize(ctx, "deny") == nil {
		t.Fatal("Authorize")
	}

	other := basicGate(false)
	c := gate.WithGate(ctx, other)
	if gate.From(c) != other || gate.Allows(c, "allow") {
		t.Fatal("context gate")
	}
}
