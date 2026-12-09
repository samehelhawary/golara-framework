package container

import (
	"errors"
	"fmt"
	"strings"
)

// Errors returned by the container. Errors from resolution wrap one of these,
// so check them with errors.Is.
var (
	// ErrNotBound means nothing is registered for the requested service. It is
	// the equivalent of the source framework's BindingResolutionException.
	ErrNotBound = errors.New("container: no binding")
	// ErrCycle means a service depends on itself, directly or indirectly.
	ErrCycle = errors.New("container: circular dependency")
	// ErrSealed is the panic value (wrapped) when a registration is attempted
	// after Seal.
	ErrSealed = errors.New("container: container is sealed")
	// ErrNoScope means a Scoped service was resolved outside a Scope.
	ErrNoScope = errors.New("container: scoped service resolved outside a scope")
	// ErrScopeClosed means a service was resolved from a Scope after Close.
	ErrScopeClosed = errors.New("container: scope is closed")
	// ErrTypeMismatch means the resolved value does not have the requested
	// type. It can only happen through an alias whose implementation is an
	// interface.
	ErrTypeMismatch = errors.New("container: resolved value has the wrong type")
)

// Key identifies a service: its type, plus an optional name. Keys are
// comparable and cheap to build. KeyOf[T] does not allocate.
type Key struct {
	typ  any // always a typed nil pointer, (*T)(nil)
	name string
}

// KeyOf returns the key of the unnamed service of type T.
func KeyOf[T any]() Key { return Key{typ: (*T)(nil)} }

// NamedKey returns the key of the service of type T registered with
// Named(name).
func NamedKey[T any](name string) Key { return Key{typ: (*T)(nil), name: name} }

// Name returns the binding name, or "" for an unnamed binding.
func (k Key) Name() string { return k.name }

// String returns the type name, followed by the binding name in brackets
// when there is one, for example "*app.Mailer" or "cache.Store[redis]".
func (k Key) String() string {
	if k.typ == nil {
		return "<invalid key>"
	}
	s := strings.TrimPrefix(fmt.Sprintf("%T", k.typ), "*")
	if k.name != "" {
		s += "[" + k.name + "]"
	}
	return s
}

// frame is one step of the resolution path, used for cycle detection and
// error messages. Frames form a linked list from the innermost service.
type frame struct {
	key    Key
	parent *frame
}

// path returns the keys from the outermost service to f.
func (f *frame) path() []Key {
	var keys []Key
	for p := f; p != nil; p = p.parent {
		keys = append(keys, p.key)
	}
	for i, j := 0, len(keys)-1; i < j; i, j = i+1, j-1 {
		keys[i], keys[j] = keys[j], keys[i]
	}
	return keys
}

func joinKeys(keys []Key) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k.String()
	}
	return strings.Join(parts, " -> ")
}

// checkCycle returns an ErrCycle error when k is already being built further
// up the path f.
func checkCycle(f *frame, k Key) error {
	for p := f; p != nil; p = p.parent {
		if p.key == k {
			return fmt.Errorf("%w: %s", ErrCycle, joinKeys(append(f.path(), k)))
		}
	}
	return nil
}

func notBound(f *frame, k Key) error {
	if f == nil {
		return fmt.Errorf("%w: %s", ErrNotBound, k)
	}
	return fmt.Errorf("%w: %s (while building %s)", ErrNotBound, k, joinKeys(f.path()))
}
