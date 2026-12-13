package factory_test

import (
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata/factory"
)

// A child factory's own parent for the relation the children are created
// through is not created: the children get the parent of Has, as in the
// source, where the foreign key state replaces the for() resolver.
func TestChildrenSkipTheirOwnParentForTheRelation(t *testing.T) {
	ctx, conn := setup(t)
	posts := postFactory.Count(3).For(factory.Parent(fPostRel.Author, userFactory))
	u, err := userFactory.Has(factory.Children(fUserRel.Posts, posts)).CreateOne(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_users"); n != 1 {
		t.Fatalf("users %d, want 1 (no stray parent)", n)
	}
	if n := count(t, conn, "select count(*) from f_posts where user_id = "+itoa(u.ID)); n != 3 {
		t.Fatalf("posts of the user %d", n)
	}

	// The same for a morph parent.
	comments := commentFactory.Count(2).For(factory.MorphParent[*fComment, *fPost](fCommentRel.Commentable, postFactory))
	before := count(t, conn, "select count(*) from f_posts")
	_, err = postFactory.For(factory.Parent(fPostRel.Author, u)).Has(factory.Children(fPostRel.Comments, comments)).CreateOne(ctx)
	must(t, err)
	if n := count(t, conn, "select count(*) from f_posts"); n != before+1 {
		t.Fatalf("posts %d, want %d (no stray morph parent)", n, before+1)
	}
}
