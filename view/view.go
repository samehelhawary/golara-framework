package view

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/katana"
)

// ErrNotFound is returned (wrapped, with the name) for a view that is not
// registered.
var ErrNotFound = errors.New("view: not found")

// ErrDataType is returned (wrapped) when the data passed to a view by
// name is not of the view's data type.
var ErrDataType = errors.New("view: wrong data type")

// View is a registered, renderable view.
type View interface {
	// Name is the view's dotted name, such as "posts.show".
	Name() string
	// Render renders the view into w. data is the view's data struct, a
	// pointer to it, a map[string]any of its props, or nil for its
	// defaults.
	Render(w *katana.Writer, data any) error
}

// Binding describes a generated view to [Typed].
type Binding[D any] struct {
	Name string
	// Func is the generated render function.
	Func func(*katana.Writer, D) error
	// New returns the data with its @props defaults; nil when it has none.
	New func() D
	// FromMap builds the data from a map keyed by prop name, starting
	// from New's defaults; nil when the view takes no data by map.
	FromMap func(map[string]any) (D, error)
}

// Typed adapts a generated view to the [View] interface.
func Typed[D any](b Binding[D]) View { return &typed[D]{b: b} }

type typed[D any] struct{ b Binding[D] }

func (t *typed[D]) Name() string { return t.b.Name }

func (t *typed[D]) typedView() {}

func (t *typed[D]) dataType() string {
	var zero *D
	return fmt.Sprintf("%T", zero)
}

func (t *typed[D]) Render(w *katana.Writer, data any) error {
	d, err := t.data(data)
	if err != nil {
		return err
	}
	return t.b.Func(w, d)
}

func (t *typed[D]) data(data any) (D, error) {
	switch x := data.(type) {
	case D:
		return x, nil
	case *D:
		if x != nil {
			return *x, nil
		}
	case map[string]any:
		if t.b.FromMap != nil {
			return t.b.FromMap(x)
		}
		var zero D
		return zero, fmt.Errorf("%w: view %s takes no map data", ErrDataType, t.b.Name)
	case nil:
	default:
		var zero D
		return zero, fmt.Errorf("%w: view %s wants %T, got %T", ErrDataType, t.b.Name, zero, data)
	}
	if t.b.New != nil {
		return t.b.New(), nil
	}
	var zero D
	return zero, nil
}

var (
	regMu    sync.Mutex
	registry atomic.Pointer[map[string]View]
)

// normalizeName returns name in dotted form ("posts/show" → "posts.show").
func normalizeName(name string) string { return strings.ReplaceAll(name, "/", ".") }

// Register adds views to the registry; generated init functions call it.
// It panics when a name is registered twice.
func Register(views ...View) {
	regMu.Lock()
	defer regMu.Unlock()
	next := map[string]View{}
	if cur := registry.Load(); cur != nil {
		next = maps.Clone(*cur)
	}
	for _, v := range views {
		name := normalizeName(v.Name())
		if _, dup := next[name]; dup {
			panic("view: " + name + " registered twice")
		}
		next[name] = v
	}
	registry.Store(&next)
}

// Lookup returns the view registered as name.
func Lookup(name string) (View, bool) {
	cur := registry.Load()
	if cur == nil {
		return nil, false
	}
	v, ok := (*cur)[normalizeName(name)]
	return v, ok
}

// NameFor returns the name of the registered typed view whose data type
// is D, or "" when no view or more than one view takes D. Tests use it to
// name views rendered through their generated functions.
func NameFor[D any]() string {
	cur := registry.Load()
	if cur == nil {
		return ""
	}
	want := fmt.Sprintf("%T", (*D)(nil))
	found := ""
	for name, v := range *cur {
		if dt, ok := v.(interface{ dataType() string }); ok && dt.dataType() == want {
			if found != "" {
				return ""
			}
			found = name
		}
	}
	return found
}

// Exists reports whether a view is registered as name (View::exists).
func Exists(name string) bool {
	_, ok := Lookup(name)
	return ok
}

// Names returns the registered view names, sorted.
func Names() []string {
	cur := registry.Load()
	if cur == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(*cur))
}

// First returns the first registered view of names (View::first).
func First(names ...string) (View, error) {
	for _, n := range names {
		if v, ok := Lookup(n); ok {
			return v, nil
		}
	}
	return nil, fmt.Errorf("%w: none of %s", ErrNotFound, strings.Join(names, ", "))
}

// Include renders the view name into w with data (@include with a name
// known only at run time).
func Include(w *katana.Writer, name string, data any) error {
	v, ok := Lookup(name)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	return v.Render(w, data)
}

// IncludeIf renders the view name when it is registered (@includeIf).
func IncludeIf(w *katana.Writer, name string, data any) error {
	v, ok := Lookup(name)
	if !ok {
		return nil
	}
	return v.Render(w, data)
}

// IncludeFirst renders the first registered view of names
// (@includeFirst).
func IncludeFirst(w *katana.Writer, names []string, data any) error {
	v, err := First(names...)
	if err != nil {
		return err
	}
	return v.Render(w, data)
}
