package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuthInstall(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blog")
	if out, err := runCLI(t, "new", dir, "--no-tidy"); err != nil {
		t.Fatalf("out=%q err=%v", out, err)
	}
	web := filepath.Join(dir, "routes", "web.go")
	b, err := os.ReadFile(web)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(web, append(b, []byte("\n// mine\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(dir, "routes")) // the application is found above

	out, err := runCLI(t, "auth:install")
	if err == nil || !strings.Contains(err.Error(), "name a stack") {
		t.Fatalf("no stack and no terminal: out=%q err=%v", out, err)
	}
	out, err = runCLI(t, "auth:install", "plain")
	if err == nil || !strings.Contains(out, "routes/web.go") || !strings.Contains(out, "--force") {
		t.Fatalf("a changed routes/web.go: out=%q err=%v", out, err)
	}
	out, err = runCLI(t, "auth:install", "plain", "--force")
	if err != nil {
		t.Fatalf("out=%q err=%v", out, err)
	}
	for _, want := range []string{"replaced routes/web.go", "created  routes/auth.go", "go test ./..."} {
		if !strings.Contains(out, want) {
			t.Errorf("output has no %q:\n%s", want, out)
		}
	}
	out, err = runCLI(t, "auth:install", "plain")
	if err != nil || !strings.Contains(out, "already up to date") {
		t.Errorf("second run: out=%q err=%v", out, err)
	}
}

func TestAuthInstallAPI(t *testing.T) {
	old := lookGo
	t.Cleanup(func() { lookGo = old })
	lookGo = func() (string, error) { return "", os.ErrNotExist } // no go mod tidy

	dir := filepath.Join(t.TempDir(), "shop")
	if out, err := runCLI(t, "new", dir, "--api", "--no-tidy"); err != nil {
		t.Fatalf("out=%q err=%v", out, err)
	}
	t.Chdir(dir)
	if out, err := runCLI(t, "auth:install", "katana"); err == nil || !strings.Contains(err.Error(), "api stack") {
		t.Fatalf("katana in an API app: out=%q err=%v", out, err)
	}
	out, err := runCLI(t, "auth:install") // the api stack, without asking
	if err != nil {
		t.Fatalf("out=%q err=%v", out, err)
	}
	for _, want := range []string{"(api)", "created  routes/auth.go", "replaced routes/api.go", "updated  go.mod", "updated  .env", "/api/register"} {
		if !strings.Contains(out, want) {
			t.Errorf("output has no %q:\n%s", want, out)
		}
	}
}
