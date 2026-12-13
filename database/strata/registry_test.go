package strata

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
)

// rgNote is a model with a hidden column, an appended value and a global
// scope, for the registry by name. It has no morph alias: the morph
// tests list every alias.
type rgNote struct {
	Model
	ID     int64
	Title  string
	Secret string
	Draft  bool
}

func init() {
	Register(&Meta[*rgNote]{
		Name: "RegistryNote", Table: "rg_notes", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns: []string{"id", "title", "secret", "draft"},
		Hidden:  []string{"secret"},
		Appends: []Append[*rgNote]{{Name: "shout", Value: func(m *rgNote) any { return strings.ToUpper(m.Title) }}},
		Ptr: func(m *rgNote, i int) any {
			return [...]any{&m.ID, &m.Title, &m.Secret, &m.Draft}[i]
		},
		Value: func(m *rgNote, i int) any {
			return [...]any{m.ID, m.Title, m.Secret, m.Draft}[i]
		},
		Model: func(m *rgNote) *Model { return &m.Model },
	})
	AddGlobalScope("published", func(q *Q[*rgNote]) { q.Where("draft", false) })
}

func setupNotes(t *testing.T) context.Context {
	t.Helper()
	conn := setup(t)
	ctx := context.Background()
	must(t, conn.Statement(ctx, "create table rg_notes (id integer primary key autoincrement, title text not null, secret text not null, draft boolean not null default 0)"))
	for _, n := range []struct {
		title string
		draft bool
	}{{"one", false}, {"two", false}, {"three", true}, {"four", false}} {
		must(t, conn.Insert(ctx, "insert into rg_notes (title, secret, draft) values (?, ?, ?)", n.title, "s-"+n.title, n.draft))
	}
	return database.WithManager(ctx, database.Default())
}

func TestModelsListsNamesOnce(t *testing.T) {
	names := Models()
	if !slices.Contains(names, "RegistryNote") || !slices.Contains(names, "User") {
		t.Fatalf("Models() = %v", names)
	}
	if !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Fatalf("Models() not sorted and unique: %v", names)
	}
}

func TestModelByName(t *testing.T) {
	for _, name := range []string{"RegistryNote", "registrynote"} {
		info, err := ModelByName(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if info.Name() != "RegistryNote" || info.Table() != "rg_notes" || info.MorphAlias() != "" {
			t.Fatalf("%s: %q %q %q", name, info.Name(), info.Table(), info.MorphAlias())
		}
	}
	// By morph alias (relation_morph_helpers_test.go), exactly or not.
	for _, name := range []string{"mp_user", "MP_USER"} {
		info, err := ModelByName(name)
		if err != nil || info.Table() != "mp_users" || info.MorphAlias() != "mp_user" {
			t.Fatalf("%s: %q %q %v", name, info.Table(), info.MorphAlias(), err)
		}
	}
	if _, err := ModelByName("NoSuchModel"); !errors.Is(err, ErrNotModel) {
		t.Fatalf("unknown: %v", err)
	}
	// Several test types are named User.
	_, err := ModelByName("User")
	if !errors.Is(err, ErrAmbiguousModel) || !strings.Contains(err.Error(), "table users") {
		t.Fatalf("ambiguous: %v", err)
	}
}

func TestModelInfoReads(t *testing.T) {
	ctx := setupNotes(t)
	info, err := ModelByName("RegistryNote")
	must(t, err)

	b, found, err := info.Find(ctx, 1)
	must(t, err)
	if !found || string(b) != `{"id":1,"title":"one","draft":false,"shout":"ONE"}` {
		t.Fatalf("Find = %s %v", b, found)
	}
	// The global scope leaves the draft out.
	if _, found, err := info.Find(ctx, 3); err != nil || found {
		t.Fatalf("Find(draft) = %v %v", found, err)
	}

	b, err = info.Rows(ctx, nil, 0)
	must(t, err)
	var rows []map[string]any
	must(t, json.Unmarshal(b, &rows))
	if len(rows) != 3 || strings.Contains(string(b), "secret") || strings.Contains(string(b), "s-one") {
		t.Fatalf("Rows = %s", b)
	}
	b, err = info.Rows(ctx, map[string]any{"title": "two"}, 0)
	must(t, err)
	if string(b) != `[{"id":2,"title":"two","draft":false,"shout":"TWO"}]` {
		t.Fatalf("Rows(where) = %s", b)
	}
	b, err = info.Rows(ctx, nil, 2)
	must(t, err)
	if rows = nil; json.Unmarshal(b, &rows) != nil || len(rows) != 2 {
		t.Fatalf("Rows(limit) = %s", b)
	}

	n, err := info.Count(ctx, nil)
	must(t, err)
	if n != 3 {
		t.Fatalf("Count = %d", n)
	}
	n, err = info.Count(ctx, map[string]any{"title": "four"})
	must(t, err)
	if n != 1 {
		t.Fatalf("Count(where) = %d", n)
	}
}

func TestModelInfoReadErrors(t *testing.T) {
	setup(t) // no rg_notes table
	ctx := context.Background()
	info, err := ModelByName("RegistryNote")
	must(t, err)
	if _, _, err := info.Find(ctx, 1); err == nil {
		t.Fatal("Find: no error")
	}
	if _, err := info.Rows(ctx, nil, 0); err == nil {
		t.Fatal("Rows: no error")
	}
	if _, err := info.Count(ctx, nil); err == nil {
		t.Fatal("Count: no error")
	}
}

func TestZeroModelInfo(t *testing.T) {
	ctx := context.Background()
	var info ModelInfo
	if _, _, err := info.Find(ctx, 1); !errors.Is(err, ErrNotModel) {
		t.Fatal(err)
	}
	if _, err := info.Rows(ctx, nil, 0); !errors.Is(err, ErrNotModel) {
		t.Fatal(err)
	}
	if _, err := info.Count(ctx, nil); !errors.Is(err, ErrNotModel) {
		t.Fatal(err)
	}
}
