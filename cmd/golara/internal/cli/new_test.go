package cli

import (
	"bytes"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cmd/golara/internal/starter"
)

func TestNewAPIAppWithAuth(t *testing.T) {
	// A stack with pages needs views.
	dir := filepath.Join(t.TempDir(), "shop")
	_, err := runCLI(t, "new", dir, "--api", "--auth=katana", "--no-tidy")
	if !errors.Is(err, starter.ErrAPIAuth) {
		t.Fatalf("err = %v, want ErrAPIAuth", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the refused application was written: %v", err)
	}

	// --api --auth is the api stack, without asking.
	out, err := runCLI(t, "new", dir, "--api", "--auth", "--no-tidy")
	if err != nil || !strings.Contains(out, "/api/register") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "routes", "auth.go")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "resources")); !os.IsNotExist(err) {
		t.Errorf("an API application has resources/: %v", err)
	}
}

func TestNewWritesTheSkeleton(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My Shop")
	out, err := runCLI(t, "new", dir, "--module=example.com/shop", "--framework=../fw", "--no-tidy")
	if err != nil {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if !strings.Contains(out, "Application ready") {
		t.Errorf("out = %q", out)
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	mod := read("go.mod")
	if !strings.HasPrefix(mod, "module example.com/shop\n") || !strings.Contains(mod, "require "+starter.FrameworkModule+" v0.0.0") ||
		!strings.Contains(mod, "replace "+starter.FrameworkModule+" => ") {
		t.Errorf("go.mod:\n%s", mod)
	}
	if env := read(".env"); !strings.Contains(env, `APP_NAME="My Shop"`) || !strings.Contains(env, "APP_KEY=base64:") {
		t.Errorf(".env:\n%s", env)
	}
	if !strings.Contains(read("bootstrap/app.go"), `"example.com/shop/routes"`) {
		t.Error("bootstrap/app.go does not import the module's routes")
	}
	// The generators ran.
	for _, f := range []string{"app/models/zz_generated_models.go", "resources/views/zz_welcome.katana.go", "database/database.sqlite"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			t.Error(err)
		}
	}
	// No template is left unrendered.
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if strings.HasSuffix(p, ".tmpl") {
			t.Errorf("unrendered template %s", p)
		}
		if b, _ := os.ReadFile(p); bytes.Contains(b, []byte("[[")) && !strings.HasSuffix(p, ".sqlite") {
			t.Errorf("%s holds a template action", p)
		}
		return nil
	})

	// A directory that is not empty needs --force.
	if _, err := runCLI(t, "new", dir, "--no-tidy"); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("err = %v, want a --force hint", err)
	}
	if out, err := runCLI(t, "new", dir, "--no-tidy", "--force", "--module=example.com/shop"); err != nil {
		t.Errorf("--force: out=%q err=%v", out, err)
	}
}

// TestNewApplicationsPass writes each kind of application against this
// checkout of the framework and runs go vet and go test in it, then runs
// make:controller and make:test in it and the generated test. It builds
// three modules, so -short skips it; GOLARA_SKIP_NEW_APPS=1 skips it too.
func TestNewApplicationsPass(t *testing.T) {
	if testing.Short() || os.Getenv("GOLARA_SKIP_NEW_APPS") != "" {
		t.Skip("builds and tests three applications")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not installed")
	}
	repo, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile(filepath.Join(repo, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		flags []string
	}{
		{"web", nil},
		{"api", []string{"--api"}},
		{"auth", []string{"--auth=plain"}},
		{"katana", []string{"--auth=katana", "--no-build"}},
		{"api-auth", []string{"--auth=api"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			dir := filepath.Join(t.TempDir(), tc.name+"-app")
			args := append([]string{"new", dir, "--framework=" + repo, "--no-tidy"}, tc.flags...)
			if out, err := runCLI(t, args...); err != nil {
				t.Fatalf("out=%q err=%v", out, err)
			}
			if err := os.WriteFile(filepath.Join(dir, "go.sum"), sum, 0o600); err != nil {
				t.Fatal(err)
			}
			goRun := func(args ...string) {
				t.Helper()
				cmd := exec.Command(goBin, args...) //nolint:gosec // the go tool on a generated module
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
				if out, err := cmd.CombinedOutput(); err != nil {
					if args[0] == "mod" {
						t.Skipf("go mod tidy (offline): %v\n%s", err, out)
					}
					t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
				}
			}
			goRun("mod", "tidy")
			goRun("vet", "./...")
			goRun("test", "-count=1", "./...")

			// The generators work in the new application, and the test
			// make:test writes passes.
			t.Chdir(dir)
			for _, c := range [][]string{{"make:controller", "PostController", "--resource"}, {"make:test", "PostTest"}} {
				if out, err := runCLI(t, c...); err != nil {
					t.Fatalf("%s: out=%q err=%v", c[0], out, err)
				}
			}
			goRun("vet", "./...")
			goRun("test", "-count=1", "./tests/...")
			if tc.name == "api" {
				serveRefusesABusyPort(t, goBin, dir)
			}
			t.Logf("%s application: %s", tc.name, time.Since(start).Round(time.Millisecond))
		})
	}
}

// serveRefusesABusyPort runs the application's serve on a port that is
// taken: it must report the error and exit, without first announcing a
// running server.
func serveRefusesABusyPort(t *testing.T, goBin, dir string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(goBin, "run", "./cmd/app", "serve", "--port="+port) //nolint:gosec // the go tool on a generated module
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Errorf("serve on a busy port succeeded:\n%s", out)
	}
	if strings.Contains(string(out), "Server running") {
		t.Errorf("serve announced a server it could not start:\n%s", out)
	}
	if !strings.Contains(string(out), port) {
		t.Errorf("serve does not report the address in use:\n%s", out)
	}
}
