package strata

import (
	"context"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
)

// testUser is a model whose Meta is written by hand, the way "golara gen
// models" generates it.
type testUser struct {
	IDModel
	Name   string
	Email  string
	Votes  int64
	Bio    *string
	Active bool
	Score  float64
	Born   *time.Time
}

func init() {
	Register(&Meta[*testUser]{
		Name: "User", Table: "users", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		Columns: []string{"id", "name", "email", "votes", "bio", "active", "score", "born", "created_at", "updated_at"},
		Ptr: func(m *testUser, i int) any {
			switch i {
			case 0:
				return &m.ID
			case 1:
				return &m.Name
			case 2:
				return &m.Email
			case 3:
				return &m.Votes
			case 4:
				return &m.Bio
			case 5:
				return &m.Active
			case 6:
				return &m.Score
			case 7:
				return &m.Born
			case 8:
				return &m.CreatedAt
			case 9:
				return &m.UpdatedAt
			}
			return nil
		},
		Value: func(m *testUser, i int) any {
			switch i {
			case 0:
				return m.ID
			case 1:
				return m.Name
			case 2:
				return m.Email
			case 3:
				return m.Votes
			case 4:
				return m.Bio
			case 5:
				return m.Active
			case 6:
				return m.Score
			case 7:
				return m.Born
			case 8:
				return m.CreatedAt
			case 9:
				return m.UpdatedAt
			}
			return nil
		},
		State: func(m *testUser) *State { return m.StrataState() },
	})
	Register(&Meta[*testTag]{
		Name: "Tag", Table: "tags", PrimaryKey: "slug", KeyType: "string",
		Columns: []string{"slug", "label"},
		Ptr: func(m *testTag, i int) any {
			if i == 0 {
				return &m.Slug
			}
			return &m.Label
		},
		Value: func(m *testTag, i int) any {
			if i == 0 {
				return m.Slug
			}
			return m.Label
		},
		State: func(m *testTag) *State { return m.StrataState() },
	})
}

// testTag has a string key, no timestamps and no dirty tracking.
type testTag struct {
	Model
	Slug  string
	Label string
}

// unregistered is never registered.
type unregistered struct{ Model }

const usersTable = `create table users (
	id integer primary key autoincrement,
	name text not null,
	email text not null unique,
	votes integer not null default 0,
	bio text,
	active boolean not null default 0,
	score real not null default 0,
	born datetime,
	created_at datetime,
	updated_at datetime
)`

// setup installs an in-memory SQLite manager as the default, with the
// users and tags tables, and returns the connection.
func setup(t testing.TB) *database.Connection {
	t.Helper()
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() {
		database.SetDefault(prev)
		_ = m.Close()
	})
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, s := range []string{usersTable, "create table tags (slug text primary key, label text not null)"} {
		if err := conn.Statement(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	return conn
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func seedUsers(t testing.TB, names ...string) []*testUser {
	t.Helper()
	ctx := context.Background()
	out := make([]*testUser, len(names))
	for i, n := range names {
		out[i] = &testUser{Name: n, Email: n + "@example.com", Votes: int64(i + 1)}
		must(t, Create(ctx, out[i]))
	}
	return out
}

func names(users []*testUser) []string {
	out := make([]string, len(users))
	for i, u := range users {
		out[i] = u.Name
	}
	return out
}
