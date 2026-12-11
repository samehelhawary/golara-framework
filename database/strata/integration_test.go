package strata

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
)

// intUser is testUser on its own table, so the integration tests do not
// collide with other packages' tests sharing the database.
type intUser testUser

func init() {
	um, _ := MetaOf[*testUser]()
	Register(&Meta[*intUser]{
		Name: "User", Table: "strata_users", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true, Columns: um.Columns,
		Ptr:   func(m *intUser, i int) any { return um.Ptr((*testUser)(m), i) },
		Value: func(m *intUser, i int) any { return um.Value((*testUser)(m), i) },
		State: func(m *intUser) *State { return m.StrataState() },
	})
}

// The integration tests run against the docker compose services:
//
//	docker compose up -d postgres mysql
//	GOLARA_DB_INTEGRATION=1 go test ./database/strata/
//
// GOLARA_DB_PGSQL_URL and GOLARA_DB_MYSQL_URL override the default URLs.
func integrationManager(t *testing.T, driver string) *database.Connection {
	t.Helper()
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	raw := map[string]any{"url": "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable", "timezone": "UTC", "search_path": "public"}
	env := "GOLARA_DB_PGSQL_URL"
	if driver == "mysql" {
		raw = map[string]any{"url": "mysql://root@127.0.0.1:3306/golara", "timezone": "+00:00", "charset": "utf8mb4", "collation": "utf8mb4_unicode_ci", "strict": true}
		env = "GOLARA_DB_MYSQL_URL"
	}
	if u := os.Getenv(env); u != "" {
		raw["url"] = u
	}
	cfg, err := database.ParseConnectionConfig(driver, raw)
	must(t, err)
	m := database.NewManager(database.Config{Default: driver, Connections: map[string]database.ConnectionConfig{driver: cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() {
		database.SetDefault(prev)
		_ = m.Close()
	})
	conn, err := m.Connection()
	must(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	must(t, conn.Ping(ctx))
	create := `create table strata_users (id bigserial primary key, name varchar(100) not null, email varchar(100) not null unique,
		votes bigint not null default 0, bio text, active boolean not null default false, score double precision not null default 0,
		born timestamp null, created_at timestamp null, updated_at timestamp null)`
	if driver == "mysql" {
		create = `create table strata_users (id bigint unsigned auto_increment primary key, name varchar(100) not null, email varchar(100) not null unique,
			votes bigint not null default 0, bio text, active boolean not null default false, score double not null default 0,
			born datetime null, created_at datetime null, updated_at datetime null) engine=InnoDB`
	}
	bg := context.Background()
	must(t, conn.Statement(bg, "drop table if exists strata_users"))
	must(t, conn.Statement(bg, create))
	t.Cleanup(func() { _ = conn.Statement(context.Background(), "drop table if exists strata_users") })
	return conn
}

// Source: DatabaseEloquentIntegrationTest::testBasicModelRetrieval, testCreateOrFirst,
// testCreateOrFirstWithinTransaction, testUpdateOrCreate (on PostgreSQL and MySQL)
func TestIntegration(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			conn := integrationManager(t, driver)
			ctx, _ := clockCtx()
			u := intUser{Name: "a", Email: "a@x", Score: 1.5, Active: true}
			must(t, Create(ctx, &u))
			v := intUser{Name: "b", Email: "b@x"}
			must(t, Create(ctx, &v))
			if u.ID != 1 || v.ID != 2 {
				t.Fatalf("insert ids = %d %d", u.ID, v.ID)
			}
			got, err := FindOrFail[*intUser](ctx, 1)
			must(t, err)
			if got.Name != "a" || !got.Active || got.Score != 1.5 || !got.CreatedAt.Equal(t0.Truncate(time.Second)) || IsDirty(got) {
				t.Errorf("found = %+v dirty %v", got, GetDirty(got))
			}
			got.Votes = 3
			must(t, Save(ctx, got))

			_, err = Query[*intUser](ctx).Upsert(ctx, []map[string]any{
				{"email": "a@x", "name": "a2"}, {"email": "c@x", "name": "c"},
			}, []string{"email"}, []any{"name"})
			must(t, err)
			if n, _ := Query[*intUser](ctx).Count(ctx); n != 3 {
				t.Errorf("count after upsert = %d", n)
			}

			e, err := Query[*intUser](ctx).CreateOrFirst(ctx, map[string]any{"email": "a@x"}, map[string]any{"name": "dup"})
			must(t, err)
			if e.ID != 1 || e.Name != "a2" || e.Votes != 3 {
				t.Errorf("CreateOrFirst = %+v", e)
			}
			must(t, conn.Transaction(ctx, func(ctx context.Context) error {
				e, err := Query[*intUser](ctx).CreateOrFirst(ctx, map[string]any{"email": "b@x"}, map[string]any{"name": "dup"})
				if err != nil || e.ID != 2 {
					t.Errorf("CreateOrFirst in tx = %+v %v", e, err)
				}
				// The transaction is still usable after the failed insert.
				_, err = Query[*intUser](ctx).Create(ctx, map[string]any{"email": "d@x", "name": "d"})
				return err
			}))
			up, err := Query[*intUser](ctx).UpdateOrCreate(ctx, map[string]any{"email": "d@x"}, map[string]any{"votes": 9})
			must(t, err)
			if up.Votes != 9 || WasRecentlyCreated(up) {
				t.Errorf("UpdateOrCreate = %+v", up)
			}
		})
	}
}
