package container

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
)

// Scope holds the instances of Scoped services for one unit of work, such as
// an HTTP request, a queue job or a console command. Create it with
// Container.NewScope, carry it in the context with WithScope, and Close it
// when the work ends.
//
// A Scope resolves every kind of service: scoped services come from the
// scope, everything else from its container. It is safe for concurrent use.
type Scope struct {
	c *Container

	mu      sync.Mutex
	entries map[Key]*scopeEntry
	created []any // in creation order, for Close
	closed  bool
}

type scopeEntry struct {
	mu   sync.Mutex
	inst atomic.Pointer[box]
}

// NewScope returns a new, empty scope of c.
func (c *Container) NewScope() *Scope {
	return &Scope{c: c}
}

// Container returns the container the scope belongs to.
func (s *Scope) Container() *Container { return s.c }

func (s *Scope) state() state { return state{c: s.c, s: s} }

func (s *Scope) get(st state, b *binding) (any, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, ErrScopeClosed
	}
	e := s.entries[b.key]
	if e == nil {
		if s.entries == nil {
			s.entries = map[Key]*scopeEntry{}
		}
		e = &scopeEntry{}
		s.entries[b.key] = e
	}
	s.mu.Unlock()

	if p := e.inst.Load(); p != nil {
		return p.v, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.inst.Load(); p != nil {
		return p.v, nil
	}
	v, err := s.c.build(state{c: s.c, s: s, f: st.f}, b.key, b.factory)
	if err != nil {
		return nil, err
	}
	e.inst.Store(&box{v: v})
	s.mu.Lock()
	s.created = append(s.created, v)
	s.mu.Unlock()
	return v, nil
}

// Close ends the scope. It calls Close on every scoped instance that
// implements io.Closer, in reverse creation order, and returns their joined
// errors. Resolving from a closed scope fails with ErrScopeClosed. Calling
// Close again does nothing.
func (s *Scope) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	created := s.created
	s.created, s.entries = nil, nil
	s.mu.Unlock()

	var errs []error
	for i := len(created) - 1; i >= 0; i-- {
		if cl, ok := created[i].(io.Closer); ok {
			if err := cl.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

type ctxKeyContainer struct{}
type ctxKeyScope struct{}

// WithContainer returns a copy of ctx that carries c.
func WithContainer(ctx context.Context, c *Container) context.Context {
	return context.WithValue(ctx, ctxKeyContainer{}, c)
}

// WithScope returns a copy of ctx that carries s.
func WithScope(ctx context.Context, s *Scope) context.Context {
	return context.WithValue(ctx, ctxKeyScope{}, s)
}

// ScopeFrom returns the scope carried by ctx.
func ScopeFrom(ctx context.Context) (*Scope, bool) {
	s, ok := ctx.Value(ctxKeyScope{}).(*Scope)
	return s, ok && s != nil
}

// FromContext returns the best Resolver carried by ctx: its scope when it has
// one, otherwise its container, otherwise nil.
func FromContext(ctx context.Context) Resolver {
	if s, ok := ScopeFrom(ctx); ok {
		return s
	}
	if c, ok := ctx.Value(ctxKeyContainer{}).(*Container); ok && c != nil {
		return c
	}
	return nil
}
