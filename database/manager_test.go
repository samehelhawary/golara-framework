package database

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func testManager(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	cfg := Config{Default: "main", Connections: map[string]ConnectionConfig{}}
	for name, raw := range map[string]map[string]any{
		"main":  {"driver": "sqlite", "database": ":memory:"},
		"other": {"driver": "sqlite", "database": ":memory:"},
		"rw": {"driver": "sqlite", "write": map[string]any{"database": sqliteFile(t, dir, "w.db")},
			"read": map[string]any{"database": sqliteFile(t, dir, "r.db")}},
	} {
		cc, err := ParseConnectionConfig(name, raw)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Connections[name] = cc
	}
	m := NewManager(cfg)
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func TestManagerResolvesAndCaches(t *testing.T) {
	m := testManager(t)
	var resolved []string
	m.AfterResolving(func(c *Connection) { resolved = append(resolved, c.Name()) })
	a, err := m.Connection()
	if err != nil || a.Name() != "main" {
		t.Fatal(err)
	}
	b, _ := m.Connection("main")
	if a != b {
		t.Fatal("not cached")
	}
	if _, err := m.Connection("missing"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("missing = %v", err)
	}
	if _, err := m.Connection("main::bogus"); err == nil {
		t.Fatal("bad role accepted")
	}
	m.SetDefaultConnection("other")
	if m.DefaultConnection() != "other" {
		t.Fatal("default")
	}
	o, _ := m.Connection()
	if o.Name() != "other" || len(m.Connections()) != 2 {
		t.Fatal("other")
	}
	if strings.Join(resolved, ",") != "main,other" {
		t.Fatalf("resolved = %v", resolved)
	}
	if _, ok := m.ConnectionConfig("rw"); !ok {
		t.Fatal("ConnectionConfig")
	}

	ctx := WithConnection(context.Background(), "main")
	if ConnectionName(ctx) != "main" {
		t.Fatal("ConnectionName")
	}
	if c, _ := m.For(ctx); c != a {
		t.Fatal("For")
	}
	if c, _ := m.For(context.Background()); c != o {
		t.Fatal("For default")
	}
}

func TestManagerReadWriteRoles(t *testing.T) {
	m := testManager(t)
	ctx := context.Background()
	rw, _ := m.Connection("rw")
	w, _ := rw.Writer()
	r, _ := rw.Reader()
	_, _ = w.Exec("create table t (who text); insert into t values ('w')")
	_, _ = r.Exec("create table t (who text); insert into t values ('r')")
	for name, want := range map[string]string{"rw": "r", "rw::read": "r", "rw::write": "w"} {
		c, err := m.Connection(name)
		if err != nil {
			t.Fatal(err)
		}
		if v, _ := c.Scalar(ctx, "select who from t"); v != want {
			t.Errorf("%s read %v, want %s", name, v, want)
		}
	}
	if err := m.Purge("rw"); err != nil {
		t.Fatal(err)
	}
	if len(m.Connections()) != 0 {
		t.Fatalf("purge left %v", m.Connections())
	}
}

func TestManagerExtendDisconnectReconnect(t *testing.T) {
	m := testManager(t)
	ctx := context.Background()
	var byName, byDriver int
	m.Extend("other", func(cfg ConnectionConfig) (*Connection, error) { byName++; return Open(cfg) })
	m.Extend("sqlite", func(cfg ConnectionConfig) (*Connection, error) { byDriver++; return Open(cfg) })
	_, _ = m.Connection("other")
	_, _ = m.Connection("main")
	if byName != 1 || byDriver != 1 {
		t.Fatalf("byName=%d byDriver=%d", byName, byDriver)
	}
	m.Extend("main", func(ConnectionConfig) (*Connection, error) { return nil, errors.New("nope") })
	_ = m.Purge("main")
	if _, err := m.Connection("main"); err == nil {
		t.Fatal("factory error lost")
	}

	if err := m.Disconnect("missing"); err != nil {
		t.Fatal(err)
	}
	c, err := m.Reconnect(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Disconnect("other"); err != nil {
		t.Fatal(err)
	}
	if v, err := c.Scalar(ctx, "select 1"); err != nil || v != int64(1) {
		t.Fatal("query after disconnect must reopen")
	}
	if _, err := m.Reconnect(ctx, "missing"); err == nil {
		t.Fatal("reconnect of missing")
	}
}

func TestManagerConnectUsing(t *testing.T) {
	m := testManager(t)
	c, err := m.ConnectUsing("dyn", map[string]any{"driver": "sqlite", "database": ":memory:"}, false)
	if err != nil || c.Name() != "dyn" {
		t.Fatal(err)
	}
	if _, err := m.ConnectUsing("dyn", map[string]any{"driver": "sqlite", "database": ":memory:"}, false); err == nil {
		t.Fatal("duplicate accepted")
	}
	c2, err := m.ConnectUsing("dyn", map[string]any{"driver": "sqlite", "database": ":memory:"}, true)
	if err != nil || c2 == c {
		t.Fatal("force must replace")
	}
	if _, err := m.ConnectUsing("bad", map[string]any{}, false); err == nil {
		t.Fatal("bad config")
	}
}

func TestFacade(t *testing.T) {
	prev := SetDefault(nil)
	defer SetDefault(prev)
	if _, err := Get(); !errors.Is(err, ErrNoManager) {
		t.Fatal("no manager")
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("Conn must panic")
			}
		}()
		Conn()
	}()
	m := testManager(t)
	SetDefault(m)
	if Default() != m || Conn().Name() != "main" || Conn("other").Name() != "other" {
		t.Fatal("facade")
	}
	if NewManager(Config{}).Connections() == nil {
		t.Fatal("empty manager")
	}
}
