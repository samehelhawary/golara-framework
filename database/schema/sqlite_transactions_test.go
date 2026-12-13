package schema

import (
	"context"
	"testing"
)

// SQLite migrations run without a transaction, as in the source
// framework: SQLite ignores "pragma foreign_keys" inside a transaction,
// and the table rebuild behind a column change relies on turning the
// foreign keys off. With them left on, dropping the old table runs the
// cascades of the tables that reference it.
func TestSQLiteSchemaChangesAreNotTransactional(t *testing.T) {
	if (SQLiteGrammar{}).SupportsSchemaTransactions() {
		t.Fatal("the SQLite grammar must not report transactional DDL")
	}

	ctx := context.Background()
	setup := func(t *testing.T) *Builder {
		b := liteRealBuilder(t, "", map[string]any{"foreign_key_constraints": true})
		conn := b.Connection()
		for _, s := range []string{
			"create table parents (id integer primary key, name varchar not null)",
			"create table children (id integer primary key, parent_id integer not null references parents (id) on delete cascade)",
			"insert into parents (id, name) values (1, 'a')",
			"insert into children (id, parent_id) values (1, 1)",
		} {
			liteOK(t, conn.Statement(ctx, s))
		}
		if on, err := conn.Scalar(ctx, "pragma foreign_keys"); err != nil || !truthy(on) {
			t.Fatalf("foreign keys are not enforced: %v %v", on, err)
		}
		return b
	}
	rebuild := func(ctx context.Context, b *Builder) error {
		return b.Table(ctx, "parents", func(t *Blueprint) { t.Text("name").Change() })
	}
	children := func(t *testing.T, b *Builder) int64 {
		n, err := b.Connection().Scalar(ctx, "select count(*) from children")
		liteOK(t, err)
		return n.(int64)
	}

	t.Run("without a transaction the rebuild keeps the rows", func(t *testing.T) {
		b := setup(t)
		liteOK(t, rebuild(ctx, b))
		if n := children(t, b); n != 1 {
			t.Fatalf("children = %d, want 1", n)
		}
	})
	t.Run("inside a transaction the foreign keys stay on", func(t *testing.T) {
		b := setup(t)
		conn := b.Connection()
		err := conn.Transaction(ctx, func(ctx context.Context) error {
			if err := conn.Statement(ctx, "pragma foreign_keys = 0"); err != nil {
				return err
			}
			on, err := conn.Scalar(ctx, "pragma foreign_keys")
			if err != nil {
				return err
			}
			if !truthy(on) {
				t.Error("SQLite changed foreign_keys inside a transaction")
			}
			return rebuild(ctx, b)
		})
		// The rebuild either fails or cascades: both are why a migration
		// is not wrapped in a transaction on SQLite.
		if err == nil && children(t, b) == 1 {
			t.Fatal("the rebuild was safe inside a transaction: SQLite migrations could run in one")
		}
		t.Logf("rebuild inside a transaction: err=%v", err)
	})
}
