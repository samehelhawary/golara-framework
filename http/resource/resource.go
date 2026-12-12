package resource

import (
	"bytes"
	"encoding/json"
	stdhttp "net/http"
	"sync"
	"unsafe"

	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/bufpool"
	"github.com/samehelhawary/golara-framework/internal/reflectx"
)

// --- global wrapping -----------------------------------------------------------

var (
	wrapMu    sync.RWMutex
	wrapKey   = "data"
	forceWrap bool
)

// Wrap sets the key responses wrap their data in (the source framework's
// JsonResource::wrap); the default is "data". Set it at boot.
func Wrap(key string) {
	wrapMu.Lock()
	wrapKey = key
	wrapMu.Unlock()
}

// WithoutWrapping turns the wrapping off for every resource that does not
// set its own (JsonResource::withoutWrapping).
func WithoutWrapping() { Wrap("") }

// ForceWrapping wraps the data even when it already has the wrapper key
// (JsonResource::$forceWrapping).
func ForceWrapping(on bool) {
	wrapMu.Lock()
	forceWrap = on
	wrapMu.Unlock()
}

// FlushState restores the default wrapping, the JSON:API relationship
// depth and the "jsonapi" member, for tests.
func FlushState() {
	wrapMu.Lock()
	wrapKey, forceWrap = "data", false
	wrapMu.Unlock()
	flushJSONAPI()
}

func globalWrap() (string, bool) {
	wrapMu.RLock()
	defer wrapMu.RUnlock()
	return wrapKey, forceWrap
}

// wrapping is the wrapper configuration of a resource or collection.
type wrapping struct {
	key   *string
	force *bool
}

func (w wrapping) resolve() (string, bool) {
	key, force := globalWrap()
	if w.key != nil {
		key = *w.key
	}
	if w.force != nil {
		force = *w.force
	}
	return key, force
}

// --- resources ---------------------------------------------------------------------

// Resource transforms values of type T (usually models) into JSON
// responses: the source framework's JsonResource. Define one per type at
// package level and configure it there:
//
//	var UserResource = resource.Of(func(c *http.Ctx, u models.User) resource.Map {
//		return resource.Map{
//			{"id", u.ID},
//			{"name", u.Name},
//			{"posts", resource.WhenLoaded(&u, "posts", func() any { return PostResource.Collection(u.Posts) })},
//		}
//	})
//
//	func show(c *http.Ctx) error {
//		u, err := strata.FindOrFail[models.User](c.Context(), c.Param("id"))
//		if err != nil {
//			return err
//		}
//		return UserResource.Make(u).Respond(c)
//	}
//
// The configuration methods change the resource and return it; call them
// before the resource is used.
type Resource[T any] struct {
	fn       func(c *http.Ctx, m T) Map
	wrap     wrapping
	with     func(c *http.Ctx) Map
	response func(c *http.Ctx)
	pageInfo func(c *http.Ctx, paginated, def Map) Map
}

// Of returns a resource that transforms values with fn. A nil fn writes
// each value as json.Marshal does: a model's own serialization, the
// source framework's default toArray.
func Of[T any](fn func(c *http.Ctx, m T) Map) *Resource[T] { return &Resource[T]{fn: fn} }

// Wrap sets the key this resource's responses wrap their data in,
// overriding the global key ("" turns wrapping off).
func (r *Resource[T]) Wrap(key string) *Resource[T] { r.wrap.key = &key; return r }

// WithoutWrapping turns wrapping off for this resource.
func (r *Resource[T]) WithoutWrapping() *Resource[T] { return r.Wrap("") }

// ForceWrap wraps the data even when it already has the wrapper key.
func (r *Resource[T]) ForceWrap(on bool) *Resource[T] { r.wrap.force = &on; return r }

// With adds top-level fields to every response of this resource (the
// source framework's with()).
func (r *Resource[T]) With(fn func(c *http.Ctx) Map) *Resource[T] { r.with = fn; return r }

// WithResponse runs fn before every response of this resource is written,
// to set headers or the status (the source framework's withResponse).
func (r *Resource[T]) WithResponse(fn func(c *http.Ctx)) *Resource[T] { r.response = fn; return r }

// PaginationInformation replaces the links and meta of this resource's
// paginated collections (the source framework's paginationInformation):
// fn receives the paginator's fields and the default links and meta, and
// returns the fields to add.
func (r *Resource[T]) PaginationInformation(fn func(c *http.Ctx, paginated, def Map) Map) *Resource[T] {
	r.pageInfo = fn
	return r
}

// Make returns the resource for m, ready to respond; a nil model pointer
// is written as null.
func (r *Resource[T]) Make(m T) *Item[T] { return &Item[T]{r: r, m: m, null: isNilValue(m)} }

// MakePtr returns the resource for *m, for a resource of non-pointer
// values; a nil m is written as null.
func (r *Resource[T]) MakePtr(m *T) *Item[T] {
	if m == nil {
		return &Item[T]{r: r, null: true}
	}
	return r.Make(*m)
}

// Item is a resource for one value, the source framework's JsonResource
// instance. Respond writes it; in a Map, it is written unwrapped.
type Item[T any] struct {
	r          *Resource[T]
	m          T
	null       bool
	additional Map
	resp       response
}

// response holds the per-response settings of an item or collection.
type response struct {
	status  int
	headers [][2]string
}

// Additional adds top-level fields to the response (the source
// framework's additional()).
func (it *Item[T]) Additional(m Map) *Item[T] { it.additional = m; return it }

// Status sets the response status, replacing the computed one (201 for a
// model that was just created, else 200).
func (it *Item[T]) Status(code int) *Item[T] { it.resp.status = code; return it }

// Header sets a response header.
func (it *Item[T]) Header(key, value string) *Item[T] {
	it.resp.headers = append(it.resp.headers, [2]string{key, value})
	return it
}

func (it *Item[T]) resolveData(c *http.Ctx) (any, error) {
	if it.null {
		return nil, nil
	}
	if it.r.fn == nil {
		b, err := json.Marshal(it.m)
		if err != nil {
			return nil, err
		}
		return rawValue(b)
	}
	return resolveMap(c, it.r.fn(c, it.m))
}

// MarshalJSON writes the resolved resource, unwrapped (the source
// framework's jsonSerialize), with a nil *http.Ctx.
func (it *Item[T]) MarshalJSON() ([]byte, error) { return marshal(nil, it) }

// JSON returns the response body Respond writes for the request c.
func (it *Item[T]) JSON(c *http.Ctx) ([]byte, error) {
	var b bytes.Buffer
	if err := it.writeBody(c, &b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (it *Item[T]) writeBody(c *http.Ctx, b *bytes.Buffer) error {
	data, err := it.resolveData(c)
	if err != nil {
		return err
	}
	out, err := wrapResponse(c, data, it.r.wrap, it.r.with, it.additional, nil)
	if err != nil {
		return err
	}
	return newEncoder(b).write(out)
}

// Respond writes the resource as the JSON response: wrapped, with the
// resource's With fields and the Additional ones, status 201 when the
// model was just created (else 200).
func (it *Item[T]) Respond(c *http.Ctx) error {
	b := bufpool.Get()
	defer bufpool.Put(b)
	if err := it.writeBody(c, b); err != nil {
		return err
	}
	status := it.resp.status
	if status == 0 && !it.null && recentlyCreated(it.m) {
		status = stdhttp.StatusCreated
	}
	return send(c, b, status, it.resp.headers, it.r.response)
}

// stateful is implemented by pointers to models (through the embedded
// strata.Model).
type stateful interface{ StrataState() *strata.State }

// recentlyCreated reports whether the value is a model pointer inserted
// by its last save.
func recentlyCreated(m any) (created bool) {
	s, ok := m.(stateful)
	if !ok {
		return false
	}
	// A nil model pointer counts as not created. It is checked first:
	// calling the promoted method through it faults in hardware, which on
	// Windows can abort the process instead of panicking.
	if (*[2]unsafe.Pointer)(unsafe.Pointer(&s))[1] == nil {
		return false
	}
	defer func() {
		if recover() != nil {
			created = false
		}
	}()
	return s.StrataState().WasRecentlyCreated()
}

// isNilValue reports whether v is nil or a nil pointer, map, slice or
// func.
func isNilValue(v any) bool { return reflectx.IsNil(v) }

// send writes a prepared body.
func send(c *http.Ctx, b *bytes.Buffer, status int, headers [][2]string, hook func(*http.Ctx)) error {
	for _, h := range headers {
		c.SetHeader(h[0], h[1])
	}
	if hook != nil {
		hook(c)
	}
	return c.Blob(status, "application/json", b.Bytes())
}

// marshal writes a resolved value for MarshalJSON.
func marshal(c *http.Ctx, r resolver) ([]byte, error) {
	data, err := r.resolveData(c)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := newEncoder(&b).write(data); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// hasKey reports whether resolved data is an object with key k.
func hasKey(data any, k string) bool {
	o, ok := data.(object)
	return ok && o.index(k) >= 0
}

// wrapResponse builds the response body, the source framework's
// ResourceResponse::wrap: the data wrapped in the wrapper key unless it
// already has that key (or the wrapping is forced), then the with fields
// and the additional ones merged recursively. extra holds fields that
// come first (pagination links and meta).
func wrapResponse(c *http.Ctx, data any, w wrapping, with func(*http.Ctx) Map, additional Map, extra object) (any, error) {
	withObj := extra
	if with != nil {
		o, err := resolveMap(c, with(c))
		if err != nil {
			return nil, err
		}
		withObj = mergeRecursive(withObj, o)
	}
	addObj, err := resolveMap(c, additional)
	if err != nil {
		return nil, err
	}
	key, force := w.resolve()
	switch {
	case force && key != "":
		data = object{{key, data}}
	case !force && key != "" && !hasKey(data, key):
		data = object{{key, data}}
	case (len(withObj) > 0 || len(addObj) > 0) && (key == "" || !hasKey(data, key)):
		if key == "" {
			key = "data"
		}
		data = object{{key, data}}
	}
	if len(withObj) == 0 && len(addObj) == 0 {
		return data, nil
	}
	o, ok := data.(object)
	if !ok {
		// Data that is not an object cannot take extra fields; it was
		// wrapped above whenever there are some.
		return data, nil
	}
	return mergeRecursive(mergeRecursive(o, withObj), addObj), nil
}
