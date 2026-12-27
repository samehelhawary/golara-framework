package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// typedApp writes a module whose views use a models package, with the
// framework replaced by this repository.
func typedApp(t *testing.T) (views string) {
	t.Helper()
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile(filepath.Join(repo, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.25\n\nrequire github.com/samehelhawary/golara-framework v1.7.31\n\n" +
			"replace github.com/samehelhawary/golara-framework => " + filepath.ToSlash(repo) + "\n",
		"go.sum": string(sum),
		"models/idea.go": "package models\n\ntype User struct{ Name string }\n\ntype Base struct{ ID int }\n\n" +
			"type Idea struct {\n\tBase\n\tTitle  string\n\tAuthor *User\n\tsecret int\n}\n\n" +
			"func (i *Idea) URL() string { return \"\" }\n\nfunc (Idea) Words(n int) string { return \"\" }\n\n" +
			"const Draft = \"draft\"\n",
		"resources/views/helpers.go":                  "package views\n\nfunc ago(n int) string { return \"\" }\n\nfunc internalOnly() {}\n",
		"resources/views/ideas/show.katana.html":      "",
		"resources/views/components/card.katana.html": "@props(title string)\n<div>{{ title }}</div>\n",
	}
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, "resources", "views")
}

func TestTypedCompletion(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list -export")
	}
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	views := typedApp(t)
	c := startServer(t)
	c.srv.typesWait = time.Second
	c.initialize()
	path := filepath.Join(views, "ideas", "show.katana.html")
	head := "@use(\"example.com/app/models\")\n@props(idea *models.Idea, count int)\n"
	uri := c.open(path, head)
	version := 1
	once := false // ask once: the export data is loaded
	// complete sets the template to head+text, the cursor at |, and
	// returns the items, waiting for the export data to be loaded.
	complete := func(text string) []CompletionItem {
		t.Helper()
		i := strings.Index(text, "|")
		text = head + text[:i] + text[i+1:]
		version++
		c.notify("textDocument/didChange", map[string]any{
			"textDocument":   map[string]any{"uri": uri, "version": version},
			"contentChanges": []map[string]any{{"text": text}},
		})
		before := text[:len(head)+i]
		line := strings.Count(before, "\n")
		char := len(before) - strings.LastIndexByte(before, '\n') - 1
		deadline := time.Now().Add(3 * time.Minute)
		for {
			res := c.request("textDocument/completion", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": line, "character": char}})
			var list struct{ Items []CompletionItem }
			if string(res) != "null" {
				if err := json.Unmarshal(res, &list); err != nil {
					t.Fatalf("%v: %s", err, res)
				}
			}
			if len(list.Items) > 0 || once || time.Now().After(deadline) {
				return list.Items
			}
		}
	}
	names := func(items []CompletionItem) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.Label)
		}
		slices.Sort(out)
		return out
	}
	byLabel := func(items []CompletionItem, label string) CompletionItem {
		t.Helper()
		for _, it := range items {
			if it.Label == label {
				return it
			}
		}
		t.Fatalf("no %s in %v", label, names(items))
		return CompletionItem{}
	}

	items := complete("<h1>{{ idea.| }}</h1>\n")
	if got, want := names(items), []string{"Author", "Base", "ID", "Title", "URL", "Words"}; !slices.Equal(got, want) {
		t.Fatalf("idea.: %v, want %v", got, want)
	}
	if it := byLabel(items, "Title"); it.Kind != kindField || it.Detail != "string" {
		t.Errorf("Title: %+v", it)
	}
	if it := byLabel(items, "Author"); it.Detail != "*models.User" {
		t.Errorf("Author: %+v", it)
	}
	if it := byLabel(items, "Words"); it.Kind != kindMethod || it.InsertText != "Words(${1})" || it.Detail != "Words(n int) string" {
		t.Errorf("Words: %+v", it)
	}
	if it := byLabel(items, "URL"); it.InsertText != "URL()" {
		t.Errorf("URL: %+v", it)
	}

	// A word already typed, a field of a field, in a directive.
	if got := names(complete("@if(idea.Author.Na|)\n@endif\n")); !slices.Equal(got, []string{"Name"}) {
		t.Errorf("idea.Author.: %v", got)
	}
	// A package's members; a parenthesis already there.
	items = complete("{{ models.| }}\n")
	if got := names(items); !slices.Equal(got, []string{"Base", "Draft", "Idea", "User"}) {
		t.Errorf("models.: %v", got)
	}
	// The names in scope: props, loop variables, the views package's
	// own functions, the imports and the helpers.
	items = complete("@foreach([]string{\"a\"} as tag)\n{{ | }}\n@endforeach\n")
	got := names(items)
	for _, want := range []string{"idea", "count", "tag", "ago", "models", "route", "old"} {
		if !slices.Contains(got, want) {
			t.Errorf("scope lacks %s: %v", want, got)
		}
	}
	for _, not := range []string{"d", "err", "IdeasShow", "ComponentsCard", "katana", "view", completeMarker} {
		if slices.Contains(got, not) {
			t.Errorf("scope has %s: %v", not, got)
		}
	}
	if it := byLabel(items, "idea"); it.Kind != kindVariable || it.Detail != "*models.Idea" {
		t.Errorf("idea: %+v", it)
	}
	// A bound attribute of a component tag.
	if got := names(complete("<x-card :title=\"idea.Ti|\" />\n")); !slices.Contains(got, "Title") {
		t.Errorf(":title: %v", got)
	}
	// Outside Go code nothing is offered.
	once = true
	text := head + "{{ count + }}\n"
	version++
	c.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": version}, "contentChanges": []map[string]any{{"text": text}}})
	if res := c.request("textDocument/completion", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 2, "character": 11},
		"context": map[string]any{"triggerKind": 2, "triggerCharacter": " "}}); string(res) != "null" {
		t.Errorf("after a space: %s", res)
	}
	if got := complete("<p>idea.| </p>\n"); got != nil {
		t.Errorf("text: %v", names(got))
	}
}

func TestInGoCode(t *testing.T) {
	for text, want := range map[string]bool{
		"{{ idea.":                  true,
		"{!! idea.":                 true,
		"{{ a }} idea.":             false,
		"{{-- idea.":                false,
		"@{{ idea.":                 false,
		"@if(idea.":                 true,
		"@if(a) idea.":              false,
		"@foreach(xs as x)\n  x.":   false,
		"<x-card :title=\"idea.":    true,
		"<div :title=\"idea.":       false,
		"<x-card title=\"idea.":     false,
		"{{ a }}\n@include(\"a\", ": true,
	} {
		if got := inGoCode(text); got != want {
			t.Errorf("inGoCode(%q) = %v, want %v", text, got, want)
		}
	}
}
