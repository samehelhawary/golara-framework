package schema

import (
	"context"
	"path/filepath"
	"testing"
)

// Dropping all tables of a database file is seen by every pooled
// connection: tables can be created again on any of them.
func TestSQLiteDropAllTablesAcrossPooledConnections(t *testing.T) {
	ctx := context.Background()
	must := liteMust(t)
	path := filepath.Join(t.TempDir(), "pool.sqlite")
	liteOK(t, liteRealBuilder(t, "", nil).CreateDatabase(ctx, path))
	b := liteRealBuilder(t, "", map[string]any{"database": path, "foreign_key_constraints": true})
	conn := b.Connection()

	warm := func() {
		// Hold one connection in a transaction while reading on another,
		// so the pool keeps two connections that know the schema.
		liteOK(t, conn.Transaction(ctx, func(tctx context.Context) error {
			if _, err := conn.Scalar(tctx, "select count(*) from sqlite_master"); err != nil {
				return err
			}
			_, err := conn.Scalar(context.Background(), "select count(*) from sqlite_master")
			return err
		}))
	}
	for round := range 3 {
		liteOK(t, b.Create(ctx, "parents", func(t *Blueprint) { t.ID() }))
		liteOK(t, b.Create(ctx, "children", func(t *Blueprint) { t.ID(); t.ForeignID("parent_id").Constrained("parents") }))
		liteExec(t, conn, `insert into "parents" ("id") values (1)`)
		liteExec(t, conn, `insert into "children" ("parent_id") values (1)`)
		warm()
		liteOK(t, b.DropAllTables(ctx))
		for range 4 {
			if must(b.HasTable(ctx, "parents")) || must(b.HasTable(ctx, "children")) {
				t.Fatalf("round %d: tables still listed after DropAllTables", round)
			}
			warm()
		}
	}
}

// The same for an in-memory database.
func TestSQLiteDropAllTablesInMemoryAcrossPooledConnections(t *testing.T) {
	ctx := context.Background()
	must := liteMust(t)
	b := liteRealBuilder(t, "", map[string]any{"foreign_key_constraints": true})
	for round := range 3 {
		liteOK(t, b.Create(ctx, "parents", func(t *Blueprint) { t.ID() }))
		liteOK(t, b.Create(ctx, "children", func(t *Blueprint) { t.ID(); t.ForeignID("parent_id").Constrained("parents") }))
		liteExec(t, b.Connection(), `insert into "parents" ("id") values (1)`)
		liteExec(t, b.Connection(), `insert into "children" ("parent_id") values (1)`)
		liteOK(t, b.DropAllTables(ctx))
		if must(b.HasTable(ctx, "parents")) || must(b.HasTable(ctx, "children")) {
			t.Fatalf("round %d: tables still listed", round)
		}
		// The connection's own schema cache forgot them too.
		liteExec(t, b.Connection(), `create table "children" ("id" integer)`)
		liteExec(t, b.Connection(), `drop table "children"`)
	}
}
