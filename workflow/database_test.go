package workflow_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/workflow"
)

func sqliteStore(t *testing.T) (*workflow.Database, *database.Connection) {
	t.Helper()
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	dbm := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	t.Cleanup(func() { _ = dbm.Close() })
	conn, err := dbm.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := workflow.CreateTables(ctx, schema.For(conn), ""); err != nil {
		t.Fatal(err)
	}
	return workflow.NewDatabase(dbm, workflow.DatabaseOptions{}), conn
}

func TestDatabaseStoreRuns(t *testing.T) {
	reset()
	store, _ := sqliteStore(t)
	e := newEnvWith(t, store)

	id, err := workflow.Start(e.ctx, Onboard{UserID: 5})
	if err != nil {
		t.Fatal(err)
	}
	e.run()
	info := e.find(id)
	if info.Status != workflow.StatusSleeping || !info.WakeAt.Equal(e.clock.Now().Add(72*time.Hour)) || len(info.Steps) != 2 {
		t.Fatalf("after the first advance: %+v %+v", info.RunRecord, info.Steps)
	}
	if s := info.Steps[0]; s.Name != "load user" || string(s.Result) != `"user-5"` || s.Tries != 1 {
		t.Errorf("step %+v", s)
	}
	e.travel(72 * time.Hour)
	info = e.find(id)
	var out map[string]string
	if info.Status != workflow.StatusCompleted || info.DecodeOutput(&out) != nil || out["welcomed"] != "user-5" || count("load user") != 1 {
		t.Fatalf("after the sleep: %+v, %v", info.RunRecord, calls)
	}

	// Retries and a failed step, recorded and replayed from the table.
	reset()
	fid, _ := workflow.Start(e.ctx, Flaky{})
	e.run()
	e.travel(10 * time.Second)
	e.travel(time.Minute)
	if info := e.find(fid); info.Status != workflow.StatusCompleted || info.Steps[0].Tries != 3 || count("charge") != 3 {
		t.Fatalf("flaky: %+v, %v", info.Steps, calls)
	}
}

func TestDatabaseStoreWaits(t *testing.T) {
	store, _ := sqliteStore(t)
	e := newEnvWith(t, store)
	id, _ := workflow.Start(e.ctx, Later{})
	e.run()
	if err := workflow.Resume(e.ctx, id, "go", 7); err != nil {
		t.Fatal(err)
	}
	if err := workflow.Resume(e.ctx, id, "go", 8); err != nil {
		t.Fatal(err)
	}
	e.travel(time.Hour)
	if info := e.find(id); info.Status != workflow.StatusCompleted || string(info.Output) != "7" {
		t.Fatalf("%+v %s", info.RunRecord, info.Output)
	}
	aid, _ := workflow.Start(e.ctx, Approval{Doc: "db"})
	e.run()
	if err := workflow.ResumeToken(e.ctx, lastToken, Decision{By: "db"}); err != nil {
		t.Fatal(err)
	}
	e.run()
	if info := e.find(aid); info.Status != workflow.StatusCompleted || !strings.Contains(string(info.Output), `"db"`) {
		t.Fatalf("%+v %s", info.RunRecord, info.Output)
	}
}

func TestDatabaseStoreStartOnceAndLeases(t *testing.T) {
	store, _ := sqliteStore(t)
	e := newEnvWith(t, store)
	a, err := workflow.StartOnce(e.ctx, "k", Onboard{UserID: 1})
	if err != nil || a.Outcome != workflow.StartedNew {
		t.Fatal(a, err)
	}
	if b, err := workflow.StartOnce(e.ctx, "k", Onboard{UserID: 1}); err != nil || b.Outcome != workflow.StartedExisting || b.ID != a.ID {
		t.Fatalf("second: %+v, %v", b, err)
	}

	now := e.clock.Now()
	ctx := context.Background()
	if ok, err := store.Claim(ctx, a.ID, "w1", now, now.Add(time.Minute)); !ok || err != nil {
		t.Fatal("claim", ok, err)
	}
	if ok, _ := store.Claim(ctx, a.ID, "w2", now, now.Add(time.Minute)); ok {
		t.Error("a second owner claimed a leased run")
	}
	if ok, _ := store.Renew(ctx, a.ID, "w2", now.Add(time.Hour)); ok {
		t.Error("a non-owner renewed")
	}
	if ok, _ := store.Renew(ctx, a.ID, "w1", now.Add(time.Minute)); !ok {
		t.Error("the owner could not renew (with the same value)")
	}
	if ok, _ := store.Claim(ctx, a.ID, "w2", now.Add(2*time.Minute), now.Add(3*time.Minute)); !ok {
		t.Error("an expired lease was not taken over")
	}
	// The old owner's release is ignored.
	if ok, err := store.Release(ctx, a.ID, "w1", workflow.RunUpdate{Status: workflow.StatusCompleted, Now: now}); ok || err != nil {
		t.Fatal("a stale release applied:", ok, err)
	}
	if r, _, _ := store.Run(ctx, a.ID); r.Status != workflow.StatusRunning {
		t.Errorf("status after a stale release: %s", r.Status)
	}
	if ok, err := store.Release(ctx, a.ID, "w2", workflow.RunUpdate{Status: workflow.StatusFailed, Error: "x", Now: now}); !ok || err != nil {
		t.Fatal("release:", ok, err)
	}
	if c, _ := workflow.StartOnce(e.ctx, "k", Onboard{UserID: 1}); c.Outcome != workflow.StartedNew || c.ID == a.ID {
		t.Errorf("the key was not released: %+v", c)
	}
}

func TestStartInATransaction(t *testing.T) {
	store, conn := sqliteStore(t)
	e := newEnvWith(t, store)

	var res workflow.StartResult
	err := conn.Transaction(e.ctx, func(ctx context.Context) error {
		var err error
		res, err = workflow.StartOnce(ctx, "tx", Onboard{UserID: 3})
		if len(e.queue) != 0 {
			t.Error("queued before the commit")
		}
		return err
	})
	if err != nil || res.Outcome != workflow.StartedOnCommit || len(e.queue) != 1 {
		t.Fatalf("commit: %+v, %v, queued %d", res, err, len(e.queue))
	}

	e.queue = nil
	var rolled string
	err = conn.Transaction(e.ctx, func(ctx context.Context) error {
		id, err := workflow.Start(ctx, Onboard{UserID: 4})
		rolled = id
		if err != nil {
			return err
		}
		return errors.New("roll back")
	})
	if err == nil || len(e.queue) != 0 {
		t.Fatalf("rollback: %v, queued %d", err, len(e.queue))
	}
	if _, err := workflow.Find(e.ctx, rolled); !errors.Is(err, workflow.ErrNotFound) {
		t.Errorf("the rolled-back run exists: %v", err)
	}
}
