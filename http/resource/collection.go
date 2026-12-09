package resource

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/bufpool"
	"github.com/samehelhawary/golara-framework/pagination"
)

// Paginator is a paginator of T from the pagination package (or Strata's
// Paginate, SimplePaginate and CursorPaginate): a
// *pagination.LengthAware[T], *pagination.Simple[T] or
// *pagination.CursorPaginator[T].
type Paginator[T any] interface {
	Items() []T
	HasMorePages() bool
}

// CollectionResource is a resource for collections of T with its own
// output, the source framework's ResourceCollection subclass. fields
// receives the resolved items and the values, and returns the output; a
// nil fields writes the items as a list.
//
//	var UserCollection = resource.CollectionOf(UserResource, func(c *http.Ctx, data []any, users []models.User) resource.Map {
//		return resource.Map{{"data", data}, {"links", resource.Map{{"self", "link-value"}}}}
//	})
type CollectionResource[T any] struct {
	r        *Resource[T]
	fields   func(c *http.Ctx, data []any, items []T) Map
	wrap     wrapping
	with     func(c *http.Ctx) Map
	response func(c *http.Ctx)
	pageInfo func(c *http.Ctx, paginated, def Map) Map
}

// CollectionOf returns a collection resource transforming each item with
// r.
func CollectionOf[T any](r *Resource[T], fields func(c *http.Ctx, data []any, items []T) Map) *CollectionResource[T] {
	return &CollectionResource[T]{r: r, fields: fields}
}

// Wrap sets the key this collection's responses wrap their data in.
func (cr *CollectionResource[T]) Wrap(key string) *CollectionResource[T] {
	cr.wrap.key = &key
	return cr
}

// WithoutWrapping turns wrapping off for this collection.
func (cr *CollectionResource[T]) WithoutWrapping() *CollectionResource[T] { return cr.Wrap("") }

// ForceWrap wraps the data even when it already has the wrapper key.
func (cr *CollectionResource[T]) ForceWrap(on bool) *CollectionResource[T] {
	cr.wrap.force = &on
	return cr
}

// With adds top-level fields to every response of this collection.
func (cr *CollectionResource[T]) With(fn func(c *http.Ctx) Map) *CollectionResource[T] {
	cr.with = fn
	return cr
}

// WithResponse runs fn before every response of this collection is
// written.
func (cr *CollectionResource[T]) WithResponse(fn func(c *http.Ctx)) *CollectionResource[T] {
	cr.response = fn
	return cr
}

// PaginationInformation replaces the links and meta of paginated
// responses (see Resource.PaginationInformation).
func (cr *CollectionResource[T]) PaginationInformation(fn func(c *http.Ctx, paginated, def Map) Map) *CollectionResource[T] {
	cr.pageInfo = fn
	return cr
}

// Make returns the collection for items.
func (cr *CollectionResource[T]) Make(items []T) *Collection[T] {
	return &Collection[T]{cr: cr, items: items}
}

// Paginate returns the collection for a page of items: its response
// carries the source framework's pagination links and meta.
func (cr *CollectionResource[T]) Paginate(p Paginator[T]) *Collection[T] {
	return &Collection[T]{cr: cr, items: p.Items(), pager: p}
}

// Collection returns an anonymous collection of items transformed with r
// (the source framework's Resource::collection). It wraps with the global
// wrapper and r's With, response and pagination hooks.
func (r *Resource[T]) Collection(items []T) *Collection[T] {
	return r.anonymous().Make(items)
}

// Paginate returns an anonymous collection for a page of items.
func (r *Resource[T]) Paginate(p Paginator[T]) *Collection[T] {
	return r.anonymous().Paginate(p)
}

func (r *Resource[T]) anonymous() *CollectionResource[T] {
	return &CollectionResource[T]{r: r, with: r.with, response: r.response, pageInfo: r.pageInfo}
}

// Collection is a collection of resources, ready to respond. In a Map it
// is written as its resolved output, unwrapped.
type Collection[T any] struct {
	cr            *CollectionResource[T]
	items         []T
	pager         Paginator[T]
	additional    Map
	preserveQuery bool
	query         []pagination.Param
	resp          response
}

// Additional adds top-level fields to the response.
func (col *Collection[T]) Additional(m Map) *Collection[T] { col.additional = m; return col }

// Status sets the response status (default 200).
func (col *Collection[T]) Status(code int) *Collection[T] { col.resp.status = code; return col }

// Header sets a response header.
func (col *Collection[T]) Header(key, value string) *Collection[T] {
	col.resp.headers = append(col.resp.headers, [2]string{key, value})
	return col
}

// PreserveQuery adds the request's query string to the pagination links
// (the source framework's preserveQuery).
func (col *Collection[T]) PreserveQuery() *Collection[T] {
	col.preserveQuery, col.query = true, nil
	return col
}

// WithQuery adds the given query parameters to the pagination links (the
// source framework's withQuery).
func (col *Collection[T]) WithQuery(params ...pagination.Param) *Collection[T] {
	col.preserveQuery, col.query = false, params
	return col
}

// Count returns the number of items.
func (col *Collection[T]) Count() int { return len(col.items) }

// resolveItems resolves every item with the item resource.
func (col *Collection[T]) resolveItems(c *http.Ctx) ([]any, error) {
	data := make([]any, len(col.items))
	for i := range col.items {
		it := Item[T]{r: col.cr.r, m: col.items[i]}
		v, err := it.resolveData(c)
		if err != nil {
			return nil, err
		}
		data[i] = v
	}
	return data, nil
}

func (col *Collection[T]) resolveData(c *http.Ctx) (any, error) {
	data, err := col.resolveItems(c)
	if err != nil {
		return nil, err
	}
	if col.cr.fields == nil {
		return list(data), nil
	}
	return resolveMap(c, col.cr.fields(c, data, col.items))
}

// MarshalJSON writes the resolved collection, unwrapped and without
// pagination information, with a nil *http.Ctx.
func (col *Collection[T]) MarshalJSON() ([]byte, error) { return marshal(nil, col) }

// JSON returns the response body Respond writes for the request c.
func (col *Collection[T]) JSON(c *http.Ctx) ([]byte, error) {
	var b bytes.Buffer
	if err := col.writeBody(c, &b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (col *Collection[T]) writeBody(c *http.Ctx, b *bytes.Buffer) error {
	data, err := col.resolveData(c)
	if err != nil {
		return err
	}
	var extra object
	if col.pager != nil {
		if extra, err = col.paginationInformation(c, data); err != nil {
			return err
		}
	}
	out, err := wrapResponse(c, data, col.cr.wrap, col.cr.with, col.additional, extra)
	if err != nil {
		return err
	}
	return newEncoder(b).write(out)
}

// Respond writes the collection as the JSON response (status 200 unless
// set), with pagination links and meta for a page.
func (col *Collection[T]) Respond(c *http.Ctx) error {
	b := bufpool.Get()
	defer bufpool.Put(b)
	if err := col.writeBody(c, b); err != nil {
		return err
	}
	return send(c, b, col.resp.status, col.resp.headers, col.cr.response)
}

// paginationInformation returns the links and meta of the page, the
// source framework's PaginatedResourceResponse::paginationInformation.
func (col *Collection[T]) paginationInformation(c *http.Ctx, data any) (object, error) {
	paginated, err := col.paginated(data)
	if err != nil {
		return nil, err
	}
	links := object{
		{"first", fieldOr(paginated, "first_page_url")},
		{"last", fieldOr(paginated, "last_page_url")},
		{"prev", fieldOr(paginated, "prev_page_url")},
		{"next", fieldOr(paginated, "next_page_url")},
	}
	var meta object
	for _, e := range paginated {
		switch e.k {
		case "data", "first_page_url", "last_page_url", "prev_page_url", "next_page_url":
			continue
		}
		meta = append(meta, e)
	}
	def := object{{"links", links}, {"meta", meta}}
	if col.cr.pageInfo == nil {
		return def, nil
	}
	return resolveMap(c, col.cr.pageInfo(c, paginated.toMap(), Map{{"links", links.toMap()}, {"meta", meta.toMap()}}))
}

// fieldOr returns the value of key k, or nil.
func fieldOr(o object, k string) any {
	if i := o.index(k); i >= 0 {
		return o[i].v
	}
	return nil
}

// placeholder stands in for the items when a paginator encodes its
// fields: only their number matters.
type placeholder struct{}

// paginated returns the paginator's fields (the source framework's
// toArray) with data as the resolved items, after applying the query
// options.
func (col *Collection[T]) paginated(data any) (object, error) {
	var raw []byte
	var err error
	switch p := col.pager.(type) {
	case *pagination.LengthAware[T]:
		switch {
		case col.preserveQuery:
			p.WithQueryString()
		case col.query != nil:
			p.AppendsAll(col.query)
		}
		raw, err = pagination.MapLengthAware(p, func(T) placeholder { return placeholder{} }).MarshalJSON()
	case *pagination.Simple[T]:
		switch {
		case col.preserveQuery:
			p.WithQueryString()
		case col.query != nil:
			p.AppendsAll(col.query)
		}
		raw, err = pagination.MapSimple(p, func(T) placeholder { return placeholder{} }).MarshalJSON()
	case *pagination.CursorPaginator[T]:
		switch {
		case col.preserveQuery:
			p.WithQueryString()
		case col.query != nil:
			p.AppendsAll(col.query)
		}
		return cursorFields(p, data), nil
	default:
		return nil, fmt.Errorf("resource: unsupported paginator %T", col.pager)
	}
	if err != nil {
		return nil, err
	}
	fields, err := parseObject(raw)
	if err != nil {
		return nil, err
	}
	if i := fields.index("data"); i >= 0 {
		fields[i].v = data
	}
	return fields, nil
}

// cursorFields builds a cursor paginator's fields from the original
// items, which the cursors are read from.
func cursorFields[T any](p *pagination.CursorPaginator[T], data any) object {
	cursor := func(c *pagination.Cursor) any {
		if c == nil {
			return nil
		}
		return c.Encode()
	}
	url := func(c *pagination.Cursor) any {
		if c == nil {
			return nil
		}
		return p.URL(c)
	}
	next, prev := p.NextCursor(), p.PreviousCursor()
	return object{
		{"data", data},
		{"path", p.Path()},
		{"per_page", p.PerPage()},
		{"next_cursor", cursor(next)},
		{"next_page_url", url(next)},
		{"prev_cursor", cursor(prev)},
		{"prev_page_url", url(prev)},
	}
}

var _ json.Marshaler = (*Collection[int])(nil)
