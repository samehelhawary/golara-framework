package resource_test

import (
	"context"
	"encoding/json"
	"errors"
	stdhttp "net/http"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/httptest"
	"github.com/samehelhawary/golara-framework/http/resource"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
	"github.com/samehelhawary/golara-framework/pagination"
)

var httpKit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()

// The models of the tests, with Metas written by hand the way "golara
// gen models" writes them.

type rUser struct {
	strata.IDModel
	Name  string
	Email string
	Posts []*rPost
}

func (u rUser) MarshalJSON() ([]byte, error) { return strata.MarshalJSON(&u) }

type rPost struct {
	strata.IDModel
	UserID int64
	Title  string
	Author *rUser
}

var userPosts = &strata.Relation[*rUser, *rPost]{Name: "posts", Kind: strata.HasMany, Many: func(m *rUser) *[]*rPost { return &m.Posts }}
var postAuthor = &strata.Relation[*rPost, *rUser]{Name: "author", Kind: strata.BelongsTo, ForeignKey: "user_id", One: func(m *rPost) **rUser { return &m.Author }}

func init() {
	strata.Register(&strata.Meta[*rUser]{
		Name: "User", Table: "r_users", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at",
		Columns:   []string{"id", "name", "email", "created_at", "updated_at"},
		Hidden:    []string{"created_at", "updated_at"},
		Relations: []strata.Relationship[*rUser]{userPosts},
		Ptr: func(m *rUser, i int) any {
			return [...]any{&m.ID, &m.Name, &m.Email, &m.CreatedAt, &m.UpdatedAt}[i]
		},
		Value: func(m *rUser, i int) any {
			return [...]any{m.ID, m.Name, m.Email, m.CreatedAt, m.UpdatedAt}[i]
		},
		Model: func(m *rUser) *strata.Model { return &m.Model },
	})
	strata.Register(&strata.Meta[*rPost]{
		Name: "Post", Table: "r_posts", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at",
		Columns:   []string{"id", "user_id", "title", "created_at", "updated_at"},
		Relations: []strata.Relationship[*rPost]{postAuthor},
		Ptr: func(m *rPost, i int) any {
			return [...]any{&m.ID, &m.UserID, &m.Title, &m.CreatedAt, &m.UpdatedAt}[i]
		},
		Value: func(m *rPost, i int) any {
			return [...]any{m.ID, m.UserID, m.Title, m.CreatedAt, m.UpdatedAt}[i]
		},
		Model: func(m *rPost) *strata.Model { return &m.Model },
	})
}

// setup installs an in-memory SQLite database with two users, the first
// with two posts.
func setup(t testing.TB) {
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
		"create table r_users (id integer primary key autoincrement, name text not null, email text not null, created_at datetime, updated_at datetime)",
		"create table r_posts (id integer primary key autoincrement, user_id integer not null, title text not null, created_at datetime, updated_at datetime)",
		"insert into r_users (name, email, created_at, updated_at) values ('Taylor', 'taylor@example.com', '2026-01-01 00:00:00', '2026-01-01 00:00:00'), ('Mohamed', 'mohamed@example.com', '2026-01-01 00:00:00', '2026-01-01 00:00:00')",
		"insert into r_posts (user_id, title, created_at, updated_at) values (1, 'First', '2026-01-01 00:00:00', '2026-01-01 00:00:00'), (1, 'Second', '2026-01-01 00:00:00', '2026-01-01 00:00:00')",
	} {
		if err := conn.Statement(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
}

// post is the source test's PostResource.
var postResource = resource.Of(func(_ *http.Ctx, p *rPost) resource.Map {
	return resource.Map{{"id", p.ID}, {"title", p.Title}, {"custom", true}}
})

// call runs h for a GET of target and returns the response.
func call(t *testing.T, target string, h http.Handler) *httptest.Response {
	t.Helper()
	return httptest.Call(t, h, httptest.NewRequest("GET", target, nil))
}

// assertBody checks the status, the content type and the exact body.
func assertBody(t *testing.T, res *httptest.Response, status int, want string) {
	t.Helper()
	res.AssertStatus(status).AssertHeader("Content-Type", "application/json")
	if got := res.Body.String(); got != want {
		t.Errorf("body\n got %s\nwant %s", got, want)
	}
}

func post(id int64, title string) *rPost {
	p := &rPost{}
	p.ID, p.Title = id, title
	return p
}

// Source: testResourcesMayBeConvertedToJson
func TestItemIsWrapped(t *testing.T) {
	res := call(t, "/", func(c *http.Ctx) error { return postResource.Make(post(5, "Test Title")).Respond(c) })
	assertBody(t, res, 200, `{"data":{"id":5,"title":"Test Title","custom":true}}`)
}

// Source: testResourcesMayBeConvertedToJsonWithToJsonMethod
func TestItemMarshalJSON(t *testing.T) {
	b, err := json.Marshal(postResource.Make(post(5, "Test Title")))
	if err != nil || string(b) != `{"id":5,"title":"Test Title","custom":true}` {
		t.Errorf("json = %s, %v", b, err)
	}
	b, err = postResource.Make(nil).MarshalJSON()
	if err != nil || string(b) != "null" {
		t.Errorf("nil = %s, %v", b, err)
	}
	p := post(1, "x")
	if b, _ := postResource.Make(p).MarshalJSON(); !strings.Contains(string(b), `"id":1`) {
		t.Errorf("ptr = %s", b)
	}
	if b, err := postResource.Collection([]*rPost{p}).MarshalJSON(); err != nil || string(b) != `[{"id":1,"title":"x","custom":true}]` {
		t.Errorf("collection = %s, %v", b, err)
	}
}

// Source: testResourcesMayHaveNoWrap, testResourcesMayHaveOptionalWrap,
// testResourcesMayCustomizeTheWrapper and the force-wrapping tests.
func TestWrapping(t *testing.T) {
	t.Cleanup(resource.FlushState)
	p := post(5, "Test Title")
	keyed := resource.Of(func(_ *http.Ctx, p *rPost) resource.Map {
		return resource.Map{{"data", resource.Map{{"id", p.ID}}}}
	})
	for name, tt := range map[string]struct {
		h    http.Handler
		want string
	}{
		"no wrap": {func(c *http.Ctx) error {
			return resource.Of(func(_ *http.Ctx, p *rPost) resource.Map { return resource.Map{{"id", p.ID}} }).WithoutWrapping().Make(p).Respond(c)
		}, `{"id":5}`},
		"custom wrapper": {func(c *http.Ctx) error {
			return resource.Of(func(_ *http.Ctx, p *rPost) resource.Map { return resource.Map{{"id", p.ID}} }).Wrap("post").Make(p).Respond(c)
		}, `{"post":{"id":5}}`},
		"already wrapped": {func(c *http.Ctx) error { return keyed.Make(p).Respond(c) }, `{"data":{"id":5}}`},
		"forced": {func(c *http.Ctx) error {
			return resource.Of(func(_ *http.Ctx, p *rPost) resource.Map {
				return resource.Map{{"data", resource.Map{{"id", p.ID}}}}
			}).ForceWrap(true).Make(p).Respond(c)
		}, `{"data":{"data":{"id":5}}}`},
		"unwrapped with additional": {func(c *http.Ctx) error {
			return resource.Of(func(_ *http.Ctx, p *rPost) resource.Map { return resource.Map{{"id", p.ID}} }).WithoutWrapping().Make(p).
				Additional(resource.Map{{"foo", "bar"}}).Respond(c)
		}, `{"data":{"id":5},"foo":"bar"}`},
	} {
		t.Run(name, func(t *testing.T) { assertBody(t, call(t, "/", tt.h), 200, tt.want) })
	}

	resource.WithoutWrapping()
	assertBody(t, call(t, "/", func(c *http.Ctx) error { return postResource.Make(p).Respond(c) }), 200,
		`{"id":5,"title":"Test Title","custom":true}`)
	resource.Wrap("items")
	assertBody(t, call(t, "/", func(c *http.Ctx) error { return postResource.Collection([]*rPost{p}).Respond(c) }), 200,
		`{"items":[{"id":5,"title":"Test Title","custom":true}]}`)
	resource.FlushState()
	resource.ForceWrapping(true)
	assertBody(t, call(t, "/", func(c *http.Ctx) error { return keyed.Make(p).Respond(c) }), 200, `{"data":{"data":{"id":5}}}`)
	assertBody(t, call(t, "/", func(c *http.Ctx) error { return keyed.ForceWrap(false).Make(p).Respond(c) }), 200, `{"data":{"id":5}}`)
}

// Source: testResourcesMayHaveOptionalValues, testResourcesMayHaveOptionalMerges
func TestOptionalValuesAndMerges(t *testing.T) {
	r := resource.Of(func(c *http.Ctx, p *rPost) resource.Map {
		admin := c.Query("admin") == "1"
		return resource.Map{
			{"id", p.ID},
			{"first", resource.When(false, "value")},
			{"second", resource.When(true, "value")},
			{"third", resource.When(true, func() any { return "value" })},
			{"fourth", resource.When(false, "value", "default")},
			{"fifth", resource.When(false, "value", func() any { return "default" })},
			{"secret", resource.When(admin, "s3cr3t")},
			resource.MergeWhen(true, resource.Map{{"merged", "yes"}, {"skipped", resource.Missing}}),
			resource.MergeWhen(false, resource.Map{{"never", true}}),
			{"list", []any{"a", resource.When(admin, "b"), resource.Merge([]any{"c", "d"})}},
		}
	})
	h := func(c *http.Ctx) error { return r.Make(post(5, "x")).Respond(c) }
	assertBody(t, call(t, "/", h), 200,
		`{"data":{"id":5,"second":"value","third":"value","fourth":"default","fifth":"default","merged":"yes","list":["a","c","d"]}}`)
	assertBody(t, call(t, "/?admin=1", h), 200,
		`{"data":{"id":5,"second":"value","third":"value","fourth":"default","fifth":"default","secret":"s3cr3t","merged":"yes","list":["a","b","c","d"]}}`)
}

// Source: testResourcesMayCustomizeExtraData, testResourcesMayCustomizeExtraDataWhenBuildingResponse,
// testCustomHeadersMayBeSetOnResponses, testResourcesMayCustomizeResponses
func TestWithAdditionalHeadersStatus(t *testing.T) {
	r := resource.Of(func(_ *http.Ctx, p *rPost) resource.Map { return resource.Map{{"id", p.ID}} }).
		With(func(*http.Ctx) resource.Map { return resource.Map{{"foo", "bar"}, {"meta", resource.Map{{"a", 1}}}} }).
		WithResponse(func(c *http.Ctx) { c.SetHeader("X-Resource", "True") })
	res := call(t, "/", func(c *http.Ctx) error {
		return r.Make(post(5, "x")).Additional(resource.Map{{"baz", "qux"}, {"meta", resource.Map{{"b", 2}}}}).
			Header("X-Custom", "1").Status(202).Respond(c)
	})
	assertBody(t, res, 202, `{"data":{"id":5},"foo":"bar","meta":{"a":1,"b":2},"baz":"qux"}`)
	res.AssertHeader("X-Custom", "1").AssertHeader("X-Resource", "True")

	col := call(t, "/", func(c *http.Ctx) error {
		return r.Collection([]*rPost{post(1, "a")}).Additional(resource.Map{{"baz", "qux"}}).Header("X-Col", "1").Status(203).Respond(c)
	})
	assertBody(t, col, 203, `{"data":[{"id":1}],"foo":"bar","meta":{"a":1},"baz":"qux"}`)
	col.AssertHeader("X-Col", "1").AssertHeader("X-Resource", "True")
}

// Source: testResourcesMayBeSerializedWith201StatusWhenRecentlyCreated (the
// item status is 201 for a model the request created).
func TestRecentlyCreatedIs201(t *testing.T) {
	setup(t)
	res := call(t, "/", func(c *http.Ctx) error {
		p := rPost{UserID: 1, Title: "New"}
		if err := strata.Create(c.Context(), &p); err != nil {
			return err
		}
		return postResource.Make(&p).Respond(c)
	})
	assertBody(t, res, 201, `{"data":{"id":3,"title":"New","custom":true}}`)

	ptrs := resource.Of(func(_ *http.Ctx, p *rPost) resource.Map { return resource.Map{{"title", p.Title}} })
	created := rPost{UserID: 1, Title: "x"}
	assertBody(t, call(t, "/", func(c *http.Ctx) error {
		if err := strata.Create(c.Context(), &created); err != nil {
			return err
		}
		return ptrs.Make(&created).Respond(c)
	}), 201, `{"data":{"title":"x"}}`)
	assertBody(t, call(t, "/", func(c *http.Ctx) error { return ptrs.Make(nil).Respond(c) }), 200, `{"data":null}`)
	assertBody(t, call(t, "/", func(c *http.Ctx) error { return created.respond(c) }), 200, `{"data":{"title":"x"}}`)
}

// respond writes p with a non-model resource: never 201.
func (p rPost) respond(c *http.Ctx) error {
	type plain struct{ Title string }
	return resource.Of(func(_ *http.Ctx, v plain) resource.Map { return resource.Map{{"title", v.Title}} }).Make(plain{p.Title}).Respond(c)
}

var userResource = resource.Of(func(_ *http.Ctx, u *rUser) resource.Map {
	return resource.Map{
		{"id", u.ID},
		{"name", u.Name},
		{"posts", resource.WhenLoaded(u, "posts", func() any { return postResource.Collection(u.Posts) })},
		{"posts_count", resource.WhenCounted(u, "posts", nil)},
		{"has_posts", resource.WhenExistsLoaded(u, "posts", nil)},
		{"double", resource.WhenCounted(u, "posts", func(v any) any { return v.(int64) * 2 })},
		{"max_id", resource.WhenAggregated(u, "posts", "id", "max", nil, "none")},
	}
})

// Source: testResourcesMayHaveOptionalRelationships, testResourcesMayLoadOptionalRelationships,
// testResourcesMayHaveOptionalRelationshipCounts / aggregates / exists.
func TestRelationsAndAggregates(t *testing.T) {
	setup(t)
	res := call(t, "/", func(c *http.Ctx) error {
		u, err := strata.FindOrFail[*rUser](c.Context(), 1)
		if err != nil {
			return err
		}
		return userResource.Make(u).Respond(c)
	})
	assertBody(t, res, 200, `{"data":{"id":1,"name":"Taylor","max_id":"none"}}`)

	res = call(t, "/", func(c *http.Ctx) error {
		users, err := strata.Query[*rUser](c.Context()).With("posts").WithCount("posts").WithExists("posts").OrderBy("id").Get(c.Context())
		if err != nil {
			return err
		}
		if err := strata.LoadMaxMany(c.Context(), users, "posts", "id"); err != nil {
			return err
		}
		return userResource.Collection(users).Respond(c)
	})
	assertBody(t, res, 200, `{"data":[`+
		`{"id":1,"name":"Taylor","posts":[{"id":1,"title":"First","custom":true},{"id":2,"title":"Second","custom":true}],"posts_count":2,"has_posts":true,"double":4,"max_id":2},`+
		`{"id":2,"name":"Mohamed","posts":[],"posts_count":0,"has_posts":false,"double":0,"max_id":null}]}`)
}

// Source: testResourcesMayHaveOptionalRelationships with a loaded null
// one-relation.
func TestWhenLoadedRel(t *testing.T) {
	setup(t)
	r := resource.Of(func(_ *http.Ctx, p *rPost) resource.Map {
		return resource.Map{
			{"id", p.ID},
			{"author", resource.WhenLoadedRel(p, postAuthor, func() any { return userResource.Make(p.Author) })},
			{"by_name", resource.WhenLoaded(p, "author", "loaded", "not loaded")},
			{"nil_rel", resource.WhenLoadedRel[*rPost, *rUser](p, nil, 1)},
		}
	})
	ctx := context.Background()
	p, err := strata.FindOrFail[*rPost](ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	h := func(c *http.Ctx) error { return r.Make(p).Respond(c) }
	assertBody(t, call(t, "/", h), 200, `{"data":{"id":1,"by_name":"not loaded"}}`)
	if err := strata.Load(ctx, p, "author"); err != nil {
		t.Fatal(err)
	}
	assertBody(t, call(t, "/", h), 200, `{"data":{"id":1,"author":{"id":1,"name":"Taylor","max_id":"none"},"by_name":"loaded"}}`)
	if err := strata.RelSet(postAuthor, p); err != nil {
		t.Fatal(err)
	}
	assertBody(t, call(t, "/", h), 200, `{"data":{"id":1,"author":null,"by_name":"loaded"}}`)
	if resource.WhenPivotLoaded(p, "pivot") != resource.Missing || resource.WhenPivotLoaded(p, "pivot", "d") != "d" {
		t.Error("pivot loaded without a pivot")
	}
}

// Default resources write the model's own serialization (strata's
// MarshalJSON) and Attributes reads it (strata.ToMap).
func TestDefaultResourceAndAttributes(t *testing.T) {
	setup(t)
	u, err := strata.FindOrFail[*rUser](context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	def := resource.Of[*rUser](nil)
	assertBody(t, call(t, "/", func(c *http.Ctx) error { return def.Make(u).Respond(c) }), 200,
		`{"data":{"id":1,"name":"Taylor","email":"taylor@example.com"}}`)
	assertBody(t, call(t, "/", func(c *http.Ctx) error {
		return def.Collection([]*rUser{u}).Additional(resource.Map{{"x", 1}}).Respond(c)
	}), 200,
		`{"data":[{"id":1,"name":"Taylor","email":"taylor@example.com"}],"x":1}`)

	attrs := resource.Of(func(_ *http.Ctx, u *rUser) resource.Map {
		return resource.Map{{"id", u.ID}, resource.Attributes(u, "email", "name", "missing")}
	})
	assertBody(t, call(t, "/", func(c *http.Ctx) error { return attrs.Make(u).Respond(c) }), 200,
		`{"data":{"id":1,"name":"Taylor","email":"taylor@example.com"}}`)

	type notModel struct{ A int }
	bad := resource.Of(func(_ *http.Ctx, v notModel) resource.Map { return resource.Map{resource.Attributes(&v, "a")} })
	if _, err := bad.Make(notModel{}).JSON(nil); err == nil {
		t.Error("Attributes of an unregistered type: no error")
	}
}

// Source: testResourceCollectionsMayHaveCustomCollectsAndExtraKeys
// (PostCollectionResource with links).
func TestCollectionResource(t *testing.T) {
	posts := []*rPost{post(5, "Test Title")}
	withLinks := resource.CollectionOf(postResource, func(_ *http.Ctx, data []any, items []*rPost) resource.Map {
		return resource.Map{{"data", data}, {"links", resource.Map{{"self", "link-value"}}}, {"count", len(items)}}
	})
	assertBody(t, call(t, "/", func(c *http.Ctx) error { return withLinks.Make(posts).Respond(c) }), 200,
		`{"data":[{"id":5,"title":"Test Title","custom":true}],"links":{"self":"link-value"},"count":1}`)

	plain := resource.CollectionOf(postResource, nil).Wrap("posts").
		With(func(*http.Ctx) resource.Map { return resource.Map{{"w", true}} }).
		WithResponse(func(c *http.Ctx) { c.SetHeader("X-Col", "yes") })
	res := call(t, "/", func(c *http.Ctx) error { return plain.Make(posts).Respond(c) })
	assertBody(t, res, 200, `{"posts":[{"id":5,"title":"Test Title","custom":true}],"w":true}`)
	res.AssertHeader("X-Col", "yes")

	unwrapped := resource.CollectionOf(postResource, nil).WithoutWrapping().ForceWrap(false)
	assertBody(t, call(t, "/", func(c *http.Ctx) error { return unwrapped.Make(nil).Respond(c) }), 200, `[]`)
	if n := unwrapped.Make(posts).Count(); n != 1 {
		t.Errorf("Count = %d", n)
	}

	// Nested resources and collections are unwrapped.
	nested := resource.Of(func(_ *http.Ctx, p *rPost) resource.Map {
		return resource.Map{{"post", postResource.Make(p)}, {"list", withLinks.Make([]*rPost{p})}, resource.Merge(postResource.Make(p))}
	})
	assertBody(t, call(t, "/", func(c *http.Ctx) error { return nested.Make(posts[0]).Respond(c) }), 200,
		`{"data":{"post":{"id":5,"title":"Test Title","custom":true},"list":{"data":[{"id":5,"title":"Test Title","custom":true}],"links":{"self":"link-value"},"count":1},"id":5,"title":"Test Title","custom":true}}`)
}

func posts(n int) []*rPost {
	out := make([]*rPost, n)
	for i := range out {
		out[i] = post(int64(i+1), "Test Title")
	}
	return out
}

// Source: testPaginatorsReceiveLinks
func TestLengthAwarePaginated(t *testing.T) {
	res := call(t, "/", func(c *http.Ctx) error {
		p := pagination.NewLengthAware(context.Background(), []*rPost{post(5, "Test Title")}, 10, 15, 1, pagination.Options{Path: "/"})
		return postResource.Paginate(p).Respond(c)
	})
	assertBody(t, res, 200, `{"data":[{"id":5,"title":"Test Title","custom":true}],`+
		`"links":{"first":"/?page=1","last":"/?page=1","prev":null,"next":null},`+
		`"meta":{"current_page":1,"from":1,"last_page":1,`+
		`"links":[{"url":null,"label":"&laquo; Previous","page":null,"active":false},{"url":"/?page=1","label":"1","page":1,"active":true},{"url":null,"label":"Next &raquo;","page":null,"active":false}],`+
		`"path":"/","per_page":15,"to":1,"total":10}}`)
}

// Source: testPaginatorResourceCanPreserveQueryParameters,
// testPaginatorResourceCanReceiveQueryParameters
func TestPaginatedQuery(t *testing.T) {
	page := func(c *http.Ctx) *pagination.LengthAware[*rPost] {
		return pagination.NewLengthAware(pagination.WithRequest(c.Context(), c.R), posts(3), 6, 3, 1, pagination.Options{Path: "/"})
	}
	links := func(t *testing.T, res *httptest.Response) any {
		t.Helper()
		var body struct{ Links map[string]any }
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Links["next"]
	}
	res := call(t, "/?framework=golara&author=Taylor&page=1", func(c *http.Ctx) error {
		return postResource.Paginate(page(c)).PreserveQuery().Respond(c)
	})
	if got := links(t, res); got != "/?framework=golara&author=Taylor&page=2" {
		t.Errorf("preserved next = %v", got)
	}
	res = call(t, "/?framework=golara", func(c *http.Ctx) error {
		return postResource.Paginate(page(c)).WithQuery(pagination.Param{Key: "author", Value: "Taylor"}).Respond(c)
	})
	if got := links(t, res); got != "/?author=Taylor&page=2" {
		t.Errorf("with query next = %v", got)
	}

	simple := call(t, "/?a=1", func(c *http.Ctx) error {
		p := pagination.NewSimple(pagination.WithRequest(c.Context(), c.R), posts(4), 3, 1)
		return postResource.Paginate(p).PreserveQuery().Respond(c)
	})
	if got := links(t, simple); got != "/?a=1&page=2" {
		t.Errorf("simple next = %v", got)
	}
	simple = call(t, "/", func(c *http.Ctx) error {
		return postResource.Paginate(pagination.NewSimple(context.Background(), posts(4), 3, 1)).WithQuery(pagination.Param{Key: "b", Value: 2}).Respond(c)
	})
	if got := links(t, simple); got != "/?b=2&page=2" {
		t.Errorf("simple with query next = %v", got)
	}
}

// Source: testSimplePaginatorsReceiveLinks (meta without last_page/total).
func TestSimplePaginated(t *testing.T) {
	res := call(t, "/", func(c *http.Ctx) error {
		return postResource.Paginate(pagination.NewSimple(context.Background(), []*rPost{post(5, "Test Title")}, 15, 1)).Respond(c)
	})
	assertBody(t, res, 200, `{"data":[{"id":5,"title":"Test Title","custom":true}],`+
		`"links":{"first":"/?page=1","last":null,"prev":null,"next":null},`+
		`"meta":{"current_page":1,"current_page_url":"/?page=1","from":1,"path":"/","per_page":15,"to":1}}`)
}

// Source: testCursorPaginatorReceiveLinks
func TestCursorPaginated(t *testing.T) {
	opts := pagination.Options{Parameters: []string{"id"}, CursorParameter: func(item any, _ string) (any, bool) {
		return item.(*rPost).ID, true
	}}
	next := pagination.NewCursor([]pagination.Param{{Key: "id", Value: int64(5)}}, true).Encode()
	res := call(t, "/", func(c *http.Ctx) error {
		return postResource.Paginate(pagination.NewCursorPaginator(context.Background(), []*rPost{post(5, "Test Title"), post(6, "Hello")}, 1, nil, opts)).Respond(c)
	})
	assertBody(t, res, 200, `{"data":[{"id":5,"title":"Test Title","custom":true}],`+
		`"links":{"first":null,"last":null,"prev":null,"next":"/?cursor=`+next+`"},`+
		`"meta":{"path":"/","per_page":1,"next_cursor":"`+next+`","prev_cursor":null}}`)

	q := call(t, "/?x=1", func(c *http.Ctx) error {
		ctx := pagination.WithRequest(c.Context(), c.R)
		return postResource.Paginate(pagination.NewCursorPaginator(ctx, []*rPost{post(5, "a"), post(6, "b")}, 1, nil, opts)).PreserveQuery().Respond(c)
	})
	q.AssertJSON("links.next", "/?x=1&cursor="+next)
	w := call(t, "/", func(c *http.Ctx) error {
		return postResource.Paginate(pagination.NewCursorPaginator(context.Background(), []*rPost{post(5, "a"), post(6, "b")}, 1, nil, opts)).
			WithQuery(pagination.Param{Key: "y", Value: "2"}).Respond(c)
	})
	w.AssertJSON("links.next", "/?y=2&cursor="+next)
}

// Source: testPaginatorResourceCanUseCustomPaginationInformation
func TestPaginationInformation(t *testing.T) {
	custom := resource.CollectionOf(postResource, nil).PaginationInformation(func(_ *http.Ctx, paginated, def resource.Map) resource.Map {
		var total any
		for _, f := range paginated {
			if f[0] == "total" {
				total = f[1]
			}
		}
		return resource.Map{{"current_page", 1}, {"total", total}, {"default_links", def[0][1]}}
	})
	res := call(t, "/", func(c *http.Ctx) error {
		return custom.Paginate(pagination.NewLengthAware(context.Background(), []*rPost{post(5, "T")}, 10, 15, 1)).Respond(c)
	})
	assertBody(t, res, 200, `{"data":[{"id":5,"title":"T","custom":true}],"current_page":1,"total":10,`+
		`"default_links":{"first":"/?page=1","last":"/?page=1","prev":null,"next":null}}`)

	viaResource := resource.Of(func(_ *http.Ctx, p *rPost) resource.Map { return resource.Map{{"id", p.ID}} }).
		PaginationInformation(func(*http.Ctx, resource.Map, resource.Map) resource.Map { return resource.Map{{"page", "info"}} })
	assertBody(t, call(t, "/", func(c *http.Ctx) error {
		return viaResource.Paginate(pagination.NewSimple(context.Background(), []*rPost{post(1, "")}, 15, 1)).Respond(c)
	}), 200, `{"data":[{"id":1}],"page":"info"}`)
}

// otherPager is a paginator the package does not know.
type otherPager struct{}

func (otherPager) Items() []*rPost    { return nil }
func (otherPager) HasMorePages() bool { return false }

func TestErrors(t *testing.T) {
	boom := errors.New("boom")
	bad := resource.Of(func(*http.Ctx, *rPost) resource.Map { return resource.Map{{1, 2}} })
	for name, h := range map[string]http.Handler{
		"item":  func(c *http.Ctx) error { return bad.Make(&rPost{}).Respond(c) },
		"coll":  func(c *http.Ctx) error { return bad.Collection([]*rPost{{}}).Respond(c) },
		"pager": func(c *http.Ctx) error { return postResource.Paginate(otherPager{}).Respond(c) },
		"page info": func(c *http.Ctx) error {
			return bad.Paginate(pagination.NewSimple(context.Background(), []*rPost{{}}, 1, 1)).Respond(c)
		},
		"with": func(c *http.Ctx) error {
			return resource.Of(func(*http.Ctx, rPost) resource.Map { return nil }).
				With(func(*http.Ctx) resource.Map { return resource.Map{{"e", resource.Map{{2, 3}}}} }).Make(rPost{}).Respond(c)
		},
		"additional": func(c *http.Ctx) error {
			return postResource.Make(&rPost{}).Additional(resource.Map{{3, 4}}).Respond(c)
		},
		"default marshal": func(c *http.Ctx) error {
			return resource.Of[func()](nil).Make(func() {}).Respond(c)
		},
		"fields": func(c *http.Ctx) error {
			return resource.CollectionOf(postResource, func(*http.Ctx, []any, []*rPost) resource.Map { return resource.Map{{5, 6}} }).Make(nil).Respond(c)
		},
		"custom info": func(c *http.Ctx) error {
			return resource.CollectionOf(postResource, nil).PaginationInformation(func(*http.Ctx, resource.Map, resource.Map) resource.Map {
				return resource.Map{{7, 8}}
			}).Paginate(pagination.NewSimple(context.Background(), []*rPost{{}}, 1, 1)).Respond(c)
		},
		"encode": func(c *http.Ctx) error {
			return resource.Of(func(*http.Ctx, rPost) resource.Map { return resource.Map{{"c", make(chan int)}} }).Make(rPost{}).Respond(c)
		},
		"returned": func(*http.Ctx) error { return boom },
	} {
		t.Run(name, func(t *testing.T) {
			if res := call(t, "/", h); res.Code != stdhttp.StatusInternalServerError {
				t.Errorf("status %d: %s", res.Code, res.Body.String())
			}
		})
	}
	if _, err := bad.Make(&rPost{}).MarshalJSON(); err == nil {
		t.Error("MarshalJSON: no error")
	}
	if _, err := bad.Collection([]*rPost{{}}).JSON(nil); err == nil {
		t.Error("collection JSON: no error")
	}
	if b, err := postResource.Collection(nil).JSON(nil); err != nil || string(b) != `{"data":[]}` {
		t.Errorf("JSON = %s, %v", b, err)
	}
	if b, err := postResource.Make(post(1, "a")).JSON(nil); err != nil || !strings.HasPrefix(string(b), `{"data":{"id":1`) {
		t.Errorf("JSON = %s, %v", b, err)
	}
}

// BenchmarkPaginatedCollection writes a page of 100 posts with links and
// meta.
func BenchmarkPaginatedCollection(b *testing.B) {
	items := make([]*rPost, 100)
	for i := range items {
		items[i] = post(int64(i+1), "A post title with <html> & \"quotes\"")
	}
	r := resource.Of(func(c *http.Ctx, p *rPost) resource.Map {
		return resource.Map{
			{"id", p.ID},
			{"title", p.Title},
			{"user_id", p.UserID},
			{"secret", resource.When(false, "x")},
			resource.MergeWhen(true, resource.Map{{"published", true}}),
		}
	})
	req := httptest.NewRequest("GET", "/posts?page=2", nil)
	b.ReportAllocs()
	for b.Loop() {
		w := discard{h: stdhttp.Header{}}
		c := httpKit.Acquire(&w, req)
		p := pagination.NewLengthAware(context.Background(), items, 1000, 100, 2, pagination.Options{Path: "/posts"})
		if err := r.Paginate(p).Respond(c); err != nil {
			b.Fatal(err)
		}
		httpKit.Release(c)
	}
}

type discard struct{ h stdhttp.Header }

func (d *discard) Header() stdhttp.Header    { return d.h }
func (*discard) Write(p []byte) (int, error) { return len(p), nil }
func (*discard) WriteHeader(int)             {}
