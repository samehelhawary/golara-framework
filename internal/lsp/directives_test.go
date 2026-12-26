package lsp

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
)

func TestAboutNamesDirectives(t *testing.T) {
	for name := range about {
		if _, ok := directiveTable[name]; !ok {
			t.Errorf("about[%q]: no such directive", name)
		}
	}
}

func TestAboutExamplesCompile(t *testing.T) {
	for name, a := range about {
		src := strings.ReplaceAll(a[1], "…", "x")
		if name == "break" || name == "continue" {
			src = "@foreach(ideas as idea) " + src + " @endforeach" // only inside a loop
		}
		if strings.HasPrefix(name, "aware") || name == "props" || name == "data" {
			continue // need a component or a views package
		}
		if _, err := compiler.CompileSource("example.katana.html", []byte(src), compiler.CompileOptions{View: "example", Func: "Example", Package: "views"}); err != nil {
			t.Errorf("@%s example %q: %v", name, a[1], err)
		}
	}
	for _, name := range []string{"props", "aware"} {
		if _, err := compiler.Parse("c.katana.html", []byte(about[name][1])); err != nil {
			t.Errorf("@%s example: %v", name, err)
		}
	}
}

func TestDirectiveDoc(t *testing.T) {
	doc := directiveDoc(directiveTable["if"])
	for _, want := range []string{"**@if**", "closed by @endif", "takes arguments", "@elseif", "```katana"} {
		if !strings.Contains(doc, want) {
			t.Errorf("doc lacks %q:\n%s", want, doc)
		}
	}
	if d, ok := lookupDirective("EndIf"); !ok || d.Name != "endif" {
		t.Errorf("lookup ignoring case: %+v %v", d, ok)
	}
}

// The directive reference lists every directive of the table, and gives
// each one that opens something (a block or an inline directive) a
// heading of its own, which editors link to.
func TestReferenceListsEveryDirective(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "site", "content", "basics", "katana-directives.md"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(src)
	var headings strings.Builder
	for _, l := range strings.Split(page, "\n") {
		if strings.HasPrefix(l, "### ") {
			headings.WriteString(l + "\n")
		}
	}
	for _, d := range compiler.Directives() {
		re := regexp.MustCompile(`@` + d.Name + `\b`)
		if !re.MatchString(page) {
			t.Errorf("the reference does not mention @%s", d.Name)
			continue
		}
		if (d.Kind == "block" || d.Kind == "inline") && !re.MatchString(headings.String()) {
			t.Errorf("@%s has no heading in the reference", d.Name)
		}
	}
}
