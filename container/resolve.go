package container

import (
	"fmt"
)

// Resolver resolves services. *Container and *Scope implement it, and so
// does the value a Factory receives, which also tracks the resolution path
// for cycle detection. Pass a Resolver to Make, MakeNamed, Tagged and For.
//
// The interface has an unexported method, so only this package implements it.
type Resolver interface {
	state() state
}

// state is everything a resolution needs: the container, the current scope
// (nil outside one), the path being built, and the consumer whose contextual
// bindings apply (nil when none).
type state struct {
	c        *Container
	s        *Scope
	f        *frame
	consumer *Key
}

func (c *Container) state() state { return state{c: c} }

// resolving is the Resolver handed to factories.
type resolving struct{ st state }

func (r *resolving) state() state { return r.st }

// For returns a Resolver that applies the contextual bindings registered with
// When for Consumer. Call it inside Consumer's factory, on the Resolver the
// factory received:
//
//	container.Bind(c, func(r container.Resolver) (*Report, error) {
//		r = container.For[*Report](r)
//		disk, err := container.Make[Disk](r) // contextual Disk, if one was registered
//		...
//	})
//
// Contextual bindings apply only to services resolved directly through the
// returned Resolver, not to the dependencies of those services, as in the
// source framework.
func For[Consumer any](r Resolver) Resolver {
	st := r.state()
	k := KeyOf[Consumer]()
	st.consumer = &k
	return &resolving{st: st}
}

// Make resolves the unnamed service of type T.
func Make[T any](r Resolver) (T, error) { return makeKey[T](r, KeyOf[T]()) }

// MakeNamed resolves the service of type T registered with Named(name).
func MakeNamed[T any](r Resolver, name string) (T, error) {
	return makeKey[T](r, NamedKey[T](name))
}

// MustMake is like Make but panics on error. Use it where a missing service
// is a programmer error, for example in code that runs after Seal succeeded.
func MustMake[T any](r Resolver) T {
	v, err := Make[T](r)
	if err != nil {
		panic(err)
	}
	return v
}

// MustMakeNamed is like MakeNamed but panics on error.
func MustMakeNamed[T any](r Resolver, name string) T {
	v, err := MakeNamed[T](r, name)
	if err != nil {
		panic(err)
	}
	return v
}

// MakeFunc returns a function that resolves T on each call, the equivalent of
// the source framework's factory().
func MakeFunc[T any](r Resolver) func() (T, error) {
	return func() (T, error) { return Make[T](r) }
}

// Has reports whether the unnamed service T is bound (including as an alias).
func Has[T any](r Resolver) bool { return r.state().c.Bound(KeyOf[T]()) }

// HasNamed reports whether the service T named name is bound.
func HasNamed[T any](r Resolver, name string) bool {
	return r.state().c.Bound(NamedKey[T](name))
}

// Resolved reports whether the singleton or instance T has been built.
func Resolved[T any](r Resolver) bool {
	c := r.state().c
	b := c.lookup(KeyOf[T]())
	for b != nil && b.kind == kindAlias {
		b = c.lookup(b.target)
	}
	return b != nil && b.inst.Load() != nil
}

// Tagged resolves every service tagged with tag whose value is assignable to
// T, in the order they were tagged. Services of other types are skipped.
func Tagged[T any](r Resolver, tag string) ([]T, error) {
	st := r.state()
	c := st.c
	var keys []Key
	if c.sealed.Load() {
		keys = c.tags[tag]
	} else {
		c.mu.RLock()
		keys = append(keys, c.tags[tag]...)
		c.mu.RUnlock()
	}
	out := make([]T, 0, len(keys))
	for _, k := range keys {
		v, err := c.resolveKey(st, k)
		if err != nil {
			return nil, err
		}
		if t, ok := v.(T); ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func makeKey[T any](r Resolver, k Key) (T, error) {
	st := r.state()
	v, err := st.c.resolveKey(st, k)
	if err != nil {
		var zero T
		return zero, err
	}
	t, ok := v.(T)
	if !ok {
		var zero T
		return zero, fmt.Errorf("%w: %s resolved to %T", ErrTypeMismatch, k, v)
	}
	return t, nil
}

func (c *Container) lookup(k Key) *binding {
	if c.sealed.Load() {
		return c.bindings[k]
	}
	c.mu.RLock()
	b := c.bindings[k]
	c.mu.RUnlock()
	return b
}

// resolveKey resolves k. The first branch is the hot path: a built singleton
// or instance after Seal is a lock-free map lookup and an atomic load.
func (c *Container) resolveKey(st state, k Key) (any, error) {
	if st.consumer != nil {
		if f := c.contextualFor(*st.consumer, k); f != nil {
			return c.build(st, k, f)
		}
	}
	if c.sealed.Load() {
		b := c.bindings[k]
		for b != nil && b.kind == kindAlias {
			b = c.bindings[b.target]
		}
		if b != nil {
			if p := b.inst.Load(); p != nil {
				return p.v, nil
			}
		}
	}

	b := c.lookup(k)
	if b == nil {
		return nil, notBound(st.f, k)
	}
	if err := checkCycle(st.f, k); err != nil {
		return nil, err
	}
	switch b.kind {
	case kindAlias:
		return c.resolveKey(st, b.target)
	case kindInstance:
		if p := b.inst.Load(); p != nil {
			return p.v, nil
		}
		return nil, notBound(st.f, k) // removed by ForgetInstance concurrently
	case kindSingleton:
		return c.singleton(st, b)
	case kindScoped:
		if st.s == nil {
			return nil, fmt.Errorf("%w: %s", ErrNoScope, k)
		}
		return st.s.get(st, b)
	default:
		return c.build(st, k, b.factory)
	}
}

func (c *Container) contextualFor(consumer, need Key) func(Resolver) (any, error) {
	ck := contextKey{consumer: consumer, need: need}
	if c.sealed.Load() {
		return c.contextual[ck]
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.contextual[ck]
}

func (c *Container) singleton(st state, b *binding) (any, error) {
	if p := b.inst.Load(); p != nil {
		return p.v, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if p := b.inst.Load(); p != nil {
		return p.v, nil
	}
	// A singleton outlives every scope, so it is built without one: a
	// singleton that depends on a scoped service fails with ErrNoScope
	// instead of capturing one request's instance.
	v, err := c.build(state{c: c, f: st.f}, b.key, b.factory)
	if err != nil {
		return nil, err
	}
	b.inst.Store(&box{v: v})
	return v, nil
}

// build runs a factory for k, then the extenders and resolving callbacks.
func (c *Container) build(st state, k Key, factory func(Resolver) (any, error)) (any, error) {
	r := &resolving{st: state{c: c, s: st.s, f: &frame{key: k, parent: st.f}}}
	v, err := factory(r)
	if err != nil {
		return nil, fmt.Errorf("container: building %s: %w", k, err)
	}
	exts, callbacks, hooks := c.hooksFor(k)
	for _, ext := range exts {
		if v, err = ext(r, v); err != nil {
			return nil, fmt.Errorf("container: extending %s: %w", k, err)
		}
	}
	for _, cb := range callbacks {
		cb(r, v)
	}
	for _, h := range hooks {
		h(k, v)
	}
	return v, nil
}

func (c *Container) extendersFor(k Key) []extender {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.extenders[k]
}

func (c *Container) hooksFor(k Key) ([]extender, []func(Resolver, any), []func(Key, any)) {
	if c.sealed.Load() {
		return c.extenders[k], c.callbacks, c.anyHooks
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.extenders[k], c.callbacks, c.anyHooks
}
