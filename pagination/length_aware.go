package pagination

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"

	"github.com/samehelhawary/golara-framework/internal/pagination/views"
)

// PageURL is a page number and its URL.
type PageURL = views.PageURL

// Element is one element of the page links: either the "..." separator
// (Dots) or a run of pages.
type Element = views.Element

// Link is one entry of the JSON "links" list.
type Link struct {
	URL    string // "" encodes as null
	Label  string
	Page   int // 0 encodes as null
	Active bool
	// Separator marks the "..." entry, which has no "page" key.
	Separator bool
}

// MarshalJSON encodes the link in the source framework's key order.
func (l Link) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`{"url":`)
	writeNullableString(&b, l.URL)
	b.WriteString(`,"label":`)
	writeJSON(&b, l.Label)
	if !l.Separator {
		b.WriteString(`,"page":`)
		writeNullableInt(&b, l.Page)
	}
	b.WriteString(`,"active":`)
	b.WriteString(strconv.FormatBool(l.Active))
	b.WriteByte('}')
	return b.Bytes(), nil
}

// LengthAware is a paginator that knows the total number of items, the
// source framework's LengthAwarePaginator.
type LengthAware[T any] struct {
	core[T]
	total       int
	lastPage    int
	currentPage int
	pageName    string
}

// NewLengthAware returns a paginator over the items of one page. A
// currentPage below 1 is resolved from the request in ctx (and
// falls back to 1).
func NewLengthAware[T any](ctx context.Context, items []T, total, perPage, currentPage int, opts ...Options) *LengthAware[T] {
	o := firstOptions(opts)
	p := &LengthAware[T]{core: newCore(ctx, items, perPage, o), total: total, pageName: pageNameOf(o)}
	p.lastPage = max(ceilDiv(total, max(perPage, 1)), 1)
	p.currentPage = resolvePage(p.ctx, currentPage, p.pageName)
	return p
}

func firstOptions(opts []Options) Options {
	if len(opts) > 0 {
		return opts[0]
	}
	return Options{}
}

func pageNameOf(o Options) string {
	if o.PageName != "" {
		return o.PageName
	}
	return "page"
}

func ceilDiv(a, b int) int {
	if a <= 0 {
		return 0
	}
	return (a + b - 1) / b
}

func resolvePage(ctx context.Context, page int, pageName string) int {
	if page < 1 {
		page = ResolveCurrentPage(ctx, pageName)
	}
	if page < 1 {
		return 1
	}
	return page
}

// Total returns the total number of items.
func (p *LengthAware[T]) Total() int { return p.total }

// LastPage returns the number of the last page.
func (p *LengthAware[T]) LastPage() int { return p.lastPage }

// CurrentPage returns the current page number.
func (p *LengthAware[T]) CurrentPage() int { return p.currentPage }

// PageName returns the query parameter of the page.
func (p *LengthAware[T]) PageName() string { return p.pageName }

// HasMorePages reports whether there are pages after the current one.
func (p *LengthAware[T]) HasMorePages() bool { return p.currentPage < p.lastPage }

// HasPages reports whether there is more than one page.
func (p *LengthAware[T]) HasPages() bool { return p.currentPage != 1 || p.HasMorePages() }

// OnFirstPage reports whether the current page is the first.
func (p *LengthAware[T]) OnFirstPage() bool { return p.currentPage <= 1 }

// OnLastPage reports whether the current page is the last.
func (p *LengthAware[T]) OnLastPage() bool { return !p.HasMorePages() }

// FirstItem returns the number of the first item on the page, or 0 when
// the page is empty.
func (p *LengthAware[T]) FirstItem() int { return firstItem(p.currentPage, p.perPage, len(p.items)) }

// LastItem returns the number of the last item on the page, or 0.
func (p *LengthAware[T]) LastItem() int { return lastItem(p.FirstItem(), len(p.items)) }

func firstItem(page, perPage, n int) int {
	if n == 0 {
		return 0
	}
	return (page-1)*perPage + 1
}

func lastItem(first, n int) int {
	if n == 0 {
		return 0
	}
	return first + n - 1
}

// URL returns the URL of a page (pages below 1 are page 1).
func (p *LengthAware[T]) URL(page int) string {
	return p.buildURL([]Param{{Key: p.pageName, Value: max(page, 1)}})
}

// PreviousPageURL returns the URL of the previous page, or "".
func (p *LengthAware[T]) PreviousPageURL() string {
	if p.currentPage > 1 {
		return p.URL(p.currentPage - 1)
	}
	return ""
}

// NextPageURL returns the URL of the next page, or "".
func (p *LengthAware[T]) NextPageURL() string {
	if p.HasMorePages() {
		return p.URL(p.currentPage + 1)
	}
	return ""
}

// GetURLRange returns the URLs of the pages from start to end.
func (p *LengthAware[T]) GetURLRange(start, end int) []PageURL { return urlRange(p.URL, start, end) }

func urlRange(url func(int) string, start, end int) []PageURL {
	step := 1
	if start > end {
		step = -1
	}
	out := make([]PageURL, 0, abs(end-start)+1)
	for i := start; ; i += step {
		out = append(out, PageURL{Page: i, URL: url(i)})
		if i == end {
			break
		}
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// OnEachSideCount returns the number of links on each side of the current
// page.
func (p *LengthAware[T]) OnEachSideCount() int { return p.onEachSide }

// OnEachSide sets the number of links on each side of the current page.
func (p *LengthAware[T]) OnEachSide(n int) *LengthAware[T] {
	p.onEachSide = n
	return p
}

// SetPageName sets the query parameter of the page.
func (p *LengthAware[T]) SetPageName(name string) *LengthAware[T] {
	p.pageName = name
	return p
}

// WithPath sets the base path of the links.
func (p *LengthAware[T]) WithPath(path string) *LengthAware[T] {
	p.setPath(path)
	return p
}

// Appends adds a query parameter to the links (the page parameter is
// ignored).
func (p *LengthAware[T]) Appends(key string, value any) *LengthAware[T] {
	p.appendQuery(p.pageName, key, value)
	return p
}

// AppendsAll adds query parameters to the links.
func (p *LengthAware[T]) AppendsAll(params []Param) *LengthAware[T] {
	for _, q := range params {
		p.appendQuery(p.pageName, q.Key, q.Value)
	}
	return p
}

// WithQueryString adds the current request's query string to the links.
func (p *LengthAware[T]) WithQueryString() *LengthAware[T] {
	return p.AppendsAll(ResolveQueryString(p.ctx))
}

// WithFragment sets the URL fragment of the links.
func (p *LengthAware[T]) WithFragment(fragment string) *LengthAware[T] {
	p.fragment = fragment
	return p
}

// Through replaces every item with fn(item).
func (p *LengthAware[T]) Through(fn func(T) T) *LengthAware[T] {
	for i, it := range p.items {
		p.items[i] = fn(it)
	}
	return p
}

// Window returns the page link window, the source framework's UrlWindow.
func (p *LengthAware[T]) Window() Window { return MakeWindow(p) }

// Elements returns the page links: the first pages, "...", the pages
// around the current one, "..." and the last pages, as needed.
func (p *LengthAware[T]) Elements() []Element {
	w := p.Window()
	var out []Element
	add := func(pages []PageURL) {
		if len(pages) > 0 {
			out = append(out, Element{Pages: pages})
		}
	}
	add(w.First)
	if w.Slider != nil {
		out = append(out, Element{Dots: true})
	}
	add(w.Slider)
	if w.Last != nil {
		out = append(out, Element{Dots: true})
	}
	add(w.Last)
	return out
}

// LinkCollection returns the JSON "links": previous, the page links and
// next.
func (p *LengthAware[T]) LinkCollection() []Link {
	prev := Link{URL: p.PreviousPageURL(), Label: trans(p.ctx, "pagination.previous", nil)}
	if p.currentPage > 1 {
		prev.Page = p.currentPage - 1
	}
	links := []Link{prev}
	for _, e := range p.Elements() {
		if e.Dots {
			links = append(links, Link{Label: "...", Separator: true})
			continue
		}
		for _, pu := range e.Pages {
			links = append(links, Link{URL: pu.URL, Label: strconv.Itoa(pu.Page), Page: pu.Page, Active: pu.Page == p.currentPage})
		}
	}
	next := Link{URL: p.NextPageURL(), Label: trans(p.ctx, "pagination.next", nil)}
	if p.HasMorePages() {
		next.Page = p.currentPage + 1
	}
	return append(links, next)
}

// MarshalJSON encodes the paginator in the source framework's toArray
// shape.
func (p *LengthAware[T]) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`{"current_page":`)
	b.WriteString(strconv.Itoa(p.currentPage))
	b.WriteString(`,"data":`)
	if err := writeItems(&b, p.items); err != nil {
		return nil, err
	}
	b.WriteString(`,"first_page_url":`)
	writeJSON(&b, p.URL(1))
	b.WriteString(`,"from":`)
	writeNullableInt(&b, p.FirstItem())
	b.WriteString(`,"last_page":`)
	b.WriteString(strconv.Itoa(p.lastPage))
	b.WriteString(`,"last_page_url":`)
	writeJSON(&b, p.URL(p.lastPage))
	b.WriteString(`,"links":`)
	links, err := marshal(p.LinkCollection())
	if err != nil {
		return nil, err
	}
	b.Write(links)
	b.WriteString(`,"next_page_url":`)
	writeNullableString(&b, p.NextPageURL())
	b.WriteString(`,"path":`)
	writeJSON(&b, p.path)
	b.WriteString(`,"per_page":`)
	b.WriteString(strconv.Itoa(p.perPage))
	b.WriteString(`,"prev_page_url":`)
	writeNullableString(&b, p.PreviousPageURL())
	b.WriteString(`,"to":`)
	writeNullableInt(&b, p.LastItem())
	b.WriteString(`,"total":`)
	b.WriteString(strconv.Itoa(p.total))
	b.WriteByte('}')
	return b.Bytes(), nil
}

// MapLengthAware returns a paginator with fn applied to every item, for
// type-changing transformations (Through keeps the type).
func MapLengthAware[T, U any](p *LengthAware[T], fn func(T) U) *LengthAware[U] {
	out, _ := MapLengthAwareErr(p, func(t T) (U, error) { return fn(t), nil })
	return out
}

// MapLengthAwareErr is MapLengthAware with a function that can fail.
func MapLengthAwareErr[T, U any](p *LengthAware[T], fn func(T) (U, error)) (*LengthAware[U], error) {
	items, err := mapItems(p.items, fn)
	if err != nil {
		return nil, err
	}
	return &LengthAware[U]{core: rebase(p.core, items), total: p.total, lastPage: p.lastPage, currentPage: p.currentPage, pageName: p.pageName}, nil
}

func mapItems[T, U any](items []T, fn func(T) (U, error)) ([]U, error) {
	out := make([]U, len(items))
	for i, it := range items {
		u, err := fn(it)
		if err != nil {
			return nil, err
		}
		out[i] = u
	}
	return out, nil
}

func rebase[T, U any](c core[T], items []U) core[U] {
	return core[U]{items: items, perPage: c.perPage, path: c.path, query: c.query, fragment: c.fragment, onEachSide: c.onEachSide, options: c.options, ctx: c.ctx}
}

// --- JSON helpers -------------------------------------------------------

func writeItems[T any](b *bytes.Buffer, items []T) error {
	if items == nil {
		items = []T{}
	}
	data, err := marshal(items)
	if err != nil {
		return err
	}
	b.Write(data)
	return nil
}

// marshal is json.Marshal without HTML escaping, so URLs keep their "&".
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func writeJSON(b *bytes.Buffer, s string) {
	data, _ := marshal(s)
	b.Write(data)
}

func writeNullableString(b *bytes.Buffer, s string) {
	if s == "" {
		b.WriteString("null")
		return
	}
	writeJSON(b, s)
}

func writeNullableInt(b *bytes.Buffer, n int) {
	if n == 0 {
		b.WriteString("null")
		return
	}
	b.WriteString(strconv.Itoa(n))
}
