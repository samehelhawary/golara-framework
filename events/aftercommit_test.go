package events

import (
	"context"
	"errors"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

type paid struct{ ID int }

func (paid) ShouldDispatchAfterCommit() {}

type commitListener struct{ l *log }

func (c commitListener) Handle(_ context.Context, _ orderShipped) error {
	c.l.add("listener")
	return nil
}
func (commitListener) ShouldHandleEventsAfterCommit() {}

func memoryConn(t *testing.T) *database.Connection {
	t.Helper()
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := database.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	return c
}

func useDatabaseCommits(t *testing.T) {
	UseAfterCommit(database.AfterCommit)
	t.Cleanup(func() { UseAfterCommit(nil) })
}

var errRollback = errors.New("rollback")

// Source: ShouldDispatchAfterCommitEventTest (dispatched without a transaction, after a commit, not after a
// rollback, nested transactions dispatch after the root commits, child events dropped when a parent fails)
func TestShouldDispatchAfterCommit(t *testing.T) {
	useDatabaseCommits(t)
	c := memoryConn(t)
	d := New()
	var l log
	Listen(d, func(_ context.Context, e paid) error { l.add("paid"); return nil })

	_ = DispatchTo(ctx, d, paid{}) // no transaction
	l.want(t, "paid")

	_ = c.Transaction(ctx, func(ctx context.Context) error {
		_ = DispatchTo(ctx, d, paid{})
		l.want(t, "paid")
		return errRollback
	})
	l.want(t, "paid")

	_ = c.Transaction(ctx, func(ctx context.Context) error {
		_ = DispatchTo(ctx, d, paid{})
		_ = c.Transaction(ctx, func(ctx context.Context) error {
			_ = DispatchTo(ctx, d, paid{})
			return nil
		})
		l.want(t, "paid")
		return nil
	})
	l.want(t, "paid", "paid", "paid")

	// A nested transaction that fails drops its events; the outer one's stay.
	_ = c.Transaction(ctx, func(ctx context.Context) error {
		_ = DispatchTo(ctx, d, paid{})
		_ = c.Transaction(ctx, func(ctx context.Context) error {
			_ = DispatchTo(ctx, d, paid{})
			return errRollback
		})
		return nil
	})
	l.want(t, "paid", "paid", "paid", "paid")

	// Errors after the commit are reported.
	var reported error
	d.ReportTo(func(_ context.Context, err error) { reported = err })
	d2 := d
	Listen(d2, func(context.Context, paid) error { return errRollback })
	_ = c.Transaction(ctx, func(ctx context.Context) error { return DispatchTo(ctx, d2, paid{}) })
	if !errors.Is(reported, errRollback) {
		t.Errorf("reported %v", reported)
	}
}

// Source: ListenerTest::testClassListenerRunsNormallyIfNoTransactions, testClassListenerDoesntRunInsideTransaction,
// testClassListenerRunsImmediatelyInsideTransaction
func TestHandleEventsAfterCommit(t *testing.T) {
	useDatabaseCommits(t)
	c := memoryConn(t)
	d := New()
	var l log
	ListenHandler[orderShipped](d, commitListener{&l})
	Listen(d, func(context.Context, orderShipped) error { l.add("immediate"); return nil })
	_ = DispatchTo(ctx, d, orderShipped{})
	l.want(t, "listener", "immediate")
	_ = c.Transaction(ctx, func(ctx context.Context) error {
		_ = DispatchTo(ctx, d, orderShipped{})
		l.want(t, "listener", "immediate", "immediate")
		return nil
	})
	l.want(t, "listener", "immediate", "immediate", "listener")
	_ = c.Transaction(ctx, func(ctx context.Context) error {
		_ = DispatchTo(ctx, d, orderShipped{})
		return errRollback
	})
	l.want(t, "listener", "immediate", "immediate", "listener", "immediate")
}
