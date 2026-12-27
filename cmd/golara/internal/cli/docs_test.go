package cli

import (
	"bytes"
	"encoding/json"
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

func TestDocsJSON(t *testing.T) {
	fakeDocs(t)
	var list struct {
		Version string
		Pages   []struct{ Name, Title, Section, File string }
	}
	out, err := runErr("docs", "--json")
	if err != nil || json.Unmarshal([]byte(out), &list) != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if list.Version != "v9.9.9" || len(list.Pages) != 5 || list.Pages[1].Name != "basics/routing" ||
		list.Pages[1].Section != "Basics: The basics" || !strings.HasSuffix(filepath.ToSlash(list.Pages[1].File), "site/content/basics/routing.md") {
		t.Errorf("list: %+v", list)
	}

	var page struct{ Name, Title, File, Markdown string }
	out, err = runErr("docs", "routing", "--json")
	if err != nil || json.Unmarshal([]byte(out), &page) != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if page.Name != "basics/routing" || page.Title != "Routing" || !strings.HasPrefix(page.Markdown, "# Routing") {
		t.Errorf("page: %+v", page)
	}
	if _, err := os.Stat(page.File); err != nil {
		t.Errorf("page file: %v", err)
	}

	var found struct {
		Query   string
		Results []struct {
			Name  string
			Lines []struct {
				Text    string
				Line    int
				Heading string
			}
		}
	}
	out, err = runErr("docs", "--search", "model binding", "--json")
	if err != nil || json.Unmarshal([]byte(out), &found) != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(found.Results) == 0 || found.Results[0].Name != "basics/routing" {
		t.Fatalf("search: %+v", found)
	}
	l := found.Results[0].Lines[0]
	if l.Line != 5 || l.Heading != "Route model binding" {
		t.Errorf("best line: %+v", l)
	}
	out, err = runErr("docs", "--search", "nothing-like-this", "--json")
	if err != nil || !strings.Contains(out, `"results":[]`) {
		t.Errorf("no result: %v %s", err, out)
	}
}
