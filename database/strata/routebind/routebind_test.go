package routebind

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

type rbUser struct {
	strata.Model
	ID    int64
	Name  string
	Posts []*rbPost
	Teams []*rbTeam
}

type rbPost struct {
	strata.Model
	ID        int64
	UserID    int64
	Slug      string
	DeletedAt *time.Time
	Tags      []*rbTag
}

type rbTag struct {
	strata.Model
	ID   int64
	Name string
}

// rbTeam binds on its slug by default and narrows every binding query.
type rbTeam struct {
	strata.Model
	ID     int64
	UserID int64
	Slug   string
	Active bool
}

func (*rbTeam) RouteKeyName() string { return "slug" }

func (*rbTeam) RouteBindingQuery(q *strata.Q[*rbTeam], value, field string) *strata.Q[*rbTeam] {
	return q.Where(field, value).Where("active", true)
}

// rbCode resolves itself.
type rbCode struct {
	strata.Model
	ID   int64
	Code string
}

func (c *rbCode) ResolveRouteBinding(_ context.Context, value, field string) (bool, error) {
	switch value {
	case "boom":
		return false, errors.New("lookup failed")
	case "none":
		return false, nil
	}
	c.Code = value + "/" + field
	return true, nil
}

// ChildRouteBindingRelation maps the {team} child to the teams relation.
func (*rbUser) ChildRouteBindingRelation(child string) string {
	if child == "squad" {
		return "teams"
	}
	return ""
}

var (
	userPosts = &strata.Relation[*rbUser, *rbPost]{Name: "posts", Kind: strata.HasMany, Many: func(m *rbUser) *[]*rbPost { return &m.Posts }}
	userTeams = &strata.Relation[*rbUser, *rbTeam]{Name: "teams", Kind: strata.HasMany, Many: func(m *rbUser) *[]*rbTeam { return &m.Teams }}
	postTags  = &strata.Relation[*rbPost, *rbTag]{Name: "tags", Kind: strata.BelongsToMany, Many: func(m *rbPost) *[]*rbTag { return &m.Tags }}
)

func init() {
	strata.Register(&strata.Meta[*rbUser]{
		Name: "User", Table: "rb_users", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns:   []string{"id", "name"},
		Ptr:       func(m *rbUser, i int) any { return []any{&m.ID, &m.Name}[i] },
		Value:     func(m *rbUser, i int) any { return []any{m.ID, m.Name}[i] },
		Model:     func(m *rbUser) *strata.Model { return &m.Model },
		Relations: []strata.Relationship[*rbUser]{userPosts, userTeams},
	})
	strata.Register(&strata.Meta[*rbPost]{
		Name: "Post", Table: "rb_posts", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true, SoftDelete: "deleted_at",
		Columns:   []string{"id", "user_id", "slug", "deleted_at"},
		Ptr:       func(m *rbPost, i int) any { return []any{&m.ID, &m.UserID, &m.Slug, &m.DeletedAt}[i] },
		Value:     func(m *rbPost, i int) any { return []any{m.ID, m.UserID, m.Slug, m.DeletedAt}[i] },
		Model:     func(m *rbPost) *strata.Model { return &m.Model },
		Relations: []strata.Relationship[*rbPost]{postTags},
	})
	strata.Register(&strata.Meta[*rbTag]{
		Name: "Tag", Table: "rb_tags", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "name"},
		Ptr:     func(m *rbTag, i int) any { return []any{&m.ID, &m.Name}[i] },
		Value:   func(m *rbTag, i int) any { return []any{m.ID, m.Name}[i] },
		Model:   func(m *rbTag) *strata.Model { return &m.Model },
	})
	strata.Register(&strata.Meta[*rbTeam]{
		Name: "Team", Table: "rb_teams", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "user_id", "slug", "active"},
		Ptr:     func(m *rbTeam, i int) any { return []any{&m.ID, &m.UserID, &m.Slug, &m.Active}[i] },
		Value:   func(m *rbTeam, i int) any { return []any{m.ID, m.UserID, m.Slug, m.Active}[i] },
		Model:   func(m *rbTeam) *strata.Model { return &m.Model },
	})
	strata.Register(&strata.Meta[*rbCode]{
		Name: "Code", Table: "rb_codes", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns: []string{"id", "code"},
		Ptr:     func(m *rbCode, i int) any { return []any{&m.ID, &m.Code}[i] },
		Value:   func(m *rbCode, i int) any { return []any{m.ID, m.Code}[i] },
		Model:   func(m *rbCode) *strata.Model { return &m.Model },
	})
}

func setup(t *testing.T) {
	t.Helper()
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() {
		database.SetDefault(prev)
		_ = m.Close()
	})
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, s := range []string{
		"create table rb_users (id integer primary key, name text not null)",
		"create table rb_posts (id integer primary key, user_id integer not null, slug text not null, deleted_at datetime)",
		"create table rb_tags (id integer primary key, name text not null)",
		"create table post_tag (post_id integer not null, tag_id integer not null)",
		"create table rb_teams (id integer primary key, user_id integer not null, slug text not null, active boolean not null)",
		"insert into rb_users (id, name) values (1, 'taylor'), (2, 'abigail')",
		"insert into rb_posts (id, user_id, slug, deleted_at) values (1, 1, 'hello', null), (2, 2, 'other', null), (3, 1, 'gone', '2026-01-01 00:00:00')",
		"insert into rb_tags (id, name) values (1, 'go'), (2, 'php')",
		"insert into post_tag (post_id, tag_id) values (1, 1)",
		"insert into rb_teams (id, user_id, slug, active) values (1, 1, 'core', 1), (2, 1, 'old', 0), (3, 2, 'docs', 1)",
	} {
		if err := conn.Statement(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
}

func show(c *http.Ctx) error {
	var parts []string
	if u, ok := Get[*rbUser](c, "user"); ok {
		parts = append(parts, "user="+u.Name)
	}
	if p, ok := Get[*rbPost](c, "post"); ok {
		parts = append(parts, "post="+p.Slug)
	}
	if tg, ok := Get[*rbTag](c, "tag"); ok {
		parts = append(parts, "tag="+tg.Name)
	}
	for _, name := range []string{"team", "squad"} {
		if tm, ok := Get[*rbTeam](c, name); ok {
			parts = append(parts, name+"="+tm.Slug)
		}
	}
	if cd, ok := Get[*rbCode](c, "code"); ok {
		parts = append(parts, "code="+cd.Code)
	}
	if cat, ok := routing.Model[category](c, "category"); ok {
		parts = append(parts, "category="+string(cat))
	}
	if n, ok := routing.Model[level](c, "level"); ok {
		parts = append(parts, "level="+string(rune('0'+n)))
	}
	_, err := c.W.WriteString(strings.Join(parts, " "))
	return err
}

type category string

type level int

func router(t *testing.T) *routing.Router {
	t.Helper()
	r := routing.New()
	r.AliasMiddleware(routing.MiddlewareBindings, routing.Simple(routing.SubstituteBindings(r)))
	Model[*rbUser](r, "user")
	Model[*rbPost](r, "post")
	Model[*rbTag](r, "tag")
	Model[*rbTeam](r, "team")
	Model[*rbTeam](r, "squad")
	Model[*rbCode](r, "code")
	Enum(r, "category", category("fruits"), category("people"))
	Enum(r, "level", level(1), level(2))
	return r
}

func serve(r *routing.Router, path string) (int, string) {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w.Code, w.Body.String()
}

// Source: ImplicitRouteBindingTest, RoutingRouteTest implicit binding.
func TestImplicitBinding(t *testing.T) {
	setup(t)
	r := router(t)
	mw := routing.MiddlewareBindings
	r.Get("users/{user}", show).Middleware(mw)
	r.Get("by-name/{user:name}", show).Middleware(mw)
	r.Get("posts/{post}", show).Middleware(mw)
	r.Get("trashed/{post}", show).Middleware(mw).WithTrashed()
	r.Get("users/{user}/posts/{post:slug}", show).Middleware(mw)
	r.Get("scoped/{user}/{post}", show).Middleware(mw).ScopeBindings()
	r.Get("scoped-trashed/{user}/{post:slug}", show).Middleware(mw).WithTrashed()
	r.Get("unscoped/{user}/{post:slug}", show).Middleware(mw).WithoutScopedBindings()
	r.Get("posts/{post}/tags/{tag:name}", show).Middleware(mw)
	r.Get("teams/{team}", show).Middleware(mw)
	r.Get("users/{user}/squads/{squad:slug}", show).Middleware(mw)
	r.Get("codes/{code}", show).Middleware(mw)
	r.Get("codes/{code:x}/field", show).Middleware(mw)
	r.Get("categories/{category}", show).Middleware(mw)
	r.Get("levels/{level}", show).Middleware(mw)

	for _, tc := range []struct {
		path string
		code int
		want string
	}{
		{"/users/1", 200, "user=taylor"},
		{"/users/9", 404, ""},
		{"/users/abc", 404, ""},
		{"/by-name/abigail", 200, "user=abigail"},
		{"/posts/1", 200, "post=hello"},
		{"/posts/3", 404, ""},
		{"/trashed/3", 200, "post=gone"},
		// Scoped through the parent's "posts" relation.
		{"/users/1/posts/hello", 200, "user=taylor post=hello"},
		{"/users/2/posts/hello", 404, ""},
		{"/users/1/posts/gone", 404, ""},
		{"/scoped-trashed/1/gone", 200, "user=taylor post=gone"},
		{"/scoped/1/1", 200, "user=taylor post=hello"},
		{"/scoped/2/1", 404, ""},
		{"/unscoped/2/hello", 200, "user=abigail post=hello"},
		// belongsToMany: the field is qualified with the related table.
		{"/posts/1/tags/go", 200, "post=hello tag=go"},
		{"/posts/1/tags/php", 404, ""},
		// RouteKeyName and RouteBindingQuery.
		{"/teams/core", 200, "team=core"},
		{"/teams/old", 404, ""},
		// ChildRouteBindingRelation picks the parent's relation.
		{"/users/1/squads/core", 200, "user=taylor squad=core"},
		{"/users/2/squads/core", 404, ""},
		// ResolveRouteBinding replaces the lookup.
		{"/codes/abc", 200, "code=abc/"},
		{"/codes/abc/field", 200, "code=abc/x"},
		{"/codes/none", 404, ""},
		{"/codes/boom", 500, ""},
		// Backed enums.
		{"/categories/fruits", 200, "category=fruits"},
		{"/categories/cars", 404, ""},
		{"/levels/2", 200, "level=2"},
		{"/levels/3", 404, ""},
	} {
		code, body := serve(r, tc.path)
		if code != tc.code || (tc.code == 200 && body != tc.want) {
			t.Errorf("%s: %d %q, want %d %q", tc.path, code, body, tc.code, tc.want)
		}
	}
}

// Source: the ModelNotFoundException message and the route's missing
// handler.
func TestMissingAndErrors(t *testing.T) {
	setup(t)
	r := router(t)
	var got error
	r.Get("users/{user}", show).Middleware(routing.MiddlewareBindings).Missing(func(c *http.Ctx, err error) error {
		got = err
		return c.Redirect(302, "/")
	})
	if code, _ := serve(r, "/users/7"); code != 302 {
		t.Fatalf("missing handler not used: %d", code)
	}
	var nf *NotFoundError
	if !errors.As(got, &nf) || got.Error() != "No query results for model [User] 7" ||
		!errors.Is(got, routing.ErrModelNotFound) || !errors.Is(got, strata.ErrModelNotFound) || nf.StatusCode() != 404 {
		t.Errorf("err = %v", got)
	}
	e := &EnumNotFoundError{Enum: "routebind.category", Value: "cars"}
	if e.Error() != "Case [cars] not found on Backed Enum [routebind.category]." || e.StatusCode() != 404 || !errors.Is(e, routing.ErrModelNotFound) {
		t.Errorf("enum err = %v", e)
	}
}

// A child whose parent has no matching relation is a server error, as
// the source's missing relationship method.
func TestScopedWithoutRelation(t *testing.T) {
	setup(t)
	r := router(t)
	r.Get("tags/{tag}/posts/{post:slug}", show).Middleware(routing.MiddlewareBindings)
	r.Get("posts/{post}/users/{user:name}", show).Middleware(routing.MiddlewareBindings)
	if code, _ := serve(r, "/tags/1/posts/hello"); code != 500 {
		t.Errorf("tag has no posts relation: %d", code)
	}
	// rbPost has no "users" relation either.
	if code, _ := serve(r, "/posts/1/users/taylor"); code != 500 {
		t.Errorf("post has no users relation: %d", code)
	}
}

// Source: resolveChildRouteBindingUsing — the Parent option names the
// relation; Query adds constraints.
func TestParentAndQueryOptions(t *testing.T) {
	setup(t)
	r := routing.New()
	r.AliasMiddleware(routing.MiddlewareBindings, routing.Simple(routing.SubstituteBindings(r)))
	Model[*rbUser](r, "user")
	Model[*rbTeam](r, "team", Parent(userTeams), Query(func(_ *http.Ctx, q *strata.Q[*rbTeam]) { q.Where("slug", "!=", "docs") }))
	Model[*rbTeam](r, "squad", Parent(userTeams))
	r.Get("members/{user}/{team}", show).Middleware(routing.MiddlewareBindings).ScopeBindings()
	r.Get("teams/{team}", show).Middleware(routing.MiddlewareBindings)
	r.Get("users/{user}/{squad}", show).Middleware(routing.MiddlewareBindings).ScopeBindings()
	for _, tc := range []struct {
		path string
		code int
	}{
		{"/members/1/core", 200},
		{"/members/2/core", 404},
		{"/teams/docs", 404},
		{"/users/1/core", 200},
	} {
		if code, body := serve(r, tc.path); code != tc.code {
			t.Errorf("%s: %d %q", tc.path, code, body)
		}
	}
	// A parent the option does not apply to falls back to the name.
	b := &binding[*rbTeam]{param: "team", parent: func(context.Context, any) (*strata.Q[*rbTeam], strata.RelKind, bool) { return nil, 0, false }}
	if q, _, err := b.childQuery(context.Background(), &rbUser{ID: 1}); err != nil || q == nil {
		t.Errorf("fallback = %v", err)
	}
}

// Source: getRouteKey / getRouteKeyName.
func TestRouteKeys(t *testing.T) {
	setup(t)
	if RouteKeyName[*rbUser]() != "id" || RouteKeyName[*rbTeam]() != "slug" || RouteKeyName[struct{}]() != "id" {
		t.Error("RouteKeyName")
	}
	u := rbUser{ID: 5, Name: "x"}
	tm := rbTeam{ID: 2, Slug: "core"}
	if RouteKey(&u) != "5" || RouteKey(&tm) != "core" || RouteField(&u, "name") != "x" || RouteField(&u, "nope") != "" {
		t.Error("RouteKey/RouteField")
	}
	if RouteField(&struct{ A int }{}, "a") != "" {
		t.Error("unregistered RouteField")
	}
	for _, tc := range []struct {
		v    any
		want string
	}{{nil, ""}, {"s", "s"}, {[]byte("b"), "b"}, {int64(3), "3"}, {4, "4"}, {time.Duration(0), "0s"}, {1.5, "1.5"}} {
		if got := text(tc.v); got != tc.want {
			t.Errorf("text(%v) = %q", tc.v, got)
		}
	}
	if _, err := (&binding[struct{}]{}).resolve(nil, routing.Binding{}); err == nil {
		t.Error("unregistered model bound")
	}
}

// Source: ImplicitRouteBinding throws ModelNotFoundException, so a JSON
// request reads the model's message; an HTML request gets the 404 page.
func TestMissingModelResponse(t *testing.T) {
	setup(t)
	r := router(t)
	r.SetErrorHandler(func(c *http.Ctx, err error) { http.RenderError(c, nil, err, http.RenderOptions{}) })
	mw := routing.MiddlewareBindings
	r.Get("users/{user}", show).Middleware(mw)
	r.Get("posts/{post}", show).Middleware(mw)
	r.Get("trashed/{post}", show).Middleware(mw).WithTrashed()
	r.Get("blog/{post:slug}", show).Middleware(mw)
	r.Get("categories/{category}", show).Middleware(mw)

	for _, tc := range []struct{ path, want string }{
		{"/users/7", `{"message":"No query results for model [User] 7"}`},
		{"/posts/3", `{"message":"No query results for model [Post] 3"}`},
		{"/trashed/9", `{"message":"No query results for model [Post] 9"}`},
		{"/blog/missing", `{"message":"No query results for model [Post] missing"}`},
		{"/categories/cars", `{"message":"Case [cars] not found on Backed Enum [routebind.category]."}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", tc.path, nil)
		req.Header.Set("Accept", "application/json")
		r.ServeHTTP(w, req)
		if got := strings.TrimSpace(w.Body.String()); w.Code != 404 || got != tc.want {
			t.Errorf("%s JSON: %d %s, want 404 %s", tc.path, w.Code, got, tc.want)
		}

		w = httptest.NewRecorder()
		req = httptest.NewRequest("GET", tc.path, nil)
		req.Header.Set("Accept", "text/html")
		r.ServeHTTP(w, req)
		if body := w.Body.String(); w.Code != 404 || !strings.Contains(body, "Not Found") || strings.Contains(body, "No query results") {
			t.Errorf("%s HTML: %d %q", tc.path, w.Code, body)
		}
	}
}
