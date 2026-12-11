package factory_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/database/strata/factory"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// The factory tests use users with posts (soft deleting, with morph
// comments), a profile and roles through a pivot; their Metas are written
// by hand from field lists.

type fUser struct {
	strata.IDModel
	Name    string
	Email   string
	Role    string
	Posts   []*fPost
	Roles   []*fRole
	Profile *fProfile
}

type fPost struct {
	strata.IDModel
	strata.SoftDeletes
	UserID   int64
	Title    string
	Author   *fUser
	Comments []*fComment
}

type fRole struct {
	strata.IDModel
	Name string
}

type fProfile struct {
	strata.Model
	ID     int64
	UserID int64
	Bio    string
}

type fComment struct {
	strata.IDModel
	CommentableType string
	CommentableID   int64
	Body            string
	Commentable     *strata.Morph
}

type fTicket struct {
	strata.ULIDModel
	Title string
	Seen  int64
}

var fUserRel = struct {
	Posts   *strata.Relation[*fUser, *fPost]
	Roles   *strata.Relation[*fUser, *fRole]
	Profile *strata.Relation[*fUser, *fProfile]
}{
	Posts:   &strata.Relation[*fUser, *fPost]{Name: "posts", Kind: strata.HasMany, Many: func(m *fUser) *[]*fPost { return &m.Posts }},
	Roles:   &strata.Relation[*fUser, *fRole]{Name: "roles", Kind: strata.BelongsToMany, Table: "f_role_user", ForeignPivotKey: "user_id", RelatedPivotKey: "role_id", PivotColumns: []string{"active"}, Many: func(m *fUser) *[]*fRole { return &m.Roles }},
	Profile: &strata.Relation[*fUser, *fProfile]{Name: "profile", Kind: strata.HasOne, One: func(m *fUser) **fProfile { return &m.Profile }},
}

var fPostRel = struct {
	Author   *strata.Relation[*fPost, *fUser]
	Comments *strata.Relation[*fPost, *fComment]
}{
	Author:   &strata.Relation[*fPost, *fUser]{Name: "author", Kind: strata.BelongsTo, ForeignKey: "user_id", One: func(m *fPost) **fUser { return &m.Author }},
	Comments: &strata.Relation[*fPost, *fComment]{Name: "comments", Kind: strata.MorphMany, MorphName: "commentable", Many: func(m *fPost) *[]*fComment { return &m.Comments }},
}

var fCommentRel = struct {
	Commentable *strata.Relation[*fComment, *strata.Morph]
}{
	Commentable: &strata.Relation[*fComment, *strata.Morph]{Name: "commentable", Kind: strata.MorphTo, One: func(m *fComment) **strata.Morph { return &m.Commentable }},
}

// meta builds a Meta from the column names and a function returning the
// field pointers in the same order.
func meta[T any](name, table string, cols []string, fields func(m T) []any, state func(m T) *strata.State) *strata.Meta[T] {
	return &strata.Meta[T]{
		Name: name, Table: table, PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		Columns:  cols,
		Guarded:  []string{"*"},
		Ptr:      func(m T, i int) any { return fields(m)[i] },
		Value:    func(m T, i int) any { return deref(fields(m)[i]) },
		State:    state,
		Fillable: nil,
	}
}

func deref(p any) any {
	switch v := p.(type) {
	case *int64:
		return *v
	case *string:
		return *v
	case *time.Time:
		return *v
	case **time.Time:
		return *v
	}
	panic(fmt.Sprintf("deref %T", p))
}

func init() {
	u := meta("User", "f_users", []string{"id", "name", "email", "role", "created_at", "updated_at"},
		func(m *fUser) []any { return []any{&m.ID, &m.Name, &m.Email, &m.Role, &m.CreatedAt, &m.UpdatedAt} },
		func(m *fUser) *strata.State { return m.StrataState() })
	u.Relations = []strata.Relationship[*fUser]{fUserRel.Posts, fUserRel.Roles, fUserRel.Profile}
	strata.Register(u)

	p := meta("Post", "f_posts", []string{"id", "user_id", "title", "deleted_at", "created_at", "updated_at"},
		func(m *fPost) []any {
			return []any{&m.ID, &m.UserID, &m.Title, &m.DeletedAt, &m.CreatedAt, &m.UpdatedAt}
		},
		func(m *fPost) *strata.State { return m.StrataState() })
	p.SoftDelete = "deleted_at"
	p.Relations = []strata.Relationship[*fPost]{fPostRel.Author, fPostRel.Comments}
	strata.Register(p)

	strata.Register(meta("Role", "f_roles", []string{"id", "name", "created_at", "updated_at"},
		func(m *fRole) []any { return []any{&m.ID, &m.Name, &m.CreatedAt, &m.UpdatedAt} },
		func(m *fRole) *strata.State { return m.StrataState() }))

	pr := meta("Profile", "f_profiles", []string{"id", "user_id", "bio"},
		func(m *fProfile) []any { return []any{&m.ID, &m.UserID, &m.Bio} },
		func(m *fProfile) *strata.State { return m.StrataState() })
	pr.Timestamps, pr.CreatedAt, pr.UpdatedAt = false, "", ""
	strata.Register(pr)

	c := meta("Comment", "f_comments", []string{"id", "commentable_type", "commentable_id", "body", "created_at", "updated_at"},
		func(m *fComment) []any {
			return []any{&m.ID, &m.CommentableType, &m.CommentableID, &m.Body, &m.CreatedAt, &m.UpdatedAt}
		},
		func(m *fComment) *strata.State { return m.StrataState() })
	c.Relations = []strata.Relationship[*fComment]{fCommentRel.Commentable}
	strata.Register(c)

	tk := meta("Ticket", "f_tickets", []string{"id", "title", "seen", "created_at", "updated_at"},
		func(m *fTicket) []any { return []any{&m.ID, &m.Title, &m.Seen, &m.CreatedAt, &m.UpdatedAt} },
		func(m *fTicket) *strata.State { return m.StrataState() })
	tk.KeyType, tk.Incrementing, tk.UniqueIDs, tk.ReadOnly = "string", false, "ulid", []string{"seen"}
	strata.Register(tk)

	strata.MorphAlias[*fPost]("post")
}

var tables = []string{
	"create table f_users (id integer primary key autoincrement, name text not null, email text not null, role text not null, created_at datetime, updated_at datetime)",
	"create table f_posts (id integer primary key autoincrement, user_id integer not null, title text not null, deleted_at datetime, created_at datetime, updated_at datetime)",
	"create table f_roles (id integer primary key autoincrement, name text not null, created_at datetime, updated_at datetime)",
	"create table f_role_user (user_id integer not null, role_id integer not null, active integer)",
	"create table f_profiles (id integer primary key autoincrement, user_id integer not null, bio text not null)",
	"create table f_comments (id integer primary key autoincrement, commentable_type text not null, commentable_id integer not null, body text not null, created_at datetime, updated_at datetime)",
	"create table f_tickets (id text primary key, title text not null, seen integer not null default 0, created_at datetime, updated_at datetime)",
}

// setup opens an in-memory SQLite database with the test tables and
// returns a context with a fixed clock.
func setup(t *testing.T) (context.Context, *database.Connection) {
	t.Helper()
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	must(t, err)
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() {
		database.SetDefault(prev)
		_ = m.Close()
	})
	conn, err := m.Connection()
	must(t, err)
	ctx := chrono.WithClock(context.Background(), chrono.NewFake(time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)))
	for _, s := range tables {
		must(t, conn.Statement(ctx, s))
	}
	factory.SeedT(t)
	return ctx, conn
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, conn *database.Connection, sql string) int64 {
	t.Helper()
	v, err := conn.Scalar(context.Background(), sql)
	must(t, err)
	n, ok := v.(int64)
	if !ok {
		t.Fatalf("%s = %T %v", sql, v, v)
	}
	return n
}

var (
	userFactory = factory.New(func(f *factory.F) *fUser {
		return &fUser{Name: f.Name(), Email: f.Email(), Role: "member"}
	}).Define("admin", func(u *fUser) { u.Role = "admin" })

	postFactory = factory.New(func(f *factory.F) *fPost {
		return &fPost{Title: f.Sentence(3)}
	})

	roleFactory = factory.New(func(f *factory.F) *fRole { return &fRole{Name: f.JobTitle()} })

	profileFactory = factory.New(func(f *factory.F) *fProfile { return &fProfile{Bio: f.Sentence(5)} })

	commentFactory = factory.New(func(f *factory.F) *fComment { return &fComment{Body: f.Sentence(4)} })
)
