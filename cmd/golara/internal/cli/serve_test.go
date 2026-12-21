package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func waitFor(t *testing.T, out *syncBuffer, want string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(out.String(), want) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no %q in output:\n%s", want, out.String())
}

const serveMain = `package main

import (
	"fmt"
	"os"
	"time"
)

func main() {
	env, _ := os.ReadFile(".env")
	fmt.Println("running %s", os.Args[1:], string(env))
	time.Sleep(time.Hour)
}
`

// replaceFile writes a file in one step, so that the watcher never sees
// it half written.
func replaceFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile("replace.tmp", []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	// On Windows the rename fails while the go command reads the file.
	var err error
	for range 100 {
		if err = os.Rename("replace.tmp", name); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(err)
}

func writeMain(t *testing.T, version string) {
	t.Helper()
	src := strings.Replace(serveMain, "%s", version, 1)
	// A distinct size, so the change is seen even within the file
	// system's time resolution.
	src += strings.Repeat("\n", len(version))
	replaceFile(t, "main.go", src)
}

// serve --watch builds and runs the application, restarts it when a Go
// file changes, keeps it running when a build fails, and regenerates
// the views first.
func TestServeWatch(t *testing.T) {
	if testing.Short() {
		t.Skip("builds programs")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("go.mod", []byte("module app\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeMain(t, "v1")
	if err := os.MkdirAll(filepath.Join("resources", "views"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("resources", "views", "home.katana.html"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, serveConfig{pkg: ".", root: ".", views: "resources/views", watch: true,
			interval: 50 * time.Millisecond, args: []string{"--port", "1"}, out: out})
	}()
	waitFor(t, out, "running v1 [--port 1]")
	if _, err := os.Stat(filepath.Join("resources", "views", "zz_home.katana.go")); err != nil {
		t.Errorf("views not generated: %v", err)
	}
	writeMain(t, "v2")
	waitFor(t, out, "running v2")
	replaceFile(t, "main.go", "package main\nfunc main() { undefined() }\n")
	waitFor(t, out, "undefined: undefined") // saved again while the build is still ending
	writeMain(t, "v3!")
	waitFor(t, out, "running v3!")
	if n := strings.Count(out.String(), "restarting"); n != 2 {
		t.Errorf("%d restarts:\n%s", n, out.String())
	}

	// A new or changed .env restarts the application without a build: it
	// does so while the source does not compile, and the broken source is
	// still reported when it changes.
	replaceFile(t, ".env", "DB_HOST=pgsql")
	waitFor(t, out, "running v3! [--port 1] DB_HOST=pgsql")
	replaceFile(t, "main.go", "package main\nfunc main() { broken() }\n")
	waitFor(t, out, "undefined: broken")
	replaceFile(t, ".env", "DB_HOST=mysql8")
	waitFor(t, out, "running v3! [--port 1] DB_HOST=mysql8")
	if n := strings.Count(out.String(), ".env changed, restarting"); n != 2 {
		t.Errorf("%d restarts for .env:\n%s", n, out.String())
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Without --watch, serve returns when the application exits; a build
// error fails it.
func TestServeOnce(t *testing.T) {
	if testing.Short() {
		t.Skip("builds programs")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("go.mod", []byte("module app\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("main.go", []byte("package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"once\") }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := &syncBuffer{}
	if err := serve(context.Background(), serveConfig{pkg: ".", root: ".", views: "missing", out: out}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "once") {
		t.Errorf("output: %s", out.String())
	}
	if err := os.WriteFile("main.go", []byte("package main\nfunc main() { x }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := serve(context.Background(), serveConfig{pkg: ".", root: ".", views: "missing", out: out}); err == nil {
		t.Error("a build error did not fail serve")
	}
	// Bad templates are reported as a failed build.
	if err := os.MkdirAll("views", 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("views", "bad.katana.html"), []byte("@if(x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := serve(context.Background(), serveConfig{pkg: ".", root: ".", views: "views", out: out}); err == nil || !strings.Contains(out.String(), "views:") {
		t.Errorf("err = %v, out = %s", err, out.String())
	}
}

// The snapshot has the environment files of the project's root only, and
// not the example, which no application reads.
func TestSnapshotEnvFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".env", ".env.staging", ".env.example", ".environment", "sub/.env", "main.go"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := snapshot(dir)
	for _, name := range []string{".env", ".env.staging", "main.go"} {
		if _, ok := s[filepath.Join(dir, name)]; !ok {
			t.Errorf("%s is not watched", name)
		}
	}
	if len(s) != 3 {
		t.Errorf("snapshot = %v", s)
	}
	if got := withoutEnv(s); len(got) != 1 {
		t.Errorf("without env = %v", got)
	}
}

func TestServeCommandArgs(t *testing.T) {
	if _, err := runCLI(t, "serve", "a", "b"); err == nil {
		t.Error("two packages accepted")
	}
}

// A golara older than the framework the application requires leaves its
// views alone: they may need the newer compiler, and a running golara dock
// of an older checkout would otherwise rewrite them when the files switch.
func TestGenViewsSkipsAnOlderGolara(t *testing.T) {
	dir := t.TempDir()
	views := filepath.Join(dir, "resources", "views")
	if err := os.MkdirAll(views, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(views, "home.katana.html"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	gomod := "module app\n\ngo 1.27\n\nrequire github.com/samehelhawary/golara-framework v1.7.30\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := serveConfig{root: dir, views: views, lines: true}
	generated := func() bool {
		entries, _ := os.ReadDir(views)
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".go") {
				return true
			}
		}
		return false
	}

	setBuild(t, "v1.7.29", "", "", nil)
	err := genViews(cfg)
	if err == nil || !strings.Contains(err.Error(), "this golara is v1.7.29") || !strings.Contains(err.Error(), "v1.7.30") {
		t.Fatalf("older golara: %v", err)
	}
	if generated() {
		t.Fatal("an older golara wrote the views")
	}

	for _, v := range []string{"v1.7.30", "v1.8.0", "(devel)", "v1.7.31-0.20261221120000-abcdef123456"} {
		setBuild(t, v, "", "", nil)
		if err := genViews(cfg); err != nil {
			t.Errorf("golara %s: %v", v, err)
		}
	}
	if !generated() {
		t.Error("the views were not generated")
	}
}
