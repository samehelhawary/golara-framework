package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const modelSrc = "package a\n\nimport \"github.com/samehelhawary/golara-framework/database/strata\"\n\n//golara:model\ntype User struct {\n\tstrata.IDModel\n\tName string\n}\n"

func TestGenModels(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(modelSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "gen", "models", dir)
	if err != nil || !strings.Contains(out, "wrote") || !strings.Contains(out, "(1 models)") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	src, err := os.ReadFile(filepath.Join(dir, "zz_generated_models.go"))
	if err != nil || !strings.Contains(string(src), `Table:        "users"`) {
		t.Fatalf("generated = %s, %v", src, err)
	}
	out, err = runCLI(t, "gen", "models", "-o", "models_gen.go", dir)
	if err != nil || !strings.Contains(out, "models_gen.go") {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestGenModelsNoModelsAndErrors(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o600)
	out, err := runCLI(t, "gen", "models", dir)
	if err != nil || !strings.Contains(out, "no models") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if _, err := runCLI(t, "gen", "models", filepath.Join(dir, "missing")); err == nil {
		t.Error("missing dir: no error")
	}
	t.Chdir(dir)
	if out, err := runCLI(t, "gen", "models"); err != nil || !strings.Contains(out, "no models in .") {
		t.Fatalf("out=%q err=%v", out, err)
	}
}
