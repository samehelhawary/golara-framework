package database

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The integration tests run against the docker compose services:
//
//	docker compose up -d postgres mysql mariadb
//	GOLARA_DB_INTEGRATION=1 go test ./database/...
//
// GOLARA_DB_PGSQL_URL, GOLARA_DB_MYSQL_URL and GOLARA_DB_MARIADB_URL
// override the default URLs.
func integrationConns(t *testing.T) map[string]*Connection {
	t.Helper()
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	urls := map[string]string{
		"pgsql":   "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable",
		"mysql":   "mysql://root@127.0.0.1:3306/golara",
		"mariadb": "mariadb://root@127.0.0.1:3307/golara",
	}
	out := map[string]*Connection{}
	for name, def := range urls {
		u := os.Getenv("GOLARA_DB_" + strings.ToUpper(name) + "_URL")
		if u == "" {
			u = def
		}
		raw := map[string]any{"url": u, "timezone": "+00:00", "charset": "utf8mb4", "collation": "utf8mb4_unicode_ci", "strict": true}
		if name == "pgsql" {
			raw = map[string]any{"url": u, "timezone": "UTC", "search_path": "public", "application_name": "golara-test", "synchronous_commit": "on"}
		}
		cfg, err := ParseConnectionConfig(name, raw)
		if err != nil {
			t.Fatal(err)
		}
		c, err := Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err = c.Ping(ctx)
		cancel()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Cleanup(func() { _ = c.Disconnect() })
		out[name] = c
	}
	return out
}

func TestIntegration(t *testing.T) {
	for name, c := range integrationConns(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			table := "golara_it_" + name
			_ = c.Statement(ctx, "drop table if exists "+table)
			id := "id integer auto_increment primary key"
			if name == "pgsql" {
				id = "id serial primary key"
			}
			if err := c.Statement(ctx, fmt.Sprintf("create table %s (%s, email varchar(100) not null, votes integer default 0, constraint %s_email_unique unique (email))", table, id, table)); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.Statement(ctx, "drop table "+table) }()

			if err := c.Insert(ctx, "insert into "+table+" (email) values (?)", "a@x"); err != nil {
				t.Fatal(err)
			}
			err := c.Insert(ctx, "insert into "+table+" (email) values (?)", "a@x")
			var uq *UniqueConstraintViolationError
			if !errors.As(err, &uq) {
				t.Fatalf("unique violation: %v", err)
			}
			if uq.Index != table+"_email_unique" {
				t.Errorf("index = %q", uq.Index)
			}
			if name == "pgsql" && strings.Join(uq.Columns, ",") != "email" {
				t.Errorf("columns = %v", uq.Columns)
			}

			err = c.Transaction(ctx, func(ctx context.Context) error {
				_ = c.Insert(ctx, "insert into "+table+" (email) values (?)", "b@x")
				return c.Transaction(ctx, func(ctx context.Context) error {
					_ = c.Insert(ctx, "insert into "+table+" (email) values (?)", "c@x")
					return errors.New("roll back the savepoint")
				})
			})
			if err == nil {
				t.Fatal("inner error lost")
			}
			_ = c.Transaction(ctx, func(ctx context.Context) error {
				_ = c.Insert(ctx, "insert into "+table+" (email) values (?)", "d@x")
				return c.Transaction(ctx, func(ctx context.Context) error {
					return c.Insert(ctx, "insert into "+table+" (email) values (?)", "e@x")
				})
			})
			n, err := c.Scalar(ctx, "select count(*) from "+table)
			if err != nil || fmt.Sprint(n) != "3" {
				t.Fatalf("count = %v %v", n, err)
			}
			if aff, err := c.Update(ctx, "update "+table+" set votes = votes + ? where email like ?", 2, "%@x"); err != nil || aff != 3 {
				t.Fatalf("update = %d %v", aff, err)
			}
			rec, ok, err := c.SelectOne(ctx, "select email, votes from "+table+" where email = ?", "e@x")
			if err != nil || !ok || rec.Value("email") != "e@x" || fmt.Sprint(rec.Value("votes")) != "2" {
				t.Fatalf("selectOne = %v %v", rec.Map(), err)
			}

			var tz any
			switch name {
			case "pgsql":
				tz, _ = c.Scalar(ctx, "show timezone")
				if v, _ := c.Scalar(ctx, "show application_name"); v != "golara-test" {
					t.Errorf("application_name = %v", v)
				}
			default:
				tz, _ = c.Scalar(ctx, "select @@session.time_zone")
				if v, _ := c.Scalar(ctx, "select @@session.sql_mode"); !strings.Contains(fmt.Sprint(v), "STRICT_TRANS_TABLES") {
					t.Errorf("sql_mode = %v", v)
				}
			}
			if s := fmt.Sprint(tz); s != "UTC" && s != "+00:00" {
				t.Errorf("timezone = %v", tz)
			}
		})
	}
}

// A MySQL connection without any session settings (no charset, timezone,
// strict mode or modes) used to panic on connect.
func TestIntegrationMySQLWithoutSessionSettings(t *testing.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	u := os.Getenv("GOLARA_DB_MYSQL_URL")
	if u == "" {
		u = "mysql://root@127.0.0.1:3306/golara"
	}
	cfg, err := ParseConnectionConfig("bare", map[string]any{"url": u})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Disconnect() }()
	if v, err := c.Scalar(context.Background(), "select 1"); err != nil || fmt.Sprint(v) != "1" {
		t.Fatalf("select = %v, %v", v, err)
	}
}
