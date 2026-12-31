package lsp

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
)

// Location is the protocol's.
type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

var (
	// The text before a string that names a route: route("…"),
	// routeIs(w, "…"), c.Route(…), RedirectRoute(…), .As("…").
	routeCall = regexp.MustCompile(`(?i)(?:route\w*\((?:\s*w\s*,)?|\.As\(|\.Name\()\s*$`)
	// The same with the start of the string, for completion.
	routeString = regexp.MustCompile(`(?i)(?:route\w*\((?:\s*w\s*,)?|\.As\(|\.Name\()\s*["']([\w.:-]*)$`)
	// A view name in Go: c.View(200, "…"), ViewFragment(…, "…").
	goViewString = regexp.MustCompile(`View\w*\((?:[^,()"]*,\s*)*"([\w.:-]*)$`)
	// views.IdeasIndex in Go: a view's render function.
	viewsIdent = regexp.MustCompile(`\bviews\.([A-Z]\w*)$`)
)

// viewsFor returns the views root of a document: for a template the
// resources/views above it, for a Go file its application's.
func viewsFor(path string) (string, bool) {
	if strings.HasSuffix(path, compiler.Suffix) {
		return viewsDir(path)
	}
	for dir := filepath.Dir(path); ; {
		if fileExists(filepath.Join(dir, "go.mod")) {
			v := filepath.Join(dir, "resources", "views")
			return v, isDir(v)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// stringAt returns the quoted string around col on line l: its content,
// the text before its opening quote, and whether there is one. The
// nearest quote before col whose partner lies at or after col opens it,
// so route("a") inside an attribute's double quotes is found too.
func stringAt(l string, col int) (content, before string, ok bool) {
	for i := min(col, len(l)) - 1; i >= 0; i-- {
		c := l[i]
		if c != '"' && c != '\'' && c != '`' {
			continue
		}
		end := strings.IndexByte(l[i+1:], c)
		if end < 0 || i+1+end < col {
			continue
		}
		return l[i+1 : i+1+end], l[:i], true
	}
	return "", "", false
}

// nameLike reports a string that can be a view or route name.
var nameLike = regexp.MustCompile(`^[\w.:/-]+$`)

func (s *Server) definition(p positionParams) any {
	d := s.doc(p.TextDocument.URI)
	if d == nil {
		return nil
	}
	starts := lineStarts(d.text)
	off := offsetOf(d.text, starts, p.Position)
	line := min(p.Position.Line, len(starts)-1)
	l := lineAt(d.text, starts, line)
	col := off - starts[line]
	dir, hasViews := viewsFor(d.path)
	at := func(path string, line int) any {
		if line < 1 {
			line = 1
		}
		pos := Position{Line: line - 1}
		return []Location{{URI: pathToURI(path), Range: Range{Start: pos, End: pos}}}
	}
	if content, before, ok := stringAt(l, col); ok && nameLike.MatchString(content) {
		if routeCall.MatchString(before) {
			if root, ok := appRoot(d.path); ok || root != "" {
				routes, listed := s.routesAt(root, 0)
				f, ln, found, stale := routeLocation(root, routes, listed, content)
				if !stale.IsZero() {
					s.reloadIfChanged(root, stale)
				}
				if found {
					return at(f, ln)
				}
			}
			return nil
		}
		if hasViews {
			for _, v := range s.views(dir) {
				if v.view == content {
					return at(filepath.Join(dir, filepath.FromSlash(v.rel)), 1)
				}
			}
		}
		return nil
	}
	if !hasViews {
		return nil
	}
	// <x-name> in a template.
	if strings.HasSuffix(d.path, compiler.Suffix) {
		a, b := col, col
		for a > 0 && isTagChar(l[a-1]) {
			a--
		}
		for b < len(l) && isTagChar(l[b]) {
			b++
		}
		if word := l[a:b]; strings.HasPrefix(word, "x-") && a > 0 && (l[a-1] == '<' || a > 1 && l[a-2:a] == "</") {
			if f, ok := s.componentFile(dir, word[2:]); ok {
				return at(f, 1)
			}
		}
		return nil
	}
	// views.IdeasIndex in Go.
	b := col
	for b < len(l) && isIdentChar(l[b]) {
		b++
	}
	if m := viewsIdent.FindStringSubmatch(l[:b]); m != nil {
		fn := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(m[1], "New"), "DataFromMap"), "Data")
		for _, v := range s.views(dir) {
			if name, err := compiler.FuncName(v.view); err == nil && name == fn {
				return at(filepath.Join(dir, filepath.FromSlash(v.rel)), 1)
			}
		}
	}
	return nil
}

func isTagChar(c byte) bool { return isIdentChar(c) || c == '.' || c == ':' || c == '-' }

func isIdentChar(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// generatedFile answers golara/generatedFile: the Go file generated for
// a template, and whether it exists.
func (s *Server) generatedFile(uri string) any {
	path, ok := uriToPath(uri)
	if !ok || !strings.HasSuffix(path, compiler.Suffix) {
		return nil
	}
	dir, ok := viewsDir(path)
	if !ok {
		dir = filepath.Dir(path)
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return nil
	}
	out := filepath.Join(dir, compiler.GeneratedFile(compiler.ViewName(filepath.ToSlash(rel))))
	_, err = os.Stat(out)
	return map[string]any{"uri": pathToURI(out), "exists": err == nil}
}
