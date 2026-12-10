package view

import (
	"context"
	"maps"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
)

func resetShared(t *testing.T) {
	t.Helper()
	old := shared.Load()
	shared.Store(nil)
	t.Cleanup(func() { shared.Store(old) })
}

// Source: ViewFactoryTest (share / getShared), ViewTest::testDataCanBeSetOnView (shared part)
func TestShared(t *testing.T) {
	resetShared(t)
	ctx := context.Background()
	if v, ok := SharedValue(ctx, "app"); ok || v != nil {
		t.Fatal("empty shared")
	}
	if len(AllShared(ctx)) != 0 {
		t.Fatal("AllShared on empty")
	}
	Share("app", "Golara")
	ShareMany(map[string]any{"year": 2026, "env": "local"})
	req := WithShared(ctx, "user", "taylor")
	req2 := WithShared(req, "env", "testing")
	w := katana.NewWriter(req2)
	if Shared(w, "app") != "Golara" || Shared(w, "user") != "taylor" || Shared(w, "env") != "testing" || Shared(w, "missing") != nil {
		t.Errorf("shared lookups wrong")
	}
	if v, _ := SharedValue(req, "env"); v != "local" {
		t.Errorf("parent ctx changed by WithShared: %v", v)
	}
	want := map[string]any{"app": "Golara", "year": 2026, "env": "testing", "user": "taylor"}
	if got := AllShared(req2); !maps.Equal(got, want) {
		t.Errorf("AllShared = %v", got)
	}
	if v, ok := SharedValue(nil, "app"); !ok || v != "Golara" { //nolint:staticcheck // a nil ctx is tolerated
		t.Errorf("nil ctx lookup = %v %v", v, ok)
	}
	if got := AllShared(nil); len(got) != 3 { //nolint:staticcheck // a nil ctx is tolerated
		t.Errorf("AllShared(nil) = %v", got)
	}
}
