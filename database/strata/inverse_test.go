package strata

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// Fixtures for chaperoned (inverse) relations, pending attributes and
// pivot values: users with posts (chaperoned through the guessed "user"
// relation), featured posts (pending attributes), a profile (explicit
// inverse "owner"), images (morphMany chaperoned through "imageable"),
// replies (self relation, inverse "parent") and tags with a pivot value.

type ivUser struct {
	IDModel
	Name     string
	Posts    []*ivPost
	Featured []*ivPost
	Drafts   []*ivPost
	Latest   *ivPost
	Profile  *ivProfile
	Images   []*ivImage
	Tags     []*ivTag
	Pinned   []*ivTag
}

type ivPost struct {
	IDModel
	UserID   int64
	Type     string
	Title    string
	ParentID int64
	User     *ivUser
	Parent   *ivPost
	Replies  []*ivPost
}

type ivProfile struct {
	Model
	ID     int64
	UserID int64
	Bio    string
	Owner  *ivUser
}

type ivImage struct {
	Model
	ID            int64
	ImageableType string
	ImageableID   int64
	URL           string
	Imageable     *Morph
}

type ivTag struct {
	Model
	ID   int64
	Name string
}

var ivUserRel = struct {
	Posts, Featured, Drafts, Plain *Relation[*ivUser, *ivPost]
	Latest                         *Relation[*ivUser, *ivPost]
	Profile                        *Relation[*ivUser, *ivProfile]
	Images                         *Relation[*ivUser, *ivImage]
	Tags, Pinned                   *Relation[*ivUser, *ivTag]
}{
	Posts:    &Relation[*ivUser, *ivPost]{Name: "posts", Kind: HasMany, Chaperone: true, Many: func(m *ivUser) *[]*ivPost { return &m.Posts }},
	Featured: &Relation[*ivUser, *ivPost]{Name: "featured", Kind: HasMany, Attributes: map[string]any{"type": "featured"}, Many: func(m *ivUser) *[]*ivPost { return &m.Featured }},
	Drafts:   &Relation[*ivUser, *ivPost]{Name: "drafts", Kind: HasMany, Attributes: map[string]any{"type": "draft"}, PendingAttributes: true, Many: func(m *ivUser) *[]*ivPost { return &m.Drafts }},
	Plain:    &Relation[*ivUser, *ivPost]{Name: "plain", Kind: HasMany, Many: func(m *ivUser) *[]*ivPost { return &m.Posts }},
	Latest:   &Relation[*ivUser, *ivPost]{Name: "latest", Kind: HasOne, OfMany: "max", Chaperone: true, One: func(m *ivUser) **ivPost { return &m.Latest }},
	Profile:  &Relation[*ivUser, *ivProfile]{Name: "profile", Kind: HasOne, Inverse: "owner", One: func(m *ivUser) **ivProfile { return &m.Profile }},
	Images:   &Relation[*ivUser, *ivImage]{Name: "images", Kind: MorphMany, MorphName: "imageable", Chaperone: true, Many: func(m *ivUser) *[]*ivImage { return &m.Images }},
	Tags:     &Relation[*ivUser, *ivTag]{Name: "tags", Kind: BelongsToMany, Table: "iv_tag_user", ForeignPivotKey: "user_id", RelatedPivotKey: "tag_id", PivotColumns: []string{"pinned"}, Many: func(m *ivUser) *[]*ivTag { return &m.Tags }},
	Pinned:   &Relation[*ivUser, *ivTag]{Name: "pinned", Kind: BelongsToMany, Table: "iv_tag_user", ForeignPivotKey: "user_id", RelatedPivotKey: "tag_id", PivotValues: map[string]any{"pinned": int64(1)}, Many: func(m *ivUser) *[]*ivTag { return &m.Pinned }},
}

var ivPostRel = struct {
	User    *Relation[*ivPost, *ivUser]
	Parent  *Relation[*ivPost, *ivPost]
	Replies *Relation[*ivPost, *ivPost]
}{
	User:    &Relation[*ivPost, *ivUser]{Name: "user", Kind: BelongsTo, One: func(m *ivPost) **ivUser { return &m.User }},
	Parent:  &Relation[*ivPost, *ivPost]{Name: "parent", Kind: BelongsTo, ForeignKey: "parent_id", One: func(m *ivPost) **ivPost { return &m.Parent }},
	Replies: &Relation[*ivPost, *ivPost]{Name: "replies", Kind: HasMany, ForeignKey: "parent_id", Chaperone: true, Many: func(m *ivPost) *[]*ivPost { return &m.Replies }},
}

var ivProfileOwner = &Relation[*ivProfile, *ivUser]{Name: "owner", Kind: BelongsTo, ForeignKey: "user_id", One: func(m *ivProfile) **ivUser { return &m.Owner }}

var ivImageable = &Relation[*ivImage, *Morph]{Name: "imageable", Kind: MorphTo, One: func(m *ivImage) **Morph { return &m.Imageable }}

func init() {
	Register(&Meta[*ivUser]{
		Name: "User", Table: "iv_users", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "name"}, Guarded: []string{},
		Relations: []Relationship[*ivUser]{ivUserRel.Posts, ivUserRel.Featured, ivUserRel.Drafts, ivUserRel.Latest, ivUserRel.Profile, ivUserRel.Images, ivUserRel.Tags, ivUserRel.Pinned},
		Ptr:       func(m *ivUser, i int) any { return []any{&m.ID, &m.Name}[i] },
		Value:     func(m *ivUser, i int) any { return []any{m.ID, m.Name}[i] },
		State:     func(m *ivUser) *State { return m.StrataState() },
	})
	Register(&Meta[*ivPost]{
		Name: "Post", Table: "iv_posts", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "user_id", "type", "title", "parent_id"}, Fillable: []string{"title", "type"},
		Relations: []Relationship[*ivPost]{ivPostRel.User, ivPostRel.Parent, ivPostRel.Replies},
		Ptr:       func(m *ivPost, i int) any { return []any{&m.ID, &m.UserID, &m.Type, &m.Title, &m.ParentID}[i] },
		Value:     func(m *ivPost, i int) any { return []any{m.ID, m.UserID, m.Type, m.Title, m.ParentID}[i] },
		State:     func(m *ivPost) *State { return m.StrataState() },
	})
	Register(&Meta[*ivProfile]{
		Name: "Profile", Table: "iv_profiles", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "user_id", "bio"}, Fillable: []string{"bio"},
		Relations: []Relationship[*ivProfile]{ivProfileOwner},
		Ptr:       func(m *ivProfile, i int) any { return []any{&m.ID, &m.UserID, &m.Bio}[i] },
		Value:     func(m *ivProfile, i int) any { return []any{m.ID, m.UserID, m.Bio}[i] },
		State:     func(m *ivProfile) *State { return m.StrataState() },
	})
	Register(&Meta[*ivImage]{
		Name: "Image", Table: "iv_images", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "imageable_type", "imageable_id", "url"}, Fillable: []string{"url"},
		Relations: []Relationship[*ivImage]{ivImageable},
		Ptr:       func(m *ivImage, i int) any { return []any{&m.ID, &m.ImageableType, &m.ImageableID, &m.URL}[i] },
		Value:     func(m *ivImage, i int) any { return []any{m.ID, m.ImageableType, m.ImageableID, m.URL}[i] },
		State:     func(m *ivImage) *State { return m.StrataState() },
	})
	Register(&Meta[*ivTag]{
		Name: "Tag", Table: "iv_tags", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "name"}, Fillable: []string{"name"},
		Ptr:   func(m *ivTag, i int) any { return []any{&m.ID, &m.Name}[i] },
		Value: func(m *ivTag, i int) any { return []any{m.ID, m.Name}[i] },
		State: func(m *ivTag) *State { return m.StrataState() },
	})
}

// ivSetup creates the tables and a user with three posts (one reply), a
// profile, two images and tags (one pinned).
func ivSetup(t *testing.T) (context.Context, *queryLog, ivUser) {
	t.Helper()
	conn := setup(t)
	ctx := context.Background()
	// The alias is registered for the test only: wildcard morph checks
	// elsewhere query every registered alias's table.
	MorphAlias[*ivUser]("iv_user")
	t.Cleanup(func() {
		morphMu.Lock()
		defer morphMu.Unlock()
		delete(morphByAlias, "iv_user")
		delete(morphByType, metaKey[*ivUser]())
	})
	for _, s := range []string{
		`create table iv_users (id integer primary key autoincrement, name text not null)`,
		`create table iv_posts (id integer primary key autoincrement, user_id integer not null default 0, type text not null default '', title text not null, parent_id integer not null default 0)`,
		`create table iv_profiles (id integer primary key autoincrement, user_id integer not null, bio text not null)`,
		`create table iv_images (id integer primary key autoincrement, imageable_type text not null, imageable_id integer not null, url text not null)`,
		`create table iv_tags (id integer primary key autoincrement, name text not null)`,
		`create table iv_tag_user (user_id integer not null, tag_id integer not null, pinned integer not null default 0)`,
	} {
		must(t, conn.Statement(ctx, s))
	}
	u := ivUser{Name: "taylor"}
	must(t, Create(ctx, &u))
	for i, title := range []string{"first", "second", "third"} {
		p := ivPost{UserID: u.ID, Title: title, Type: []string{"featured", "draft", "plain"}[i]}
		must(t, Create(ctx, &p))
	}
	must(t, conn.Statement(ctx, "update iv_posts set parent_id = 1 where id = 2"))
	must(t, Create(ctx, &ivProfile{UserID: u.ID, Bio: "bio"}))
	for _, url := range []string{"a.png", "b.png"} {
		must(t, Create(ctx, &ivImage{ImageableType: "iv_user", ImageableID: u.ID, URL: url}))
	}
	for _, name := range []string{"go", "php"} {
		must(t, Create(ctx, &ivTag{Name: name}))
	}
	must(t, conn.Statement(ctx, "insert into iv_tag_user (user_id, tag_id, pinned) values (1, 1, 1), (1, 2, 0)"))
	log := &queryLog{}
	conn.Listen(func(_ context.Context, e database.QueryExecuted) { log.sql = append(log.sql, e.SQL) })
	return ctx, log, u
}

// Source: DatabaseEloquentInverseRelationHasManyTest::testHasManyInverseRelationIsProperlySetToParentWhenLazyLoaded,
// ...WhenEagerLoaded; DatabaseEloquentInverseRelationTest::testGuessesPossibleInverseRelationBasedOnForeignKey.
func TestInverseHasMany(t *testing.T) {
	ctx, log, u := ivSetup(t)
	// Lazy: the relation query links its results back to the parent.
	posts, err := ivUserRel.Posts.Get(ctx, &u)
	must(t, err)
	for i := range posts {
		if posts[i].User != &u || !RelLoaded(ivPostRel.User, posts[i]) {
			t.Fatalf("lazy post %d user = %p, want %p", i, posts[i].User, &u)
		}
	}
	// Eager: each child points at the parent in the result slice, with no
	// extra query.
	log.reset()
	users, err := Query[*ivUser](ctx).With(ivUserRel.Posts).Get(ctx)
	must(t, err)
	if log.count() != 2 {
		t.Errorf("eager queries = %d", log.count())
	}
	for i := range users[0].Posts {
		if users[0].Posts[i].User != users[0] {
			t.Fatalf("eager post %d not linked", i)
		}
	}
	// Without chaperone nothing is linked.
	plain, err := ivUserRel.Plain.Get(ctx, &u)
	must(t, err)
	if plain[0].User != nil {
		t.Error("unchaperoned relation linked its models")
	}
}

// Source: DatabaseEloquentInverseRelationHasManyTest::testHasLatestOfManyInverseRelationIsProperlySetToParentWhenLazyLoaded,
// ...WhenEagerLoaded, testOneOfManyInverseRelationIsProperlySetToParentWhen*.
func TestInverseOfMany(t *testing.T) {
	ctx, _, u := ivSetup(t)
	latest, ok, err := ivUserRel.Latest.First(ctx, &u)
	must(t, err)
	if !ok || latest.Title != "third" || latest.User != &u {
		t.Errorf("lazy latest = %+v", latest)
	}
	users, err := Query[*ivUser](ctx).With(ivUserRel.Latest).Get(ctx)
	must(t, err)
	if users[0].Latest == nil || users[0].Latest.User != users[0] {
		t.Errorf("eager latest = %+v", users[0].Latest)
	}
}

// Source: DatabaseEloquentInverseRelationHasOneTest (explicit inverse
// name, lazy, eager, making, creating, saving).
func TestInverseHasOneExplicit(t *testing.T) {
	ctx, _, u := ivSetup(t)
	p, ok, err := ivUserRel.Profile.First(ctx, &u)
	must(t, err)
	if !ok || p.Owner != &u {
		t.Errorf("lazy profile owner = %p", p.Owner)
	}
	users, err := Query[*ivUser](ctx).With("profile").Get(ctx)
	must(t, err)
	if users[0].Profile.Owner != users[0] {
		t.Error("eager profile not linked")
	}
	made, err := RelMake(ctx, ivUserRel.Profile, &u, map[string]any{"bio": "made"})
	must(t, err)
	if made.Owner != &u || made.UserID != u.ID {
		t.Errorf("made profile = %+v", made)
	}
	created, err := ivUserRel.Profile.Create(ctx, &u, map[string]any{"bio": "created"})
	must(t, err)
	if created.Owner != &u {
		t.Error("created profile not linked")
	}
	forced, err := RelForceCreate(ctx, ivUserRel.Profile, &u, map[string]any{"bio": "forced"})
	must(t, err)
	if forced.Owner != &u {
		t.Error("force-created profile not linked")
	}
	saved := ivProfile{Bio: "saved"}
	must(t, ivUserRel.Profile.Save(ctx, &u, &saved))
	quiet := ivProfile{Bio: "quiet"}
	must(t, ivUserRel.Profile.Save(WithoutEvents(ctx), &u, &quiet))
	if saved.Owner != &u || quiet.Owner != &u {
		t.Error("saved profiles not linked")
	}
	upd, err := RelUpdateOrCreate(ctx, ivUserRel.Profile, &u, map[string]any{"bio": "saved"}, map[string]any{"bio": "updated"})
	must(t, err)
	if upd.Owner != &u {
		t.Error("updateOrCreate profile not linked")
	}
}

// Source: DatabaseEloquentInverseRelationHasManyTest::testHasManyInverseRelationIsProperlySetToParentWhenMakingMany,
// ...CreatingMany, CreatingManyQuietly, SavingMany.
func TestInverseHasManyWrites(t *testing.T) {
	ctx, _, u := ivSetup(t)
	made, err := RelMake(ctx, ivUserRel.Posts, &u, map[string]any{"title": "m"})
	must(t, err)
	many, err := RelCreateMany(WithoutEvents(ctx), ivUserRel.Posts, &u, []map[string]any{{"title": "a"}, {"title": "b"}})
	must(t, err)
	batch := []*ivPost{{Title: "x"}, {Title: "y"}}
	must(t, RelSaveMany(ctx, ivUserRel.Posts, &u, batch))
	all := append(append([]*ivPost{made}, many...), batch...)
	for i := range all {
		if all[i].User != &u {
			t.Errorf("post %q not linked", all[i].Title)
		}
	}
}

// Source: DatabaseEloquentInverseRelationMorphManyTest (lazy, eager, the
// guessed "imageable" inverse) and InverseRelationMorphOneTest.
func TestInverseMorphMany(t *testing.T) {
	ctx, _, u := ivSetup(t)
	imgs, err := ivUserRel.Images.Get(ctx, &u)
	must(t, err)
	if len(imgs) != 2 {
		t.Fatalf("images = %d", len(imgs))
	}
	for i := range imgs {
		got, ok := As[*ivUser](imgs[i].Imageable)
		if !ok || got != &u || imgs[i].Imageable.Type != "iv_user" {
			t.Errorf("lazy image %d imageable = %+v", i, imgs[i].Imageable)
		}
	}
	users, err := Query[*ivUser](ctx).With("images").Get(ctx)
	must(t, err)
	if got, _ := As[*ivUser](users[0].Images[1].Imageable); got != users[0] {
		t.Error("eager image not linked")
	}
	made, err := RelMake(ctx, ivUserRel.Images, &u, map[string]any{"url": "c.png"})
	must(t, err)
	if got, _ := As[*ivUser](made.Imageable); got != &u || made.ImageableType != "iv_user" {
		t.Errorf("made image = %+v", made)
	}
}

// Source: DatabaseEloquentInverseRelationTest::testSetsRecursiveInverseRelationsIfRelatedIsSameClassAsParent.
func TestInverseSelfRelation(t *testing.T) {
	ctx, _, _ := ivSetup(t)
	first, err := FindOrFail[*ivPost](ctx, 1)
	must(t, err)
	replies, err := ivPostRel.Replies.Get(ctx, first)
	must(t, err)
	if len(replies) != 1 || replies[0].Parent != first {
		t.Errorf("replies = %+v", replies)
	}
	if got := relPossibleInverses(ivPostRel.Replies); strings.Join(got, ",") != "parent,post,owner" {
		t.Errorf("possible inverses = %v", got)
	}
}

// Source: DatabaseEloquentInverseRelationTest::testProvidesPossibleInverseRelationBasedOnParent,
// testProvidesPossibleInverseRelationBasedOnForeignKey, testBuilderCallbackIsNotSetIfInverseRelationshipDoesNotExist.
func TestInverseResolution(t *testing.T) {
	ivSetup(t)
	must(t, ivUserRel.Posts.Resolve())
	if got := relPossibleInverses(ivUserRel.Posts); strings.Join(got, ",") != "user,owner" {
		t.Errorf("possible inverses = %v", got)
	}
	missing := &Relation[*ivUser, *ivPost]{Name: "x", Kind: HasMany, Inverse: "nope", Many: func(m *ivUser) *[]*ivPost { return &m.Posts }}
	var rnf *RelationNotFoundError
	if _, err := relInverse(missing); !errors.As(err, &rnf) || rnf.Relation != "nope" {
		t.Errorf("missing inverse err = %v", err)
	}
	if err := missing.Query(context.Background(), &ivUser{}).Err(); !errors.As(err, &rnf) {
		t.Errorf("query with a missing inverse err = %v", err)
	}
	unguessable := &Relation[*ivTag, *ivPost]{Name: "x", Kind: HasMany, ForeignKey: "user_id", Chaperone: true, Many: func(*ivTag) *[]*ivPost { return nil }}
	if _, err := relInverse(unguessable); !errors.As(err, &rnf) || rnf.Relation != "null" {
		t.Errorf("unguessable inverse err = %v", err)
	}
	// Kinds without an inverse ignore the option.
	bt := &Relation[*ivPost, *ivUser]{Name: "y", Kind: BelongsTo, Chaperone: true}
	if set, err := relInverse(bt); set != nil || err != nil {
		t.Error("belongsTo has an inverse")
	}
	if camelName("blog_post_") != "blogPost" || beforeLast("user_id", "id") != "user_" || beforeLast("x", "") != "x" || beforeLast("abc", "z") != "abc" {
		t.Error("camelName/beforeLast")
	}
}

// Source: DatabaseEloquentHasOneOrManyWithAttributesTest::testHasManyAddsAttributes,
// testWheresAreSet, testHasManyForceCreateAddsAttributes, testWithAttributesCanBeOverridden.
func TestRelationWithAttributes(t *testing.T) {
	ctx, log, u := ivSetup(t)
	log.reset()
	featured, err := ivUserRel.Featured.Get(ctx, &u)
	must(t, err)
	if len(featured) != 1 || featured[0].Title != "first" {
		t.Errorf("featured = %+v", featured)
	}
	if want := `select * from "iv_posts" where "iv_posts"."type" = ? and "iv_posts"."user_id" = ? and "iv_posts"."user_id" is not null`; log.sql[0] != want {
		t.Errorf("sql = %s", log.sql[0])
	}
	created, err := ivUserRel.Featured.Create(ctx, &u, map[string]any{"title": "new"})
	must(t, err)
	if created.Type != "featured" || created.UserID != u.ID {
		t.Errorf("created = %+v", created)
	}
	over, err := ivUserRel.Featured.Create(ctx, &u, map[string]any{"title": "over", "type": "custom"})
	must(t, err)
	if over.Type != "custom" {
		t.Errorf("overridden type = %q", over.Type)
	}
	forced, err := RelForceCreate(ctx, ivUserRel.Featured, &u, map[string]any{"title": "forced"})
	must(t, err)
	saved := ivPost{Title: "saved"}
	must(t, ivUserRel.Featured.Save(ctx, &u, &saved))
	kept := ivPost{Title: "kept", Type: "mine"}
	must(t, ivUserRel.Featured.Save(ctx, &u, &kept))
	if forced.Type != "featured" || saved.Type != "featured" || kept.Type != "mine" {
		t.Errorf("forced %q saved %q kept %q", forced.Type, saved.Type, kept.Type)
	}
	// Eager loading and existence queries use the conditions too.
	users, err := Query[*ivUser](ctx).With("featured").WithCount("featured").Get(ctx)
	must(t, err)
	if n, _ := AggregateInt(users[0], "featured_count"); len(users[0].Featured) != 4 || n != 4 {
		t.Errorf("eager featured = %d, count %d", len(users[0].Featured), n)
	}
	if n, err := Query[*ivUser](ctx).WhereHas("featured").Count(ctx); err != nil || n != 1 {
		t.Errorf("whereHas featured = %d, %v", n, err)
	}
	if q := ivUserRel.Featured.Query(ctx, &u); q.PendingAttributes()["type"] != "featured" {
		t.Error("relation query has no pending attributes")
	}
}

// Source: DatabaseEloquentHasOneOrManyWithAttributesPendingTest::testWheresAreNotSet,
// testHasManyAddsAttributes.
func TestRelationPendingAttributes(t *testing.T) {
	ctx, _, u := ivSetup(t)
	drafts, err := ivUserRel.Drafts.Get(ctx, &u)
	must(t, err)
	if len(drafts) != 3 {
		t.Errorf("pending attributes filtered: %d", len(drafts))
	}
	p, err := ivUserRel.Drafts.Create(ctx, &u, map[string]any{"title": "d"})
	must(t, err)
	if p.Type != "draft" {
		t.Errorf("type = %q", p.Type)
	}
	bad := &Relation[*ivUser, *ivPost]{Name: "bad", Kind: HasMany, Attributes: map[string]any{"nope": 1}, Many: func(m *ivUser) *[]*ivPost { return &m.Posts }}
	if _, err := RelMake(ctx, bad, &u, nil); err == nil {
		t.Error("unknown pending attribute accepted")
	}
}

// Source: DatabaseEloquentWithAttributesTest::testAddsAttributes,
// testAddsWheres; DatabaseEloquentWithAttributesPendingTest::testDoesNotAddWheres.
func TestQueryWithAttributes(t *testing.T) {
	ctx, _, _ := ivSetup(t)
	q := Query[*ivPost](ctx).WithAttributes(map[string]any{"type": "plain"})
	sqlText, err := q.ToSQL()
	must(t, err)
	if sqlText != `select * from "iv_posts" where "iv_posts"."type" = ?` {
		t.Errorf("sql = %s", sqlText)
	}
	p, err := q.Create(ctx, map[string]any{"title": "q"})
	must(t, err)
	if p.Type != "plain" {
		t.Errorf("type = %q", p.Type)
	}
	pending := Query[*ivPost](ctx).WithAttributes(map[string]any{"type": "x"}, false)
	if s, _ := pending.ToSQL(); s != `select * from "iv_posts"` {
		t.Errorf("pending sql = %s", s)
	}
	made, err := pending.FirstOrNew(ctx, map[string]any{"title": "nope"}, nil)
	must(t, err)
	if made.Type != "x" || made.Title != "nope" {
		t.Errorf("firstOrNew = %+v", made)
	}
	// AfterQuery callbacks replace the result.
	n, err := Query[*ivPost](ctx).AfterQuery(func(_ context.Context, ms []*ivPost) ([]*ivPost, error) {
		return ms[:1], nil
	}).Get(ctx)
	must(t, err)
	if len(n) != 1 {
		t.Errorf("after query = %d", len(n))
	}
	boom := errors.New("boom")
	if _, err := Query[*ivPost](ctx).AfterQuery(func(context.Context, []*ivPost) ([]*ivPost, error) { return nil, boom }).Get(ctx); !errors.Is(err, boom) {
		t.Errorf("after query err = %v", err)
	}
}

// Source: DatabaseEloquentBelongsToManyWithAttributesTest::testQueriesWithAttributesAndPivotValues,
// testCreatesWithAttributesAndPivotValues (withPivotValue).
func TestPivotValues(t *testing.T) {
	ctx, log, u := ivSetup(t)
	log.reset()
	pinned, err := ivUserRel.Pinned.Get(ctx, &u)
	must(t, err)
	if len(pinned) != 1 || pinned[0].Name != "go" {
		t.Errorf("pinned = %+v", pinned)
	}
	if !strings.Contains(log.sql[0], `"iv_tag_user"."pinned" = ?`) {
		t.Errorf("sql = %s", log.sql[0])
	}
	created, err := ivUserRel.Pinned.Create(ctx, &u, map[string]any{"name": "rust"})
	must(t, err)
	if v, _ := ivConn(t).Scalar(ctx, "select pinned from iv_tag_user where tag_id = ?", created.ID); v != int64(1) {
		t.Errorf("attached pinned = %v", v)
	}
	// Detach only touches the rows with the pivot value.
	n, err := ivUserRel.Pinned.Detach(ctx, &u)
	must(t, err)
	if n != 2 {
		t.Errorf("detached %d", n)
	}
	if v, _ := ivConn(t).Scalar(ctx, "select count(*) from iv_tag_user"); v != int64(1) {
		t.Errorf("remaining pivot rows = %v", v)
	}
	if n, err := Query[*ivUser](ctx).WhereHas("tags").Count(ctx); err != nil || n != 1 {
		t.Errorf("has tags = %d, %v", n, err)
	}
	if n, err := Query[*ivUser](ctx).WhereHas("pinned").Count(ctx); err != nil || n != 0 {
		t.Errorf("has pinned = %d, %v", n, err)
	}
}

// ivConn returns the default connection.
func ivConn(t *testing.T) *database.Connection {
	t.Helper()
	c, err := database.Default().Connection()
	must(t, err)
	return c
}
