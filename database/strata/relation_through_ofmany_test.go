package strata

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The one-of-many through tests port DatabaseEloquentHasOneThroughOfManyTest:
// users reach logins, states and prices through intermediates.
//
// The source's guessing of the relation (and join alias) name from the
// calling PHP method is not applicable: the alias is the relation's Name
// (the field name), or Name + "_of_many" when it equals R's table, as for
// HasOne one-of-many. The source's ofMany closures map to withAttributes
// (equality conditions in every subquery); a closure that joins another
// table, or a relation declared without R's global scopes, has no
// counterpart.

type otUser struct {
	Model
	ID                 int64
	LatestLogin        *otLogin
	LatestLoginSD      *otLoginSD
	FirstLogin         *otLogin
	FooState           *otState
	LastUpdatedFoo     *otState
	LatestUpdCreated   *otState
	Price              *otPrice
	PriceWithoutKey    *otPrice
	PriceWithKeyColumn *otPrice
}

type otIntermediate struct {
	Model
	SoftDeletes
	ID     int64
	UserID int64
}

type otLogin struct {
	Model
	ID             int64
	IntermediateID int64
	DeletedAt      *time.Time
}

type otLoginSD struct {
	Model
	SoftDeletes
	ID             int64
	IntermediateID int64
}

type otState struct {
	Model
	ID             int64
	State          string
	Type           string
	IntermediateID int64
	CreatedAt      string
	UpdatedAt      string
}

type otPrice struct {
	Model
	ID             int64
	PublishedAt    string
	IntermediateID int64
}

// otThrough returns a HasOneThrough one-of-many relation from otUser to R
// through otIntermediate on the source test's keys.
func otThrough[R any](name, agg, column string, attrs map[string]any, one func(*otUser) *R) *Relation[*otUser, R] {
	return &Relation[*otUser, R]{Name: name, Kind: HasOneThrough, Through: ThroughOf[*otIntermediate](),
		FirstKey: "user_id", SecondKey: "intermediate_id", OfMany: agg, OfManyColumn: column, Attributes: attrs, One: one}
}

var otUserRel = struct {
	LatestLogin        *Relation[*otUser, *otLogin]
	LatestLoginSD      *Relation[*otUser, *otLoginSD]
	FirstLogin         *Relation[*otUser, *otLogin]
	FooState           *Relation[*otUser, *otState]
	LastUpdatedFoo     *Relation[*otUser, *otState]
	LatestUpdCreated   *Relation[*otUser, *otState]
	Price              *Relation[*otUser, *otPrice]
	PriceWithoutKey    *Relation[*otUser, *otPrice]
	PriceWithKeyColumn *Relation[*otUser, *otPrice]
}{
	LatestLogin:   otThrough("latest_login", "max", "", nil, func(m *otUser) **otLogin { return &m.LatestLogin }),
	LatestLoginSD: otThrough("latest_login_with_soft_deletes", "max", "", nil, func(m *otUser) **otLoginSD { return &m.LatestLoginSD }),
	FirstLogin:    otThrough("first_login", "min", "", nil, func(m *otUser) **otLogin { return &m.FirstLogin }),
	FooState: otThrough("foo_state", "max", "id", map[string]any{"type": "foo"},
		func(m *otUser) **otState { return &m.FooState }),
	LastUpdatedFoo: otThrough("last_updated_foo_state", "max", "updated_at|id", map[string]any{"type": "foo"},
		func(m *otUser) **otState { return &m.LastUpdatedFoo }),
	LatestUpdCreated: otThrough("latest_updated_latest_created_state", "max", "updated_at|created_at", nil,
		func(m *otUser) **otState { return &m.LatestUpdCreated }),
	Price:              otThrough("price", "max", "published_at|id", nil, func(m *otUser) **otPrice { return &m.Price }),
	PriceWithoutKey:    otThrough("price_without_key_in_aggregates", "MAX", "published_at", nil, func(m *otUser) **otPrice { return &m.PriceWithoutKey }),
	PriceWithKeyColumn: otThrough("price_with_shortcut", "max", "published_at|id", nil, func(m *otUser) **otPrice { return &m.PriceWithKeyColumn }),
}

func init() {
	thRegister("OtUser", "ot_users", []string{"id"},
		func(m *otUser) []any { return []any{&m.ID} }, func(m *otUser) *State { return m.StrataState() },
		[]Relationship[*otUser]{otUserRel.LatestLogin, otUserRel.LatestLoginSD, otUserRel.FirstLogin, otUserRel.FooState,
			otUserRel.LastUpdatedFoo, otUserRel.LatestUpdCreated, otUserRel.Price, otUserRel.PriceWithoutKey, otUserRel.PriceWithKeyColumn}, "")
	thRegister("OtIntermediate", "ot_intermediates", []string{"id", "user_id", "deleted_at"},
		func(m *otIntermediate) []any { return []any{&m.ID, &m.UserID, &m.DeletedAt} }, func(m *otIntermediate) *State { return m.StrataState() }, nil, "deleted_at")
	thRegister("OtLogin", "ot_logins", []string{"id", "intermediate_id", "deleted_at"},
		func(m *otLogin) []any { return []any{&m.ID, &m.IntermediateID, &m.DeletedAt} }, func(m *otLogin) *State { return m.StrataState() }, nil, "")
	thRegister("OtLoginSD", "ot_logins", []string{"id", "intermediate_id", "deleted_at"},
		func(m *otLoginSD) []any { return []any{&m.ID, &m.IntermediateID, &m.DeletedAt} }, func(m *otLoginSD) *State { return m.StrataState() }, nil, "deleted_at")
	thRegister("OtState", "ot_states", []string{"id", "state", "type", "intermediate_id", "created_at", "updated_at"},
		func(m *otState) []any {
			return []any{&m.ID, &m.State, &m.Type, &m.IntermediateID, &m.CreatedAt, &m.UpdatedAt}
		}, func(m *otState) *State { return m.StrataState() }, nil, "")
	thRegister("OtPrice", "ot_prices", []string{"id", "published_at", "intermediate_id"},
		func(m *otPrice) []any { return []any{&m.ID, &m.PublishedAt, &m.IntermediateID} }, func(m *otPrice) *State { return m.StrataState() }, nil, "")
}

// otTables are the source test's tables (sqlite).
var otTables = []string{
	`create table ot_users (id integer primary key autoincrement)`,
	`create table ot_intermediates (id integer primary key autoincrement, user_id integer not null, deleted_at datetime)`,
	`create table ot_logins (id integer primary key autoincrement, intermediate_id integer not null, deleted_at datetime)`,
	`create table ot_states (id integer primary key autoincrement, state text not null, type text not null, intermediate_id integer not null, created_at text not null default '', updated_at text not null default '')`,
	`create table ot_prices (id integer primary key autoincrement, published_at text not null, intermediate_id integer not null)`,
}

// otSetup creates the tables and runs the seed statements.
func otSetup(t testing.TB, seed ...string) (context.Context, *queryLog) {
	t.Helper()
	ctx, _, log := rlSetup(t)
	conn, err := (&Meta[*otUser]{}).conn(ctx)
	must(t, err)
	for _, s := range append(append([]string{}, otTables...), seed...) {
		must(t, conn.Statement(ctx, s))
	}
	log.reset()
	return ctx, log
}

// otUserWith2 is the source's HasOneThroughOfManyTestUser::factory()->
// hasIntermediates(2)->create(): user 1 with intermediates 1 and 2.
var otUserWith2 = []string{
	`insert into ot_users default values`,
	`insert into ot_intermediates (user_id) values (1), (1)`,
}

func otUser1(ctx context.Context, t *testing.T) *otUser {
	t.Helper()
	u, err := FindOrFail[*otUser](ctx, 1)
	must(t, err)
	return u
}

// Source: DatabaseEloquentHasOneThroughOfManyTest::testItFailsWhenUsingInvalidAggregate,
// testItGuessesRelationName, testItGuessesRelationNameAndAddsOfManyWhenTableNameIsRelationName,
// testRelationNameCanBeSet and testQualifyingSubSelectColumn.
func TestThroughOfManyResolve(t *testing.T) {
	bad := otThrough("x", "count", "", nil, func(m *otUser) **otLogin { return &m.LatestLogin })
	if err := bad.Resolve(); err == nil || !strings.Contains(err.Error(), "invalid aggregate [count] used within ofMany relation. Available aggregates: MIN, MAX") {
		t.Errorf("bad aggregate: %v", err)
	}
	col := otThrough("x", "max", "published_at|nope", nil, func(m *otUser) **otPrice { return &m.Price })
	if err := col.Resolve(); err == nil || !strings.Contains(err.Error(), `has no column "nope"`) {
		t.Errorf("bad column: %v", err)
	}
	many := &Relation[*otUser, *otLogin]{Name: "x", Kind: HasManyThrough, Through: ThroughOf[*otIntermediate](), FirstKey: "user_id",
		SecondKey: "intermediate_id", OfMany: "max", Many: func(*otUser) *[]*otLogin { return nil }}
	if err := many.Resolve(); err == nil || !strings.Contains(err.Error(), "a hasManyThrough relation cannot be one of many") {
		t.Errorf("many through: %v", err)
	}
	// The alias is the relation name; a relation named like R's table
	// gets the _of_many suffix.
	must(t, otUserRel.LatestLogin.Resolve())
	if a := relOfManyAlias(otUserRel.LatestLogin); a != "latest_login" {
		t.Errorf("alias = %s", a)
	}
	same := otThrough("ot_logins", "max", "", nil, func(m *otUser) **otLogin { return &m.LatestLogin })
	must(t, same.Resolve())
	if a := relOfManyAlias(same); a != "ot_logins_of_many" {
		t.Errorf("table alias = %s", a)
	}
	// The key is added after the listed columns unless listed.
	must(t, otUserRel.PriceWithoutKey.Resolve())
	must(t, otUserRel.LatestUpdCreated.Resolve())
	if got := strings.Join(relOfManyColumns(otUserRel.PriceWithoutKey), ","); got != "published_at,id" {
		t.Errorf("columns = %s", got)
	}
	if got := strings.Join(relOfManyColumns(otUserRel.LatestUpdCreated), ","); got != "updated_at,created_at,id" {
		t.Errorf("columns = %s", got)
	}
}

// Source: DatabaseEloquentHasOneThroughOfManyTest::testCorrectLatestOfManyQuery
// and testGlobalScopeIsNotAppliedWhenRelationIsDefinedWithoutGlobalScopeWithComplexQuery
// (the SQL of the two-level form).
func TestThroughOfManyQuery(t *testing.T) {
	ctx, _ := otSetup(t, otUserWith2...)
	u := otUser1(ctx, t)
	sql, err := otUserRel.LatestLogin.Query(ctx, u).ToSQL()
	must(t, err)
	want := `select "ot_logins".*, "ot_intermediates"."user_id" as "laravel_through_key" from "ot_logins" inner join "ot_intermediates" on "ot_intermediates"."id" = "ot_logins"."intermediate_id" ` +
		`inner join (select max("ot_logins"."id") as "id_aggregate", "ot_intermediates"."user_id" from "ot_logins" inner join "ot_intermediates" on "ot_intermediates"."id" = "ot_logins"."intermediate_id" ` +
		`where "ot_intermediates"."user_id" = ? and "ot_intermediates"."deleted_at" is null group by "ot_intermediates"."user_id") as "latest_login" ` +
		`on "latest_login"."id_aggregate" = "ot_logins"."id" and "latest_login"."user_id" = "ot_intermediates"."user_id" where "ot_intermediates"."user_id" = ? and "ot_intermediates"."deleted_at" is null`
	if sql != want {
		t.Errorf("sql =\n%s\nwant\n%s", sql, want)
	}
	sql, err = otUserRel.Price.Query(ctx, u).ToSQL()
	must(t, err)
	want = `select "ot_prices".*, "ot_intermediates"."user_id" as "laravel_through_key" from "ot_prices" inner join "ot_intermediates" on "ot_intermediates"."id" = "ot_prices"."intermediate_id" ` +
		`inner join (select max("ot_prices"."id") as "id_aggregate", min("ot_prices"."published_at") as "published_at_aggregate", "ot_intermediates"."user_id" from "ot_prices" ` +
		`inner join "ot_intermediates" on "ot_intermediates"."id" = "ot_prices"."intermediate_id" ` +
		`inner join (select max("ot_prices"."published_at") as "published_at_aggregate", "ot_intermediates"."user_id" from "ot_prices" inner join "ot_intermediates" on "ot_intermediates"."id" = "ot_prices"."intermediate_id" ` +
		`where "ot_intermediates"."user_id" = ? and "ot_intermediates"."deleted_at" is null group by "ot_intermediates"."user_id") as "price" ` +
		`on "price"."published_at_aggregate" = "ot_prices"."published_at" and "price"."user_id" = "ot_intermediates"."user_id" ` +
		`where "ot_intermediates"."deleted_at" is null group by "ot_intermediates"."user_id") as "price" ` +
		`on "price"."id_aggregate" = "ot_prices"."id" and "price"."published_at_aggregate" = "ot_prices"."published_at" and "price"."user_id" = "ot_intermediates"."user_id" ` +
		`where "ot_intermediates"."user_id" = ? and "ot_intermediates"."deleted_at" is null`
	if sql != want {
		t.Errorf("two-level sql =\n%s\nwant\n%s", sql, want)
	}
}

// Source: DatabaseEloquentHasOneThroughOfManyTest::testCorrectLatestOfManyExistenceQuery.
func TestThroughOfManyExistenceQuery(t *testing.T) {
	ctx, _ := otSetup(t)
	sql, err := Query[*otUser](ctx).Has("latest_login").ToSQL()
	must(t, err)
	want := `select * from "ot_users" where exists (select * from "ot_logins" inner join "ot_intermediates" on "ot_intermediates"."id" = "ot_logins"."intermediate_id" ` +
		`inner join (select max("ot_logins"."id") as "id_aggregate", "ot_intermediates"."user_id" from "ot_logins" inner join "ot_intermediates" on "ot_intermediates"."id" = "ot_logins"."intermediate_id" ` +
		`where "ot_intermediates"."deleted_at" is null group by "ot_intermediates"."user_id") as "latest_login" on "latest_login"."id_aggregate" = "ot_logins"."id" and "latest_login"."user_id" = "ot_intermediates"."user_id" ` +
		`where "ot_users"."id" = "ot_intermediates"."user_id" and "ot_intermediates"."deleted_at" is null)`
	if sql != want {
		t.Errorf("sql =\n%s\nwant\n%s", sql, want)
	}
}

// Source: DatabaseEloquentHasOneThroughOfManyTest::testEagerLoadingAppliesConstraintsToInnerJoinSubQuery,
// testEagerLoadingAppliesConstraintsToQuery, testItEagerLoadsCorrectModels
// and testEagerLoadingWithMultipleAggregates: one query per relation, the
// parent keys in the innermost aggregate subquery.
func TestThroughOfManyEager(t *testing.T) {
	ctx, log := otSetup(t,
		`insert into ot_users default values`, `insert into ot_users default values`, `insert into ot_users default values`,
		`insert into ot_intermediates (user_id) values (1), (1), (2), (2)`,
		`insert into ot_logins (intermediate_id) values (2), (1), (3)`,
		// user 1: intermediate 2 then 1 at 05-01 (id 2 wins the tie), 1 at 04-01.
		// user 2: intermediate 4 at 05-01, 3 at 04-01.
		`insert into ot_prices (intermediate_id, published_at) values (2, '2021-05-01'), (1, '2021-05-01'), (1, '2021-04-01'), (4, '2021-05-01'), (3, '2021-04-01')`,
	)
	users, err := Query[*otUser](ctx).With("latest_login", "price").OrderBy("id").Get(ctx)
	must(t, err)
	if log.count() != 3 {
		t.Fatalf("%d queries: %q", log.count(), log.sql)
	}
	if !strings.Contains(log.sql[1], `where "ot_intermediates"."user_id" in (?, ?, ?) and "ot_intermediates"."deleted_at" is null group by "ot_intermediates"."user_id") as "latest_login"`) {
		t.Errorf("eager sql = %s", log.sql[1])
	}
	if users[0].LatestLogin == nil || users[0].LatestLogin.ID != 2 || users[1].LatestLogin == nil || users[1].LatestLogin.ID != 3 || users[2].LatestLogin != nil {
		t.Errorf("latest = %+v %+v %+v", users[0].LatestLogin, users[1].LatestLogin, users[2].LatestLogin)
	}
	if !RelLoaded(otUserRel.LatestLogin, users[0]) || !RelLoaded(otUserRel.LatestLogin, users[2]) {
		t.Errorf("not marked loaded")
	}
	if users[0].Price == nil || users[0].Price.ID != 2 || users[1].Price == nil || users[1].Price.ID != 4 || users[2].Price != nil {
		t.Errorf("price = %+v %+v %+v", users[0].Price, users[1].Price, users[2].Price)
	}
	// An eager constraint applies to the outer query.
	users, err = Query[*otUser](ctx).With(map[string]any{
		"latest_login:id,intermediate_id": func(q *Q[*otLogin]) { q.Where("ot_logins.id", "!=", 2) },
	}).OrderBy("id").Get(ctx)
	must(t, err)
	if users[0].LatestLogin != nil || users[1].LatestLogin == nil || users[1].LatestLogin.ID != 3 {
		t.Errorf("constrained = %+v %+v", users[0].LatestLogin, users[1].LatestLogin)
	}
}

// Source: DatabaseEloquentHasOneThroughOfManyTest::testItGetsCorrectResults,
// testResultDoesNotHaveAggregateColumn, testItGetsCorrectResultsUsingShortcutMethod,
// testItGetsWithConstraintsCorrectResults, testGet, testCount, testExists
// and testAggregate.
func TestThroughOfManyResults(t *testing.T) {
	// The previous login hangs off the last intermediate, the latest off
	// the first.
	ctx, _ := otSetup(t, append(otUserWith2, `insert into ot_logins (intermediate_id) values (2), (1)`)...)
	u := otUser1(ctx, t)
	latest, ok, err := otUserRel.LatestLogin.First(ctx, u)
	if err != nil || !ok || latest.ID != 2 {
		t.Fatalf("latest = %+v %v %v", latest, ok, err)
	}
	// The aggregate columns stay out of the model: it round-trips clean.
	if IsDirty(latest) || !Exists(latest) || latest.IntermediateID != 1 {
		t.Errorf("latest = %+v", latest)
	}
	if v := otUserRel.LatestLogin.rm.State(latest).throughKeyValue(); v == nil {
		t.Errorf("through key missing")
	}
	got, err := otUserRel.LatestLogin.Get(ctx, u)
	if err != nil || len(got) != 1 || got[0].ID != 2 {
		t.Errorf("get = %+v %v", got, err)
	}
	got, err = otUserRel.LatestLogin.Query(ctx, u).WhereKey(1).Get(ctx)
	if err != nil || len(got) != 0 {
		t.Errorf("constrained get = %+v %v", got, err)
	}
	_, ok, err = otUserRel.LatestLogin.Query(ctx, u).WhereKey(1).First(ctx)
	if err != nil || ok {
		t.Errorf("constrained first = %v %v", ok, err)
	}
	n, err := otUserRel.LatestLogin.Query(ctx, u).Count(ctx)
	if err != nil || n != 1 {
		t.Errorf("count = %d %v", n, err)
	}
	for id, want := range map[int64]bool{1: false, 2: true} {
		ok, err := otUserRel.LatestLogin.Query(ctx, u).WhereKey(id).Exists(ctx)
		if err != nil || ok != want {
			t.Errorf("exists %d = %v %v", id, ok, err)
		}
	}
	first, ok, err := otUserRel.FirstLogin.First(ctx, u)
	if err != nil || !ok || first.ID != 1 {
		t.Errorf("first = %+v %v %v", first, ok, err)
	}
	// Lazy loading through the generic loader.
	must(t, Load(ctx, u, "latest_login", "first_login"))
	if u.LatestLogin == nil || u.LatestLogin.ID != 2 || u.FirstLogin == nil || u.FirstLogin.ID != 1 {
		t.Errorf("loaded = %+v %+v", u.LatestLogin, u.FirstLogin)
	}
}

// Source: DatabaseEloquentHasOneThroughOfManyTest::testItGetsCorrectResultsUsingShortcutReceivingMultipleColumnsMethod,
// testKeyIsAddedToAggregatesWhenMissing, testMultipleAggregates and
// testItGetsCorrectResultUsingAtLeastTwoAggregatesDistinctFromId.
func TestThroughOfManyColumns(t *testing.T) {
	ctx, _ := otSetup(t, append(otUserWith2,
		`insert into ot_prices (intermediate_id, published_at) values (2, '2021-05-01 00:00:00'), (1, '2021-05-01 00:00:00')`,
		`insert into ot_states (state, type, intermediate_id, created_at, updated_at) values ('state', 'type', 2, '2023-01-01', '2023-01-03'), ('state', 'type', 1, '2023-01-01', '2023-01-02')`,
	)...)
	u := otUser1(ctx, t)
	for name, r := range map[string]*Relation[*otUser, *otPrice]{
		"shortcut":    otUserRel.PriceWithKeyColumn,
		"without key": otUserRel.PriceWithoutKey,
		"aggregates":  otUserRel.Price,
	} {
		p, ok, err := r.First(ctx, u)
		if err != nil || !ok || p.ID != 2 {
			t.Errorf("%s: %+v %v %v", name, p, ok, err)
		}
	}
	s, ok, err := otUserRel.LatestUpdCreated.First(ctx, u)
	if err != nil || !ok || s.ID != 1 {
		t.Errorf("two aggregates = %+v %v %v", s, ok, err)
	}
	sql, err := otUserRel.LatestUpdCreated.Query(ctx, u).ToSQL()
	must(t, err)
	if !strings.Contains(sql, `select max("ot_states"."id") as "id_aggregate", min("ot_states"."created_at") as "created_at_aggregate", min("ot_states"."updated_at") as "updated_at_aggregate"`) {
		t.Errorf("three levels = %s", sql)
	}
}

// Source: DatabaseEloquentHasOneThroughOfManyTest::testJoinConstraints,
// testWithConstraintNotInAggregate, testWithExists and
// testWithExistsWithConstraintsInJoinSubSelect: withAttributes stand in
// for the source's where closures.
func TestThroughOfManyConstraints(t *testing.T) {
	ctx, _ := otSetup(t, otUserWith2...)
	u := otUser1(ctx, t)
	users, err := Query[*otUser](ctx).WithExists("foo_state", "latest_login").Get(ctx)
	must(t, err)
	for _, rel := range []string{"foo_state", "latest_login"} {
		if v, ok := AggregateBool(users[0], rel+"_exists"); !ok || v {
			t.Errorf("%s exists = %v %v", rel, v, ok)
		}
	}
	conn, err := (&Meta[*otUser]{}).conn(ctx)
	must(t, err)
	for _, s := range []string{
		`insert into ot_logins (intermediate_id) values (1)`,
		`insert into ot_states (state, type, intermediate_id, updated_at) values ('draft', 'foo', 2, '2020-01-01 00:00:00'), ('active', 'foo', 1, '2021-01-01 12:00:00'), ('baz', 'bar', 1, '2021-01-01 12:00:00')`,
	} {
		must(t, conn.Statement(ctx, s))
	}
	users, err = Query[*otUser](ctx).WithExists("foo_state", "latest_login").Get(ctx)
	must(t, err)
	for _, rel := range []string{"foo_state", "latest_login"} {
		if v, ok := AggregateBool(users[0], rel+"_exists"); !ok || !v {
			t.Errorf("%s exists = %v %v", rel, v, ok)
		}
	}
	foo, ok, err := otUserRel.FooState.First(ctx, u)
	if err != nil || !ok || foo.ID != 2 {
		t.Errorf("foo state = %+v %v %v", foo, ok, err)
	}
	last, ok, err := otUserRel.LastUpdatedFoo.First(ctx, u)
	if err != nil || !ok || last.ID != 2 {
		t.Errorf("last updated foo = %+v %v %v", last, ok, err)
	}
	sql, err := otUserRel.FooState.Query(ctx, u).ToSQL()
	must(t, err)
	if strings.Count(sql, `"ot_states"."type" = ?`) != 2 {
		t.Errorf("constraint not in both queries: %s", sql)
	}
}

// Source: DatabaseEloquentHasOneThroughOfManyTest::testHasNested,
// testWithHasNested and testHasCount.
func TestThroughOfManyHas(t *testing.T) {
	ctx, _ := otSetup(t, append(otUserWith2, `insert into ot_logins (intermediate_id) values (1), (2)`)...)
	for id, want := range map[int64]bool{1: false, 2: true} {
		found, err := Query[*otUser](ctx).WhereHas("latest_login", func(q *Q[*otLogin]) { q.Where("ot_logins.id", id) }).Exists(ctx)
		if err != nil || found != want {
			t.Errorf("whereHas %d = %v %v", id, found, err)
		}
	}
	u, ok, err := Query[*otUser](ctx).WithWhereHas("latest_login", func(q *Q[*otLogin]) { q.Where("ot_logins.id", 2) }).First(ctx)
	if err != nil || !ok || !RelLoaded(otUserRel.LatestLogin, u) || u.LatestLogin == nil || u.LatestLogin.ID != 2 {
		t.Errorf("withWhereHas = %+v %v %v", u, ok, err)
	}
	found, err := Query[*otUser](ctx).WithWhereHas("latest_login", func(q *Q[*otLogin]) { q.Where("ot_logins.id", 1) }).Exists(ctx)
	if err != nil || found {
		t.Errorf("withWhereHas previous = %v %v", found, err)
	}
	users, err := Query[*otUser](ctx).WithCount("latest_login").Get(ctx)
	must(t, err)
	if n, ok := AggregateInt(users[0], "latest_login_count"); !ok || n != 1 {
		t.Errorf("count = %d %v", n, ok)
	}
}

// Source: DatabaseEloquentHasOneThroughOfManyTest::testIsMethod,
// testIsMethodComparesTheFarParent and testIsNotMethod: IsCurrent runs
// the source's is() query.
func TestThroughOfManyIsCurrent(t *testing.T) {
	ctx, _ := otSetup(t,
		`insert into ot_users default values`, `insert into ot_users default values`,
		`insert into ot_intermediates (user_id) values (1), (1), (2)`,
		`insert into ot_logins (intermediate_id) values (2), (1), (3)`,
	)
	u := otUser1(ctx, t)
	other, err := FindOrFail[*otUser](ctx, 2)
	must(t, err)
	logins, err := Query[*otLogin](ctx).OrderBy("id").Get(ctx)
	must(t, err)
	for _, c := range []struct {
		user  *otUser
		login int
		want  bool
	}{{u, 0, false}, {u, 1, true}, {u, 2, false}, {other, 2, true}, {other, 1, false}} {
		got, err := RelIsCurrent(ctx, otUserRel.LatestLogin, c.user, logins[c.login])
		if err != nil || got != c.want {
			t.Errorf("user %d login %d: %v %v, want %v", c.user.ID, logins[c.login].ID, got, err, c.want)
		}
	}
	if ok, err := RelIsCurrent(ctx, otUserRel.LatestLogin, u, nil); ok || err != nil {
		t.Errorf("nil = %v %v", ok, err)
	}
	if ok, err := RelIsCurrent(ctx, otUserRel.LatestLogin, &otUser{}, logins[1]); ok || err != nil {
		t.Errorf("no parent key = %v %v", ok, err)
	}
	bad := otThrough("x", "avg", "", nil, func(m *otUser) **otLogin { return &m.LatestLogin })
	if _, err := RelIsCurrent(ctx, bad, u, logins[1]); err == nil {
		t.Errorf("unresolved relation: no error")
	}
}

// IsCurrent on a HasOne one-of-many compares the keys before querying,
// and other relations answer as Is.
func TestIsCurrentHasOne(t *testing.T) {
	ctx, _ := thSetup(t)
	u, err := FindOrFail[*thUser](ctx, 1)
	must(t, err)
	logins, err := Query[*thLogin](ctx).OrderBy("id").Get(ctx)
	must(t, err)
	for i, want := range []bool{false, false, true, false} {
		got, err := RelIsCurrent(ctx, thUserRel.LatestLogin, u, logins[i])
		if err != nil || got != want {
			t.Errorf("login %d: %v %v, want %v", logins[i].ID, got, err, want)
		}
	}
	posts, err := Query[*thPost](ctx).OrderBy("id").Get(ctx)
	must(t, err)
	c, err := FindOrFail[*thCountry](ctx, 1)
	must(t, err)
	if ok, err := RelIsCurrent(ctx, thCountryRel.FirstPost, c, posts[0]); !ok || err != nil {
		t.Errorf("through first post = %v %v", ok, err)
	}
	if ok, err := RelIsCurrent(ctx, thCountryRel.FirstPost, c, posts[3]); ok || err != nil {
		t.Errorf("other country's post = %v %v", ok, err)
	}
	if ok, err := RelIsCurrent(ctx, thUserRel.Posts, u, posts[0]); ok || err != nil {
		t.Errorf("many relation = %v %v", ok, err)
	}
}

// Source: DatabaseEloquentHasOneThroughOfManyTest::testWithSoftDeletes:
// R's soft delete scope applies in the subqueries too; trashed
// intermediate models are left out of the subqueries as well.
func TestThroughOfManySoftDeletes(t *testing.T) {
	ctx, _ := otSetup(t, append(otUserWith2, `insert into ot_logins (intermediate_id) values (1), (2)`)...)
	u := otUser1(ctx, t)
	l, ok, err := otUserRel.LatestLoginSD.First(ctx, u)
	if err != nil || !ok || l.ID != 2 {
		t.Fatalf("latest = %+v %v %v", l, ok, err)
	}
	conn, err := (&Meta[*otUser]{}).conn(ctx)
	must(t, err)
	must(t, conn.Statement(ctx, `update ot_logins set deleted_at = '2026-01-01 00:00:00' where id = 2`))
	l, ok, err = otUserRel.LatestLoginSD.First(ctx, u)
	if err != nil || !ok || l.ID != 1 {
		t.Errorf("latest after trashing = %+v %v %v", l, ok, err)
	}
	// Without R's soft deletes the trashed login is still the latest;
	// trashing its intermediate leaves it out.
	plain, ok, err := otUserRel.LatestLogin.First(ctx, u)
	if err != nil || !ok || plain.ID != 2 {
		t.Errorf("latest without soft deletes = %+v %v %v", plain, ok, err)
	}
	must(t, conn.Statement(ctx, `update ot_intermediates set deleted_at = '2026-01-01 00:00:00' where id = 2`))
	plain, ok, err = otUserRel.LatestLogin.First(ctx, u)
	if err != nil || !ok || plain.ID != 1 {
		t.Errorf("latest with trashed intermediate = %+v %v %v", plain, ok, err)
	}
	users, err := Query[*otUser](ctx).With("latest_login").Get(ctx)
	must(t, err)
	if users[0].LatestLogin == nil || users[0].LatestLogin.ID != 1 {
		t.Errorf("eager with trashed intermediate = %+v", users[0].LatestLogin)
	}
}

// The existence query of a one-of-many through relation on a parent
// query of R's or the intermediate model's table aliases that table and
// matches the aggregate join to the alias (the source's
// qualifyOneOfManyJoinWithThroughParentAlias).
func TestThroughOfManySelfExistence(t *testing.T) {
	ctx, _ := otSetup(t)
	conn, err := (&Meta[*otUser]{}).conn(ctx)
	must(t, err)
	r := otUserRel.LatestLogin
	must(t, r.Resolve())
	q, rt := relThroughExistence(r, conn, parentRef{from: "ot_intermediates"})
	sql, err := q.ToSQL()
	must(t, err)
	if rt != "ot_logins" || !strings.Contains(sql, `as "latest_login" on "latest_login"."id_aggregate" = "ot_logins"."id" and "latest_login"."user_id" = "laravel_reserved_`) {
		t.Errorf("intermediate self sql = %s", sql)
	}
	q, rt = relThroughExistence(r, conn, parentRef{from: "ot_logins"})
	sql, err = q.ToSQL()
	must(t, err)
	if !strings.HasPrefix(rt, "laravel_reserved_") || !strings.Contains(sql, `"latest_login"."id_aggregate" = "`+rt+`"."id" and "latest_login"."user_id" = "ot_intermediates"."user_id"`) {
		t.Errorf("related self sql (%s) = %s", rt, sql)
	}
}
