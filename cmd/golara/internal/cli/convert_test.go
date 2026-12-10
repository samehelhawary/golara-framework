package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKatanaConvert(t *testing.T) {
	dir := t.TempDir()
	blade := filepath.Join(dir, "posts", "show.blade.php")
	if err := os.MkdirAll(filepath.Dir(blade), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blade, []byte("<h1>{{ $post->title }}</h1>\n{{ Str::upper($x) }}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, "katana:convert", "--dry-run", dir)
	if err != nil || !strings.Contains(out, "posts/show.blade.php:2: static access") || !strings.Contains(out, "0 written") {
		t.Fatalf("dry run: %q %v", out, err)
	}
	target := filepath.Join(dir, "posts", "show.katana.html")
	if _, err := os.Stat(target); err == nil {
		t.Fatal("dry run wrote a file")
	}
	if out, err = runCLI(t, "katana:convert", dir); err != nil || !strings.Contains(out, "1 written") {
		t.Fatalf("convert: %q %v", out, err)
	}
	got, _ := os.ReadFile(target)
	if !strings.HasPrefix(string(got), "<h1>{{ post.Title }}</h1>") {
		t.Errorf("converted: %s", got)
	}
	if out, err = runCLI(t, "katana:convert", dir); err != nil || !strings.Contains(out, "kept (use --force") {
		t.Fatalf("second run: %q %v", out, err)
	}
	if out, err = runCLI(t, "katana:convert", "--force", dir); err != nil || !strings.Contains(out, "1 written") {
		t.Fatalf("force: %q %v", out, err)
	}
	if out, err = runCLI(t, "katana:convert", t.TempDir()); err != nil || !strings.Contains(out, "no Blade templates") {
		t.Fatalf("empty: %q %v", out, err)
	}
	if _, err = runCLI(t, "katana:convert", filepath.Join(dir, "missing")); err == nil {
		t.Error("missing dir accepted")
	}
}
