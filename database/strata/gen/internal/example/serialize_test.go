package example

import (
	"encoding/json"
	"testing"

	strata "github.com/samehelhawary/golara-framework/database/strata"
)

func marshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestGeneratedSerialization drives the generated MarshalJSON over models
// loaded from the database: nested eager loads, withDefault, appends,
// hidden options, date formats and aggregates.
func TestGeneratedSerialization(t *testing.T) {
	ctx := exampleDB(t,
		`create table teams (id integer primary key autoincrement, name text, created_at datetime, updated_at datetime)`,
		`create table members (id integer primary key autoincrement, team_id integer, name text, created_at datetime, updated_at datetime)`,
		`create table badges (id integer primary key autoincrement, owner_id integer, label text, created_at datetime, updated_at datetime)`,
		`create table notes (id integer primary key autoincrement, member_id integer, body text, created_at datetime, updated_at datetime)`,
	)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	team := Team{Name: "red"}
	must(strata.Create(ctx, &team))
	for _, name := range []string{"ann", "bob"} {
		member, err := TeamRel.Members.Create(ctx, &team, map[string]any{MemberColName: name})
		must(err)
		if name == "ann" {
			_, err = MemberRel.Badge.Create(ctx, member, map[string]any{BadgeColLabel: "captain"})
			must(err)
			_, err = MemberRel.Notes.Create(ctx, member, map[string]any{NoteColBody: "hi"})
			must(err)
		}
	}
	teams, err := strata.Query[*Team](ctx).WithCount("members").
		With(TeamRel.Members.With(MemberRel.Notes, MemberRel.Badge)).Get(ctx)
	must(err)
	const stamp = `"created_at":"2026-12-09T10:00:00.000000Z","updated_at":"2026-12-09T10:00:00.000000Z"`
	want := `[{"id":1,` + stamp + `,"name":"red","members_count":2,"display_name":"Team red","members":[` +
		`{"id":1,"team_id":1,"name":"ann","badge":{"id":1,` + stamp + `,"owner_id":1,"label":"captain"},` +
		`"notes":[{"id":1,"created_at":"2026-12-09 10:00","updated_at":"2026-12-09 10:00","member_id":1,"body":"hi"}]},` +
		`{"id":2,"team_id":1,"name":"bob","badge":{"id":0,"created_at":null,"updated_at":null,"owner_id":2,"label":""},"notes":[]}]}]`
	if got := marshal(t, teams); got != want {
		t.Errorf("teams =\n%s\nwant\n%s", got, want)
	}
	// The same through MarshalJSONSlice, a pointer and ToMap.
	if b, err := strata.MarshalJSONSlice(teams); err != nil || string(b) != want {
		t.Errorf("MarshalJSONSlice = %s, %v", b, err)
	}
	if got := marshal(t, teams[0]); "["+got+"]" != want {
		t.Errorf("pointer = %s", got)
	}
	m, err := strata.ToMap(teams[0])
	must(err)
	if got := marshal(t, m); "["+got+"]" != want {
		t.Errorf("ToMap = %s", got)
	}

	// Aggregates without a field follow the columns; instance overrides.
	members, err := strata.Query[*Member](ctx).WithCount("notes").OrderBy(MemberColID).Get(ctx)
	must(err)
	must(strata.MakeVisible(members[0], MemberColCreatedAt))
	if got := marshal(t, members); got != `[{"id":1,"created_at":"2026-12-09T10:00:00.000000Z","team_id":1,"name":"ann","notes_count":1},{"id":2,"team_id":1,"name":"bob","notes_count":0}]` {
		t.Errorf("members = %s", got)
	}
}

// TestGeneratedMorphSerialization: a morphTo relation serializes its
// target with the target's Meta; a morphToMany related model carries its
// pivot.
func TestGeneratedMorphSerialization(t *testing.T) {
	ctx := exampleDB(t,
		`create table photos (id integer primary key autoincrement, title text, created_at datetime, updated_at datetime)`,
		`create table reactions (id integer primary key autoincrement, reactable_type text, reactable_id integer, body text, created_at datetime, updated_at datetime)`,
		`create table labels (id integer primary key autoincrement, name text, secret text, created_at datetime, updated_at datetime)`,
		`create table labelables (label_id integer, labelable_id integer, labelable_type text)`,
	)
	ctx = strata.Unguarded(ctx)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	photo := Photo{Title: "sunset"}
	must(strata.Create(ctx, &photo))
	_, err := PhotoRel.Reactions.Create(ctx, &photo, map[string]any{ReactionColBody: "wow"})
	must(err)
	label := Label{Name: "nature", Secret: "x"}
	must(strata.Create(ctx, &label))
	must(PhotoRel.Labels.Attach(ctx, &photo, label.ID))

	reactions, err := strata.Query[*Reaction](ctx).With(ReactionRel.Reactable).Get(ctx)
	must(err)
	const stamp = `"created_at":"2026-12-09T10:00:00.000000Z","updated_at":"2026-12-09T10:00:00.000000Z"`
	want := `[{"id":1,` + stamp + `,"reactable_type":"photo","reactable_id":1,"body":"wow","reactable":{"id":1,` + stamp + `,"title":"sunset"}}]`
	if got := marshal(t, reactions); got != want {
		t.Errorf("reactions =\n%s\nwant\n%s", got, want)
	}
	photos, err := strata.Query[*Photo](ctx).With(PhotoRel.Labels).Get(ctx)
	must(err)
	want = `[{"id":1,` + stamp + `,"title":"sunset","labels":[{"id":1,` + stamp + `,"name":"nature",` +
		`"pivot":{"labelable_id":1,"label_id":1,"labelable_type":"photo"}}]}]`
	if got := marshal(t, photos); got != want {
		t.Errorf("photos =\n%s\nwant\n%s", got, want)
	}
}

// TestGeneratedThroughSerialization: models loaded through a through
// relation carry laravel_through_key, as the source's attributes.
func TestGeneratedThroughSerialization(t *testing.T) {
	ctx := exampleDB(t,
		`create table regions (id integer primary key autoincrement, name text, created_at datetime, updated_at datetime)`,
		`create table stores (id integer primary key autoincrement, region_id integer, name text, created_at datetime, updated_at datetime)`,
		`create table sales (id integer primary key autoincrement, store_id integer, amount integer, created_at datetime, updated_at datetime)`,
	)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	north := Region{Name: "north"}
	must(strata.Create(ctx, &north))
	store := Store{RegionID: north.ID, Name: "a"}
	must(strata.Create(ctx, &store))
	must(strata.Create(ctx, &Sale{StoreID: store.ID, Amount: 5}))
	regions, err := strata.Query[*Region](ctx).With(RegionRel.Sales).Get(ctx)
	must(err)
	const stamp = `"created_at":"2026-12-09T10:00:00.000000Z","updated_at":"2026-12-09T10:00:00.000000Z"`
	want := `[{"id":1,` + stamp + `,"name":"north","sales":[{"id":1,` + stamp + `,"store_id":1,"amount":5,"laravel_through_key":1}]}]`
	if got := marshal(t, regions); got != want {
		t.Errorf("regions =\n%s\nwant\n%s", got, want)
	}
}
