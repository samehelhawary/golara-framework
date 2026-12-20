package vite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// age sets a file's modification time back, so that a file written right
// after it is newer on every file system.
func (e *env) age(t *testing.T, rel string) {
	t.Helper()
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(filepath.Join(e.public, filepath.FromSlash(rel)), old, old); err != nil {
		t.Fatal(err)
	}
}

func cssManifest(file string) o {
	return o{{"resources/css/app.css", ch("resources/css/app.css", file)}}
}

// "npm run build" while the application runs: the tags name the new
// files, because the old ones are deleted.
func TestANewBuildIsUsedWithoutARestart(t *testing.T) {
	for _, production := range []bool{false, true} {
		e := newEnv(t)
		v := e.vite(Config{NoHotFile: production})
		css := func() string { return tags(context.Background(), t, v, []string{"resources/css/app.css"}) }

		e.manifest(cssManifest("assets/app-11111111.css"), "build")
		e.age(t, "build/manifest.json")
		first, err := v.Manifest()
		if err != nil {
			t.Fatal(err)
		}
		if again, _ := v.Manifest(); again != first {
			t.Error("an unchanged manifest should come from the cache")
		}
		if got := css(); !strings.Contains(got, "app-11111111.css") {
			t.Fatal(got)
		}

		// The same size, as hashes have one length.
		e.manifest(cssManifest("assets/app-22222222.css"), "build")
		want := "app-22222222.css"
		if production {
			want = "app-11111111.css" // kept in memory until Flush
		}
		if got := css(); !strings.Contains(got, want) {
			t.Errorf("production %v: got %s, want %s", production, got, want)
		}
		v.Flush()
		if got := css(); !strings.Contains(got, "app-22222222.css") {
			t.Errorf("production %v: after Flush: %s", production, got)
		}
	}
}

// A build deletes the manifest and writes it again.
func TestAMissingManifestIsFoundAfterTheNextBuild(t *testing.T) {
	e := newEnv(t)
	v := e.vite(Config{})
	e.manifest(cssManifest("assets/app-11111111.css"), "build")
	if _, err := v.Manifest(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(v.Config().PublicPath, "build", "manifest.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Manifest(); !errors.Is(err, ErrManifestNotFound) {
		t.Errorf("deleted manifest: %v", err)
	}
	e.write("build/manifest.json", []byte(`{"resources/css`))
	if _, err := v.Manifest(); err == nil {
		t.Error("half-written manifest: no error")
	}
	e.manifest(cssManifest("assets/app-22222222.css"), "build")
	if got := tags(context.Background(), t, v, []string{"resources/css/app.css"}); !strings.Contains(got, "app-22222222.css") {
		t.Error(got)
	}
}

func TestANewBuildsFontsAreUsedWithoutARestart(t *testing.T) {
	e := newEnv(t)
	v := e.vite(Config{})
	if m, err := v.fontsManifest(false); m != nil || err != nil {
		t.Fatalf("no manifest: %v, %v", m, err)
	}
	e.fontsManifest(defaultFonts(), "build")
	e.age(t, "build/fonts-manifest.json")
	first, err := v.fontsManifest(false)
	if err != nil || first == nil {
		t.Fatalf("a manifest added by a build: %v, %v", first, err)
	}
	if again, _ := v.fontsManifest(false); again != first {
		t.Error("an unchanged manifest should come from the cache")
	}
	e.fontsManifest(defaultFonts(), "build")
	if next, _ := v.fontsManifest(false); next == first || next == nil {
		t.Error("a new build's manifest should be read")
	}
}
