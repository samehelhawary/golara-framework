package strata

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// The relation tests use users with posts, a profile and an avatar;
// posts with an author (touching it) and comments; comments that touch
// their post. Their Metas are written by hand, as the generator writes
// them.

type rlUser struct {
	IDModel
	Name    string
	Posts   []*rlPost
	Profile *rlProfile
	Avatar  *rlProfile
}

type rlPost struct {
	IDModel
	UserID    int64
	Title     string
	Published bool
	Author    *rlUser
	Comments  []*rlComment
}

type rlComment struct {
	IDModel
	PostID int64
	Body   string
	Post   *rlPost
}

type rlProfile struct {
	Model
	ID     int64
	UserID *int64
	Bio    string
}

var rlUserRel = struct {
	Posts, Mine *Relation[*rlUser, *rlPost]
	Profile     *Relation[*rlUser, *rlProfile]
	Avatar      *Relation[*rlUser, *rlProfile]
}{
	Posts:   &Relation[*rlUser, *rlPost]{Name: "posts", Kind: HasMany, Many: func(m *rlUser) *[]*rlPost { return &m.Posts }},
	Mine:    &Relation[*rlUser, *rlPost]{Name: "mine", Kind: HasMany, Many: func(m *rlUser) *[]*rlPost { return &m.Posts }},
	Profile: &Relation[*rlUser, *rlProfile]{Name: "profile", Kind: HasOne, One: func(m *rlUser) **rlProfile { return &m.Profile }},
	Avatar:  &Relation[*rlUser, *rlProfile]{Name: "avatar", Kind: HasOne, WithDefault: true, One: func(m *rlUser) **rlProfile { return &m.Avatar }},
}

var rlPostRel = struct {
	Author   *Relation[*rlPost, *rlUser]
	Comments *Relation[*rlPost, *rlComment]
}{
	Author:   &Relation[*rlPost, *rlUser]{Name: "author", Kind: BelongsTo, ForeignKey: "user_id", Touch: true, One: func(m *rlPost) **rlUser { return &m.Author }},
	Comments: &Relation[*rlPost, *rlComment]{Name: "comments", Kind: HasMany, Many: func(m *rlPost) *[]*rlComment { return &m.Comments }},
}

var rlCommentRel = struct {
	Post *Relation[*rlComment, *rlPost]
}{
	Post: &Relation[*rlComment, *rlPost]{Name: "post", Kind: BelongsTo, Touch: true, One: func(m *rlComment) **rlPost { return &m.Post }},
}

func init() {
	Register(&Meta[*rlUser]{
		Name: "User", Table: "rl_users", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		Columns:   []string{"id", "name", "created_at", "updated_at"},
		Fillable:  []string{"name"},
		Relations: []Relationship[*rlUser]{rlUserRel.Posts, rlUserRel.Profile, rlUserRel.Avatar},
		Ptr: func(m *rlUser, i int) any {
			switch i {
			case 0:
				return &m.ID
			case 1:
				return &m.Name
			case 2:
				return &m.CreatedAt
			}
			return &m.UpdatedAt
		},
		Value: func(m *rlUser, i int) any {
			switch i {
			case 0:
				return m.ID
			case 1:
				return m.Name
			case 2:
				return m.CreatedAt
			}
			return m.UpdatedAt
		},
		State: func(m *rlUser) *State { return m.StrataState() },
	})
	Register(&Meta[*rlPost]{
		Name: "Post", Table: "rl_posts", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		Columns:   []string{"id", "user_id", "title", "published", "created_at", "updated_at"},
		Fillable:  []string{"title", "published"},
		Relations: []Relationship[*rlPost]{rlPostRel.Author, rlPostRel.Comments},
		Ptr: func(m *rlPost, i int) any {
			switch i {
			case 0:
				return &m.ID
			case 1:
				return &m.UserID
			case 2:
				return &m.Title
			case 3:
				return &m.Published
			case 4:
				return &m.CreatedAt
			}
			return &m.UpdatedAt
		},
		Value: func(m *rlPost, i int) any {
			switch i {
			case 0:
				return m.ID
			case 1:
				return m.UserID
			case 2:
				return m.Title
			case 3:
				return m.Published
			case 4:
				return m.CreatedAt
			}
			return m.UpdatedAt
		},
		State: func(m *rlPost) *State { return m.StrataState() },
	})
	Register(&Meta[*rlComment]{
		Name: "Comment", Table: "rl_comments", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		Columns:   []string{"id", "post_id", "body", "created_at", "updated_at"},
		Fillable:  []string{"body"},
		Relations: []Relationship[*rlComment]{rlCommentRel.Post},
		Ptr: func(m *rlComment, i int) any {
			return []any{&m.ID, &m.PostID, &m.Body, &m.CreatedAt, &m.UpdatedAt}[i]
		},
		Value: func(m *rlComment, i int) any { return []any{m.ID, m.PostID, m.Body, m.CreatedAt, m.UpdatedAt}[i] },
		State: func(m *rlComment) *State { return m.StrataState() },
	})
	Register(&Meta[*rlProfile]{
		Name: "Profile", Table: "rl_profiles", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns:  []string{"id", "user_id", "bio"},
		Fillable: []string{"bio"},
		Ptr: func(m *rlProfile, i int) any {
			return []any{&m.ID, &m.UserID, &m.Bio}[i]
		},
		Value: func(m *rlProfile, i int) any { return []any{m.ID, m.UserID, m.Bio}[i] },
		State: func(m *rlProfile) *State { return m.StrataState() },
	})
}

var rlTables = []string{
	`create table rl_users (id integer primary key autoincrement, name text not null, created_at datetime, updated_at datetime)`,
	`create table rl_posts (id integer primary key autoincrement, user_id integer, title text not null, published boolean not null default 0, created_at datetime, updated_at datetime)`,
	`create table rl_comments (id integer primary key autoincrement, post_id integer, body text not null, created_at datetime, updated_at datetime)`,
	`create table rl_profiles (id integer primary key autoincrement, user_id integer unique, bio text not null)`,
}

// queryLog records the SQL the default connection runs.
type queryLog struct{ sql []string }

func (l *queryLog) reset()     { l.sql = nil }
func (l *queryLog) count() int { return len(l.sql) }

// rlSetup creates the tables on an in-memory SQLite connection with a
// fake clock in the returned context, and logs the queries.
func rlSetup(t testing.TB) (context.Context, *chrono.Fake, *queryLog) {
	t.Helper()
	conn := setup(t)
	clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	ctx := chrono.WithClock(context.Background(), clock)
	for _, s := range rlTables {
		must(t, conn.Statement(ctx, s))
	}
	log := &queryLog{}
	conn.Listen(func(_ context.Context, e database.QueryExecuted) { log.sql = append(log.sql, e.SQL) })
	return ctx, clock, log
}

// rlSeed creates users with posts per user and comments per post.
func rlSeed(ctx context.Context, t testing.TB, users, posts, comments int) []*rlUser {
	t.Helper()
	ctx = Unguarded(ctx)
	out := make([]*rlUser, users)
	for u := range users {
		out[u] = &rlUser{Name: fmt.Sprintf("u%d", u+1)}
		must(t, Create(ctx, out[u]))
		for p := range posts {
			post, err := rlUserRel.Posts.Create(ctx, out[u], map[string]any{"title": fmt.Sprintf("u%d-p%d", u+1, p+1)})
			must(t, err)
			for c := range comments {
				_, err := rlPostRel.Comments.Create(ctx, post, map[string]any{"body": fmt.Sprintf("u%d-p%d-c%d", u+1, p+1, c+1)})
				must(t, err)
			}
		}
	}
	return out
}
