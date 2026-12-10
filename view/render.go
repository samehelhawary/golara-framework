package view

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/samehelhawary/golara-framework/katana"
)

// ErrFragmentNotFound is returned (wrapped, with the name) when a
// requested fragment was not rendered by the view.
var ErrFragmentNotFound = errors.New("view: fragment not found")

// Render renders the view name with data and writes it to dst. Nothing
// is written when the render fails.
func Render(ctx context.Context, dst io.Writer, name string, data any) error {
	return execute(ctx, dst, nil, func(w *katana.Writer) error { return Include(w, name, data) })
}

// RenderString renders the view name with data and returns the output.
func RenderString(ctx context.Context, name string, data any) (string, error) {
	w := katana.Acquire(ctx)
	defer katana.Release(w)
	if err := renderInto(w, func(w *katana.Writer) error { return Include(w, name, data) }); err != nil {
		return "", err
	}
	return w.String(), nil
}

// RenderFragment renders the view name with data and writes only the
// named fragments, in the order given (the source framework's
// View::fragments, used for htmx and Turbo responses).
func RenderFragment(ctx context.Context, dst io.Writer, name string, data any, fragments ...string) error {
	return execute(ctx, dst, fragmentList(fragments), func(w *katana.Writer) error { return Include(w, name, data) })
}

// RenderFunc renders a generated view function, such as
// views.PostsShow, and writes the output to dst on success.
func RenderFunc[D any](ctx context.Context, dst io.Writer, fn func(*katana.Writer, D) error, data D) error {
	return execute(ctx, dst, nil, func(w *katana.Writer) error { return fn(w, data) })
}

// RenderFuncFragment renders a generated view function and writes only
// the named fragments.
func RenderFuncFragment[D any](ctx context.Context, dst io.Writer, fn func(*katana.Writer, D) error, data D, fragments ...string) error {
	return execute(ctx, dst, fragmentList(fragments), func(w *katana.Writer) error { return fn(w, data) })
}

// fragmentList makes an empty request distinct from "no fragments".
func fragmentList(names []string) []string {
	if names == nil {
		return []string{}
	}
	return names
}

func execute(ctx context.Context, dst io.Writer, fragments []string, fn func(*katana.Writer) error) error {
	w := katana.Acquire(ctx)
	defer katana.Release(w)
	if fragments != nil {
		if len(fragments) == 0 {
			return fmt.Errorf("%w: no fragment names given", ErrFragmentNotFound)
		}
		w.CollectFragments(fragments...)
	}
	if err := renderInto(w, fn); err != nil {
		return err
	}
	if fragments == nil {
		_, err := w.WriteTo(dst)
		return err
	}
	parts, err := Fragments(w, fragments...)
	if err != nil {
		return err
	}
	for _, p := range parts {
		if _, err := io.WriteString(dst, string(p)); err != nil {
			return err
		}
	}
	return nil
}

// renderInto runs fn and returns its error or the writer's.
func renderInto(w *katana.Writer, fn func(*katana.Writer) error) error {
	if err := fn(w); err != nil {
		return err
	}
	return w.Err()
}

// Fragments returns the collected fragments of a render, in the order
// given; w must have been set up with CollectFragments.
func Fragments(w *katana.Writer, names ...string) ([]katana.HTML, error) {
	out := make([]katana.HTML, 0, len(names))
	for _, n := range names {
		h, ok := w.Fragment(n)
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrFragmentNotFound, n)
		}
		out = append(out, h)
	}
	return out, nil
}
