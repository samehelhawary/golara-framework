package migrate

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func newRepo(t *testing.T) *Repository {
	t.Helper()
	r := NewRepository(testDB(t), "")
	if err := r.CreateRepository(context.Background()); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCreateRepositoryCreatesProperDatabaseTable(t *testing.T) {
	// Source: DatabaseMigrationRepositoryTest::testCreateRepositoryCreatesProperDatabaseTable
	r := newRepo(t)
	ctx := context.Background()
	eq(t, r.Table(), "migrations")
	ok, err := r.RepositoryExists(ctx)
	mustNil(t, err)
	eq(t, ok, true)
	conn, err := r.Connection()
	mustNil(t, err)
	cols, err := schema.For(conn).GetColumnListing(ctx, "migrations")
	mustNil(t, err)
	eqSlice(t, cols, []string{"id", "migration", "batch"})
	mustNil(t, r.DeleteRepository(ctx))
	ok, err = r.RepositoryExists(ctx)
	mustNil(t, err)
	eq(t, ok, false)
}

func TestGetRanAndBatches(t *testing.T) {
	// Source: DatabaseMigrationRepositoryTest::testGetRanMigrationsListMigrationsByPackage,
	// testGetLastMigrationsGetsAllMigrationsWithTheLatestBatchNumber,
	// testGetNextBatchNumberReturnsLastBatchNumberPlusOne, testGetLastBatchNumberReturnsMaxBatch
	r := newRepo(t)
	ctx := context.Background()
	n, err := r.GetLastBatchNumber(ctx)
	mustNil(t, err)
	eq(t, n, 0)
	mustNil(t, r.Log(ctx, "b", 1))
	mustNil(t, r.Log(ctx, "a", 1))
	mustNil(t, r.Log(ctx, "c", 2))
	mustNil(t, r.Log(ctx, "d", 2))

	ran, err := r.GetRan(ctx)
	mustNil(t, err)
	eqSlice(t, ran, []string{"a", "b", "c", "d"})

	last, err := r.GetLast(ctx)
	mustNil(t, err)
	eqSlice(t, last, []Ran{{"d", 2}, {"c", 2}})

	n, err = r.GetLastBatchNumber(ctx)
	mustNil(t, err)
	eq(t, n, 2)
	n, err = r.GetNextBatchNumber(ctx)
	mustNil(t, err)
	eq(t, n, 3)

	steps, err := r.GetMigrations(ctx, 3)
	mustNil(t, err)
	eqSlice(t, steps, []Ran{{"d", 2}, {"c", 2}, {"b", 1}})

	byBatch, err := r.GetMigrationsByBatch(ctx, 1)
	mustNil(t, err)
	eqSlice(t, byBatch, []Ran{{"b", 1}, {"a", 1}})

	batches, err := r.GetMigrationBatches(ctx)
	mustNil(t, err)
	eq(t, len(batches), 4)
	eq(t, batches["c"], 2)
}

func TestLogAndDelete(t *testing.T) {
	// Source: DatabaseMigrationRepositoryTest::testLogMethodInsertsRecordIntoMigrationTable,
	// testDeleteMethodRemovesAMigrationFromTheTable
	r := newRepo(t)
	ctx := context.Background()
	mustNil(t, r.Log(ctx, "bar", 1))
	conn, _ := r.Connection()
	rows, err := query.Table(conn, "migrations").Get(ctx)
	mustNil(t, err)
	eq(t, len(rows), 1)
	eq(t, toString(rows[0].Value("migration")), "bar")
	eq(t, toInt(rows[0].Value("batch")), 1)
	mustNil(t, r.Delete(ctx, "bar"))
	ran, err := r.GetRan(ctx)
	mustNil(t, err)
	eq(t, len(ran), 0)
}

func TestRepositoryCompatibleWithSourceTable(t *testing.T) {
	// A migrations table created by the PHP source framework is honoured.
	db := testDB(t)
	ctx := context.Background()
	conn, _ := db.Connection()
	mustNil(t, conn.Statement(ctx, `create table "migrations" ("id" integer primary key autoincrement not null, "migration" varchar not null, "batch" integer not null)`))
	mustNil(t, conn.Statement(ctx, `insert into "migrations" ("migration", "batch") values ('2016_01_01_000000_create_users_table', 1)`))
	m := New(usersRegistry(), NewRepository(db, ""), db)
	mustNil(t, conn.Statement(ctx, `create table "users" ("id" integer primary key autoincrement not null, "email" varchar not null)`))
	ran, err := m.Run(ctx, RunOptions{})
	mustNil(t, err)
	eqSlice(t, ran, []string{"2016_01_01_100000_create_password_resets_table"})
	n, _ := m.Repository().GetLastBatchNumber(ctx)
	eq(t, n, 2)
}

func TestRepositorySourceAndErrors(t *testing.T) {
	db := testDB(t)
	r := NewRepository(db, "custom")
	eq(t, r.Table(), "custom")
	r.SetSource("other")
	eq(t, r.Source(), "other")
	c, err := r.Connection()
	mustNil(t, err)
	eq(t, c.Name(), "other")

	r.SetSource("missing")
	ctx := context.Background()
	for name, fn := range map[string]func() error{
		"GetRan":               func() error { _, err := r.GetRan(ctx); return err },
		"GetMigrations":        func() error { _, err := r.GetMigrations(ctx, 1); return err },
		"GetMigrationsByBatch": func() error { _, err := r.GetMigrationsByBatch(ctx, 1); return err },
		"GetLast":              func() error { _, err := r.GetLast(ctx); return err },
		"GetMigrationBatches":  func() error { _, err := r.GetMigrationBatches(ctx); return err },
		"Log":                  func() error { return r.Log(ctx, "x", 1) },
		"Delete":               func() error { return r.Delete(ctx, "x") },
		"GetLastBatchNumber":   func() error { _, err := r.GetLastBatchNumber(ctx); return err },
		"CreateRepository":     func() error { return r.CreateRepository(ctx) },
		"RepositoryExists":     func() error { _, err := r.RepositoryExists(ctx); return err },
		"DeleteRepository":     func() error { return r.DeleteRepository(ctx) },
	} {
		if fn() == nil {
			t.Errorf("%s on an unknown connection succeeded", name)
		}
	}

	// Queries on a missing table fail too.
	r.SetSource("")
	if _, err := r.GetMigrationBatches(ctx); err == nil {
		t.Error("GetMigrationBatches without a table succeeded")
	}
	if _, err := r.GetLast(ctx); err == nil {
		t.Error("GetLast without a table succeeded")
	}
	if _, err := r.GetRan(ctx); err == nil {
		t.Error("GetRan without a table succeeded")
	}
}

func TestConversions(t *testing.T) {
	eq(t, toString([]byte("a")), "a")
	eq(t, toString(nil), "")
	eq(t, toString(12), "12")
	eq(t, toInt(int64(1)), 1)
	eq(t, toInt(2), 2)
	eq(t, toInt(int32(3)), 3)
	eq(t, toInt(uint64(4)), 4)
	eq(t, toInt(5.0), 5)
	eq(t, toInt("6"), 6)
	eq(t, toInt([]byte("7")), 7)
	eq(t, toInt(nil), 0)
}
