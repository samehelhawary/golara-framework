package routing

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/inflector"
)

// Resource controller interfaces. A controller passed to Resource gets a
// route for each interface it implements, so a controller without an Edit
// method simply has no edit route.
type (
	// Indexer handles GET /photos.
	Indexer interface{ Index(c *http.Ctx) error }
	// Creator handles GET /photos/create.
	Creator interface{ Create(c *http.Ctx) error }
	// Storer handles POST /photos.
	Storer interface{ Store(c *http.Ctx) error }
	// Shower handles GET /photos/{photo}.
	Shower interface{ Show(c *http.Ctx) error }
	// Editor handles GET /photos/{photo}/edit.
	Editor interface{ Edit(c *http.Ctx) error }
	// Updater handles PUT and PATCH /photos/{photo}.
	Updater interface{ Update(c *http.Ctx) error }
	// Destroyer handles DELETE /photos/{photo}.
	Destroyer interface{ Destroy(c *http.Ctx) error }
)

// ControllerMiddleware assigns middleware to some or all of a controller's
// resource actions, the source's HasMiddleware / controller middleware.
type ControllerMiddleware struct {
	// Middleware is an alias name ("auth", "throttle:60,1") or an
	// http.Middleware.
	Middleware any
	// Only limits it to these actions ("index", "store", ...).
	Only []string
	// Except excludes these actions.
	Except []string
}

// HasMiddleware is implemented by controllers that declare middleware.
type HasMiddleware interface {
	Middleware() []ControllerMiddleware
}

func (m ControllerMiddleware) appliesTo(action string) bool {
	if len(m.Only) > 0 && !slices.Contains(m.Only, action) {
		return false
	}
	return !slices.Contains(m.Except, action)
}

var (
	resourceDefaults  = []string{"index", "create", "store", "show", "edit", "update", "destroy"}
	singletonDefaults = []string{"show", "edit", "update"}
)

// resourceConfig holds router-wide resource settings.
type resourceConfig struct {
	verbs      map[string]string
	parameters map[string]string
}

// ResourceVerbs changes the "create" and "edit" URI words for every
// resource, the source's ResourceRegistrar::verbs.
func (r *Router) ResourceVerbs(verbs map[string]string) *Router {
	r.mustNotBeCompiled()
	maps.Copy(r.resources.verbs, verbs)
	return r
}

// ResourceParameters sets router-wide parameter names for resources, the
// source's ResourceRegistrar::setParameters.
func (r *Router) ResourceParameters(params map[string]string) *Router {
	r.mustNotBeCompiled()
	r.resources.parameters = maps.Clone(params)
	return r
}

// ResourceOption configures a resource registration.
//
// Deprecated: configure the PendingResource that Resource returns with its
// methods (Only, Except, Names, ...). The variadic ResourceOption
// parameters will be removed in 1.0.
type ResourceOption func(*PendingResource)

// Only limits a resource to the given actions.
//
// Deprecated: call the PendingResource method Only on the result of
// Resource instead. Only will be removed in 1.0.
func Only(actions ...string) ResourceOption {
	return func(p *PendingResource) { p.Only(actions...) }
}

// Except removes actions from a resource.
//
// Deprecated: call the PendingResource method Except on the result of
// Resource instead. Except will be removed in 1.0.
func Except(actions ...string) ResourceOption {
	return func(p *PendingResource) { p.Except(actions...) }
}

// Names overrides route names per action.
//
// Deprecated: call the PendingResource method Names on the result of
// Resource instead. Names will be removed in 1.0.
func Names(names map[string]string) ResourceOption {
	return func(p *PendingResource) { p.Names(names) }
}

// Parameters overrides parameter names per resource segment.
//
// Deprecated: call the PendingResource method Parameters on the result of
// Resource instead. Parameters will be removed in 1.0.
func Parameters(params map[string]string) ResourceOption {
	return func(p *PendingResource) { p.Parameters(params) }
}

// Shallow registers the member routes of a nested resource without the
// parent segments.
//
// Deprecated: call the PendingResource method Shallow on the result of
// Resource instead. Shallow will be removed in 1.0.
func Shallow() ResourceOption { return func(p *PendingResource) { p.Shallow() } }

// Creatable adds create, store and destroy routes to a singleton.
//
// Deprecated: call the PendingResource method Creatable on the result of
// Resource instead. Creatable will be removed in 1.0.
func Creatable() ResourceOption { return func(p *PendingResource) { p.Creatable() } }

// Destroyable adds a destroy route to a singleton.
//
// Deprecated: call the PendingResource method Destroyable on the result of
// Resource instead. Destroyable will be removed in 1.0.
func Destroyable() ResourceOption { return func(p *PendingResource) { p.Destroyable() } }

// PendingResource is a resource registration that can still be configured.
// Its routes are created when the router is compiled or its routes are
// listed, as the source's PendingResourceRegistration creates them when it
// goes out of scope.
type PendingResource struct {
	router    *Router
	name      string
	ctrl      any
	attrs     groupAttrs
	singleton bool
	api       bool

	only, except []string
	names        map[string]string
	baseName     string
	as           string
	parameters   map[string]string
	shallow      bool
	creatable    bool
	destroyable  bool
	middleware   []any
	excluded     []string
	wheres       map[string]string
	bindings     map[string]string
	trashed      []string
	withTrashed  bool
	done         bool
}

// Resource registers the conventional routes for a resource controller:
// index, create, store, show, edit, update and destroy. Dotted names nest
// resources ("photos.comments") and a slash adds a prefix
// ("admin/photos").
func (r *Router) Resource(name string, ctrl any, opts ...ResourceOption) *PendingResource {
	return r.pendingResource(name, ctrl, false, false, opts)
}

// APIResource is Resource without the create and edit routes.
func (r *Router) APIResource(name string, ctrl any, opts ...ResourceOption) *PendingResource {
	return r.pendingResource(name, ctrl, false, true, opts)
}

// Resources registers several resources.
func (r *Router) Resources(resources map[string]any, opts ...ResourceOption) {
	keys := slices.Sorted(maps.Keys(resources))
	for _, k := range keys {
		r.Resource(k, resources[k], opts...)
	}
}

// APIResources registers several API resources.
func (r *Router) APIResources(resources map[string]any, opts ...ResourceOption) {
	keys := slices.Sorted(maps.Keys(resources))
	for _, k := range keys {
		r.APIResource(k, resources[k], opts...)
	}
}

// Singleton registers a resource that has exactly one instance: show, edit
// and update, without a parameter.
func (r *Router) Singleton(name string, ctrl any, opts ...ResourceOption) *PendingResource {
	return r.pendingResource(name, ctrl, true, false, opts)
}

// APISingleton is Singleton without the edit route.
func (r *Router) APISingleton(name string, ctrl any, opts ...ResourceOption) *PendingResource {
	return r.pendingResource(name, ctrl, true, true, opts)
}

func (r *Router) pendingResource(name string, ctrl any, singleton, api bool, opts []ResourceOption) *PendingResource {
	r.mustNotBeCompiled()
	p := &PendingResource{router: r, name: name, ctrl: ctrl, attrs: r.current(), singleton: singleton, api: api}
	for _, o := range opts {
		o(p)
	}
	r.pending = append(r.pending, p)
	return p
}

func (p *PendingResource) mutable() *PendingResource {
	if p.done {
		panic("routing: the resource routes were already created")
	}
	return p
}

// Only limits the resource to the given actions.
func (p *PendingResource) Only(actions ...string) *PendingResource {
	p.mutable().only = actions
	return p
}

// Except removes actions.
func (p *PendingResource) Except(actions ...string) *PendingResource {
	p.mutable().except = append(p.except, actions...)
	return p
}

// Names overrides route names per action.
func (p *PendingResource) Names(names map[string]string) *PendingResource {
	if p.mutable().names == nil {
		p.names = make(map[string]string)
	}
	maps.Copy(p.names, names)
	return p
}

// Name overrides the route name of one action.
func (p *PendingResource) Name(action, name string) *PendingResource {
	return p.Names(map[string]string{action: name})
}

// BaseName replaces the resource name used in route names, the string form
// of the source's names option: "photos" becomes "pics.index" and so on.
func (p *PendingResource) BaseName(name string) *PendingResource {
	p.mutable().baseName = name
	return p
}

// As prefixes the route names, the source's "as" resource option.
func (p *PendingResource) As(prefix string) *PendingResource {
	p.mutable().as = prefix
	return p
}

// Parameters overrides parameter names per resource segment.
func (p *PendingResource) Parameters(params map[string]string) *PendingResource {
	if p.mutable().parameters == nil {
		p.parameters = make(map[string]string)
	}
	maps.Copy(p.parameters, params)
	return p
}

// Parameter overrides one parameter name.
func (p *PendingResource) Parameter(segment, name string) *PendingResource {
	return p.Parameters(map[string]string{segment: name})
}

// Shallow drops the parent segments from member routes of a nested resource.
func (p *PendingResource) Shallow() *PendingResource {
	p.mutable().shallow = true
	return p
}

// Creatable adds create, store and destroy to a singleton.
func (p *PendingResource) Creatable() *PendingResource {
	p.mutable().creatable = true
	return p
}

// Destroyable adds destroy to a singleton.
func (p *PendingResource) Destroyable() *PendingResource {
	p.mutable().destroyable = true
	return p
}

// Middleware adds middleware to every route of the resource.
func (p *PendingResource) Middleware(entries ...any) *PendingResource {
	mustValidEntries(entries)
	p.mutable().middleware = append(p.middleware, entries...)
	return p
}

// WithoutMiddleware removes middleware from every route of the resource.
func (p *PendingResource) WithoutMiddleware(names ...string) *PendingResource {
	p.mutable().excluded = append(p.excluded, names...)
	return p
}

// Where constrains a parameter on every route of the resource.
func (p *PendingResource) Where(param, pattern string) *PendingResource {
	if p.mutable().wheres == nil {
		p.wheres = make(map[string]string)
	}
	p.wheres[param] = pattern
	return p
}

// Scoped sets binding fields for the resource's parameters and scopes child
// bindings, the source's scoped().
func (p *PendingResource) Scoped(fields map[string]string) *PendingResource {
	if p.mutable().bindings == nil {
		p.bindings = make(map[string]string)
	}
	maps.Copy(p.bindings, fields)
	return p
}

// WithTrashed allows soft-deleted models for the given actions, or for
// show, edit and update when none are given.
func (p *PendingResource) WithTrashed(actions ...string) *PendingResource {
	p.mutable().withTrashed = true
	p.trashed = actions
	return p
}

// Register creates the routes now. Applications do not need it: the router
// calls it when it is compiled or its routes are listed. Call it only to
// inspect the resource's routes before then.
func (p *PendingResource) Register() {
	if p.done {
		return
	}
	p.done = true
	r := p.router
	saved := r.stack
	r.stack = []groupAttrs{p.attrs}
	defer func() { r.stack = saved }()

	name := p.name
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		prefix := name[:i]
		name = name[i+1:]
		r.group(groupAttrs{prefix: prefix, prefixSet: true}, func(*Router) { p.register(name) })
		return
	}
	p.register(name)
}

func (r *Router) materialize() {
	for _, p := range r.pending {
		p.Register()
	}
}

func (p *PendingResource) actions() []string {
	defaults := slices.Clone(resourceDefaults)
	if p.singleton {
		defaults = slices.Clone(singletonDefaults)
		if p.creatable {
			defaults = append(defaults, "create", "store", "destroy")
		} else if p.destroyable {
			defaults = append(defaults, "destroy")
		}
	}
	// The API variants are the source's apiResource/apiSingleton: an
	// implicit "only" list, which an explicit Only replaces.
	only := p.only
	if len(only) == 0 && p.api {
		only = []string{"index", "store", "show", "update", "destroy"}
		if p.singleton {
			only = []string{"store", "show", "update", "destroy"}
		}
	}
	if len(only) > 0 {
		defaults = slices.DeleteFunc(defaults, func(a string) bool { return !slices.Contains(only, a) })
	}
	if len(p.except) > 0 {
		defaults = slices.DeleteFunc(defaults, func(a string) bool { return slices.Contains(p.except, a) })
	}
	return defaults
}

// wildcard returns the parameter name for a resource segment.
func (p *PendingResource) wildcard(segment string) string {
	var v string
	if w, ok := p.parameters[segment]; ok {
		v = w
	} else if w, ok := p.router.resources.parameters[segment]; ok {
		v = w
	} else {
		v = inflector.Singular(segment)
	}
	return strings.ReplaceAll(v, "-", "_")
}

// resourceURI builds "photos/{photo}/comments" for "photos.comments".
func (p *PendingResource) resourceURI(resource string) string {
	if !strings.Contains(resource, ".") {
		return resource
	}
	segs := strings.Split(resource, ".")
	parts := make([]string, len(segs))
	for i, s := range segs {
		parts[i] = s + "/{" + p.wildcard(s) + "}"
	}
	uri := strings.Join(parts, "/")
	return strings.Replace(uri, "/{"+p.wildcard(segs[len(segs)-1])+"}", "", 1)
}

func (p *PendingResource) shallowName(name string) string {
	if p.shallow {
		return name[strings.LastIndexByte(name, '.')+1:]
	}
	return name
}

func (p *PendingResource) routeName(resource, action string) string {
	if n, ok := p.names[action]; ok {
		return n
	}
	name := resource
	if p.baseName != "" {
		name = p.baseName
	}
	prefix := ""
	if p.as != "" {
		prefix = p.as + "."
	}
	return strings.Trim(prefix+name+"."+action, ".")
}

func (p *PendingResource) handler(action string) (http.Handler, bool) {
	switch action {
	case "index":
		if c, ok := p.ctrl.(Indexer); ok {
			return c.Index, true
		}
	case "create":
		if c, ok := p.ctrl.(Creator); ok {
			return c.Create, true
		}
	case "store":
		if c, ok := p.ctrl.(Storer); ok {
			return c.Store, true
		}
	case "show":
		if c, ok := p.ctrl.(Shower); ok {
			return c.Show, true
		}
	case "edit":
		if c, ok := p.ctrl.(Editor); ok {
			return c.Edit, true
		}
	case "update":
		if c, ok := p.ctrl.(Updater); ok {
			return c.Update, true
		}
	case "destroy":
		if c, ok := p.ctrl.(Destroyer); ok {
			return c.Destroy, true
		}
	}
	return nil, false
}

func (p *PendingResource) register(name string) {
	r := p.router
	last := name[strings.LastIndexByte(name, '.')+1:]
	base := p.wildcard(last)
	var ctrlMW []ControllerMiddleware
	if hm, ok := p.ctrl.(HasMiddleware); ok {
		ctrlMW = hm.Middleware()
	}

	for _, action := range p.actions() {
		h, ok := p.handler(action)
		if !ok {
			continue
		}
		resName := name
		var uri string
		var methods []string
		switch {
		case p.singleton:
			switch action {
			case "create":
				uri, methods = p.resourceURI(name)+"/"+r.resources.verbs["create"], []string{"GET", "HEAD"}
			case "store":
				uri, methods = p.resourceURI(name), []string{"POST"}
			case "show":
				uri, methods = p.resourceURI(name), []string{"GET", "HEAD"}
			case "edit":
				resName = p.shallowName(name)
				uri, methods = p.resourceURI(resName)+"/"+r.resources.verbs["edit"], []string{"GET", "HEAD"}
			case "update":
				resName = p.shallowName(name)
				uri, methods = p.resourceURI(resName), []string{"PUT", "PATCH"}
			case "destroy":
				resName = p.shallowName(name)
				uri, methods = p.resourceURI(resName), []string{"DELETE"}
			}
		default:
			switch action {
			case "index":
				uri, methods = p.resourceURI(name), []string{"GET", "HEAD"}
			case "create":
				uri, methods = p.resourceURI(name)+"/"+r.resources.verbs["create"], []string{"GET", "HEAD"}
			case "store":
				uri, methods = p.resourceURI(name), []string{"POST"}
			case "show":
				resName = p.shallowName(name)
				uri, methods = p.resourceURI(resName)+"/{"+base+"}", []string{"GET", "HEAD"}
			case "edit":
				resName = p.shallowName(name)
				uri, methods = p.resourceURI(resName)+"/{"+base+"}/"+r.resources.verbs["edit"], []string{"GET", "HEAD"}
			case "update":
				resName = p.shallowName(name)
				uri, methods = p.resourceURI(resName)+"/{"+base+"}", []string{"PUT", "PATCH"}
			case "destroy":
				resName = p.shallowName(name)
				uri, methods = p.resourceURI(resName)+"/{"+base+"}", []string{"DELETE"}
			}
		}

		rt := r.addRoute(methods, uri, h, nil)
		rt.As(p.routeName(resName, action))
		rt.action = fmt.Sprintf("%T@%s", p.ctrl, action)
		rt.middleware = append(rt.middleware, p.middleware...)
		for _, cm := range ctrlMW {
			if cm.appliesTo(action) {
				mustValidEntries([]any{cm.Middleware})
				rt.middleware = append(rt.middleware, cm.Middleware)
			}
		}
		rt.excluded = append(rt.excluded, p.excluded...)
		for k, v := range p.wheres {
			rt.Where(k, v)
		}
		if len(p.bindings) > 0 {
			if rt.bindingFields == nil {
				rt.bindingFields = make(map[string]string)
			}
			for param, field := range p.bindings {
				if slices.Contains(templateParams(rt.uri), param) {
					rt.bindingFields[param] = field
				}
			}
		}
		if p.withTrashed {
			targets := p.trashed
			if len(targets) == 0 {
				targets = []string{"show", "edit", "update"}
			}
			if slices.Contains(targets, action) {
				rt.withTrashed = true
			}
		}
	}
}

// templateParams lists the parameter names in a template.
func templateParams(uri string) []string {
	var out []string
	for {
		open := strings.IndexByte(uri, '{')
		if open < 0 {
			return out
		}
		closing := strings.IndexByte(uri[open:], '}')
		if closing < 0 {
			return out
		}
		out = append(out, strings.TrimSuffix(uri[open+1:open+closing], "?"))
		uri = uri[open+closing+1:]
	}
}
