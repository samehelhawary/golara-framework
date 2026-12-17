package main

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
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
	if !strings.Contains(string(b), `<link rel="icon" href="favicon.svg"`) {
		t.Error("index.html does not link the favicon")
	}
	if b, err := os.ReadFile(filepath.Join(out, "basics", "routing.html")); err != nil || !strings.Contains(string(b), `href="../favicon.svg"`) {
		t.Errorf("a page in a directory does not link the favicon from the root: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(out, "favicon.svg")); err != nil || !strings.HasPrefix(string(b), "<svg") {
		t.Errorf("favicon.svg: %v", err)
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

func TestSearchEntries(t *testing.T) {
	p := &Page{Path: "deeper/x.md", Title: "X", Src: []byte("# X\n\nIntro *text*.\n\n<!-- go:prelude\nhidden\n-->\n\n## Parallel steps\n\nUse `workflow.Go`:\n\n```go\nf := workflow.Go(run, \"a\", fn)\n```\n\n| A | B |\n|---|---|\n| one | two |\n")}
	got := searchEntries(markdown(), p)
	if len(got) != 2 {
		t.Fatalf("got %d entries: %+v", len(got), got)
	}
	if got[0].Heading != "" || got[0].Text != "Intro text." || got[0].URL != "deeper/x.html" {
		t.Errorf("intro: %+v", got[0])
	}
	sec := got[1]
	if sec.Heading != "Parallel steps" || sec.Anchor != "parallel-steps" {
		t.Errorf("section: %+v", sec)
	}
	for _, want := range []string{"Use workflow.Go:", `f := workflow.Go(run, "a", fn)`, "one", "two"} {
		if !strings.Contains(sec.Text, want) {
			t.Errorf("section text %q lacks %q", sec.Text, want)
		}
	}
	if strings.Contains(sec.Text+got[0].Text, "hidden") {
		t.Error("an HTML block was indexed")
	}
}

// TestHTMLLinks checks the links of raw HTML in the pages, such as the
// front page's feature grid, which Check does not see.
func TestHTMLLinks(t *testing.T) {
	s := loadSite(t)
	re := regexp.MustCompile(`href="([^":#?]+\.html)`)
	for _, p := range s.Pages {
		for _, m := range re.FindAllSubmatch(p.Src, -1) {
			target := path.Join(path.Dir(p.Path), strings.TrimSuffix(string(m[1]), ".html")+".md")
			if s.Pages[target] == nil {
				t.Errorf("%s: link to %s: no page %s", p.Path, m[1], target)
			}
		}
	}
}
