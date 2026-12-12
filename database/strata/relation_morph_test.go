package strata

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
)

// Source: Relation::morphMap / enforceMorphMap / getMorphedModel.
func TestMorphAliasRegistry(t *testing.T) {
	if a, err := MorphAliasOf[*mpPost](); err != nil || a != "post" {
		t.Fatalf("alias = %q, %v", a, err)
	}
	MorphAlias[*mpPost]("post") // the same pair again is fine
	if name, ok := MorphedModel("video"); !ok || name != "MpVideo" {
		t.Errorf("MorphedModel = %q %v", name, ok)
	}
	if _, ok := MorphedModel("nope"); ok {
		t.Error("unknown alias found")
	}
	if as := MorphAliases(); !slices.Contains(as, "post") || !slices.Contains(as, "video") {
		t.Errorf("aliases = %v", as)
	}
	_, err := MorphAliasOf[*mpOrphan]()
	var cmv *ClassMorphViolationError
	if !errors.As(err, &cmv) || err.Error() != "No morph map defined for model [MpOrphan]." {
		t.Errorf("err = %v", err)
	}
	type unregistered struct{}
	if _, err := MorphAliasOf[*unregistered](); err == nil || !strings.Contains(err.Error(), "unregistered") {
		t.Errorf("unregistered = %v", err)
	}
	for name, fn := range map[string]func(){
		"second alias":  func() { MorphAlias[*mpPost]("article") },
		"taken alias":   func() { MorphAlias[*mpTag]("post") },
		"empty alias":   func() { MorphAlias[*mpTag]("") },
		"taken by user": func() { MorphAlias[*mpImage]("mp_user") },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			fn()
		}()
	}
	if (&UnknownMorphTypeError{Type: "x"}).Error() == "" {
		t.Error("empty message")
	}
}

// Source: DatabaseEloquentMorphTest (defaults and resolution errors).
func TestMorphResolve(t *testing.T) {
	must(t, mpPostTags.Resolve())
	if mpPostTags.Table != "taggables" || mpPostTags.ForeignPivotKey != "taggable_id" || mpPostTags.RelatedPivotKey != "mp_tag_id" ||
		mpPostTags.MorphType != "taggable_type" || mpPostTags.ParentKey != "id" || mpPostTags.RelatedKey != "id" || mpPostTags.PivotAccessor != "pivot" {
		t.Errorf("morphToMany defaults %+v", mpPostTags)
	}
	must(t, mpTagPosts.Resolve())
	if mpTagPosts.ForeignPivotKey != "mp_tag_id" || mpTagPosts.RelatedPivotKey != "taggable_id" {
		t.Errorf("morphedByMany defaults %+v", mpTagPosts)
	}
	must(t, mpCommentable.Resolve())
	if mpCommentable.MorphName != "commentable" || mpCommentable.MorphType != "commentable_type" || mpCommentable.MorphID != "commentable_id" {
		t.Errorf("morphTo defaults %+v", mpCommentable)
	}
	must(t, mpPostComments.Resolve())
	if mpPostComments.ForeignKey != "commentable_id" || mpPostComments.LocalKey != "id" {
		t.Errorf("morphMany defaults %+v", mpPostComments)
	}
	if got := morphTable("user_taggable"); got != "user_taggables" {
		t.Errorf("morphTable = %s", got)
	}
	for name, r := range map[string]interface{ Resolve() error }{
		"no name":        &Relation[*mpPost, *mpComment]{Name: "x", Kind: MorphMany, Many: func(m *mpPost) *[]*mpComment { return &m.Comments }},
		"no many":        &Relation[*mpPost, *mpComment]{Name: "x", Kind: MorphMany, MorphName: "commentable"},
		"no one":         &Relation[*mpComment, *Morph]{Name: "x", Kind: MorphTo},
		"bad type col":   &Relation[*mpPost, *mpComment]{Name: "x", Kind: MorphMany, MorphName: "nope", Many: func(m *mpPost) *[]*mpComment { return &m.Comments }},
		"bad id col":     &Relation[*mpPost, *mpComment]{Name: "x", Kind: MorphMany, MorphName: "commentable", MorphID: "nope", Many: func(m *mpPost) *[]*mpComment { return &m.Comments }},
		"bad local":      &Relation[*mpPost, *mpComment]{Name: "x", Kind: MorphMany, MorphName: "commentable", LocalKey: "nope", Many: func(m *mpPost) *[]*mpComment { return &m.Comments }},
		"morphTo type":   &Relation[*mpComment, *Morph]{Name: "nope", Kind: MorphTo, One: func(m *mpComment) **Morph { return &m.Commentable }},
		"morphTo id":     &Relation[*mpComment, *Morph]{Name: "x", Kind: MorphTo, MorphType: "commentable_type", One: func(m *mpComment) **Morph { return &m.Commentable }},
		"morphTo R":      &Relation[*mpComment, *mpPost]{Name: "commentable", Kind: MorphTo, One: func(m *mpComment) **mpPost { return nil }},
		"unregistered":   &Relation[*unregistered, *mpComment]{Name: "x", Kind: MorphMany},
		"unregistered R": &Relation[*mpPost, *unregistered]{Name: "x", Kind: MorphMany, MorphName: "commentable", Many: func(*mpPost) *[]*unregistered { return nil }},
		"pivot related":  &Relation[*mpPost, *mpTag]{Name: "x", Kind: MorphToMany, MorphName: "taggable", RelatedKey: "nope", Many: func(m *mpPost) *[]*mpTag { return &m.Tags }},
	} {
		if err := r.Resolve(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// Source: DatabaseEloquentMorphTest::testMorphManyEagerConstraintsAreProperlyAdded
// and the relation query of one parent.
func TestMorphManyQueryAndEager(t *testing.T) {
	ctx, _, log := mpSetup(t)
	w := mpSeed(ctx, t)

	q := mpPostComments.Query(ctx, &w.post1)
	sql, err := q.ToSQL()
	must(t, err)
	if sql != `select * from "mp_comments" where "mp_comments"."commentable_id" = ? and "mp_comments"."commentable_id" is not null and "mp_comments"."commentable_type" = ?` {
		t.Errorf("sql = %s", sql)
	}
	got, err := mpPostComments.Get(ctx, &w.post1)
	must(t, err)
	// Video 1 shares the id but not the type.
	if b := commentBodies(got); !slices.Equal(b, []string{"p1-a", "p1-b"}) {
		t.Errorf("post 1 comments = %v", b)
	}

	log.reset()
	posts, err := Query[*mpPost](ctx).With("comments", "image").OrderBy("id").Get(ctx)
	must(t, err)
	if log.count() != 3 {
		t.Fatalf("%d queries: %q", log.count(), log.sql)
	}
	if log.sql[1] != `select * from "mp_comments" where "mp_comments"."commentable_id" in (?, ?) and "mp_comments"."commentable_type" = ?` {
		t.Errorf("eager sql = %s", log.sql[1])
	}
	if b := commentBodies(posts[0].Comments); !slices.Equal(b, []string{"p1-a", "p1-b"}) {
		t.Errorf("eager post 1 = %v", b)
	}
	if b := commentBodies(posts[1].Comments); !slices.Equal(b, []string{"p2-a"}) {
		t.Errorf("eager post 2 = %v", b)
	}
	if posts[0].Image == nil || posts[0].Image.URL != "p1.png" || posts[1].Image != nil {
		t.Errorf("images = %v %v", posts[0].Image, posts[1].Image)
	}
	if !RelationLoaded(posts[1], "image") || !RelationLoaded(posts[1], "comments") {
		t.Error("not marked loaded")
	}
	videos, err := Query[*mpVideo](ctx).With("comments").OrderBy("id").Get(ctx)
	must(t, err)
	if b := commentBodies(videos[0].Comments); !slices.Equal(b, []string{"v1-a", "v1-b"}) {
		t.Errorf("video 1 = %v", b)
	}

	// No parent key: no query.
	log.reset()
	empty := []*mpPost{{Title: "unsaved"}}
	must(t, LoadMany(ctx, empty, "comments", "image"))
	if log.count() != 0 || empty[0].Comments == nil || empty[0].Image != nil {
		t.Errorf("unsaved: %d queries, %v", log.count(), empty[0])
	}

	// An unaliased parent cannot use morph relations.
	o := mpOrphan{Name: "o"}
	must(t, Create(ctx, &o))
	var cmv *ClassMorphViolationError
	if _, err := mpOrphanNotes.Get(ctx, &o); !errors.As(err, &cmv) {
		t.Errorf("orphan query err = %v", err)
	}
	if _, err := Query[*mpOrphan](ctx).With("comments").Get(ctx); !errors.As(err, &cmv) {
		t.Errorf("orphan eager err = %v", err)
	}
	if err := relSetForeign(mpOrphanNotes, &o, &mpComment{}); !errors.As(err, &cmv) {
		t.Errorf("orphan setForeign err = %v", err)
	}
}

// Source: MorphOne withDefault (newRelatedInstanceFor sets the morph keys).
func TestMorphOneWithDefault(t *testing.T) {
	ctx, _, _ := mpSetup(t)
	w := mpSeed(ctx, t)
	r := &Relation[*mpPost, *mpImage]{Name: "image", Kind: MorphOne, MorphName: "imageable", WithDefault: true, One: func(m *mpPost) **mpImage { return &m.Image }}
	posts := []*mpPost{&w.post1, &w.post2, {Title: "unsaved"}}
	ptrs := []*mpPost{posts[0], posts[1], posts[2]}
	conn, err := database.Default().Connection()
	must(t, err)
	must(t, r.eagerLoad(ctx, conn, ptrs, r.eagerNode()))
	if posts[0].Image == nil || posts[0].Image.URL != "p1.png" {
		t.Errorf("post 1 image = %v", posts[0].Image)
	}
	if d := posts[1].Image; d == nil || d.ID != 0 || d.ImageableID != w.post2.ID || d.ImageableType != "post" {
		t.Errorf("default = %+v", d)
	}
	if d := posts[2].Image; d == nil || d.ImageableType != "post" {
		t.Errorf("default without key = %+v", d)
	}
}

// Source: MorphOneOrMany::setForeignAttributesForCreate.
func TestMorphSetForeignAndSave(t *testing.T) {
	ctx, _, _ := mpSetup(t)
	w := mpSeed(ctx, t)
	c := mpComment{Body: "new"}
	must(t, mpVideoComments.Resolve())
	must(t, relSetForeign(mpVideoComments, &w.video2, &c))
	if c.CommentableID != w.video2.ID || c.CommentableType != "video" {
		t.Fatalf("comment = %+v", c)
	}
	must(t, Create(ctx, &c))
	got, err := mpVideoComments.Get(ctx, &w.video2)
	must(t, err)
	if b := commentBodies(got); !slices.Equal(b, []string{"v2-a", "new"}) {
		t.Errorf("video 2 comments = %v", b)
	}
}

// Source: DatabaseEloquentMorphToTest / EloquentMorphEagerLoadingTest:
// one query per type.
func TestMorphToEager(t *testing.T) {
	ctx, _, log := mpSetup(t)
	w := mpSeed(ctx, t)
	log.reset()
	comments, err := Query[*mpComment](ctx).With("commentable").OrderBy("id").Get(ctx)
	must(t, err)
	if log.count() != 3 {
		t.Fatalf("%d queries, want 1 + 2: %q", log.count(), log.sql)
	}
	if log.sql[1] != `select * from "mp_posts" where "mp_posts"."id" in (?, ?)` ||
		log.sql[2] != `select * from "mp_videos" where "mp_videos"."id" in (?, ?)` {
		t.Errorf("type queries = %q", log.sql[1:])
	}
	for _, c := range comments {
		switch c.CommentableType {
		case "post":
			p, ok := As[*mpPost](c.Commentable)
			if !ok || p.ID != c.CommentableID || c.Commentable.Type != "post" {
				t.Errorf("%s: commentable = %+v", c.Body, c.Commentable)
			}
			if _, ok := As[*mpVideo](c.Commentable); ok {
				t.Error("post read as video")
			}
		case "video":
			v, ok := As[*mpVideo](c.Commentable)
			if !ok || v.ID != c.CommentableID {
				t.Errorf("%s: commentable = %+v", c.Body, c.Commentable)
			}
		default:
			if c.Commentable != nil || !RelationLoaded(c, "commentable") {
				t.Errorf("orphan comment = %+v", c.Commentable)
			}
		}
	}
	if _, ok := As[*mpPost](nil); ok {
		t.Error("As(nil) ok")
	}
	// Comments of the same post share the model.
	p1, _ := As[*mpPost](comments[0].Commentable)
	p1b, _ := As[*mpPost](comments[2].Commentable)
	if p1 != p1b || p1.ID != w.post1.ID {
		t.Error("post 1 not shared")
	}

	// A type no model is registered for. Creating the comment would touch
	// its unknown owner and fail, as in the source, so touching is off.
	bad := mpComment{Body: "bad", CommentableType: "podcast", CommentableID: 1}
	var ute *UnknownMorphTypeError
	if err := Create(ctx, &bad); !errors.As(err, &ute) {
		t.Errorf("create touching an unknown type = %v", err)
	}
	bad = mpComment{Body: "bad", CommentableType: "podcast", CommentableID: 1}
	must(t, Create(WithoutTouching(ctx), &bad))
	if _, err := Query[*mpComment](ctx).With("commentable").Get(ctx); !errors.As(err, &ute) || ute.Type != "podcast" {
		t.Errorf("unknown type err = %v", err)
	}
}

// Source: MorphTo::morphWith / constrain and nested loads applying to
// every type.
func TestMorphToNestedAndConstrained(t *testing.T) {
	ctx, _, log := mpSetup(t)
	w := mpSeed(ctx, t)
	base := func() *Q[*mpComment] {
		return Query[*mpComment](ctx).WhereNotNull("commentable_id").Where("commentable_type", "!=", "").OrderBy("id")
	}

	// A nested load every type must have: videos have no author.
	var rnf *RelationNotFoundError
	if _, err := base().With("commentable.author").Get(ctx); !errors.As(err, &rnf) || rnf.Relation != "author" {
		t.Errorf("common nested err = %v", err)
	}

	log.reset()
	comments, err := base().With(RelMorph(mpCommentable, MorphTypes{With: map[string][]any{"post": {"author"}}})).Get(ctx)
	must(t, err)
	if log.count() != 4 {
		t.Fatalf("%d queries, want 4: %q", log.count(), log.sql)
	}
	p, _ := As[*mpPost](comments[0].Commentable)
	if p.Author == nil || p.Author.ID != w.user.ID {
		t.Errorf("author = %v", p.Author)
	}

	// Per-type constraints.
	loads := RelMorphConstrain(mpCommentable, map[string]any{
		"video": func(q *Q[*mpVideo]) { q.Where("title", "v2") },
	}).MorphWith(map[string][]any{"post": {"author"}}).MorphWith(map[string][]any{"post": {"comments"}}).
		MorphConstrain(map[string]any{"post": func(q *Q[*mpPost]) { q.Where("title", "p1") }})
	comments, err = base().With(loads).Get(ctx)
	must(t, err)
	for _, c := range comments {
		switch {
		case c.CommentableType == "video" && c.CommentableID == w.video1.ID,
			c.CommentableType == "post" && c.CommentableID == w.post2.ID:
			if c.Commentable != nil {
				t.Errorf("%s: constrained out but loaded", c.Body)
			}
		case c.CommentableType == "post":
			p, _ := As[*mpPost](c.Commentable)
			if p == nil || p.Author == nil || len(p.Comments) != 2 {
				t.Errorf("%s: post = %+v", c.Body, p)
			}
		}
	}

	// RelMorph takes the same per-type loads and constraints in one value.
	combined := RelMorph(mpCommentable, MorphTypes{
		With: map[string][]any{"post": {"author", "comments"}},
		Constrain: map[string]any{
			"video": func(q *Q[*mpVideo]) { q.Where("title", "v2") },
			"post":  func(q *Q[*mpPost]) { q.Where("title", "p1") },
		},
	})
	again, err := base().With(combined).Get(ctx)
	must(t, err)
	for i, c := range again {
		p1, _ := As[*mpPost](comments[i].Commentable)
		p2, _ := As[*mpPost](c.Commentable)
		if (comments[i].Commentable == nil) != (c.Commentable == nil) || (p1 == nil) != (p2 == nil) ||
			p1 != nil && (p2.Author == nil || len(p2.Comments) != len(p1.Comments)) {
			t.Errorf("%s: RelMorph differs from the chained loads", c.Body)
		}
	}

	// Common nested loads through With on the MorphEagerLoad and the
	// string path constraint form.
	comments, err = Query[*mpComment](ctx).Where("commentable_type", "post").With(
		(&MorphEagerLoad[*mpComment]{name: "commentable", rel: mpCommentable}).With("comments"),
		map[string]any{"commentable": MorphTypes{With: map[string][]any{"post": {"author"}}}},
	).Get(ctx)
	must(t, err)
	if p, _ := As[*mpPost](comments[0].Commentable); p == nil || p.Author == nil {
		t.Errorf("string path spec: %+v", comments[0].Commentable)
	}
	comments, err = Query[*mpComment](ctx).Where("commentable_type", "post").
		With(map[string]any{"commentable": &MorphTypes{With: map[string][]any{"post": {"comments"}}}}).Get(ctx)
	must(t, err)
	if p, _ := As[*mpPost](comments[0].Commentable); p == nil || len(p.Comments) == 0 {
		t.Errorf("pointer spec: %+v", comments[0].Commentable)
	}
	if _, err := Query[*mpComment](ctx).With(map[string]any{"commentable": (*MorphTypes)(nil)}).Get(ctx); err != nil {
		t.Errorf("nil spec: %v", err)
	}

	// Constraints of the wrong shape.
	for name, with := range map[string]any{
		"typed constrain": mpCommentable.Constrain(func(*Q[*Morph]) {}),
		"bad type fn":     RelMorphConstrain(mpCommentable, map[string]any{"post": func(*Q[*mpVideo]) {}}),
	} {
		if _, err := base().With(with).Get(ctx); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// Selected columns apply to every type.
	comments, err = base().With("commentable:id,title").Get(ctx)
	must(t, err)
	if p, _ := As[*mpPost](comments[0].Commentable); p == nil || p.Title == "" || p.UserID != 0 {
		t.Errorf("selected columns: %+v", p)
	}
}

// Source: loadMissing through a morphTo (Collection::loadMissing with
// morph relations, loadMorph).
func TestMorphToLoadMissing(t *testing.T) {
	ctx, _, log := mpSetup(t)
	mpSeed(ctx, t)
	comments, err := Query[*mpComment](ctx).Where("commentable_type", "!=", "").OrderBy("id").Get(ctx)
	must(t, err)
	log.reset()
	must(t, LoadMissingMany(ctx, comments, "commentable"))
	if log.count() != 2 {
		t.Fatalf("first load: %d queries", log.count())
	}
	log.reset()
	must(t, LoadMissingMany(ctx, comments, "commentable"))
	if log.count() != 0 {
		t.Errorf("loaded again: %q", log.sql)
	}
	// Nested loads go to the loaded models, per type.
	log.reset()
	must(t, LoadMissingMany(ctx, comments, RelMorph(mpCommentable, MorphTypes{With: map[string][]any{"post": {"author"}, "video": {"comments"}}})))
	if log.count() != 2 {
		t.Errorf("nested: %d queries %q", log.count(), log.sql)
	}
	if p, _ := As[*mpPost](comments[0].Commentable); p == nil || p.Author == nil {
		t.Errorf("nested author missing")
	}
	// A mix of loaded and missing models.
	must(t, UnsetRelation(comments[0], "commentable"))
	log.reset()
	must(t, LoadMissingMany(ctx, comments, "commentable.comments"))
	if comments[0].Commentable == nil || log.count() != 3 {
		t.Errorf("mixed: %d queries %q", log.count(), log.sql)
	}
	// Errors.
	if err := LoadMissingMany(ctx, comments, mpCommentable.Constrain(func(*Q[*Morph]) {})); err == nil {
		t.Error("bad constraint accepted")
	}
	comments[1].Commentable = &Morph{Type: "podcast", Model: &mpPost{}}
	if err := LoadMissingMany(ctx, comments, "commentable.author"); err == nil {
		t.Error("unknown loaded type accepted")
	}
	comments[1].Commentable.Type = "post"
	comments[1].Commentable.Model = "not a post"
	must(t, LoadMissingMany(ctx, comments[1:2], "commentable.author"))
}

// Source: MorphTo::associate / dissociate, $comment->commentable().
func TestMorphToAssociateAndQuery(t *testing.T) {
	ctx, _, _ := mpSetup(t)
	w := mpSeed(ctx, t)
	c := mpComment{Body: "c"}
	must(t, RelAssociateMorph(mpCommentable, &c, &w.video2))
	if c.CommentableType != "video" || c.CommentableID != w.video2.ID || !RelationLoaded(&c, "commentable") {
		t.Fatalf("associated %+v", c)
	}
	if v, ok := As[*mpVideo](c.Commentable); !ok || v.Title != "v2" {
		t.Errorf("field = %+v", c.Commentable)
	}
	must(t, Create(ctx, &c))

	v, ok, err := RelMorphQuery[*mpVideo](ctx, mpCommentable, &c).First(ctx)
	must(t, err)
	if !ok || v.ID != w.video2.ID {
		t.Errorf("RelMorphQuery = %+v %v", v, ok)
	}
	if _, err := RelMorphQuery[*mpPost](ctx, mpCommentable, &c).Get(ctx); err == nil {
		t.Error("wrong type accepted")
	}
	if _, err := RelMorphQuery[*mpOrphan](ctx, mpCommentable, &c).Get(ctx); err == nil {
		t.Error("unaliased type accepted")
	}
	notMorph := &Relation[*mpComment, *Morph]{Name: "x", Kind: BelongsTo, One: func(m *mpComment) **Morph { return &m.Commentable }}
	if _, err := RelMorphQuery[*mpPost](ctx, notMorph, &c).Get(ctx); err == nil {
		t.Error("non-morphTo accepted")
	}
	if _, err := mpCommentable.Get(ctx, &c); err == nil || !strings.Contains(err.Error(), "RelMorphQuery") {
		t.Errorf("morphTo Query err = %v", err)
	}

	must(t, RelDissociateMorph(mpCommentable, &c))
	if c.CommentableType != "" || c.CommentableID != 0 || c.Commentable != nil {
		t.Errorf("dissociated %+v", c)
	}
	must(t, RelAssociateMorph[*mpComment, *mpPost](mpCommentable, &c, nil))
	var cmv *ClassMorphViolationError
	if err := RelAssociateMorph(mpCommentable, &c, &mpOrphan{}); !errors.As(err, &cmv) {
		t.Errorf("orphan associate = %v", err)
	}
	if err := RelAssociateMorph(mpCommentable, &c, &mpUser{}); err != nil {
		t.Errorf("user associate = %v", err)
	}
	other := &Relation[*mpComment, *Morph]{Name: "y", Kind: HasOne, One: func(m *mpComment) **Morph { return &m.Commentable }}
	if err := RelAssociateMorph(other, &c, &w.post1); err == nil {
		t.Error("associate on non-morphTo")
	}
	if err := RelDissociateMorph(other, &c); err == nil {
		t.Error("dissociate on non-morphTo")
	}
}

// Source: $touches through a morphTo (Model::touchOwners).
func TestMorphToTouch(t *testing.T) {
	ctx, clock, _ := mpSetup(t)
	w := mpSeed(ctx, t)
	c, err := Query[*mpComment](ctx).Where("body", "v1-a").FirstOrFail(ctx)
	must(t, err)
	clock.Travel(time.Hour)
	must(t, relTouchMorphTo(ctx, mpCommentable, c, map[touchKey]bool{}))
	v, err := FindOrFail[*mpVideo](ctx, w.video1.ID)
	must(t, err)
	if !v.UpdatedAt.Equal(clock.Now().Truncate(time.Second)) {
		t.Errorf("video not touched: %v", v.UpdatedAt)
	}
	// Loaded: saved fires on the model and its owners are touched.
	saved := 0
	On[*mpVideo](Saved, func(_ context.Context, _ *mpVideo) error { saved++; return nil })
	t.Cleanup(func() { FlushEventListeners[*mpVideo]() })
	must(t, Load(ctx, c, "commentable"))
	clock.Travel(time.Hour)
	must(t, relTouchMorphTo(ctx, mpCommentable, c, map[touchKey]bool{}))
	if saved != 1 {
		t.Errorf("saved fired %d times", saved)
	}
	// No type, unknown type, ignored touches.
	none := mpComment{}
	must(t, relTouchMorphTo(ctx, mpCommentable, &none, nil))
	bad := mpComment{CommentableType: "podcast", CommentableID: 1}
	if err := relTouchMorphTo(ctx, mpCommentable, &bad, nil); err == nil {
		t.Error("unknown type touched")
	}
	noKey := mpComment{CommentableType: "post"}
	must(t, relTouchMorphTo(ctx, mpCommentable, &noKey, nil))
	must(t, relTouchMorphTo(WithoutTouching(ctx), mpCommentable, c, nil))
}

// Source: DatabaseEloquentMorphToManyTest / EloquentMorphToManyTest.
func TestMorphToMany(t *testing.T) {
	ctx, _, log := mpSetup(t)
	w := mpSeed(ctx, t)
	must(t, mpPostTags.Attach(ctx, &w.post1, []any{w.tags[0].ID, w.tags[1].ID}))
	// Video 1 shares post 1's id: its tags must not leak.
	must(t, mpVideoTags.Attach(ctx, &w.video1, w.tags[2].ID))

	q := mpPostTags.Query(ctx, &w.post1)
	sql, err := q.ToSQL()
	must(t, err)
	want := `select "mp_tags".*, "taggables"."taggable_id" as "pivot_taggable_id", "taggables"."mp_tag_id" as "pivot_mp_tag_id", ` +
		`"taggables"."taggable_type" as "pivot_taggable_type", "taggables"."created_at" as "pivot_created_at", "taggables"."updated_at" as "pivot_updated_at" ` +
		`from "mp_tags" inner join "taggables" on "mp_tags"."id" = "taggables"."mp_tag_id" where "taggables"."taggable_type" = ? and "taggables"."taggable_id" = ?`
	if sql != want {
		t.Errorf("sql =\n%s\nwant\n%s", sql, want)
	}
	tags, err := q.Get(ctx)
	must(t, err)
	if n := tagNames(tags); !slices.Equal(n, []string{"go", "php"}) {
		t.Errorf("post 1 tags = %v", n)
	}
	if pv := PivotOf(tags[0]); pv["taggable_type"] != "post" {
		t.Errorf("pivot = %v", pv)
	}

	log.reset()
	posts, err := Query[*mpPost](ctx).With("tags").OrderBy("id").Get(ctx)
	must(t, err)
	if log.count() != 2 || len(posts[0].Tags) != 2 || len(posts[1].Tags) != 0 {
		t.Errorf("eager: %d queries, %v / %v", log.count(), tagNames(posts[0].Tags), tagNames(posts[1].Tags))
	}
	videos, err := Query[*mpVideo](ctx).With("tags").OrderBy("id").Get(ctx)
	must(t, err)
	if n := tagNames(videos[0].Tags); !slices.Equal(n, []string{"sql"}) {
		t.Errorf("video 1 tags = %v", n)
	}

	// The inverse side.
	tagsWith, err := Query[*mpTag](ctx).With("posts", "videos").OrderBy("id").Get(ctx)
	must(t, err)
	if len(tagsWith[0].Posts) != 1 || len(tagsWith[0].Videos) != 0 || len(tagsWith[2].Videos) != 1 || len(tagsWith[2].Posts) != 0 {
		t.Errorf("inverse: %+v", tagsWith)
	}
	got, err := mpTagPosts.Get(ctx, w.tags[1])
	must(t, err)
	if len(got) != 1 || got[0].ID != w.post1.ID {
		t.Errorf("tag php posts = %+v", got)
	}

	// Writes are scoped by the type.
	ch, err := mpPostTags.Sync(ctx, &w.post1, []any{w.tags[1].ID, w.tags[2].ID})
	must(t, err)
	if len(ch.Attached) != 1 || len(ch.Detached) != 1 {
		t.Errorf("sync = %+v", ch)
	}
	ids, err := RelAllRelatedIDs(ctx, mpVideoTags, &w.video1)
	must(t, err)
	if len(ids) != 1 {
		t.Errorf("video tags after post sync = %v", ids)
	}
	n, err := RelUpdateExistingPivot(ctx, mpPostTags, &w.post1, w.tags[2].ID, map[string]any{})
	must(t, err)
	if n != 1 {
		t.Errorf("update existing = %d", n)
	}
	if _, err := RelToggle(ctx, mpPostTags, &w.post1, []any{w.tags[2].ID}); err != nil {
		t.Fatal(err)
	}
	n, err = mpPostTags.Detach(ctx, &w.post1)
	must(t, err)
	if n != 1 {
		t.Errorf("detach all = %d", n)
	}
	if ids, _ := RelAllRelatedIDs(ctx, mpVideoTags, &w.video1); len(ids) != 1 {
		t.Errorf("video tags after post detach = %v", ids)
	}
	must(t, mpTagVideos.Attach(ctx, w.tags[0], w.video2.ID))
	vids, err := mpVideoTags.Get(ctx, &w.video2)
	must(t, err)
	if n := tagNames(vids); !slices.Equal(n, []string{"go"}) {
		t.Errorf("inverse attach = %v", n)
	}

	// A morph pivot whose parent has no alias fails.
	r := &Relation[*mpOrphan, *mpTag]{Name: "tags", Kind: MorphToMany, MorphName: "taggable", Many: func(*mpOrphan) *[]*mpTag { return nil }}
	var cmv *ClassMorphViolationError
	if err := r.Attach(ctx, &mpOrphan{}, 1); !errors.As(err, &cmv) {
		t.Errorf("orphan attach = %v", err)
	}
}

// Source: morphs stored as text (uuidMorphs/string ids) matching integer
// keys, a NULL type, and morphTo's ownerKey.
func TestMorphToTextIDsAndOwnerKey(t *testing.T) {
	ctx, _, log := mpSetup(t)
	w := mpSeed(ctx, t)
	post := "post"
	notes := []*mpNote{
		{SubjectType: &post, SubjectID: "1"},
		{SubjectType: &post, SubjectID: "p2"},
		{SubjectType: nil, SubjectID: ""},
		{SubjectType: &post, SubjectID: "x"},
	}
	for i := range notes {
		must(t, Create(ctx, notes[i]))
	}
	log.reset()
	got, err := Query[*mpNote](ctx).With("subject").OrderBy("id").Get(ctx)
	must(t, err)
	if p, ok := As[*mpPost](got[0].Subject); !ok || p.ID != w.post1.ID {
		t.Errorf("text id 1 = %+v", got[0].Subject)
	}
	if got[1].Subject != nil || got[2].Subject != nil || got[3].Subject != nil || log.count() != 2 {
		t.Errorf("unmatched: %+v %+v %+v (%d queries)", got[1].Subject, got[2].Subject, got[3].Subject, log.count())
	}
	got, err = Query[*mpNote](ctx).With("titled").OrderBy("id").Get(ctx)
	must(t, err)
	if p, ok := As[*mpPost](got[1].Titled); !ok || p.ID != w.post2.ID || got[0].Titled != nil {
		t.Errorf("by title = %+v / %+v", got[1].Titled, got[0].Titled)
	}
	if v, err := RelMorphQuery[*mpPost](ctx, mpNoteTitled, got[1]).Value(ctx, "id"); err != nil || v == nil {
		t.Errorf("RelMorphQuery by title = %v, %v", v, err)
	}
	c := mpNote{}
	must(t, RelAssociateMorph(mpNoteTitled, &c, &w.post1))
	if c.SubjectID != "p1" || c.SubjectType == nil || *c.SubjectType != "post" {
		t.Errorf("associated by title %+v", c)
	}
	must(t, RelDissociateMorph(mpNoteTitled, &c))
	if c.SubjectType != nil || c.SubjectID != "" {
		t.Errorf("dissociated %+v", c)
	}

	// An owner key the type does not have.
	bad := &Relation[*mpNote, *Morph]{Name: "bad", Kind: MorphTo, MorphName: "subject", OwnerKey: "nope", One: func(m *mpNote) **Morph { return &m.Subject }}
	ptrs := []*mpNote{got[0]}
	conn, err := database.Default().Connection()
	must(t, err)
	if err := bad.eagerLoad(ctx, conn, ptrs, bad.eagerNode()); err == nil {
		t.Error("bad owner key loaded")
	}
	if err := RelAssociateMorph(bad, &c, &w.post1); err == nil {
		t.Error("bad owner key associated")
	}
	if err := relTouchMorphTo(ctx, bad, got[0], nil); err == nil {
		t.Error("bad owner key touched")
	}
	if _, err := RelMorphQuery[*mpPost](ctx, bad, got[0]).Get(ctx); err == nil {
		t.Error("bad owner key queried")
	}
}

// The type-erased morph model, for the paths the relations do not reach.
func TestMorphModelInternals(t *testing.T) {
	ctx, _, _ := mpSetup(t)
	w := mpSeed(ctx, t)
	u := &morphOf[*unregistered]{name: "u"}
	if u.modelName() == "" || u.intKeys("") {
		t.Error("unregistered model")
	}
	if _, err := u.keyOf(&unregistered{}, ""); err == nil {
		t.Error("unregistered keyOf")
	}
	if err := u.loadMissing(ctx, nil, []any{&unregistered{}}, []any{"x"}, nil); err == nil {
		t.Error("unregistered loadMissing")
	}
	if _, err := u.load(ctx, nil, "", []any{1}, morphTypeLoad{}); err == nil {
		t.Error("unregistered load")
	}
	if err := u.touch(ctx, nil, "", 1, nil, nil); err == nil {
		t.Error("unregistered touch")
	}
	p := &morphOf[*mpPost]{name: "post"}
	if _, err := p.keyOf(&mpVideo{}, ""); err == nil {
		t.Error("keyOf of another type")
	}
	must(t, p.loadMissing(ctx, nil, []any{"not a post"}, []any{"author"}, nil))
	if err := p.loadMissing(ctx, nil, []any{&w.post1}, []any{"nope"}, nil); err == nil {
		t.Error("bad nested accepted")
	}
	posts := []any{&w.post1}
	must(t, p.loadMissing(ctx, nil, posts, []any{"author"}, nil))
	if w.post1.Author == nil {
		t.Error("author not loaded")
	}
	got, err := p.load(ctx, nil, "", []any{w.post1.ID}, morphTypeLoad{without: []string{"author"}})
	must(t, err)
	if len(got) != 1 {
		t.Errorf("load = %v", got)
	}
	must(t, p.touch(ctx, nil, "", w.post1.ID, nil, nil))
	must(t, p.touch(WithoutTouching(ctx), nil, "", w.post1.ID, nil, nil))
}

// Source: MorphOne latestOfMany / oldestOfMany (CanBeOneOfMany).
func TestMorphOneOfMany(t *testing.T) {
	ctx, _, log := mpSetup(t)
	w := mpSeed(ctx, t)
	var field *mpComment
	latest := &Relation[*mpPost, *mpComment]{Name: "latestComment", Kind: MorphOne, MorphName: "commentable", OfMany: "max",
		One: func(*mpPost) **mpComment { return &field }}
	c, ok, err := latest.First(ctx, &w.post1)
	must(t, err)
	if !ok || c.Body != "p1-b" {
		t.Errorf("latest = %+v %v", c, ok)
	}
	sql, err := latest.Query(ctx, &w.post1).ToSQL()
	must(t, err)
	if !strings.Contains(sql, `group by "mp_comments"."commentable_id", "mp_comments"."commentable_type"`) ||
		!strings.Contains(sql, `"latestComment"."commentable_type" = "mp_comments"."commentable_type"`) {
		t.Errorf("sql = %s", sql)
	}
	oldest := &Relation[*mpVideo, *mpComment]{Name: "oldestComment", Kind: MorphOne, MorphName: "commentable", OfMany: "MIN",
		One: func(*mpVideo) **mpComment { return &field }}
	videos := []*mpVideo{&w.video1, &w.video2}
	ptrs := []*mpVideo{videos[0], videos[1]}
	conn, err := database.Default().Connection()
	must(t, err)
	log.reset()
	must(t, oldest.eagerLoad(ctx, conn, ptrs[:1], oldest.eagerNode()))
	if field == nil || field.Body != "v1-a" || log.count() != 1 {
		t.Errorf("oldest = %+v (%d queries)", field, log.count())
	}
	bad := &Relation[*mpPost, *mpComment]{Name: "x", Kind: MorphMany, MorphName: "commentable", OfMany: "max", Many: func(m *mpPost) *[]*mpComment { return &m.Comments }}
	if err := bad.Resolve(); err == nil {
		t.Error("morphMany one of many accepted")
	}
	badTo := &Relation[*mpComment, *Morph]{Name: "commentable", Kind: MorphTo, OfMany: "max", One: func(m *mpComment) **Morph { return &m.Commentable }}
	if err := badTo.Resolve(); err == nil {
		t.Error("morphTo one of many accepted")
	}
}

// Source: saving a model touches its morphTo owner (HasRelationships::touchOwners).
func TestMorphToTouchOnSave(t *testing.T) {
	ctx, clock, _ := mpSetup(t)
	w := mpSeed(ctx, t)
	c, err := Query[*mpComment](ctx).Where("body", "v1-a").FirstOrFail(ctx)
	must(t, err)
	clock.Travel(time.Hour)
	c.Body = "edited"
	must(t, Save(ctx, c))
	v, err := FindOrFail[*mpVideo](ctx, w.video1.ID)
	must(t, err)
	if !v.UpdatedAt.Equal(clock.Now().Truncate(time.Second)) {
		t.Errorf("video not touched on save: %v", v.UpdatedAt)
	}
	if RelIs(mpCommentable, c, &Morph{}) {
		t.Error("Is on a morphTo relation must be false")
	}
}
