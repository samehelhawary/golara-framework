package strata

import (
	"context"
	"slices"
	"testing"
)

// agUser is rlUser with a ReadOnly posts_count field: WithCount("posts")
// fills it; other aggregates are kept with the model.
type agUser struct {
	IDModel
	Name       string
	PostsCount int64
	Posts      []*rlPost
	Profile    *rlProfile
}

var (
	agUserPosts   = &Relation[*agUser, *rlPost]{Name: "posts", Kind: HasMany, ForeignKey: "user_id", Many: func(m *agUser) *[]*rlPost { return &m.Posts }}
	agUserProfile = &Relation[*agUser, *rlProfile]{Name: "profile", Kind: HasOne, ForeignKey: "user_id", One: func(m *agUser) **rlProfile { return &m.Profile }}
)

func init() {
	Register(&Meta[*agUser]{
		Name: "AgUser", Table: "rl_users", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		Columns:  []string{"id", "name", "posts_count", "created_at", "updated_at"},
		ReadOnly: []string{"posts_count"},
		Ptr: func(m *agUser, i int) any {
			return []any{&m.ID, &m.Name, &m.PostsCount, &m.CreatedAt, &m.UpdatedAt}[i]
		},
		Value:     func(m *agUser, i int) any { return []any{m.ID, m.Name, m.PostsCount, m.CreatedAt, m.UpdatedAt}[i] },
		State:     func(m *agUser) *State { return m.StrataState() },
		Relations: []Relationship[*agUser]{agUserPosts, agUserProfile},
	})
}

// agSeed creates users u1 (3 posts, one published, with 2 comments each),
// u2 (1 post) and u3 (none); u1 has a profile.
func agSeed(ctx context.Context, t testing.TB) {
	t.Helper()
	users := rlSeed(ctx, t, 3, 0, 0)
	ctx = Unguarded(ctx)
	for i, n := range []int{3, 1, 0} {
		for p := range n {
			post, err := rlUserRel.Posts.Create(ctx, users[i], map[string]any{"title": "t", "published": p == 0})
			must(t, err)
			if i == 0 {
				for range 2 {
					_, err := rlPostRel.Comments.Create(ctx, post, map[string]any{"body": "c"})
					must(t, err)
				}
			}
		}
	}
	_, err := rlUserRel.Profile.Create(ctx, users[0], map[string]any{"bio": "b"})
	must(t, err)
}

func pluckNames[T any](models []T, name func(T) string) []string {
	out := make([]string, len(models))
	for i := range models {
		out[i] = name(models[i])
	}
	return out
}

func userNames(us []*rlUser) []string {
	return pluckNames(us, func(u *rlUser) string { return u.Name })
}

func TestHasRuns(t *testing.T) {
	ctx, _, log := rlSetup(t)
	agSeed(ctx, t)
	log.reset()
	cases := []struct {
		name string
		q    *Q[*rlUser]
		want []string
	}{
		{"has", Query[*rlUser](ctx).Has("posts"), []string{"u1", "u2"}},
		{"doesntHave", Query[*rlUser](ctx).DoesntHave("posts"), []string{"u3"}},
		{"count", Query[*rlUser](ctx).HasCount("posts", ">=", 2), []string{"u1"}},
		{"count less", Query[*rlUser](ctx).HasCount("posts", "<", 2), []string{"u2", "u3"}},
		{"whereHas", Query[*rlUser](ctx).WhereHas("posts", func(q *Q[*rlPost]) { q.Where("published", true) }), []string{"u1", "u2"}},
		{"whereRelation", Query[*rlUser](ctx).WhereRelation("posts", "published", false), []string{"u1"}},
		{"nested", Query[*rlUser](ctx).Has("posts.comments"), []string{"u1"}},
		{"nested none", Query[*rlUser](ctx).DoesntHave("posts.comments"), []string{"u2", "u3"}},
		{"nested count", Query[*rlUser](ctx).HasCount("posts.comments", ">=", 2), []string{"u1"}},
		{"or", Query[*rlUser](ctx).Where("name", "u3").OrHas("profile"), []string{"u1", "u3"}},
		{"belongsTo", Query[*rlUser](ctx).WhereDoesntHave("profile"), []string{"u2", "u3"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			log.reset()
			got, err := c.q.OrderBy("id").Get(ctx)
			must(t, err)
			if !slices.Equal(userNames(got), c.want) {
				t.Fatalf("got %v, want %v", userNames(got), c.want)
			}
			if log.count() != 1 {
				t.Fatalf("%d queries", log.count())
			}
		})
	}
	posts, err := Query[*rlPost](ctx).WhereHas("author", func(q *Q[*rlUser]) { q.Where("name", "u2") }).Get(ctx)
	must(t, err)
	if len(posts) != 1 {
		t.Fatalf("posts of u2: %d", len(posts))
	}
	u2 := rlUser{IDModel: IDModel{ID: posts[0].UserID}}
	n, err := Query[*rlPost](ctx).WhereBelongsTo(&u2, "author").Count(ctx)
	must(t, err)
	if n != 1 {
		t.Fatalf("WhereBelongsTo: %d", n)
	}
}

func TestWithCountRuns(t *testing.T) {
	ctx, _, log := rlSetup(t)
	agSeed(ctx, t)
	log.reset()
	users, err := Query[*agUser](ctx).
		WithCount("posts", Alias(agUserPosts.Constrain(func(q *Q[*rlPost]) { q.Where("published", true) }), "published_count")).
		WithSum("posts", "id").WithAvg("posts", "id").WithMax("posts", "title").
		WithExists("profile").OrderBy("id").Get(ctx)
	must(t, err)
	if log.count() != 1 {
		t.Fatalf("%d queries", log.count())
	}
	counts := pluckNames(users, func(u *agUser) string { return itoa64(u.PostsCount) })
	if !slices.Equal(counts, []string{"3", "1", "0"}) {
		t.Fatalf("posts_count %v", counts)
	}
	u1, u3 := users[0], users[2]
	if n, ok := AggregateInt(u1, "posts_count"); !ok || n != 3 {
		t.Fatalf("posts_count field: %d %v", n, ok)
	}
	if n, ok := AggregateInt(u1, "published_count"); !ok || n != 1 {
		t.Fatalf("published_count: %d %v", n, ok)
	}
	if n, ok := AggregateInt(u1, "posts_sum_id"); !ok || n != 1+2+3 {
		t.Fatalf("posts_sum_id: %d %v", n, ok)
	}
	if f, ok := AggregateFloat(u1, "posts_avg_id"); !ok || f != 2 {
		t.Fatalf("posts_avg_id: %v %v", f, ok)
	}
	if v, ok := Aggregate(u1, "posts_max_title"); !ok || v != "t" {
		t.Fatalf("posts_max_title: %#v %v", v, ok)
	}
	if b, ok := AggregateBool(u1, "profile_exists"); !ok || !b {
		t.Fatalf("profile_exists u1: %v %v", b, ok)
	}
	if b, ok := AggregateBool(u3, "profile_exists"); !ok || b {
		t.Fatalf("profile_exists u3: %v %v", b, ok)
	}
	if _, ok := AggregateInt(u3, "posts_sum_id"); ok {
		t.Fatal("sum of no posts is NULL")
	}
	if _, ok := Aggregate(u1, "nope"); ok {
		t.Fatal("unknown aggregate")
	}
	if _, ok := AggregateInt(u1, "posts_max_title"); ok {
		t.Fatal("text as int")
	}
	if _, ok := AggregateFloat(u1, "nope"); ok {
		t.Fatal("unknown float")
	}
	if _, ok := AggregateBool(u1, "nope"); ok {
		t.Fatal("unknown bool")
	}
	if n, ok := AggregateInt(u1, "posts_avg_id"); !ok || n != 2 {
		t.Fatalf("avg as int: %d %v", n, ok)
	}
	if _, ok := Aggregate[*agUser](nil, "posts_count"); ok {
		t.Fatal("nil model")
	}
	if _, ok := Aggregate(&unregistered{}, "x"); ok {
		t.Fatal("unregistered model")
	}
	// Aggregates are not attributes: the model is clean.
	if IsDirty(u1) {
		t.Fatalf("dirty: %v", Dirty(u1))
	}

	// The cursor keeps them too; a plain query keeps none.
	for u, err := range Query[*agUser](ctx).WithCount("profile").OrderBy("id").Cursor(ctx) {
		must(t, err)
		if _, ok := AggregateInt(u, "profile_count"); !ok {
			t.Fatal("cursor aggregate")
		}
		break
	}
	plain, _, err := Query[*agUser](ctx).First(ctx)
	must(t, err)
	if plain.StrataState().extra != nil {
		t.Fatal("plain query keeps aggregates")
	}
	// A count of related models through Find and First.
	one, _, err := Query[*agUser](ctx).WithCount("posts").Find(ctx, 2)
	must(t, err)
	if one.PostsCount != 1 {
		t.Fatalf("find: %d", one.PostsCount)
	}
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

func TestLoadAggregates(t *testing.T) {
	ctx, _, log := rlSetup(t)
	agSeed(ctx, t)
	users, err := Query[*agUser](ctx).OrderBy("id").Get(ctx)
	must(t, err)
	log.reset()
	must(t, LoadCountMany(ctx, users, "posts", map[string]any{"posts as published_posts": func(q *Q[*rlPost]) { q.Where("published", true) }}))
	if log.count() != 1 {
		t.Fatalf("%d queries: %q", log.count(), log.sql)
	}
	if users[0].PostsCount != 3 || users[1].PostsCount != 1 || users[2].PostsCount != 0 {
		t.Fatalf("counts %d %d %d", users[0].PostsCount, users[1].PostsCount, users[2].PostsCount)
	}
	if n, _ := AggregateInt(users[0], "published_posts"); n != 1 {
		t.Fatalf("published %d", n)
	}
	// The loaded field is part of the original: the model stays clean.
	if IsDirty(users[0]) {
		t.Fatalf("dirty %v", Dirty(users[0]))
	}

	u := users[0]
	log.reset()
	must(t, LoadSum(ctx, u, "posts", "id"))
	must(t, LoadMax(ctx, u, "posts", "id"))
	must(t, LoadMin(ctx, u, "posts", "id"))
	must(t, LoadAvg(ctx, u, "posts", "id"))
	must(t, LoadExists(ctx, u, "profile"))
	must(t, LoadCount(ctx, u, "profile"))
	must(t, LoadAggregate(ctx, u, "posts", "id", "COUNT"))
	if log.count() != 7 {
		t.Fatalf("%d queries", log.count())
	}
	for name, want := range map[string]int64{
		"posts_sum_id": 6, "posts_max_id": 3, "posts_min_id": 1, "posts_avg_id": 2, "profile_count": 1, "posts_count_id": 3, "profile_exists": 1,
	} {
		if n, ok := AggregateInt(u, name); !ok || n != want {
			t.Errorf("%s = %d %v, want %d", name, n, ok, want)
		}
	}
	must(t, LoadSumMany(ctx, users, "posts", "id"))
	must(t, LoadMaxMany(ctx, users, "posts", "id"))
	must(t, LoadMinMany(ctx, users, "posts", "id"))
	must(t, LoadAvgMany(ctx, users, "posts", "id"))
	must(t, LoadExistsMany(ctx, users, "profile"))
	must(t, LoadAggregateMany(ctx, users, "posts", "id", "max"))
	if n, _ := AggregateInt(users[1], "posts_max_id"); n != 4 {
		t.Fatalf("u2 max %d", n)
	}
	if b, ok := AggregateBool(users[2], "profile_exists"); !ok || b {
		t.Fatal("u3 profile_exists")
	}

	// Global scopes of the parent do not hide models.
	AddGlobalScope("none", func(q *Q[*agUser]) { q.Where("name", "nobody") })
	defer FlushGlobalScopes[*agUser]()
	v := users[1]
	v.PostsCount = 0
	must(t, LoadCount(ctx, v, "posts"))
	if v.PostsCount != 1 {
		t.Fatalf("scoped parent: %d", v.PostsCount)
	}

	// Nothing to load; errors.
	log.reset()
	must(t, LoadCountMany[*agUser](ctx, nil, "posts"))
	must(t, LoadCount(ctx, v))
	if log.count() != 0 {
		t.Fatalf("%d queries", log.count())
	}
	if err := LoadCount(ctx, v, "nope"); err == nil {
		t.Fatal("unknown relation")
	}
	if err := LoadCount(ctx, &unregistered{}, "x"); err == nil {
		t.Fatal("unregistered")
	}
	if err := LoadCount(ctx, &roCode{Code: "x"}, "x"); err == nil {
		t.Fatal("unknown relation on string key")
	}
	// A model whose row is gone keeps its values.
	gone := agUser{IDModel: IDModel{ID: 99}, PostsCount: 5}
	must(t, LoadCountMany(ctx, []*agUser{&gone, {}}, "posts"))
	if gone.PostsCount != 5 {
		t.Fatal("missing row changed")
	}
}

func TestMorphAggregates(t *testing.T) {
	ctx, _, log := mpSetup(t)
	w := mpSeed(ctx, t)
	log.reset()

	// Has on a morphTo relation: comments whose commentable exists.
	got, err := Query[*mpComment](ctx).HasMorph("commentable", []string{"post"}).OrderBy("id").Get(ctx)
	must(t, err)
	if len(got) != 3 || log.count() != 1 {
		t.Fatalf("%d comments, %d queries", len(got), log.count())
	}
	if _, err := Query[*mpComment](ctx).WhereHasMorph(mpCommentable, []string{"post", "video"}, func(any) {}).Get(ctx); err == nil {
		t.Fatal("bad constraint type")
	}
	got, err = Query[*mpComment](ctx).WhereMorphRelation("commentable", []string{"post", "video"}, "title", "v1").Get(ctx)
	must(t, err)
	if len(got) != 2 || got[0].CommentableType != "video" {
		t.Fatalf("v1 comments %+v", got)
	}
	// The orphan's type is "", not NULL: no type matches it.
	got, err = Query[*mpComment](ctx).HasMorph("commentable", []string{"*"}).Get(ctx)
	must(t, err)
	if len(got) != 6 {
		t.Fatalf("with a commentable %+v", got)
	}
	got, err = Query[*mpComment](ctx).DoesntHaveMorph("commentable", []string{"*"}).Get(ctx)
	must(t, err)
	if len(got) != 0 {
		t.Fatalf("without %+v", got)
	}
	got, err = Query[*mpComment](ctx).WhereMorphedTo("commentable", []any{&w.post2, &w.video2}).OrderBy("id").Get(ctx)
	must(t, err)
	if len(got) != 2 || got[0].Body != "p2-a" || got[1].Body != "v2-a" {
		t.Fatalf("morphed to %+v", got)
	}
	got, err = Query[*mpComment](ctx).WhereNotMorphedTo("commentable", "post").OrderBy("id").Get(ctx)
	must(t, err)
	// SQLite's "is not" keeps the orphan (null type).
	if len(got) != 4 {
		t.Fatalf("not morphed to post %+v", got)
	}

	// Counts of each type's relations, eagerly and afterwards.
	log.reset()
	comments, err := Query[*mpComment](ctx).With(RelMorph(mpCommentable, MorphTypes{Count: map[string][]any{"post": {"comments"}, "video": {"comments", "tags"}}})).OrderBy("id").Get(ctx)
	must(t, err)
	if log.count() != 3 {
		t.Fatalf("%d queries: %q", log.count(), log.sql)
	}
	p, _ := As[*mpPost](comments[0].Commentable)
	v, _ := As[*mpVideo](comments[1].Commentable)
	if n, _ := AggregateInt(p, "comments_count"); n != 2 {
		t.Fatalf("post comments %d", n)
	}
	if n, _ := AggregateInt(v, "comments_count"); n != 2 {
		t.Fatalf("video comments %d", n)
	}
	if n, ok := AggregateInt(v, "tags_count"); !ok || n != 0 {
		t.Fatalf("video tags %d %v", n, ok)
	}

	comments, err = Query[*mpComment](ctx).With("commentable").OrderBy("id").Get(ctx)
	must(t, err)
	log.reset()
	must(t, LoadMorphCountMany(ctx, comments, "commentable", map[string][]any{"post": {"comments"}, "video": {"tags"}, "mp_user": {"x"}}))
	if log.count() != 2 {
		t.Fatalf("%d queries: %q", log.count(), log.sql)
	}
	p, _ = As[*mpPost](comments[0].Commentable)
	if n, _ := AggregateInt(p, "comments_count"); n != 2 {
		t.Fatalf("loaded post comments %d", n)
	}
	c := comments[0]
	must(t, LoadMorphCount(ctx, c, mpCommentable, map[string][]any{"post": {"image"}}))
	if n, _ := AggregateInt(p, "image_count"); n != 1 {
		t.Fatalf("image_count %d", n)
	}
	if err := LoadMorphCount(ctx, c, "nope", nil); err == nil {
		t.Fatal("unknown relation")
	}
	if err := LoadMorphCount(ctx, &w.post1, "author", nil); err == nil {
		t.Fatal("not morphTo")
	}
	if err := LoadMorphCount(ctx, &unregistered{}, "x", nil); err == nil {
		t.Fatal("unregistered")
	}
	if err := LoadMorphCount(ctx, c, "commentable", map[string][]any{"post": {"nope"}}); err == nil {
		t.Fatal("unknown counted relation")
	}
	saved := morphByAlias
	morphMu.Lock()
	morphByAlias = map[string]morphModel{}
	morphMu.Unlock()
	err = LoadMorphCount(ctx, c, "commentable", map[string][]any{"post": {"comments"}})
	morphMu.Lock()
	morphByAlias = saved
	morphMu.Unlock()
	if err == nil {
		t.Fatal("unknown type")
	}
	if err := (&morphOf[*mpPost]{}).loadAggregate(ctx, []any{nil, &mpVideo{}}, []any{"comments"}, "*", "count"); err != nil {
		t.Fatal(err)
	}

	// WithCount on morph relations.
	posts, err := Query[*mpPost](ctx).WithCount("comments", "tags", "image").OrderBy("id").Get(ctx)
	must(t, err)
	if n, _ := AggregateInt(posts[0], "comments_count"); n != 2 {
		t.Fatalf("post 1 comments %d", n)
	}
	if n, _ := AggregateInt(posts[1], "image_count"); n != 0 {
		t.Fatalf("post 2 image %d", n)
	}
}

func TestPivotAndThroughAggregates(t *testing.T) {
	ctx, _, _ := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	conn, err := (&Meta[*pvUser]{}).conn(ctx)
	must(t, err)
	// taylor: admin, editor; abigail: editor.
	must(t, conn.Statement(ctx, "insert into pv_role_pv_user (pv_user_id, pv_role_id) values (1, 1), (1, 2), (2, 2)"))
	got, err := Query[*pvUser](ctx).WithCount("roles").WhereAttachedTo([]*pvRole{roles[1], roles[2]}, "roles").OrderBy("id").Get(ctx)
	must(t, err)
	if len(got) != 2 || got[0].Name != users[0].Name {
		t.Fatalf("attached to editor or viewer %+v", got)
	}
	if n, _ := AggregateInt(got[0], "roles_count"); n != 2 {
		t.Fatalf("roles_count %d", n)
	}
	n, err := Query[*pvUser](ctx).WhereHas("roles", func(q *Q[*pvRole]) { q.Where("name", "admin") }).Count(ctx)
	must(t, err)
	if n != 1 {
		t.Fatalf("admins %d", n)
	}

	tctx, log := thSetup(t)
	countries, err := Query[*thCountry](tctx).WithCount("posts").WithExists("firstPost").OrderBy("id").Get(tctx)
	must(t, err)
	if log.count() != 1 {
		t.Fatalf("%d queries", log.count())
	}
	want := []int64{3, 1, 0} // user 4 of country 1 is trashed
	for i, c := range countries {
		if n, _ := AggregateInt(c, "posts_count"); n != want[i] {
			t.Errorf("country %d posts_count %d, want %d", c.ID, n, want[i])
		}
	}
	has, err := Query[*thCountry](tctx).Has("posts").Count(tctx)
	must(t, err)
	if has != 2 {
		t.Fatalf("countries with posts %d", has)
	}
	usersWithLogin, err := Query[*thUser](tctx).WithMax("latestLogin", "id").Has("latestLogin").OrderBy("id").Get(tctx)
	must(t, err)
	if len(usersWithLogin) != 2 {
		t.Fatalf("users with a login %d", len(usersWithLogin))
	}
	if n, _ := AggregateInt(usersWithLogin[0], "latest_login_max_id"); n != 3 {
		t.Fatalf("latest login %d", n)
	}
}

// Self relations on real rows: the alias keeps both sides apart.
func TestSelfRelationRuns(t *testing.T) {
	conn := setup(t)
	ctx := Unguarded(context.Background())
	must(t, conn.Statement(ctx, "create table self_related_stubs (id integer primary key autoincrement, parent_id integer null, name text not null)"))
	must(t, conn.Statement(ctx, "create table self_pivot (child_id integer not null, parent_id integer not null)"))
	must(t, conn.Statement(ctx, "create table eloquent_builder_test_model_far_related_stubs (id integer primary key autoincrement, eloquent_builder_test_model_close_related_stub_id integer not null default 0, foreign_key integer not null default 0)"))
	one := int64(1)
	for _, m := range []*ebSelf{{Name: "root"}, {Name: "a", ParentID: &one}, {Name: "b", ParentID: &one}} {
		must(t, Create(ctx, m))
	}
	two := int64(2)
	leaf := ebSelf{Name: "leaf", ParentID: &two}
	must(t, Create(ctx, &leaf))
	must(t, conn.Statement(ctx, "insert into self_pivot (child_id, parent_id) values (2, 1), (3, 1), (4, 1)"))

	roots, err := Query[*ebSelf](ctx).WithCount("childFoos", "childBars", "parentBars").DoesntHave("parentFoo").Get(ctx)
	must(t, err)
	if len(roots) != 1 || roots[0].Name != "root" {
		t.Fatalf("roots %+v", roots)
	}
	if n, _ := AggregateInt(roots[0], "child_foos_count"); n != 2 {
		t.Fatalf("children %d", n)
	}
	if n, _ := AggregateInt(roots[0], "child_bars_count"); n != 3 {
		t.Fatalf("child bars %d", n)
	}
	grand, err := Query[*ebSelf](ctx).Has("childFoos.childFoos").Get(ctx)
	must(t, err)
	if len(grand) != 1 || grand[0].Name != "root" {
		t.Fatalf("grandparents %+v", grand)
	}
	withParent, err := Query[*ebSelf](ctx).WhereHas("parentFoo", func(q *Q[*ebSelf]) { q.Where(q.QualifyColumn("name"), "a") }).Get(ctx)
	must(t, err)
	if len(withParent) != 1 || withParent[0].Name != "leaf" {
		t.Fatalf("children of a %+v", withParent)
	}
	leaves, err := Query[*ebSelf](ctx).Has("parentBars").OrderBy("id").Get(ctx)
	must(t, err)
	if len(leaves) != 3 {
		t.Fatalf("with parent bars %+v", leaves)
	}
}
