package pagination

import (
	"bytes"
	"context"
	"strconv"
)

// Simple is a paginator without a total: it only knows whether there is a
// next page, the source framework's Paginator (simplePaginate).
type Simple[T any] struct {
	core[T]
	currentPage int
	pageName    string
	hasMore     bool
}

// NewSimple returns a paginator over items, which may hold one item more
// than perPage: that extra item only tells that there is a next page and
// is dropped. A currentPage below 1 is resolved from the request in
// ctx.
func NewSimple[T any](ctx context.Context, items []T, perPage, currentPage int, opts ...Options) *Simple[T] {
	o := firstOptions(opts)
	p := &Simple[T]{core: newCore(ctx, items, perPage, o), pageName: pageNameOf(o)}
	p.currentPage = resolvePage(p.ctx, currentPage, p.pageName)
	limit := max(perPage, 0)
	p.hasMore = len(items) > limit
	if p.hasMore {
		p.items = items[:limit]
	}
	return p
}

// CurrentPage returns the current page number.
func (p *Simple[T]) CurrentPage() int { return p.currentPage }

// PageName returns the query parameter of the page.
func (p *Simple[T]) PageName() string { return p.pageName }

// HasMorePages reports whether there is a next page.
func (p *Simple[T]) HasMorePages() bool { return p.hasMore }

// HasMorePagesWhen sets whether there is a next page.
func (p *Simple[T]) HasMorePagesWhen(hasMore bool) *Simple[T] {
	p.hasMore = hasMore
	return p
}

// HasPages reports whether there is more than one page.
func (p *Simple[T]) HasPages() bool { return p.currentPage != 1 || p.hasMore }

// OnFirstPage reports whether the current page is the first.
func (p *Simple[T]) OnFirstPage() bool { return p.currentPage <= 1 }

// OnLastPage reports whether the current page is the last.
func (p *Simple[T]) OnLastPage() bool { return !p.hasMore }

// FirstItem returns the number of the first item on the page, or 0.
func (p *Simple[T]) FirstItem() int { return firstItem(p.currentPage, p.perPage, len(p.items)) }

// LastItem returns the number of the last item on the page, or 0.
func (p *Simple[T]) LastItem() int { return lastItem(p.FirstItem(), len(p.items)) }

// URL returns the URL of a page (pages below 1 are page 1).
func (p *Simple[T]) URL(page int) string {
	return p.buildURL([]Param{{Key: p.pageName, Value: max(page, 1)}})
}

// GetURLRange returns the URLs of the pages from start to end.
func (p *Simple[T]) GetURLRange(start, end int) []PageURL { return urlRange(p.URL, start, end) }

// PreviousPageURL returns the URL of the previous page, or "".
func (p *Simple[T]) PreviousPageURL() string {
	if p.currentPage > 1 {
		return p.URL(p.currentPage - 1)
	}
	return ""
}

// NextPageURL returns the URL of the next page, or "".
func (p *Simple[T]) NextPageURL() string {
	if p.hasMore {
		return p.URL(p.currentPage + 1)
	}
	return ""
}

// SetPageName sets the query parameter of the page.
func (p *Simple[T]) SetPageName(name string) *Simple[T] {
	p.pageName = name
	return p
}

// WithPath sets the base path of the links.
func (p *Simple[T]) WithPath(path string) *Simple[T] {
	p.setPath(path)
	return p
}

// Appends adds a query parameter to the links (the page parameter is
// ignored).
func (p *Simple[T]) Appends(key string, value any) *Simple[T] {
	p.appendQuery(p.pageName, key, value)
	return p
}

// AppendsAll adds query parameters to the links.
func (p *Simple[T]) AppendsAll(params []Param) *Simple[T] {
	for _, q := range params {
		p.appendQuery(p.pageName, q.Key, q.Value)
	}
	return p
}

// WithQueryString adds the current request's query string to the links.
func (p *Simple[T]) WithQueryString() *Simple[T] { return p.AppendsAll(ResolveQueryString(p.ctx)) }

// WithFragment sets the URL fragment of the links.
func (p *Simple[T]) WithFragment(fragment string) *Simple[T] {
	p.fragment = fragment
	return p
}

// Through replaces every item with fn(item).
func (p *Simple[T]) Through(fn func(T) T) *Simple[T] {
	for i, it := range p.items {
		p.items[i] = fn(it)
	}
	return p
}

// MarshalJSON encodes the paginator in the source framework's toArray
// shape.
func (p *Simple[T]) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`{"current_page":`)
	b.WriteString(strconv.Itoa(p.currentPage))
	b.WriteString(`,"current_page_url":`)
	writeJSON(&b, p.URL(p.currentPage))
	b.WriteString(`,"data":`)
	if err := writeItems(&b, p.items); err != nil {
		return nil, err
	}
	b.WriteString(`,"first_page_url":`)
	writeJSON(&b, p.URL(1))
	b.WriteString(`,"from":`)
	writeNullableInt(&b, p.FirstItem())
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
	b.WriteByte('}')
	return b.Bytes(), nil
}

// MapSimple returns a paginator with fn applied to every item.
func MapSimple[T, U any](p *Simple[T], fn func(T) U) *Simple[U] {
	out, _ := MapSimpleErr(p, func(t T) (U, error) { return fn(t), nil })
	return out
}

// MapSimpleErr is MapSimple with a function that can fail.
func MapSimpleErr[T, U any](p *Simple[T], fn func(T) (U, error)) (*Simple[U], error) {
	items, err := mapItems(p.items, fn)
	if err != nil {
		return nil, err
	}
	return &Simple[U]{core: rebase(p.core, items), currentPage: p.currentPage, pageName: p.pageName, hasMore: p.hasMore}, nil
}
