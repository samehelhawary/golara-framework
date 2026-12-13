package dynamic

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/katana"
)

// Template is a parsed runtime template. It is immutable once parsed and
// safe for concurrent use: any number of goroutines may call Execute or
// Render at once.
type Template struct {
	name    string
	li      *lineIndex
	nodes   []node
	props   []prop
	aware   []prop
	extends *includeNode
	cfg     *config
	set     *templateSet
}

// templateSet caches the templates a root template's loader returned,
// shared by the root and every template it loads.
type templateSet struct {
	mu     sync.Mutex
	byName map[string]*Template
	comps  map[string]*Template // component tag names resolved to templates
}

// Name returns the template's name, as errors show it.
func (t *Template) Name() string { return t.name }

// Parse parses a template from src. Options set its name, the functions
// it may call, the loader of the templates it includes or extends, and
// the limits; they apply to every template it loads. Syntax errors,
// unsupported directives and calls of unknown functions are reported
// here, as *[Error] values with the line and column.
func Parse(src string, opts ...Option) (*Template, error) {
	cfg := newConfig(opts)
	if cfg.funcErr != nil {
		return nil, cfg.funcErr
	}
	return parseWith(src, cfg.name, cfg, &templateSet{byName: map[string]*Template{}})
}

// MustParse is Parse that panics on error, for templates known at build
// time.
func MustParse(src string, opts ...Option) *Template {
	t, err := Parse(src, opts...)
	if err != nil {
		panic(err)
	}
	return t
}

func parseWith(src, name string, cfg *config, set *templateSet) (*Template, error) {
	src = strings.TrimPrefix(src, "\uFEFF")
	t := &Template{name: name, li: newLineIndex(name, src), cfg: cfg, set: set}
	if len(src) > cfg.maxSize {
		return nil, t.li.errorAt(0, "the template has "+strconv.Itoa(len(src))+" bytes, over the limit of "+strconv.Itoa(cfg.maxSize), ErrTooLarge)
	}
	tree, err := parseTree(src, t.li)
	if err != nil {
		return nil, err
	}
	c := &compiler{t: t, cfg: cfg}
	if t.nodes, err = c.nodes(tree); err != nil {
		return nil, err
	}
	return t, nil
}

// RenderString parses the template source src and renders it with data
// to w: Parse followed by Execute. To render one template many times,
// parse it once.
func RenderString(ctx context.Context, w io.Writer, src string, data map[string]any, opts ...Option) error {
	t, err := Parse(src, opts...)
	if err != nil {
		return err
	}
	return t.Execute(ctx, w, data)
}

// Execute renders the template with data and writes the output to dst.
// Nothing is written when the render fails. data is read, never
// changed.
func (t *Template) Execute(ctx context.Context, dst io.Writer, data map[string]any) error {
	w := katana.Acquire(ctx)
	defer katana.Release(w)
	if err := t.Render(w, data); err != nil {
		return err
	}
	_, err := w.WriteTo(dst)
	return err
}

// ExecuteFragment renders the template with data and writes only the
// named fragments (@fragment("name") … @endfragment), in the order
// given, as view.RenderFragment does for compiled views (htmx and Turbo
// responses). A name the render did not reach is an error wrapping
// [ErrFragmentNotFound], and nothing is written.
func (t *Template) ExecuteFragment(ctx context.Context, dst io.Writer, data map[string]any, fragments ...string) error {
	if len(fragments) == 0 {
		return errors.Join(ErrFragmentNotFound, errors.New("no fragment names given"))
	}
	w := katana.Acquire(ctx)
	defer katana.Release(w)
	w.CollectFragments(fragments...)
	if err := t.Render(w, data); err != nil {
		return err
	}
	parts := make([]katana.HTML, len(fragments))
	for i, name := range fragments {
		h, ok := w.Fragment(name)
		if !ok {
			return errors.Join(ErrFragmentNotFound, errors.New("no fragment "+strconv.Quote(name)+" in "+t.name))
		}
		parts[i] = h
	}
	for _, p := range parts {
		if _, err := io.WriteString(dst, string(p)); err != nil {
			return err
		}
	}
	return nil
}

// ExecuteString renders the template with data and returns the output.
func (t *Template) ExecuteString(ctx context.Context, data map[string]any) (string, error) {
	w := katana.Acquire(ctx)
	defer katana.Release(w)
	if err := t.Render(w, data); err != nil {
		return "", err
	}
	return w.String(), nil
}

// Render renders the template with data into w, the writer compiled
// views write to: an HTTP response or another view's render. Its output
// limit counts from what w holds already.
func (t *Template) Render(w *katana.Writer, data map[string]any) error {
	ctx := w.Context()
	r := &renderer{ctx: ctx, w: w, cfg: t.cfg, set: t.set, start: w.Len()}
	if err := r.run(t, &scope{vars: data, funcs: t.cfg.funcs}); err != nil {
		return err
	}
	return w.Err()
}

// load returns the template name from the loader, parsed once per set.
func (r *renderer) load(name string) (*Template, error) {
	name = normalizeName(name)
	r.set.mu.Lock()
	t, ok := r.set.byName[name]
	r.set.mu.Unlock()
	if ok {
		return t, nil
	}
	if r.cfg.loader == nil {
		return nil, errors.Join(ErrNotFound, errors.New("no loader: pass dynamic.WithTemplates or dynamic.WithLoader to include "+strconv.Quote(name)))
	}
	src, err := r.cfg.loader(r.ctx, name)
	if err != nil {
		return nil, err
	}
	t, err = parseWith(src, name, r.cfg, r.set)
	if err != nil {
		return nil, err
	}
	r.set.mu.Lock()
	if have, ok := r.set.byName[name]; ok {
		t = have
	} else {
		r.set.byName[name] = t
	}
	r.set.mu.Unlock()
	return t, nil
}
