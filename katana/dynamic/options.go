package dynamic

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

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
// @extends and @each. It returns an error wrapping [ErrNotFound] when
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
