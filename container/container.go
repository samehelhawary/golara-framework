package container

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
)

// Factory builds a service of type T. It receives a Resolver for its own
// dependencies. A returned error is wrapped with the service being built.
type Factory[T any] func(r Resolver) (T, error)

type kind uint8

const (
	kindTransient kind = iota
	kindSingleton
	kindScoped
	kindInstance
	kindAlias
)

func (k kind) String() string {
	return [...]string{"transient", "singleton", "scoped", "instance", "alias"}[k]
}

// box holds a built instance behind an atomic pointer.
type box struct{ v any }

type binding struct {
	key     Key
	kind    kind
	factory func(Resolver) (any, error)
	target  Key // for aliases
	lazy    bool

	mu   sync.Mutex          // serializes singleton construction
	inst atomic.Pointer[box] // built singleton or registered instance
}

type extender func(Resolver, any) (any, error)

type contextKey struct{ consumer, need Key }

// Container holds service bindings. Create one with New, register services,
// then call Seal before serving.
//
// Registration is safe for concurrent use but is meant for boot time.
// Registering after Seal panics with an error wrapping ErrSealed, because it
// is a programmer error. Resolution is safe for concurrent use at any time;
// after Seal it reads the binding tables without locks.
type Container struct {
	mu     sync.RWMutex
	sealed atomic.Bool

	bindings   map[Key]*binding
	order      []Key
	extenders  map[Key][]extender
	contextual map[contextKey]func(Resolver) (any, error)
	callbacks  []func(Resolver, any)
	anyHooks   []func(Key, any)
	tags       map[string][]Key
}

// New returns an empty container.
func New() *Container {
	return &Container{
		bindings:   map[Key]*binding{},
		extenders:  map[Key][]extender{},
		contextual: map[contextKey]func(Resolver) (any, error){},
		tags:       map[string][]Key{},
	}
}

// Option configures a registration.
type Option func(*options)

type options struct {
	name      string
	lazy      bool
	ifMissing bool
	tags      []string
}

// Named registers the service under a name, so several services of the same
// type can coexist. Resolve it with MakeNamed.
func Named(name string) Option { return func(o *options) { o.name = name } }

// Tags adds the service to the given tags. See Tagged.
func Tags(tags ...string) Option { return func(o *options) { o.tags = append(o.tags, tags...) } }

// Lazy stops Seal from building a singleton eagerly. Use it for expensive
// singletons that are rarely needed. A lazy singleton's missing dependencies
// are then only reported on first use.
func Lazy() Option { return func(o *options) { o.lazy = true } }

// IfMissing skips the registration when the key is already bound, the
// equivalent of the source framework's bindIf, singletonIf and scopedIf.
func IfMissing() Option { return func(o *options) { o.ifMissing = true } }

func buildOptions(opts []Option) options {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

func keyFor[T any](o options) Key {
	if o.name != "" {
		return NamedKey[T](o.name)
	}
	return KeyOf[T]()
}

func erase[T any](f Factory[T]) func(Resolver) (any, error) {
	return func(r Resolver) (any, error) {
		v, err := f(r)
		if err != nil {
			return nil, err
		}
		return v, nil
	}
}

// Bind registers a transient service: f runs on every resolution.
func Bind[T any](c *Container, f Factory[T], opts ...Option) {
	o := buildOptions(opts)
	c.register(&binding{key: keyFor[T](o), kind: kindTransient, factory: erase(f)}, o)
}

// Singleton registers a service built once and shared for the life of the
// container. Seal builds it eagerly unless the Lazy option is given. A
// singleton must be safe for concurrent use.
func Singleton[T any](c *Container, f Factory[T], opts ...Option) {
	o := buildOptions(opts)
	c.register(&binding{key: keyFor[T](o), kind: kindSingleton, factory: erase(f), lazy: o.lazy}, o)
}

// Scoped registers a service built once per Scope, for example once per HTTP
// request or queue job. Resolving it outside a Scope fails with ErrNoScope.
func Scoped[T any](c *Container, f Factory[T], opts ...Option) {
	o := buildOptions(opts)
	c.register(&binding{key: keyFor[T](o), kind: kindScoped, factory: erase(f)}, o)
}

// Instance registers an existing value as a shared service. Extenders that
// were registered earlier for the key are applied to it immediately.
func Instance[T any](c *Container, v T, opts ...Option) {
	o := buildOptions(opts)
	b := &binding{key: keyFor[T](o), kind: kindInstance}
	b.inst.Store(&box{v: any(v)})
	if c.register(b, o) {
		c.applyExtendersNow(b, c.extendersFor(b.key))
	}
}

// Alias makes resolving I return the service registered for Impl, which must
// be assignable to I. Use it to expose a concrete singleton under an
// interface:
//
//	container.Singleton[*RedisStore](c, newRedisStore)
//	container.Alias[cache.Store, *RedisStore](c)
//
// Alias panics when I and Impl are the same type, when Impl does not
// implement I, or when the alias would create a loop.
func Alias[I, Impl any](c *Container, opts ...Option) {
	o := buildOptions(opts)
	from, to := keyFor[I](o), KeyOf[Impl]()
	if from == to {
		panic(fmt.Sprintf("container: %s is aliased to itself", from))
	}
	var zero Impl
	if boxed := any(zero); boxed != nil {
		if _, ok := boxed.(I); !ok {
			panic(fmt.Sprintf("container: %s is not assignable to %s", to, from))
		}
	}
	c.mu.Lock()
	for t := to; ; {
		b, ok := c.bindings[t]
		if !ok || b.kind != kindAlias {
			break
		}
		if b.target == from {
			c.mu.Unlock()
			panic(fmt.Sprintf("container: circular alias %s -> %s", from, to))
		}
		t = b.target
	}
	c.mu.Unlock()
	c.register(&binding{key: from, kind: kindAlias, target: to}, o)
}

// Extend registers a decorator for the service of type T. Extenders run in
// registration order after the service is built, for every binding kind and
// for contextual bindings. Extend may be called before the service is bound.
// When the service is a singleton or instance that is already built, the
// extender is applied to it immediately, as in the source framework; a
// failure then panics.
func Extend[T any](c *Container, fn func(r Resolver, v T) (T, error), opts ...Option) {
	o := buildOptions(opts)
	k := keyFor[T](o)
	ext := func(r Resolver, v any) (any, error) {
		t, ok := v.(T)
		if !ok {
			return nil, fmt.Errorf("%w: extending %s", ErrTypeMismatch, k)
		}
		out, err := fn(r, t)
		if err != nil {
			return nil, err
		}
		return out, nil
	}
	b := c.addExtender(k, ext)
	if b != nil && (b.kind == kindSingleton || b.kind == kindInstance) {
		c.applyExtendersNow(b, []extender{ext})
	}
}

func (c *Container) addExtender(k Key, ext extender) *binding {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mustNotBeSealed(k)
	c.extenders[k] = append(c.extenders[k], ext)
	return c.bindings[k]
}

func (c *Container) applyExtendersNow(b *binding, exts []extender) {
	if len(exts) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.inst.Load()
	if p == nil {
		return
	}
	v := p.v
	for _, ext := range exts {
		var err error
		if v, err = ext(c, v); err != nil {
			panic(fmt.Errorf("container: extending %s: %w", b.key, err))
		}
	}
	b.inst.Store(&box{v: v})
}

// When registers a contextual binding: while building Consumer, a request
// for Need made through For[Consumer](r) returns the value built by f
// instead of the normal Need binding. This replaces the source framework's
// when()->needs()->give().
//
//	container.When[*PhotoController, filesystem.Disk](c, localDisk)
//	container.Bind(c, func(r container.Resolver) (*PhotoController, error) {
//		disk, err := container.Make[filesystem.Disk](container.For[*PhotoController](r))
//		...
//	})
func When[Consumer, Need any](c *Container, f Factory[Need]) {
	ck := contextKey{consumer: KeyOf[Consumer](), need: KeyOf[Need]()}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mustNotBeSealed(ck.need)
	c.contextual[ck] = erase(f)
}

// OnResolved registers a callback that runs each time a service whose value
// is assignable to T is built, whichever key it was registered under. As in
// the source framework, it runs once for a singleton, on every build for a
// transient service, and never for a value registered with Instance. T may
// be an interface.
func OnResolved[T any](c *Container, fn func(r Resolver, v T)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mustNotBeSealed(KeyOf[T]())
	c.callbacks = append(c.callbacks, func(r Resolver, v any) {
		if t, ok := v.(T); ok {
			fn(r, t)
		}
	})
}

// OnResolvedAny registers a callback that runs each time any service is
// built, with the key it was built for.
func (c *Container) OnResolvedAny(fn func(k Key, v any)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mustNotBeSealed(Key{})
	c.anyHooks = append(c.anyHooks, fn)
}

// Tag adds the unnamed service of type T to the given tags. Use the Tags
// option to tag a named service.
func Tag[T any](c *Container, tags ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := KeyOf[T]()
	c.mustNotBeSealed(k)
	c.addTags(k, tags)
}

func (c *Container) addTags(k Key, tags []string) {
	for _, t := range tags {
		if !slices.Contains(c.tags[t], k) {
			c.tags[t] = append(c.tags[t], k)
		}
	}
}

// register stores b, honouring the IfMissing and Tags options. It reports
// whether b was stored.
func (c *Container) register(b *binding, o options) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mustNotBeSealed(b.key)
	_, exists := c.bindings[b.key]
	if exists && o.ifMissing {
		return false
	}
	if !exists {
		c.order = append(c.order, b.key)
	}
	c.bindings[b.key] = b
	c.addTags(b.key, o.tags)
	return true
}

func (c *Container) mustNotBeSealed(k Key) {
	if c.sealed.Load() {
		if k.typ == nil {
			panic(fmt.Errorf("%w: registration after Seal", ErrSealed))
		}
		panic(fmt.Errorf("%w: cannot register %s after Seal", ErrSealed, k))
	}
}

// Forget removes the unnamed binding for T, its extenders and its cached
// instance. Use ForgetKey for a named binding. It panics after Seal.
func Forget[T any](c *Container) { c.ForgetKey(KeyOf[T]()) }

// ForgetKey removes the binding for k, its extenders and its cached
// instance. It panics after Seal.
func (c *Container) ForgetKey(k Key) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mustNotBeSealed(k)
	if _, ok := c.bindings[k]; ok {
		delete(c.bindings, k)
		c.order = slices.DeleteFunc(c.order, func(x Key) bool { return x == k })
	}
	delete(c.extenders, k)
}

// ForgetInstance drops the cached value of the singleton T, so the next
// resolution builds it again. For a value registered with Instance, the
// binding is removed, as in the source framework. It panics after Seal.
func ForgetInstance[T any](c *Container) {
	k := KeyOf[T]()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mustNotBeSealed(k)
	b, ok := c.bindings[k]
	if !ok {
		return
	}
	if b.kind == kindInstance {
		delete(c.bindings, k)
		c.order = slices.DeleteFunc(c.order, func(x Key) bool { return x == k })
		return
	}
	b.mu.Lock()
	b.inst.Store(nil)
	b.mu.Unlock()
}

// Flush removes every binding, alias, extender, contextual binding, callback
// and tag. It panics after Seal.
func (c *Container) Flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mustNotBeSealed(Key{})
	c.bindings = map[Key]*binding{}
	c.order = nil
	c.extenders = map[Key][]extender{}
	c.contextual = map[contextKey]func(Resolver) (any, error){}
	c.callbacks = nil
	c.anyHooks = nil
	c.tags = map[string][]Key{}
}

// Bound reports whether k has a binding (including an alias).
func (c *Container) Bound(k Key) bool { return c.lookup(k) != nil }

// Keys returns the bound keys in registration order.
func (c *Container) Keys() []Key {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return slices.Clone(c.order)
}

// Sealed reports whether Seal has been called.
func (c *Container) Sealed() bool { return c.sealed.Load() }

// Seal freezes the container and builds every singleton not registered with
// Lazy, in registration order. It returns the joined errors of the
// singletons that failed to build and of aliases whose target is not bound,
// so a missing dependency fails at boot rather than on the first request.
//
// After Seal, registrations panic and lookups take no locks. Calling Seal
// again does nothing and returns nil.
func (c *Container) Seal() error {
	c.mu.Lock()
	if c.sealed.Load() {
		c.mu.Unlock()
		return nil
	}
	var errs []error
	for _, k := range c.order {
		b := c.bindings[k]
		if b.kind == kindAlias {
			if _, ok := c.bindings[b.target]; !ok {
				errs = append(errs, fmt.Errorf("%w: %s (target of alias %s)", ErrNotBound, b.target, k))
			}
		}
	}
	c.sealed.Store(true)
	order := c.order
	c.mu.Unlock()

	for _, k := range order {
		b := c.bindings[k]
		if b.kind != kindSingleton || b.lazy {
			continue
		}
		if _, err := c.resolveKey(state{c: c}, k); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
