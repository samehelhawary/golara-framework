package pagination

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// CursorPaginator pages by the values of the order columns instead of an
// offset, the source framework's CursorPaginator (cursorPaginate).
type CursorPaginator[T any] struct {
	core[T]
	cursor     *Cursor
	cursorName string
	parameters []string
	param      func(item any, name string) (any, bool)
	hasMore    bool
}

// NewCursorPaginator returns a paginator over items, which may hold one
// item more than perPage: that extra item only tells that there are more
// items and is dropped. cursor is the cursor of the current page (nil on
// the first page). opts.Parameters names the order columns read from the
// items to build the next and previous cursors.
func NewCursorPaginator[T any](ctx context.Context, items []T, perPage int, cursor *Cursor, opts ...Options) *CursorPaginator[T] {
	o := firstOptions(opts)
	p := &CursorPaginator[T]{core: newCore(ctx, items, perPage, o), cursor: cursor, cursorName: "cursor", parameters: o.Parameters, param: o.CursorParameter}
	if o.CursorName != "" {
		p.cursorName = o.CursorName
	}
	limit := max(perPage, 0)
	p.hasMore = len(items) > limit
	if p.hasMore {
		p.items = items[:limit]
	}
	if cursor != nil && cursor.PointsToPreviousItems() {
		p.items = slices.Clone(p.items)
		slices.Reverse(p.items)
	}
	return p
}

// Cursor returns the cursor of the current page, or nil.
func (p *CursorPaginator[T]) Cursor() *Cursor { return p.cursor }

// CursorName returns the query parameter of the cursor.
func (p *CursorPaginator[T]) CursorName() string { return p.cursorName }

// Parameters returns the order columns the cursors hold.
func (p *CursorPaginator[T]) Parameters() []string { return p.parameters }

// HasMorePages reports whether there are items after this page.
func (p *CursorPaginator[T]) HasMorePages() bool {
	return p.cursor == nil && p.hasMore ||
		p.cursor != nil && p.cursor.PointsToNextItems() && p.hasMore ||
		p.cursor != nil && p.cursor.PointsToPreviousItems()
}

// HasPages reports whether there is more than one page.
func (p *CursorPaginator[T]) HasPages() bool { return !p.OnFirstPage() || p.HasMorePages() }

// OnFirstPage reports whether this is the first page.
func (p *CursorPaginator[T]) OnFirstPage() bool {
	return p.cursor == nil || p.cursor.PointsToPreviousItems() && !p.hasMore
}

// OnLastPage reports whether this is the last page.
func (p *CursorPaginator[T]) OnLastPage() bool { return !p.HasMorePages() }

// PreviousCursor returns the cursor of the previous page, or nil.
func (p *CursorPaginator[T]) PreviousCursor() *Cursor {
	if p.cursor == nil || p.cursor.PointsToPreviousItems() && !p.hasMore || len(p.items) == 0 {
		return nil
	}
	return p.CursorForItem(p.items[0], false)
}

// NextCursor returns the cursor of the next page, or nil.
func (p *CursorPaginator[T]) NextCursor() *Cursor {
	if p.cursor == nil && !p.hasMore || p.cursor != nil && p.cursor.PointsToNextItems() && !p.hasMore || len(p.items) == 0 {
		return nil
	}
	return p.CursorForItem(p.items[len(p.items)-1], true)
}

// CursorForItem returns a cursor at item. It panics when a parameter
// cannot be read from the item, as the source framework throws.
func (p *CursorPaginator[T]) CursorForItem(item T, isNext bool) *Cursor {
	return &Cursor{params: p.ParametersForItem(item), next: isNext}
}

// ParametersForItem reads the cursor parameters from item; a dotted name
// (table.column) falls back to its last segment.
func (p *CursorPaginator[T]) ParametersForItem(item T) []Param {
	out := make([]Param, 0, len(p.parameters))
	for _, name := range p.parameters {
		if name == "" {
			continue
		}
		v := p.read(item, name)
		if v == nil {
			if i := strings.LastIndexByte(name, '.'); i >= 0 {
				v = p.read(item, name[i+1:])
			}
		}
		out = setParam(out, name, primitive(v))
	}
	return out
}

func (p *CursorPaginator[T]) read(item T, name string) any {
	if p.param != nil {
		v, _ := p.param(item, name)
		return v
	}
	switch x := any(item).(type) {
	case map[string]any:
		return x[name]
	case interface{ Get(string) (any, bool) }:
		v, _ := x.Get(name)
		return v
	case interface{ CursorParameter(string) any }:
		return x.CursorParameter(name)
	}
	panic(fmt.Sprintf("pagination: only maps, records and values with a CursorParameter method are supported when cursor paginating items (got %T); set Options.CursorParameter", item))
}

// CursorTimeLayout is how a cursor writes a time: with its fraction of a
// second and its zone, so the next page starts exactly after the item.
// Without them, a cursor on a time column repeats or skips items whose
// times have fractions, and on SQLite, which stores times as text with a
// zone, every page repeated its last item. A query reading a cursor value
// in this layout binds it as a time again (see query.Builder.CursorPaginate).
const CursorTimeLayout = "2006-01-02 15:04:05.999999999-07:00"

// CursorTime returns the time a cursor value holds, when it is a string
// in CursorTimeLayout.
func CursorTime(v any) (time.Time, bool) {
	s, ok := v.(string)
	if !ok || len(s) < len("2006-01-02 15:04:05-07:00") {
		return time.Time{}, false
	}
	t, err := time.Parse(CursorTimeLayout, s)
	return t, err == nil
}

// primitive turns time values and strings-like values into strings, the
// source framework's ensureParameterIsPrimitive; a time keeps its fraction
// and zone (CursorTimeLayout).
func primitive(v any) any {
	switch x := v.(type) {
	case time.Time:
		return x.Format(CursorTimeLayout)
	case *time.Time:
		if x == nil {
			return nil
		}
		return x.Format(CursorTimeLayout)
	case []byte:
		return string(x)
	case fmt.Stringer:
		return x.String()
	}
	return v
}

// URL returns the URL of the page at cursor (nil for the first page).
func (p *CursorPaginator[T]) URL(cursor *Cursor) string {
	var params []Param
	if cursor != nil {
		params = []Param{{Key: p.cursorName, Value: cursor.Encode()}}
	}
	return p.buildURL(params)
}

// PreviousPageURL returns the URL of the previous page, or "".
func (p *CursorPaginator[T]) PreviousPageURL() string {
	if c := p.PreviousCursor(); c != nil {
		return p.URL(c)
	}
	return ""
}

// NextPageURL returns the URL of the next page, or "".
func (p *CursorPaginator[T]) NextPageURL() string {
	if c := p.NextCursor(); c != nil {
		return p.URL(c)
	}
	return ""
}

// SetCursorName sets the query parameter of the cursor.
func (p *CursorPaginator[T]) SetCursorName(name string) *CursorPaginator[T] {
	p.cursorName = name
	return p
}

// WithPath sets the base path of the links.
func (p *CursorPaginator[T]) WithPath(path string) *CursorPaginator[T] {
	p.setPath(path)
	return p
}

// Appends adds a query parameter to the links (the cursor parameter is
// ignored).
func (p *CursorPaginator[T]) Appends(key string, value any) *CursorPaginator[T] {
	p.appendQuery(p.cursorName, key, value)
	return p
}

// AppendsAll adds query parameters to the links.
func (p *CursorPaginator[T]) AppendsAll(params []Param) *CursorPaginator[T] {
	for _, q := range params {
		p.appendQuery(p.cursorName, q.Key, q.Value)
	}
	return p
}

// WithQueryString adds the current request's query string to the links.
func (p *CursorPaginator[T]) WithQueryString() *CursorPaginator[T] {
	return p.AppendsAll(ResolveQueryString(p.ctx))
}

// WithFragment sets the URL fragment of the links.
func (p *CursorPaginator[T]) WithFragment(fragment string) *CursorPaginator[T] {
	p.fragment = fragment
	return p
}

// Through replaces every item with fn(item).
func (p *CursorPaginator[T]) Through(fn func(T) T) *CursorPaginator[T] {
	for i, it := range p.items {
		p.items[i] = fn(it)
	}
	return p
}

// MarshalJSON encodes the paginator in the source framework's toArray
// shape.
func (p *CursorPaginator[T]) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`{"data":`)
	if err := writeItems(&b, p.items); err != nil {
		return nil, err
	}
	b.WriteString(`,"path":`)
	writeJSON(&b, p.path)
	b.WriteString(`,"per_page":`)
	b.WriteString(strconv.Itoa(p.perPage))
	next, prev := p.NextCursor(), p.PreviousCursor()
	b.WriteString(`,"next_cursor":`)
	writeCursor(&b, next)
	b.WriteString(`,"next_page_url":`)
	if next == nil {
		b.WriteString("null")
	} else {
		writeJSON(&b, p.URL(next))
	}
	b.WriteString(`,"prev_cursor":`)
	writeCursor(&b, prev)
	b.WriteString(`,"prev_page_url":`)
	if prev == nil {
		b.WriteString("null")
	} else {
		writeJSON(&b, p.URL(prev))
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func writeCursor(b *bytes.Buffer, c *Cursor) {
	if c == nil {
		b.WriteString("null")
		return
	}
	writeJSON(b, c.Encode())
}

// MapCursor returns a paginator with fn applied to every item. Cursors
// are read from the new items, so they must still expose the order
// columns (or set Options.CursorParameter).
func MapCursor[T, U any](p *CursorPaginator[T], fn func(T) U) *CursorPaginator[U] {
	out, _ := MapCursorErr(p, func(t T) (U, error) { return fn(t), nil })
	return out
}

// MapCursorErr is MapCursor with a function that can fail.
func MapCursorErr[T, U any](p *CursorPaginator[T], fn func(T) (U, error)) (*CursorPaginator[U], error) {
	items, err := mapItems(p.items, fn)
	if err != nil {
		return nil, err
	}
	return &CursorPaginator[U]{core: rebase(p.core, items), cursor: p.cursor, cursorName: p.cursorName, parameters: p.parameters, param: p.param, hasMore: p.hasMore}, nil
}
