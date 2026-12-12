package compiler

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Suffix is the file extension of Katana templates.
const Suffix = ".katana.html"

// ViewName returns the view name of a template path relative to the
// views root: posts/show.katana.html → posts.show.
func ViewName(rel string) string {
	rel = strings.TrimSuffix(strings.ReplaceAll(rel, `\`, "/"), Suffix)
	return strings.ReplaceAll(rel, "/", ".")
}

func words(view string) []string {
	return strings.FieldsFunc(view, func(r rune) bool { return r == '.' || r == '/' || r == '-' || r == '_' || r == ' ' })
}

// FuncName returns the Go function name of a view: posts.show →
// PostsShow, admin/user-list → AdminUserList; a name starting with a
// digit gets a View prefix (errors.404 → Errors404, 404 → View404).
func FuncName(view string) (string, error) {
	var b strings.Builder
	for _, w := range words(view) {
		r, size := utf8.DecodeRuneInString(w)
		b.WriteRune(unicode.ToUpper(r))
		b.WriteString(w[size:])
	}
	name := b.String()
	if name == "" {
		return "", fmt.Errorf("katana: view %q has no name", view)
	}
	if r, _ := utf8.DecodeRuneInString(name); unicode.IsDigit(r) {
		name = "View" + name
	}
	if !isIdent(name) {
		return "", fmt.Errorf("katana: view %q does not make a Go identifier (%q)", view, name)
	}
	return name, nil
}

// fileName returns the generated file of a view: posts.show →
// zz_posts_show.katana.go (the .katana.go ending keeps names such as
// page_windows or list_test from becoming build constraints or tests).
func fileName(view string) string {
	return "zz_" + strings.ToLower(strings.Join(words(view), "_")) + ".katana.go"
}
