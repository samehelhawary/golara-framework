package database

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func count(ctx context.Context, t *testing.T, c *Connection) int64 {
	t.Helper()
	v, err := c.Scalar(ctx, "select count(*) from users")
	if err != nil {
		t.Fatal(err)
	}
	return v.(int64)
}

func TestTransactionCommitAndRollback(t *testing.T) {
	c := memoryConn(t)
	ctx := context.Background()
	var events []string
	c.OnTransaction(func(_ context.Context, e TransactionEvent) {
		events = append(events, e.Kind.String())
	})
	var before int
	c.BeforeStartingTransaction(func(context.Context, *Connection) { before++ })

	err := c.Transaction(ctx, func(ctx context.Context) error {
		if c.TransactionLevel(ctx) != 1 {
			t.Errorf("level = %d", c.TransactionLevel(ctx))
		}
		return c.Insert(ctx, "insert into users (name) values ('a')")
	})
	if err != nil || count(ctx, t, c) != 1 {
		t.Fatalf("commit: %v", err)
	}
	if strings.Join(events, ",") != "beganTransaction,committing,committed" || before != 1 {
		t.Fatalf("events = %v before = %d", events, before)
	}
	events = nil

	boom := errors.New("boom")
	err = c.Transaction(ctx, func(ctx context.Context) error {
		_ = c.Insert(ctx, "insert into users (name) values ('b')")
		return boom
	})
	if !errors.Is(err, boom) || count(ctx, t, c) != 1 {
		t.Fatalf("rollback: %v", err)
	}
	if strings.Join(events, ",") != "beganTransaction,rollingBack" {
		t.Fatalf("events = %v", events)
	}

	func() {
		defer func() {
			if r := recover(); r != "panic!" {
				t.Fatalf("recovered %v", r)
			}
		}()
		_ = c.Transaction(ctx, func(ctx context.Context) error {
			_ = c.Insert(ctx, "insert into users (name) values ('p')")
			panic("panic!")
		})
	}()
	if count(ctx, t, c) != 1 {
		t.Fatal("panic did not roll back")
	}

	v, err := TransactionValue(ctx, c, func(ctx context.Context) (int64, error) {
		return c.Update(ctx, "update users set votes = 5")
	})
	if err != nil || v != 1 {
		t.Fatalf("TransactionValue = %d %v", v, err)
	}
	if _, err := TransactionValue(ctx, c, func(context.Context) (int, error) { return 7, boom }); !errors.Is(err, boom) {
		t.Fatal("TransactionValue error")
	}
}

func TestExplicitBeginNestedSavepoints(t *testing.T) {
	c := memoryConn(t)
	ctx := context.Background()
	if err := c.Commit(ctx); !errors.Is(err, ErrNoTransaction) {
		t.Fatalf("commit without tx = %v", err)
	}
	if err := c.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	tctx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Insert(tctx, "insert into users (name) values ('outer')")
	if same, _ := c.Begin(tctx); same != tctx || c.TransactionLevel(tctx) != 2 {
		t.Fatal("nested begin must reuse the context")
	}
	_ = c.Insert(tctx, "insert into users (name) values ('inner')")
	if err := c.Rollback(tctx); err != nil || c.TransactionLevel(tctx) != 1 {
		t.Fatalf("savepoint rollback: %v", err)
	}
	if count(tctx, t, c) != 1 {
		t.Fatal("savepoint rollback kept the inner row")
	}
	// Outside the transaction the uncommitted row is invisible: the
	// in-memory pool has one connection, so use the level to check instead.
	if c.TransactionLevel(ctx) != 0 {
		t.Fatal("transaction leaked into the parent context")
	}
	_, _ = c.Begin(tctx)
	_, _ = c.Begin(tctx)
	if c.TransactionLevel(tctx) != 3 {
		t.Fatal("level 3")
	}
	if err := c.Rollback(tctx, 5); err != nil || c.TransactionLevel(tctx) != 3 {
		t.Fatal("invalid level must do nothing")
	}
	if err := c.Rollback(tctx, 1); err != nil || c.TransactionLevel(tctx) != 1 {
		t.Fatal("rollback to level 1")
	}
	if err := c.Commit(tctx); err != nil || c.TransactionLevel(tctx) != 0 {
		t.Fatal(err)
	}
	if count(ctx, t, c) != 1 {
		t.Fatal("outer row not committed")
	}
	// Begin again on the same context starts a new transaction.
	if _, err := c.Begin(tctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Rollback(tctx, 0); err != nil || c.TransactionLevel(tctx) != 0 {
		t.Fatal(err)
	}
}

func TestNestedTransactionCommits(t *testing.T) {
	c := memoryConn(t)
	ctx := context.Background()
	err := c.Transaction(ctx, func(ctx context.Context) error {
		_ = c.Insert(ctx, "insert into users (name) values ('a')")
		if err := c.Transaction(ctx, func(ctx context.Context) error {
			if c.TransactionLevel(ctx) != 2 {
				t.Error("inner level")
			}
			return c.Insert(ctx, "insert into users (name) values ('b')")
		}); err != nil {
			return err
		}
		inner := c.Transaction(ctx, func(ctx context.Context) error {
			_ = c.Insert(ctx, "insert into users (name) values ('c')")
			return errors.New("inner failure")
		})
		if inner == nil || c.TransactionLevel(ctx) != 1 {
			t.Error("inner failure must roll back to level 1")
		}
		return nil
	})
	if err != nil || count(ctx, t, c) != 2 {
		t.Fatalf("nested: %v, count %d", err, count(ctx, t, c))
	}
}

func TestAfterCommitRules(t *testing.T) {
	c := memoryConn(t)
	ctx := context.Background()
	var ran []string
	cb := func(name string) func(context.Context) {
		return func(context.Context) { ran = append(ran, name) }
	}

	AfterCommit(ctx, cb("immediate"))
	AfterRollback(ctx, cb("never"))
	if strings.Join(ran, ",") != "immediate" {
		t.Fatalf("ran = %v", ran)
	}
	ran = nil

	_ = c.Transaction(ctx, func(ctx context.Context) error {
		c.AfterCommit(ctx, cb("outer1"))
		_ = c.Transaction(ctx, func(ctx context.Context) error {
			AfterCommit(ctx, cb("inner-committed"))
			return nil
		})
		_ = c.Transaction(ctx, func(ctx context.Context) error {
			AfterCommit(ctx, cb("inner-rolled-back"))
			c.AfterRollback(ctx, cb("rollback-cb"))
			_ = c.Transaction(ctx, func(ctx context.Context) error {
				AfterCommit(ctx, cb("deep-committed-then-parent-rolled-back"))
				AfterRollback(ctx, cb("deep-rollback-cb"))
				return nil
			})
			return errors.New("fail")
		})
		if len(ran) != 2 || ran[0] != "deep-rollback-cb" || ran[1] != "rollback-cb" {
			t.Errorf("rollback callbacks = %v", ran)
		}
		ran = nil
		AfterCommit(ctx, cb("outer2"))
		return nil
	})
	if strings.Join(ran, ",") != "inner-committed,outer1,outer2" {
		t.Fatalf("after commit order = %v", ran)
	}
	ran = nil

	_ = c.Transaction(ctx, func(ctx context.Context) error {
		AfterCommit(ctx, cb("dropped"))
		AfterRollback(ctx, cb("outer-rollback"))
		_ = c.Transaction(ctx, func(ctx context.Context) error {
			AfterRollback(ctx, cb("inner-rollback"))
			return nil
		})
		return errors.New("x")
	})
	if strings.Join(ran, ",") != "inner-rollback,outer-rollback" {
		t.Fatalf("full rollback callbacks = %v", ran)
	}
}

func TestTransactionRetriesConcurrencyErrors(t *testing.T) {
	c := memoryConn(t)
	ctx := context.Background()
	attempts := 0
	err := c.Transaction(ctx, func(ctx context.Context) error {
		attempts++
		_ = c.Insert(ctx, "insert into users (name) values (?)", attempts)
		if attempts < 3 {
			return errors.New("database is locked")
		}
		return nil
	}, 3)
	if err != nil || attempts != 3 || count(ctx, t, c) != 1 {
		t.Fatalf("retry: %v attempts=%d", err, attempts)
	}

	attempts = 0
	err = c.Transaction(ctx, func(context.Context) error {
		attempts++
		return errors.New("Deadlock found when trying to get lock")
	}, 2)
	if err == nil || attempts != 2 || !IsConcurrencyError(err) {
		t.Fatalf("exhausted retries: %v attempts=%d", err, attempts)
	}

	// A deadlock in a nested transaction is not retried there.
	attempts = 0
	err = c.Transaction(ctx, func(ctx context.Context) error {
		inner := c.Transaction(ctx, func(context.Context) error {
			attempts++
			return errors.New("deadlock detected")
		}, 5)
		var dl *DeadlockError
		if !errors.As(inner, &dl) || c.TransactionLevel(ctx) != 1 || dl.Unwrap() == nil || dl.Error() != "deadlock detected" {
			t.Errorf("nested deadlock = %v level %d", inner, c.TransactionLevel(ctx))
		}
		return inner
	}, 2)
	if attempts != 2 || err == nil {
		t.Fatalf("outer retry of nested deadlock: attempts=%d err=%v", attempts, err)
	}
}

func TestTransactionAcrossConnections(t *testing.T) {
	a, b := memoryConn(t), memoryConn(t)
	ctx := context.Background()
	var ran []string
	_ = a.Transaction(ctx, func(ctx context.Context) error {
		return b.Transaction(ctx, func(ctx context.Context) error {
			if a.TransactionLevel(ctx) != 1 || b.TransactionLevel(ctx) != 1 {
				t.Error("levels across connections")
			}
			AfterCommit(ctx, func(context.Context) { ran = append(ran, "b") })
			_ = b.Insert(ctx, "insert into users (name) values ('b')")
			return nil
		})
	})
	if strings.Join(ran, ",") != "b" || count(ctx, t, b) != 1 || count(ctx, t, a) != 0 {
		t.Fatalf("ran = %v", ran)
	}
}

func TestCommitFailureEndsTransaction(t *testing.T) {
	c := memoryConn(t)
	ctx := context.Background()
	tctx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var rolled bool
	AfterRollback(tctx, func(context.Context) { rolled = true })
	// Finish the sql.Tx behind the connection's back.
	_ = c.currentTx(tctx).Rollback()
	if err := c.Commit(tctx); err == nil || c.TransactionLevel(tctx) != 0 || !rolled {
		t.Fatalf("commit of a finished tx: %v", err)
	}
	tctx, _ = c.Begin(ctx)
	_ = c.currentTx(tctx).Rollback()
	if err := c.Rollback(tctx); err != nil || c.TransactionLevel(tctx) != 0 {
		t.Fatalf("rollback of a finished tx: %v", err)
	}
	// A broken savepoint rollback reports the error and keeps the level.
	tctx, _ = c.Begin(ctx)
	_, _ = c.Begin(tctx)
	_ = c.Unprepared(tctx, "release savepoint trans2")
	if err := c.Rollback(tctx); err == nil || c.TransactionLevel(tctx) != 2 {
		t.Fatalf("broken savepoint: %v level %d", err, c.TransactionLevel(tctx))
	}
	_ = c.Rollback(tctx, 0)
}

func TestTransactionEventKindString(t *testing.T) {
	if TransactionEventKind(99).String() != "unknown" {
		t.Fatal("unknown kind")
	}
}

func TestTestTransaction(t *testing.T) {
	c := memoryConn(t)
	ctx, err := c.BeginTestTransaction(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ran []string
	cb := func(name string) func(context.Context) {
		return func(context.Context) { ran = append(ran, name) }
	}
	AfterCommit(ctx, cb("now"))
	err = c.Transaction(ctx, func(ctx context.Context) error {
		AfterCommit(ctx, cb("app-tx"))
		if len(ran) != 1 {
			t.Errorf("callback ran inside the app transaction: %v", ran)
		}
		return c.Insert(ctx, "insert into users (name) values ('a')")
	})
	if err != nil || strings.Join(ran, ",") != "now,app-tx" {
		t.Fatalf("ran = %v err = %v", ran, err)
	}

	// A context sharing the test transaction sees its rows.
	shared := ShareTransactions(context.Background(), ctx)
	if count(shared, t, c) != 1 || ShareTransactions(context.Background(), context.Background()) == nil {
		t.Fatalf("shared context does not see the row")
	}
	if err := c.Rollback(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if count(context.Background(), t, c) != 0 {
		t.Errorf("rolling back the test transaction kept the row")
	}
}

// Ping inside a transaction goes through it. An in-memory SQLite database
// has a pool of one connection, which the open transaction holds: a ping
// from the pool waited for it until the context's deadline, so a health
// check in a test with RefreshDatabase always failed.
func TestPingInsideATransaction(t *testing.T) {
	c := memoryConn(t)
	ctx, err := c.BeginTestTransaction(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Rollback(ctx, 0) }()
	ping, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := c.Ping(ping); err != nil {
		t.Fatalf("ping in the transaction: %v", err)
	}
	if err := c.Insert(ctx, "insert into users (name) values ('a')"); err != nil {
		t.Fatalf("the transaction after the ping: %v", err)
	}
}
