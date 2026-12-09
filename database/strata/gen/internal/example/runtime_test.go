package example

import (
	"context"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	strata "github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// TestGeneratedModelsWithRuntime drives the generated User model through
// the strata runtime: create, find, dirty update and typed queries.
func TestGeneratedModelsWithRuntime(t *testing.T) {
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() { database.SetDefault(prev); _ = m.Close() })
	clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	ctx := chrono.WithClock(context.Background(), clock)
	if err := database.Conn().Statement(ctx, `create table users (id integer primary key autoincrement, created_at datetime, updated_at datetime,
		name text, email text, bio text, is_admin integer, age integer, score real, small integer, count integer, meta blob,
		born datetime, seen datetime, role text, level text, status integer, tags blob)`); err != nil {
		t.Fatal(err)
	}

	u := User{Name: "Taylor", Email: "t@example.com", Role: "admin", Age: 40}
	if err := strata.Create(ctx, &u); err != nil {
		t.Fatal(err)
	}
	if u.ID == 0 || u.CreatedAt.IsZero() || !strata.Exists(&u) {
		t.Fatalf("after create: id=%d created=%v", u.ID, u.CreatedAt)
	}

	got, err := strata.FindOrFail[User](ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Taylor" || got.Role != "admin" || got.Bio != nil || got.Age != 40 {
		t.Fatalf("found = %+v", got)
	}

	clock.Travel(time.Hour)
	got.Age = 41
	if !strata.IsDirty(&got) || len(strata.GetDirty(&got)) != 1 {
		t.Fatalf("dirty = %v", strata.GetDirty(&got))
	}
	var sqls []string
	database.Conn().Listen(func(_ context.Context, e database.QueryExecuted) { sqls = append(sqls, e.SQL) })
	if err := strata.Save(ctx, &got); err != nil {
		t.Fatal(err)
	}
	if len(sqls) != 1 || sqls[0] != `update "users" set "updated_at" = ?, "age" = ? where "id" = ?` {
		t.Errorf("save SQL = %q, want only the dirty column and updated_at", sqls)
	}
	if !got.UpdatedAt.Equal(clock.Now()) || got.CreatedAt.Equal(got.UpdatedAt) {
		t.Errorf("timestamps created=%v updated=%v", got.CreatedAt, got.UpdatedAt)
	}
	sqls = nil
	if err := strata.Save(ctx, &got); err != nil || len(sqls) != 0 {
		t.Errorf("clean save ran %q, %v", sqls, err)
	}

	admins, err := strata.Query[User](ctx).Where(UserColRole, "admin").Where(UserColAge, ">", 40).Get(ctx)
	if err != nil || len(admins) != 1 || admins[0].Age != 41 {
		t.Fatalf("query = %+v, %v", admins, err)
	}
	if _, err := strata.FindOrFail[User](ctx, 999); err == nil || err.Error() != "No query results for model [User] 999" {
		t.Errorf("missing = %v", err)
	}
}
