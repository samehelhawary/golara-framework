package process

import (
	"context"
	"strings"
	"testing"
)

func TestWithFactoryScopesTheDefault(t *testing.T) {
	ctx, f := FakeContext(context.Background(), FakeMap{"git *": FakeResult{Output: "scoped"}})
	r, err := Command("git", "status").Run(ctx)
	if err != nil || strings.TrimSpace(r.Output()) != "scoped" {
		t.Fatalf("scoped run = %v, %v", r, err)
	}
	if _, err := Shell("git log").Start(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(f.Recorded()); n != 2 {
		t.Errorf("recorded %d runs, want 2", n)
	}
	if FactoryFrom(context.Background()) != nil || FactoryFrom(ctx) != f {
		t.Errorf("FactoryFrom")
	}

	own := NewFactory().Fake(FakeMap{"*": FakeResult{Output: "own"}})
	r, err = own.Command("git", "status").Run(ctx)
	if err != nil || strings.TrimSpace(r.Output()) != "own" {
		t.Fatalf("own factory = %v, %v", r, err)
	}
	if n := len(f.Recorded()); n != 2 {
		t.Errorf("recorded %d runs, want 2", n)
	}
}
