package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, src string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestGenViews(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "home.katana.html"), "<h1>{{ \"hi\" }}</h1>\n")
	writeFile(t, filepath.Join(dir, "posts", "show.katana.html"), "@props(title string)\n{{ title }}\n")
	out, err := runCLI(t, "gen", "views", dir)
	if err != nil || !strings.Contains(out, "compiled 2 views") || !strings.Contains(out, "2 written") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	src, err := os.ReadFile(filepath.Join(dir, "zz_posts_show.katana.go"))
	if err != nil || !strings.Contains(string(src), "func PostsShow(w *katana.Writer, d PostsShowData) error") {
		t.Fatalf("generated = %s, %v", src, err)
	}
	if out, err := runCLI(t, "gen", "views", "--check", dir); err != nil || !strings.Contains(out, "up to date") {
		t.Fatalf("check: out=%q err=%v", out, err)
	}
	// A removed template's file goes; --check notices first.
	if err := os.Remove(filepath.Join(dir, "home.katana.html")); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLI(t, "gen", "views", "--check", dir); err == nil || !strings.Contains(err.Error(), "zz_home.katana.go") {
		t.Fatalf("stale check: %v", err)
	}
	out, err = runCLI(t, "gen", "views", "--pkg", "pages", "--lines", dir)
	if err != nil || !strings.Contains(out, "removed zz_home.katana.go") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	src, _ = os.ReadFile(filepath.Join(dir, "zz_posts_show.katana.go"))
	if !strings.Contains(string(src), "package pages") || !strings.Contains(string(src), "/*line posts/show.katana.html:2:1*/") {
		t.Errorf("pkg/lines not applied:\n%s", src)
	}
}

func TestGenViewsEmptyAndErrors(t *testing.T) {
	dir := t.TempDir()
	if out, err := runCLI(t, "gen", "views", dir); err != nil || !strings.Contains(out, "no templates") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	writeFile(t, filepath.Join(dir, "bad.katana.html"), "@if(x\n")
	if _, err := runCLI(t, "gen", "views", dir); err == nil || !strings.Contains(err.Error(), "bad.katana.html:1:4") {
		t.Fatalf("template error: %v", err)
	}
	t.Chdir(dir)
	if _, err := runCLI(t, "gen", "views"); err == nil || !strings.Contains(err.Error(), "resources") {
		t.Fatalf("default dir: %v", err)
	}
}
