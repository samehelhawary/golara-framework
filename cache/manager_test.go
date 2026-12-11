package cache

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/events"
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

// Source: CacheManagerTest (repositories, drivers, events).
func TestManagerRepositories(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	m := NewManager(Config{Default: "array", Stores: map[string]map[string]any{
		"array":     {"driver": "array", "max_bytes": 4096},
		"quiet":     {"driver": "array", "events": false},
		"file":      {"driver": "file", "path": dir, "lock_path": dir + "/locks", "permission": 0o600, "serialization": "php"},
		"nofile":    {"driver": "file"},
		"failover":  {"driver": "failover", "stores": []any{"nofile", "array"}},
		"failover2": {"driver": "failover", "stores": []string{"array"}},
		"nofail":    {"driver": "failover"},
		"redisphp":  {"driver": "redis", "serialization": "php"},
	}}, nil, nil)
	d := events.New()
	rec := &recorder{}
	listenAll(d, rec)
	m.SetEvents(d)

	r, err := m.Repository()
	check(t, err)
	r2, _ := m.Repository("array")
	if r != r2 || r.Name() != "array" {
		t.Error("repository not cached")
	}
	if s, _ := m.Store(); r.Store() != s {
		t.Error("repository over another store")
	}
	if r.Store().(*Memory).shards[0].maxBytes != 4096/memoryShards {
		t.Error("max_bytes")
	}
	_, _, _ = r.Get(ctx, "k")
	if rec.take() == "" {
		t.Error("no events with a dispatcher")
	}
	q, _ := m.Repository("quiet")
	_, _, _ = q.Get(ctx, "k")
	if got := rec.take(); got != "" {
		t.Errorf("events: false dispatched %q", got)
	}

	f, err := m.Repository("file")
	check(t, err)
	if _, ok := f.Codec().(PHPCodec); !ok {
		t.Errorf("php codec = %T", f.Codec())
	}
	fs := f.Store().(*File)
	if !fs.opts.PHPValues || fs.opts.Permission != 0o600 || !fs.HasSeparateLockStore() {
		t.Errorf("file options = %+v", fs.opts)
	}
	check(t, Put(ctx, f, "k", "v", time.Minute))
	if v, _, _ := Get[string](ctx, f, "k"); v != "v" {
		t.Errorf("file value = %q", v)
	}
	if c := codecFor(m.cfg.Stores["redisphp"]); c != (PHPCodec{RawNumbers: true}) {
		t.Errorf("redis php codec = %#v", c)
	}

	fo, err := m.Repository("failover")
	check(t, err)
	check(t, fo.Put(ctx, "fk", []byte("v"), time.Minute))
	if v, _ := value(ctx, t, r, "fk"); v != "v" {
		t.Errorf("failover wrote %q to array", v)
	}
	if _, err := m.Store("failover2"); err != nil {
		t.Error(err)
	}
	for name, msg := range map[string]string{"nofile": "needs a path", "nofail": "no stores"} {
		if _, err := m.Repository(name); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: err = %v", name, err)
		}
	}

	// Set and Forget drop the cached repository.
	m.Set("array", NewMemory())
	r3, _ := m.Repository()
	if r3 == r {
		t.Error("Set kept the repository")
	}
	m.Forget()
	r4, _ := m.Repository()
	if r4 == r3 {
		t.Error("Forget kept the repository")
	}
}
