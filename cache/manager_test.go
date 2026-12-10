package cache

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/redis"
)

func TestConfigFromRepository(t *testing.T) {
	c := ConfigFromRepository(config.New(map[string]any{"app": map[string]any{"name": "My App"}}))
	if c.Default != "array" || c.Prefix != "my-app-cache-" || len(c.Stores) != 0 {
		t.Errorf("defaults = %+v", c)
	}
	c = ConfigFromRepository(config.New(map[string]any{"cache": map[string]any{
		"default": "redis", "prefix": "",
		"stores": map[string]any{"redis": map[string]any{"driver": "redis"}, "bad": "x"},
	}}))
	if c.Default != "redis" || c.Prefix != "" || len(c.Stores) != 1 {
		t.Errorf("config = %+v", c)
	}
	if ConfigFromRepository(config.New(nil)).Prefix != "golara-cache-" {
		t.Error("prefix without an app name")
	}
}

func TestManager(t *testing.T) {
	ctx := context.Background()
	db := dbManager(t, "sqlite", "")
	rm := redis.NewManager(redis.Config{Connections: map[string]redis.ConnectionConfig{
		"default": {Name: "default", Host: "127.0.0.1", Port: 6379},
	}})
	m := NewManager(Config{Prefix: "p-", Stores: map[string]map[string]any{
		"database": {"driver": "database", "lock_lottery": []any{0, 1}, "lock_timeout": 60, "prefix": "db-"},
		"redis":    {"driver": "redis", "lock_connection": "default"},
		"badredis": {"driver": "redis", "connection": "nope"},
		"badlock":  {"driver": "redis", "lock_connection": "nope"},
		"null":     {"driver": "null"},
		"none":     {},
		"weird":    {"driver": "weird"},
		"custom":   {"driver": "custom"},
		"memory2":  {"driver": "memory"},
	}}, db, rm)
	if m.DefaultStore() != "array" || m.Prefix() != "p-" || m.Config().Prefix != "p-" {
		t.Error("defaults")
	}
	s1, err := m.Store()
	check(t, err)
	s2, _ := m.Store("array")
	if s1 != s2 {
		t.Error("store not cached")
	}
	if _, ok := s1.(*Memory); !ok {
		t.Errorf("array store = %T", s1)
	}
	if s, _ := m.Store("memory"); s == nil {
		t.Error("memory store")
	}
	if s, _ := m.Store("memory2"); s == nil {
		t.Error("memory driver")
	}
	d, err := m.Store("database")
	check(t, err)
	l := d.Lock("x", time.Minute)
	want(t, yes(t)(l.Get(ctx)), true, "database lock")
	if d.(*Database).opts.Prefix != "db-" || d.(*Database).opts.LockTimeout != time.Minute {
		t.Errorf("database options = %+v", d.(*Database).opts)
	}
	r, err := m.Store("redis")
	check(t, err)
	if r.(*Redis).prefix != "p-" {
		t.Error("redis prefix")
	}
	if n, _ := m.Store("null"); n != (Null{}) {
		t.Error("null store")
	}
	for name, msg := range map[string]string{
		"missing": "not defined", "none": "no driver", "weird": "not supported",
		"badredis": "not configured", "badlock": "not configured",
	} {
		if _, err := m.Store(name); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("Store(%s) err = %v, want %q", name, err, msg)
		}
	}
	m.Extend("custom", func(_ *Manager, _ string, _ map[string]any) (LockStore, error) { return Null{}, nil })
	if s, err := m.Store("custom"); err != nil || s != (Null{}) {
		t.Errorf("custom = %v %v", s, err)
	}
	mem := NewMemory()
	m.Set("array", mem)
	lock, err := m.Lock("y", time.Second)
	check(t, err)
	want(t, yes(t)(lock.Get(ctx)), true, "manager lock")
	want(t, yes(t)(mem.Lock("y", 0).IsLocked(ctx)), true, "lock in the set store")

	bare := NewManager(Config{}, nil, nil)
	for _, n := range []string{"db", "r"} {
		bare.cfg.Stores[n] = map[string]any{"driver": map[string]string{"db": "database", "r": "redis"}[n]}
		if _, err := bare.Store(n); err == nil {
			t.Errorf("%s store without a resolver", n)
		}
	}
	bare.cfg.Default = "nope"
	if _, err := bare.Lock("x", 0); err == nil {
		t.Error("Lock on a missing default store")
	}
	if intOf("12") != 12 || intOf(int64(3)) != 3 || intOf(2.0) != 2 || intOf(nil) != 0 || strOf(5) != "5" {
		t.Error("conversions")
	}
}
