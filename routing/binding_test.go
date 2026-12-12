package routing

import (
	"errors"
	"fmt"
	"testing"

	goerrors "github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
)

type user struct{ id string }

type post struct {
	slug   string
	parent *user
}

func bindingRouter(t *testing.T) (*Router, *[]Binding) {
	t.Helper()
	var seen []Binding
	r := New()
	r.AliasMiddleware(MiddlewareBindings, Simple(SubstituteBindings(r)))
	RegisterBinding(r, "user", func(_ *http.Ctx, b Binding) (*user, error) {
		seen = append(seen, b)
		switch b.Value {
		case "missing":
			return nil, fmt.Errorf("find user: %w", ErrModelNotFound)
		case "gone":
			return nil, goerrors.HTTP(404)
		case "boom":
			return nil, errors.New("db down")
		}
		return &user{id: b.Value}, nil
	})
	RegisterBinding(r, "post", func(_ *http.Ctx, b Binding) (*post, error) {
		seen = append(seen, b)
		p := &post{slug: b.Value}
		if b.Scoped {
			p.parent = b.Parent.(*user)
		}
		return p, nil
	})
	return r, &seen
}

func showBound(c *http.Ctx) error {
	u, _ := Model[*user](c, "user")
	out := "user=" + u.id
	if p, ok := Model[*post](c, "post"); ok {
		out += " post=" + p.slug
		if p.parent != nil {
			out += " parent=" + p.parent.id
		}
	}
	out += " field=" + BindingField(c, "post")
	_, err := c.W.WriteString(out)
	return err
}

func TestSubstituteBindings(t *testing.T) {
	r, seen := bindingRouter(t)
	r.Get("users/{user}", showBound).Middleware(MiddlewareBindings)
	r.Get("users/{user}/posts/{post:slug}", showBound).Middleware(MiddlewareBindings)
	r.Get("scoped/{user}/{post}", showBound).Middleware(MiddlewareBindings).ScopeBindings()
	r.Get("unscoped/{user}/{post:slug}", showBound).Middleware(MiddlewareBindings).WithoutScopedBindings().WithTrashed()
	r.Get("plain/{user}/{post}", showBound).Middleware(MiddlewareBindings)
	r.Get("opt/{user}/{post?}", showBound).Middleware(MiddlewareBindings)
	r.Get("custom/{user}", showBound).Middleware(MiddlewareBindings).Missing(func(c *http.Ctx, err error) error {
		if !errors.Is(err, ErrModelNotFound) {
			t.Errorf("missing got %v", err)
		}
		return c.Redirect(302, "/elsewhere")
	})
	r.Get("nobind/{other}", text("ok")).Middleware(MiddlewareBindings)

	cases := []struct{ path, want string }{
		{"/users/1", "user=1 field="},
		{"/users/1/posts/hello", "user=1 post=hello parent=1 field=slug"},
		{"/scoped/2/p", "user=2 post=p parent=2 field="},
		{"/unscoped/3/q", "user=3 post=q field=slug"},
		{"/plain/4/r", "user=4 post=r field="},
		{"/opt/5", "user=5 field="},
		{"/nobind/x", "ok"},
	}
	for _, tc := range cases {
		if w := serve(t, r, "GET", tc.path); w.Code != 200 || w.Body.String() != tc.want {
			t.Errorf("%s: got %d %q, want %q", tc.path, w.Code, w.Body.String(), tc.want)
		}
	}
	last := (*seen)[len(*seen)-1]
	if last.Param != "user" || last.Value != "5" {
		t.Fatalf("last binding = %+v", last)
	}
	var trashed bool
	for _, b := range *seen {
		if b.Value == "q" {
			trashed = b.WithTrashed && !b.Scoped && b.Field == "slug"
		}
	}
	if !trashed {
		t.Fatal("WithTrashed/WithoutScopedBindings not passed to resolver")
	}

	if w := serve(t, r, "GET", "/users/missing"); w.Code != 404 {
		t.Errorf("missing: %d", w.Code)
	}
	if w := serve(t, r, "GET", "/users/gone"); w.Code != 404 {
		t.Errorf("gone: %d", w.Code)
	}
	if w := serve(t, r, "GET", "/users/boom"); w.Code != 500 {
		t.Errorf("boom: %d", w.Code)
	}
	if w := serve(t, r, "GET", "/custom/missing"); w.Code != 302 || w.Header().Get("Location") != "/elsewhere" {
		t.Errorf("custom missing: %d %q", w.Code, w.Header().Get("Location"))
	}
	if !r.HasBinding("user") || r.HasBinding("other") {
		t.Fatal("HasBinding")
	}
}

func TestSubstituteBindingsWithoutBinders(t *testing.T) {
	r := New()
	r.Get("a/{x}", text("ok")).Middleware(SubstituteBindings(r))
	if w := serve(t, r, "GET", "/a/1"); w.Body.String() != "ok" {
		t.Fatal(w.Body.String())
	}
	c := ctxFor(t, "GET", "/")
	if err := SubstituteBindings(r)(func(*http.Ctx) error { return nil })(c); err != nil {
		t.Fatal(err)
	}
	if BindingField(c, "x") != "" {
		t.Fatal("no route, no field")
	}
	SetModel(c, "x", 5)
	if v, ok := Model[int](c, "x"); !ok || v != 5 {
		t.Fatal("SetModel/Model")
	}
	if _, ok := Model[string](c, "x"); ok {
		t.Fatal("wrong type must not match")
	}
}
