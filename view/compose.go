package view

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/katana"
)

// A composer or creator registered for a view: the source framework's
// "composing: name" / "creating: name" event listeners.
type listener struct {
	pattern  string
	wildcard bool
	want     string // the data type the listener takes, for errors
	// call runs the listener with the view's *D as any; it reports false
	// when the data is not the listener's type.
	call func(ctx context.Context, name string, d any) bool
}

// events is the frozen set of listeners; registering replaces it, so
// Compose reads it without a lock.
type events struct {
	creators, composers []listener
	cache               sync.Map // view name → *matched
}

type matched struct{ creators, composers []listener }

var (
	evMu sync.Mutex
	evs  atomic.Pointer[events]
)

func (e *events) match(name string) *matched {
	if m, ok := e.cache.Load(name); ok {
		return m.(*matched)
	}
	m := &matched{creators: matching(e.creators, name), composers: matching(e.composers, name)}
	actual, _ := e.cache.LoadOrStore(name, m)
	return actual.(*matched)
}

// matching returns the listeners for name: exact patterns first, then
// wildcard ones, each in registration order (the source framework's
// event dispatcher order).
func matching(ls []listener, name string) []listener {
	var out []listener
	for _, l := range ls {
		if !l.wildcard && l.pattern == name {
			out = append(out, l)
		}
	}
	for _, l := range ls {
		if l.wildcard && Match(l.pattern, name) {
			out = append(out, l)
		}
	}
	return out
}

// Match reports whether the view name matches pattern, where * matches
// any run of characters, dots included (the source framework's Str::is).
func Match(pattern, name string) bool {
	pattern, name = normalizeName(pattern), normalizeName(name)
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == name
	}
	if !strings.HasPrefix(name, parts[0]) {
		return false
	}
	name = name[len(parts[0]):]
	last := len(parts) - 1
	for _, p := range parts[1:last] {
		i := strings.Index(name, p)
		if i < 0 {
			return false
		}
		name = name[i+len(p):]
	}
	return strings.HasSuffix(name, parts[last])
}

func addListeners(creator bool, patterns []string, l listener) {
	evMu.Lock()
	defer evMu.Unlock()
	next := &events{}
	if cur := evs.Load(); cur != nil {
		next.creators = append(next.creators, cur.creators...)
		next.composers = append(next.composers, cur.composers...)
	}
	for _, p := range patterns {
		l := l
		l.pattern = normalizeName(p)
		l.wildcard = strings.Contains(p, "*")
		if creator {
			next.creators = append(next.creators, l)
		} else {
			next.composers = append(next.composers, l)
		}
	}
	evs.Store(next)
}

// typedListener wraps fn for views whose data is D, checking at
// registration that an already registered view of an exact pattern has
// that data type.
func typedListener[D any](kind string, patterns []string, fn func(ctx context.Context, d *D)) listener {
	var zero *D
	want := fmt.Sprintf("%T", zero)
	for _, p := range patterns {
		if strings.Contains(p, "*") {
			continue
		}
		if v, ok := Lookup(p); ok {
			if _, isTyped := v.(interface{ typedView() }); isTyped {
				if _, same := v.(*typed[D]); !same {
					panic(fmt.Sprintf("view: %s for %s takes %s, but the view's data is %s", kind, p, want, v.(interface{ dataType() string }).dataType()))
				}
			}
		}
	}
	return listener{want: want, call: func(ctx context.Context, _ string, d any) bool {
		x, ok := d.(*D)
		if ok {
			fn(ctx, x)
		}
		return ok
	}}
}

// Composer registers fn to run before every render of the views matching
// pattern (a view name, or one with * wildcards) whose data type is D:
// the source framework's View::composer. Composers may change the data.
// For an exact name the view's data type must be D (a mismatch panics at
// registration when the view is already registered, and fails the render
// otherwise); wildcard patterns skip views of other data types.
//
// Register composers at boot; registering is safe at any time but
// meant for boot.
func Composer[D any](pattern string, fn func(ctx context.Context, d *D)) {
	Composers([]string{pattern}, fn)
}

// Composers registers fn as the composer of every pattern.
func Composers[D any](patterns []string, fn func(ctx context.Context, d *D)) {
	addListeners(false, patterns, typedListener("composer", patterns, fn))
}

// Creator registers fn to run when the views matching pattern are about
// to render, before their composers (the source framework's
// View::creator). Matching follows Composer.
func Creator[D any](pattern string, fn func(ctx context.Context, d *D)) {
	Creators([]string{pattern}, fn)
}

// Creators registers fn as the creator of every pattern.
func Creators[D any](patterns []string, fn func(ctx context.Context, d *D)) {
	addListeners(true, patterns, typedListener("creator", patterns, fn))
}

// ComposerFunc registers an untyped composer for pattern: fn receives the
// view's name and a pointer to its data (as any), whatever its type, so
// one composer can serve views of different data types (with a type
// switch or an interface such as interface{ SetUser(User) }).
func ComposerFunc(pattern string, fn func(ctx context.Context, name string, data any)) {
	addListeners(false, []string{pattern}, untyped(fn))
}

// CreatorFunc is the untyped form of Creator; see ComposerFunc.
func CreatorFunc(pattern string, fn func(ctx context.Context, name string, data any)) {
	addListeners(true, []string{pattern}, untyped(fn))
}

func untyped(fn func(ctx context.Context, name string, data any)) listener {
	return listener{want: "any", call: func(ctx context.Context, name string, d any) bool {
		fn(ctx, name, d)
		return true
	}}
}

// hasComposers reports whether creators or composers are registered for
// the view name.
func hasComposers(name string) bool {
	e := evs.Load()
	if e == nil {
		return false
	}
	m := e.match(normalizeName(name))
	return len(m.creators)+len(m.composers) > 0
}

// Compose runs the creators, then the composers, registered for the view
// name whose data type is D, against d, and returns the result.
// Generated views call it first thing:
//
//	d = view.Compose(w, "posts.show", d)
//
// d goes in and out by value, so a render with no matching listener
// never moves the data to the heap.
func Compose[D any](w *katana.Writer, name string, d D) D {
	if evs.Load() == nil {
		return d
	}
	return compose(w, name, d)
}

// compose is Compose's slow path; taking d's address here keeps the
// fast path allocation-free.
func compose[D any](w *katana.Writer, name string, d D) D {
	e := evs.Load()
	name = normalizeName(name)
	m := e.match(name)
	if len(m.creators)+len(m.composers) == 0 {
		return d
	}
	ctx := w.Context()
	for _, ls := range [2][]listener{m.creators, m.composers} {
		for _, l := range ls {
			if !l.call(ctx, name, &d) && !l.wildcard {
				var zero *D
				w.Fail(fmt.Errorf("%w: a composer for %s takes %s, but the view's data is %T", ErrDataType, name, l.want, zero))
			}
		}
	}
	return d
}
