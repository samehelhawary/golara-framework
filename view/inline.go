package view

import (
	"context"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/katana/dynamic"
)

// RenderInline renders the template source src with data at run time
// (package katana/dynamic) and returns the output: for templates stored
// in a database or edited by users, which golara gen views cannot
// compile. The template may call shared("key") to read data shared with
// every view, besides the functions opts pass with dynamic.WithFuncs.
// Its @include and @extends reach only the templates of a
// dynamic.WithTemplates or dynamic.WithLoader option, never compiled
// views. To render one template often, parse it once with dynamic.Parse
// and call its Execute method.
func RenderInline(ctx context.Context, src string, data map[string]any, opts ...dynamic.Option) (string, error) {
	t, err := dynamic.Parse(src, InlineOptions(opts...)...)
	if err != nil {
		return "", err
	}
	w := katana.Acquire(ctx)
	defer katana.Release(w)
	if err := t.Render(w, data); err != nil {
		return "", err
	}
	return w.String(), nil
}

// InlineOptions returns opts preceded by the options RenderInline adds:
// the shared() function. Pass them to dynamic.Parse to parse a template
// once with the same functions.
func InlineOptions(opts ...dynamic.Option) []dynamic.Option {
	shared := dynamic.WithFuncs(map[string]any{
		"shared": func(ctx context.Context, args ...any) (any, error) {
			if len(args) == 0 {
				return nil, nil
			}
			key, _ := args[0].(string)
			v, ok := SharedValue(ctx, key)
			if !ok && len(args) > 1 {
				return args[1], nil
			}
			return v, nil
		},
	})
	return append([]dynamic.Option{shared}, opts...)
}
