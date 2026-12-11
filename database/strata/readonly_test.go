package strata

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// roAuthor has a ReadOnly posts_count column: it holds a computed select
// (here a subquery; in slice 5 WithCount) and is never written.
type roAuthor struct {
	Model
	ID         int64
	Name       string
	PostsCount int64
}

// roCode is keyed by a string, so inserts take the plain path.
type roCode struct {
	Model
	Code  string
	Uses  int64
	Label string
}

func init() {
	Register(&Meta[*roAuthor]{
		Name: "Author", Table: "ro_authors", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns:  []string{"id", "name", "posts_count"},
		ReadOnly: []string{"posts_count", "no_such_column"},
		Ptr:      func(m *roAuthor, i int) any { return []any{&m.ID, &m.Name, &m.PostsCount}[i] },
		Value:    func(m *roAuthor, i int) any { return []any{m.ID, m.Name, m.PostsCount}[i] },
		State:    func(m *roAuthor) *State { return m.StrataState() },
	})
	Register(&Meta[*roCode]{
		Name: "Code", Table: "ro_codes", PrimaryKey: "code", KeyType: "string", Track: true,
		Columns:  []string{"code", "uses", "label"},
		Guarded:  []string{"*"},
		ReadOnly: []string{"uses"},
		Ptr:      func(m *roCode, i int) any { return []any{&m.Code, &m.Uses, &m.Label}[i] },
		Value:    func(m *roCode, i int) any { return []any{m.Code, m.Uses, m.Label}[i] },
		State:    func(m *roCode) *State { return m.StrataState() },
	})
}

func roSetup(t *testing.T) (context.Context, *queryLog) {
	t.Helper()
	conn := setup(t)
	ctx := context.Background()
	for _, s := range []string{
		"create table ro_authors (id integer primary key autoincrement, name text not null)",
		"create table ro_posts (id integer primary key autoincrement, author_id integer not null)",
		"create table ro_codes (code text primary key, label text not null)",
	} {
		must(t, conn.Statement(ctx, s))
	}
	log := &queryLog{}
	conn.Listen(func(_ context.Context, e database.QueryExecuted) { log.sql = append(log.sql, e.SQL) })
	return ctx, log
}

// ReadOnly columns are left out of inserts (both insert paths) and
// updates, and never count as dirty.
func TestReadOnlyWrites(t *testing.T) {
	ctx, log := roSetup(t)
	a := roAuthor{Name: "Ann", PostsCount: 7}
	must(t, Create(ctx, &a))
	c := roCode{Code: "x1", Uses: 3, Label: "first"}
	must(t, Create(ctx, &c))
	if strings.Contains(log.sql[0], "posts_count") || strings.Contains(log.sql[1], "uses") {
		t.Fatalf("inserts = %q", log.sql)
	}
	if a.ID != 1 || a.PostsCount != 7 {
		t.Errorf("author = %+v", a)
	}

	// Changing a ReadOnly field alone writes nothing.
	log.reset()
	a.PostsCount = 9
	if IsDirty(&a) || IsDirty(&a, "posts_count") || len(GetDirty(&a)) != 0 {
		t.Errorf("read-only field is dirty: %v", GetDirty(&a))
	}
	must(t, Save(ctx, &a))
	if log.count() != 0 {
		t.Errorf("clean save ran %q", log.sql)
	}
	a.Name = "Anna"
	must(t, Save(ctx, &a))
	if log.count() != 1 || strings.Contains(log.sql[0], "posts_count") || !WasChanged(&a, "name") || WasChanged(&a, "posts_count") {
		t.Errorf("update = %q, changes %v", log.sql, GetChanges(&a))
	}
	if _, ok := GetOriginal(&a)["posts_count"]; ok {
		t.Errorf("original = %v", GetOriginal(&a))
	}
}

// A plain select leaves the field zero; a select that computes it fills
// it, and the loaded model is clean.
func TestReadOnlyScan(t *testing.T) {
	ctx, _ := roSetup(t)
	a := roAuthor{Name: "Ann"}
	must(t, Create(ctx, &a))
	conn, err := database.Default().Connection()
	must(t, err)
	for range 3 {
		must(t, conn.Statement(ctx, "insert into ro_posts (author_id) values (?)", a.ID))
	}
	plain, err := FindOrFail[*roAuthor](ctx, a.ID)
	must(t, err)
	if plain.PostsCount != 0 {
		t.Errorf("plain select count = %d", plain.PostsCount)
	}
	got, err := Query[*roAuthor](ctx).Select("ro_authors.*").
		SelectRaw("(select count(*) from ro_posts where ro_posts.author_id = ro_authors.id) as posts_count").FirstOrFail(ctx)
	must(t, err)
	if got.PostsCount != 3 || IsDirty(got) {
		t.Errorf("counted = %+v dirty %v", got, GetDirty(got))
	}
	// Replicate keeps the value, as the source copies every attribute.
	c, err := Replicate(ctx, got)
	must(t, err)
	if c.PostsCount != 3 || c.ID != 0 {
		t.Errorf("replica = %+v", c)
	}
}

// ReadOnly columns are never mass assignable, even unguarded; ForceFill
// sets them.
func TestReadOnlyFill(t *testing.T) {
	ctx, _ := roSetup(t)
	var a roAuthor
	must(t, Fill(&a, map[string]any{"name": "Ann", "posts_count": 5}))
	if a.Name != "Ann" || a.PostsCount != 0 {
		t.Errorf("fill = %+v", a)
	}
	must(t, Update(Unguarded(ctx), &a, map[string]any{"posts_count": 6}))
	if a.PostsCount != 0 {
		t.Errorf("unguarded fill = %+v", a)
	}
	if !IsFillable[*roAuthor](ctx, "name") || IsFillable[*roAuthor](ctx, "posts_count") || IsFillable[*roAuthor](ctx, "ro_authors.posts_count") {
		t.Error("IsFillable")
	}
	PreventSilentlyDiscardingAttributes(true)
	t.Cleanup(func() { PreventSilentlyDiscardingAttributes(false) })
	var mae *MassAssignmentError
	if err := Fill(&a, map[string]any{"posts_count": 1}); !errors.As(err, &mae) {
		t.Errorf("prevent discarding = %v", err)
	}
	PreventSilentlyDiscardingAttributes(false)
	var c roCode
	if err := Fill(&c, map[string]any{"uses": 1}); !errors.As(err, &mae) {
		t.Errorf("totally guarded = %v", err)
	}
	must(t, ForceFill(&a, map[string]any{"posts_count": 4}))
	if a.PostsCount != 4 {
		t.Errorf("force fill = %+v", a)
	}
}
