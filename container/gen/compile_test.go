package gen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGoldenCompiles builds every golden case as a package inside the
// module, so the generated code is type-checked against the framework.
func TestGoldenCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("builds packages")
	}
	dirs, _ := filepath.Glob("testdata/*")
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			pkg := filepath.Join("internal", "zz_compile_"+filepath.Base(dir))
			os.RemoveAll(pkg) // left by a killed run
			if err := os.MkdirAll(pkg, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(pkg) })
			files, _ := filepath.Glob(filepath.Join(dir, "*"))
			for _, f := range files {
				b, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				name := filepath.Base(f)
				if name == "wire_gen.go.golden" {
					name = "wire_gen.go"
				}
				if err := os.WriteFile(filepath.Join(pkg, name), b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			out, err := exec.Command("go", "vet", "./"+filepath.ToSlash(pkg)).CombinedOutput()
			if err != nil {
				t.Fatalf("generated code does not build: %v\n%s", err, strings.TrimSpace(string(out)))
			}
		})
	}
}
