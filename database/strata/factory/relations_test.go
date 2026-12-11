package factory_test

import (
	"context"
	"errors"
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/database/strata/factory"
)

func TestHasChildren(t *testing.T) {
	ctx, conn := setup(t)
	var parents []any
	posts := postFactory.Count(3).AfterCreating(func(ctx context.Context, p *fPost) error {
		parents = append(parents, factory.ParentOf(ctx))
		return nil
	})
	us, err := userFactory.Count(2).
		Has(factory.Children(fUserRel.Posts, posts)).
		Has(factory.Children(fUserRel.Profile, profileFactory)).
		Create(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_posts"); n != 6 {
		t.Fatalf("posts %d", n)
	}
	for _, u := range us {
		if n := count(t, conn, "select count(*) from f_posts where user_id = "+itoa(u.ID)); n != 3 {
			t.Fatalf("user %d has %d posts", u.ID, n)
		}
		if n := count(t, conn, "select count(*) from f_profiles where user_id = "+itoa(u.ID)); n != 1 {
			t.Fatalf("user %d has %d profiles", u.ID, n)
		}
	}
	if len(parents) != 6 {
		t.Fatalf("parents %d", len(parents))
	}
	if p, ok := parents[0].(*fUser); !ok || p.ID != us[0].ID {
		t.Fatalf("parent %v", parents[0])
	}

	// Nested: users with posts with morph comments.
	_, err = userFactory.Has(factory.Children(fUserRel.Posts,
		postFactory.Count(2).Has(factory.Children(fPostRel.Comments, commentFactory.Count(2))))).Create(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_comments where commentable_type = 'post'"); n != 4 {
		t.Fatalf("comments %d", n)
	}

	// Make does not create children.
	_, err = userFactory.Has(factory.Children(fUserRel.Posts, posts)).Make(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_posts"); n != 8 {
		t.Fatalf("make created posts: %d", n)
	}
}

func TestHasBelongsToManyAndAttached(t *testing.T) {
	ctx, conn := setup(t)
	u, err := userFactory.Has(factory.Children(fUserRel.Roles, roleFactory.Count(2))).CreateOne(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_role_user where user_id = "+itoa(u.ID)); n != 2 {
		t.Fatalf("attached %d", n)
	}

	_, err = userFactory.Has(factory.Attached(fUserRel.Roles, roleFactory.Count(2), map[string]any{"active": 1})).Create(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_role_user where active = 1"); n != 2 {
		t.Fatalf("pivot map %d", n)
	}

	_, err = userFactory.Has(factory.Attached(fUserRel.Roles, roleFactory,
		[]map[string]any{{"active": 7}, {"active": 8}, {"active": 9}})).Create(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_role_user where active in (7, 8, 9)"); n != 3 {
		t.Fatalf("pivot sequence %d", n)
	}

	roles, err := roleFactory.Count(2).Create(ctx)
	must(t, err)
	_, err = userFactory.Count(2).Has(factory.Attached(fUserRel.Roles, roles, func(u *fUser) map[string]any {
		return map[string]any{"active": 50 + u.ID}
	})).Create(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_role_user where active > 50 and role_id in ("+itoa(roles[0].ID)+","+itoa(roles[1].ID)+")"); n != 4 {
		t.Fatalf("existing models %d", n)
	}
	for _, src := range []any{roles[0], roles[0], []*fRole{roles[0]}} {
		_, err = userFactory.Has(factory.Attached(fUserRel.Roles, src, nil)).Create(ctx)
		must(t, err)
	}
	if n := count(t, conn, "select count(*) from f_role_user where role_id = "+itoa(roles[0].ID)); n != 5 {
		t.Fatalf("roles[0] attached %d", n)
	}

	for name, c := range map[string]factory.Child[*fUser]{
		"bad source": factory.Attached(fUserRel.Roles, 42),
		"bad pivot":  factory.Attached(fUserRel.Roles, roleFactory, 42),
		"bad kind":   factory.Children(fUserRel.Roles, roleFactory.State("nope")),
		"hasMany":    factory.Attached(&strata.Relation[*fUser, *fRole]{Name: "x", Kind: strata.HasMany}, roleFactory),
	} {
		if _, err := userFactory.Has(c).Create(ctx); err == nil {
			t.Fatalf("%s: no error", name)
		}
	}
	bt := &strata.Relation[*fUser, *fPost]{Name: "owner", Kind: strata.BelongsTo, ForeignKey: "id", One: func(*fUser) **fPost { return nil }}
	if _, err := userFactory.Has(factory.Children(bt, postFactory)).Create(ctx); err == nil {
		t.Fatal("children through belongsTo")
	}
	if _, err := userFactory.Has(factory.Attached(fUserRel.Roles, roleFactory.State("nope"))).Create(ctx); err == nil {
		t.Fatal("attached factory error")
	}
	if _, err := userFactory.Has(factory.Children(fUserRel.Posts, postFactory.State("nope"))).Create(ctx); err == nil {
		t.Fatal("children factory error")
	}
}

func TestForParent(t *testing.T) {
	ctx, conn := setup(t)
	ps, err := postFactory.Count(3).For(factory.Parent(fPostRel.Author, userFactory.State("admin"))).Create(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_users where role = 'admin'"); n != 1 {
		t.Fatalf("parents created %d", n)
	}
	if ps[0].UserID == 0 || ps[0].UserID != ps[2].UserID {
		t.Fatalf("shared parent %d %d", ps[0].UserID, ps[2].UserID)
	}

	owner, err := userFactory.CreateOne(ctx)
	must(t, err)
	p, err := postFactory.For(factory.Parent(fPostRel.Author, userFactory)).For(factory.Parent(fPostRel.Author, owner)).CreateOne(ctx)
	must(t, err)
	if p.UserID != owner.ID {
		t.Fatal("last parent of a relation wins")
	}
	p, err = postFactory.For(factory.Parent(fPostRel.Author, owner)).CreateOne(ctx, map[string]any{"user_id": int64(999)})
	must(t, err)
	if p.UserID != 999 {
		t.Fatalf("state overrides parent: %d", p.UserID)
	}

	// Make still creates the parent, as in the source.
	before := count(t, conn, "select count(*) from f_users")
	made, err := postFactory.For(factory.Parent(fPostRel.Author, userFactory)).MakeOne(ctx)
	must(t, err)
	if made.ID != 0 || made.UserID == 0 || count(t, conn, "select count(*) from f_users") != before+1 {
		t.Fatal("make with parent")
	}

	for name, o := range map[string]factory.Owner[*fPost]{
		"bad source":    factory.Parent(fPostRel.Author, 42),
		"factory error": factory.Parent(fPostRel.Author, userFactory.State("nope")),
		"not belongsTo": factory.Parent(&strata.Relation[*fPost, *fUser]{Name: "x", Kind: strata.HasOne, One: func(*fPost) **fUser { return nil }}, userFactory),
		"bad relation":  factory.Parent(&strata.Relation[*fPost, *fUser]{Name: "x"}, userFactory),
		"nil factory":   factory.Parent(fPostRel.Author, (*factory.Factory[*fUser])(nil)),
	} {
		if _, err := postFactory.For(o).MakeOne(ctx); err == nil {
			t.Fatalf("%s: no error", name)
		}
	}
}

func TestRecycle(t *testing.T) {
	ctx, conn := setup(t)
	users, err := userFactory.Count(2).Create(ctx)
	must(t, err)
	before := count(t, conn, "select count(*) from f_users")
	for _, rec := range []any{users, []*fUser{users[0]}, users[1], users[0]} {
		ps, err := postFactory.Count(3).Recycle(rec).For(factory.Parent(fPostRel.Author, userFactory)).Create(ctx)
		must(t, err)
		if ps[0].UserID != users[0].ID && ps[0].UserID != users[1].ID {
			t.Fatalf("recycled %d", ps[0].UserID)
		}
	}
	// Recycled models reach the factories of children.
	_, err = userFactory.Recycle(users).Has(factory.Children(fUserRel.Posts,
		postFactory.Has(factory.Children(fPostRel.Comments, commentFactory)))).Create(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_users"); n != before+1 {
		t.Fatalf("users %d, want %d", n, before+1)
	}
	// Recycle of another type is ignored.
	_, err = postFactory.Recycle(fRole{}).For(factory.Parent(fPostRel.Author, userFactory)).Create(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_users"); n != before+2 {
		t.Fatalf("users %d, want %d", n, before+2)
	}
}

func TestMorphParent(t *testing.T) {
	ctx, conn := setup(t)
	owner, err := userFactory.CreateOne(ctx)
	must(t, err)
	posts := postFactory.For(factory.Parent(fPostRel.Author, owner))
	cs, err := commentFactory.Count(2).For(factory.MorphParent[*fComment, *fPost](fCommentRel.Commentable, posts)).Create(ctx)
	must(t, err)
	if cs[0].CommentableType != "post" || cs[0].CommentableID == 0 || cs[0].CommentableID != cs[1].CommentableID {
		t.Fatalf("morph parent %+v", cs[0])
	}
	if n := count(t, conn, "select count(*) from f_posts"); n != 1 {
		t.Fatalf("posts %d", n)
	}
	p, err := posts.CreateOne(ctx)
	must(t, err)
	for _, src := range []any{p, p} {
		c, err := commentFactory.For(factory.MorphParent[*fComment, *fPost](fCommentRel.Commentable, src)).MakeOne(ctx)
		must(t, err)
		if c.CommentableID != p.ID {
			t.Fatalf("morph model %d", c.CommentableID)
		}
	}
	if _, err := commentFactory.For(factory.MorphParent[*fComment, *fPost](fCommentRel.Commentable, 42)).MakeOne(ctx); err == nil {
		t.Fatal("bad morph source")
	}
	if _, err := commentFactory.For(factory.MorphParent[*fComment, *fRole](fCommentRel.Commentable, roleFactory)).Create(ctx); err == nil {
		t.Fatal("morph parent without alias")
	}
}

func TestConnection(t *testing.T) {
	ctx, _ := setup(t)
	if _, err := userFactory.Connection("missing").CreateOne(ctx); err == nil {
		t.Fatal("unknown connection")
	}
	u, err := userFactory.Connection("sqlite").CreateOne(ctx)
	must(t, err)
	if u.ID == 0 {
		t.Fatal("named connection")
	}
	boom := errors.New("boom")
	if _, err := userFactory.Has(factory.Children(fUserRel.Posts, postFactory.AfterCreating(func(context.Context, *fPost) error { return boom }))).Create(ctx); !errors.Is(err, boom) {
		t.Fatalf("child hook error %v", err)
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
