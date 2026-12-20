// Package views holds the pagination link views (the source framework's
// pagination::tailwind, pagination::bootstrap-5, …) as Katana templates.
// Package pagination renders them; the views register under the
// "pagination" namespace, so an application can also render them by
// name.
package views

import (
	"context"
	"html"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/katana"
)

//go:generate go run ../../../cmd/golara gen views --namespace pagination .

// PageURL is a page number and its URL.
type PageURL struct {
	Page int
	URL  string
}

// Element is one element of the page links: either the "..." separator
// (Dots) or a run of pages.
type Element struct {
	Dots  bool
	Pages []PageURL
}

// Links is the data of the link views: the source framework's $paginator
// and $elements view variables.
type Links struct {
	HasPages        bool
	OnFirstPage     bool
	HasMorePages    bool
	PreviousPageURL string
	NextPageURL     string
	CurrentPage     int
	FirstItem       int
	LastItem        int
	Count           int
	Total           int
	// Elements are the page links; only length-aware paginators have them.
	Elements []Element
}

// Translator translates the views' strings: key with :name replacements.
type Translator func(ctx context.Context, key string, replace map[string]any) string

var translator atomic.Pointer[Translator]

// UseTranslator sets how the views translate their strings; package
// pagination sets its own translator (the one SetTranslator configures).
// Without one, keys are printed as they are.
func UseTranslator(fn Translator) { translator.Store(&fn) }

func translate(ctx context.Context, key string, replace map[string]any) string {
	if fn := translator.Load(); fn != nil && *fn != nil {
		return (*fn)(ctx, key, replace)
	}
	return key
}

// lang writes the translation of key unescaped: the source views'
// @lang, whose lines hold HTML entities (&laquo;).
//
//katana:directive lang
func lang(w *katana.Writer, key string) { w.Raw(translate(w.Context(), key, nil)) }

// trans returns the translation of key, for {{ }} and {!! !!}: the source
// views' __().
func trans(w *katana.Writer, key string) string { return translate(w.Context(), key, nil) }

// label returns the translation of key as plain text, for an attribute
// such as aria-label: the lines hold HTML entities (&laquo;), which {{ }}
// would escape again, so a screen reader would read "&laquo;" aloud.
func label(w *katana.Writer, key string) string {
	return html.UnescapeString(translate(w.Context(), key, nil))
}

// goToPage returns the "Go to page :page" label of a page.
func goToPage(w *katana.Writer, page int) string {
	return translate(w.Context(), "Go to page :page", map[string]any{"page": page})
}
