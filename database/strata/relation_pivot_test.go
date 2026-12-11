package strata

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// pvUser and pvRole are linked through the default pivot table
// "pv_role_pv_user"; pvUser and testTag through "pv_user_tags" with
// explicit keys.
type pvUser struct {
	IDModel
	Name  string
	Roles []*pvRole
	Tags  []*testTag
}

type pvRole struct {
	IDModel
	Name  string
	Users []*pvUser
}

// pvRoleUser is a pivot model, for PivotAs.
type pvRoleUser struct {
	Model
	UserID  int64
	RoleID  int64
	Expires *string
}

func pvRoles(m *pvUser) *[]*pvRole { return &m.Roles }

var (
	pvUserRoles = &Relation[*pvUser, *pvRole]{
		Name: "roles", Kind: BelongsToMany, PivotColumns: []string{"expires"}, PivotTimestamps: true,
		Many: func(m *pvUser) *[]*pvRole { return &m.Roles },
	}
	pvUserTags = &Relation[*pvUser, *testTag]{
		Name: "tags", Kind: BelongsToMany, Table: "pv_user_tags", ForeignPivotKey: "user_ref", RelatedPivotKey: "tag_slug",
		Many: func(m *pvUser) *[]*testTag { return &m.Tags },
	}
	pvRoleUsers = &Relation[*pvRole, *pvUser]{
		Name: "pvUsers", Kind: BelongsToMany,
		Many: func(m *pvRole) *[]*pvUser { return &m.Users },
	}
)

func init() {
	Register(&Meta[*pvUser]{
		Name: "PvUser", Table: "pv_users", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		Columns:   []string{"id", "name", "created_at", "updated_at"},
		Ptr:       func(m *pvUser, i int) any { return []any{&m.ID, &m.Name, &m.CreatedAt, &m.UpdatedAt}[i] },
		Value:     func(m *pvUser, i int) any { return []any{m.ID, m.Name, m.CreatedAt, m.UpdatedAt}[i] },
		State:     func(m *pvUser) *State { return m.StrataState() },
		Relations: []Relationship[*pvUser]{pvUserRoles, pvUserTags},
	})
	Register(&Meta[*pvRole]{
		Name: "PvRole", Table: "pv_roles", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		Columns:   []string{"id", "name", "created_at", "updated_at"},
		Ptr:       func(m *pvRole, i int) any { return []any{&m.ID, &m.Name, &m.CreatedAt, &m.UpdatedAt}[i] },
		Value:     func(m *pvRole, i int) any { return []any{m.ID, m.Name, m.CreatedAt, m.UpdatedAt}[i] },
		State:     func(m *pvRole) *State { return m.StrataState() },
		Relations: []Relationship[*pvRole]{pvRoleUsers},
	})
	Register(&Meta[*pvRoleUser]{
		Name: "PvRoleUser", Table: "pv_role_pv_user", PrimaryKey: "", Track: true,
		Columns: []string{"pv_user_id", "pv_role_id", "expires"},
		Ptr:     func(m *pvRoleUser, i int) any { return []any{&m.UserID, &m.RoleID, &m.Expires}[i] },
		Value:   func(m *pvRoleUser, i int) any { return []any{m.UserID, m.RoleID, m.Expires}[i] },
		State:   func(m *pvRoleUser) *State { return m.StrataState() },
	})
}

var pvTables = []string{
	`create table pv_users (id integer primary key autoincrement, name text not null, created_at datetime, updated_at datetime)`,
	`create table pv_roles (id integer primary key autoincrement, name text not null, created_at datetime, updated_at datetime)`,
	`create table pv_role_pv_user (pv_user_id integer not null, pv_role_id integer not null, expires text, created_at datetime, updated_at datetime)`,
	`create table pv_user_tags (user_ref integer not null, tag_slug text not null)`,
}

// pvSetup creates the tables on SQLite and returns a fake-clock context
// and a log of the executed SQL.
func pvSetup(t *testing.T) (context.Context, *chrono.Fake, *[]string) {
	t.Helper()
	conn := setup(t)
	ctx := context.Background()
	for _, s := range pvTables {
		must(t, conn.Statement(ctx, s))
	}
	clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	var log []string
	conn.Listen(func(_ context.Context, e database.QueryExecuted) { log = append(log, e.SQL) })
	return chrono.WithClock(ctx, clock), clock, &log
}

func pvSeed(ctx context.Context, t *testing.T) ([]*pvUser, []*pvRole) {
	t.Helper()
	users := []*pvUser{{Name: "taylor"}, {Name: "abigail"}, {Name: "nobody"}}
	for i := range users {
		must(t, Create(ctx, users[i]))
	}
	roles := []*pvRole{{Name: "admin"}, {Name: "editor"}, {Name: "viewer"}}
	for i := range roles {
		must(t, Create(ctx, roles[i]))
	}
	return users, roles
}

func roleNames(rs []*pvRole) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Name
	}
	return out
}

// Source: DatabaseEloquentBelongsToManyTest::testModelsAreProperlyHydrated
// and the default table and key names.
func TestBelongsToManyQueryHydratesPivot(t *testing.T) {
	ctx, _, log := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	must(t, pvUserRoles.Attach(ctx, users[0], []*pvRole{roles[0], roles[1]}, map[string]any{"expires": "2027-01-01"}))

	q := relBelongsToManyQuery(ctx, pvUserRoles, users[0])
	sql, err := q.ToSQL()
	must(t, err)
	want := `select "pv_roles".*, "pv_role_pv_user"."pv_user_id" as "pivot_pv_user_id", "pv_role_pv_user"."pv_role_id" as "pivot_pv_role_id", ` +
		`"pv_role_pv_user"."expires" as "pivot_expires", "pv_role_pv_user"."created_at" as "pivot_created_at", "pv_role_pv_user"."updated_at" as "pivot_updated_at" ` +
		`from "pv_roles" inner join "pv_role_pv_user" on "pv_roles"."id" = "pv_role_pv_user"."pv_role_id" where "pv_role_pv_user"."pv_user_id" = ?`
	if sql != want {
		t.Errorf("sql =\n%s\nwant\n%s", sql, want)
	}
	*log = nil
	got, err := q.OrderBy("pv_roles.id").Get(ctx)
	must(t, err)
	if len(*log) != 1 || !slices.Equal(roleNames(got), []string{"admin", "editor"}) {
		t.Fatalf("roles %v, queries %v", roleNames(got), *log)
	}
	piv := PivotOf(got[0])
	if n, _ := asInt(piv["pv_user_id"]); n != users[0].ID || piv["expires"] != "2027-01-01" || piv["created_at"] == nil {
		t.Errorf("pivot = %v", piv)
	}
	if pr, _ := relPivot(pvUserRoles); pr.scan.Value(got[0], 6) != "2027-01-01" || pr.scan.Value(got[0], 1) != "admin" {
		t.Errorf("scan meta values %v %v", pr.scan.Value(got[0], 6), pr.scan.Value(got[0], 1))
	}
	if IsDirty(got[0]) || !Exists(got[0]) {
		t.Errorf("dirty %v exists %v", GetDirty(got[0]), Exists(got[0]))
	}
	// The pivot columns are not model columns: saving writes only the model.
	got[0].Name = "root"
	*log = nil
	must(t, Save(ctx, got[0]))
	if len(*log) != 1 || strings.Contains((*log)[0], "pivot") || strings.Contains((*log)[0], "expires") {
		t.Errorf("save = %v", *log)
	}

	typed, ok, err := PivotAs[*pvRoleUser](got[1])
	must(t, err)
	if !ok || typed.UserID != users[0].ID || typed.RoleID != roles[1].ID || typed.Expires == nil || *typed.Expires != "2027-01-01" || !Exists(typed) {
		t.Errorf("PivotAs = %+v ok %v", typed, ok)
	}
	if _, ok, _ := PivotAs[*pvRoleUser](roles[2]); ok {
		t.Error("PivotAs of a model without pivot")
	}
	if _, _, err := PivotAs[*unregistered](got[1]); err == nil {
		t.Error("PivotAs into an unregistered type")
	}
	if PivotOf(&unregistered{}) != nil {
		t.Error("PivotOf of an unregistered model")
	}

	// First and Count work on the relation query; the user's own select
	// keeps the pivot columns when added with AddSelect.
	first, ok, err := relBelongsToManyQuery(ctx, pvUserRoles, users[0]).OrderByDesc("pv_roles.id").First(ctx)
	must(t, err)
	if !ok || first.Name != "editor" || PivotOf(first)["expires"] != "2027-01-01" {
		t.Errorf("first = %+v %v", first, PivotOf(first))
	}
	n, err := relBelongsToManyQuery(ctx, pvUserRoles, users[0]).Count(ctx)
	if err != nil || n != 2 {
		t.Errorf("count = %d, %v", n, err)
	}
}

// Source: DatabaseEloquentBelongsToManyTest eager loading cases: one
// query for every parent, models matched by the pivot foreign key.
func TestBelongsToManyEager(t *testing.T) {
	ctx, _, log := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	must(t, pvUserRoles.Attach(ctx, users[0], []int64{roles[0].ID, roles[2].ID}))
	must(t, pvUserRoles.Attach(ctx, users[1], roles[2].ID))

	parents := []*pvUser{users[0], users[1], users[2], users[0]}
	*log = nil
	q := relBelongsToManyBase(ctx, pvUserRoles).WherePivotNull("expires").OrderBy("pv_roles.id")
	must(t, relBelongsToManyEager(ctx, pvUserRoles, parents, q))
	if len(*log) != 1 {
		t.Fatalf("queries = %v", *log)
	}
	if !strings.Contains((*log)[0], `"pv_role_pv_user"."expires" is null`) || !strings.Contains((*log)[0], `"pv_role_pv_user"."pv_user_id" in (?, ?, ?)`) {
		t.Errorf("sql = %s", (*log)[0])
	}
	if !slices.Equal(roleNames(users[0].Roles), []string{"admin", "viewer"}) || !slices.Equal(roleNames(users[1].Roles), []string{"viewer"}) || users[2].Roles != nil {
		t.Errorf("roles = %v / %v / %v", users[0].Roles, users[1].Roles, users[2].Roles)
	}
	if PivotOf(users[1].Roles[0])["pv_user_id"] == nil {
		t.Error("eager models lack their pivot")
	}

	// A query that is not turned yet (Query[R]) works too; parents without
	// keys run no query.
	*log = nil
	fresh := []*pvUser{{Name: "new"}}
	must(t, relBelongsToManyEager(ctx, pvUserRoles, []*pvUser{fresh[0]}, Query[*pvRole](ctx)))
	if len(*log) != 0 || fresh[0].Roles != nil {
		t.Errorf("unsaved parent: %v %v", *log, fresh[0].Roles)
	}
	again := users[1]
	again.Roles = nil
	must(t, relBelongsToManyEager(ctx, pvUserRoles, []*pvUser{again}, Query[*pvRole](ctx)))
	if len(again.Roles) != 1 {
		t.Errorf("roles = %v", again.Roles)
	}
	// Errors of the query are returned.
	bad := Query[*pvRole](ctx)
	bad.b.WhereRaw("no_such_function(1)")
	if err := relBelongsToManyEager(ctx, pvUserRoles, []*pvUser{users[0]}, bad); err == nil {
		t.Error("expected an error")
	}
}

// Source: DatabaseEloquentBelongsToManyTest wherePivot*, orderByPivot.
func TestBelongsToManyPivotConstraints(t *testing.T) {
	ctx, clock, _ := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	must(t, pvUserRoles.Attach(ctx, users[0], roles[0].ID, map[string]any{"expires": "b"}))
	clock.Travel(time.Hour)
	must(t, pvUserRoles.Attach(ctx, users[0], roles[1].ID, map[string]any{"expires": "a"}))
	must(t, pvUserRoles.Attach(ctx, users[0], roles[2].ID))

	run := func(fn func(q *Q[*pvRole]) *Q[*pvRole]) []string {
		t.Helper()
		got, err := fn(relBelongsToManyQuery(ctx, pvUserRoles, users[0])).Get(ctx)
		must(t, err)
		return roleNames(got)
	}
	cases := []struct {
		name string
		fn   func(q *Q[*pvRole]) *Q[*pvRole]
		want []string
	}{
		{"wherePivot", func(q *Q[*pvRole]) *Q[*pvRole] { return q.WherePivot("expires", "a") }, []string{"editor"}},
		{"orWherePivot", func(q *Q[*pvRole]) *Q[*pvRole] {
			return q.WherePivot("expires", "a").OrWherePivot("expires", "b").OrderByPivot("expires")
		}, []string{"editor", "admin"}},
		{"wherePivotNot", func(q *Q[*pvRole]) *Q[*pvRole] { return q.WherePivotNot("expires", "a") }, []string{"admin"}},
		{"wherePivotIn", func(q *Q[*pvRole]) *Q[*pvRole] {
			return q.WherePivotIn("expires", []string{"a", "b"}).OrderByPivot("expires", "desc")
		}, []string{"admin", "editor"}},
		{"orWherePivotIn", func(q *Q[*pvRole]) *Q[*pvRole] {
			return q.WherePivotNull("expires").OrWherePivotIn("expires", []string{"a"}).OrderBy("pv_roles.id")
		}, []string{"editor", "viewer"}},
		{"wherePivotNotIn", func(q *Q[*pvRole]) *Q[*pvRole] { return q.WherePivotNotIn("expires", []string{"a"}) }, []string{"admin"}},
		{"orWherePivotNotIn", func(q *Q[*pvRole]) *Q[*pvRole] {
			return q.WherePivotNull("expires").OrWherePivotNotIn("expires", []string{"a"}).OrderBy("pv_roles.id")
		}, []string{"admin", "viewer"}},
		{"wherePivotNotNull", func(q *Q[*pvRole]) *Q[*pvRole] {
			return q.WherePivotNotNull("expires").OrderBy("pv_roles.id")
		}, []string{"admin", "editor"}},
		{"orWherePivotNull", func(q *Q[*pvRole]) *Q[*pvRole] {
			return q.WherePivot("expires", "a").OrWherePivotNull("expires").OrderBy("pv_roles.id")
		}, []string{"editor", "viewer"}},
		{"orWherePivotNotNull", func(q *Q[*pvRole]) *Q[*pvRole] {
			return q.WherePivot("expires", "zzz").OrWherePivotNotNull("expires").OrderBy("pv_roles.id")
		}, []string{"admin", "editor"}},
		{"wherePivotBetween", func(q *Q[*pvRole]) *Q[*pvRole] {
			return q.WherePivotBetween("created_at", []any{clock.Now().Add(-time.Minute), clock.Now()}).OrderBy("pv_roles.id")
		}, []string{"editor", "viewer"}},
		{"wherePivotNotBetween", func(q *Q[*pvRole]) *Q[*pvRole] {
			return q.WherePivotNotBetween("created_at", []any{clock.Now().Add(-time.Minute), clock.Now()})
		}, []string{"admin"}},
	}
	for _, c := range cases {
		if got := run(c.fn); !slices.Equal(got, c.want) {
			t.Errorf("%s = %v, want %v", c.name, got, c.want)
		}
	}

	// Pivot constraints on a query that is not a belongsToMany query.
	plain := Query[*pvRole](ctx)
	for _, fn := range []func(*Q[*pvRole]) *Q[*pvRole]{
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.WherePivot("a", 1) },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.OrWherePivot("a", 1) },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.WherePivotNot("a", 1) },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.WherePivotIn("a", []int{1}) },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.OrWherePivotIn("a", []int{1}) },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.WherePivotNotIn("a", []int{1}) },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.OrWherePivotNotIn("a", []int{1}) },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.WherePivotNull("a") },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.OrWherePivotNull("a") },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.WherePivotNotNull("a") },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.OrWherePivotNotNull("a") },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.WherePivotBetween("a", []int{1, 2}) },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.WherePivotNotBetween("a", []int{1, 2}) },
		func(q *Q[*pvRole]) *Q[*pvRole] { return q.OrderByPivot("a") },
	} {
		q := fn(plain.Clone())
		if err := q.Err(); err == nil || !strings.Contains(err.Error(), "belongsToMany relation query") {
			t.Errorf("err = %v", err)
		}
	}
}

// Source: DatabaseEloquentBelongsToManyTest attach/detach cases and
// InteractsWithPivotTable timestamps.
func TestBelongsToManyAttachDetach(t *testing.T) {
	ctx, clock, log := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	u := users[0]

	*log = nil
	must(t, pvUserRoles.Attach(ctx, u, []any{roles[0], roles[1], PivotRecord{ID: roles[2].ID, Attrs: map[string]any{"expires": "x"}}}))
	if len(*log) != 2 {
		t.Errorf("attach with two column sets = %v", *log)
	}
	ids, err := RelAllRelatedIDs(ctx, pvUserRoles, u)
	must(t, err)
	if len(ids) != 3 {
		t.Fatalf("ids = %v", ids)
	}
	rows, err := database.Conn().Select(ctx, "select created_at, updated_at, expires from pv_role_pv_user order by pv_role_id")
	must(t, err)
	if v, _ := rows[0].Get("created_at"); v == nil {
		t.Errorf("pivot timestamps missing: %v", rows)
	}
	if v, _ := rows[2].Get("expires"); v == nil {
		t.Errorf("attrs missing: %v", rows)
	}

	// Attributes may override the timestamps.
	when := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	must(t, pvUserRoles.Attach(ctx, users[1], []*pvRole{roles[0]}, map[string]any{"created_at": when}, map[string]any{"expires": "y"}))
	got, err := relBelongsToManyQuery(ctx, pvUserRoles, users[1]).Get(ctx)
	must(t, err)
	if ct, _ := asTime(PivotOf(got[0])["created_at"]); !ct.Equal(when) || PivotOf(got[0])["expires"] != "y" {
		t.Errorf("pivot = %v", PivotOf(got[0]))
	}

	// UpdateExistingPivot sets the attributes and updated_at only.
	clock.Travel(time.Hour)
	n, err := RelUpdateExistingPivot(ctx, pvUserRoles, u, roles[0].ID, map[string]any{"expires": "z"})
	must(t, err)
	if n != 1 {
		t.Errorf("updated = %d", n)
	}
	got, err = relBelongsToManyQuery(ctx, pvUserRoles, u).WherePivot("pv_role_id", roles[0].ID).Get(ctx)
	must(t, err)
	piv := PivotOf(got[0])
	ca, _ := asTime(piv["created_at"])
	ua, _ := asTime(piv["updated_at"])
	if piv["expires"] != "z" || !ua.Equal(clock.Now().Truncate(time.Second)) || ca.Equal(ua) {
		t.Errorf("after update %v", piv)
	}
	if _, err := RelUpdateExistingPivot(ctx, pvUserRoles, u, []int64{1, 2}, nil); err == nil {
		t.Error("UpdateExistingPivot with two ids")
	}
	if n, err := RelUpdateExistingPivot(ctx, pvUserTags, u, "x", nil); err != nil || n != 0 {
		t.Errorf("nothing to update = %d, %v", n, err)
	}

	// Detach some, then all.
	n, err = pvUserRoles.Detach(ctx, u, roles[0].ID, roles[1])
	must(t, err)
	if n != 2 {
		t.Errorf("detached = %d", n)
	}
	if n, err := pvUserRoles.Detach(ctx, u, []int64{}); err != nil || n != 0 {
		t.Errorf("detach none = %d, %v", n, err)
	}
	n, err = pvUserRoles.Detach(ctx, u)
	must(t, err)
	if n != 1 {
		t.Errorf("detach all = %d", n)
	}
	if ids, _ := RelAllRelatedIDs(ctx, pvUserRoles, users[1]); len(ids) != 1 {
		t.Errorf("other user's rows were detached: %v", ids)
	}
	// Attaching nothing runs no query.
	*log = nil
	must(t, pvUserRoles.Attach(ctx, u, nil))
	if len(*log) != 0 {
		t.Errorf("queries = %v", *log)
	}
}

// Source: DatabaseEloquentBelongsToManySyncReturnValueTypeTest,
// EloquentBelongsToManyTest::testSyncMethod, testToggleMethod,
// testSyncWithoutDetachingMethod, testSyncWithPivotValues.
func TestBelongsToManySyncAndToggle(t *testing.T) {
	ctx, _, _ := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	u := users[0]
	r1, r2, r3 := roles[0].ID, roles[1].ID, roles[2].ID

	ch, err := pvUserRoles.Sync(ctx, u, []int64{r1, r2})
	must(t, err)
	assertChanges(t, "sync", ch, []any{r1, r2}, nil, nil)

	ch, err = pvUserRoles.Sync(ctx, u, []any{"2", PivotRecord{ID: r3, Attrs: map[string]any{"expires": "e"}}})
	must(t, err)
	assertChanges(t, "sync again", ch, []any{r3}, []any{r1}, nil)

	ch, err = pvUserRoles.Sync(ctx, u, []PivotRecord{{ID: r2, Attrs: map[string]any{"expires": "u"}}, {ID: r3}})
	must(t, err)
	assertChanges(t, "sync update", ch, nil, nil, []any{r2})

	ch, err = RelSyncWithoutDetaching(ctx, pvUserRoles, u, r1)
	must(t, err)
	assertChanges(t, "without detaching", ch, []any{r1}, nil, nil)

	ch, err = RelSyncWithPivotValues(ctx, pvUserRoles, u, []int64{r1, r2}, map[string]any{"expires": "v"}, true)
	must(t, err)
	assertChanges(t, "with pivot values", ch, nil, []any{r3}, []any{r1, r2})
	got, err := relBelongsToManyQuery(ctx, pvUserRoles, u).Get(ctx)
	must(t, err)
	for i := range got {
		if PivotOf(got[i])["expires"] != "v" {
			t.Errorf("pivot = %v", PivotOf(got[i]))
		}
	}

	ch, err = RelToggle(ctx, pvUserRoles, u, []int64{r1, r3, r3})
	must(t, err)
	assertChanges(t, "toggle", ch, []any{r3}, []any{r1}, nil)
	ch, err = RelToggle(ctx, pvUserRoles, u, roles[1], map[string]any{"expires": "t"})
	must(t, err)
	assertChanges(t, "toggle model", ch, nil, []any{r2}, nil)
	ch, err = RelToggle(ctx, pvUserRoles, u, []int64{})
	must(t, err)
	assertChanges(t, "toggle none", ch, nil, nil, nil)

	// The changes serialize like the source's array.
	b, _ := json.Marshal(SyncChanges{Attached: []any{}, Detached: []any{int64(1)}, Updated: []any{}})
	if string(b) != `{"attached":[],"detached":[1],"updated":[]}` {
		t.Errorf("json = %s", b)
	}

	// String keys: the explicit pivot table and keys.
	tags := []*testTag{{Slug: "go", Label: "Go"}, {Slug: "php", Label: "PHP"}}
	for i := range tags {
		must(t, Create(ctx, tags[i]))
	}
	ch, err = pvUserTags.Sync(ctx, u, []string{"go", "php"})
	must(t, err)
	assertChanges(t, "tags", ch, []any{"go", "php"}, nil, nil)
	ch, err = pvUserTags.Sync(ctx, u, tags[1:])
	must(t, err)
	assertChanges(t, "tags again", ch, nil, []any{"go"}, nil)
	loaded, err := relBelongsToManyQuery(ctx, pvUserTags, u).Get(ctx)
	must(t, err)
	if len(loaded) != 1 || loaded[0].Slug != "php" || PivotOf(loaded[0])["tag_slug"] != "php" {
		t.Errorf("tags = %+v", loaded)
	}
	// Integer keys from other Go types still compare equal.
	ch, err = pvUserRoles.Sync(ctx, u, []int{int(r3)})
	must(t, err)
	assertChanges(t, "int keys", ch, nil, nil, nil)
	ch, err = pvUserRoles.Sync(ctx, u, []int32{int32(r3)})
	must(t, err)
	assertChanges(t, "int32 keys", ch, nil, nil, nil)
	ch, err = pvUserRoles.Sync(ctx, u, []uint64{uint64(r3)})
	must(t, err)
	assertChanges(t, "uint64 keys", ch, nil, nil, nil)
}

func assertChanges(t *testing.T, name string, ch SyncChanges, attached, detached, updated []any) {
	t.Helper()
	eq := func(got, want []any) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if normalizeKey(got[i]) != normalizeKey(want[i]) {
				return false
			}
		}
		return true
	}
	if !eq(ch.Attached, attached) || !eq(ch.Detached, detached) || !eq(ch.Updated, updated) {
		t.Errorf("%s: changes = %+v, want attached %v detached %v updated %v", name, ch, attached, detached, updated)
	}
}

// Source: EloquentBelongsToManyTest::testTouchingParent,
// testTouchingRelatedModelsOnSync, testCanTouchRelatedModels.
func TestBelongsToManyTouch(t *testing.T) {
	ctx, clock, _ := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	u := users[0]
	must(t, pvUserRoles.Attach(ctx, u, []*pvRole{roles[0], roles[1]}))
	start := clock.Now().Truncate(time.Second)

	// The relation touches the related models.
	pvUserRoles.Touch = true
	t.Cleanup(func() { pvUserRoles.Touch = false })
	clock.Travel(time.Hour)
	must(t, relTouchBelongsToMany(ctx, pvUserRoles, u))
	r0, err := FindOrFail[*pvRole](ctx, roles[0].ID)
	must(t, err)
	r2, err := FindOrFail[*pvRole](ctx, roles[2].ID)
	must(t, err)
	if !r0.UpdatedAt.Equal(clock.Now().Truncate(time.Second)) || !r2.UpdatedAt.Equal(start) {
		t.Errorf("touched %v / %v", r0.UpdatedAt, r2.UpdatedAt)
	}

	// The related model's inverse relation touches the parent; Sync
	// touches when something changed.
	pvRoleUsers.Touch = true
	t.Cleanup(func() { pvRoleUsers.Touch = false })
	clock.Travel(time.Hour)
	_, err = pvUserRoles.Sync(ctx, u, []int64{roles[0].ID})
	must(t, err)
	fresh, err := FindOrFail[*pvUser](ctx, u.ID)
	must(t, err)
	if !fresh.UpdatedAt.Equal(clock.Now().Truncate(time.Second)) {
		t.Errorf("parent not touched: %v", fresh.UpdatedAt)
	}
	// Models without timestamps are not touched; a user without pivot
	// rows touches nothing.
	pvUserTags.Touch = true
	t.Cleanup(func() { pvUserTags.Touch = false })
	must(t, relTouchBelongsToMany(ctx, pvUserTags, u))
	must(t, relTouchBelongsToMany(ctx, pvUserRoles, users[2]))
}

// Source: BelongsToMany::save / create.
func TestBelongsToManySave(t *testing.T) {
	ctx, _, _ := pvSetup(t)
	users, _ := pvSeed(ctx, t)
	role := pvRole{Name: "owner"}
	must(t, relBelongsToManySave(ctx, pvUserRoles, users[0], &role, map[string]any{"expires": "s"}))
	if !Exists(&role) {
		t.Fatal("role not saved")
	}
	got, err := relBelongsToManyQuery(ctx, pvUserRoles, users[0]).Get(ctx)
	must(t, err)
	if len(got) != 1 || got[0].ID != role.ID || PivotOf(got[0])["expires"] != "s" {
		t.Errorf("got %+v", got)
	}
	var none unregistered
	if err := Save(ctx, &none); err == nil {
		t.Error("expected an error")
	}
}

// Relations that are not belongsToMany, unregistered models and missing
// key columns are errors.
func TestBelongsToManyErrors(t *testing.T) {
	ctx, _, _ := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	u := users[0]

	wrong := &Relation[*pvUser, *pvRole]{Name: "role", Kind: HasMany}
	if q := relBelongsToManyQuery(ctx, wrong, u); q.Err() == nil || !strings.Contains(q.Err().Error(), "hasMany relation, not belongsToMany") {
		t.Errorf("err = %v", q.Err())
	}
	if err := relBelongsToManyEager(ctx, wrong, nil, Query[*pvRole](ctx)); err == nil {
		t.Error("eager on hasMany")
	}
	checks := []func() error{
		func() error { return wrong.Attach(ctx, u, 1) },
		func() error { _, err := wrong.Detach(ctx, u); return err },
		func() error { _, err := RelUpdateExistingPivot(ctx, wrong, u, 1, nil); return err },
		func() error { _, err := RelAllRelatedIDs(ctx, wrong, u); return err },
		func() error { _, err := wrong.Sync(ctx, u, 1); return err },
		func() error { _, err := RelToggle(ctx, wrong, u, 1); return err },
		func() error { return relTouchBelongsToMany(ctx, wrong, u) },
		func() error { return relBelongsToManySave(ctx, wrong, u, roles[0], nil) },
	}
	for i, fn := range checks {
		if err := fn(); err == nil {
			t.Errorf("check %d: expected an error", i)
		}
	}

	unreg := &Relation[*unregistered, *pvRole]{Name: "roles", Kind: BelongsToMany}
	if err := unreg.Attach(ctx, &unregistered{}, 1); err == nil {
		t.Error("unregistered parent")
	}
	unrel := &Relation[*pvUser, *unregistered]{Name: "x", Kind: BelongsToMany}
	if err := unrel.Attach(ctx, u, 1); err == nil {
		t.Error("unregistered related")
	}

	// Key columns the models do not have.
	badParent := &Relation[*pvUser, *pvRole]{Name: "bp", Kind: BelongsToMany, ParentKey: "nope", Many: pvRoles}
	if q := relBelongsToManyQuery(ctx, badParent, u); q.Err() == nil {
		t.Error("missing parent key column")
	}
	if err := relBelongsToManyEager(ctx, badParent, []*pvUser{u}, Query[*pvRole](ctx)); err == nil {
		t.Error("eager with a missing parent key column")
	}
	if err := badParent.Attach(ctx, u, 1); err == nil {
		t.Error("attach with a missing parent key column")
	}
	if _, err := badParent.Detach(ctx, u); err == nil {
		t.Error("detach with a missing parent key column")
	}
	badRelated := &Relation[*pvUser, *pvRole]{Name: "br", Kind: BelongsToMany, RelatedKey: "nope", Many: pvRoles}
	for _, ids := range []any{roles[0], roles[0], []*pvRole{roles[0]}, []*pvRole{roles[0]}, []any{roles[0]}} {
		if err := badRelated.Attach(ctx, u, ids); err == nil {
			t.Errorf("%T: missing related key column", ids)
		}
	}
	if err := relBelongsToManySave(ctx, badRelated, u, &pvRole{Name: "n"}, nil); err == nil {
		t.Error("save with a missing related key column")
	}
	if _, err := badRelated.Sync(ctx, u, roles[0]); err == nil {
		t.Error("sync with a missing related key column")
	}
	if _, err := RelToggle(ctx, badRelated, u, roles[0]); err == nil {
		t.Error("toggle with a missing related key column")
	}
	if _, err := badRelated.Detach(ctx, u, roles[0]); err == nil {
		t.Error("detach with a missing related key column")
	}
	if _, err := RelUpdateExistingPivot(ctx, badRelated, u, roles[0], nil); err == nil {
		t.Error("update with a missing related key column")
	}

	// A missing pivot table.
	noTable := &Relation[*pvUser, *pvRole]{Name: "nt", Kind: BelongsToMany, Table: "missing", PivotTimestamps: true, Many: pvRoles}
	for i, fn := range []func() error{
		func() error { return noTable.Attach(ctx, u, roles[0].ID) },
		func() error { _, err := noTable.Sync(ctx, u, roles[0].ID); return err },
		func() error { _, err := RelToggle(ctx, noTable, u, roles[0].ID); return err },
		func() error { _, err := RelUpdateExistingPivot(ctx, noTable, u, roles[0].ID, nil); return err },
		func() error { return relTouchBelongsToMany(ctx, noTable, u) },
		func() error { return relBelongsToManySave(ctx, noTable, u, &pvRole{Name: "n"}, nil) },
	} {
		if err := fn(); err == nil {
			t.Errorf("missing table %d: expected an error", i)
		}
	}
	// Errors after the first statement: detaching from a sync, attaching.
	bad := &Relation[*pvUser, *pvRole]{Name: "bad", Kind: BelongsToMany, PivotColumns: []string{"nope"}, Many: pvRoles}
	if _, err := bad.Sync(ctx, u, []PivotRecord{{ID: roles[0].ID, Attrs: map[string]any{"nope": 1}}}); err == nil {
		t.Error("sync attaching an unknown column")
	}
	must(t, pvUserRoles.Attach(ctx, u, roles[1].ID))
	if _, err := bad.Sync(ctx, u, []PivotRecord{{ID: roles[1].ID, Attrs: map[string]any{"nope": 1}}}); err == nil {
		t.Error("sync updating an unknown column")
	}
	if _, err := RelToggle(ctx, bad, u, roles[0].ID, map[string]any{"nope": 1}); err == nil {
		t.Error("toggle attaching an unknown column")
	}

	// No default connection.
	prev := database.SetDefault(nil)
	t.Cleanup(func() { database.SetDefault(prev) })
	if err := pvUserRoles.Attach(ctx, u, 1); !errors.Is(err, database.ErrNoManager) {
		t.Errorf("err = %v", err)
	}
	if _, err := pvUserRoles.Detach(ctx, u); err == nil {
		t.Error("detach without a manager")
	}
	if q := relBelongsToManyBase(ctx, pvUserRoles); q.Err() == nil {
		t.Error("query without a manager")
	}
	if err := relTouchBelongsToMany(ctx, pvUserRoles, u); err == nil {
		t.Error("touch without a manager")
	}
}

// The default names follow the source: sorted snake singular model names
// for the table, snake model name + key for the pivot keys; the inverse
// relation guess is the camel plural of the parent's name.
func TestBelongsToManyDefaults(t *testing.T) {
	pu, _ := MetaOf[*pvUser]()
	pr, _ := MetaOf[*pvRole]()
	ur, err := relPivot(pvUserRoles)
	must(t, err)
	k := ur.keys
	if k.table != "pv_role_pv_user" || k.foreignPivotKey != "pv_user_id" || k.relatedPivotKey != "pv_role_id" ||
		k.relatedKey != "id" || k.createdAt != "created_at" || k.updatedAt != "updated_at" {
		t.Errorf("keys = %+v", k)
	}
	if !slices.Equal(k.columns, []string{"pv_user_id", "pv_role_id", "expires", "created_at", "updated_at"}) {
		t.Errorf("columns = %v", k.columns)
	}
	ru, err := relPivot(pvRoleUsers)
	must(t, err)
	inv := ru.keys
	if inv.table != "pv_role_pv_user" || inv.foreignPivotKey != "pv_role_id" || inv.relatedPivotKey != "pv_user_id" {
		t.Errorf("inverse keys = %+v", inv)
	}
	// Parents without timestamp columns still name the pivot timestamps.
	tm, _ := MetaOf[*testTag]()
	tagUsers := &Relation[*testTag, *pvUser]{Name: "users", Kind: BelongsToMany, PivotTimestamps: true, Many: func(*testTag) *[]*pvUser { return new([]*pvUser) }}
	tr, err := relPivot(tagUsers)
	must(t, err)
	tk := tr.keys
	if tk.table != "pv_user_tag" || tk.foreignPivotKey != "tag_slug" || tk.createdAt != "created_at" || tk.updatedAt != "updated_at" {
		t.Errorf("tag keys = %+v", tk)
	}
	if k.qualify("x.y") != "x.y" {
		t.Error("qualified column was requalified")
	}
	if got := RelKind(0).String(); got != "unknown" {
		t.Errorf("kind = %s", got)
	}

	// Parent keys of other types and string keys normalize.
	ip := &pivotRelation[*pvUser, *pvRole]{parent: pu}
	if ip.keyNormalizer()("7") != int64(7) || ip.keyNormalizer()(int32(7)) != int64(7) {
		t.Error("int key normalizer")
	}
	if ip.keyNormalizer()(struct{}{}) != struct{}{} {
		t.Error("int key normalizer fallback")
	}
	sp := &pivotRelation[*testTag, *pvRole]{parent: tm}
	if sp.keyNormalizer()([]byte("go")) != "go" || sp.keyNormalizer()(struct{}{}) != struct{}{} {
		t.Error("string key normalizer")
	}
	cr := &pivotRelation[*pvUser, *pvRole]{related: pr}
	if cr.castKey("x") != "x" || cr.castKey(struct{}{}) != struct{}{} {
		t.Error("castKey fallback")
	}

	var st State
	d := &pivotDest{st: &st, column: "c"}
	buf := []byte("abc")
	must(t, d.Scan(buf))
	buf[0] = 'X'
	if st.pivotRow()["c"] != "abc" {
		t.Errorf("pivot = %v", st.pivotRow())
	}
	if mergeAttrs(nil) != nil {
		t.Error("mergeAttrs(nil)")
	}
}

// The relation API end to end: eager loading through With (one query for
// the relation, constraints using the pivot), Load, the relation query,
// Save and Loaded.
func TestBelongsToManyThroughRelationAPI(t *testing.T) {
	ctx, _, log := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	must(t, pvUserRoles.Attach(ctx, users[0], []*pvRole{roles[0], roles[1]}))
	must(t, pvUserRoles.Attach(ctx, users[1], roles[1].ID, map[string]any{"expires": "x"}))

	*log = nil
	got, err := Query[*pvUser](ctx).OrderBy("id").With(pvUserRoles).Get(ctx)
	must(t, err)
	if len(*log) != 2 {
		t.Errorf("queries = %v", *log)
	}
	if len(got) != 3 || len(got[0].Roles) != 2 || len(got[1].Roles) != 1 || got[2].Roles != nil {
		t.Fatalf("roles = %v", got)
	}
	for i := range got {
		if !RelLoaded(pvUserRoles, got[i]) {
			t.Errorf("%s: roles not loaded", got[i].Name)
		}
	}
	if PivotOf(got[1].Roles[0])["expires"] != "x" {
		t.Errorf("pivot = %v", PivotOf(got[1].Roles[0]))
	}

	// A constraint may use the pivot.
	got, err = Query[*pvUser](ctx).OrderBy("id").With(pvUserRoles.Constrain(func(q *Q[*pvRole]) {
		q.WherePivotNotNull("expires")
	})).Get(ctx)
	must(t, err)
	if len(got[0].Roles) != 0 || len(got[1].Roles) != 1 {
		t.Errorf("constrained roles = %v / %v", got[0].Roles, got[1].Roles)
	}
	// So may a string path with a constraint, and a column selection.
	got, err = Query[*pvUser](ctx).OrderBy("id").With(map[string]any{"roles": func(q *Q[*pvRole]) { q.OrderByPivot("pv_role_id", "desc") }}).Get(ctx)
	must(t, err)
	if !slices.Equal(roleNames(got[0].Roles), []string{"editor", "admin"}) {
		t.Errorf("ordered roles = %v", roleNames(got[0].Roles))
	}
	got, err = Query[*pvUser](ctx).OrderBy("id").With("roles:id,name").Get(ctx)
	must(t, err)
	if len(got[0].Roles) != 2 || got[0].Roles[0].Name == "" || PivotOf(got[0].Roles[0])["pv_user_id"] == nil {
		t.Errorf("selected roles = %+v", got[0].Roles)
	}

	// Load, the relation query and Save.
	u := users[2]
	must(t, pvUserRoles.Save(ctx, u, &pvRole{Name: "fresh"}))
	must(t, Load(ctx, u, pvUserRoles))
	if len(u.Roles) != 1 || u.Roles[0].Name != "fresh" || !RelLoaded(pvUserRoles, u) {
		t.Errorf("loaded roles = %v", u.Roles)
	}
	rs, err := pvUserRoles.Query(ctx, users[0]).WherePivot("pv_role_id", roles[0].ID).Get(ctx)
	must(t, err)
	if len(rs) != 1 || rs[0].Name != "admin" {
		t.Errorf("relation query = %v", rs)
	}
}

// belongsToManyJoin turns a plain related query into the pivot query, so
// eager constraints may use the pivot.
func TestBelongsToManyJoin(t *testing.T) {
	ctx, _, _ := pvSetup(t)
	users, roles := pvSeed(ctx, t)
	must(t, pvUserRoles.Attach(ctx, users[0], roles[0].ID, map[string]any{"expires": "j"}))
	q := relBelongsToManyJoin(pvUserRoles, Query[*pvRole](ctx)).WherePivot("expires", "j")
	if again := relBelongsToManyJoin(pvUserRoles, q); again != q {
		t.Error("a turned query was turned again")
	}
	got, err := q.Get(ctx)
	must(t, err)
	if len(got) != 1 || PivotOf(got[0])["expires"] != "j" {
		t.Errorf("got %+v", got)
	}
	wrong := &Relation[*pvUser, *pvRole]{Name: "w", Kind: HasMany}
	if err := relBelongsToManyJoin(wrong, Query[*pvRole](ctx)).Err(); err == nil {
		t.Error("expected an error")
	}
	sentinel := errors.New("earlier")
	failed := Query[*pvRole](ctx)
	failed.err = sentinel
	if err := relBelongsToManyJoin(wrong, failed).Err(); !errors.Is(err, sentinel) {
		t.Errorf("err = %v", err)
	}
}
