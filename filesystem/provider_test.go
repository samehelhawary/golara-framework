package filesystem

import (
	"context"
	"io/fs"
	"testing"
)

// visDisk reads visibility with its own call, as the S3 driver does.
type visDisk struct {
	*Memory
	asked []string
}

func (d *visDisk) Visibility(_ context.Context, path string) (Visibility, error) {
	d.asked = append(d.asked, path)
	return Public, nil
}

func TestAdapterVisibilityProvider(t *testing.T) {
	ctx := context.Background()
	d := &visDisk{Memory: NewMemory()}
	a, err := NewAdapter("v", d, map[string]any{"prefix": "pre"})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := a.Visibility(ctx, "a/./b.txt"); err != nil || v != Public {
		t.Fatalf("Visibility = %s, %v", v, err)
	}
	if len(d.asked) != 1 || d.asked[0] != "pre/a/b.txt" {
		t.Fatalf("asked = %v, want the prefixed, normalized path", d.asked)
	}
	if _, err := a.Visibility(ctx, "../x"); err == nil {
		t.Fatal("a path above the root was accepted")
	}
}

func TestPermissionsHelpers(t *testing.T) {
	p := PermissionsFromConfig(map[string]any{"dir": map[string]any{"private": 0o750}})
	if p.Mode(Private, true) != 0o750 || p.Mode(Public, true) != 0o755 || p.Mode(Private, false) != 0o600 || p.Mode(Public, false) != 0o644 {
		t.Fatalf("Mode = %+v", p)
	}
	if p.Visibility(0o750|fs.ModeDir, true) != Private || p.Visibility(0o755, true) != Public ||
		p.Visibility(0o600, false) != Private || p.Visibility(0o640, false) != Public {
		t.Fatal("Visibility of modes")
	}
	if PermissionsFromConfig(nil) != DefaultPermissions() {
		t.Fatal("defaults")
	}
}
