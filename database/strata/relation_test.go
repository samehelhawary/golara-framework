package strata

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// Source: HasRelationships::belongsTo/hasOne/hasMany/belongsToMany key
// defaults (DatabaseEloquentModelTest relationship defaults).
func TestRelationDefaults(t *testing.T) {
	must(t, rlUserRel.Posts.Resolve())
	if r := rlUserRel.Posts; r.ForeignKey != "user_id" || r.LocalKey != "id" || r.index != 0 {
		t.Errorf("posts: fk %q local %q index %d", r.ForeignKey, r.LocalKey, r.index)
	}
	must(t, rlCommentRel.Post.Resolve())
	if r := rlCommentRel.Post; r.ForeignKey != "post_id" || r.OwnerKey != "id" {
		t.Errorf("post: fk %q owner %q", r.ForeignKey, r.OwnerKey)
	}
	must(t, rlUserRel.Mine.Resolve())
	if rlUserRel.Mine.index != -1 {
		t.Errorf("unlisted relation index = %d", rlUserRel.Mine.index)
	}
	btm := &Relation[*rlProfile, *rlPost]{Name: "posts", Kind: BelongsToMany, Many: func(*rlProfile) *[]*rlPost { return nil }}
	must(t, btm.Resolve())
	if btm.Table != "post_profile" || btm.ForeignPivotKey != "profile_id" || btm.RelatedPivotKey != "post_id" ||
		btm.ParentKey != "id" || btm.RelatedKey != "id" || btm.PivotAccessor != "pivot" {
		t.Errorf("belongsToMany defaults: %+v", btm)
	}
	if k := BelongsToMany.String() + HasOne.String() + RelKind(99).String(); k != "belongsToManyhasOneunknown" {
		t.Errorf("kinds = %s", k)
	}
	for name, r := range map[string]interface{ Resolve() error }{
		"no One":         &Relation[*rlPost, *rlUser]{Name: "x", Kind: BelongsTo},
		"no Many":        &Relation[*rlUser, *rlPost]{Name: "x", Kind: HasMany},
		"bad column":     &Relation[*rlPost, *rlUser]{Name: "x", Kind: BelongsTo, One: func(m *rlPost) **rlUser { return &m.Author }},
		"bad owner":      &Relation[*rlPost, *rlUser]{Name: "x", Kind: BelongsTo, ForeignKey: "user_id", OwnerKey: "nope", One: func(m *rlPost) **rlUser { return &m.Author }},
		"unknown kind":   &Relation[*rlPost, *rlUser]{Name: "x", Kind: 42},
		"unregistered":   &Relation[*unregistered, *rlUser]{Name: "x", Kind: HasMany},
		"unregistered R": &Relation[*rlUser, *unregistered]{Name: "x", Kind: HasMany},
	} {
		if err := r.Resolve(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if got := snakeName("ProfilePhoto") + "," + snakeName("UserID") + "," + snakeName("HTTPLog"); got != "profile_photo,user_id,http_log" {
		t.Errorf("snakeName = %s", got)
	}
}

// Source: EloquentEagerLoadingTest / Builder::eagerLoadRelations: one
// query per relation and level, whatever the number of parents.
func TestEagerLoadNested(t *testing.T) {
	ctx, _, log := rlSetup(t)
	rlSeed(ctx, t, 3, 5, 2)
	for name, with := range map[string][]any{
		"string": {"posts.comments"},
		"typed":  {rlUserRel.Posts.With(rlPostRel.Comments)},
		"mixed":  {rlUserRel.Posts, "posts.comments"},
		"slice":  {[]string{"posts", "posts.comments"}},
	} {
		t.Run(name, func(t *testing.T) {
			log.reset()
			users, err := Query[*rlUser](ctx).With(with...).OrderBy("id").Get(ctx)
			must(t, err)
			if log.count() != 3 {
				t.Fatalf("%d queries, want 3: %q", log.count(), log.sql)
			}
			if log.sql[1] != `select * from "rl_posts" where "rl_posts"."user_id" in (?, ?, ?)` ||
				!strings.HasPrefix(log.sql[2], `select * from "rl_comments" where "rl_comments"."post_id" in (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`) {
				t.Errorf("eager SQL = %q", log.sql[1:])
			}
			for i, u := range users {
				if len(u.Posts) != 5 || !RelLoaded(rlUserRel.Posts, users[i]) || !RelationLoaded(users[i], "posts") {
					t.Fatalf("user %s posts = %d", u.Name, len(u.Posts))
				}
				for j, p := range u.Posts {
					if p.UserID != u.ID || len(p.Comments) != 2 || !RelLoaded(rlPostRel.Comments, u.Posts[j]) {
						t.Fatalf("post %s comments %d", p.Title, len(p.Comments))
					}
					if !strings.HasPrefix(p.Comments[0].Body, p.Title+"-") {
						t.Errorf("comment %s under %s", p.Comments[0].Body, p.Title)
					}
				}
				if RelationLoaded(users[i], "profile") {
					t.Error("profile loaded")
				}
			}
		})
	}
}

func TestEagerLoadBelongsTo(t *testing.T) {
	ctx, _, log := rlSetup(t)
	rlSeed(ctx, t, 2, 3, 0)
	orphan := rlPost{Title: "orphan"}
	must(t, Create(ctx, &orphan))
	log.reset()
	posts, err := Query[*rlPost](ctx).With("author").OrderBy("id").Get(ctx)
	must(t, err)
	if log.count() != 2 || log.sql[1] != `select * from "rl_users" where "rl_users"."id" in (?, ?)` {
		t.Fatalf("queries %q", log.sql)
	}
	if posts[0].Author == nil || posts[0].Author.Name != "u1" || posts[3].Author.Name != "u2" || posts[6].Author != nil {
		t.Fatalf("authors: %+v %+v %+v", posts[0].Author, posts[3].Author, posts[6].Author)
	}
	// The posts of one author share the loaded author.
	if posts[0].Author != posts[1].Author {
		t.Error("authors are not shared")
	}
	// No key, no query (the source's eagerKeysWereEmpty).
	log.reset()
	only, err := Query[*rlPost](ctx).Where("title", "orphan").With("author").Get(ctx)
	must(t, err)
	if log.count() != 1 || only[0].Author != nil || !RelLoaded(rlPostRel.Author, only[0]) {
		t.Errorf("orphan: %d queries, author %v", log.count(), only[0].Author)
	}
}

func TestEagerLoadHasOneAndDefault(t *testing.T) {
	ctx, _, _ := rlSetup(t)
	users := rlSeed(ctx, t, 3, 0, 0)
	uid := users[1].ID
	must(t, Create(ctx, &rlProfile{UserID: &uid, Bio: "second"}))
	got, err := Query[*rlUser](ctx).With("profile", "avatar").OrderBy("id").Get(ctx)
	must(t, err)
	if got[0].Profile != nil || got[1].Profile == nil || got[1].Profile.Bio != "second" {
		t.Fatalf("profiles: %v %v", got[0].Profile, got[1].Profile)
	}
	// withDefault: a new model with the foreign key set.
	if got[0].Avatar == nil || got[0].Avatar.UserID == nil || *got[0].Avatar.UserID != got[0].ID || Exists(got[0].Avatar) {
		t.Fatalf("default avatar %+v", got[0].Avatar)
	}
	if got[1].Avatar.Bio != "second" {
		t.Errorf("avatar = %+v", got[1].Avatar)
	}
	// withDefault without any key: no query, still defaults.
	var nobody rlUser
	must(t, Load(ctx, &nobody, "avatar"))
	if nobody.Avatar == nil {
		t.Error("no default avatar for a new user")
	}
}

func TestEagerLoadConstraints(t *testing.T) {
	ctx, _, log := rlSetup(t)
	rlSeed(ctx, t, 2, 3, 1)
	published := func(q *Q[*rlPost]) { q.Where("title", "like", "%-p2") }

	users, err := Query[*rlUser](ctx).With(rlUserRel.Posts.Constrain(published)).OrderBy("id").Get(ctx)
	must(t, err)
	if len(users[0].Posts) != 1 || users[0].Posts[0].Title != "u1-p2" {
		t.Errorf("constrained = %+v", users[0].Posts)
	}

	users, err = Query[*rlUser](ctx).With(map[string]any{"posts": published, "posts.comments": func(q *Q[*rlComment]) { q.Where("body", "nope") }}).Get(ctx)
	must(t, err)
	if len(users[1].Posts) != 1 || len(users[1].Posts[0].Comments) != 0 || !RelLoaded(rlPostRel.Comments, users[1].Posts[0]) {
		t.Errorf("map constraints = %+v", users[1].Posts)
	}

	log.reset()
	users, err = Query[*rlUser](ctx).With("posts:id,user_id,title").Get(ctx)
	must(t, err)
	if log.sql[1] != `select "id", "user_id", "title" from "rl_posts" where "rl_posts"."user_id" in (?, ?)` || len(users[0].Posts) != 3 {
		t.Errorf("columns SQL %q", log.sql[1])
	}
	log.reset()
	_, err = Query[*rlUser](ctx).With("posts.comments:id,post_id").Get(ctx)
	must(t, err)
	if !strings.HasPrefix(log.sql[2], `select "id", "post_id" from "rl_comments"`) {
		t.Errorf("nested columns SQL %q", log.sql[2])
	}
	log.reset()
	_, err = Query[*rlUser](ctx).With(rlUserRel.Posts.With().Select("id", "user_id").Constrain(published).With("comments")).Get(ctx)
	must(t, err)
	if log.count() != 3 || !strings.HasPrefix(log.sql[1], `select "id", "user_id" from "rl_posts"`) {
		t.Errorf("typed select %q", log.sql)
	}

	// A later explicit entry replaces the constraint; an implied one
	// (from a nested path) keeps it.
	q := Query[*rlUser](ctx).With(rlUserRel.Posts.Constrain(published)).With("posts.comments")
	if q.eager[0].constrain == nil || len(q.eager) != 1 {
		t.Error("implied entry replaced the constraint")
	}
	q.With("posts")
	if q.eager[0].constrain != nil {
		t.Error("explicit entry kept the constraint")
	}

	// Without and WithOnly.
	q = Query[*rlUser](ctx).With("posts.comments", "profile").Without("profile", "posts.comments", "missing")
	if got := q.EagerLoads(); !slices.Equal(got, []string{"posts"}) {
		t.Errorf("without = %v", got)
	}
	log.reset()
	users, err = q.Get(ctx)
	must(t, err)
	if log.count() != 2 || RelationLoaded(users[0].Posts[0], "comments") {
		t.Errorf("without nested: %q", log.sql)
	}
	if got := Query[*rlUser](ctx).With("posts").WithOnly("profile").EagerLoads(); !slices.Equal(got, []string{"profile"}) {
		t.Errorf("withOnly = %v", got)
	}
}

func TestEagerLoadErrors(t *testing.T) {
	ctx, _, _ := rlSetup(t)
	rlSeed(ctx, t, 1, 1, 0)
	var nf *RelationNotFoundError
	_, err := Query[*rlUser](ctx).With("nope").Get(ctx)
	if !errors.As(err, &nf) || err.Error() != "Call to undefined relationship [nope] on model [User]." {
		t.Errorf("unknown = %v", err)
	}
	if _, err := Query[*rlUser](ctx).With("posts.nope").Get(ctx); !errors.As(err, &nf) || nf.Model != "Post" {
		t.Errorf("nested unknown = %v", err)
	}
	if _, err := Query[*rlUser](ctx).With(rlUserRel.Mine).Get(ctx); !errors.As(err, &nf) {
		t.Errorf("unlisted = %v", err)
	}
	if _, err := Query[*rlUser](ctx).With(42).Get(ctx); err == nil || !strings.Contains(err.Error(), "cannot eager load int") {
		t.Errorf("bad item = %v", err)
	}
	if _, err := Query[*rlUser](ctx).With(map[string]any{"posts": func(*Q[*rlUser]) {}}).Get(ctx); err == nil || !strings.Contains(err.Error(), "not a func(*strata.Q[*Post])") {
		t.Errorf("bad constraint = %v", err)
	}
	if _, err := Query[*rlUser](ctx).With([]string{"posts", "nope"}).Get(ctx); err == nil {
		t.Error("slice with unknown")
	}
	if _, err := Query[*rlUser](ctx).With(map[string]any{"nope": nil}).Get(ctx); err == nil {
		t.Error("map with unknown")
	}
	// nil items are ignored; With on a failed query keeps its error.
	if got := Query[*rlUser](ctx).With(nil).EagerLoads(); len(got) != 0 {
		t.Errorf("nil item = %v", got)
	}
	if q := Query[*unregistered](ctx).With("x"); q.Err() == nil {
		t.Error("unregistered query lost its error")
	}
}

// Source: eager loads run for first, find and the paginators; cursor does
// not eager load.
func TestEagerLoadRunsForEveryFinder(t *testing.T) {
	ctx, _, log := rlSetup(t)
	users := rlSeed(ctx, t, 3, 2, 0)
	u, err := Query[*rlUser](ctx).With("posts").FindOrFail(ctx, users[1].ID)
	must(t, err)
	if len(u.Posts) != 2 || u.Posts[0].UserID != users[1].ID {
		t.Errorf("find = %+v", u.Posts)
	}
	first, _, err := Query[*rlUser](ctx).With("posts").First(ctx)
	must(t, err)
	if len(first.Posts) != 2 {
		t.Errorf("first = %+v", first.Posts)
	}
	page, err := Query[*rlUser](ctx).With("posts").Paginate(ctx, 2, 1)
	must(t, err)
	if items := page.Items(); len(items) != 2 || len(items[1].Posts) != 2 {
		t.Errorf("paginate = %+v", items)
	}
	var chunks int
	_, err = Query[*rlUser](ctx).With("posts").Chunk(ctx, 2, func(us []*rlUser, _ int) error {
		chunks++
		if len(us[0].Posts) != 2 {
			t.Errorf("chunk posts = %d", len(us[0].Posts))
		}
		return nil
	})
	must(t, err)
	log.reset()
	for u, err := range Query[*rlUser](ctx).With("posts").Cursor(ctx) {
		must(t, err)
		if u.Posts != nil {
			t.Error("cursor eager loaded")
		}
	}
	if log.count() != 1 || chunks != 2 {
		t.Errorf("cursor ran %d queries, %d chunks", log.count(), chunks)
	}
}

// The posts of each user are sub-slices of one backing array; appending
// to one cannot overwrite another's, and an unordered result is grouped.
func TestEagerLoadGroupsUnorderedResults(t *testing.T) {
	ctx, _, _ := rlSetup(t)
	rlSeed(ctx, t, 3, 3, 0)
	users, err := Query[*rlUser](ctx).With(rlUserRel.Posts.Constrain(func(q *Q[*rlPost]) { q.OrderByDesc("title") })).OrderBy("id").Get(ctx)
	must(t, err)
	for _, u := range users {
		if len(u.Posts) != 3 || u.Posts[0].Title != u.Name+"-p3" || u.Posts[2].Title != u.Name+"-p1" {
			t.Fatalf("%s posts %v", u.Name, u.Posts)
		}
	}
	users[0].Posts = append(users[0].Posts, &rlPost{Title: "extra"})
	if users[1].Posts[0].Title != "u2-p3" {
		t.Error("append overwrote the next user's posts")
	}
	// Results with a NULL foreign key are not grouped.
	must(t, Create(ctx, &rlPost{Title: "nobody"}))
	posts, err := Query[*rlPost](ctx).OrderBy("id").Get(ctx)
	must(t, err)
	relAssignMany(rlUserRel.Posts, []*rlUser{users[0]}, posts)
	if len(users[0].Posts) != 3 {
		t.Errorf("grouped %d", len(users[0].Posts))
	}
}

func TestLoadAndLoadMissing(t *testing.T) {
	ctx, _, log := rlSetup(t)
	seeded := rlSeed(ctx, t, 2, 2, 2)
	u, err := FindOrFail[*rlUser](ctx, seeded[0].ID)
	must(t, err)
	must(t, Load(ctx, u, "posts"))
	if len(u.Posts) != 2 || RelationLoaded(u.Posts[0], "comments") {
		t.Fatalf("load = %+v", u.Posts)
	}
	// LoadMissing loads only the nested relation of the loaded posts.
	log.reset()
	must(t, LoadMissing(ctx, u, "posts.comments", "profile"))
	if log.count() != 2 || !strings.Contains(log.sql[0], `"rl_comments"`) || !strings.Contains(log.sql[1], `"rl_profiles"`) {
		t.Errorf("load missing queries %q", log.sql)
	}
	if len(u.Posts[1].Comments) != 2 {
		t.Errorf("comments = %+v", u.Posts[1].Comments)
	}
	log.reset()
	must(t, LoadMissing(ctx, u, "posts.comments", "profile"))
	if log.count() != 0 {
		t.Errorf("nothing missing ran %q", log.sql)
	}

	all, err := All[*rlUser](ctx)
	must(t, err)
	log.reset()
	must(t, LoadMany(ctx, all, rlUserRel.Posts.With("comments.post")))
	if log.count() != 3 || all[1].Posts[0].Comments[0].Post == nil {
		t.Errorf("load many: %q", log.sql)
	}
	must(t, LoadMissingMany(ctx, all, "posts", "profile"))
	must(t, LoadMany[*rlUser](ctx, nil, "posts"))
	if err := Load(ctx, u, "nope"); err == nil {
		t.Error("unknown relation loaded")
	}
	if err := Load(ctx, &unregistered{}, "x"); err == nil {
		t.Error("unregistered loaded")
	}
	// A loaded one relation passes nested loads on (BelongsTo children).
	cs, err := Query[*rlComment](ctx).With("post").Get(ctx)
	must(t, err)
	log.reset()
	must(t, LoadMissingMany(ctx, cs, "post.author"))
	if log.count() != 1 || cs[0].Post.Author == nil {
		t.Errorf("nested through one relation: %q", log.sql)
	}
}

func TestSetUnsetRelation(t *testing.T) {
	ctx, _, _ := rlSetup(t)
	users := rlSeed(ctx, t, 1, 2, 0)
	u := users[0]
	must(t, RelSet(rlUserRel.Posts, u, &rlPost{Title: "a"}))
	if len(u.Posts) != 1 || !RelLoaded(rlUserRel.Posts, u) {
		t.Error("set many")
	}
	must(t, RelSet(rlUserRel.Posts, u))
	if u.Posts == nil || len(u.Posts) != 0 {
		t.Error("set many empty")
	}
	must(t, RelSet(rlUserRel.Profile, u, &rlProfile{Bio: "x"}))
	if u.Profile == nil || u.Profile.Bio != "x" {
		t.Error("set one")
	}
	must(t, RelSet(rlUserRel.Profile, u))
	if u.Profile != nil || !RelLoaded(rlUserRel.Profile, u) {
		t.Error("set one empty")
	}
	RelUnset(rlUserRel.Profile, u)
	if RelLoaded(rlUserRel.Profile, u) {
		t.Error("unset one")
	}
	must(t, UnsetRelation(u))
	if u.Posts != nil || RelationLoaded(u, "posts") || RelationLoaded(u, "nope") {
		t.Error("unset all")
	}
	must(t, RelSet(rlUserRel.Posts, u))
	must(t, UnsetRelation(u, "profile"))
	if !RelationLoaded(u, "posts") {
		t.Error("unset named cleared another")
	}
	if UnsetRelation(&unregistered{}) == nil || RelationLoaded(&unregistered{}, "x") {
		t.Error("unregistered")
	}
	bad := &Relation[*rlPost, *rlUser]{Name: "x", Kind: BelongsTo}
	if RelSet(bad, &rlPost{}) == nil || RelLoaded(bad, &rlPost{}) {
		t.Error("unresolvable relation")
	}
	RelUnset(bad, &rlPost{})
	// Relations past the 64th use the overflow map.
	var st modelState
	st.setRelationLoaded(70, true)
	st.setRelationLoaded(3, true)
	if !st.relationLoaded(70) || !st.relationLoaded(3) || st.relationLoaded(71) {
		t.Error("bits")
	}
	st.setRelationLoaded(70, false)
	st.setRelationLoaded(3, false)
	if st.relationLoaded(70) || st.relationLoaded(3) {
		t.Error("clear bits")
	}
}

// Source: Model::preventLazyLoading, LazyLoadingViolationException.
func TestPreventLazyLoading(t *testing.T) {
	ctx, _, _ := rlSetup(t)
	rlSeed(ctx, t, 2, 1, 0)
	PreventLazyLoading(true)
	t.Cleanup(func() { PreventLazyLoading(false); HandleLazyLoadingViolationUsing(nil) })
	if !PreventsLazyLoading() {
		t.Fatal("not on")
	}
	users, err := All[*rlUser](ctx)
	must(t, err)
	var lv *LazyLoadingViolationError
	err = Load(ctx, users[0], "posts")
	if !errors.As(err, &lv) || err.Error() != "Attempted to lazy load [posts] on model [User] but lazy loading is disabled." {
		t.Fatalf("violation = %v", err)
	}
	if err := LoadMissing(ctx, users[1], "posts"); !errors.As(err, &lv) {
		t.Errorf("load missing = %v", err)
	}
	// Loading the whole result is not lazy.
	must(t, LoadMany(ctx, users, "posts"))
	must(t, Load(ctx, users[0], "posts"))
	// One model on its own is not guarded.
	one, err := FindOrFail[*rlUser](ctx, users[0].ID)
	must(t, err)
	must(t, Load(ctx, one, "profile"))
	// Cursor models are guarded.
	for u, err := range Query[*rlUser](ctx).Cursor(ctx) {
		must(t, err)
		if err := Load(ctx, u, "profile"); !errors.As(err, &lv) {
			t.Errorf("cursor = %v", err)
		}
		break
	}
	// A handler decides; nil lets the load run.
	var seen []string
	HandleLazyLoadingViolationUsing(func(_ context.Context, e *LazyLoadingViolationError) error {
		seen = append(seen, e.Relation)
		return nil
	})
	fresh, err := All[*rlUser](ctx)
	must(t, err)
	must(t, Load(ctx, fresh[0], "posts"))
	if !slices.Equal(seen, []string{"posts"}) || len(fresh[0].Posts) != 1 {
		t.Errorf("handler saw %v", seen)
	}
	PreventLazyLoading(false)
	fresh, err = All[*rlUser](ctx)
	must(t, err)
	must(t, Load(ctx, fresh[0], "profile"))
}

// Source: $user->posts() queries.
func TestRelationQuery(t *testing.T) {
	ctx, _, log := rlSetup(t)
	users := rlSeed(ctx, t, 2, 3, 0)
	log.reset()
	posts, err := rlUserRel.Posts.Query(ctx, users[1]).Where("title", "!=", "u2-p1").Get(ctx)
	must(t, err)
	if len(posts) != 2 || log.sql[0] != `select * from "rl_posts" where "rl_posts"."user_id" = ? and "rl_posts"."user_id" is not null and "title" != ?` {
		t.Errorf("hasMany query %q -> %d", log.sql, len(posts))
	}
	all, err := rlUserRel.Posts.Get(ctx, users[0])
	must(t, err)
	if len(all) != 3 {
		t.Errorf("get = %d", len(all))
	}
	author, ok, err := rlPostRel.Author.First(ctx, posts[0])
	must(t, err)
	if !ok || author.ID != users[1].ID {
		t.Errorf("belongsTo first = %+v", author)
	}
	sql, err := rlPostRel.Author.Query(ctx, posts[0]).ToSQL()
	must(t, err)
	if sql != `select * from "rl_users" where "rl_users"."id" = ?` {
		t.Errorf("belongsTo SQL %s", sql)
	}
	bad := &Relation[*rlPost, *rlUser]{Name: "x", Kind: BelongsTo}
	if _, err := bad.Get(ctx, posts[0]); err == nil {
		t.Error("unresolvable relation queried")
	}
}

func TestRelationWrites(t *testing.T) {
	ctx, _, _ := rlSetup(t)
	users := rlSeed(ctx, t, 2, 0, 0)
	u := users[0]

	p := rlPost{Title: "saved"}
	must(t, rlUserRel.Posts.Save(ctx, u, &p))
	if p.UserID != u.ID || !Exists(&p) {
		t.Errorf("save = %+v", p)
	}
	many := []*rlPost{{Title: "m1"}, {Title: "m2"}}
	must(t, RelSaveMany(ctx, rlUserRel.Posts, u, many))
	if many[1].UserID != u.ID || many[1].ID == 0 {
		t.Errorf("save many = %+v", many)
	}
	made, err := RelMake(ctx, rlUserRel.Posts, u, map[string]any{"title": "made"})
	must(t, err)
	if made.UserID != u.ID || Exists(made) {
		t.Errorf("make = %+v", made)
	}
	created, err := RelCreateMany(ctx, rlUserRel.Posts, u, []map[string]any{{"title": "c1"}, {"title": "c2"}})
	must(t, err)
	if len(created) != 2 || created[0].UserID != u.ID {
		t.Errorf("create many = %+v", created)
	}
	// Create obeys the mass-assignment rules; ForceCreate does not.
	if _, err := rlUserRel.Posts.Create(ctx, u, map[string]any{"title": "x", "user_id": 99}); err != nil {
		t.Errorf("create discards guarded: %v", err)
	}
	forced, err := RelForceCreate(ctx, rlUserRel.Posts, u, map[string]any{"title": "forced", "created_at": time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)})
	must(t, err)
	if forced.CreatedAt.Year() != 2020 || forced.UserID != u.ID {
		t.Errorf("force create = %+v", forced)
	}
	if _, err := RelCreateMany(ctx, rlUserRel.Posts, u, []map[string]any{{"title": func() {}}}); err == nil {
		t.Error("create many with a bad value")
	}

	// FirstOrNew / FirstOrCreate / UpdateOrCreate / CreateOrFirst.
	got, err := RelFirstOrNew(ctx, rlUserRel.Posts, u, map[string]any{"title": "saved"}, nil)
	must(t, err)
	if got.ID != p.ID {
		t.Errorf("first or new found %+v", got)
	}
	got, err = RelFirstOrNew(ctx, rlUserRel.Posts, users[1], map[string]any{"title": "saved"}, map[string]any{"published": true})
	must(t, err)
	if Exists(got) || got.UserID != users[1].ID || !got.Published {
		t.Errorf("first or new made %+v", got)
	}
	got, err = RelFirstOrCreate(ctx, rlUserRel.Posts, users[1], map[string]any{"title": "foc"}, nil)
	must(t, err)
	if !WasRecentlyCreated(got) || got.UserID != users[1].ID {
		t.Errorf("first or create %+v", got)
	}
	again, err := RelFirstOrCreate(ctx, rlUserRel.Posts, users[1], map[string]any{"title": "foc"}, nil)
	must(t, err)
	if again.ID != got.ID {
		t.Error("first or create created twice")
	}
	upd, err := RelUpdateOrCreate(ctx, rlUserRel.Posts, users[1], map[string]any{"title": "foc"}, map[string]any{"published": true})
	must(t, err)
	if upd.ID != got.ID || !upd.Published {
		t.Errorf("update or create %+v", upd)
	}
	prof, err := RelCreateOrFirst(ctx, rlUserRel.Profile, u, map[string]any{"bio": "one"}, nil)
	must(t, err)
	dup, err := RelCreateOrFirst(ctx, rlUserRel.Profile, u, map[string]any{"bio": "one"}, nil)
	must(t, err)
	if dup.ID != prof.ID || *prof.UserID != u.ID {
		t.Errorf("create or first %+v %+v", prof, dup)
	}
	if _, err := RelCreateOrFirst(ctx, rlUserRel.Profile, u, map[string]any{"bio": "other"}, nil); err == nil {
		t.Error("create or first without a match hid the violation")
	}
	// In a transaction the insert runs in a savepoint.
	conn, _ := relRelatedConn(ctx, rlUserRel.Profile)
	must(t, conn.Transaction(ctx, func(ctx context.Context) error {
		d, err := RelCreateOrFirst(ctx, rlUserRel.Profile, u, map[string]any{"bio": "one"}, nil)
		if err == nil && d.ID != prof.ID {
			t.Error("tx create or first")
		}
		return err
	}))

	// BelongsTo: associate, associate a key, dissociate.
	var post rlPost
	must(t, rlPostRel.Author.Associate(&post, users[1]))
	if post.UserID != users[1].ID || post.Author != users[1] || !RelLoaded(rlPostRel.Author, &post) {
		t.Errorf("associate %+v", post)
	}
	if !RelIs(rlPostRel.Author, &post, users[1]) || RelIs(rlPostRel.Author, &post, users[0]) || !RelIsNot(rlPostRel.Author, &post, users[0]) {
		t.Error("is")
	}
	must(t, RelAssociateKey(rlPostRel.Author, &post, users[0].ID))
	if post.UserID != users[0].ID || post.Author != nil || RelLoaded(rlPostRel.Author, &post) {
		t.Errorf("associate key %+v", post)
	}
	must(t, rlPostRel.Author.Associate(&post, nil))
	if post.UserID != 0 || post.Author != nil || RelIs(rlPostRel.Author, &post, users[0]) || RelIs(rlPostRel.Author, &post, nil) {
		t.Errorf("dissociate %+v", post)
	}
	if !RelIs(rlUserRel.Profile, u, prof) || RelIs(rlUserRel.Posts, u, &p) {
		t.Error("hasOne is / hasMany is")
	}

	// Kinds that do not support an operation.
	for name, err := range map[string]error{
		"associate hasMany": rlUserRel.Posts.Associate(u, &p),
		"key hasMany":       RelAssociateKey(rlUserRel.Posts, u, 1),
		"dissociate":        rlUserRel.Posts.Dissociate(u),
		"save belongsTo":    rlPostRel.Author.Save(ctx, &post, u),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	for _, f := range []func() error{
		func() error { _, err := RelMake(ctx, rlPostRel.Author, &post, nil); return err },
		func() error { _, err := rlPostRel.Author.Create(ctx, &post, nil); return err },
		func() error { _, err := RelForceCreate(ctx, rlPostRel.Author, &post, nil); return err },
		func() error { _, err := RelFirstOrNew(ctx, rlPostRel.Author, &post, nil, nil); return err },
		func() error { _, err := RelFirstOrCreate(ctx, rlPostRel.Author, &post, nil, nil); return err },
		func() error { _, err := RelCreateOrFirst(ctx, rlPostRel.Author, &post, nil, nil); return err },
		func() error { _, err := RelUpdateOrCreate(ctx, rlPostRel.Author, &post, nil, nil); return err },
		func() error { _, err := RelMake(ctx, rlUserRel.Posts, u, map[string]any{"nope": 1}); return err },
		func() error { _, err := rlUserRel.Posts.Create(ctx, u, map[string]any{"nope": 1}); return err },
		func() error { _, err := RelForceCreate(ctx, rlUserRel.Posts, u, map[string]any{"nope": 1}); return err },
		func() error { return RelSaveMany(ctx, rlUserRel.Posts, u, []*rlPost{{UserID: 0, Title: "x"}, {}}) },
	} {
		_ = f()
	}
	if _, err := RelForceCreate(ctx, rlUserRel.Posts, u, map[string]any{"nope": 1}); err == nil {
		t.Error("force create unknown column")
	}
}

// Source: HasRelationships::touchOwners and the $touches property
// (EloquentTouchParentWithGlobalScopeTest, DatabaseEloquentModelTest
// touching tests).
func TestTouchOwners(t *testing.T) {
	ctx, clock, log := rlSetup(t)
	users := rlSeed(ctx, t, 1, 1, 1)
	posts, err := rlUserRel.Posts.Get(ctx, users[0])
	must(t, err)
	comments, err := rlPostRel.Comments.Get(ctx, posts[0])
	must(t, err)
	c := comments[0]

	clock.Travel(time.Hour)
	c.Body = "changed"
	log.reset()
	must(t, Save(ctx, c))
	// update comment, touch post, load post (it touches its author),
	// touch the author.
	if log.count() != 4 || log.sql[1] != `update "rl_posts" set "updated_at" = ? where "rl_posts"."id" = ?` ||
		log.sql[3] != `update "rl_users" set "updated_at" = ? where "rl_users"."id" = ?` {
		t.Fatalf("touch queries %q", log.sql)
	}
	post, _ := FindOrFail[*rlPost](ctx, posts[0].ID)
	user, _ := FindOrFail[*rlUser](ctx, users[0].ID)
	if !post.UpdatedAt.Equal(clock.Now()) || !user.UpdatedAt.Equal(clock.Now()) {
		t.Errorf("post %v user %v, want %v", post.UpdatedAt, user.UpdatedAt, clock.Now())
	}

	// A clean save touches nothing.
	log.reset()
	must(t, Save(ctx, c))
	if log.count() != 0 {
		t.Errorf("clean save %q", log.sql)
	}

	// The owner already loaded is not queried again, and gets saved.
	var saved int
	On(Saved, func(context.Context, *rlPost) error { saved++; return nil })
	t.Cleanup(FlushEventListeners[*rlPost])
	must(t, Load(ctx, c, "post"))
	c.Body = "again"
	log.reset()
	must(t, Save(ctx, c))
	if log.count() != 3 || saved != 1 {
		t.Errorf("loaded owner: %q, saved fired %d", log.sql, saved)
	}

	// WithoutTouching and WithoutTouchingOn.
	c.Body = "quiet"
	log.reset()
	must(t, Save(WithoutTouching(ctx), c))
	if log.count() != 1 {
		t.Errorf("without touching %q", log.sql)
	}
	c.Body = "half"
	log.reset()
	must(t, Save(WithoutTouchingOn[*rlUser](ctx), c))
	if log.count() != 2 {
		t.Errorf("without touching users %q", log.sql)
	}

	// Deleting touches the owners first.
	log.reset()
	must(t, Delete(ctx, c))
	if log.count() != 3 || !strings.HasPrefix(log.sql[0], `update "rl_posts"`) || !strings.HasPrefix(log.sql[2], `delete`) {
		t.Errorf("delete %q", log.sql)
	}
	// No owner key, no touch; TouchOwners on demand.
	orphan := rlComment{Body: "orphan"}
	log.reset()
	must(t, Create(ctx, &orphan))
	if log.count() != 1 {
		t.Errorf("orphan %q", log.sql)
	}
	log.reset()
	must(t, TouchOwners(ctx, posts[0]))
	if log.count() != 1 {
		t.Errorf("touch owners %q", log.sql)
	}
	if TouchOwners(ctx, &unregistered{}) == nil {
		t.Error("unregistered touch")
	}
	// Models without touching relations do nothing.
	must(t, TouchOwners(ctx, users[0]))
}

// The source framework's withoutRecursion stops a touching cycle.
func TestTouchCycle(t *testing.T) {
	ctx, _, _ := rlSetup(t)
	users := rlSeed(ctx, t, 1, 1, 0)
	p, _, err := rlUserRel.Posts.First(ctx, users[0])
	must(t, err)
	seen := map[touchKey]bool{{metaKey[*rlPost](), p.ID}: true}
	meta, _ := MetaOf[*rlPost]()
	must(t, meta.touchOwners(ctx, p, seen))
}

func TestRefreshReloadsRelations(t *testing.T) {
	ctx, _, _ := rlSetup(t)
	users := rlSeed(ctx, t, 1, 2, 0)
	u, err := Query[*rlUser](ctx).With("posts").FindOrFail(ctx, users[0].ID)
	must(t, err)
	_, err = rlUserRel.Posts.Create(ctx, u, map[string]any{"title": "new"})
	must(t, err)
	must(t, Refresh(ctx, u))
	if len(u.Posts) != 3 || !RelLoaded(rlUserRel.Posts, u) {
		t.Errorf("refresh posts = %d", len(u.Posts))
	}
	plain, err := FindOrFail[*rlUser](ctx, users[0].ID)
	must(t, err)
	must(t, Refresh(ctx, plain))
	if plain.Posts != nil {
		t.Error("refresh loaded relations that were not loaded")
	}
}

func TestMatchKey(t *testing.T) {
	i, i32, s := int64(3), int32(4), "k"
	var ni *int64
	for _, tc := range []struct {
		in   any
		want any
		ok   bool
	}{
		{nil, nil, false}, {ni, nil, false}, {&i, int64(3), true}, {&i32, int64(4), true}, {&s, "k", true},
		{int64(0), nil, false}, {"", nil, false}, {[]byte("b"), "b", true}, {Decimal[Scale2]{}, nil, false},
		{(*int)(nil), nil, false}, {(*int32)(nil), nil, false}, {(*uint64)(nil), nil, false}, {(*string)(nil), nil, false},
		{new(int), nil, false}, {new(uint64), nil, false},
	} {
		got, _, ok := matchKey(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("matchKey(%#v) = %v, %v", tc.in, got, ok)
		}
	}
	if compareKeys("a", "b") != -1 || compareKeys(int64(2), int64(1)) != 1 || compareKeys(int64(1), "a") != 0 || compareKeys(1.5, 2.5) != 0 {
		t.Error("compareKeys")
	}
	// A nil pointer Valuer is NULL without calling Value: a nil
	// dereference faults in hardware, which can abort the process on
	// Windows instead of panicking.
	var pv *ptrValuer
	if _, _, ok := matchKey(pv); ok {
		t.Error("nil valuer")
	}
	if got, _, ok := matchKey(&ptrValuer{v: 7}); !ok || got != int64(7) {
		t.Errorf("valuer = %v, %v", got, ok)
	}
	if !nilData(pv) || nilData(&ptrValuer{}) || nilData(valueValuer{}) {
		t.Error("nilData")
	}
}

type ptrValuer struct{ v int64 }

func (p *ptrValuer) Value() (driver.Value, error) { return p.v, nil }

type valueValuer struct{}

func (valueValuer) Value() (driver.Value, error) { return nil, nil }

func BenchmarkEagerLoad(b *testing.B) {
	ctx, _, _ := rlSetup(b)
	for u := range 100 {
		user := rlUser{Name: "u"}
		must(b, Create(ctx, &user))
		posts := make([]map[string]any, 10)
		for p := range posts {
			posts[p] = map[string]any{"user_id": user.ID, "title": "t" + string(rune('a'+u%26)), "created_at": user.CreatedAt, "updated_at": user.CreatedAt}
		}
		must(b, Query[*rlPost](ctx).Insert(ctx, posts...))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		users, err := Query[*rlUser](ctx).With("posts").Get(ctx)
		if err != nil || len(users) != 100 || len(users[99].Posts) != 10 {
			b.Fatal(err)
		}
	}
}

func TestTouchEdgeCases(t *testing.T) {
	ctx, _, log := rlSetup(t)
	rlSeed(ctx, t, 1, 0, 0)
	// A related model without timestamps is never touched.
	toProfile := &Relation[*rlUser, *rlProfile]{Name: "p", Kind: BelongsTo, ForeignKey: "id", Touch: true, One: func(m *rlUser) **rlProfile { return &m.Profile }}
	u, err := FindOrFail[*rlUser](ctx, 1)
	must(t, err)
	log.reset()
	must(t, toProfile.touchRelated(ctx, u, map[touchKey]bool{}))
	if log.count() != 0 || !isIgnoringTouch(ctx, toProfile.rm) {
		t.Errorf("no timestamps: %q", log.sql)
	}
	// HasMany relations do not touch; an unresolvable relation fails.
	must(t, rlUserRel.Posts.touchRelated(ctx, u, nil))
	bad := &Relation[*rlPost, *rlUser]{Name: "x", Kind: BelongsTo}
	if bad.touchRelated(ctx, &rlPost{}, nil) == nil {
		t.Error("unresolvable touch")
	}
	// EagerLoad values chain without changing the original.
	base := rlUserRel.Posts.Constrain(func(q *Q[*rlPost]) {})
	sel := base.Select("id", "user_id").With("comments").Constrain(nil)
	if base.columns != nil || len(sel.columns) != 2 || len(sel.nested) != 1 || sel.constrain != nil {
		t.Errorf("chain: %+v / %+v", base, sel)
	}
}

// BelongsToMany relations with the touch option touch the related
// models through the pivot, and then their owners.
func TestTouchBelongsToMany(t *testing.T) {
	ctx, clock, log := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	must(t, pvUserRoles.Attach(ctx, users[0], []*pvRole{roles[0]}))
	rel := &Relation[*pvUser, *pvRole]{Name: "roles", Kind: BelongsToMany, Touch: true, Many: func(m *pvUser) *[]*pvRole { return &m.Roles }}
	clock.Travel(time.Hour)
	*log = nil
	must(t, rel.touchRelated(ctx, users[0], map[touchKey]bool{}))
	queries := len(*log)
	r, err := FindOrFail[*pvRole](ctx, roles[0].ID)
	must(t, err)
	if !r.UpdatedAt.Equal(clock.Now().Truncate(time.Second)) || queries != 2 {
		t.Errorf("touched %v via %q", r.UpdatedAt, *log)
	}
	*log = nil
	must(t, rel.touchRelated(WithoutTouchingOn[*pvRole](ctx), users[0], nil))
	if len(*log) != 0 {
		t.Errorf("ignored touch ran %q", *log)
	}
}
