package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	modelgen "github.com/samehelhawary/golara-framework/internal/gen/strata"
)

func loadSite(t *testing.T) *Site {
	t.Helper()
	s, err := Load(filepath.Join("..", "..", "..", "site", "content"), filepath.Join("..", "..", "..", "site", "nav.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLinks(t *testing.T) {
	for _, err := range loadSite(t).Check() {
		t.Error(err)
	}
}

// TestProseNames checks the API names in the pages' code spans against
// the packages' exported names.
func TestProseNames(t *testing.T) {
	for _, err := range loadSite(t).CheckNames(filepath.Join("..", "..", "..")) {
		t.Error(err)
	}
}

func TestBuild(t *testing.T) {
	s := loadSite(t)
	out := t.TempDir()
	if err := s.Build(out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil || !strings.Contains(string(b), "<nav>") {
		t.Fatalf("index.html: %v", err)
	}
}

// TestGoSnippetsCompile writes every ```go block of the site into
// packages under this directory and vets them. DOCSITE_PAGE limits it to
// the pages whose path contains its value.
func TestGoSnippetsCompile(t *testing.T) {
	if testing.Short() {
		t.Skip("builds packages")
	}
	s := loadSite(t)
	if only := os.Getenv("DOCSITE_PAGE"); only != "" {
		for p := range s.Pages {
			if !strings.Contains(p, only) {
				delete(s.Pages, p)
			}
		}
	}
	dir, err := os.MkdirTemp(".", "zz_snippets_")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("DOCSITE_KEEP") == "" {
		t.Cleanup(func() { os.RemoveAll(dir) })
	}
	gens, origin, err := s.WritePackages(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(origin) == 0 {
		t.Skip("no snippets")
	}
	for _, g := range gens {
		if _, err := modelgen.Generate(g, modelgen.Options{}); err != nil {
			t.Fatalf("gen models %s: %v", g, err)
		}
	}
	cmd := exec.Command("go", "vet", "-unreachable=false", "./"+filepath.ToSlash(dir)+"/...")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%d snippets: go vet failed:\n%s", len(origin), prettyOrigin(out, origin))
	}
	t.Logf("%d snippets compile", len(origin))
}
