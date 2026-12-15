package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDocs makes findDocs return a small documentation tree.
func fakeDocs(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("site/nav.txt", "# comment\n## Prologue\nindex.md\n\n= Basics\n## The basics\nbasics/routing.md\nbasics/models.md\n")
	write("site/content/index.md", "# Golara\n\nWelcome.\n")
	write("site/content/basics/routing.md", "# Routing\n\nRoutes map paths to handlers.\n\n## Route model binding\n\nBind a model to a route parameter.\n")
	write("site/content/basics/models.md", "# Models\n\nA model is a struct. A model has columns.\n")
	write("site/content/strata/models.md", "# Strata models\n\nThe ORM.\n")
	write("site/content/extra.md", "# Extra\n\nNot in the sidebar.\n")
	old := findDocs
	findDocs = func() (string, string, error) { return dir, "v9.9.9", nil }
	t.Cleanup(func() { findDocs = old })
}

func runErr(args ...string) (string, error) {
	var out bytes.Buffer
	root := NewRootCmd(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestDocsList(t *testing.T) {
	fakeDocs(t)
	out := run(t, "docs")
	for _, want := range []string{"(v9.9.9)", "Prologue", "Basics: The basics", "basics/routing", "Routing", "Other pages", "extra", "strata/models"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Index(out, "basics/routing") > strings.Index(out, "extra") {
		t.Error("pages outside the sidebar come first")
	}
}

func TestDocsPage(t *testing.T) {
	fakeDocs(t)
	for _, q := range []string{"basics/routing", "basics/routing.md", "routing", "site/content/basics/routing.md"} {
		if out := run(t, "docs", q); !strings.HasPrefix(out, "# Routing") {
			t.Errorf("docs %s:\n%s", q, out)
		}
	}
	if out := run(t, "docs", "strata/models"); !strings.HasPrefix(out, "# Strata models") {
		t.Errorf("docs strata/models:\n%s", out)
	}
	if _, err := runErr("docs", "models"); err == nil || !strings.Contains(err.Error(), "ambiguous") ||
		!strings.Contains(err.Error(), "basics/models, strata/models") {
		t.Errorf("an ambiguous page: %v", err)
	}
	if _, err := runErr("docs", "nope"); err == nil || !strings.Contains(err.Error(), `no page "nope"`) {
		t.Errorf("a missing page: %v", err)
	}
}

func TestDocsSearch(t *testing.T) {
	fakeDocs(t)
	out := run(t, "docs", "--search", "Route Model")
	lines := strings.Split(out, "\n")
	if !strings.HasPrefix(lines[0], "basics/routing  Routing") {
		t.Fatalf("the page with the phrase in a heading is not first:\n%s", out)
	}
	if !strings.Contains(out, "## Route model binding") {
		t.Errorf("no matching line:\n%s", out)
	}
	if strings.Contains(out, "strata/models") {
		t.Errorf("a page without every word matched:\n%s", out)
	}
	if out := run(t, "docs", "-s", "zebra"); out != `No page contains "zebra".` {
		t.Errorf("no match: %q", out)
	}
}
