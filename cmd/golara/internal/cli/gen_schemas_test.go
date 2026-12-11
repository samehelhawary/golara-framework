package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenSchemas(t *testing.T) {
	dir := t.TempDir()
	src := "package models\n\n// User is a user.\n//\n//golara:schema\ntype User struct {\n\tName string `json:\"name\" jsonschema:\"min=1\"`\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "m.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "gen", "schemas", "--check", dir); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("check before generating: %v", err)
	}
	out, err := runCLI(t, "gen", "schemas", dir)
	if err != nil || !strings.Contains(out, "(User)") {
		t.Fatalf("gen: %q %v", out, err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "zz_schemas.go"))
	if !strings.Contains(string(got), `jsonschema.P("name", jsonschema.String().Min(1).Required())`) {
		t.Errorf("generated:\n%s", got)
	}
	if out, err := runCLI(t, "gen", "schemas", "--check", dir); err != nil || !strings.Contains(out, "1 schemas in") {
		t.Fatalf("check: %q %v", out, err)
	}
	if out, err := runCLI(t, "gen", "schemas", t.TempDir()); err != nil || !strings.Contains(out, "no //golara:schema structs") {
		t.Fatalf("empty: %q %v", out, err)
	}
	if _, err := runCLI(t, "gen", "schemas", filepath.Join(dir, "missing")); err == nil {
		t.Error("a missing dir should fail")
	}
}
