package resource_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/httptest"
	"github.com/samehelhawary/golara-framework/http/resource"
	"github.com/samehelhawary/golara-framework/pagination"
	"github.com/samehelhawary/golara-framework/support/arr"
)

// The source tests' fixtures (tests/Integration/Http/Resources/JsonApi):
// users with a profile, posts, comments and teams through a pivot table
// whose rows serialize as "membership".

type jUser struct {
	strata.Model
	ID             int64
	Name, Email    string
	Profile        *jProfile
	Posts          []*jPost
	ChaperonePosts []*jPost
	Comments       []*jComment
	Teams          []*jTeam
}

type jPost struct {
	strata.Model
	ID, UserID     int64
	Title, Content string
	Comments       []*jComment
	Author         *jUser
}

type jComment struct {
	strata.Model
	ID, PostID, UserID int64
	Content            string
	Commenter          *jUser
}

type jProfile struct {
	strata.Model
	ID, UserID            int64
	DateOfBirth, Timezone string
	User                  *jUser
}

type jTeam struct {
	strata.Model
	ID, UserID   int64
	Name         string
	PersonalTeam bool
}

var jUserRel = struct {
	Profile               *strata.Relation[*jUser, *jProfile]
	Posts, ChaperonePosts *strata.Relation[*jUser, *jPost]
	Comments              *strata.Relation[*jUser, *jComment]
	Teams                 *strata.Relation[*jUser, *jTeam]
}{
	Profile:        &strata.Relation[*jUser, *jProfile]{Name: "profile", Kind: strata.HasOne, One: func(m *jUser) **jProfile { return &m.Profile }},
	Posts:          &strata.Relation[*jUser, *jPost]{Name: "posts", Kind: strata.HasMany, Many: func(m *jUser) *[]*jPost { return &m.Posts }},
	ChaperonePosts: &strata.Relation[*jUser, *jPost]{Name: "chaperonePosts", Kind: strata.HasMany, ForeignKey: "user_id", Inverse: "author", Many: func(m *jUser) *[]*jPost { return &m.ChaperonePosts }},
	Comments:       &strata.Relation[*jUser, *jComment]{Name: "comments", Kind: strata.HasMany, Many: func(m *jUser) *[]*jComment { return &m.Comments }},
	Teams: &strata.Relation[*jUser, *jTeam]{Name: "teams", Kind: strata.BelongsToMany, Table: "ja_team_user", ForeignPivotKey: "user_id", RelatedPivotKey: "team_id",
		PivotColumns: []string{"role"}, PivotTimestamps: true, PivotAccessor: "membership", Many: func(m *jUser) *[]*jTeam { return &m.Teams }},
}

var jPostRel = struct {
	Comments *strata.Relation[*jPost, *jComment]
	Author   *strata.Relation[*jPost, *jUser]
}{
	Comments: &strata.Relation[*jPost, *jComment]{Name: "comments", Kind: strata.HasMany, Many: func(m *jPost) *[]*jComment { return &m.Comments }},
	Author:   &strata.Relation[*jPost, *jUser]{Name: "author", Kind: strata.BelongsTo, ForeignKey: "user_id", One: func(m *jPost) **jUser { return &m.Author }},
}

var jCommentCommenter = &strata.Relation[*jComment, *jUser]{Name: "commenter", Kind: strata.BelongsTo, ForeignKey: "user_id", One: func(m *jComment) **jUser { return &m.Commenter }}

var jProfileUser = &strata.Relation[*jProfile, *jUser]{Name: "user", Kind: strata.BelongsTo, One: func(m *jProfile) **jUser { return &m.User }}

func init() {
	strata.Register(&strata.Meta[*jUser]{
		Name: "User", Table: "ja_users", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns:   []string{"id", "name", "email"},
		Relations: []strata.Relationship[*jUser]{jUserRel.Profile, jUserRel.Posts, jUserRel.ChaperonePosts, jUserRel.Comments, jUserRel.Teams},
		Ptr:       func(m *jUser, i int) any { return []any{&m.ID, &m.Name, &m.Email}[i] },
		Value:     func(m *jUser, i int) any { return []any{m.ID, m.Name, m.Email}[i] },
		Model:     func(m *jUser) *strata.Model { return &m.Model },
	})
	strata.Register(&strata.Meta[*jPost]{
		Name: "Post", Table: "ja_posts", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns:   []string{"id", "user_id", "title", "content"},
		Relations: []strata.Relationship[*jPost]{jPostRel.Comments, jPostRel.Author},
		Ptr:       func(m *jPost, i int) any { return []any{&m.ID, &m.UserID, &m.Title, &m.Content}[i] },
		Value:     func(m *jPost, i int) any { return []any{m.ID, m.UserID, m.Title, m.Content}[i] },
		Model:     func(m *jPost) *strata.Model { return &m.Model },
	})
	strata.Register(&strata.Meta[*jComment]{
		Name: "Comment", Table: "ja_comments", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns:   []string{"id", "post_id", "user_id", "content"},
		Relations: []strata.Relationship[*jComment]{jCommentCommenter},
		Ptr:       func(m *jComment, i int) any { return []any{&m.ID, &m.PostID, &m.UserID, &m.Content}[i] },
		Value:     func(m *jComment, i int) any { return []any{m.ID, m.PostID, m.UserID, m.Content}[i] },
		Model:     func(m *jComment) *strata.Model { return &m.Model },
	})
	strata.Register(&strata.Meta[*jProfile]{
		Name: "Profile", Table: "ja_profiles", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns:   []string{"id", "user_id", "date_of_birth", "timezone"},
		Relations: []strata.Relationship[*jProfile]{jProfileUser},
		Ptr:       func(m *jProfile, i int) any { return []any{&m.ID, &m.UserID, &m.DateOfBirth, &m.Timezone}[i] },
		Value:     func(m *jProfile, i int) any { return []any{m.ID, m.UserID, m.DateOfBirth, m.Timezone}[i] },
		Model:     func(m *jProfile) *strata.Model { return &m.Model },
	})
	strata.Register(&strata.Meta[*jTeam]{
		Name: "Team", Table: "ja_teams", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns: []string{"id", "user_id", "name", "personal_team"},
		Ptr:     func(m *jTeam, i int) any { return []any{&m.ID, &m.UserID, &m.Name, &m.PersonalTeam}[i] },
		Value:   func(m *jTeam, i int) any { return []any{m.ID, m.UserID, m.Name, m.PersonalTeam}[i] },
		Model:   func(m *jTeam) *strata.Model { return &m.Model },
	})
}

// The resources, as the source fixtures define them.

func userAttrs(_ *http.Ctx, u *jUser) resource.Map {
	return resource.Map{{"name", u.Name}, {"email", u.Email}}
}

// commentsResolutions counts the calls of the post resource's comments
// relationship (PostResource::$commentsResolutionCount).
var commentsResolutions int

var (
	userRes    = resource.JSONAPI(userAttrs)
	authorRes  = resource.JSONAPI(userAttrs).Type("authors")
	postRes    = resource.JSONAPI[*jPost](nil).AttributeNames("title", "content")
	commentRes = resource.JSONAPI[*jComment](nil).AttributeNames("content")
	profileRes = resource.JSONAPI(func(_ *http.Ctx, p *jProfile) resource.Map {
		return resource.Map{{"timezone", p.Timezone}, {"date_of_birth", p.DateOfBirth}}
	})
)

func init() {
	userRes.Relationships(
		resource.Rel(jUserRel.Comments), resource.Rel(jUserRel.Profile), resource.Rel(jUserRel.Posts),
		resource.Rel(jUserRel.Teams), resource.Rel(jUserRel.ChaperonePosts, postRes),
	)
	authorRes.Relationships(resource.Rel(jUserRel.Comments), resource.Rel(jUserRel.Profile), resource.Rel(jUserRel.ChaperonePosts, postRes))
	postRes.Relationships(
		resource.Rel(jPostRel.Author, authorRes),
		resource.Rel(jPostRel.Comments, commentRes).Using(func(_ *http.Ctx, p *jPost) []*jComment {
			commentsResolutions++
			var out []*jComment
			for i := range p.Comments {
				if p.Comments[i].Content != "private" {
					out = append(out, p.Comments[i])
				}
			}
			return out
		}),
	)
	commentRes.Relationships(resource.Rel(jCommentCommenter, userRes))
	profileRes.Relationships(resource.Rel(jProfileUser, userRes))
	resource.UseJSONAPIResource(userRes)
	resource.UseJSONAPIResource(postRes)
	resource.UseJSONAPIResource(commentRes)
	resource.UseJSONAPIResource(profileRes)
}

// jaSetup installs an in-memory SQLite database with the fixtures'
// tables and returns its connection.
func jaSetup(t *testing.T) *database.Connection {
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
		resource.FlushState()
	})
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		"create table ja_users (id integer primary key autoincrement, name text not null, email text not null)",
		"create table ja_posts (id integer primary key autoincrement, user_id integer not null, title text not null, content text not null)",
		"create table ja_profiles (id integer primary key autoincrement, user_id integer not null unique, date_of_birth text, timezone text)",
		"create table ja_teams (id integer primary key autoincrement, user_id integer not null, name text not null, personal_team integer not null)",
		"create table ja_team_user (id integer primary key autoincrement, team_id integer not null, user_id integer not null, role text, created_at datetime, updated_at datetime)",
		"create table ja_comments (id integer primary key autoincrement, post_id integer not null, user_id integer, content text not null)",
	} {
		if err := conn.Statement(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	return conn
}

var seq int

func mkUser(t *testing.T) *jUser {
	t.Helper()
	seq++
	u := &jUser{Name: fmt.Sprintf("User %d", seq), Email: fmt.Sprintf("user%d@example.com", seq)}
	must(t, strata.Create(context.Background(), u))
	return u
}

func mkPost(t *testing.T, userID int64) *jPost {
	t.Helper()
	seq++
	p := &jPost{UserID: userID, Title: fmt.Sprintf("title%d", seq), Content: fmt.Sprintf("content %d", seq)}
	must(t, strata.Create(context.Background(), p))
	return p
}

func mkComment(t *testing.T, postID, userID int64, content string) *jComment {
	t.Helper()
	if content == "" {
		seq++
		content = fmt.Sprintf("comment %d", seq)
	}
	c := &jComment{PostID: postID, UserID: userID, Content: content}
	must(t, strata.Create(context.Background(), c))
	return c
}

func mkProfile(t *testing.T, userID int64) *jProfile {
	t.Helper()
	p := &jProfile{UserID: userID, DateOfBirth: "2011-06-09", Timezone: "America/Chicago"}
	must(t, strata.Create(context.Background(), p))
	return p
}

func mkTeam(t *testing.T, name string) *jTeam {
	t.Helper()
	owner := mkUser(t)
	tm := &jTeam{UserID: owner.ID, Name: name, PersonalTeam: true}
	must(t, strata.Create(context.Background(), tm))
	return tm
}

func attach(t *testing.T, u *jUser, team *jTeam, role string) {
	t.Helper()
	must(t, jUserRel.Teams.Attach(context.Background(), u, team.ID, map[string]any{"role": role}))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// find loads a model in a handler; a missing one is a bug in the test.
func find[T any](ctx context.Context, id int64) T {
	m, ok, err := strata.Find[T](ctx, id)
	if err != nil || !ok {
		panic(fmt.Sprintf("find %T %d: %v", m, id, err))
	}
	return m
}

// The source TestCase's routes.

func showUser(id int64) http.Handler {
	return func(c *http.Ctx) error {
		return userRes.Make(find[*jUser](c.Context(), id)).Respond(c)
	}
}

func showPost(id int64) http.Handler {
	return func(c *http.Ctx) error {
		return postRes.Make(find[*jPost](c.Context(), id)).Respond(c)
	}
}

func usersPage(c *http.Ctx) error {
	p, err := strata.Query[*jUser](c.Context()).Paginate(pagination.WithRequest(c.Context(), c.R), 5, 0)
	if err != nil {
		return err
	}
	return userRes.Paginate(p).Respond(c)
}

func postsPage(c *http.Ctx) error {
	p, err := strata.Query[*jPost](c.Context()).Paginate(pagination.WithRequest(c.Context(), c.R), 5, 0)
	if err != nil {
		return err
	}
	return postRes.Paginate(p).Respond(c)
}

// get calls h for a GET of target and checks the JSON:API content type.
func get(t *testing.T, target string, h http.Handler) *httptest.Response {
	t.Helper()
	res := httptest.Call(t, h, httptest.NewRequest("GET", target, nil))
	res.AssertStatus(200).AssertHeader("Content-Type", resource.JSONAPIContentType)
	return res
}

// canonical re-encodes JSON with sorted object keys, for comparisons
// that ignore key order (assertExactJson).
func canonical(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var x any
	if err := json.Unmarshal(b, &x); err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(x)
	return string(b)
}

func body(t *testing.T, res *httptest.Response) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %s: %v", res.Body.String(), err)
	}
	return m
}

// exact compares the whole body with want, ignoring key order.
func exact(t *testing.T, res *httptest.Response, want any) {
	t.Helper()
	got := canonical(t, body(t, res))
	if w := canonical(t, want); got != w {
		t.Errorf("body\n got %s\nwant %s", got, w)
	}
}

// path compares the value at a dotted path with want.
func path(t *testing.T, res *httptest.Response, p string, want any) {
	t.Helper()
	v, ok := arr.Get(body(t, res), p)
	if !ok {
		t.Errorf("no %s in %s", p, res.Body.String())
		return
	}
	if got, w := canonical(t, v), canonical(t, want); got != w {
		t.Errorf("%s\n got %s\nwant %s", p, got, w)
	}
}

func count(t *testing.T, res *httptest.Response, p string, n int) {
	t.Helper()
	v, _ := arr.Get(body(t, res), p)
	if l, _ := v.([]any); len(l) != n {
		t.Errorf("%s has %d items, want %d: %s", p, len(l), n, res.Body.String())
	}
}

func missing(t *testing.T, res *httptest.Response, keys ...string) {
	t.Helper()
	b := body(t, res)
	for _, k := range keys {
		if _, ok := b[k]; ok {
			t.Errorf("unexpected %q in %s", k, res.Body.String())
		}
	}
}

type obj = map[string]any

func ident(id int64, typ string) obj { return obj{"id": fmt.Sprint(id), "type": typ} }

func userObj(u *jUser) obj {
	return obj{"id": fmt.Sprint(u.ID), "type": "users", "attributes": obj{"name": u.Name, "email": u.Email}}
}

func postAttrs(p *jPost) obj { return obj{"title": p.Title, "content": p.Content} }

func q(s string) string { return "?" + s }

// --- tests/Http/Resources/JsonApi/JsonApiResourceTest -------------------------------------

// Source: JsonApiResourceTest::testResponseWrapperIsHardCodedToData
func TestJSONAPIWrapperIsData(t *testing.T) {
	resource.Wrap("laravel")
	t.Cleanup(resource.FlushState)
	type thing struct{ ID int }
	res := resource.JSONAPI(func(_ *http.Ctx, m *thing) resource.Map { return resource.Map{{"n", m.ID}} }).
		Type("things").ID(func(_ *http.Ctx, m *thing) string { return fmt.Sprint(m.ID) })
	r := get(t, "/", func(c *http.Ctx) error { return res.Make(&thing{ID: 7}).Respond(c) })
	exact(t, r, obj{"data": obj{"id": "7", "type": "things", "attributes": obj{"n": 7}}})
}

// Source: JsonApiResourceTest::testFlushStateResetsMaxRelationshipDepthToDefault
func TestJSONAPIFlushStateResetsDepth(t *testing.T) {
	if resource.MaxRelationshipDepth() != 5 {
		t.Fatalf("default depth = %d", resource.MaxRelationshipDepth())
	}
	resource.SetMaxRelationshipDepth(10)
	if resource.MaxRelationshipDepth() != 10 {
		t.Fatalf("depth = %d", resource.MaxRelationshipDepth())
	}
	resource.SetMaxRelationshipDepth(-3)
	if resource.MaxRelationshipDepth() != 0 {
		t.Fatalf("negative depth = %d", resource.MaxRelationshipDepth())
	}
	resource.FlushState()
	if resource.MaxRelationshipDepth() != 5 {
		t.Fatalf("flushed depth = %d", resource.MaxRelationshipDepth())
	}
}

// --- tests/Http/Resources/JsonApi/RelationResolverTest ---------------------------------------

// Source: RelationResolverTest: a relationship closure returns the
// related values (typed, so no resource has to be read off what it
// returns), or nil for none.
func TestJSONAPIRelationshipClosures(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	first, second := &thing{ID: 1, Name: "a"}, &thing{ID: 2, Name: "b"}
	res := resource.JSONAPI(userAttrs).Type("users").Relationships(
		resource.RelMany("comments", thingRes, func(*http.Ctx, *jUser) []*thing { return []*thing{first, second} }),
		resource.RelOne("author", thingRes, func(*http.Ctx, *jUser) *thing { return first }),
		resource.RelOne("editor", thingRes, func(*http.Ctx, *jUser) *thing { return nil }),
	)
	r := get(t, "/"+q("include=comments,author,editor"), func(c *http.Ctx) error {
		return res.Make(find[*jUser](c.Context(), u.ID)).Respond(c)
	})
	path(t, r, "data.relationships", obj{
		"comments": obj{"data": []any{obj{"id": "1", "type": "things"}, obj{"id": "2", "type": "things"}}},
		"author":   obj{"data": obj{"id": "1", "type": "things"}},
		"editor":   obj{"data": nil},
	})
	count(t, r, "included", 2)
}

// --- tests/Integration/Http/Resources/JsonApi/JsonApiRequestTest --------------------------------

func jsonAPIRequest(t *testing.T, target string) *resource.JSONAPIRequest {
	t.Helper()
	var r *resource.JSONAPIRequest
	httptest.Call(t, func(c *http.Ctx) error {
		r = resource.NewJSONAPIRequest(c)
		r.SparseFields("")
		r.SparseIncluded()
		return c.NoContent(204)
	}, httptest.NewRequest("GET", target, nil))
	return r
}

func sameStrings(t *testing.T, name string, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") || len(got) != len(want) {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}

// Source: JsonApiRequestTest::testItCanResolveSparseFields
func TestJSONAPIRequestSparseFields(t *testing.T) {
	r := jsonAPIRequest(t, "/?fields[users]=name,email&fields[teams]=name")
	sameStrings(t, "users", r.SparseFields("users"), "name", "email")
	sameStrings(t, "teams", r.SparseFields("teams"), "name")
	sameStrings(t, "posts", r.SparseFields("posts"))
}

// Source: JsonApiRequestTest::testItCanResolveEmptySparseFields
func TestJSONAPIRequestEmptySparseFields(t *testing.T) {
	r := jsonAPIRequest(t, "/")
	sameStrings(t, "users", r.SparseFields("users"))
	sameStrings(t, "teams", r.SparseFields("teams"))
}

// Source: JsonApiRequestTest::testItCanDetermineIfSparseFieldsetWasProvided
func TestJSONAPIRequestHasSparseFieldset(t *testing.T) {
	r := jsonAPIRequest(t, "/?fields[users]=")
	if !r.HasSparseFieldset("users") || r.HasSparseFieldset("posts") {
		t.Errorf("HasSparseFieldset users=%v posts=%v", r.HasSparseFieldset("users"), r.HasSparseFieldset("posts"))
	}
}

// Source: JsonApiRequestTest::testItIgnoresNonStringSparseFields
func TestJSONAPIRequestNonStringSparseFields(t *testing.T) {
	r := jsonAPIRequest(t, "/?fields[users][]=name&fields[users][]=email")
	sameStrings(t, "users", r.SparseFields("users"))
	if !r.HasSparseFieldset("users") {
		t.Error("a non-string fieldset is still given")
	}
}

const includes = "include=teams,posts.author,posts.comments,profile.user.profile"

// Source: JsonApiRequestTest::testItCanResolveSparseIncluded
func TestJSONAPIRequestSparseIncluded(t *testing.T) {
	r := jsonAPIRequest(t, "/?"+includes)
	sameStrings(t, "all", r.SparseIncluded(), "teams", "posts", "profile")
	sameStrings(t, "teams", r.SparseIncluded("teams"))
	sameStrings(t, "posts", r.SparseIncluded("posts"), "author", "comments")
	sameStrings(t, "profile", r.SparseIncluded("profile"), "user.profile")
}

// Source: JsonApiRequestTest::testItCanREsolveSparseIncludedWithMaxRelationshipNesting
func TestJSONAPIRequestSparseIncludedDepth(t *testing.T) {
	resource.SetMaxRelationshipDepth(2)
	t.Cleanup(resource.FlushState)
	r := jsonAPIRequest(t, "/?"+includes)
	sameStrings(t, "all", r.SparseIncluded(), "teams", "posts", "profile")
	sameStrings(t, "posts", r.SparseIncluded("posts"), "author", "comments")
	sameStrings(t, "profile", r.SparseIncluded("profile"), "user")
}

// Source: JsonApiRequestTest::testItDropsNestedSparseIncludedWithZeroMaxRelationshipNesting
func TestJSONAPIRequestSparseIncludedZeroDepth(t *testing.T) {
	resource.SetMaxRelationshipDepth(0)
	t.Cleanup(resource.FlushState)
	r := jsonAPIRequest(t, "/?include=teams,posts.author,profile.user.profile")
	sameStrings(t, "all", r.SparseIncluded(), "teams", "posts", "profile")
	sameStrings(t, "posts", r.SparseIncluded("posts"))
	sameStrings(t, "profile", r.SparseIncluded("profile"))
}

// Source: JsonApiRequestTest::testItCanResolveEmptySparseIncluded
func TestJSONAPIRequestEmptySparseIncluded(t *testing.T) {
	sameStrings(t, "all", jsonAPIRequest(t, "/").SparseIncluded())
}

// Source: JsonApiRequestTest::testItIgnoresNonStringSparseIncluded
func TestJSONAPIRequestNonStringSparseIncluded(t *testing.T) {
	r := jsonAPIRequest(t, "/?include[]=teams&include[]=posts")
	sameStrings(t, "all", r.SparseIncluded())
	sameStrings(t, "teams", r.SparseIncluded("teams"))
}

// --- tests/Integration/Http/Resources/JsonApi/JsonApiResourceTest --------------------------------

// Source: JsonApiResourceTest::testItCanGenerateJsonApiResponse
func TestJSONAPIResponse(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	res := get(t, "/", showUser(u.ID))
	exact(t, res, obj{"data": userObj(u)})
	missing(t, res, "jsonapi", "included")
}

// Source: JsonApiResourceTest::testItCanGenerateJsonApiResponseWithSparseFieldsets
func TestJSONAPISparseFieldsets(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	res := get(t, "/"+q("fields[users]=name"), showUser(u.ID))
	exact(t, res, obj{"data": obj{"id": fmt.Sprint(u.ID), "type": "users", "attributes": obj{"name": u.Name}}})
	missing(t, res, "jsonapi", "included")
}

// Source: JsonApiResourceTest::testItCanGenerateJsonApiResponseWithEmptySparseFieldsets
func TestJSONAPIEmptySparseFieldsets(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	res := get(t, "/"+q("fields[users]="), showUser(u.ID))
	exact(t, res, obj{"data": ident(u.ID, "users")})
}

// Source: JsonApiResourceTest::testItCanGenerateJsonApiResponseWithEmptyRelationshipsUsingSparseIncluded
func TestJSONAPIEmptyRelationships(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	res := get(t, "/"+q("include=posts"), showUser(u.ID))
	want := userObj(u)
	want["relationships"] = obj{"posts": obj{"data": []any{}}}
	exact(t, res, obj{"data": want})
	missing(t, res, "jsonapi", "included")
}

// teamObj is the default resource object of a team reached through
// user's teams with role.
func teamObj(t *testing.T, team *jTeam, u *jUser, role string, membership obj) obj {
	t.Helper()
	return obj{"id": fmt.Sprint(team.ID), "type": "teams", "attributes": obj{
		"id": team.ID, "user_id": team.UserID, "name": team.Name, "personal_team": true,
		"membership": membership,
	}}
}

// memberships returns the membership objects of the included teams, in
// order, for comparing the rest of the document.
func memberships(t *testing.T, res *httptest.Response) []any {
	t.Helper()
	var out []any
	inc, _ := body(t, res)["included"].([]any)
	for _, e := range inc {
		m, _ := e.(map[string]any)
		if m["type"] != "teams" {
			continue
		}
		a, _ := m["attributes"].(map[string]any)
		out = append(out, a["membership"])
	}
	return out
}

func checkMembership(t *testing.T, m any, u *jUser, team *jTeam, role string) obj {
	t.Helper()
	mm, ok := m.(map[string]any)
	if !ok {
		t.Fatalf("membership = %v", m)
	}
	if mm["role"] != role || fmt.Sprint(mm["user_id"]) != fmt.Sprint(u.ID) || fmt.Sprint(mm["team_id"]) != fmt.Sprint(team.ID) {
		t.Errorf("membership = %v, want role %s user %d team %d", mm, role, u.ID, team.ID)
	}
	for _, k := range []string{"created_at", "updated_at"} {
		if s, _ := mm[k].(string); s == "" {
			t.Errorf("membership %s = %v", k, mm[k])
		}
	}
	return mm
}

// Source: JsonApiResourceTest::testItCanGenerateJsonApiResponseWithRelationshipsUsingSparseIncluded
func TestJSONAPIRelationshipsIncluded(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	profile := mkProfile(t, u.ID)
	team := mkTeam(t, "Laravel Team")
	attach(t, u, team, "Admin")
	attach(t, u, team, "Member")
	p1, p2 := mkPost(t, u.ID), mkPost(t, u.ID)

	res := get(t, "/"+q("include=profile,posts,teams"), showUser(u.ID))
	ms := memberships(t, res)
	if len(ms) != 2 {
		t.Fatalf("memberships = %v", ms)
	}
	m1, m2 := checkMembership(t, ms[0], u, team, "Admin"), checkMembership(t, ms[1], u, team, "Member")
	data := userObj(u)
	data["relationships"] = obj{
		"posts":   obj{"data": []any{ident(p1.ID, "posts"), ident(p2.ID, "posts")}},
		"profile": obj{"data": ident(profile.ID, "profiles")},
		"teams":   obj{"data": []any{ident(team.ID, "teams"), ident(team.ID, "teams")}},
	}
	exact(t, res, obj{
		"data": data,
		"included": []any{
			obj{"id": fmt.Sprint(profile.ID), "type": "profiles", "attributes": obj{"date_of_birth": "2011-06-09", "timezone": "America/Chicago"}},
			obj{"id": fmt.Sprint(p1.ID), "type": "posts", "attributes": postAttrs(p1)},
			obj{"id": fmt.Sprint(p2.ID), "type": "posts", "attributes": postAttrs(p2)},
			teamObj(t, team, u, "Admin", m1),
			teamObj(t, team, u, "Member", m2),
		},
	})
}

// pageMeta is the pagination links and meta of a single page of n items
// at path.
func pageLinksMeta(t *testing.T, res *httptest.Response, path string, n int) {
	t.Helper()
	b := body(t, res)
	links, _ := b["links"].(map[string]any)
	if links["first"] != "http://example.com"+path+"?page=1" || links["last"] != "http://example.com"+path+"?page=1" || links["next"] != nil || links["prev"] != nil {
		t.Errorf("links = %v", links)
	}
	meta, _ := b["meta"].(map[string]any)
	if fmt.Sprint(meta["current_page"], meta["per_page"], meta["total"], meta["to"]) != fmt.Sprint(1, 5, n, n) {
		t.Errorf("meta = %v", meta)
	}
}

// Source: JsonApiResourceTest::testItCanGenerateJsonApiResponseWithRelationshipsUsingSparseIncludedAndSparseFieldsets
func TestJSONAPIIncludedWithSparseFieldsets(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	p1, p2 := mkPost(t, u.ID), mkPost(t, u.ID)
	res := get(t, "/posts"+q("include=author&fields[authors]=name"), postsPage)
	author := obj{"data": ident(u.ID, "authors")}
	path(t, res, "data", []any{
		obj{"id": fmt.Sprint(p1.ID), "type": "posts", "attributes": postAttrs(p1), "relationships": obj{"author": author}},
		obj{"id": fmt.Sprint(p2.ID), "type": "posts", "attributes": postAttrs(p2), "relationships": obj{"author": author}},
	})
	path(t, res, "included", []any{obj{"id": fmt.Sprint(u.ID), "type": "authors", "attributes": obj{"name": u.Name}}})
	pageLinksMeta(t, res, "/posts", 2)
	missing(t, res, "jsonapi")
}

// Source: JsonApiResourceTest::testItCanResolveRelationshipWithCustomNameAndResourceClass
func TestJSONAPIRelationshipWithCustomResource(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	mkProfile(t, u.ID)
	p1, _ := mkPost(t, u.ID), mkPost(t, u.ID)
	mkComment(t, p1.ID, u.ID, "")
	res := get(t, "/"+q("include=author"), showPost(p1.ID))
	exact(t, res, obj{
		"data": obj{"id": fmt.Sprint(p1.ID), "type": "posts", "attributes": postAttrs(p1),
			"relationships": obj{"author": obj{"data": ident(u.ID, "authors")}}},
		"included": []any{obj{"id": fmt.Sprint(u.ID), "type": "authors", "attributes": obj{"name": u.Name, "email": u.Email}}},
	})
}

// Source: JsonApiResourceTest::testItCanResolveRelationshipWithNestedRelationship
func TestJSONAPINestedRelationship(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	mkProfile(t, u.ID)
	p1, _ := mkPost(t, u.ID), mkPost(t, u.ID)
	cm := mkComment(t, p1.ID, u.ID, "")
	res := get(t, "/"+q("include=author,comments.commenter"), showPost(p1.ID))
	exact(t, res, obj{
		"data": obj{"id": fmt.Sprint(p1.ID), "type": "posts", "attributes": postAttrs(p1), "relationships": obj{
			"author":   obj{"data": ident(u.ID, "authors")},
			"comments": obj{"data": []any{ident(cm.ID, "comments")}},
		}},
		"included": []any{
			obj{"id": fmt.Sprint(u.ID), "type": "authors", "attributes": obj{"name": u.Name, "email": u.Email}},
			obj{"id": fmt.Sprint(cm.ID), "type": "comments", "attributes": obj{"content": cm.Content},
				"relationships": obj{"commenter": obj{"data": ident(u.ID, "users")}}},
			userObj(u),
		},
	})
}

// Source: JsonApiResourceTest::testItCanResolveNestedRelationshipThroughClosureReturningResourceCollection
func TestJSONAPINestedRelationshipThroughClosure(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	public, private := mkPost(t, u.ID), mkPost(t, u.ID)
	pc := mkComment(t, public.ID, u.ID, "public")
	hidden := mkComment(t, private.ID, u.ID, "private")
	res := get(t, "/"+q("include=posts.comments"), showUser(u.ID))
	path(t, res, "data.relationships.posts.data.0.id", fmt.Sprint(public.ID))
	path(t, res, "included.0.relationships.comments.data.0.id", fmt.Sprint(pc.ID))
	inc, _ := body(t, res)["included"].([]any)
	for _, e := range inc {
		if m := e.(map[string]any); m["type"] == "comments" && m["id"] == fmt.Sprint(hidden.ID) {
			t.Errorf("the private comment is included: %s", res.Body.String())
		}
	}
}

// Source: JsonApiResourceTest::testItIgnoresNestedIncludesThatAreNotResourceRelationships
func TestJSONAPIIgnoresUnknownNestedIncludes(t *testing.T) {
	jaSetup(t)
	u, other := mkUser(t), mkUser(t)
	p := mkPost(t, other.ID)
	mkComment(t, p.ID, u.ID, "")
	mkComment(t, p.ID, other.ID, "")
	res := get(t, "/"+q("include=comments.truncate"), showUser(u.ID))
	count(t, res, "included", 1)
	if n, _ := strata.Query[*jComment](context.Background()).Count(context.Background()); n != 2 {
		t.Errorf("comments = %d", n)
	}
}

// Source: JsonApiResourceTest::testItIgnoresDeeplyNestedIncludesThatAreNotResourceRelationships
func TestJSONAPIIgnoresDeepUnknownNestedIncludes(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	p := mkPost(t, u.ID)
	mkComment(t, p.ID, u.ID, "")
	other := mkUser(t)
	mkComment(t, mkPost(t, other.ID).ID, other.ID, "")
	res := get(t, "/"+q("include=posts.comments.truncate"), showUser(u.ID))
	count(t, res, "included", 2)
	if n, _ := strata.Query[*jComment](context.Background()).Count(context.Background()); n != 2 {
		t.Errorf("comments = %d", n)
	}
}

// queries counts the statements run by the handler after the fixtures.
func queries(t *testing.T, conn *database.Connection, fn func()) int {
	t.Helper()
	conn.FlushQueryLog()
	conn.EnableQueryLog()
	fn()
	conn.DisableQueryLog()
	return len(conn.QueryLog())
}

// Source: JsonApiResourceTest::testItEagerLoadsNestedIncludesForAllRelatedModelsAtOnce
func TestJSONAPIEagerLoadsNestedIncludesAtOnce(t *testing.T) {
	conn := jaSetup(t)
	u := mkUser(t)
	for range 3 {
		mkComment(t, mkPost(t, u.ID).ID, u.ID, "")
	}
	n := queries(t, conn, func() {
		count(t, get(t, "/"+q("include=posts.comments"), showUser(u.ID)), "included", 6)
	})
	// One query for the user, one for the posts and one for the comments.
	if n != 3 {
		t.Errorf("queries = %d, want 3", n)
	}
}

// Source: JsonApiResourceTest::testItResolvesEachRelationshipClosureOnceWhenIncludingNestedRelationships
func TestJSONAPIRelationshipClosureResolvedOncePerModel(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	p1 := mkPost(t, u.ID)
	mkComment(t, p1.ID, u.ID, "public")
	mkComment(t, mkPost(t, u.ID).ID, u.ID, "public")
	commentsResolutions = 0
	res := get(t, "/"+q("include=posts.comments"), showUser(u.ID))
	path(t, res, "data.relationships.posts.data.0.id", fmt.Sprint(p1.ID))
	if commentsResolutions != 2 {
		t.Errorf("comments closure ran %d times, want 2", commentsResolutions)
	}
}

func profileIncluded(p *jProfile, u *jUser) obj {
	return obj{"id": fmt.Sprint(p.ID), "type": "profiles", "attributes": obj{"date_of_birth": "2011-06-09", "timezone": "America/Chicago"},
		"relationships": obj{"user": obj{"data": ident(u.ID, "users")}}}
}

// Source: JsonApiResourceTest::testItCanResolveRelationshipWithRecursiveNestedRelationship
func TestJSONAPIRecursiveNestedRelationship(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	p := mkProfile(t, u.ID)
	res := get(t, "/"+q("include=profile.user.profile"), showUser(u.ID))
	data := userObj(u)
	data["relationships"] = obj{"profile": obj{"data": ident(p.ID, "profiles")}}
	included := userObj(u)
	included["relationships"] = obj{"profile": obj{"data": ident(p.ID, "profiles")}}
	exact(t, res, obj{"data": data, "included": []any{profileIncluded(p, u), included}})
}

// Source: JsonApiResourceTest::testItCanResolveRelationshipWithRecursiveNestedRelationshipLimitedToDepthConfiguration
func TestJSONAPIRecursiveNestedRelationshipDepth(t *testing.T) {
	jaSetup(t)
	resource.SetMaxRelationshipDepth(2)
	u := mkUser(t)
	p := mkProfile(t, u.ID)
	res := get(t, "/"+q("include=profile.user.profile"), showUser(u.ID))
	data := userObj(u)
	data["relationships"] = obj{"profile": obj{"data": ident(p.ID, "profiles")}}
	exact(t, res, obj{"data": data, "included": []any{profileIncluded(p, u), userObj(u)}})
}

// Source: JsonApiResourceTest::testItCanResolveRelationshipWithoutRedundantIncludedRelationship
func TestJSONAPINoRedundantIncluded(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	p1, p2 := mkPost(t, u.ID), mkPost(t, u.ID)
	res := get(t, "/posts"+q("include=author"), postsPage)
	author := obj{"data": ident(u.ID, "authors")}
	path(t, res, "data", []any{
		obj{"id": fmt.Sprint(p1.ID), "type": "posts", "attributes": postAttrs(p1), "relationships": obj{"author": author}},
		obj{"id": fmt.Sprint(p2.ID), "type": "posts", "attributes": postAttrs(p2), "relationships": obj{"author": author}},
	})
	path(t, res, "included", []any{obj{"id": fmt.Sprint(u.ID), "type": "authors", "attributes": obj{"name": u.Name, "email": u.Email}}})
	pageLinksMeta(t, res, "/posts", 2)
	missing(t, res, "jsonapi")
}

// withChaperonePosts is the source route users/{id}/with-chaperone-posts:
// the user with its chaperone posts loaded, each pointing back at it.
func withChaperonePosts(id int64) http.Handler {
	return func(c *http.Ctx) error {
		u := find[*jUser](c.Context(), id)
		if err := strata.Load(c.Context(), u, jUserRel.ChaperonePosts); err != nil {
			return err
		}
		return userRes.Make(u).Respond(c)
	}
}

// Source: JsonApiResourceTest::testItHandlesBidirectionalRelationshipsWithChaperoneWithoutInfiniteLoop
func TestJSONAPIChaperoneDoesNotLoop(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	p := mkPost(t, u.ID)
	res := get(t, "/"+q("include=chaperonePosts"), withChaperonePosts(u.ID))
	path(t, res, "data.id", fmt.Sprint(u.ID))
	path(t, res, "data.type", "users")
	path(t, res, "data.relationships.chaperonePosts.data.0.type", "posts")
	path(t, res, "data.relationships.chaperonePosts.data.0.id", fmt.Sprint(p.ID))
	path(t, res, "included.0.type", "posts")
	path(t, res, "included.1.type", "authors")
	count(t, res, "included", 2)
}

// thing is the source's array-backed resource value.
type thing struct {
	ID                  int
	Name, Secret, Notes string
}

var thingRes = resource.JSONAPI(func(_ *http.Ctx, m *thing) resource.Map { return resource.Map{{"name", m.Name}} }).
	Type("things").ID(func(_ *http.Ctx, m *thing) string { return fmt.Sprint(m.ID) })

// Source: JsonApiResourceTest::testIncludedResourcesCanBeArrayBackedCustomResources
func TestJSONAPIIncludedNonModelResources(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	res := resource.JSONAPI(userAttrs).Type("users").Relationships(
		resource.RelOne("things", thingRes, func(*http.Ctx, *jUser) *thing { return &thing{ID: 99, Name: "test"} }),
	)
	r := get(t, "/"+q("include=things"), func(c *http.Ctx) error { return res.Make(find[*jUser](c.Context(), u.ID)).Respond(c) })
	path(t, r, "data.id", fmt.Sprint(u.ID))
	path(t, r, "data.type", "users")
	path(t, r, "included.0.id", "99")
	path(t, r, "included.0.type", "things")
	path(t, r, "included.0.attributes.name", "test")
	count(t, r, "included", 1)
}

// Source: JsonApiResourceTest::testTopLevelArrayBackedCustomResourceCanGenerateJsonApiResponse
func TestJSONAPINonModelResource(t *testing.T) {
	res := get(t, "/things/99", func(c *http.Ctx) error { return thingRes.Make(&thing{ID: 99, Name: "test"}).Respond(c) })
	exact(t, res, obj{"data": obj{"id": "99", "type": "things", "attributes": obj{"name": "test"}}})
	missing(t, res, "jsonapi", "included")
}

// Source: JsonApiResourceTest::testAttributesCanBeConditionallyMerged
func TestJSONAPIMergedAttributes(t *testing.T) {
	res := resource.JSONAPI(func(_ *http.Ctx, m *thing) resource.Map {
		return resource.Map{
			{"name", m.Name},
			resource.MergeWhen(false, resource.Map{{"secret", m.Secret}}),
			resource.MergeWhen(true, resource.Map{{"notes", m.Notes}}),
		}
	}).Type("things").ID(func(_ *http.Ctx, m *thing) string { return fmt.Sprint(m.ID) })
	r := get(t, "/", func(c *http.Ctx) error {
		return res.Make(&thing{ID: 99, Name: "test", Secret: "hidden", Notes: "internal"}).Respond(c)
	})
	exact(t, r, obj{"data": obj{"id": "99", "type": "things", "attributes": obj{"name": "test", "notes": "internal"}}})
}

// Source: JsonApiResourceTest::testSameModelWithTheSameResourceTypeIsDeduplicated
func TestJSONAPISameTypeAndIDDeduplicated(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	p1, p2 := mkPost(t, u.ID), mkPost(t, u.ID)
	mkComment(t, p1.ID, u.ID, "")
	mkComment(t, p2.ID, u.ID, "")
	res := get(t, "/posts"+q("include=comments.commenter"), postsPage)
	count(t, res, "included", 3)
	types := map[string]int{}
	for _, e := range body(t, res)["included"].([]any) {
		types[e.(map[string]any)["type"].(string)]++
	}
	if types["comments"] != 2 || types["users"] != 1 {
		t.Errorf("included types = %v", types)
	}
}

// Source: JsonApiResourceTest::testDifferentModelInstancesWithSameTypeAndIdAreDeduplicated
func TestJSONAPIDifferentInstancesDeduplicated(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	res := resource.JSONAPI(userAttrs).Type("users").Relationships(
		resource.RelMany("duplicates", userRes, func(c *http.Ctx, _ *jUser) []*jUser {
			return []*jUser{find[*jUser](c.Context(), u.ID), find[*jUser](c.Context(), u.ID)}
		}),
	)
	r := get(t, "/"+q("include=duplicates"), func(c *http.Ctx) error { return res.Make(find[*jUser](c.Context(), u.ID)).Respond(c) })
	inc, _ := body(t, r)["included"].([]any)
	if len(inc) != 1 {
		t.Fatalf("included = %s", r.Body.String())
	}
	if m := inc[0].(map[string]any); m["type"] != "users" || m["id"] != fmt.Sprint(u.ID) {
		t.Errorf("included = %v", m)
	}
}

// Source: JsonApiResourceTest::testSameModelOnDifferentResourcesIsNotDeduplicated
func TestJSONAPISameModelDifferentTypesNotDeduplicated(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	p := mkPost(t, u.ID)
	res := get(t, "/"+q("include=chaperonePosts.author"), withChaperonePosts(u.ID))
	path(t, res, "data.id", fmt.Sprint(u.ID))
	path(t, res, "data.type", "users")
	path(t, res, "included.0.type", "posts")
	path(t, res, "included.0.id", fmt.Sprint(p.ID))
	path(t, res, "included.1.type", "authors")
	path(t, res, "included.1.id", fmt.Sprint(u.ID))
	count(t, res, "included", 2)
}

// --- tests/Integration/Http/Resources/JsonApi/JsonApiCollectionTest -------------------------------

func mkUsers(t *testing.T, n int) []*jUser {
	t.Helper()
	out := make([]*jUser, n)
	for i := range out {
		out[i] = mkUser(t)
	}
	return out
}

// Source: JsonApiCollectionTest::testItCanGenerateJsonApiResponse
func TestJSONAPICollection(t *testing.T) {
	jaSetup(t)
	users := mkUsers(t, 5)
	res := get(t, "/users", usersPage)
	var want []any
	for _, u := range users {
		want = append(want, userObj(u))
	}
	path(t, res, "data", want)
	missing(t, res, "jsonapi", "included")
}

// Source: JsonApiCollectionTest::testItCanGenerateJsonApiResponseWithSparseFieldsets
func TestJSONAPICollectionSparseFieldsets(t *testing.T) {
	jaSetup(t)
	users := mkUsers(t, 5)
	res := get(t, "/users/"+q("fields[users]=name"), usersPage)
	var want []any
	for _, u := range users {
		want = append(want, obj{"id": fmt.Sprint(u.ID), "type": "users", "attributes": obj{"name": u.Name}})
	}
	path(t, res, "data", want)
	missing(t, res, "jsonapi", "included")
}

// Source: JsonApiCollectionTest::testItCanGenerateJsonApiResponseWithEmptyRelationshipsUsingSparseIncluded
func TestJSONAPICollectionEmptyRelationships(t *testing.T) {
	jaSetup(t)
	users := mkUsers(t, 5)
	res := get(t, "/users/"+q("include=posts"), usersPage)
	var want []any
	for _, u := range users {
		o := userObj(u)
		o["relationships"] = obj{"posts": obj{"data": []any{}}}
		want = append(want, o)
	}
	path(t, res, "data", want)
	missing(t, res, "jsonapi", "included")
}

// Source: JsonApiCollectionTest::testItCanGenerateJsonApiResponseWithRelationshipsUsingSparseIncluded
func TestJSONAPICollectionRelationshipsIncluded(t *testing.T) {
	jaSetup(t)
	users := mkUsers(t, 4)
	u := mkUser(t)
	profile := mkProfile(t, u.ID)
	team := mkTeam(t, "Laravel Team") // its owner is the page's sixth user
	attach(t, u, team, "Admin")
	attach(t, u, team, "Member")
	p1, p2 := mkPost(t, u.ID), mkPost(t, u.ID)

	res := get(t, "/users"+q("include=profile,posts,teams"), usersPage)
	var data []any
	for _, x := range users {
		o := userObj(x)
		o["relationships"] = obj{"profile": obj{"data": nil}, "posts": obj{"data": []any{}}, "teams": obj{"data": []any{}}}
		data = append(data, o)
	}
	o := userObj(u)
	o["relationships"] = obj{
		"profile": obj{"data": ident(profile.ID, "profiles")},
		"posts":   obj{"data": []any{ident(p1.ID, "posts"), ident(p2.ID, "posts")}},
		"teams":   obj{"data": []any{ident(team.ID, "teams"), ident(team.ID, "teams")}},
	}
	data = append(data, o)
	path(t, res, "data", data)
	ms := memberships(t, res)
	if len(ms) != 2 {
		t.Fatalf("memberships = %v", ms)
	}
	m1, m2 := checkMembership(t, ms[0], u, team, "Admin"), checkMembership(t, ms[1], u, team, "Member")
	path(t, res, "included", []any{
		obj{"id": fmt.Sprint(profile.ID), "type": "profiles", "attributes": obj{"timezone": "America/Chicago", "date_of_birth": "2011-06-09"}},
		obj{"id": fmt.Sprint(p1.ID), "type": "posts", "attributes": postAttrs(p1)},
		obj{"id": fmt.Sprint(p2.ID), "type": "posts", "attributes": postAttrs(p2)},
		teamObj(t, team, u, "Admin", m1),
		teamObj(t, team, u, "Member", m2),
	})
}

// Source: JsonApiCollectionTest::testItIncludesIdenticalBelongsToManyResourcesOnce
func TestJSONAPICollectionIdenticalPivotResourcesOnce(t *testing.T) {
	jaSetup(t)
	users := mkUsers(t, 2)
	team := mkTeam(t, "Laravel Team")
	for _, u := range users {
		attach(t, u, team, "Member")
	}
	res := get(t, "/users"+q("include=teams&fields[teams]=name"), usersPage)
	path(t, res, "data.0.relationships.teams.data", []any{ident(team.ID, "teams")})
	path(t, res, "data.1.relationships.teams.data", []any{ident(team.ID, "teams")})
	path(t, res, "included", []any{obj{"id": fmt.Sprint(team.ID), "type": "teams", "attributes": obj{"name": "Laravel Team"}}})
}

// Source: JsonApiCollectionTest::testItIncludesIdenticalBelongsToManyResourcesWithLazyAttributesOnce
func TestJSONAPICollectionIdenticalPivotResourcesWithLazyAttributesOnce(t *testing.T) {
	jaSetup(t)
	users := mkUsers(t, 2)
	team := mkTeam(t, "Laravel Team")
	for _, u := range users {
		attach(t, u, team, "Member")
	}
	teamRes := resource.JSONAPI(func(_ *http.Ctx, m *jTeam) resource.Map {
		return resource.Map{{"name", m.Name}, {"tags", func() any { return []string{"php"} }}}
	}).Type("teams")
	lazyUsers := resource.JSONAPI(func(_ *http.Ctx, u *jUser) resource.Map { return resource.Map{{"name", u.Name}} }).
		Type("users").Relationships(resource.Rel(jUserRel.Teams, teamRes))
	res := get(t, "/"+q("include=teams"), func(c *http.Ctx) error {
		all, err := strata.All[*jUser](c.Context())
		if err != nil {
			return err
		}
		return lazyUsers.Collection(all[:2]).Respond(c)
	})
	path(t, res, "included", []any{obj{"id": fmt.Sprint(team.ID), "type": "teams", "attributes": obj{"name": "Laravel Team", "tags": []any{"php"}}}})
}

// Source: JsonApiCollectionTest::testItEagerLoadsIncludesForAllResourcesAtOnce
func TestJSONAPICollectionEagerLoadsAtOnce(t *testing.T) {
	conn := jaSetup(t)
	for _, u := range mkUsers(t, 3) {
		mkProfile(t, u.ID)
		mkPost(t, u.ID)
	}
	n := queries(t, conn, func() {
		count(t, get(t, "/posts"+q("include=author.profile"), postsPage), "included", 6)
	})
	// One query for the count, one for the posts, one for the authors and
	// one for their profiles.
	if n != 4 {
		t.Errorf("queries = %d, want 4", n)
	}
}

// Source: JsonApiCollectionTest::testItCanGenerateJsonApiResponseForObjectBackedResources
func TestJSONAPICollectionOfNonModels(t *testing.T) {
	res := get(t, "/things", func(c *http.Ctx) error { return thingRes.Collection([]*thing{{ID: 99, Name: "test"}}).Respond(c) })
	exact(t, res, obj{"data": []any{obj{"id": "99", "type": "things", "attributes": obj{"name": "test"}}}})
}

// --- Go additions --------------------------------------------------------------------------------

func TestJSONAPIIdentificationErrors(t *testing.T) {
	type plain struct{ N int }
	_, err := resource.JSONAPI[*plain](nil).Type("plains").Make(&plain{1}).JSON(nil)
	var ie *resource.IdentificationError
	if !errors.As(err, &ie) || !strings.Contains(err.Error(), "Unable to resolve resource object ID for [") {
		t.Errorf("missing id: %v", err)
	}
	_, err = resource.JSONAPI[*plain](nil).ID(func(*http.Ctx, *plain) string { return "1" }).Make(&plain{1}).JSON(nil)
	if !errors.As(err, &ie) || !strings.Contains(err.Error(), "Unable to resolve resource object type for [") {
		t.Errorf("missing type: %v", err)
	}
}

func TestJSONAPIInformationLinksAndMeta(t *testing.T) {
	jaSetup(t)
	resource.ConfigureJSONAPI(resource.JSONAPIInfo{Version: "1.1", Meta: resource.Map{{"api", "golara"}}})
	u := mkUser(t)
	res := resource.JSONAPI(userAttrs).Type("users").
		Links(func(_ *http.Ctx, u *jUser) resource.Map {
			return resource.Map{{"self", fmt.Sprintf("/users/%d", u.ID)}}
		}).
		Meta(func(*http.Ctx, *jUser) resource.Map { return resource.Map{{"readonly", true}} })
	r := get(t, "/", func(c *http.Ctx) error {
		return res.Make(find[*jUser](c.Context(), u.ID)).Additional(resource.Map{{"meta", resource.Map{{"page", 1}}}}).Respond(c)
	})
	want := userObj(u)
	want["links"] = obj{"self": fmt.Sprintf("/users/%d", u.ID)}
	want["meta"] = obj{"readonly": true}
	exact(t, r, obj{"data": want, "jsonapi": obj{"version": "1.1", "meta": obj{"api": "golara"}}, "meta": obj{"page": 1}})

	resource.ConfigureJSONAPI(resource.JSONAPIInfo{})
	missing(t, get(t, "/", func(c *http.Ctx) error { return res.Make(find[*jUser](c.Context(), u.ID)).Respond(c) }), "jsonapi")
}

func TestJSONAPIIgnoreFieldsets(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	r := get(t, "/"+q("fields[users]=name"), func(c *http.Ctx) error {
		return userRes.Make(find[*jUser](c.Context(), u.ID)).IgnoreFieldsAndIncludesInQueryString().Respond(c)
	})
	exact(t, r, obj{"data": userObj(u)})
}

func TestJSONAPIMarshalAndDefaults(t *testing.T) {
	jaSetup(t)
	u := mkUser(t)
	b, err := json.Marshal(resource.JSONAPIResourceFor[*jTeam]().Make(&jTeam{ID: 3, UserID: u.ID, Name: "Core", PersonalTeam: true}))
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`{"data":{"id":"3","type":"teams","attributes":{"id":3,"user_id":%d,"name":"Core","personal_team":true}}}`, u.ID)
	if string(b) != want {
		t.Errorf("json\n got %s\nwant %s", b, want)
	}
	b, err = json.Marshal(thingRes.Collection([]*thing{{ID: 1, Name: "a"}}))
	if err != nil || string(b) != `[{"id":"1","type":"things","attributes":{"name":"a"}}]` {
		t.Errorf("collection json = %s, %v", b, err)
	}
	b, err = json.Marshal(userRes.Make(nil))
	if err != nil || string(b) != `{"data":null}` {
		t.Errorf("nil json = %s, %v", b, err)
	}
	// Nested in a Map, an item keeps its "data" member.
	out, err := resource.Of(func(*http.Ctx, int) resource.Map {
		return resource.Map{{"thing", thingRes.Make(&thing{ID: 2, Name: "b"})}}
	}).Make(1).JSON(nil)
	if err != nil || string(out) != `{"data":{"thing":{"data":{"id":"2","type":"things","attributes":{"name":"b"}}}}}` {
		t.Errorf("nested = %s, %v", out, err)
	}
}

func TestJSONAPICreatedStatus(t *testing.T) {
	jaSetup(t)
	res := httptest.Call(t, func(c *http.Ctx) error {
		u := &jUser{Name: "New", Email: "new@example.com"}
		if err := strata.Create(c.Context(), u); err != nil {
			return err
		}
		return userRes.Make(u).Header("X-Test", "1").Respond(c)
	}, httptest.NewRequest("POST", "/", nil))
	res.AssertStatus(201).AssertHeader("X-Test", "1").AssertHeader("Content-Type", resource.JSONAPIContentType)
}
