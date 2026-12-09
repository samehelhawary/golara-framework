package sqlserver

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/database/query"
)

// Source: EloquentEagerLoadingLimitTest on SQL Server: the group limit
// Strata uses for eager-load limits (row_number() per partition, with
// "order by (select 0)" when the query has no order).
func TestIntegrationGroupLimit(t *testing.T) {
	c := ssIntegration(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(c.Statement(ctx, "drop table if exists [golara_gl_posts]"))
	must(c.Statement(ctx, "create table [golara_gl_posts] ([id] bigint identity primary key, [user_id] bigint not null)"))
	t.Cleanup(func() { _ = c.Statement(context.Background(), "drop table if exists [golara_gl_posts]") })
	posts := func() *query.Builder { return query.Table(c, "golara_gl_posts") }
	for _, u := range []int{1, 1, 1, 2, 2, 2} {
		must(posts().Insert(ctx, map[string]any{"user_id": u}))
	}

	for _, tc := range []struct {
		name string
		b    *query.Builder
		// want lists the ids per user, in order: rows with the same row
		// number may come in any order, as in the source.
		want map[int64][]int64
	}{
		{"latest", posts().WhereIn("golara_gl_posts.user_id", []any{1, 2}).OrderByDesc("id").GroupLimit(2, "golara_gl_posts.user_id"),
			map[int64][]int64{1: {3, 2}, 2: {6, 5}}},
		{"offset", posts().WhereIn("golara_gl_posts.user_id", []any{1, 2}).OrderByDesc("id").Offset(1).GroupLimit(2, "golara_gl_posts.user_id"),
			map[int64][]int64{1: {2, 1}, 2: {5, 4}}},
		{"unordered", posts().GroupLimit(1, "golara_gl_posts.user_id"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := tc.b.Get(ctx)
			must(err)
			if tc.want == nil {
				if len(rows) != 2 {
					t.Fatalf("rows = %+v", rows)
				}
				return
			}
			got := map[int64][]int64{}
			for _, r := range rows {
				user, _ := r.Value("user_id").(int64)
				id, _ := r.Value("id").(int64)
				got[user] = append(got[user], id)
				if _, ok := r.Get("laravel_row"); ok {
					t.Fatalf("laravel_row kept: %+v", r)
				}
			}
			for user, ids := range tc.want {
				if len(got[user]) != len(ids) || got[user][0] != ids[0] || got[user][1] != ids[1] {
					t.Fatalf("user %d ids = %v, want %v", user, got[user], ids)
				}
			}
		})
	}
}
