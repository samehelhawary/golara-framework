package strata

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
)

// intMember is testMember on its own table, so the integration tests do
// not collide with other packages' tests sharing the database.
type intMember testMember

func init() {
	mm, _ := MetaOf[*testMember]()
	Register(&Meta[*intMember]{
		Name: "Member", Table: "strata_members", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true, Columns: mm.Columns,
		Ptr:   func(m *intMember, i int) any { return mm.Ptr((*testMember)(m), i) },
		Value: func(m *intMember, i int) any { return mm.Value((*testMember)(m), i) },
		Model: func(m *intMember) *Model { return &m.Model },
	})
}

// memberDrivers lists the servers the member tests run on, with the
// environment variable that overrides each default URL.
var memberDrivers = []struct{ driver, env, url, create string }{
	{"pgsql", "GOLARA_DB_PGSQL_URL", "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable",
		`create table strata_members (id bigserial primary key, name varchar(100) not null,
		role varchar(20) not null default 'member', level bigint not null default 3, active boolean not null default true,
		seen timestamp null, created_at timestamp null, updated_at timestamp null)`},
	{"mysql", "GOLARA_DB_MYSQL_URL", "mysql://root@127.0.0.1:3306/golara",
		`create table strata_members (id bigint unsigned auto_increment primary key, name varchar(100) not null,
		role varchar(20) not null default 'member', level bigint not null default 3, active boolean not null default true,
		seen datetime null, created_at datetime null, updated_at datetime null) engine=InnoDB`},
	{"mariadb", "GOLARA_DB_MARIADB_URL", "mariadb://root@127.0.0.1:3307/golara",
		`create table strata_members (id bigint unsigned auto_increment primary key, name varchar(100) not null,
		role varchar(20) not null default 'member', level bigint not null default 3, active boolean not null default true,
		seen datetime null, created_at datetime null, updated_at datetime null) engine=InnoDB`},
}

// eachMemberServer runs fn against every server, with a fresh
// strata_members table.
func eachMemberServer(t *testing.T, fn func(t *testing.T, ctx context.Context, conn *database.Connection)) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	for _, d := range memberDrivers {
		t.Run(d.driver, func(t *testing.T) {
			url := d.url
			if u := os.Getenv(d.env); u != "" {
				url = u
			}
			raw := map[string]any{"url": url, "timezone": "+00:00"}
			if d.driver == "pgsql" {
				raw["timezone"] = "UTC"
			}
			cfg, err := database.ParseConnectionConfig(d.driver, raw)
			must(t, err)
			m := database.NewManager(database.Config{Default: d.driver, Connections: map[string]database.ConnectionConfig{d.driver: cfg}})
			prev := database.SetDefault(m)
			t.Cleanup(func() {
				database.SetDefault(prev)
				_ = m.Close()
			})
			conn, err := m.Connection()
			must(t, err)
			ctx := context.Background()
			must(t, conn.Statement(ctx, "drop table if exists strata_members"))
			must(t, conn.Statement(ctx, d.create))
			t.Cleanup(func() { _ = conn.Statement(context.Background(), "drop table if exists strata_members") })
			fn(t, ctx, conn)
		})
	}
}

// UseDatabaseDefaults on PostgreSQL, MySQL and MariaDB: the zero fields it
// names are left out of the insert and read back from the row.
func TestIntegrationUseDatabaseDefaults(t *testing.T) {
	meta, err := MetaOf[*intMember]()
	must(t, err)
	eachMemberServer(t, func(t *testing.T, ctx context.Context, conn *database.Connection) {
		meta.dbDefaults.Store(nil)
		t.Cleanup(func() { meta.dbDefaults.Store(nil) })

		plain := &intMember{Name: "a"}
		must(t, Create(ctx, plain))
		if f, err := FindOrFail[*intMember](ctx, plain.ID); err != nil || f.Role != "" || f.Level != 0 || f.Active {
			t.Fatalf("without the option the zero values are stored, got %+v %v", f, err)
		}

		must(t, UseDatabaseDefaults[*intMember]("role", "level", "active"))
		m := &intMember{Name: "b"}
		must(t, Create(ctx, m))
		if m.Role != "member" || m.Level != 3 || !m.Active || IsDirty(m) {
			t.Fatalf("after the insert: %+v, dirty %v", m, Dirty(m))
		}
		f, err := FindOrFail[*intMember](ctx, m.ID)
		must(t, err)
		if f.Role != "member" || f.Level != 3 || !f.Active {
			t.Fatalf("stored: %+v", f)
		}

		set := &intMember{Name: "c", Role: "admin", Level: 9}
		must(t, Create(ctx, set))
		set.Level = 0
		must(t, Save(ctx, set))
		if f, _ := FindOrFail[*intMember](ctx, set.ID); f.Level != 0 || f.Role != "admin" || !f.Active {
			t.Fatalf("after the update: %+v", f)
		}

		// MySQL has no "insert ... returning", so SaveOrIgnore is an error
		// there, as documented.
		ig := &intMember{Name: "d"}
		ok, err := SaveOrIgnore(ctx, ig)
		if conn.DriverName() == "mysql" {
			if err == nil {
				t.Fatal("SaveOrIgnore on MySQL: no error")
			}
		} else if err != nil || !ok || ig.Role != "member" {
			t.Fatalf("SaveOrIgnore: %v %v %q", ok, err, ig.Role)
		}
	})
}

// SetLocation on PostgreSQL, MySQL and MariaDB: timestamps are stamped in
// the configured zone, and loaded times keep their instant in that zone.
func TestIntegrationSetLocation(t *testing.T) {
	eachMemberServer(t, func(t *testing.T, ctx context.Context, conn *database.Connection) {
		loc := time.FixedZone("app", 5*3600)
		prev := SetLocation(loc)
		t.Cleanup(func() { SetLocation(prev) })

		m := &intMember{Name: "a"}
		must(t, Create(ctx, m))
		if m.CreatedAt.Location() != loc {
			t.Fatalf("stamped in %v, want %v", m.CreatedAt.Location(), loc)
		}
		got, err := FindOrFail[*intMember](ctx, m.ID)
		must(t, err)
		// The column keeps whole seconds or microseconds, depending on
		// the server.
		if d := got.CreatedAt.Sub(m.CreatedAt); d < -time.Second || d > time.Second || got.CreatedAt.Location() != loc {
			t.Fatalf("created_at read back as %v, written %v", got.CreatedAt, m.CreatedAt)
		}

		at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.FixedZone("other", -3*3600))
		must(t, conn.Statement(ctx, "insert into strata_members (name, seen, created_at) values (?, ?, ?)", "raw", at, at))
		f, err := Query[*intMember](ctx).Where("name", "raw").FirstOrFail(ctx)
		must(t, err)
		if !f.CreatedAt.Equal(at) || f.CreatedAt.Location() != loc {
			t.Fatalf("created_at: %v, want %v in %v", f.CreatedAt, at, loc)
		}
		if f.Seen == nil || !f.Seen.Equal(at) || f.Seen.Location() != loc {
			t.Fatalf("seen: %v", f.Seen)
		}
		if !f.UpdatedAt.IsZero() || IsDirty(f) {
			t.Fatalf("updated_at %v, dirty %v", f.UpdatedAt, Dirty(f))
		}
	})
}
