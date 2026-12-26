package lsp

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
)

// CompletionItem is the protocol's, with the fields this server sets.
type CompletionItem struct {
	Label            string    `json:"label"`
	Kind             int       `json:"kind"`
	Detail           string    `json:"detail,omitempty"`
	Documentation    *markup   `json:"documentation,omitempty"`
	InsertText       string    `json:"insertText,omitempty"`
	InsertTextFormat int       `json:"insertTextFormat,omitempty"`
	TextEdit         *textEdit `json:"textEdit,omitempty"`
	FilterText       string    `json:"filterText,omitempty"`
	SortText         string    `json:"sortText,omitempty"`
}

type markup struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type textEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

// Completion item kinds and the snippet format.
const (
	kindProperty = 10
	kindKeyword  = 14
	kindFile     = 17
	kindModule   = 9
	kindValue    = 12
	snippet      = 2
)

var (
	// A view name inside view("…"), @include("…"), @extends("…")…
	viewString = regexp.MustCompile(`(?:@(?:include|includeIf|extends|each|extendsFirst)\(\s*|@includeFirst\(\s*\[(?:[^\]]*,\s*)?|@include(?:When|Unless)\([^,]*,\s*|\bview\(\s*)["']([\w.:-]*)$`)
	// A component's name after <x-.
	componentName = regexp.MustCompile(`</?x-([\w.:-]*)$`)
	// An attribute name inside a component tag, maybe bound (:).
	attributeName = regexp.MustCompile(`\s(:?)([\w-]*)$`)
	// A directive name after @, which starts after a non-word character.
	directiveName = regexp.MustCompile(`(?:^|[^\w@])@(\w*)$`)
	// The start of a component tag.
	componentTag = regexp.MustCompile(`<x-([\w.:-]+)`)
)

func (s *Server) complete(p positionParams) any {
	d := s.doc(p.TextDocument.URI)
	if d == nil {
		return nil
	}
	katana := strings.HasSuffix(d.path, compiler.Suffix)
	starts := lineStarts(d.text)
	off := offsetOf(d.text, starts, p.Position)
	lineStart := starts[min(p.Position.Line, len(starts)-1)]
	before := d.text[lineStart:off]
	dir, hasViews := viewsFor(d.path)
	// replace returns the edit range from n bytes before the cursor.
	replace := func(n int) Range {
		return Range{Start: positionOf(d.text, starts, off-n), End: p.Position}
	}
	var items []CompletionItem
	switch {
	case routeString.MatchString(before):
		typed := routeString.FindStringSubmatch(before)[1]
		root, ok := appRoot(d.path)
		if !ok {
			break
		}
		r := replace(len(typed))
		for _, rt := range s.routes(root, 3*time.Second) {
			if rt.Name == "" {
				continue
			}
			items = append(items, CompletionItem{
				Label: rt.Name, Kind: kindValue, Detail: rt.Method + " " + rt.URI,
				Documentation: &markup{Kind: "markdown", Value: "`" + rt.Method + " " + rt.URI + "` → `" + rt.Action + "`"},
				TextEdit:      &textEdit{Range: r, NewText: rt.Name}, FilterText: rt.Name,
			})
		}
	case hasViews && (katana && viewString.MatchString(before) || !katana && goViewString.MatchString(before)):
		re := viewString
		if !katana {
			re = goViewString
		}
		typed := re.FindStringSubmatch(before)[1]
		r := replace(len(typed))
		for _, v := range s.views(dir) {
			items = append(items, CompletionItem{Label: v.view, Kind: kindFile, Detail: v.rel, TextEdit: &textEdit{Range: r, NewText: v.view}, FilterText: v.view})
		}
	case !katana:
	case hasViews && componentName.MatchString(before):
		typed := componentName.FindStringSubmatch(before)[1]
		r := replace(len(typed))
		for _, v := range s.views(dir) {
			name, ok := compiler.ComponentTag(v.rel)
			if !ok {
				continue
			}
			items = append(items, CompletionItem{
				Label: name, Kind: kindModule, Detail: v.rel,
				Documentation: &markup{Kind: "markdown", Value: s.componentDoc(dir, name)},
				TextEdit:      &textEdit{Range: r, NewText: name}, FilterText: name,
			})
		}
	case hasViews && attributeName.MatchString(before) && openComponent(d.text[:off]) != "":
		m := attributeName.FindStringSubmatch(before)
		bound, typed := m[1] == ":", m[2]
		props, _ := s.componentProps(dir, openComponent(d.text[:off]))
		r := replace(len(typed))
		for i, pr := range props {
			attr := compiler.AttributeName(pr.Name)
			text := attr + `="${1}"`
			detail := pr.Type
			if pr.Default != "" {
				detail += " = " + pr.Default
			}
			items = append(items, CompletionItem{
				Label: attr, Kind: kindProperty, Detail: detail,
				Documentation: &markup{Kind: "markdown", Value: propDoc(pr, bound)},
				TextEdit:      &textEdit{Range: r, NewText: text}, InsertTextFormat: snippet,
				FilterText: attr, SortText: string(rune('a' + i)),
			})
		}
	case directiveName.MatchString(before):
		for _, di := range compiler.Directives() {
			insert := di.Name
			if di.Args == "required" {
				insert += "(${1})"
			}
			items = append(items, CompletionItem{
				Label: "@" + di.Name, Kind: kindKeyword, Detail: di.Kind,
				Documentation: &markup{Kind: "markdown", Value: directiveDoc(di)},
				InsertText:    insert, InsertTextFormat: snippet, FilterText: di.Name,
				SortText: sortDirective(di),
			})
		}
	// A space, which triggers the attributes of a component tag, does not
	// open the names in scope at each space of an expression.
	case katana && (p.Context == nil || p.Context.TriggerCharacter != " "):
		items = s.completeGo(d, off, s.typesWait)
	}
	if items == nil {
		return nil
	}
	return map[string]any{"isIncomplete": false, "items": items}
}

// sortDirective puts the directives that start something before the
// branches and the closers.
func sortDirective(d compiler.DirectiveInfo) string {
	rank := map[string]string{"block": "1", "inline": "1", "branch": "2", "end": "3"}[d.Kind]
	return rank + d.Name
}

func propDoc(p compiler.Prop, bound bool) string {
	s := "Prop `" + p.Name + "` (`" + p.Type + "`)"
	if p.Default != "" {
		s += ", default `" + p.Default + "`"
	} else {
		s += ", required"
	}
	if bound {
		s += ". Bound: the value is a Go expression."
	} else {
		s += ". Write `:" + compiler.AttributeName(p.Name) + "` to pass a Go expression."
	}
	return s
}

// openComponent returns the name of the component tag the text ends
// inside, or "" when it ends outside one: the last <x-name not closed
// by a > outside quotes.
func openComponent(text string) string {
	const window = 4000
	if len(text) > window {
		text = text[len(text)-window:]
	}
	locs := componentTag.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		return ""
	}
	last := locs[len(locs)-1]
	var quote byte
	for i := last[1]; i < len(text); i++ {
		c := text[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return ""
		}
	}
	return text[last[2]:last[3]]
}

type viewFile struct{ rel, view string }

// views lists the templates under dir, and those only open in the editor.
func (s *Server) views(dir string) []viewFile {
	seen := map[string]bool{}
	var out []viewFile
	add := func(rel string) {
		rel = filepath.ToSlash(rel)
		if !seen[rel] {
			seen[rel] = true
			out = append(out, viewFile{rel: rel, view: compiler.ViewName(rel)})
		}
	}
	_ = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() && path != dir && strings.HasPrefix(e.Name(), ".") {
			return filepath.SkipDir
		}
		if !e.IsDir() && strings.HasSuffix(e.Name(), compiler.Suffix) {
			if rel, err := filepath.Rel(dir, path); err == nil {
				add(rel)
			}
		}
		return nil
	})
	s.mu.Lock()
	for _, d := range s.docs {
		if rel, err := filepath.Rel(dir, d.path); err == nil && !strings.HasPrefix(rel, "..") && strings.HasSuffix(rel, compiler.Suffix) {
			add(rel)
		}
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].view < out[j].view })
	return out
}

// componentFile returns the template <x-name> renders, as the compiler
// resolves it, and whether there is one.
func (s *Server) componentFile(dir, name string) (string, bool) {
	for _, rel := range compiler.ComponentTemplates(name) {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if _, err := s.readTemplate(path); err == nil {
			return path, true
		}
	}
	return "", false
}

func (s *Server) componentProps(dir, name string) ([]compiler.Prop, string) {
	path, ok := s.componentFile(dir, name)
	if !ok {
		return nil, ""
	}
	src, err := s.readTemplate(path)
	if err != nil {
		return nil, ""
	}
	rel, _ := filepath.Rel(dir, path)
	props, _ := compiler.TemplateProps(filepath.ToSlash(rel), src)
	return props, filepath.ToSlash(rel)
}

// componentDoc returns Markdown about a component: its file and props.
func (s *Server) componentDoc(dir, name string) string {
	props, rel := s.componentProps(dir, name)
	if rel == "" {
		return "No template for `<x-" + name + ">`."
	}
	var b strings.Builder
	b.WriteString("**<x-" + name + ">** — `" + rel + "`\n\n")
	if len(props) == 0 {
		b.WriteString("No props.")
		return b.String()
	}
	b.WriteString("| Prop | Type | Default |\n|---|---|---|\n")
	for _, p := range props {
		def := p.Default
		if def == "" {
			def = "required"
		} else {
			def = "`" + def + "`"
		}
		b.WriteString("| `" + compiler.AttributeName(p.Name) + "` | `" + p.Type + "` | " + def + " |\n")
	}
	return b.String()
}
