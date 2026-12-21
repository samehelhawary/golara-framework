package bridge_test

import (
	"encoding/json"
	"errors"
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/bridge"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/routing"
	gtest "github.com/samehelhawary/golara-framework/testing"
	"github.com/samehelhawary/golara-framework/view"
)

// rootView is the "app" root view: the page in data-page.
type rootView struct{}

func (rootView) Name() string { return "app" }

func (rootView) Render(w *katana.Writer, data any) error {
	page, _ := data.(map[string]any)["page"].(string)
	w.Raw(`<div id="app" data-page="` + html.EscapeString(page) + `"></div>`)
	return nil
}

func init() { view.Register(rootView{}) }

var calls int

func routes(r *routing.Router) {
	r.Group(func(r *routing.Router) {
		r.Get("/posts", func(c *http.Ctx) error {
			bridge.Share(c, bridge.Props{"app": "blog", "title": "shared"})
			return bridge.Render(c, "Posts/Index", bridge.Props{
				"title": "Posts",
				"posts": []string{"a", "b"},
				"count": func() any { calls++; return 2 },
				"stats": bridge.Optional(func(*http.Ctx) (any, error) { return map[string]int{"views": 9}, nil }),
				"flash": bridge.Always("saved"),
			})
		})
		r.Get("/broken", func(c *http.Ctx) error {
			return bridge.Render(c, "Broken", bridge.Props{"x": func() (any, error) { return nil, errors.New("boom") }})
		})
		r.Post("/posts", func(c *http.Ctx) error {
			return routing.Redirect(c).To("/posts").
				WithErrors(map[string][]string{"title": {"The title is required.", "Too short."}}).Send()
		})
		r.Post("/comments", func(c *http.Ctx) error {
			return routing.Redirect(c).To("/posts").
				WithErrors(map[string][]string{"body": {"Write a comment."}}, "createComment").Send()
		})
		r.Put("/posts/1", func(c *http.Ctx) error { return routing.Redirect(c).To("/posts").Send() })
		r.Post("/away", func(c *http.Ctx) error { return bridge.Location(c, "https://example.com/pay") })
	}, routing.Middleware("web", bridge.Middleware))
}

func newApp(t *testing.T) *gtest.App {
	t.Helper()
	old := bridge.Default()
	bridge.SetDefault(bridge.New(bridge.Config{
		Version: func(*http.Ctx) string { return "v1" },
		Share:   func(*http.Ctx) (bridge.Props, error) { return bridge.Props{"app": "config", "auth": nil}, nil },
	}))
	t.Cleanup(func() { bridge.SetDefault(old) })
	calls = 0
	return gtest.NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).
			WithEnvLookup(func(string) (string, bool) { return "", false }).
			WithRouting(routes)
	}, gtest.Config("app.key", "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="))
}

var visit = map[string]string{"X-Bridge": "true", "X-Bridge-Version": "v1", "X-Requested-With": "XMLHttpRequest"}

func with(extra map[string]string) map[string]string {
	h := map[string]string{}
	for k, v := range visit {
		h[k] = v
	}
	for k, v := range extra {
		h[k] = v
	}
	return h
}

func page(t *testing.T, r *gtest.Response) bridge.Page {
	t.Helper()
	var p bridge.Page
	if err := json.Unmarshal(r.Body(), &p); err != nil {
		t.Fatalf("not a page: %v\n%s", err, r.Body())
	}
	return p
}

var dataPageRe = regexp.MustCompile(`data-page="([^"]*)"`)

func TestFirstVisitRendersTheRootView(t *testing.T) {
	app := newApp(t)

	r := app.Get("/posts?sort=new").AssertOk()

	m := dataPageRe.FindStringSubmatch(r.Content())
	if m == nil {
		t.Fatalf("no data-page in %s", r.Content())
	}
	var p bridge.Page
	if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &p); err != nil {
		t.Fatal(err)
	}
	if p.Component != "Posts/Index" || p.URL != "/posts?sort=new" || p.Version != "v1" {
		t.Errorf("page = %+v", p)
	}
	if p.Props["title"] != "Posts" || p.Props["app"] != "blog" || p.Props["count"] != 2.0 || p.Props["flash"] != "saved" {
		t.Errorf("props = %v", p.Props)
	}
	if _, ok := p.Props["stats"]; ok {
		t.Error("an optional prop was sent on a full visit")
	}
	if _, ok := p.Props["errors"].(map[string]any); !ok {
		t.Errorf("errors = %#v", p.Props["errors"])
	}
	if !strings.Contains(r.Header().Get("Vary"), "X-Bridge") {
		t.Errorf("Vary = %q", r.Header().Values("Vary"))
	}
}

func TestBridgeVisitGetsJSON(t *testing.T) {
	app := newApp(t)

	r := app.Get("/posts", visit).AssertOk()

	if r.Header().Get("X-Bridge") != "true" || !strings.HasPrefix(r.Header().Get("Content-Type"), "application/json") {
		t.Errorf("headers = %v", r.Header())
	}
	if vary := r.Header().Values("Vary"); strings.Count(strings.Join(vary, ","), "X-Bridge") != 1 {
		t.Errorf("Vary = %q", vary)
	}
	p := page(t, r)
	if p.Component != "Posts/Index" || len(p.Props["posts"].([]any)) != 2 {
		t.Errorf("page = %+v", p)
	}
}

func TestPartialReloads(t *testing.T) {
	app := newApp(t)

	p := page(t, app.Get("/posts", with(map[string]string{
		"X-Bridge-Partial-Component": "Posts/Index",
		"X-Bridge-Partial-Data":      "posts, stats",
	})))
	if calls != 0 {
		t.Error("a prop left out of a partial reload was computed")
	}
	got := []string{}
	for k := range p.Props {
		got = append(got, k)
	}
	want := map[string]bool{"posts": true, "stats": true, "errors": true, "flash": true}
	if len(got) != len(want) {
		t.Errorf("props %v, want the asked ones and the always ones", got)
	}
	for _, k := range got {
		if !want[k] {
			t.Errorf("unexpected prop %q", k)
		}
	}
	if p.Props["stats"].(map[string]any)["views"] != 9.0 {
		t.Errorf("stats = %v", p.Props["stats"])
	}

	p = page(t, app.Get("/posts", with(map[string]string{
		"X-Bridge-Partial-Component": "Posts/Index",
		"X-Bridge-Partial-Except":    "posts,flash",
	})))
	if _, ok := p.Props["posts"]; ok {
		t.Error("an excepted prop was sent")
	}
	if p.Props["flash"] != "saved" || p.Props["title"] != "Posts" {
		t.Errorf("props = %v", p.Props)
	}
	if _, ok := p.Props["stats"]; ok {
		t.Error("an optional prop was sent without being asked for")
	}

	// Another component's partial headers do not apply.
	p = page(t, app.Get("/posts", with(map[string]string{
		"X-Bridge-Partial-Component": "Users/Index",
		"X-Bridge-Partial-Data":      "posts",
	})))
	if _, ok := p.Props["title"]; !ok {
		t.Error("a partial reload of another component filtered the props")
	}
}

func TestStaleVersionGets409(t *testing.T) {
	app := newApp(t)

	r := app.Get("/posts?page=2", with(map[string]string{"X-Bridge-Version": "v0"})).AssertStatus(409)

	if loc := r.Header().Get("X-Bridge-Location"); !strings.HasSuffix(loc, "/posts?page=2") {
		t.Errorf("X-Bridge-Location = %q", loc)
	}
	// Without X-Bridge the version is not checked.
	app.Get("/posts", map[string]string{"X-Bridge-Version": "v0"}).AssertOk()
}

func TestRedirectAfterPutIs303(t *testing.T) {
	app := newApp(t)

	app.Put("/posts/1", nil, visit).AssertStatus(303).AssertRedirect("/posts")
	app.Put("/posts/1", nil).AssertStatus(302)
	app.Post("/posts", nil, visit).AssertStatus(302)
}

func TestValidationErrorsAreShared(t *testing.T) {
	app := newApp(t)

	app.Post("/posts", nil, visit).AssertRedirect("/posts")
	p := page(t, app.Get("/posts", visit))
	if errs := p.Props["errors"].(map[string]any); errs["title"] != "The title is required." {
		t.Errorf("errors = %v", errs)
	}

	// A bag the client names gets the default bag's errors, as a form
	// request without a bag of its own flashes them there.
	app.Post("/posts", nil, visit)
	p = page(t, app.Get("/posts", with(map[string]string{"X-Bridge-Error-Bag": "createPost"})))
	if bag, _ := p.Props["errors"].(map[string]any)["createPost"].(map[string]any); bag["title"] != "The title is required." {
		t.Errorf("errors = %v", p.Props["errors"])
	}

	// A bag the server flashed under the name is that bag.
	app.Post("/comments", nil, visit)
	p = page(t, app.Get("/posts", with(map[string]string{"X-Bridge-Error-Bag": "createComment"})))
	if bag, _ := p.Props["errors"].(map[string]any)["createComment"].(map[string]any); bag["body"] != "Write a comment." || len(bag) != 1 {
		t.Errorf("errors = %v", p.Props["errors"])
	}
}

func TestLocation(t *testing.T) {
	app := newApp(t)

	r := app.Post("/away", nil, visit).AssertStatus(409)
	if r.Header().Get("X-Bridge-Location") != "https://example.com/pay" {
		t.Errorf("X-Bridge-Location = %q", r.Header().Get("X-Bridge-Location"))
	}
	app.Post("/away", nil).AssertRedirect("https://example.com/pay")
}

func TestPropErrors(t *testing.T) {
	app := newApp(t)

	r := app.Get("/broken", visit)
	if r.Status() != 500 {
		t.Errorf("status %d", r.Status())
	}
}

func TestTestingHelpers(t *testing.T) {
	app := newApp(t)

	// The first visit's page comes from the root view, a visit's from JSON.
	for _, r := range []*gtest.Response{app.Get("/posts"), app.Get("/posts", visit)} {
		r.AssertBridge("Posts/Index", map[string]any{"title": "Posts", "posts.1": "b", "count": 2}).
			AssertBridgeMissing("stats", "posts.5")
	}
	if _, ok := app.Post("/away", nil).BridgePage(); ok {
		t.Error("a redirect is a Bridge page")
	}
}
