package resource

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/bufpool"
	"github.com/samehelhawary/golara-framework/pagination"
	"github.com/samehelhawary/golara-framework/support/str"
)

// JSONAPIContentType is the content type of JSON:API responses.
const JSONAPIContentType = "application/vnd.api+json"

// defaultRelationshipDepth is the default maximum relationship depth.
const defaultRelationshipDepth = 5

var (
	jsonAPIMu    sync.RWMutex
	maxDepth     = defaultRelationshipDepth
	jsonAPIInfo  object
	jsonAPIByTyp = map[any]any{} // (*T)(nil) → *JSONAPIResource[T]
)

// MaxRelationshipDepth sets how deep include paths may nest (the source
// framework's JsonApiResource::maxRelationshipDepth; default 5, negative
// counts as 0). Set it at boot.
func MaxRelationshipDepth(depth int) {
	jsonAPIMu.Lock()
	maxDepth = max(0, depth)
	jsonAPIMu.Unlock()
}

// RelationshipDepth returns the maximum relationship depth.
func RelationshipDepth() int {
	jsonAPIMu.RLock()
	defer jsonAPIMu.RUnlock()
	return maxDepth
}

// JSONAPIInfo is the top-level "jsonapi" member of JSON:API responses.
type JSONAPIInfo struct {
	Version string
	Ext     []string
	Profile []string
	Meta    Map
}

// ConfigureJSONAPI sets the "jsonapi" member every JSON:API response
// carries (the source framework's JsonApiResource::configure); empty
// fields are left out, and an empty JSONAPIInfo removes the member. Set
// it at boot.
func ConfigureJSONAPI(info JSONAPIInfo) {
	var o object
	if info.Version != "" {
		o = append(o, kv{"version", info.Version})
	}
	if len(info.Ext) > 0 {
		o = append(o, kv{"ext", info.Ext})
	}
	if len(info.Profile) > 0 {
		o = append(o, kv{"profile", info.Profile})
	}
	if len(info.Meta) > 0 {
		m, err := resolveMap(nil, info.Meta)
		if err == nil && len(m) > 0 {
			o = append(o, kv{"meta", m})
		}
	}
	jsonAPIMu.Lock()
	jsonAPIInfo = o
	jsonAPIMu.Unlock()
}

func jsonAPIInformation() object {
	jsonAPIMu.RLock()
	defer jsonAPIMu.RUnlock()
	return jsonAPIInfo
}

func flushJSONAPI() {
	jsonAPIMu.Lock()
	maxDepth, jsonAPIInfo = defaultRelationshipDepth, nil
	jsonAPIMu.Unlock()
}

// UseJSONAPIResource makes res the resource of T's related models that a
// relationship gives no resource for (the source framework's UseResource
// attribute on a model). Set it at boot.
func UseJSONAPIResource[T any](res *JSONAPIResource[T]) {
	jsonAPIMu.Lock()
	jsonAPIByTyp[(*T)(nil)] = res
	jsonAPIMu.Unlock()
}

// JSONAPIResourceFor returns the resource UseJSONAPIResource set for T,
// or a default one: the model's serialized attributes, its key as the ID
// and its morph alias, or else its plural snake-case name, as the type.
func JSONAPIResourceFor[T any]() *JSONAPIResource[T] {
	jsonAPIMu.RLock()
	res, ok := jsonAPIByTyp[(*T)(nil)].(*JSONAPIResource[T])
	jsonAPIMu.RUnlock()
	if ok {
		return res
	}
	return JSONAPI[T](nil)
}

// IdentificationError is returned when a resource object has no ID or
// type: the resource sets none and its value is not a Strata model (the
// source framework's ResourceIdentificationException).
type IdentificationError struct {
	What     string // "ID" or "type"
	Resource string // the resource's Go type
}

func (e *IdentificationError) Error() string {
	return fmt.Sprintf("Unable to resolve resource object %s for [%s].", e.What, e.Resource)
}

// JSONAPIResource transforms values of type T (usually Strata models)
// into JSON:API documents: the source framework's JsonApiResource.
//
//	var PostResource = resource.JSONAPI(func(c *http.Ctx, p *models.Post) resource.Map {
//		return resource.Map{{"title", p.Title}, {"content", p.Content}}
//	})
//
//	func init() {
//		PostResource.Relationships(
//			resource.Rel(models.PostRel.Author, AuthorResource),
//			resource.Rel(models.PostRel.Comments),
//		)
//	}
//
//	return PostResource.Make(post).Respond(c)
//	return PostResource.Paginate(page).Respond(c)
//
// A resource object has the value's ID and type, its attributes (cut to
// the fieldset of the request's fields[type]), the identifiers of the
// relationships the request includes (include=author,comments.commenter)
// and its links and meta. The included relationships' resource objects
// go in the top-level "included" member, once per type and ID, loading
// what is missing with one query per relation. Responses are wrapped in
// "data", whatever the global wrapping, and have the JSON:API content
// type.
//
// Configure relationships in an init function when resources refer to
// each other, so their package variables do not depend on one another.
type JSONAPIResource[T any] struct {
	attrs     func(c *http.Ctx, m *T) Map
	attrNames []string
	typ       string
	typeFn    func(c *http.Ctx, m *T) string
	idFn      func(c *http.Ctx, m *T) string
	rels      []JSONAPIRelationship[T]
	links     func(c *http.Ctx, m *T) Map
	meta      func(c *http.Ctx, m *T) Map
}

// JSONAPI returns a JSON:API resource whose attributes are those attrs
// returns (the source framework's toAttributes). A nil attrs gives the
// model's serialized attributes (its toArray), or the value's JSON
// encoding for other types. Values in the Map may be Missing, merges,
// and func() any or func(*http.Ctx) any, called only when their field is
// in the fieldset.
func JSONAPI[T any](attrs func(c *http.Ctx, m *T) Map) *JSONAPIResource[T] {
	return &JSONAPIResource[T]{attrs: attrs}
}

// AttributeNames makes the attributes the model's attributes of these
// names, in this order (the source framework's $attributes list).
func (r *JSONAPIResource[T]) AttributeNames(names ...string) *JSONAPIResource[T] {
	r.attrNames = names
	return r
}

// Type sets the resource objects' type (the source framework's toType).
// Without it, a model's type is its morph alias, or else its name, snake
// case and plural: "posts" for Post, "blog_posts" for BlogPost.
func (r *JSONAPIResource[T]) Type(t string) *JSONAPIResource[T] { r.typ = t; return r }

// TypeFunc computes the type of each resource object.
func (r *JSONAPIResource[T]) TypeFunc(fn func(c *http.Ctx, m *T) string) *JSONAPIResource[T] {
	r.typeFn = fn
	return r
}

// ID sets how each resource object's ID is computed (the source
// framework's toId); without it, a model's ID is its key.
func (r *JSONAPIResource[T]) ID(fn func(c *http.Ctx, m *T) string) *JSONAPIResource[T] {
	r.idFn = fn
	return r
}

// Relationships sets the relationships a request can include (the source
// framework's toRelationships), in the order their identifiers appear.
func (r *JSONAPIResource[T]) Relationships(rels ...JSONAPIRelationship[T]) *JSONAPIResource[T] {
	r.rels = rels
	return r
}

// Links sets each resource object's links (the source framework's
// toLinks).
func (r *JSONAPIResource[T]) Links(fn func(c *http.Ctx, m *T) Map) *JSONAPIResource[T] {
	r.links = fn
	return r
}

// Meta sets each resource object's meta information (the source
// framework's toMeta).
func (r *JSONAPIResource[T]) Meta(fn func(c *http.Ctx, m *T) Map) *JSONAPIResource[T] {
	r.meta = fn
	return r
}

// Make returns the resource for m, ready to respond.
func (r *JSONAPIResource[T]) Make(m T) *JSONAPIItem[T] {
	return &JSONAPIItem[T]{r: r, m: &m, usesQuery: true}
}

// MakePtr returns the resource for *m, keeping m's identity; a nil m is
// written as null data.
func (r *JSONAPIResource[T]) MakePtr(m *T) *JSONAPIItem[T] {
	return &JSONAPIItem[T]{r: r, m: m, usesQuery: true}
}

// Collection returns the collection of items, ready to respond.
func (r *JSONAPIResource[T]) Collection(items []T) *JSONAPICollection[T] {
	return &JSONAPICollection[T]{r: r, items: items}
}

// Paginate returns the collection of a page of items: its response
// carries the pagination links and meta.
func (r *JSONAPIResource[T]) Paginate(p Paginator[T]) *JSONAPICollection[T] {
	return &JSONAPICollection[T]{r: r, items: p.Items(), pager: p}
}

// isModel reports whether T is a registered Strata model.
func isModel[T any]() bool {
	_, err := strata.MetaOf[T]()
	return err == nil
}

// --- relationships ----------------------------------------------------------------

// JSONAPIRelationship is a relationship of a JSON:API resource of P:
// build one with Rel, RelMany or RelOne.
type JSONAPIRelationship[P any] interface {
	relationshipName() string
	// load returns the Strata relation to load before resolving, or nil.
	load() any
	// paths returns the eager-load paths for the nested includes, below
	// this relationship's own.
	paths(r *JSONAPIRequest, nested []string) []string
	resolve(n *apiNode[P], r *JSONAPIRequest) (object, error)
}

// Relationship is a relationship of a resource of P to resources of R.
type Relationship[P, R any] struct {
	name   string
	rel    *strata.Relation[P, R]
	res    *JSONAPIResource[R]
	many   func(c *http.Ctx, p *P) []*R
	one    func(c *http.Ctx, p *P) *R
	unique bool
}

// Rel returns the relationship of a Strata relation, named after it. Its
// related models use res, else the resource UseJSONAPIResource set for R,
// else a default one.
func Rel[P, R any](rel *strata.Relation[P, R], res ...*JSONAPIResource[R]) *Relationship[P, R] {
	out := &Relationship[P, R]{name: rel.Name, rel: rel, unique: !pivotRelation(rel.Kind)}
	if len(res) > 0 {
		out.res = res[0]
	}
	return out
}

// RelMany returns a to-many relationship whose related values fn returns.
// Pointers into the model's loaded relation keep their identity.
func RelMany[P, R any](name string, res *JSONAPIResource[R], fn func(c *http.Ctx, p *P) []*R) *Relationship[P, R] {
	return &Relationship[P, R]{name: name, res: res, many: fn, unique: true}
}

// RelOne returns a to-one relationship whose related value fn returns
// (nil for none).
func RelOne[P, R any](name string, res *JSONAPIResource[R], fn func(c *http.Ctx, p *P) *R) *Relationship[P, R] {
	return &Relationship[P, R]{name: name, res: res, one: fn, unique: true}
}

// As names the relationship name instead of the relation's name.
func (rl *Relationship[P, R]) As(name string) *Relationship[P, R] { rl.name = name; return rl }

// Using makes a to-many relationship of a Strata relation return what fn
// returns, after the relation is loaded (the source framework's closure
// relationships): to filter the related models, for one.
func (rl *Relationship[P, R]) Using(fn func(c *http.Ctx, p *P) []*R) *Relationship[P, R] {
	rl.many, rl.one = fn, nil
	return rl
}

// UsingOne is Using for a to-one relationship.
func (rl *Relationship[P, R]) UsingOne(fn func(c *http.Ctx, p *P) *R) *Relationship[P, R] {
	rl.one, rl.many = fn, nil
	return rl
}

// pivotRelation reports whether related models of kind k can repeat with
// different pivot data, which keeps them apart in "included".
func pivotRelation(k strata.RelKind) bool {
	return k == strata.BelongsToMany || k == strata.MorphToMany || k == strata.MorphedByMany
}

func (rl *Relationship[P, R]) relationshipName() string { return rl.name }

func (rl *Relationship[P, R]) load() any {
	if rl.rel == nil {
		return nil
	}
	return rl.rel
}

func (rl *Relationship[P, R]) resource() *JSONAPIResource[R] {
	if rl.res != nil {
		return rl.res
	}
	return JSONAPIResourceFor[R]()
}

func (rl *Relationship[P, R]) paths(r *JSONAPIRequest, nested []string) []string {
	return relationPaths(rl.resource(), r, nested)
}

// relationPaths returns the eager-load paths of the nested includes of
// res's models.
func relationPaths[T any](res *JSONAPIResource[T], r *JSONAPIRequest, nested []string) []string {
	if len(nested) == 0 {
		return nil
	}
	var heads []string
	for _, p := range nested {
		head, _, _ := strings.Cut(p, ".")
		heads = append(heads, head)
	}
	var rels []JSONAPIRelationship[T]
	for _, rel := range res.rels {
		if slices.Contains(heads, rel.relationshipName()) {
			rels = append(rels, rel)
		}
	}
	return relationshipPaths(rels, r, func(name string) []string {
		var sub []string
		for _, p := range nested {
			if head, rest, ok := strings.Cut(p, "."); ok && head == name {
				sub = append(sub, rest)
			}
		}
		return sub
	})
}

// related returns the related values: many is set for a to-many
// relationship.
func (rl *Relationship[P, R]) related(c *http.Ctx, p *P) (items []*R, one *R, many bool) {
	switch {
	case rl.many != nil:
		return rl.many(c, p), nil, true
	case rl.one != nil:
		return nil, rl.one(c, p), false
	case rl.rel.Many != nil:
		s := *rl.rel.Many(p)
		items = make([]*R, len(s))
		for i := range s {
			items[i] = &s[i]
		}
		return items, nil, true
	case rl.rel.One != nil:
		return nil, *rl.rel.One(p), false
	}
	return nil, nil, false
}

func (rl *Relationship[P, R]) resolve(n *apiNode[P], r *JSONAPIRequest) (object, error) {
	nested := n.requestedRelationships(r, rl.name)
	res := rl.resource()
	items, one, many := rl.related(r.c, n.m)
	identify := func(m *R) (object, error) {
		child := newNode(res, m)
		child.requested, child.requestedSet = nested, true
		if len(nested) > 0 {
			child.includePrev = true
			if err := child.compile(r); err != nil {
				return nil, err
			}
		}
		typ, err := child.resolveType(r)
		if err != nil {
			return nil, err
		}
		id, err := child.resolveID(r)
		if err != nil {
			return nil, err
		}
		n.loaded = append(n.loaded, loadedEntry{node: child, typ: typ, id: id, unique: rl.unique})
		return object{{"id", id}, {"type", typ}}, nil
	}
	if many {
		ids := make(list, 0, len(items))
		for _, m := range items {
			if m == nil {
				continue
			}
			o, err := identify(m)
			if err != nil {
				return nil, err
			}
			ids = append(ids, o)
		}
		return object{{"data", ids}}, nil
	}
	if one == nil {
		return object{{"data", nil}}, nil
	}
	o, err := identify(one)
	if err != nil {
		return nil, err
	}
	return object{{"data", o}}, nil
}

// --- resource objects --------------------------------------------------------------

// node is a resource object being resolved, of any type.
type node interface {
	identity() any
	isModel() bool
	resolveType(r *JSONAPIRequest) (string, error)
	resolveID(r *JSONAPIRequest) (string, error)
	resourceObject(r *JSONAPIRequest) (object, error)
	includePrevious()
	compile(r *JSONAPIRequest) error
	loadedEntries() []loadedEntry
}

// loadedEntry is a related resource object to include.
type loadedEntry struct {
	node    node
	typ, id string
	unique  bool
}

// apiNode is a resource object of a T.
type apiNode[T any] struct {
	res          *JSONAPIResource[T]
	m            *T
	usesQuery    bool
	includePrev  bool
	requested    []string
	requestedSet bool
	compiled     bool
	relIDs       object
	loaded       []loadedEntry
}

func newNode[T any](res *JSONAPIResource[T], m *T) *apiNode[T] {
	return &apiNode[T]{res: res, m: m, usesQuery: true}
}

func (n *apiNode[T]) identity() any                { return n.m }
func (n *apiNode[T]) isModel() bool                { return isModel[T]() }
func (n *apiNode[T]) includePrevious()             { n.includePrev = true }
func (n *apiNode[T]) loadedEntries() []loadedEntry { return n.loaded }

func (n *apiNode[T]) resourceName() string { return fmt.Sprintf("%T", n.res) }

func (n *apiNode[T]) resolveType(r *JSONAPIRequest) (string, error) {
	switch {
	case n.res.typeFn != nil:
		if t := n.res.typeFn(r.c, n.m); t != "" {
			return t, nil
		}
	case n.res.typ != "":
		return n.res.typ, nil
	}
	meta, err := strata.MetaOf[T]()
	if err != nil {
		return "", &IdentificationError{What: "type", Resource: n.resourceName()}
	}
	if alias, err := strata.MorphAliasOf[T](); err == nil {
		return str.PluralStudly(str.Snake(alias)), nil
	}
	return str.PluralStudly(str.Snake(meta.Name)), nil
}

func (n *apiNode[T]) resolveID(r *JSONAPIRequest) (string, error) {
	if n.res.idFn != nil {
		return n.res.idFn(r.c, n.m), nil
	}
	if !isModel[T]() {
		return "", &IdentificationError{What: "ID", Resource: n.resourceName()}
	}
	switch k := strata.Key(n.m).(type) {
	case nil:
		return "", nil
	case string:
		return k, nil
	case int64:
		return strconv.FormatInt(k, 10), nil
	case int:
		return strconv.Itoa(k), nil
	default:
		return fmt.Sprint(k), nil
	}
}

// requestedRelationships returns the relationships requested of this
// resource object (relName ""), or the nested paths requested below its
// relationship relName.
func (n *apiNode[T]) requestedRelationships(r *JSONAPIRequest, relName string) []string {
	if !n.requestedSet {
		if n.includePrev {
			if relName == "" {
				return n.loadedRelationNames()
			}
			return nil
		}
		if relName == "" {
			return r.SparseIncluded()
		}
		return r.SparseIncluded(relName)
	}
	if relName == "" {
		var out []string
		for _, p := range n.requested {
			head, _, _ := strings.Cut(p, ".")
			if !slices.Contains(out, head) {
				out = append(out, head)
			}
		}
		if n.includePrev {
			for _, name := range n.loadedRelationNames() {
				if !slices.Contains(out, name) {
					out = append(out, name)
				}
			}
		}
		return out
	}
	var out []string
	prefix := relName + "."
	for _, p := range n.requested {
		if len(p) > len(prefix) && p[:len(prefix)] == prefix {
			out = append(out, p[len(prefix):])
		}
	}
	return out
}

// loadedRelationNames returns the names of the model's loaded relations.
func (n *apiNode[T]) loadedRelationNames() []string {
	meta, err := strata.MetaOf[T]()
	if err != nil {
		return nil
	}
	var out []string
	for _, rel := range meta.Relations {
		if strata.RelationLoaded(n.m, rel.RelationName()) {
			out = append(out, rel.RelationName())
		}
	}
	return out
}

// selectedRelationships returns the resource's relationships that are
// requested, in the resource's order.
func (n *apiNode[T]) selectedRelationships(r *JSONAPIRequest) []JSONAPIRelationship[T] {
	requested := n.requestedRelationships(r, "")
	var out []JSONAPIRelationship[T]
	for _, rel := range n.res.rels {
		if slices.Contains(requested, rel.relationshipName()) {
			out = append(out, rel)
		}
	}
	return out
}

func ctxOf(c *http.Ctx) context.Context {
	if c == nil {
		return context.Background()
	}
	return c.Context()
}

// compile loads the requested relationships and resolves their
// identifiers, once.
func (n *apiNode[T]) compile(r *JSONAPIRequest) error {
	if n.compiled || !isModel[T]() {
		return nil
	}
	n.compiled = true
	rels := n.selectedRelationships(r)
	paths := relationshipPaths(rels, r, func(name string) []string { return n.requestedRelationships(r, name) })
	if len(paths) > 0 {
		load := make([]any, len(paths))
		for i, p := range paths {
			load[i] = p
		}
		if err := strata.LoadMissing(ctxOf(r.c), n.m, load...); err != nil {
			return err
		}
	}
	for _, rel := range rels {
		o, err := rel.resolve(n, r)
		if err != nil {
			return err
		}
		n.relIDs = append(n.relIDs, kv{rel.relationshipName(), o})
	}
	return nil
}

// relationshipPaths returns the eager-load paths of rels and of the
// nested includes nested returns for each, so a resource object loads
// what it and the related ones need with one query per relation.
func relationshipPaths[T any](rels []JSONAPIRelationship[T], r *JSONAPIRequest, nested func(name string) []string) []string {
	var out []string
	for _, rel := range rels {
		sr, ok := rel.load().(interface{ RelationName() string })
		if !ok {
			continue
		}
		out = append(out, sr.RelationName())
		for _, p := range rel.paths(r, nested(rel.relationshipName())) {
			out = append(out, sr.RelationName()+"."+p)
		}
	}
	return out
}

// eagerPaths returns the eager-load paths a collection of res's models
// loads at once for the request.
func eagerPaths[T any](res *JSONAPIResource[T], r *JSONAPIRequest) []string {
	requested := r.SparseIncluded()
	var rels []JSONAPIRelationship[T]
	for _, rel := range res.rels {
		if slices.Contains(requested, rel.relationshipName()) {
			rels = append(rels, rel)
		}
	}
	return relationshipPaths(rels, r, func(name string) []string { return r.SparseIncluded(name) })
}

// attributes resolves the resource object's attributes.
func (n *apiNode[T]) attributes(r *JSONAPIRequest, typ string) (object, error) {
	var o object
	var err error
	switch {
	case n.res.attrs != nil:
		o, err = resolveMap(r.c, n.res.attrs(r.c, n.m))
	case n.res.attrNames != nil:
		o, err = n.namedAttributes()
	default:
		o, err = n.defaultAttributes()
	}
	if err != nil {
		return nil, err
	}
	if n.usesQuery && r.HasSparseFieldset(typ) {
		fields := r.SparseFields(typ)
		kept := o[:0:0]
		for _, e := range o {
			if slices.Contains(fields, e.k) {
				kept = append(kept, e)
			}
		}
		o = kept
	}
	out := make(object, 0, len(o))
	for _, e := range o {
		v := e.v
		switch f := v.(type) {
		case func() any:
			v = f()
		case func(*http.Ctx) any:
			v = f(r.c)
		}
		v, missing, err := resolve(r.c, v)
		if err != nil {
			return nil, err
		}
		if !missing {
			out = append(out, kv{e.k, v})
		}
	}
	return out, nil
}

// defaultAttributes is the model's serialized form, or the value's JSON
// encoding.
func (n *apiNode[T]) defaultAttributes() (object, error) {
	if isModel[T]() {
		m, err := strata.ToMap(n.m)
		if err != nil {
			return nil, err
		}
		var o object
		for k, v := range m.All() {
			o = append(o, kv{k, v})
		}
		return o, nil
	}
	b, err := json.Marshal(n.m)
	if err != nil {
		return nil, err
	}
	v, err := rawValue(b)
	if err != nil {
		return nil, err
	}
	o, _ := v.(object)
	return o, nil
}

// namedAttributes is the model's attributes of the resource's names: the
// serialized value, or the column's value for a hidden one.
func (n *apiNode[T]) namedAttributes() (object, error) {
	meta, err := strata.MetaOf[T]()
	if err != nil {
		return nil, fmt.Errorf("resource: AttributeNames needs a Strata model, not %T", n.m)
	}
	ser, err := strata.ToMap(n.m)
	if err != nil {
		return nil, err
	}
	out := make(object, 0, len(n.res.attrNames))
	for _, name := range n.res.attrNames {
		if v, ok := ser.Get(name); ok {
			out = append(out, kv{name, v})
			continue
		}
		var v any
		if i := slices.Index(meta.Columns, name); i >= 0 {
			v = meta.Value(n.m, i)
		}
		out = append(out, kv{name, v})
	}
	return out, nil
}

// resourceObject resolves the resource object: id, type, then the
// non-empty attributes, relationships, links and meta.
func (n *apiNode[T]) resourceObject(r *JSONAPIRequest) (object, error) {
	typ, err := n.resolveType(r)
	if err != nil {
		return nil, err
	}
	id, err := n.resolveID(r)
	if err != nil {
		return nil, err
	}
	out := object{{"id", id}, {"type", typ}}
	attrs, err := n.attributes(r, typ)
	if err != nil {
		return nil, err
	}
	if len(attrs) > 0 {
		out = append(out, kv{"attributes", attrs})
	}
	if err := n.compile(r); err != nil {
		return nil, err
	}
	if len(n.relIDs) > 0 {
		out = append(out, kv{"relationships", n.relIDs})
	}
	for _, f := range []struct {
		key string
		fn  func(*http.Ctx, *T) Map
	}{{"links", n.res.links}, {"meta", n.res.meta}} {
		if f.fn == nil {
			continue
		}
		o, err := resolveMap(r.c, f.fn(r.c, n.m))
		if err != nil {
			return nil, err
		}
		if len(o) > 0 {
			out = append(out, kv{f.key, o})
		}
	}
	return out, nil
}

// includedEntry is a resource object of "included" with its identity
// for removing duplicates.
type includedEntry struct {
	key string
	obj object
}

type visitKey struct {
	ptr any
	typ string
}

// resolveIncluded returns the resource objects of root's included
// relationships, nested ones included, in the order they are reached.
// A related value already reached with the same type is not walked again,
// so relations that point back at their parent end.
func resolveIncluded(root node, r *JSONAPIRequest) ([]includedEntry, error) {
	if !root.isModel() {
		return nil, nil
	}
	if err := root.compile(r); err != nil {
		return nil, err
	}
	rootType, err := root.resolveType(r)
	if err != nil {
		return nil, err
	}
	visited := map[visitKey]bool{{root.identity(), rootType}: true}
	queue := slices.Clone(root.loadedEntries())
	var out []includedEntry
	for i := 0; i < len(queue); i++ {
		e := queue[i]
		vk := visitKey{e.node.identity(), e.typ}
		if visited[vk] {
			continue
		}
		visited[vk] = true
		e.node.includePrevious()
		obj, err := e.node.resourceObject(r)
		if err != nil {
			return nil, err
		}
		queue = append(queue, e.node.loadedEntries()...)
		inc := object{{"id", e.id}, {"type", e.typ}}
		for _, f := range obj {
			if f.k != "id" && f.k != "type" {
				inc = append(inc, f)
			}
		}
		key := e.id + ":" + e.typ
		if !e.unique {
			var b bytes.Buffer
			if err := newEncoder(&b).write(inc); err != nil {
				return nil, err
			}
			key += ":" + b.String()
		}
		out = append(out, includedEntry{key, inc})
	}
	return out, nil
}

// uniqueIncluded drops the entries whose key came before, keeping order.
func uniqueIncluded(entries []includedEntry) list {
	seen := map[string]bool{}
	out := list{}
	for _, e := range entries {
		if seen[e.key] {
			continue
		}
		seen[e.key] = true
		out = append(out, e.obj)
	}
	return out
}

// topLevel returns the "included" and "jsonapi" members, when not empty.
func topLevel(included list) object {
	var o object
	if len(included) > 0 {
		o = append(o, kv{"included", included})
	}
	if info := jsonAPIInformation(); len(info) > 0 {
		o = append(o, kv{"jsonapi", info})
	}
	return o
}

// dataWrapping wraps JSON:API data in "data" whatever the global wrapping
// (the source framework hard-codes JsonApiResource::$wrap).
func dataWrapping() wrapping {
	key, force := "data", false
	return wrapping{key: &key, force: &force}
}

func sendJSONAPI(c *http.Ctx, b *bytes.Buffer, status int, headers [][2]string) error {
	for _, h := range headers {
		c.SetHeader(h[0], h[1])
	}
	return c.Blob(status, JSONAPIContentType, b.Bytes())
}

// --- items ------------------------------------------------------------------------------

// JSONAPIItem is a JSON:API resource for one value, ready to respond.
type JSONAPIItem[T any] struct {
	r          *JSONAPIResource[T]
	m          *T
	usesQuery  bool
	additional Map
	resp       response
}

// RespectFieldsAndIncludesInQueryString sets whether the request's
// fieldset applies to the attributes of this resource object (default
// true).
func (it *JSONAPIItem[T]) RespectFieldsAndIncludesInQueryString(on bool) *JSONAPIItem[T] {
	it.usesQuery = on
	return it
}

// IgnoreFieldsAndIncludesInQueryString writes every attribute whatever
// the request's fieldset.
func (it *JSONAPIItem[T]) IgnoreFieldsAndIncludesInQueryString() *JSONAPIItem[T] {
	return it.RespectFieldsAndIncludesInQueryString(false)
}

// Additional adds top-level members to the response.
func (it *JSONAPIItem[T]) Additional(m Map) *JSONAPIItem[T] { it.additional = m; return it }

// Status sets the response status, replacing the computed one (201 for a
// model that was just created, else 200).
func (it *JSONAPIItem[T]) Status(code int) *JSONAPIItem[T] { it.resp.status = code; return it }

// Header sets a response header.
func (it *JSONAPIItem[T]) Header(key, value string) *JSONAPIItem[T] {
	it.resp.headers = append(it.resp.headers, [2]string{key, value})
	return it
}

// document resolves the resource object and the included ones.
func (it *JSONAPIItem[T]) document(c *http.Ctx) (any, list, error) {
	if it.m == nil {
		return nil, nil, nil
	}
	r := NewJSONAPIRequest(c)
	n := newNode(it.r, it.m)
	n.usesQuery = it.usesQuery
	obj, err := n.resourceObject(r)
	if err != nil {
		return nil, nil, err
	}
	entries, err := resolveIncluded(n, r)
	if err != nil {
		return nil, nil, err
	}
	return obj, uniqueIncluded(entries), nil
}

// resolveData is the item nested in a Map: {"data": object}.
func (it *JSONAPIItem[T]) resolveData(c *http.Ctx) (any, error) {
	obj, _, err := it.document(c)
	if err != nil {
		return nil, err
	}
	return object{{"data", obj}}, nil
}

// MarshalJSON writes {"data": resource object}, with no request.
func (it *JSONAPIItem[T]) MarshalJSON() ([]byte, error) { return marshal(nil, it) }

// JSON returns the response body Respond writes for the request c.
func (it *JSONAPIItem[T]) JSON(c *http.Ctx) ([]byte, error) {
	var b bytes.Buffer
	if err := it.writeBody(c, &b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (it *JSONAPIItem[T]) writeBody(c *http.Ctx, b *bytes.Buffer) error {
	obj, included, err := it.document(c)
	if err != nil {
		return err
	}
	out, err := wrapResponse(c, obj, dataWrapping(), nil, it.additional, topLevel(included))
	if err != nil {
		return err
	}
	return newEncoder(b).write(out)
}

// Respond writes the JSON:API document with the JSON:API content type,
// status 201 when the model was just created (else 200).
func (it *JSONAPIItem[T]) Respond(c *http.Ctx) error {
	b := bufpool.Get()
	defer bufpool.Put(b)
	if err := it.writeBody(c, b); err != nil {
		return err
	}
	status := it.resp.status
	if status == 0 && it.m != nil && recentlyCreated(it.m) {
		status = 201
	}
	return sendJSONAPI(c, b, status, it.resp.headers)
}

// --- collections ------------------------------------------------------------------------

// JSONAPICollection is a collection of JSON:API resources, ready to
// respond: the source framework's JSON:API AnonymousResourceCollection.
type JSONAPICollection[T any] struct {
	r             *JSONAPIResource[T]
	items         []T
	pager         Paginator[T]
	additional    Map
	preserveQuery bool
	query         []pagination.Param
	resp          response
}

// Additional adds top-level members to the response.
func (col *JSONAPICollection[T]) Additional(m Map) *JSONAPICollection[T] {
	col.additional = m
	return col
}

// Status sets the response status (default 200).
func (col *JSONAPICollection[T]) Status(code int) *JSONAPICollection[T] {
	col.resp.status = code
	return col
}

// Header sets a response header.
func (col *JSONAPICollection[T]) Header(key, value string) *JSONAPICollection[T] {
	col.resp.headers = append(col.resp.headers, [2]string{key, value})
	return col
}

// PreserveQuery adds the request's query string to the pagination links.
func (col *JSONAPICollection[T]) PreserveQuery() *JSONAPICollection[T] {
	col.preserveQuery, col.query = true, nil
	return col
}

// WithQuery adds the given query parameters to the pagination links.
func (col *JSONAPICollection[T]) WithQuery(params ...pagination.Param) *JSONAPICollection[T] {
	col.preserveQuery, col.query = false, params
	return col
}

// Count returns the number of items.
func (col *JSONAPICollection[T]) Count() int { return len(col.items) }

// document loads the requested relationships of every item at once, then
// resolves their resource objects and the included ones.
func (col *JSONAPICollection[T]) document(c *http.Ctx) (list, list, error) {
	r := NewJSONAPIRequest(c)
	if isModel[T]() && len(col.items) > 0 {
		if paths := eagerPaths(col.r, r); len(paths) > 0 {
			load := make([]any, len(paths))
			for i, p := range paths {
				load[i] = p
			}
			if err := strata.LoadMissingMany(ctxOf(c), col.items, load...); err != nil {
				return nil, nil, err
			}
		}
	}
	data := make(list, len(col.items))
	var entries []includedEntry
	for i := range col.items {
		n := newNode(col.r, &col.items[i])
		obj, err := n.resourceObject(r)
		if err != nil {
			return nil, nil, err
		}
		data[i] = obj
		inc, err := resolveIncluded(n, r)
		if err != nil {
			return nil, nil, err
		}
		entries = append(entries, inc...)
	}
	return data, uniqueIncluded(entries), nil
}

func (col *JSONAPICollection[T]) resolveData(c *http.Ctx) (any, error) {
	data, _, err := col.document(c)
	return data, err
}

// MarshalJSON writes the list of resource objects, with no request.
func (col *JSONAPICollection[T]) MarshalJSON() ([]byte, error) { return marshal(nil, col) }

// JSON returns the response body Respond writes for the request c.
func (col *JSONAPICollection[T]) JSON(c *http.Ctx) ([]byte, error) {
	var b bytes.Buffer
	if err := col.writeBody(c, &b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (col *JSONAPICollection[T]) writeBody(c *http.Ctx, b *bytes.Buffer) error {
	data, included, err := col.document(c)
	if err != nil {
		return err
	}
	extra := topLevel(included)
	if col.pager != nil {
		pc := &Collection[T]{cr: &CollectionResource[T]{}, items: col.items, pager: col.pager, preserveQuery: col.preserveQuery, query: col.query}
		page, err := pc.paginationInformation(c, data)
		if err != nil {
			return err
		}
		extra = mergeRecursive(page, extra)
	}
	out, err := wrapResponse(c, data, dataWrapping(), nil, col.additional, extra)
	if err != nil {
		return err
	}
	return newEncoder(b).write(out)
}

// Respond writes the JSON:API document of the collection with the
// JSON:API content type, with pagination links and meta for a page.
func (col *JSONAPICollection[T]) Respond(c *http.Ctx) error {
	b := bufpool.Get()
	defer bufpool.Put(b)
	if err := col.writeBody(c, b); err != nil {
		return err
	}
	return sendJSONAPI(c, b, col.resp.status, col.resp.headers)
}
