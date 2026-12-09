package example

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	strata "github.com/samehelhawary/golara-framework/database/strata"
)

// TestGeneratedReadOnlyAndEagerLimit drives the generated read-only
// column and an eager-load limit: Team.MembersCount is filled by a
// computed select and never written; a limit in an eager constraint
// applies per team.
func TestGeneratedReadOnlyAndEagerLimit(t *testing.T) {
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() { database.SetDefault(prev); _ = m.Close() })
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	conn := database.Conn()
	must(conn.Statement(ctx, `create table teams (id integer primary key autoincrement, name text, created_at datetime, updated_at datetime)`))
	must(conn.Statement(ctx, `create table members (id integer primary key autoincrement, team_id integer, name text, created_at datetime, updated_at datetime)`))
	for i, name := range []string{"red", "blue"} {
		team := Team{Name: name, MembersCount: 99}
		must(strata.Create(ctx, &team))
		for j := range 3 + i {
			_, err := TeamRel.Members.Create(ctx, &team, map[string]any{MemberColName: name + string(rune('1'+j))})
			must(err)
		}
	}

	teams, err := strata.Query[Team](ctx).Select("teams.*").
		SelectRaw("(select count(*) from members where members.team_id = teams.id) as " + TeamColMembersCount).
		With(TeamRel.Members.Constrain(func(q *strata.Q[Member]) { q.OrderByDesc(MemberColID).Limit(2) })).
		OrderBy(TeamColID).Get(ctx)
	must(err)
	if len(teams) != 2 || teams[0].MembersCount != 3 || teams[1].MembersCount != 4 {
		t.Fatalf("teams = %+v", teams)
	}
	for _, team := range teams {
		if len(team.Members) != 2 || team.Members[0].ID < team.Members[1].ID {
			t.Errorf("%s members = %+v", team.Name, team.Members)
		}
	}
	// The count is not a change: saving writes only the name.
	team := teams[0]
	team.MembersCount = 0
	if strata.IsDirty(&team) {
		t.Errorf("dirty = %v", strata.GetDirty(&team))
	}
	team.Name = "green"
	must(strata.Save(ctx, &team))
	if strata.WasChanged(&team, TeamColMembersCount) || !strata.WasChanged(&team, TeamColName) {
		t.Errorf("changes = %v", strata.GetChanges(&team))
	}
}
