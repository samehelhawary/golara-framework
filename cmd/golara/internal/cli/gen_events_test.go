package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenEvents(t *testing.T) {
	dir := t.TempDir()
	src := "package listeners\n\nimport \"context\"\n\ntype Ev struct{}\n\ntype SendMail struct{}\n\nfunc (SendMail) Handle(ctx context.Context, e Ev) error { return nil }\n"
	if err := os.WriteFile(filepath.Join(dir, "l.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "gen", "events", "--check", dir); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("check before generating: %v", err)
	}
	out, err := runCLI(t, "gen", "events", dir)
	if err != nil || !strings.Contains(out, "SendMail listens for Ev") || !strings.Contains(out, "(1 listeners)") {
		t.Fatalf("gen: %q %v", out, err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "zz_events.go"))
	if !strings.Contains(string(got), "events.ListenHandler[Ev](d, SendMail{})") {
		t.Errorf("generated:\n%s", got)
	}
	if out, err := runCLI(t, "gen", "events", "--check", dir); err != nil || !strings.Contains(out, "up to date") {
		t.Fatalf("check: %q %v", out, err)
	}
	empty := t.TempDir()
	if out, err := runCLI(t, "gen", "events", empty); err != nil || !strings.Contains(out, "no listeners") {
		t.Fatalf("empty: %q %v", out, err)
	}
	if _, err := runCLI(t, "gen", "events"); err == nil || !strings.Contains(err.Error(), "listeners") {
		t.Errorf("default dir: %v", err)
	}
}
