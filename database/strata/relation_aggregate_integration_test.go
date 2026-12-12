package strata

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Source: tests/Integration/Database/EloquentWhereHasTest,
// EloquentWithCountTest and EloquentWhereHasMorphTest, on PostgreSQL and
// MySQL.
func TestIntegrationRelationQueries(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			conn := integrationManager(t, driver)
			clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
			ctx := chrono.WithClock(context.Background(), clock)
			id, ts := "id bigserial primary key", "created_at timestamp null, updated_at timestamp null"
			if driver == "mysql" {
				id = "id bigint unsigned auto_increment primary key"
			}
			tables := map[string]string{
				"rl_users":           id + ", name varchar(100) not null, " + ts,
				"rl_posts":           id + ", user_id bigint null, title varchar(100) not null, published boolean not null default false, " + ts,
				"rl_comments":        id + ", post_id bigint null, body varchar(100) not null, " + ts,
				"rl_profiles":        id + ", user_id bigint null unique, bio varchar(100) not null",
				"self_related_stubs": id + ", parent_id bigint null, name varchar(100) not null",
			}
			for name, cols := range tables {
				must(t, conn.Statement(ctx, "drop table if exists "+name))
				must(t, conn.Statement(ctx, "create table "+name+" ("+cols+")"))
			}
			t.Cleanup(func() {
				for name := range tables {
					_ = conn.Statement(context.Background(), "drop table if exists "+name)
				}
			})
			agSeed(ctx, t)
			var queries []string
			conn.Listen(func(_ context.Context, e database.QueryExecuted) { queries = append(queries, e.SQL) })

			got, err := Query[*rlUser](ctx).HasCount("posts", ">=", 2).OrWhereDoesntHave("posts.comments").OrderBy("id").Get(ctx)
			must(t, err)
			if !slices.Equal(userNames(got), []string{"u1", "u2", "u3"}) {
				t.Fatalf("users %v", userNames(got))
			}
			got, err = Query[*rlUser](ctx).WhereRelation("posts", "published", true).WhereHas("profile").Get(ctx)
			must(t, err)
			if !slices.Equal(userNames(got), []string{"u1"}) {
				t.Fatalf("published with profile %v", userNames(got))
			}

			queries = nil
			users, err := Query[*agUser](ctx).WithCount("posts").WithSum("posts", "id").WithAvg("posts", "id").
				WithExists("profile").OrderBy("id").Get(ctx)
			must(t, err)
			if len(queries) != 1 {
				t.Fatalf("%d queries", len(queries))
			}
			if users[0].PostsCount != 3 || users[1].PostsCount != 1 || users[2].PostsCount != 0 {
				t.Fatalf("posts_count %+v", users)
			}
			if n, ok := AggregateInt(users[0], "posts_sum_id"); !ok || n != 6 {
				t.Fatalf("posts_sum_id %d %v", n, ok)
			}
			if f, ok := AggregateFloat(users[0], "posts_avg_id"); !ok || f != 2 {
				t.Fatalf("posts_avg_id %v %v", f, ok)
			}
			if b, ok := AggregateBool(users[0], "profile_exists"); !ok || !b {
				t.Fatalf("profile_exists %v %v", b, ok)
			}
			if b, ok := AggregateBool(users[1], "profile_exists"); !ok || b {
				t.Fatalf("profile_exists u2 %v %v", b, ok)
			}

			fresh, err := Query[*agUser](ctx).OrderBy("id").Get(ctx)
			must(t, err)
			queries = nil
			must(t, LoadCountMany(ctx, fresh, "posts", "profile"))
			if len(queries) != 1 || fresh[0].PostsCount != 3 {
				t.Fatalf("load count: %d queries, %+v", len(queries), fresh[0])
			}

			one := int64(1)
			for _, m := range []*ebSelf{{Name: "root"}, {Name: "a", ParentID: &one}, {Name: "b", ParentID: &one}} {
				must(t, Create(Unguarded(ctx), m))
			}
			roots, err := Query[*ebSelf](ctx).WithCount("childFoos").DoesntHave("parentFoo").Get(ctx)
			must(t, err)
			if n, _ := AggregateInt(roots[0], "child_foos_count"); len(roots) != 1 || n != 2 {
				t.Fatalf("roots %+v", roots)
			}

			mctx, _, _ := mpPrepare(t, conn, driver)
			mpSeed(mctx, t)
			if _, err := Query[*mpComment](mctx).WhereHasMorph("commentable", []string{"post", "video"}, func(any) {}).Get(mctx); err == nil {
				t.Fatal("bad morph constraint")
			}
			comments, err := Query[*mpComment](mctx).WhereMorphRelation("commentable", []string{"post", "video"}, "title", "v1").Get(mctx)
			must(t, err)
			if len(comments) != 2 {
				t.Fatalf("v1 comments %+v", comments)
			}
			comments, err = Query[*mpComment](mctx).With(RelMorph(mpCommentable, MorphTypes{Count: map[string][]any{"post": {"comments"}}})).
				WhereNotMorphedTo("commentable", "video").OrderBy("id").Get(mctx)
			must(t, err)
			p, _ := As[*mpPost](comments[0].Commentable)
			if n, _ := AggregateInt(p, "comments_count"); n != 2 {
				t.Fatalf("post comments_count %d", n)
			}
		})
	}
}
