package view

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/katana"
)

// ErrComponentNotFound reports a component name no registered view
// resolves.
var ErrComponentNotFound = errors.New("view: component not found")

// ComponentView returns the view a component name resolves to, as
// <x-name> resolves it: components.<name>, then components.<name>.index,
// then components.<name>.<last segment of name> ("/" and ":" in name
// read as "."). A namespaced name (ns::name) resolves as ResolveComponent
// does without namespace hints. It reports false when none is
// registered.
func ComponentView(name string) (string, bool) {
	return ResolveComponent(context.Background(), name)
}

// ResolveComponent is ComponentView with the namespace hints of ctx (see
// WithNamespace). A namespaced name ns::name tries, for each hint prefix
// of ns in order, prefix+name, prefix+name.index and
// prefix+name.<last segment>; without hints for ns it tries
// ns::components.name (and its .index and last-segment forms), then
// ns::name, as the source framework's guessViewName does.
func ResolveComponent(ctx context.Context, name string) (string, bool) {
	dotted := strings.NewReplacer("/", ".", ":", ".").Replace
	ns, rest, namespaced := strings.Cut(name, "::")
	if !namespaced {
		return firstOf("components." + dotted(name))
	}
	rest = dotted(rest)
	if prefixes, ok := namespaceHints(ctx, ns); ok {
		for _, p := range prefixes {
			if v, ok := firstOf(p + rest); ok {
				return v, true
			}
		}
		return "", false
	}
	if v, ok := firstOf(ns + "::components." + rest); ok {
		return v, true
	}
	return firstOf(ns + "::" + rest)
}

// firstOf returns the first registered view of base, base.index and
// base.<last segment of base>.
func firstOf(base string) (string, bool) {
	last := base[strings.LastIndexAny(base, ".:")+1:]
	for _, v := range []string{base, base + ".index", base + "." + last} {
		if Exists(v) {
			return v, true
		}
	}
	return "", false
}

type namespaceKey struct{}

// WithNamespace returns ctx in which <x-ns::name> components resolve to
// the views named prefix+name, trying prefixes in order (the source
// framework's View::replaceNamespace with its hint paths, which Markdown
// mail uses to render the same template with HTML and then with text
// components). Prefixes are view-name prefixes such as
// "components.mail.html." or "mail::components.html.".
func WithNamespace(ctx context.Context, ns string, prefixes ...string) context.Context {
	cur, _ := ctx.Value(namespaceKey{}).(map[string][]string)
	next := make(map[string][]string, len(cur)+1)
	for k, v := range cur {
		next[k] = v
	}
	next[ns] = slices.Clone(prefixes)
	return context.WithValue(ctx, namespaceKey{}, next)
}

func namespaceHints(ctx context.Context, ns string) ([]string, bool) {
	if ctx == nil {
		return nil, false
	}
	m, _ := ctx.Value(namespaceKey{}).(map[string][]string)
	p, ok := m[ns]
	return p, ok
}

// Component renders the component name resolves to (see ComponentView)
// with the tag's attributes and slots: <x-dynamic-component>. The
// component's props are taken from attrs (by name or kebab-case name,
// converted with katana.As) and removed from them; a named slot fills
// the prop of the same name when there is one, else it goes to the
// component's Slots. A name no view resolves is an error wrapping
// ErrComponentNotFound.
func Component(w *katana.Writer, name string, attrs katana.Attributes, slot katana.Slot, slots map[string]katana.Slot) error {
	v, ok := ResolveComponent(w.Context(), name)
	if !ok {
		return fmt.Errorf("%w: %q", ErrComponentNotFound, name)
	}
	return Include(w, v, map[string]any{"attributes": attrs, "slot": slot, "slots": slots})
}
