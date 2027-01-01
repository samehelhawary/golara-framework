package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNewWithDock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	out, err := runCLI(t, "new", dir, "--dock=pgsql", "--no-tidy")
	if err != nil {
		t.Fatalf("out=%q err=%v", out, err)
	}
	for _, f := range []string{"compose.yaml", "docker/dev/Dockerfile"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			t.Error(err)
		}
	}
	env, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env), "\nDB_CONNECTION=pgsql\n") || !strings.Contains(string(env), "\nDB_HOST=pgsql\n") {
		t.Errorf(".env:\n%s", env)
	}
	if !strings.Contains(out, "golara dock up -d") || strings.Contains(out, "go run ./cmd/app migrate") {
		t.Errorf("the summary does not show the dock commands:\n%s", out)
	}
}

func TestDockInstallAndAdd(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module shop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(dir, "app")) // the application is found above
	out, err := runCLI(t, "dock:install", "--with=mysql")
	if err != nil {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if !strings.Contains(out, "wrote compose.yaml") || !strings.Contains(out, "DB_HOST") {
		t.Errorf("out = %q", out)
	}
	out, err = runCLI(t, "dock:add", "redis,mailpit")
	if err != nil {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if !strings.Contains(out, "REDIS_HOST") || !strings.Contains(out, "localhost:8025") {
		t.Errorf("out = %q", out)
	}
	compose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	for _, s := range []string{"\n  mysql:\n", "\n  redis:\n", "\n  mailpit:\n"} {
		if !strings.Contains(string(compose), s) {
			t.Errorf("compose.yaml has no %q", s)
		}
	}
}

func TestDockRuns(t *testing.T) {
	dir := t.TempDir()
	for f, s := range map[string]string{"go.mod": "module shop\n", "compose.yaml": "services:\n", ".env": "APP_PORT=8081\n"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	var calls [][]string
	running := false
	oldExec, oldTerm, oldOpen := dockExec, isTerminal, openBrowser
	t.Cleanup(func() { dockExec, isTerminal, openBrowser = oldExec, oldTerm, oldOpen })
	isTerminal = func(io.Reader) bool { return true }
	dockExec = func(_ context.Context, d string, args []string, _ io.Reader, stdout, _ io.Writer) error {
		if d != dir {
			t.Errorf("ran in %s, want %s", d, dir)
		}
		calls = append(calls, args)
		if slices.Contains(args, "ps") && running {
			_, _ = io.WriteString(stdout, "abc123\n")
		}
		if slices.Contains(args, "test") {
			return exitError{3}
		}
		return nil
	}
	var opened string
	openBrowser = func(u string) error { opened = u; return nil }

	if _, err := runCLI(t, "dock", "up", "-d"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(calls[0], []string{"compose", "up", "-d"}) {
		t.Errorf("up ran %q", calls)
	}

	calls = nil
	out, err := runCLI(t, "dock", "app", "migrate")
	if err == nil || !strings.Contains(out, "not running") || len(calls) != 1 {
		t.Errorf("app while stopped: out=%q err=%v calls=%q", out, err, calls)
	}

	running, calls = true, nil
	if _, err := runCLI(t, "dock", "app", "migrate", "--force"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"compose", "exec", "app", "go", "run", "./cmd/app", "migrate", "--force"}; len(calls) != 2 || !slices.Equal(calls[1], want) {
		t.Errorf("app migrate ran %q", calls)
	}

	// A failing command's exit code is kept and not printed again.
	out, err = runCLI(t, "dock", "test")
	var ee exitError
	if !errors.As(err, &ee) || ee.code != 3 || strings.Contains(out, "Error") {
		t.Errorf("test: out=%q err=%v", out, err)
	}

	if out, _ := runCLI(t, "dock"); !strings.Contains(out, "Usage: golara dock") {
		t.Errorf("help = %q", out)
	}
	if _, err := runCLI(t, "dock", "open"); err != nil || opened != "http://localhost:8081" {
		t.Errorf("open: %q %v", opened, err)
	}
}

func TestDockNeedsCompose(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module shop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	if out, err := runCLI(t, "dock", "up"); err == nil || !strings.Contains(out, "dock:install") {
		t.Errorf("out=%q err=%v", out, err)
	}
}

func TestDockEnvAddsIDs(t *testing.T) {
	got := dockEnv([]string{"PATH=/bin", "DOCK_UID=5"})
	if os.Getuid() < 0 {
		if len(got) != 2 {
			t.Errorf("windows: %q", got)
		}
		return
	}
	uids := 0
	for _, e := range got {
		if strings.HasPrefix(e, "DOCK_UID=") {
			uids++
		}
	}
	if uids != 1 || !slices.ContainsFunc(got, func(e string) bool { return strings.HasPrefix(e, "DOCK_GID=") }) {
		t.Errorf("env = %q", got)
	}
}

func TestDockBuildFollowsTheFrameworkVersion(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":       "module shop\n\nrequire github.com/samehelhawary/golara-framework v1.3.0\n",
		"compose.yaml": "services:\n  app:\n    build:\n      args:\n        GOLARA_VERSION: v1.2.4\n",
	}
	for f, s := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	var calls [][]string
	oldExec := dockExec
	t.Cleanup(func() { dockExec = oldExec })
	dockExec = func(_ context.Context, _ string, args []string, _ io.Reader, _, _ io.Writer) error {
		calls = append(calls, args)
		return nil
	}

	out, err := runCLI(t, "dock", "build", "app")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(calls[0], []string{"compose", "build", "app"}) {
		t.Errorf("build ran %q", calls)
	}
	if !strings.Contains(out, "GOLARA_VERSION v1.2.4 -> v1.3.0") {
		t.Errorf("out = %q", out)
	}
	if c, _ := os.ReadFile(filepath.Join(dir, "compose.yaml")); !strings.Contains(string(c), "GOLARA_VERSION: v1.3.0\n") {
		t.Errorf("compose.yaml:\n%s", c)
	}
}
