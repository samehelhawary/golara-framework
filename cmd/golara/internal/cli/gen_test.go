package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := NewRootCmd(&out)
	root.SetIn(strings.NewReader("")) // no terminal: nothing is asked
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestGenRules(t *testing.T) {
	dir := t.TempDir()
	src := "package a\n\ntype F struct {\n\tA string `json:\"a\" validate:\"required\"`\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "gen", "rules", dir)
	if err != nil || !strings.Contains(out, "wrote") || !strings.Contains(out, "(1 types)") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "zz_generated_rules.go")); err != nil {
		t.Error(err)
	}
	out, err = runCLI(t, "gen", "rules", "-o", "custom_gen.go", dir)
	if err != nil || !strings.Contains(out, "custom_gen.go") {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestGenRulesNoTypesAndErrors(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o600)
	out, err := runCLI(t, "gen", "rules", dir)
	if err != nil || !strings.Contains(out, "no tagged types") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if _, err := runCLI(t, "gen", "rules", filepath.Join(dir, "missing")); err == nil {
		t.Error("missing dir: no error")
	}
	// Default directory is the working directory.
	t.Chdir(dir)
	if out, err := runCLI(t, "gen", "rules"); err != nil || !strings.Contains(out, "no tagged types in .") {
		t.Fatalf("out=%q err=%v", out, err)
	}
}
