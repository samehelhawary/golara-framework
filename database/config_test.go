package database

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
)

func TestParseURL(t *testing.T) {
	cases := []struct {
		url  string
		want map[string]any
	}{
		{"postgres://user:p%40ss@db.example.com:5432/app?sslmode=require&search_path=public",
			map[string]any{"driver": "pgsql", "username": "user", "password": "p@ss", "host": "db.example.com", "port": 5432, "database": "app", "sslmode": "require", "search_path": "public"}},
		{"postgresql://localhost/app", map[string]any{"driver": "pgsql", "host": "localhost", "database": "app"}},
		{"mysql2://root@127.0.0.1/forge?strict=true&timeout=2.5", map[string]any{"driver": "mysql", "username": "root", "host": "127.0.0.1", "database": "forge", "strict": true, "timeout": 2.5}},
		{"sqlite:///:memory:", map[string]any{"driver": "sqlite", "database": ":memory:"}},
		{"sqlite3:////var/db.sqlite", map[string]any{"driver": "sqlite", "database": "/var/db.sqlite"}},
		{"mariadb://h/", map[string]any{"driver": "mariadb", "host": "h"}},
		{"mysql://u:@h/d?x=null", map[string]any{"driver": "mysql", "username": "u", "password": "", "host": "h", "database": "d", "x": nil}},
	}
	for _, tc := range cases {
		got, err := ParseURL(tc.url)
		if err != nil {
			t.Fatalf("%s: %v", tc.url, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\n got %#v\nwant %#v", tc.url, got, tc.want)
		}
	}
	if _, err := ParseURL("no scheme"); err == nil {
		t.Error("malformed URL accepted")
	}
	AddDriverAlias("pg", "pgsql")
	if DriverAliases()["pg"] != "pgsql" {
		t.Error("alias not added")
	}
}

func TestParseConnectionConfig(t *testing.T) {
	cfg, err := ParseConnectionConfig("main", map[string]any{
		"url":                "mysql://root:secret@10.0.0.1:3307/shop",
		"database":           "ignored",
		"prefix":             "p_",
		"sticky":             true,
		"pool":               map[string]any{"max_open": 10, "conn_max_lifetime": "5m"},
		"max_idle":           "4",
		"conn_max_idle_time": 30,
		"read":               map[string]any{"host": []any{"10.0.0.2", "10.0.0.3"}},
		"write":              []any{map[string]any{"host": "10.0.0.1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Driver != "mysql" || cfg.Database != "shop" || cfg.Port != 3307 || cfg.Username != "root" || cfg.Password != "secret" || cfg.Prefix != "p_" || !cfg.Sticky {
		t.Fatalf("base decoded wrong: %+v", cfg)
	}
	if cfg.Pool != (PoolConfig{MaxOpen: 10, MaxIdle: 4, MaxLifetime: 5 * time.Minute, MaxIdleTime: 30 * time.Second}) {
		t.Fatalf("pool = %+v", cfg.Pool)
	}
	if len(cfg.Read) != 1 || !reflect.DeepEqual(cfg.Read[0].Hosts, []string{"10.0.0.2", "10.0.0.3"}) || cfg.Read[0].Database != "shop" {
		t.Fatalf("read = %+v", cfg.Read)
	}
	if len(cfg.Write) != 1 || cfg.Write[0].Hosts[0] != "10.0.0.1" {
		t.Fatalf("write = %+v", cfg.Write)
	}
	if cfg.String("missing") != "" || !cfg.Has("prefix") {
		t.Fatal("option accessors")
	}

	// A nil read section reads from the base config.
	cfg, err = ParseConnectionConfig("x", map[string]any{"driver": "sqlite", "database": ":memory:", "read": nil})
	if err != nil || len(cfg.Read) != 1 || cfg.Read[0].Database != ":memory:" {
		t.Fatalf("nil read: %+v %v", cfg, err)
	}

	bad := []map[string]any{
		{},
		{"driver": "mysql", "port": "abc"},
		{"driver": "mysql", "host": 5},
		{"driver": "mysql", "max_open": "x"},
		{"driver": "mysql", "conn_max_lifetime": "forever"},
		{"driver": "mysql", "read": 3},
		{"driver": "mysql", "read": []any{1}},
		{"driver": "mysql", "write": map[string]any{"port": "x"}},
		{"url": "::bad"},
	}
	for _, raw := range bad {
		if _, err := ParseConnectionConfig("bad", raw); err == nil {
			t.Errorf("%v: expected error", raw)
		}
	}
}

func TestConfigFromRepository(t *testing.T) {
	r := config.New(map[string]any{"database": map[string]any{
		"default": "sqlite",
		"connections": map[string]any{
			"sqlite": map[string]any{"driver": "sqlite", "database": ":memory:"},
			"pg":     "postgres://u@h/db",
		},
	}})
	cfg, err := ConfigFromRepository(r)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Default != "sqlite" || len(cfg.Connections) != 2 || cfg.Connections["pg"].Driver != "pgsql" || cfg.Connections["pg"].Name != "pg" {
		t.Fatalf("cfg = %+v", cfg)
	}
	r = config.New(map[string]any{"database": map[string]any{"connections": map[string]any{"x": 5}}})
	if _, err := ConfigFromRepository(r); err == nil || !strings.Contains(err.Error(), "must be a map") {
		t.Fatalf("err = %v", err)
	}
	r = config.New(map[string]any{"database": map[string]any{"connections": map[string]any{"x": map[string]any{}}}})
	if _, err := ConfigFromRepository(r); err == nil {
		t.Fatal("missing driver accepted")
	}
}

func TestValueHelpers(t *testing.T) {
	for _, v := range []any{"1", 1, int64(1), true, 1.0} {
		if s, ok := toString(v); !ok || s == "" {
			t.Errorf("toString(%v)", v)
		}
	}
	if s, _ := toString(false); s != "false" {
		t.Error("toString(false)")
	}
	if s, _ := toString(time.Second); s != "1s" {
		t.Error("toString(Stringer)")
	}
	if _, ok := toString([]int{}); ok {
		t.Error("toString(slice)")
	}
	for _, v := range []any{1, int64(1), int32(1), uint16(1), 1.0, " 1 "} {
		if n, ok := toInt(v); !ok || n != 1 {
			t.Errorf("toInt(%v)", v)
		}
	}
	if _, ok := toInt(1.5); ok {
		t.Error("toInt(1.5)")
	}
	for _, v := range []any{true, 1, int64(1), "true"} {
		if b, ok := toBool(v); !ok || !b {
			t.Errorf("toBool(%v)", v)
		}
	}
	if _, ok := toBool(1.0); ok {
		t.Error("toBool(float)")
	}
	if s, ok := toStrings([]string{"a"}); !ok || s[0] != "a" {
		t.Error("toStrings([]string)")
	}
	if s, ok := toStrings("a"); !ok || s[0] != "a" {
		t.Error("toStrings(string)")
	}
	if _, ok := toStrings(1); ok {
		t.Error("toStrings(int)")
	}
	if d, err := optDuration("x", "k", 2*time.Second); err != nil || d != 2*time.Second {
		t.Error("optDuration(Duration)")
	}
	if v := nativeValue("1e3"); v != 1000.0 {
		t.Errorf("nativeValue(1e3) = %#v", v)
	}
	if v := nativeValue("[1]"); v != "[1]" {
		t.Errorf("nativeValue([1]) = %#v", v)
	}
}
