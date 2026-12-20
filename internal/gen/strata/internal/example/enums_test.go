package example

import (
	"testing"

	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/internal/gen/strata/internal/example/enums"
)

// Enums of another package are assigned by their kind: by Fill, and by
// the read-back of database defaults after an insert.
func TestGeneratedForeignEnums(t *testing.T) {
	task := &Task{}
	if err := strata.Fill(task, map[string]any{"stage": "done", "rank": int64(2), "was": "new"}); err != nil {
		t.Fatal(err)
	}
	if task.Stage != enums.StageDone || task.Rank != 2 || task.Was == nil || *task.Was != enums.StageNew {
		t.Fatalf("filled: %+v was %v", task, task.Was)
	}
	if err := strata.Fill(task, map[string]any{"stage": enums.StageNew, "rank": enums.Rank(3), "was": nil}); err != nil {
		t.Fatal(err)
	}
	if task.Stage != enums.StageNew || task.Rank != 3 || task.Was != nil {
		t.Fatalf("filled with enum values: %+v", task)
	}
	if err := strata.Fill(task, map[string]any{"rank": "x"}); err == nil {
		t.Fatal("a string that is no number fills an integer enum")
	}

	// An enum value fills a plain string column too.
	u := &User{}
	if err := strata.ForceFill(u, map[string]any{"name": enums.StageDone, "age": enums.Rank(4)}); err != nil || u.Name != "done" || u.Age != 4 {
		t.Fatalf("plain fields from enum values: %q %d %v", u.Name, u.Age, err)
	}

	ctx := exampleDB(t, `create table tasks (id integer primary key autoincrement, stage varchar(10) not null default 'new',
		rank integer not null default 1, was varchar(10), created_at datetime, updated_at datetime)`)
	if err := strata.UseDatabaseDefaults[*Task]("stage", "rank"); err != nil {
		t.Fatal(err)
	}
	created := &Task{}
	if err := strata.Save(ctx, created); err != nil {
		t.Fatal(err)
	}
	if created.Stage != enums.StageNew || created.Rank != 1 {
		t.Fatalf("defaults read back: %+v", created)
	}
	found, _, err := strata.Find[*Task](ctx, created.ID)
	if err != nil || found.Stage != enums.StageNew || found.Rank != 1 || found.Was != nil {
		t.Fatalf("found: %+v, %v", found, err)
	}
}
