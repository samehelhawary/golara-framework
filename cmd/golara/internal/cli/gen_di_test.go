package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenDI(t *testing.T) {
	dir := t.TempDir()
	src := "package svc\n\ntype Clock struct{}\n\n//golara:singleton\nfunc NewClock() *Clock { return &Clock{} }\n"
	if err := os.WriteFile(filepath.Join(dir, "s.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "gen", "di", "--check", dir); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("check before generating: %v", err)
	}
	out, err := runCLI(t, "gen", "di", dir)
	if err != nil || !strings.Contains(out, "singleton NewClock → *Clock") || !strings.Contains(out, "(1 injectors)") {
		t.Fatalf("gen: %q %v", out, err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "wire_gen.go"))
	if !strings.Contains(string(got), "container.Singleton[*Clock](c, diNewClock)") {
		t.Errorf("generated:\n%s", got)
	}
	if out, err := runCLI(t, "gen", "di", "--check", dir); err != nil || !strings.Contains(out, "up to date") {
		t.Fatalf("check: %q %v", out, err)
	}
	if out, err := runCLI(t, "gen", "di", "-o", "di_gen.go", dir); err != nil || !strings.Contains(out, "di_gen.go") {
		t.Fatalf("output flag: %q %v", out, err)
	}

	h := t.TempDir()
	hsrc := "package h\n\nimport \"github.com/samehelhawary/golara-framework/http\"\n\ntype P struct{}\n\n//golara:inject\nfunc (P) Show(c *http.Ctx) error { return nil }\n"
	if err := os.WriteFile(filepath.Join(h, "h.go"), []byte(hsrc), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runCLI(t, "gen", "di", h); err != nil || !strings.Contains(out, "handler P.ShowHandler") {
		t.Fatalf("handler: %q %v", out, err)
	}

	empty := t.TempDir()
	if out, err := runCLI(t, "gen", "di", empty); err != nil || !strings.Contains(out, "nothing to inject") {
		t.Fatalf("empty: %q %v", out, err)
	}
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "b.go"), []byte("package b\n\n//golara:inject\nfunc NewX() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "gen", "di", bad); err == nil || !strings.Contains(err.Error(), "must return") {
		t.Errorf("bad: %v", err)
	}
}
