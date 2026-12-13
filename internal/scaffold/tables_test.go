package scaffold_test

import (
	"context"
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/internal/scaffold"
)

// tableEnv is an application directory with the make:*-table commands of
// the golara tool.
func tableEnv(t *testing.T) (base string, run func(args ...string) (string, int)) {
	t.Helper()
	base = t.TempDir()
	app := console.New("golara", "test")
	target := func() scaffold.Target {
		return scaffold.Target{Base: base, Now: func() time.Time { return fixedNow }}
	}
	if err := app.Register(scaffold.TableCommands(target)...); err != nil {
		t.Fatal(err)
	}
	return base, func(args ...string) (string, int) {
		t.Helper()
		out, code, err := app.Call(context.Background(), args[0], args[1:]...)
		if err != nil && code == 0 {
			code = 1
		}
		return out, code
	}
}

// The golara tool writes the table migrations the application binary
// writes, without booting an application.
func TestTableCommands(t *testing.T) {
	for _, tc := range []struct {
		command, alias, table string
		wants                 []string
	}{
		{"make:cache-table", "cache:table", "cache", []string{`s.Create(ctx, "cache"`, `s.Create(ctx, "cache_locks"`}},
		{"make:notifications-table", "notifications:table", "notifications", []string{`t.Morphs("notifiable")`}},
		{"make:queue-batches-table", "queue:batches-table", "job_batches", []string{`s.Create(ctx, "job_batches"`, `t.Integer("pending_jobs")`}},
		{"make:queue-failed-table", "queue:failed-table", "failed_jobs", []string{`s.Create(ctx, "failed_jobs"`, `t.String("uuid").Unique()`}},
		{"make:queue-table", "queue:table", "jobs", []string{`s.Create(ctx, "jobs"`, `t.UnsignedInteger("available_at")`}},
		{"make:session-table", "session:table", "sessions", []string{`s.Create(ctx, "sessions"`, `t.Integer("last_activity").Index()`}},
	} {
		t.Run(tc.command, func(t *testing.T) {
			base, run := tableEnv(t)
			out, code := run(tc.command)
			if code != 0 || !strings.Contains(out, "Migration created successfully.") {
				t.Fatalf("code %d:\n%s", code, out)
			}
			name := "2026_01_02_030405_create_" + tc.table + "_table"
			b, err := os.ReadFile(filepath.Join(base, "database", "migrations", name+".go"))
			if err != nil {
				t.Fatal(err)
			}
			src := string(b)
			for _, w := range append(tc.wants, `migrate.Register("`+name+`"`) {
				if !strings.Contains(src, w) {
					t.Errorf("the migration lacks %q:\n%s", w, src)
				}
			}
			if strings.Contains(src, "{{") {
				t.Errorf("a placeholder is left:\n%s", src)
			}
			if formatted, err := format.Source(b); err != nil || string(formatted) != src {
				t.Errorf("the migration is not gofmt-clean (%v)", err)
			}
			// A second run, by the alias, is refused.
			out, code = run(tc.alias)
			if code != 1 || !strings.Contains(out, "Migration already exists.") {
				t.Errorf("second run: code %d\n%s", code, out)
			}
		})
	}
}

// A new application's migrations already create the cache and queue
// tables.
func TestTableCommandsSeeTheSkeletonMigrations(t *testing.T) {
	base, run := tableEnv(t)
	dir := filepath.Join(base, "database", "migrations")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"0001_01_01_000001_create_cache_table.go", "0001_01_01_000002_create_jobs_table.go"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("package migrations\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []string{"make:cache-table", "make:queue-table", "make:queue-batches-table", "make:queue-failed-table"} {
		if out, code := run(c); code != 1 || !strings.Contains(out, "Migration already exists.") {
			t.Errorf("%s: code %d\n%s", c, code, out)
		}
	}
	// A renamed table is not the skeleton's.
	if out, code := run("make:queue-table", "--table=work"); code != 0 {
		t.Fatalf("code %d:\n%s", code, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "2026_01_02_030405_create_work_table.go"))
	if err != nil || !strings.Contains(string(b), `s.Create(ctx, "work"`) {
		t.Errorf("renamed table: %v\n%s", err, b)
	}
	if out, code := run("make:session-table", `--table=a"b`); code == 0 || !strings.Contains(out, "is not valid") {
		t.Errorf("an invalid table name: code %d\n%s", code, out)
	}
	// The tables with a fixed name take no --table.
	if _, code := run("make:notifications-table", "--table=x"); code == 0 {
		t.Error("make:notifications-table accepted --table")
	}
}
