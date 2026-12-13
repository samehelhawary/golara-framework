package http

import (
	stderrors "errors"
	stdhttp "net/http"
	"strconv"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/katana/dynamic"
	"github.com/samehelhawary/golara-framework/view"
)

// View renders the view name with data as text/html (the source
// framework's view() response). A zero status means 200, or the status
// set with Status. Nothing is sent when the render fails; the error is
// returned for the error handler.
func (c *Ctx) View(status int, name string, data any) error {
	observeView(c, name, data)
	return c.sendView(status, nil, func(w *katana.Writer) error { return view.Include(w, name, data) })
}

// ViewFragment renders the view name and sends only the named fragments,
// in order (View::fragment / fragments, for htmx and Turbo responses).
func (c *Ctx) ViewFragment(status int, name string, data any, fragments ...string) error {
	observeView(c, name, data)
	return c.sendView(status, fragmentNames(fragments), func(w *katana.Writer) error { return view.Include(w, name, data) })
}

// RenderView renders a generated view function, such as views.PostsShow,
// as text/html: the typed form of Ctx.View.
func RenderView[D any](c *Ctx, status int, fn func(*katana.Writer, D) error, data D) error {
	observeTypedView(c, data)
	return c.sendView(status, nil, func(w *katana.Writer) error { return fn(w, data) })
}

// RenderViewFragment renders a generated view function and sends only
// the named fragments.
func RenderViewFragment[D any](c *Ctx, status int, fn func(*katana.Writer, D) error, data D, fragments ...string) error {
	observeTypedView(c, data)
	return c.sendView(status, fragmentNames(fragments), func(w *katana.Writer) error { return fn(w, data) })
}

// RenderTemplate renders a template parsed at run time (dynamic.Parse,
// for templates stored in a database or edited by users) with data as
// text/html, as Ctx.View renders a compiled view: nothing is sent when
// the render fails. Parse the template once and reuse it.
func RenderTemplate(c *Ctx, status int, t *dynamic.Template, data map[string]any) error {
	return c.sendView(status, nil, func(w *katana.Writer) error { return t.Render(w, data) })
}

func fragmentNames(names []string) []string {
	if names == nil {
		return []string{}
	}
	return names
}

func (c *Ctx) sendView(status int, fragments []string, fn func(*katana.Writer) error) error {
	w := katana.Acquire(katana.WithRequest(c, c))
	defer katana.Release(w)
	if fragments != nil {
		if len(fragments) == 0 {
			return view.ErrFragmentNotFound
		}
		w.CollectFragments(fragments...)
	}
	err := fn(w)
	if err == nil {
		err = w.Err()
	}
	if err != nil {
		return err
	}
	var parts []katana.HTML
	if fragments != nil {
		if parts, err = view.Fragments(w, fragments...); err != nil {
			return err
		}
	}
	c.setContentType("text/html; charset=utf-8")
	c.W.WriteHeader(c.status(status, stdhttp.StatusOK))
	if fragments == nil {
		_, err = c.W.Write(w.Bytes())
		return err
	}
	for _, p := range parts {
		if _, err = c.W.WriteString(string(p)); err != nil {
			return err
		}
	}
	return nil
}

// ViewErrorPages is the RenderOptions.View hook rendering error pages
// with views, as the source framework's exception handler does: the view
// errors.<status> (errors.404, …), else errors.4xx or errors.5xx. It
// declines when none is registered. The view receives the map
// {"status": int, "message": string, "error": error}, keyed by prop name;
// a view without those props is rendered with its defaults.
func ViewErrorPages(c *Ctx, status int, err error) (bool, error) {
	code := strconv.Itoa(status)
	names := []string{"errors." + code}
	if len(code) == 3 && (code[0] == '4' || code[0] == '5') {
		names = append(names, "errors."+code[:1]+"xx")
	}
	v, ferr := view.First(names...)
	if ferr != nil {
		return false, nil
	}
	data := map[string]any{"status": status, "message": statusMessage(status, err, hasStatus(err)), "error": err}
	rerr := c.sendView(status, nil, func(w *katana.Writer) error {
		mark := w.Len()
		verr := v.Render(w, data)
		if stderrors.Is(verr, view.ErrDataType) {
			w.Truncate(mark)
			verr = v.Render(w, nil)
		}
		return verr
	})
	return true, rerr
}
