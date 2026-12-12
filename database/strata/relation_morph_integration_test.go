package strata

import (
	"slices"
	"testing"
)

// Source: EloquentMorphEagerLoadingTest, EloquentMorphManyTest,
// EloquentMorphToManyTest (integration): the morph relations on
// PostgreSQL and MySQL.
func TestIntegrationMorphRelations(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			conn := integrationManager(t, driver)
			ctx, _, log := mpPrepare(t, conn, driver)
			w := mpSeed(ctx, t)

			posts, err := Query[*mpPost](ctx).With("comments", "image").OrderBy("id").Get(ctx)
			must(t, err)
			if b := commentBodies(posts[0].Comments); !slices.Equal(b, []string{"p1-a", "p1-b"}) || posts[0].Image == nil {
				t.Errorf("morphMany/morphOne: %v %v", b, posts[0].Image)
			}

			log.reset()
			comments, err := Query[*mpComment](ctx).Where("commentable_type", "!=", "").
				With(RelMorph(mpCommentable, MorphTypes{With: map[string][]any{"post": {"author"}}})).OrderBy("id").Get(ctx)
			must(t, err)
			if log.count() != 4 {
				t.Errorf("morphTo eager: %d queries %q", log.count(), log.sql)
			}
			if p, ok := As[*mpPost](comments[0].Commentable); !ok || p.Author == nil {
				t.Errorf("morphTo post = %+v", comments[0].Commentable)
			}
			if v, ok := As[*mpVideo](comments[1].Commentable); !ok || v.ID != w.video1.ID {
				t.Errorf("morphTo video = %+v", comments[1].Commentable)
			}

			must(t, mpPostTags.Attach(ctx, &w.post1, []any{w.tags[0].ID, w.tags[1].ID}))
			must(t, mpVideoTags.Attach(ctx, &w.video1, w.tags[2].ID))
			ch, err := mpPostTags.Sync(ctx, &w.post1, []any{w.tags[1].ID, w.tags[2].ID})
			must(t, err)
			if len(ch.Attached) != 1 || len(ch.Detached) != 1 {
				t.Errorf("sync = %+v", ch)
			}
			tags, err := Query[*mpTag](ctx).With("posts", "videos").OrderBy("id").Get(ctx)
			must(t, err)
			if len(tags[0].Posts) != 0 || len(tags[1].Posts) != 1 || len(tags[2].Posts) != 1 || len(tags[2].Videos) != 1 {
				t.Errorf("morphedByMany: %d %d %d %d", len(tags[0].Posts), len(tags[1].Posts), len(tags[2].Posts), len(tags[2].Videos))
			}
			got, err := mpPostTags.Get(ctx, &w.post1)
			must(t, err)
			if n := tagNames(got); !slices.Equal(n, []string{"php", "sql"}) || PivotOf(got[0])["taggable_type"] != "post" {
				t.Errorf("morphToMany = %v %v", n, PivotOf(got[0]))
			}
			n, err := mpPostTags.Detach(ctx, &w.post1)
			must(t, err)
			if ids, _ := RelAllRelatedIDs(ctx, mpVideoTags, &w.video1); n != 2 || len(ids) != 1 {
				t.Errorf("detach %d, video tags %v", n, ids)
			}
		})
	}
}
