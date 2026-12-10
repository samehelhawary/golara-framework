package pagination

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/pagination/views"
)

// ViewData is what a pagination view renders: the source framework's
// $paginator and $elements view variables.
type ViewData struct {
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
	// Data holds extra view data passed to Render.
	Data map[string]any
	ctx  context.Context
}

// Lang returns the translation of key as HTML, like {!! __(key) !!} and
// @lang in the source views.
func (d *ViewData) Lang(key string) katana.HTML {
	return katana.HTML(trans(d.ctx, key, nil))
}

// Text returns the translation of key as text, like {{ __(key) }}.
func (d *ViewData) Text(key string) string { return trans(d.ctx, key, nil) }

// GoToPage returns the "Go to page :page" label of a page.
func (d *ViewData) GoToPage(page int) string {
	return trans(d.ctx, "Go to page :page", map[string]any{"page": page})
}

// View renders pagination links.
type View interface {
	Render(w io.Writer, data *ViewData) error
}

// katanaView is a built-in view: a generated Katana template of package
// pagination/views.
type katanaView func(*katana.Writer, views.Links) error

// Render renders the template with data.
func (v katanaView) Render(w io.Writer, data *ViewData) error {
	ctx := data.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	kw := katana.Acquire(ctx)
	defer katana.Release(kw)
	if err := v(kw, data.links()); err != nil {
		return err
	}
	_, err := kw.WriteTo(w)
	return err
}

func (d *ViewData) links() views.Links {
	return views.Links{
		HasPages: d.HasPages, OnFirstPage: d.OnFirstPage, HasMorePages: d.HasMorePages,
		PreviousPageURL: d.PreviousPageURL, NextPageURL: d.NextPageURL,
		CurrentPage: d.CurrentPage, FirstItem: d.FirstItem, LastItem: d.LastItem,
		Count: d.Count, Total: d.Total, Elements: d.Elements,
	}
}

var (
	viewsMu sync.RWMutex
	viewMap = map[string]View{
		"tailwind":           katanaView(views.Tailwind),
		"simple-tailwind":    katanaView(views.SimpleTailwind),
		"bootstrap-3":        katanaView(views.Bootstrap3),
		"bootstrap-4":        katanaView(views.Bootstrap4),
		"bootstrap-5":        katanaView(views.Bootstrap5),
		"simple-bootstrap-3": katanaView(views.SimpleBootstrap3),
		"simple-bootstrap-4": katanaView(views.SimpleBootstrap4),
		"simple-bootstrap-5": katanaView(views.SimpleBootstrap5),
		"semantic-ui":        katanaView(views.SemanticUi),
	}

	defaultView       atomic.Value // string
	defaultSimpleView atomic.Value // string
)

func init() {
	views.UseTranslator(trans)
	UseTailwind()
}

// RegisterView adds or replaces a named view.
func RegisterView(name string, v View) {
	viewsMu.Lock()
	defer viewsMu.Unlock()
	viewMap[viewName(name)] = v
}

// LookupView returns a named view. Names may carry the source framework's
// "pagination::" prefix.
func LookupView(name string) (View, bool) {
	viewsMu.RLock()
	defer viewsMu.RUnlock()
	v, ok := viewMap[viewName(name)]
	return v, ok
}

func viewName(name string) string { return strings.TrimPrefix(name, "pagination::") }

// SetDefaultView sets the view of length-aware paginator links.
func SetDefaultView(name string) { defaultView.Store(viewName(name)) }

// SetDefaultSimpleView sets the view of simple and cursor paginator links.
func SetDefaultSimpleView(name string) { defaultSimpleView.Store(viewName(name)) }

// DefaultView returns the view of length-aware paginator links.
func DefaultView() string { return defaultView.Load().(string) }

// DefaultSimpleView returns the view of simple and cursor paginator links.
func DefaultSimpleView() string { return defaultSimpleView.Load().(string) }

// UseTailwind uses the Tailwind views (the default).
func UseTailwind() { setViews("tailwind", "simple-tailwind") }

// UseBootstrap uses the Bootstrap 4 views.
func UseBootstrap() { UseBootstrapFour() }

// UseBootstrapThree uses the Bootstrap 3 views.
func UseBootstrapThree() { setViews("bootstrap-3", "simple-bootstrap-3") }

// UseBootstrapFour uses the Bootstrap 4 views.
func UseBootstrapFour() { setViews("bootstrap-4", "simple-bootstrap-4") }

// UseBootstrapFive uses the Bootstrap 5 views.
func UseBootstrapFive() { setViews("bootstrap-5", "simple-bootstrap-5") }

func setViews(full, simple string) {
	SetDefaultView(full)
	SetDefaultSimpleView(simple)
}

func render(w io.Writer, name string, data *ViewData) error {
	v, ok := LookupView(name)
	if !ok {
		return fmt.Errorf("pagination: view [%s] not found", name)
	}
	return v.Render(w, data)
}

func renderHTML(name string, data *ViewData) (katana.HTML, error) {
	var b bytes.Buffer
	if err := render(&b, name, data); err != nil {
		return "", err
	}
	return katana.HTML(b.String()), nil
}

func pickView(def string, view []string) string {
	if len(view) > 0 && view[0] != "" {
		return view[0]
	}
	return def
}

// --- per paginator --------------------------------------------------------

func (p *LengthAware[T]) viewData(data map[string]any) *ViewData {
	return &ViewData{
		HasPages: p.HasPages(), OnFirstPage: p.OnFirstPage(), HasMorePages: p.HasMorePages(),
		PreviousPageURL: p.PreviousPageURL(), NextPageURL: p.NextPageURL(),
		CurrentPage: p.currentPage, FirstItem: p.FirstItem(), LastItem: p.LastItem(),
		Count: len(p.items), Total: p.total, Elements: p.Elements(), Data: data, ctx: p.ctx,
	}
}

// Render renders the links with a view (default DefaultView()) and extra
// view data.
func (p *LengthAware[T]) Render(w io.Writer, view string, data map[string]any) error {
	return render(w, pickView(DefaultView(), []string{view}), p.viewData(data))
}

// Links returns the HTML links, rendered with the named view or the
// default view. It returns "" when the view fails.
func (p *LengthAware[T]) Links(view ...string) katana.HTML {
	h, _ := renderHTML(pickView(DefaultView(), view), p.viewData(nil))
	return h
}

func (p *Simple[T]) viewData(data map[string]any) *ViewData {
	return &ViewData{
		HasPages: p.HasPages(), OnFirstPage: p.OnFirstPage(), HasMorePages: p.HasMorePages(),
		PreviousPageURL: p.PreviousPageURL(), NextPageURL: p.NextPageURL(),
		CurrentPage: p.currentPage, FirstItem: p.FirstItem(), LastItem: p.LastItem(),
		Count: len(p.items), Data: data, ctx: p.ctx,
	}
}

// Render renders the links with a view (default DefaultSimpleView()) and
// extra view data.
func (p *Simple[T]) Render(w io.Writer, view string, data map[string]any) error {
	return render(w, pickView(DefaultSimpleView(), []string{view}), p.viewData(data))
}

// Links returns the HTML links, rendered with the named view or the
// default simple view. It returns "" when the view fails.
func (p *Simple[T]) Links(view ...string) katana.HTML {
	h, _ := renderHTML(pickView(DefaultSimpleView(), view), p.viewData(nil))
	return h
}

func (p *CursorPaginator[T]) viewData(data map[string]any) *ViewData {
	return &ViewData{
		HasPages: p.HasPages(), OnFirstPage: p.OnFirstPage(), HasMorePages: p.HasMorePages(),
		PreviousPageURL: p.PreviousPageURL(), NextPageURL: p.NextPageURL(),
		Count: len(p.items), Data: data, ctx: p.ctx,
	}
}

// Render renders the links with a view (default DefaultSimpleView()) and
// extra view data.
func (p *CursorPaginator[T]) Render(w io.Writer, view string, data map[string]any) error {
	return render(w, pickView(DefaultSimpleView(), []string{view}), p.viewData(data))
}

// Links returns the HTML links, rendered with the named view or the
// default simple view. It returns "" when the view fails.
func (p *CursorPaginator[T]) Links(view ...string) katana.HTML {
	h, _ := renderHTML(pickView(DefaultSimpleView(), view), p.viewData(nil))
	return h
}
