package redis

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/samehelhawary/golara-framework/config"
)

// The source framework's config/database.php redis section, resolved.
func TestParseConfig(t *testing.T) {
	cfg, err := ConfigFromRepository(config.New(map[string]any{"database": map[string]any{"redis": map[string]any{
		"client":  "phpredis",
		"options": map[string]any{"cluster": "redis", "prefix": "laravel-database-", "parameters": map[string]any{}},
		"default": map[string]any{
			"url": "", "host": "127.0.0.1", "username": nil, "password": nil, "port": "6379", "database": "0",
			"max_retries": 3, "backoff_base": 100, "backoff_cap": 1000,
		},
		"cache": map[string]any{
			"url": "rediss://user:pa%40ss@cache.example:6380/2?read_timeout=1.5&name=app", "database": "1",
			"options": map[string]any{"prefix": "own-"},
		},
		"queue":    "redis://queue.example",
		"clusters": map[string]any{"default": []any{}},
	}}}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Client != "phpredis" || len(cfg.Connections) != 3 {
		t.Fatalf("config = %+v", cfg)
	}
	d := cfg.Connections["default"]
	if d.Addr() != "127.0.0.1:6379" || d.Database != 0 || d.Prefix != "laravel-database-" || d.Scheme != "tcp" ||
		d.MaxRetries != 3 || d.BackoffBase != 100*time.Millisecond || d.BackoffCap != time.Second {
		t.Errorf("default = %+v", d)
	}
	c := cfg.Connections["cache"]
	// The URL wins over the keys; the connection's options win over the
	// shared ones.
	if c.Addr() != "cache.example:6380" || c.Database != 2 || c.Username != "user" || c.Password != "pa@ss" ||
		c.Scheme != "tls" || c.Prefix != "own-" || c.ReadTimeout != 1500*time.Millisecond || c.ClientName != "app" {
		t.Errorf("cache = %+v", c)
	}
	if q := cfg.Connections["queue"]; q.Host != "queue.example" || q.Port != 6379 || q.Prefix != "laravel-database-" {
		t.Errorf("queue = %+v", q)
	}
	// A connection "prefix" key wins too (PhpRedisConnector::connect).
	cc, err := ParseConnectionConfig("x", map[string]any{"prefix": "direct-", "options": map[string]any{"prefix": "opt-"}}, map[string]any{"prefix": "shared-"})
	if err != nil || cc.Prefix != "direct-" {
		t.Errorf("prefix = %q %v", cc.Prefix, err)
	}
	if empty, err := ParseConfig(nil); err != nil || len(empty.Connections) != 0 {
		t.Errorf("empty = %+v %v", empty, err)
	}
}

func TestParseConfigErrors(t *testing.T) {
	for name, raw := range map[string]map[string]any{
		"not a map":    {"default": 5},
		"bad url":      {"default": map[string]any{"url": "redis://h:port/"}},
		"bad scheme":   {"default": "http://h"},
		"bad port":     {"default": map[string]any{"port": "x"}},
		"bad retries":  {"default": map[string]any{"max_retries": "x"}},
		"bad timeout":  {"default": map[string]any{"timeout": "x"}},
		"bad database": {"default": "redis://h/x"},
	} {
		if _, err := ParseConfig(raw); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestConnect(t *testing.T) {
	c, err := Connect(ConnectionConfig{Host: "127.0.0.1", Port: 1, Scheme: "tls", MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	o := c.(*goredis.Client).Options()
	// max_retries 0 disables retries (go-redis takes -1 for that).
	if o.TLSConfig == nil || o.TLSConfig.ServerName != "127.0.0.1" || o.MaxRetries > 0 || o.Addr != "127.0.0.1:1" {
		t.Errorf("options = %+v", o)
	}
	_ = c.Close()
	if _, err := Connect(ConnectionConfig{Scheme: "udp"}); err == nil {
		t.Error("udp accepted")
	}
}

func TestManagerLifecycle(t *testing.T) {
	m := NewManager(Config{Connections: map[string]ConnectionConfig{
		"default": {Name: "default", Host: "127.0.0.1", Port: 6379, Prefix: "p-"},
		"broken":  {Name: "broken", Scheme: "udp"},
	}})
	c, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	if c.Name() != "default" || c.Prefix() != "p-" || c.Key("k") != "p-k" {
		t.Errorf("conn = %s %s", c.Name(), c.Key("k"))
	}
	if again, _ := m.Connection("default"); again != c {
		t.Error("connection not cached")
	}
	if names := m.Connections(); len(names) != 1 || names[0] != "default" {
		t.Errorf("Connections = %v", names)
	}
	if _, err := m.Connection("missing"); err == nil || !strings.Contains(err.Error(), "[missing] not configured") {
		t.Errorf("missing: %v", err)
	}
	if _, err := m.Connection("broken"); err == nil {
		t.Error("broken connection opened")
	}
	if err := m.Purge(); err != nil {
		t.Fatal(err)
	}
	if err := m.Purge("never-opened"); err != nil {
		t.Fatal(err)
	}
	if again, _ := m.Connection(); again == c {
		t.Error("purged connection reused")
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if len(m.Connections()) != 0 {
		t.Error("connections after Close")
	}
	boom := errors.New("boom")
	m.SetConnector(func(ConnectionConfig) (goredis.UniversalClient, error) { return nil, boom })
	if _, err := m.Connection(); !errors.Is(err, boom) {
		t.Errorf("connector err = %v", err)
	}
	if NewManager(Config{}).Config().Connections == nil {
		t.Error("nil connections")
	}
}

// Integration: GOLARA_REDIS_URL (e.g. redis://localhost:6379/15, docker
// compose up -d redis).
func TestIntegration(t *testing.T) {
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	cfg, err := ParseConfig(map[string]any{"options": map[string]any{"prefix": "golara-test-"}, "default": url})
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(cfg)
	defer func() { _ = m.Close() }()
	c, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.Set(ctx, c.Key("greeting"), "hi", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if v, err := c.Get(ctx, "golara-test-greeting").Result(); err != nil || v != "hi" {
		t.Errorf("Get = %q %v", v, err)
	}
	if err := c.Del(ctx, c.Key("greeting")).Err(); err != nil {
		t.Fatal(err)
	}
}

// MaxRetries carries its own meaning, so a config built in code behaves
// like a parsed one: 0 keeps the client default, negative disables, and
// a configured max_retries of 0 parses to "disabled".
func TestMaxRetriesSemantics(t *testing.T) {
	for in, want := range map[int]int{0: 0, 3: 3, -1: -1, -5: -1} {
		if got := retries(ConnectionConfig{MaxRetries: in}); got != want {
			t.Errorf("retries(%d) = %d, want %d", in, got, want)
		}
	}
	c, err := ParseConnectionConfig("default", map[string]any{"host": "h", "max_retries": 0}, nil)
	if err != nil || c.MaxRetries != -1 {
		t.Errorf("parsed max_retries 0 = %d, %v; want -1", c.MaxRetries, err)
	}
	c, err = ParseConnectionConfig("default", map[string]any{"host": "h"}, nil)
	if err != nil || c.MaxRetries != 0 {
		t.Errorf("unset max_retries = %d, %v; want 0", c.MaxRetries, err)
	}
}
