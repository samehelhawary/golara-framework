package strata

import (
	"context"
	"testing"
	"time"
)

// intPost, intDoc and intLog are testPost, testDoc and testLog on their
// own tables for the integration tests.
type (
	intPost testPost
	intDoc  testDoc
	intLog  testLog
)

// MassPrunable prunes the "old" logs, so the integration test runs a
// limited bulk delete.
func (*intLog) MassPrunable(q *Q[*intLog]) *Q[*intLog] { return q.Where("msg", "old") }

func init() {
	pm, _ := MetaOf[*testPost]()
	Register(&Meta[*intPost]{
		Name: "Post", Table: "strata_posts", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		SoftDelete: "deleted_at", Fillable: pm.Fillable, Guarded: pm.Guarded, Columns: pm.Columns,
		Ptr:   func(m *intPost, i int) any { return pm.Ptr((*testPost)(m), i) },
		Value: func(m *intPost, i int) any { return pm.Value((*testPost)(m), i) },
		State: func(m *intPost) *State { return m.StrataState() },
	})
	dm, _ := MetaOf[*testDoc]()
	Register(&Meta[*intDoc]{
		Name: "Doc", Table: "strata_docs", PrimaryKey: "id", KeyType: "string",
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		UniqueIDs: "uuid", UniqueIDColumns: dm.UniqueIDColumns, Columns: dm.Columns,
		Ptr:   func(m *intDoc, i int) any { return dm.Ptr((*testDoc)(m), i) },
		Value: func(m *intDoc, i int) any { return dm.Value((*testDoc)(m), i) },
		State: func(m *intDoc) *State { return m.StrataState() },
	})
	lm, _ := MetaOf[*testLog]()
	Register(&Meta[*intLog]{
		Name: "IntLog", Table: "strata_logs", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true, Columns: lm.Columns,
		Ptr:   func(m *intLog, i int) any { return lm.Ptr((*testLog)(m), i) },
		Value: func(m *intLog, i int) any { return lm.Value((*testLog)(m), i) },
		State: func(m *intLog) *State { return m.StrataState() },
	})
}

// Source: DatabaseEloquentSoftDeletesIntegrationTest, DatabaseEloquentHasUuidsTest,
// DatabaseEloquentMassPrunableTest (on PostgreSQL and MySQL)
func TestIntegrationLifecycle(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			conn := integrationManager(t, driver)
			bg := context.Background()
			ts := "timestamp"
			serial := "bigserial primary key"
			if driver == "mysql" {
				ts = "datetime"
				serial = "bigint unsigned auto_increment primary key"
			}
			for _, s := range []string{
				"drop table if exists strata_posts", "drop table if exists strata_docs", "drop table if exists strata_logs",
				`create table strata_posts (id ` + serial + `, title varchar(100) not null unique, votes bigint not null default 0,
					deleted_at ` + ts + ` null, created_at ` + ts + ` null, updated_at ` + ts + ` null)`,
				`create table strata_docs (id char(36) primary key, ref char(36) not null, name varchar(100) not null,
					created_at ` + ts + ` null, updated_at ` + ts + ` null)`,
				`create table strata_logs (id ` + serial + `, msg varchar(20) not null)`,
			} {
				must(t, conn.Statement(bg, s))
			}
			t.Cleanup(func() {
				for _, tbl := range []string{"strata_posts", "strata_docs", "strata_logs"} {
					_ = conn.Statement(context.Background(), "drop table if exists "+tbl)
				}
			})
			ctx, clock := clockCtx()

			// Soft deletes.
			a, b := intPost{Title: "a"}, intPost{Title: "b"}
			must(t, Create(ctx, &a))
			must(t, Create(ctx, &b))
			clock.Travel(time.Minute)
			must(t, Delete(ctx, &a))
			if n, _ := Query[*intPost](ctx).Count(ctx); n != 1 {
				t.Errorf("visible = %d", n)
			}
			trashed, err := Query[*intPost](ctx).OnlyTrashed().FirstOrFail(ctx)
			must(t, err)
			if trashed.ID != a.ID || trashed.DeletedAt == nil || !trashed.DeletedAt.Equal(clock.Now().Truncate(time.Second)) {
				t.Errorf("trashed = %+v", trashed)
			}
			if n, err := Query[*intPost](ctx).Delete(ctx); err != nil || n != 1 {
				t.Errorf("bulk soft delete = %d, %v", n, err)
			}
			if n, err := Query[*intPost](ctx).Restore(ctx); err != nil || n != 2 {
				t.Errorf("bulk restore = %d, %v", n, err)
			}
			r, err := Query[*intPost](ctx).CreateOrRestore(ctx, map[string]any{"title": "b"}, nil)
			must(t, err)
			if r.ID != b.ID {
				t.Errorf("create or restore = %+v", r)
			}
			must(t, ForceDelete(ctx, &a))
			if n, _ := Query[*intPost](ctx).WithTrashed().Count(ctx); n != 1 {
				t.Errorf("after force delete = %d", n)
			}

			// UUID keys.
			d := intDoc{Name: "doc"}
			must(t, Create(ctx, &d))
			got, err := FindOrFail[*intDoc](ctx, d.ID)
			must(t, err)
			if len(got.ID) != 36 || got.Ref != d.Ref || got.Name != "doc" {
				t.Errorf("doc = %+v", got)
			}

			// Mass pruning with a limited bulk delete.
			for _, msg := range []string{"old", "old", "new", "old"} {
				l := intLog{Msg: msg}
				must(t, Create(ctx, &l))
			}
			if n, err := Prune[*intLog](ctx, PruneOptions{Chunk: 2}); err != nil || n != 3 {
				t.Errorf("mass prune = %d, %v", n, err)
			}
			if n, _ := Query[*intLog](ctx).Count(ctx); n != 1 {
				t.Errorf("logs left = %d", n)
			}
		})
	}
}
