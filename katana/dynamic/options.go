package dynamic

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/katana/expr"
)

// The default limits. Each can be changed with its option; a value of 0
// or less restores the default.
const (
	// DefaultMaxOutput is the largest output of one render, in bytes.
	DefaultMaxOutput = 8 << 20
	// DefaultMaxIterations is the most loop iterations of one render,
	// counting every loop, nested ones and those of included templates.
	DefaultMaxIterations = 100_000
	// DefaultMaxIncludeDepth is how deep @include, @each and @extends may
	// nest.
	DefaultMaxIncludeDepth = 16
	// DefaultMaxSize is the largest template source, in bytes.
	DefaultMaxSize = 1 << 20
)

// Loader returns the source of the template name, for @include,
// @extends, @each, @component and component tags (<x-alert> is the
// template components.alert). It returns an error wrapping [ErrNotFound] when
// there is no such template (@includeIf then renders nothing). Names are
// given with dots (partials.header), as the template wrote them with
// slashes replaced.
type Loader func(ctx context.Context, name string) (string, error)

// Option configures [Parse] and [RenderString].
type Option func(*config)

type config struct {
	name                                        string
	funcs                                       map[string]expr.Func
	funcErr                                     error
	loader                                      Loader
	components                                  map[string]Component
	maxOutput, maxIterations, maxDepth, maxSize int
}

func newConfig(opts []Option) *config {
	c := &config{name: "template"}
	for _, o := range opts {
		if o != nil {
			o(c)
		}
	}
	if c.maxOutput <= 0 {
		c.maxOutput = DefaultMaxOutput
	}
	if c.maxIterations <= 0 {
		c.maxIterations = DefaultMaxIterations
	}
	if c.maxDepth <= 0 {
		c.maxDepth = DefaultMaxIncludeDepth
	}
	if c.maxSize <= 0 {
		c.maxSize = DefaultMaxSize
	}
	return c
}

// WithName names the template in errors ("template" by default).
func WithName(name string) Option { return func(c *config) { c.name = name } }

// WithFuncs adds functions templates can call, replacing built-ins of
// the same name (except isset, empty and default). Each must have one
// of the shapes [expr.FuncOf] accepts; Parse fails otherwise. Several
// WithFuncs options add up.
func WithFuncs(funcs map[string]any) Option {
	return func(c *config) {
		fs, err := expr.Funcs(funcs)
		if err != nil {
			c.funcErr = err
			return
		}
		if c.funcs == nil {
			c.funcs = map[string]expr.Func{}
		}
		maps.Copy(c.funcs, fs)
	}
}

// WithLoader sets how @include, @each and @extends find other templates.
// Without a loader they fail with [ErrNotFound] (@includeIf renders
// nothing). Compiled views are never reached: only what the loader
// returns.
func WithLoader(l Loader) Option { return func(c *config) { c.loader = l } }

// Component is a component written in Go that runtime templates use as
// a tag (<x-name>), registered with [WithComponents]. Runtime templates
// cannot reach the components of compiled views: an application exposes
// the ones it chooses.
//
// RenderComponent writes the component to w (w.Context() is the
// render's context). c holds every attribute of the tag in its
// Attributes (no prop is taken out: the component reads what it needs,
// with c.Attributes.String("type") and the like), the tag's body in
// Slot and the named slots in Slots.
type Component interface {
	RenderComponent(w *katana.Writer, c katana.Component) error
}

// ComponentFunc is a function that is a [Component].
type ComponentFunc func(w *katana.Writer, c katana.Component) error

// RenderComponent calls f.
func (f ComponentFunc) RenderComponent(w *katana.Writer, c katana.Component) error { return f(w, c) }

// WithComponents registers components written in Go by tag name: the
// key "alert" is <x-alert>, "forms.input" is <x-forms.input> (and
// <x-forms:input>, <x-forms/input>). A registered name is used before
// the loader's templates. To expose a component of the compiled views,
// call view.Component in the function:
//
//	dynamic.WithComponents(map[string]dynamic.Component{
//		"alert": dynamic.ComponentFunc(func(w *katana.Writer, c katana.Component) error {
//			return view.Component(w, "alert", c.Attributes, c.Slot, c.Slots)
//		}),
//	})
//
// Several WithComponents options add up; the map is copied.
func WithComponents(components map[string]Component) Option {
	return func(c *config) {
		if c.components == nil {
			c.components = map[string]Component{}
		}
		for k, v := range components {
			c.components[componentKey(k)] = v
		}
	}
}

// componentKey writes a component tag name with dots ("::" kept).
func componentKey(name string) string {
	ns, rest, namespaced := strings.Cut(strings.TrimSpace(name), "::")
	dotted := strings.NewReplacer("/", ".", ":", ".").Replace
	if namespaced {
		return ns + "::" + dotted(rest)
	}
	return dotted(ns)
}

// WithTemplates is [WithLoader] over a fixed set of templates by name.
// The map is copied.
func WithTemplates(templates map[string]string) Option {
	m := make(map[string]string, len(templates))
	for k, v := range templates {
		m[normalizeName(k)] = v
	}
	return WithLoader(func(_ context.Context, name string) (string, error) {
		if src, ok := m[name]; ok {
			return src, nil
		}
		return "", fmt.Errorf("%w: %s (known: %s)", ErrNotFound, name, strings.Join(slices.Sorted(maps.Keys(m)), ", "))
	})
}

// WithMaxOutput limits the output of a render to n bytes
// ([DefaultMaxOutput]); a larger one fails with [ErrOutputLimit].
func WithMaxOutput(n int) Option { return func(c *config) { c.maxOutput = n } }

// WithMaxIterations limits the loop iterations of a render to n
// ([DefaultMaxIterations]); more fail with [ErrIterationLimit].
func WithMaxIterations(n int) Option { return func(c *config) { c.maxIterations = n } }

// WithMaxIncludeDepth limits the nesting of includes and layouts to n
// ([DefaultMaxIncludeDepth]); deeper fails with [ErrIncludeDepth], which
// also stops a template including itself.
func WithMaxIncludeDepth(n int) Option { return func(c *config) { c.maxDepth = n } }

// WithMaxSize limits template sources to n bytes ([DefaultMaxSize]); a
// larger one fails to parse with [ErrTooLarge].
func WithMaxSize(n int) Option { return func(c *config) { c.maxSize = n } }

// normalizeName writes a template name with dots.
func normalizeName(name string) string {
	return strings.ReplaceAll(strings.TrimSpace(name), "/", ".")
}
