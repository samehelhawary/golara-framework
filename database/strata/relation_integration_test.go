package strata

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Source: tests/Integration/Database/EloquentEagerLoadingTest and the
// touching tests, on PostgreSQL and MySQL.
func TestIntegrationRelations(t *testing.T) {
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
				"rl_users":    id + ", name varchar(100) not null, " + ts,
				"rl_posts":    id + ", user_id bigint null, title varchar(100) not null, published boolean not null default false, " + ts,
				"rl_comments": id + ", post_id bigint null, body varchar(100) not null, " + ts,
				"rl_profiles": id + ", user_id bigint null unique, bio varchar(100) not null",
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
			rlSeed(ctx, t, 3, 4, 2)

			var queries []string
			conn.Listen(func(_ context.Context, e database.QueryExecuted) { queries = append(queries, e.SQL) })
			users, err := Query[rlUser](ctx).With("posts.comments.post", "profile").OrderBy("id").Get(ctx)
			must(t, err)
			if len(queries) != 5 {
				t.Fatalf("%d queries: %q", len(queries), queries)
			}
			for _, u := range users {
				if len(u.Posts) != 4 || len(u.Posts[3].Comments) != 2 || u.Posts[3].Comments[1].Post.ID != u.Posts[3].ID {
					t.Fatalf("user %s: %+v", u.Name, u.Posts)
				}
			}

			// Writes through relations, a unique violation resolved by
			// CreateOrFirst, and touches.
			u := users[0]
			p1, err := RelCreateOrFirst(ctx, rlUserRel.Profile, &u, map[string]any{"bio": "b"}, nil)
			must(t, err)
			p2, err := RelCreateOrFirst(ctx, rlUserRel.Profile, &u, map[string]any{"bio": "b"}, nil)
			must(t, err)
			if p1.ID != p2.ID {
				t.Errorf("create or first: %d / %d", p1.ID, p2.ID)
			}
			clock.Travel(time.Hour)
			c := u.Posts[0].Comments[0]
			c.Body = "edited"
			queries = nil
			must(t, Save(ctx, &c))
			if len(queries) != 3 || !strings.HasPrefix(queries[2], "update") {
				t.Errorf("touch queries %q", queries)
			}
			fresh, err := FindOrFail[rlUser](ctx, u.ID)
			must(t, err)
			if !fresh.UpdatedAt.Equal(clock.Now()) {
				t.Errorf("user updated_at %v, want %v", fresh.UpdatedAt, clock.Now())
			}
		})
	}
}
