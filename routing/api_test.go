package routing

import (
	stderrors "errors"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

func TestVerifySignature(t *testing.T) {
	now := time.Unix(1700000000, 0)
	chrono.SetDefault(t, chrono.NewFake(now))
	_, g := signedSetup(t)
	u := g.For(ctxFor(t, "GET", "http://www.foo.com/"))

	signed := must(t)(u.SignedRoute("foo"))
	if err := g.VerifySignature(ctxFor(t, "GET", signed)); err != nil {
		t.Fatalf("valid: %v", err)
	}
	if err := g.For(ctxFor(t, "GET", signed)).VerifySignature(); err != nil {
		t.Fatalf("URL.VerifySignature: %v", err)
	}
	if err := g.VerifySignature(ctxFor(t, "GET", signed+"&x=1")); !stderrors.Is(err, ErrInvalidSignature) {
		t.Errorf("tampered: %v", err)
	}
	if err := g.VerifySignature(ctxFor(t, "GET", signed+"&x=1&y=2"), Ignore("x"), IgnoreFunc(func(p string) bool { return p == "y" })); err != nil {
		t.Errorf("Ignore and IgnoreFunc combine: %v", err)
	}
	if err := g.VerifySignature(ctxFor(t, "GET", signed), Relative()); !stderrors.Is(err, ErrInvalidSignature) {
		t.Errorf("absolute URL checked as relative: %v", err)
	}
	rel := must(t)(u.SignedRoutePath("foo"))
	if err := g.VerifySignature(ctxFor(t, "GET", "http://other.host"+rel), Relative()); err != nil {
		t.Errorf("relative: %v", err)
	}

	expired := must(t)(u.TemporarySignedRoute("foo", now.Add(-time.Second)))
	err := g.VerifySignature(ctxFor(t, "GET", expired))
	if !stderrors.Is(err, ErrSignatureExpired) || stderrors.Is(err, ErrInvalidSignature) {
		t.Errorf("expired: %v", err)
	}
}

func TestDeprecatedRoutingAliases(t *testing.T) {
	r := New()
	r.Group(func(g *Router) {
		g.Get("users", echoParams).As("users")
	}, Prefix("admin"), Name("admin."))
	r.Group(func(g *Router) {
		g.Get("posts", echoParams).As("posts")
	}, As("blog."))
	r.Get("o/{id}", echoParams).WhereUuid("id")
	r.Redirect("old", "/new")
	r.PermanentRedirect("gone", "/new")
	Bind(r, "thing", func(_ *http.Ctx, b Binding) (string, error) { return b.Value, nil })
	if !r.HasBinding("thing") {
		t.Error("Bind did not register")
	}
	if _, ok := r.ByName("admin.users"); !ok {
		t.Error("Name group option")
	}
	if _, ok := r.ByName("blog.posts"); !ok {
		t.Error("As group option")
	}
	if rec := serve(t, r, "GET", "/old"); rec.Code != 302 {
		t.Errorf("Redirect: %d", rec.Code)
	}
	if rec := serve(t, r, "GET", "/gone"); rec.Code != 301 {
		t.Errorf("PermanentRedirect: %d", rec.Code)
	}
	if rec := serve(t, r, "GET", "/o/not-a-uuid"); rec.Code != 404 {
		t.Errorf("WhereUuid: %d", rec.Code)
	}

	var name string
	var is bool
	r2 := New()
	r2.Get("p", func(c *http.Ctx) error {
		name, is = CurrentRouteName(c), Is(c, "posts.*")
		return nil
	}).As("posts.index")
	serve(t, r2, "GET", "/p")
	if name != "posts.index" || !is {
		t.Errorf("CurrentRouteName/Is = %q %v", name, is)
	}
}

func TestResourceOptionsStillApply(t *testing.T) {
	r := New()
	r.Resource("photos", fullController{}, Only("index", "show"))
	var names []string
	for _, rt := range r.Routes() {
		names = append(names, rt.Name())
	}
	if got := strings.Join(names, ","); got != "photos.index,photos.show" {
		t.Errorf("routes = %s", got)
	}
}
