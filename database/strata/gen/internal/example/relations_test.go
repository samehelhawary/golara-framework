package example

import (
	"context"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	strata "github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// TestGeneratedRelations drives the generated relations through the
// runtime: writes through relations, nested eager loading with a query
// count, withDefault and touching owners.
func TestGeneratedRelations(t *testing.T) {
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() { database.SetDefault(prev); _ = m.Close() })
	clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	ctx := chrono.WithClock(context.Background(), clock)
	conn := database.Conn()
	for _, s := range []string{
		`create table teams (id integer primary key autoincrement, name text, created_at datetime, updated_at datetime)`,
		`create table members (id integer primary key autoincrement, team_id integer, name text, created_at datetime, updated_at datetime)`,
		`create table badges (id integer primary key autoincrement, owner_id integer, label text, created_at datetime, updated_at datetime)`,
		`create table notes (id integer primary key autoincrement, member_id integer, body text, created_at datetime, updated_at datetime)`,
	} {
		if err := conn.Statement(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	for _, name := range []string{"red", "blue"} {
		team := Team{Name: name}
		must(strata.Create(ctx, &team))
		for i := range 3 {
			member, err := TeamRel.Members.Create(ctx, &team, map[string]any{MemberColName: name + string(rune('1'+i))})
			must(err)
			if i == 0 {
				_, err := MemberRel.Badge.Create(ctx, &member, map[string]any{BadgeColLabel: "captain"})
				must(err)
			}
			for j := range 2 {
				_, err := MemberRel.Notes.Create(ctx, &member, map[string]any{NoteColBody: "note" + string(rune('1'+j))})
				must(err)
			}
		}
	}

	var queries int
	conn.Listen(func(context.Context, database.QueryExecuted) { queries++ })
	teams, err := strata.Query[Team](ctx).
		With(TeamRel.Members.With(MemberRel.Notes, MemberRel.Badge, "team")).
		OrderBy(TeamColID).Get(ctx)
	must(err)
	if queries != 5 {
		t.Errorf("%d queries, want 5 (teams, members, notes, badges, teams)", queries)
	}
	if len(teams) != 2 || len(teams[1].Members) != 3 {
		t.Fatalf("teams = %+v", teams)
	}
	captain, plain := teams[1].Members[0], teams[1].Members[1]
	if len(captain.Notes) != 2 || captain.Badge == nil || captain.Badge.Label != "captain" || captain.Team.Name != "blue" {
		t.Errorf("captain = %+v", captain)
	}
	// withDefault: an unsaved badge pointing at the member.
	if plain.Badge == nil || strata.Exists(plain.Badge) || plain.Badge.OwnerID != plain.ID {
		t.Errorf("default badge = %+v", plain.Badge)
	}

	// Saving a note touches its member, which touches its team.
	clock.Travel(time.Hour)
	note := captain.Notes[0]
	note.Body = "edited"
	must(strata.Save(ctx, &note))
	team, err := strata.FindOrFail[Team](ctx, teams[1].ID)
	must(err)
	member, err := strata.FindOrFail[Member](ctx, captain.ID)
	must(err)
	if !team.UpdatedAt.Equal(clock.Now()) || !member.UpdatedAt.Equal(clock.Now()) {
		t.Errorf("touched team %v member %v, want %v", team.UpdatedAt, member.UpdatedAt, clock.Now())
	}

	// Lazy loading through the relation API.
	owner, ok, err := BadgeRel.Owner.First(ctx, captain.Badge)
	must(err)
	if !ok || owner.ID != captain.ID {
		t.Errorf("badge owner = %+v", owner)
	}
	must(strata.Load(ctx, &member, "notes", MemberRel.Team))
	if len(member.Notes) != 2 || member.Team == nil || !strata.RelationLoaded(&member, "team") {
		t.Errorf("load = %+v", member)
	}
}

// TestGeneratedChaperoneAndAttributes drives the chaperone, inverse and
// withAttributes options through the runtime.
func TestGeneratedChaperoneAndAttributes(t *testing.T) {
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() { database.SetDefault(prev); _ = m.Close() })
	ctx := context.Background()
	conn := database.Conn()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []string{
		`create table teams (id integer primary key autoincrement, name text, created_at datetime, updated_at datetime)`,
		`create table members (id integer primary key autoincrement, team_id integer, name text, created_at datetime, updated_at datetime)`,
		`create table notes (id integer primary key autoincrement, member_id integer, body text, created_at datetime, updated_at datetime)`,
	} {
		must(conn.Statement(ctx, s))
	}
	team := Team{Name: "red"}
	must(strata.Create(ctx, &team))
	member, err := TeamRel.Roster.Create(ctx, &team, map[string]any{MemberColName: "ann"})
	must(err)
	if member.Team != &team {
		t.Error("created member not linked to the team")
	}
	teams, err := strata.Query[Team](ctx).With(TeamRel.Roster).Get(ctx)
	must(err)
	if teams[0].Roster[0].Team != &teams[0] {
		t.Error("eager roster not linked")
	}
	draft, err := MemberRel.Drafts.Create(ctx, &member, nil)
	must(err)
	if draft.Body != "new" || draft.Member != &member {
		t.Errorf("draft = %+v", draft)
	}
	_, err = MemberRel.Notes.Create(ctx, &member, map[string]any{NoteColBody: "old"})
	must(err)
	// Pending attributes are not conditions: both notes are drafts.
	drafts, err := MemberRel.Drafts.Get(ctx, &member)
	must(err)
	if len(drafts) != 2 || drafts[1].Member != &member {
		t.Errorf("drafts = %d", len(drafts))
	}
}
