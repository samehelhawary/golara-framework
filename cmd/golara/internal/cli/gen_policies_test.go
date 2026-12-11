package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenPolicies(t *testing.T) {
	dir := t.TempDir()
	src := "package policies\n\nimport \"context\"\n\ntype Post struct{}\n\ntype User struct{}\n\n" +
		"type PostPolicy struct{}\n\nfunc (PostPolicy) Update(ctx context.Context, u *User, p *Post) bool { return true }\n\n" +
		"type ReportPolicy struct{}\n\nfunc (ReportPolicy) Export(ctx context.Context, u *User) bool { return true }\n"
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "gen", "policies", "--check", dir); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("check before generating: %v", err)
	}
	out, err := runCLI(t, "gen", "policies", dir)
	if err != nil || !strings.Contains(out, "PostPolicy (*Post): update") || !strings.Contains(out, "ReportPolicy (no model): export") ||
		!strings.Contains(out, "(2 policies)") {
		t.Fatalf("gen: %q %v", out, err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "zz_policies.go"))
	if !strings.Contains(string(got), "gate.Policy[*Post](g, PostPolicy{})") {
		t.Errorf("generated:\n%s", got)
	}
	if out, err := runCLI(t, "gen", "policies", "--check", dir); err != nil || !strings.Contains(out, "up to date") {
		t.Fatalf("check: %q %v", out, err)
	}
	empty := t.TempDir()
	if out, err := runCLI(t, "gen", "policies", empty); err != nil || !strings.Contains(out, "no policies") {
		t.Fatalf("empty: %q %v", out, err)
	}
	if _, err := runCLI(t, "gen", "policies"); err == nil || !strings.Contains(err.Error(), "policies") {
		t.Errorf("default dir: %v", err)
	}
}
