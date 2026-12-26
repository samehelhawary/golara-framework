package lsp

import (
	"strings"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
)

// hover describes the directive or the component tag under the cursor.
func (s *Server) hover(p positionParams) any {
	d := s.doc(p.TextDocument.URI)
	if d == nil || !strings.HasSuffix(d.path, compiler.Suffix) {
		return nil
	}
	starts := lineStarts(d.text)
	off := offsetOf(d.text, starts, p.Position)
	line := min(p.Position.Line, len(starts)-1)
	ls := starts[line]
	l := lineAt(d.text, starts, line)
	col := off - ls
	// The word under the cursor: letters, digits, _ . : -
	isName := func(c byte) bool {
		return c == '_' || c == '.' || c == ':' || c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	a, b := col, col
	for a > 0 && isName(l[a-1]) {
		a--
	}
	for b < len(l) && isName(l[b]) {
		b++
	}
	if a == b {
		return nil
	}
	word := l[a:b]
	result := func(value string, from, to int) any {
		return map[string]any{
			"contents": markup{Kind: "markdown", Value: value},
			"range":    Range{Start: positionOf(d.text, starts, ls+from), End: positionOf(d.text, starts, ls+to)},
		}
	}
	// @name, not glued to a word before it.
	if a > 0 && l[a-1] == '@' && (a == 1 || !isWord(l[a-2])) {
		name := word
		if i := strings.IndexAny(name, ".:-"); i >= 0 {
			name = name[:i]
		}
		if di, ok := lookupDirective(name); ok {
			return result(directiveDoc(di), a-1, a+len(name))
		}
		return nil
	}
	// <x-name or </x-name.
	if strings.HasPrefix(word, "x-") && a > 0 && (l[a-1] == '<' || a > 1 && l[a-2:a] == "</") {
		if dir, ok := viewsDir(d.path); ok {
			return result(s.componentDoc(dir, word[2:]), a, b)
		}
	}
	return nil
}

func isWord(c byte) bool {
	return c == '_' || c == '@' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
