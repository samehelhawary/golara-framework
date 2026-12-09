package pagination

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/translation"
)

// Options configures a paginator, the source framework's options array.
type Options struct {
	// Path is the base URL of the page links (default "/"). A trailing
	// slash is removed.
	Path string
	// PageName is the query parameter of the page (default "page").
	PageName string
	// CursorName is the query parameter of the cursor (default "cursor").
	CursorName string
	// Parameters are the cursor paginator's order columns, read from each
	// item to build the next and previous cursors.
	Parameters []string
	// CursorParameter reads a cursor parameter from an item. Without it
	// the cursor paginator reads maps, values with a Get(name) (any, bool)
	// method (database records) and values with a
	// CursorParameter(name) any method.
	CursorParameter func(item any, name string) (any, bool)
	// Fragment is the URL fragment added to the links.
	Fragment string
	// Query holds extra query parameters added to the links.
	Query []Param
	// OnEachSide is the number of links on each side of the current page
	// (default 3).
	OnEachSide int
	// Context resolves the current page and translates the link labels.
	Context context.Context
}

// core holds what every paginator has.
type core[T any] struct {
	items      []T
	perPage    int
	path       string
	query      []Param
	fragment   string
	onEachSide int
	options    Options
	ctx        context.Context
}

func newCore[T any](items []T, perPage int, opts Options) core[T] {
	c := core[T]{items: items, perPage: perPage, path: "/", onEachSide: 3, options: opts, ctx: opts.Context}
	if c.ctx == nil {
		c.ctx = context.Background()
	}
	if opts.Path != "" {
		c.path = opts.Path
	}
	if c.path != "/" {
		c.path = strings.TrimRight(c.path, "/")
	}
	if opts.OnEachSide != 0 {
		c.onEachSide = opts.OnEachSide
	}
	c.fragment = opts.Fragment
	for _, p := range opts.Query {
		c.query = setParam(c.query, p.Key, p.Value)
	}
	return c
}

// Items returns the items of the page.
func (c *core[T]) Items() []T { return c.items }

// Count returns the number of items on the page.
func (c *core[T]) Count() int { return len(c.items) }

// IsEmpty reports whether the page has no items.
func (c *core[T]) IsEmpty() bool { return len(c.items) == 0 }

// IsNotEmpty reports whether the page has items.
func (c *core[T]) IsNotEmpty() bool { return len(c.items) > 0 }

// PerPage returns the number of items shown per page.
func (c *core[T]) PerPage() int { return c.perPage }

// Path returns the base path of the links.
func (c *core[T]) Path() string { return c.path }

// Fragment returns the URL fragment of the links.
func (c *core[T]) Fragment() string { return c.fragment }

// Query returns the extra query parameters of the links.
func (c *core[T]) Query() []Param { return c.query }

// Options returns the options the paginator was created with.
func (c *core[T]) Options() Options { return c.options }

// Context returns the paginator's context.
func (c *core[T]) Context() context.Context { return c.ctx }

func (c *core[T]) setPath(path string) { c.path = path }

func (c *core[T]) appendQuery(skip, key string, value any) {
	if key != skip {
		c.query = setParam(c.query, key, value)
	}
}

func (c *core[T]) buildURL(params []Param) string {
	sep := "?"
	if strings.Contains(c.path, "?") {
		sep = "&"
	}
	all := make([]Param, 0, len(c.query)+len(params))
	all = append(all, c.query...)
	for _, p := range params {
		all = setParam(all, p.Key, p.Value)
	}
	u := c.path + sep + buildQuery(all)
	if c.fragment != "" {
		u += "#" + c.fragment
	}
	return u
}

// --- translation ------------------------------------------------------

var translator atomic.Pointer[func(ctx context.Context, key string, replace map[string]any) string]

// SetTranslator replaces how link labels and view strings are translated;
// nil restores the default (the default translator of the translation
// package, then built-in English).
func SetTranslator(fn func(ctx context.Context, key string, replace map[string]any) string) {
	storeFn(&translator, fn)
}

var englishLines = map[string]string{
	"pagination.previous": "&laquo; Previous",
	"pagination.next":     "Next &raquo;",
}

// trans translates key, the source framework's __() in the paginators.
func trans(ctx context.Context, key string, replace map[string]any) string {
	if fn := translator.Load(); fn != nil && *fn != nil {
		return (*fn)(ctx, key, replace)
	}
	if translation.Default() != nil {
		if s := translation.T(ctx, key, translation.Args(replace)); s != key {
			return s
		}
	}
	s, ok := englishLines[key]
	if !ok {
		s = key
	}
	for k, v := range replace {
		s = strings.ReplaceAll(s, ":"+k, scalarString(v))
	}
	return s
}
