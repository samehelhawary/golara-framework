package strata

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

func wantLog(t *testing.T, step string, want ...string) {
	t.Helper()
	if got := takeLog(); !slices.Equal(got, want) {
		t.Errorf("%s: events = %q, want %q", step, got, want)
	}
}

// recordSQL collects the SQL of the default connection's queries.
func recordSQL(t *testing.T) *[]string {
	t.Helper()
	var sqls []string
	database.Conn().Listen(func(_ context.Context, e database.QueryExecuted) { sqls = append(sqls, e.SQL) })
	return &sqls
}

// Source: DatabaseEloquentModelTest::testSaveIsCancelledIfSavingEventReturnsFalse and friends,
// DatabaseEloquentIntegrationTest (model events), SoftDeletes (runSoftDelete, restore, forceDelete)
func TestModelEventsOrder(t *testing.T) {
	setupLifecycle(t)
	clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	ctx := chrono.WithClock(context.Background(), clock)

	p := testPost{Title: "a"}
	must(t, Create(ctx, &p))
	wantLog(t, "create", "hook:saving", "hook:creating", "hook:created", "hook:saved")

	must(t, Save(ctx, &p))
	wantLog(t, "clean save", "hook:saving", "hook:saved")

	clock.Travel(time.Minute)
	p.Votes = 3
	must(t, Save(ctx, &p))
	wantLog(t, "update", "hook:saving", "hook:updating", "hook:updated", "hook:saved")

	got, err := FindOrFail[*testPost](ctx, p.ID)
	must(t, err)
	wantLog(t, "find", "hook:retrieved")

	clock.Travel(time.Minute)
	sqls := recordSQL(t)
	must(t, Delete(ctx, got))
	wantLog(t, "soft delete", "hook:deleting", "hook:trashed", "hook:deleted")
	if len(*sqls) != 1 || (*sqls)[0] != `update "posts" set "deleted_at" = ?, "updated_at" = ? where "id" = ?` {
		t.Errorf("soft delete SQL = %q", *sqls)
	}
	if !IsTrashed(got) || !Exists(got) || IsDirty(got) || !got.DeletedAt.Equal(clock.Now()) || !got.UpdatedAt.Equal(clock.Now()) {
		t.Errorf("after soft delete: trashed=%v exists=%v dirty=%v %+v", IsTrashed(got), Exists(got), Dirty(got), got)
	}
	if _, ok, _ := Find[*testPost](ctx, p.ID); ok {
		t.Error("a trashed post is found")
	}
	takeLog()

	must(t, Restore(ctx, got))
	wantLog(t, "restore", "hook:restoring", "hook:saving", "hook:updating", "hook:updated", "hook:saved", "hook:restored")
	if IsTrashed(got) {
		t.Error("still trashed after restore")
	}

	c, err := Replicate(ctx, got)
	must(t, err)
	wantLog(t, "replicate", "hook:replicating")
	if c.ID != 0 || c.Title != "a" {
		t.Errorf("replica = %+v", c)
	}

	must(t, ForceDelete(ctx, got))
	wantLog(t, "force delete", "hook:forceDeleting", "hook:deleting", "hook:deleted", "hook:forceDeleted")
	if Exists(got) {
		t.Error("exists after force delete")
	}
	if n, _ := Query[*testPost](ctx).WithTrashed().Count(ctx); n != 0 {
		t.Errorf("rows after force delete = %d", n)
	}
	// Deleting a model that does not exist does nothing and fires nothing.
	must(t, Delete(ctx, got))
	must(t, ForceDelete(ctx, got))
	wantLog(t, "missing", "hook:forceDeleting")
}

func TestHaltingEvents(t *testing.T) {
	setupLifecycle(t)
	ctx := context.Background()
	for _, ev := range []string{"saving", "creating"} {
		p := testPost{Title: "halt-" + ev}
		if err := Create(ctx, &p); !errors.Is(err, errHalt) || Exists(&p) {
			t.Errorf("%s: err = %v, exists = %v", ev, err, Exists(&p))
		}
	}
	if n, _ := Query[*testPost](ctx).Count(ctx); n != 0 {
		t.Errorf("halted creates inserted %d rows", n)
	}
	// After-events return their error, but the write happened.
	p := testPost{Title: "halt-created"}
	if err := Create(ctx, &p); !errors.Is(err, errHalt) || !Exists(&p) || IsDirty(&p) {
		t.Errorf("created: err = %v, exists = %v, dirty = %v", err, Exists(&p), Dirty(&p))
	}
	p.Title = "halt-updating"
	if err := Save(ctx, &p); !errors.Is(err, errHalt) || !IsDirty(&p) {
		t.Errorf("updating: %v", err)
	}
	if fresh, _, _ := Fresh(ctx, &p); fresh.Title != "halt-created" {
		t.Errorf("halted update wrote %q", fresh.Title)
	}
	p.Title = "halt-deleting"
	must(t, SaveQuietly(ctx, &p))
	if err := Delete(ctx, &p); !errors.Is(err, errHalt) || IsTrashed(&p) {
		t.Errorf("deleting: %v", err)
	}
	p.Title = "halt-forceDeleting"
	must(t, SaveQuietly(ctx, &p))
	if err := ForceDelete(ctx, &p); !errors.Is(err, errHalt) || !Exists(&p) {
		t.Errorf("forceDeleting: %v", err)
	}
	p.Title = "halt-restoring"
	must(t, SaveQuietly(ctx, &p))
	if err := Restore(ctx, &p); !errors.Is(err, errHalt) {
		t.Errorf("restoring: %v", err)
	}
	p.Title = "halt-retrieved"
	must(t, SaveQuietly(ctx, &p))
	if _, err := Query[*testPost](ctx).Get(ctx); !errors.Is(err, errHalt) {
		t.Errorf("retrieved: %v", err)
	}
	if _, err := Query[*testPost](WithoutEvents(ctx)).Get(WithoutEvents(ctx)); err != nil {
		t.Errorf("retrieved without events: %v", err)
	}
	p.Title = "halt-replicating"
	if _, err := Replicate(ctx, &p); !errors.Is(err, errHalt) {
		t.Errorf("replicating: %v", err)
	}
}

type postObserver struct{ log *[]string }

func (o postObserver) Creating(_ context.Context, p *testPost) error {
	*o.log = append(*o.log, "observer:creating:"+p.Title)
	return nil
}

func (o postObserver) Saved(_ context.Context, p *testPost) error {
	*o.log = append(*o.log, "observer:saved")
	if p.Title == "observer-halt" {
		return errHalt
	}
	return nil
}

type allObserver struct{ n *int }

func (o allObserver) bump() error { *o.n++; return nil }

func (o allObserver) Retrieved(context.Context, *testPost) error     { return o.bump() }
func (o allObserver) Created(context.Context, *testPost) error       { return o.bump() }
func (o allObserver) Updating(context.Context, *testPost) error      { return o.bump() }
func (o allObserver) Updated(context.Context, *testPost) error       { return o.bump() }
func (o allObserver) Saving(context.Context, *testPost) error        { return o.bump() }
func (o allObserver) Deleting(context.Context, *testPost) error      { return o.bump() }
func (o allObserver) Deleted(context.Context, *testPost) error       { return o.bump() }
func (o allObserver) Trashed(context.Context, *testPost) error       { return o.bump() }
func (o allObserver) Restoring(context.Context, *testPost) error     { return o.bump() }
func (o allObserver) Restored(context.Context, *testPost) error      { return o.bump() }
func (o allObserver) Replicating(context.Context, *testPost) error   { return o.bump() }
func (o allObserver) ForceDeleting(context.Context, *testPost) error { return o.bump() }
func (o allObserver) ForceDeleted(context.Context, *testPost) error  { return o.bump() }

// Source: DatabaseEloquentModelTest::testObserversAreRegistered..., testWithoutEvents
func TestListenersAndObservers(t *testing.T) {
	setupLifecycle(t)
	// A fixed clock: with the real one, Create and Save can fall in
	// different timestamp ticks, and updated_at is dirty too.
	ctx := chrono.WithClock(context.Background(), chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)))
	var log []string
	On(Creating, func(_ context.Context, p *testPost) error {
		log = append(log, "on:creating:"+p.Title)
		return nil
	})
	On(Updated, func(_ context.Context, p *testPost) error {
		// After-events still see the changes, as in the source.
		log = append(log, "on:updated dirty="+strings.Join(sortedKeys(Dirty(p)), ","))
		if !WasChanged(p) {
			t.Error("WasChanged is false in updated")
		}
		return nil
	})
	On[*testPost](numEvents, func(context.Context, *testPost) error { return nil }) // ignored
	On[*testPost](Saving, nil)                                                      // ignored
	must(t, Observe[*testPost](postObserver{log: &log}))
	if err := Observe[*testPost](struct{}{}); err == nil || !strings.Contains(err.Error(), "has no event methods") {
		t.Errorf("Observe(struct{}) = %v", err)
	}

	p := testPost{Title: "a"}
	must(t, Create(ctx, &p))
	p.Votes = 1
	must(t, Save(ctx, &p))
	want := []string{"on:creating:a", "observer:creating:a", "observer:saved", "on:updated dirty=votes", "observer:saved"}
	if !slices.Equal(log, want) {
		t.Errorf("listeners = %q, want %q", log, want)
	}
	if IsDirty(&p) {
		t.Error("dirty after save")
	}

	log = nil
	takeLog()
	q := testPost{Title: "quiet"}
	must(t, Create(WithoutEvents(ctx), &q))
	must(t, UpdateQuietly(ctx, &q, map[string]any{"title": "quieter"}))
	must(t, DeleteQuietly(ctx, &q))
	must(t, RestoreQuietly(ctx, &q))
	must(t, ForceDeleteQuietly(ctx, &q))
	if len(log) != 0 || len(takeLog()) != 0 {
		t.Errorf("quiet operations fired %q", log)
	}

	p.Title = "observer-halt"
	if err := Save(ctx, &p); !errors.Is(err, errHalt) || IsDirty(&p) {
		t.Errorf("saved error = %v, dirty = %v", err, IsDirty(&p))
	}

	FlushEventListeners[*testPost]()
	n := 0
	MustObserve[*testPost](allObserver{n: &n})
	r := testPost{Title: "all"}
	must(t, Create(ctx, &r))                // saving, created
	_, _ = FindOrFail[*testPost](ctx, r.ID) // retrieved
	r.Votes = 9                             //
	must(t, Save(ctx, &r))                  // saving, updating, updated
	must(t, Delete(ctx, &r))                // deleting, trashed, deleted
	must(t, Restore(ctx, &r))               // restoring, saving, updating, updated, restored
	_, _ = Replicate(ctx, &r)               // replicating
	must(t, ForceDelete(ctx, &r))           // forceDeleting, deleting, deleted, forceDeleted
	if n != 2+1+3+3+5+1+4 {
		t.Errorf("observer calls = %d", n)
	}
	defer func() {
		if recover() == nil {
			t.Error("MustObserve did not panic")
		}
	}()
	MustObserve[*testPost](1)
}

func TestEventString(t *testing.T) {
	if Creating.String() != "creating" || ForceDeleted.String() != "forceDeleted" || Event(99).String() != "Event(99)" {
		t.Error(Creating.String(), ForceDeleted.String(), Event(99).String())
	}
}

// Source: DatabaseEloquentGlobalScopesTest
func TestGlobalScopes(t *testing.T) {
	setupLifecycle(t)
	ctx := context.Background()
	seedUsers(t, "a", "b", "c") // votes 1, 2, 3
	AddGlobalScope[*testUser]("voters", func(q *Q[*testUser]) { q.Where("votes", ">", 1) })
	AddGlobalScope[*testUser]("ignored", nil)
	if !HasGlobalScope[*testUser]("voters") || HasGlobalScope[*testUser]("nope") || HasGlobalScope[*testTag]("voters") {
		t.Error("HasGlobalScope")
	}

	q := Query[*testUser](ctx).Where("name", "a").OrWhere("name", "c")
	sql, err := q.ToSQL()
	must(t, err)
	if sql != `select * from "users" where ("name" = ? or "name" = ?) and "votes" > ?` {
		t.Errorf("scoped SQL = %s", sql)
	}
	if b := q.Bindings(); len(b) != 3 {
		t.Errorf("bindings = %v", b)
	}
	got, err := q.Get(ctx)
	must(t, err)
	if !slices.Equal(names(got), []string{"c"}) {
		t.Errorf("scoped get = %v", names(got))
	}
	// The query itself is not changed by running it.
	if sql, _ := q.Builder().ToSQL(); sql != `select * from "users" where "name" = ? or "name" = ?` {
		t.Errorf("query changed: %s", sql)
	}
	if n, _ := Query[*testUser](ctx).Count(ctx); n != 2 {
		t.Errorf("count = %d", n)
	}
	if n, _ := Query[*testUser](ctx).WithoutGlobalScopes("voters").Count(ctx); n != 3 {
		t.Errorf("without scope count = %d", n)
	}
	if n, _ := Query[*testUser](ctx).WithoutGlobalScopes().Count(ctx); n != 3 {
		t.Errorf("without scopes count = %d", n)
	}
	if n, _ := Query[*testUser](ctx).WithoutGlobalScopes("voters").Count(ctx); n != 3 {
		t.Errorf("without named scopes count = %d", n)
	}

	// Replacing a scope keeps its place.
	AddGlobalScope[*testUser]("voters", func(q *Q[*testUser]) { q.Where("votes", ">", 2) })
	AddGlobalScope[*testUser]("named", func(q *Q[*testUser]) { q.WhereNotNull("name") })
	if n, _ := Query[*testUser](ctx).Count(ctx); n != 1 {
		t.Errorf("replaced scope count = %d", n)
	}
	q = Query[*testUser](ctx).WithoutGlobalScopesExcept("named")
	if rs := q.RemovedScopes(); !slices.Equal(rs, []string{"voters"}) {
		t.Errorf("removed = %v", rs)
	}
	if rs := Query[*testUser](ctx).WithoutGlobalScopes().RemovedScopes(); !slices.Equal(rs, []string{"voters", "named"}) {
		t.Errorf("removed all = %v", rs)
	}
	sql, _ = Query[*testUser](ctx).WithGlobalScope("mine", func(q *Q[*testUser]) { q.Where("name", "x") }).ToSQL()
	if sql != `select * from "users" where "votes" > ? and "name" is not null and "name" = ?` {
		t.Errorf("WithGlobalScope SQL = %s", sql)
	}

	// Aggregates, values, updates and deletes are scoped.
	if v, _ := Query[*testUser](ctx).Max(ctx, "votes"); v != int64(3) {
		t.Errorf("max = %v", v)
	}
	if v, _ := Query[*testUser](ctx).Pluck(ctx, "name"); len(v) != 1 {
		t.Errorf("pluck = %v", v)
	}
	if v, _ := Query[*testUser](ctx).OrderBy("id").Value(ctx, "name"); v != "c" {
		t.Errorf("value = %v", v)
	}
	if ok, _ := Query[*testUser](ctx).Where("name", "a").Exists(ctx); ok {
		t.Error("exists ignored the scope")
	}
	if n, _ := Query[*testUser](ctx).Update(ctx, map[string]any{"bio": "voter"}); n != 1 {
		t.Errorf("update = %d", n)
	}
	if n, _ := Query[*testUser](ctx).Increment(ctx, "votes", 1); n != 1 {
		t.Errorf("increment = %d", n)
	}
	page, err := Query[*testUser](ctx).Paginate(ctx, 10, 1)
	must(t, err)
	if page.Total() != 1 {
		t.Errorf("paginate total = %d", page.Total())
	}
	cp, err := Query[*testUser](ctx).CursorPaginate(ctx, 10, nil)
	must(t, err)
	if len(cp.Items()) != 1 {
		t.Errorf("cursor paginate = %d", len(cp.Items()))
	}
	// A scoped query is a scoped subquery.
	sub := Query[*testUser](ctx).Select("id")
	sql, _ = Query[*testUser](ctx).WithoutGlobalScopes().WhereIn("id", sub).ToSQL()
	if sql != `select * from "users" where "id" in (select "id" from "users" where "votes" > ? and "name" is not null)` {
		t.Errorf("subquery SQL = %s", sql)
	}
	if n, _ := Query[*testUser](ctx).Delete(ctx); n != 1 {
		t.Errorf("delete = %d", n)
	}
	// Fresh and Refresh ignore the scopes, as the source's fresh does.
	a, ok, _ := Query[*testUser](ctx).WithoutGlobalScopes().Where("name", "a").First(ctx)
	if !ok {
		t.Fatal("a")
	}
	if f, ok, err := Fresh(ctx, a); err != nil || !ok || f.Name != "a" {
		t.Errorf("fresh = %v %v", ok, err)
	}
}

// Source: DatabaseEloquentBuilderTest::testLocalScopes..., testNestedWhereGrouping
func TestLocalScopes(t *testing.T) {
	setupLifecycle(t)
	ctx := context.Background()
	popular := func(q *Q[*testUser]) { q.Where("votes", ">", 1).OrWhere("active", true) }
	sql, _ := Query[*testUser](ctx).Where("name", "a").Scope(popular).ToSQL()
	if sql != `select * from "users" where "name" = ? and ("votes" > ? or "active" = ?)` {
		t.Errorf("scope SQL = %s", sql)
	}
	noop := func(*Q[*testUser]) {}
	sql, _ = Query[*testUser](ctx).Where("name", "a").Apply(OrWhereNot("name", "b")).Scope(noop, func(q *Q[*testUser]) { q.WhereNull("bio") }).ToSQL()
	if sql != `select * from "users" where ("name" = ? or not "name" = ?) and "bio" is null` {
		t.Errorf("scope grouping SQL = %s", sql)
	}
}

// Source: DatabaseSoftDeletingTest, DatabaseSoftDeletingScopeTest, DatabaseEloquentSoftDeletesIntegrationTest
func TestSoftDeleteQueries(t *testing.T) {
	setupLifecycle(t)
	clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	ctx := WithoutEvents(chrono.WithClock(context.Background(), clock))
	var posts []*testPost
	for _, title := range []string{"a", "b", "c"} {
		p := testPost{Title: title}
		must(t, Create(ctx, &p))
		posts = append(posts, &p)
	}
	must(t, Delete(ctx, posts[1]))

	sql, _ := Query[*testPost](ctx).ToSQL()
	if sql != `select * from "posts" where "posts"."deleted_at" is null` {
		t.Errorf("SQL = %s", sql)
	}
	titles := func(q *Q[*testPost]) []string {
		t.Helper()
		ps, err := q.OrderBy("id").Get(ctx)
		must(t, err)
		var out []string
		for _, p := range ps {
			out = append(out, p.Title)
		}
		return out
	}
	if got := titles(Query[*testPost](ctx)); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("default = %v", got)
	}
	if got := titles(Query[*testPost](ctx).WithTrashed()); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("with trashed = %v", got)
	}
	if got := titles(Query[*testPost](ctx).OnlyTrashed()); !slices.Equal(got, []string{"b"}) {
		t.Errorf("only trashed = %v", got)
	}
	if got := titles(Query[*testPost](ctx).WithTrashed().WithoutTrashed()); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("with trashed false = %v", got)
	}
	sql, _ = Query[*testPost](ctx).OnlyTrashed().ToSQL()
	if sql != `select * from "posts" where "posts"."deleted_at" is not null` {
		t.Errorf("only trashed SQL = %s", sql)
	}
	if !SoftDeletable[*testPost]() || SoftDeletable[*testUser]() || IsTrashed(posts[0]) || !IsTrashed(posts[1]) || IsTrashed(&testUser{}) {
		t.Error("SoftDeletable / IsTrashed")
	}

	// Bulk delete trashes; bulk restore and force delete.
	clock.Travel(time.Minute)
	sqls := recordSQL(t)
	if n, err := Query[*testPost](ctx).Where("title", "a").Delete(ctx); err != nil || n != 1 {
		t.Fatalf("bulk delete = %d, %v", n, err)
	}
	if (*sqls)[0] != `update "posts" set "deleted_at" = ?, "updated_at" = ? where "title" = ? and "posts"."deleted_at" is null` {
		t.Errorf("bulk delete SQL = %s", (*sqls)[0])
	}
	if got := titles(Query[*testPost](ctx)); !slices.Equal(got, []string{"c"}) {
		t.Errorf("after bulk delete = %v", got)
	}
	if n, err := Query[*testPost](ctx).Where("title", "a").Restore(ctx); err != nil || n != 1 {
		t.Fatalf("bulk restore = %d, %v", n, err)
	}
	if n, err := Query[*testPost](ctx).Join("posts as p2", "p2.id", "=", "posts.id").Where("posts.title", "a").Delete(ctx); err != nil || n != 1 {
		t.Errorf("joined delete = %d, %v", n, err)
	}
	if !strings.Contains((*sqls)[len(*sqls)-1], `set "deleted_at" = ?`) {
		t.Errorf("joined delete SQL = %s", (*sqls)[len(*sqls)-1])
	}
	must(t, firstErr(Query[*testPost](ctx).Where("title", "a").Restore(ctx)))
	if n, err := Query[*testPost](ctx).Where("title", "b").ForceDelete(ctx); err != nil || n != 1 {
		t.Fatalf("bulk force delete = %d, %v", n, err)
	}
	if n, _ := Query[*testPost](ctx).WithTrashed().Count(ctx); n != 2 {
		t.Errorf("rows = %d", n)
	}

	// Restore or create, create or restore.
	must(t, Delete(ctx, posts[2]))
	r, err := Query[*testPost](ctx).RestoreOrCreate(ctx, map[string]any{"title": "c"}, nil)
	must(t, err)
	if r.ID != posts[2].ID || IsTrashed(r) {
		t.Errorf("restore or create = %+v", r)
	}
	must(t, Delete(ctx, r))
	r, err = Query[*testPost](ctx).CreateOrRestore(ctx, map[string]any{"title": "c"}, nil)
	must(t, err)
	if r.ID != posts[2].ID || IsTrashed(r) {
		t.Errorf("create or restore = %+v", r)
	}
	r, err = Query[*testPost](ctx).RestoreOrCreate(ctx, map[string]any{"title": "new"}, nil)
	must(t, err)
	if !WasRecentlyCreated(r) {
		t.Errorf("restore or create new = %+v", r)
	}

	// Destroy and ForceDestroy.
	all, _ := Query[*testPost](ctx).WithTrashed().Pluck(ctx, "id")
	if n, err := Destroy[*testPost](ctx, all...); err != nil || n != 3 {
		t.Errorf("destroy = %d, %v", n, err)
	}
	if n, _ := Query[*testPost](ctx).OnlyTrashed().Count(ctx); n != 3 {
		t.Errorf("trashed after destroy = %d", n)
	}
	if n, err := ForceDestroy[*testPost](context.Background(), all...); err != nil || n != 3 {
		t.Errorf("force destroy = %d, %v", n, err)
	}
	if n, _ := Destroy[*testPost](ctx); n != 0 {
		t.Error("destroy nothing")
	}
	if n, _ := Query[*testPost](ctx).WithTrashed().Count(ctx); n != 0 {
		t.Errorf("rows after force destroy = %d", n)
	}
	users := seedUsers(t, "u1", "u2")
	if n, err := Destroy[*testUser](ctx, users[0].ID, users[1].ID); err != nil || n != 2 {
		t.Errorf("destroy users = %d, %v", n, err)
	}
	if n, err := ForceDestroy[*testUser](ctx, 1); err != nil || n != 0 {
		t.Errorf("force destroy users = %d, %v", n, err)
	}
	if _, err := Destroy[*unregistered](ctx, 1); err == nil {
		t.Error("destroy unregistered")
	}

	// Models that do not soft delete.
	u := seedUsers(t, "x")[0]
	if err := Restore(ctx, u); err == nil || !strings.Contains(err.Error(), "does not soft delete") {
		t.Errorf("restore user = %v", err)
	}
	must(t, ForceDelete(ctx, u))
	if Exists(u) {
		t.Error("force delete user")
	}
	if _, err := Query[*testUser](ctx).OnlyTrashed().Get(ctx); err == nil {
		t.Error("only trashed on a user")
	}
	if _, err := Query[*testUser](ctx).WithoutTrashed().Restore(ctx); err == nil {
		t.Error("restore users")
	}
	if _, err := Query[*testUser](ctx).RestoreOrCreate(ctx, nil, nil); err == nil {
		t.Error("restore or create users")
	}
	if err := Restore(ctx, &unregistered{}); err == nil || ForceDelete(ctx, &unregistered{}) == nil {
		t.Error("unregistered")
	}
	if IsForceDeleting(ctx) {
		t.Error("IsForceDeleting")
	}
}

func TestForceDeletingContext(t *testing.T) {
	setupLifecycle(t)
	ctx := context.Background()
	var seen []bool
	On(Deleting, func(ctx context.Context, _ *testPost) error {
		seen = append(seen, IsForceDeleting(ctx))
		return nil
	})
	p := testPost{Title: "a"}
	must(t, Create(ctx, &p))
	must(t, Delete(ctx, &p))
	must(t, ForceDelete(ctx, &p))
	if !slices.Equal(seen, []bool{false, true}) {
		t.Errorf("IsForceDeleting = %v", seen)
	}
}

// Source: DatabaseEloquentHasUuidsTest, DatabaseEloquentHasUlidsTest, HasUniqueIds
func TestUniqueIDs(t *testing.T) {
	setupLifecycle(t)
	ctx := Unguarded(context.Background())
	d, err := Query[*testDoc](ctx).Create(ctx, map[string]any{"name": "a"})
	must(t, err)
	if len(d.ID) != 36 || d.ID[14] != '7' || len(d.Ref) != 36 || d.ID == d.Ref {
		t.Errorf("uuid7 ids = %q %q", d.ID, d.Ref)
	}
	got, err := FindOrFail[*testDoc](ctx, d.ID)
	must(t, err)
	if got.Name != "a" {
		t.Errorf("found = %+v", got)
	}
	keep := testDoc{ID: "fixed", Name: "b"}
	must(t, Create(ctx, &keep))
	if keep.ID != "fixed" || keep.Ref == "" {
		t.Errorf("preset id = %+v", keep)
	}
	// Replicas get new IDs.
	c, err := Replicate(ctx, &keep)
	must(t, err)
	if c.ID != "" || c.Ref != "" {
		t.Errorf("replica ids = %+v", c)
	}

	if id, err := newUniqueID(context.Background(), "uuid4"); err != nil || len(id) != 36 || id[14] != '4' {
		t.Errorf("uuid4 = %q %v", id, err)
	}
	if id, err := newUniqueID(context.Background(), "ulid"); err != nil || len(id) != 26 || strings.ToLower(id) != id {
		t.Errorf("ulid = %q %v", id, err)
	}
	if _, err := newUniqueID(context.Background(), "nope"); err == nil {
		t.Error("unknown kind")
	}
	if id := NewUniqueID[*testDoc](); len(id) != 36 || NewUniqueID[*testUser]() != "" {
		t.Errorf("NewUniqueID = %q", id)
	}
	meta, _ := MetaOf[*testDoc]()
	bad := &Meta[*testDoc]{Name: "Doc", Columns: meta.Columns, Ptr: meta.Ptr, Value: meta.Value, UniqueIDs: "uuid", UniqueIDColumns: []string{"nope"}}
	if err := bad.setUniqueIDs(context.Background(), &testDoc{}); err == nil {
		t.Error("unknown unique ID column")
	}
	bad.UniqueIDColumns, bad.UniqueIDs = []string{"id"}, "nope"
	if err := bad.setUniqueIDs(context.Background(), &testDoc{}); err == nil {
		t.Error("unknown unique ID kind")
	}
}

// Source: DatabaseEloquentModelTest::testFillable, testGuarded, testUnguardAllowsAnythingToBeSet,
// testTotallyGuardedThrowsMassAssignmentException, PreventsSilentlyDiscardingAttributes
func TestMassAssignment(t *testing.T) {
	setupLifecycle(t)
	ctx := context.Background()

	// Fillable: other keys are ignored.
	var p testPost
	must(t, Fill(&p, map[string]any{"title": "a", "votes": 5, "id": 9}))
	if p.Title != "a" || p.Votes != 0 || p.ID != 0 {
		t.Errorf("fillable fill = %+v", p)
	}
	PreventSilentlyDiscardingAttributes(true)
	err := Fill(&p, map[string]any{"title": "a", "votes": 5, "id": 9})
	PreventSilentlyDiscardingAttributes(false)
	var mae *MassAssignmentError
	if !errors.As(err, &mae) || err.Error() != "Add fillable property [id, votes] to allow mass assignment on [Post]." {
		t.Errorf("prevent discarding = %v", err)
	}

	// Totally guarded: any key is an error.
	_, err = Query[*testDoc](ctx).Create(ctx, map[string]any{"name": "a"})
	if !errors.As(err, &mae) || err.Error() != "Add [name] to fillable property to allow mass assignment on [Doc]." {
		t.Errorf("totally guarded = %v", err)
	}
	if !TotallyGuarded[*testDoc]() || TotallyGuarded[*testPost]() || IsFillable[*testDoc](ctx, "name") || !IsFillable[*testDoc](Unguarded(ctx), "name") {
		t.Error("TotallyGuarded / IsFillable")
	}
	var d testDoc
	must(t, ForceFill(&d, map[string]any{"name": "forced"}))
	if d.Name != "forced" {
		t.Error("ForceFill")
	}
	if ForceFill(&unregistered{}, nil) == nil || Fill(&unregistered{}, nil) == nil {
		t.Error("unregistered fill")
	}

	// The map helpers obey the rules.
	created, err := Query[*testPost](ctx).Create(ctx, map[string]any{"title": "x", "votes": 7})
	must(t, err)
	if created.Votes != 0 {
		t.Errorf("create filled a guarded column: %+v", created)
	}
	up, err := Query[*testPost](ctx).UpdateOrCreate(ctx, map[string]any{"title": "x"}, map[string]any{"votes": 3})
	must(t, err)
	if up.Votes != 0 {
		t.Errorf("updateOrCreate filled a guarded column: %+v", up)
	}
	up, err = Query[*testPost](Unguarded(ctx)).UpdateOrCreate(Unguarded(ctx), map[string]any{"title": "x"}, map[string]any{"votes": 3})
	must(t, err)
	if up.Votes != 3 {
		t.Errorf("unguarded updateOrCreate = %+v", up)
	}
	must(t, Update(ctx, up, map[string]any{"title": "y", "votes": 1}))
	if up.Title != "y" || up.Votes != 3 {
		t.Errorf("Update = %+v", up)
	}
	if err := Update(ctx, &testPost{}, map[string]any{"title": "z"}); err != nil {
		t.Errorf("Update new = %v", err)
	}
	if Update(ctx, &unregistered{}, nil) == nil {
		t.Error("Update unregistered")
	}
	if err := Update(ctx, up, map[string]any{"title": struct{}{}}); err == nil {
		t.Error("Update bad value")
	}

	// Guarded lists compare case-insensitively and in studly form; keys
	// that are not columns are guarded.
	meta, _ := MetaOf[*testUser]()
	g := &Meta[*testUser]{Name: "User", Columns: append(slices.Clone(meta.Columns), "is_active"), Ptr: meta.Ptr, Value: meta.Value, Guarded: []string{"is_active"}}
	for key, want := range map[string]bool{
		"name": true, "is_active": false, "IS_ACTIVE": false, "is-active": false, "nope": false, "users.name": false, "_token": false,
	} {
		if got := g.isFillable(ctx, key); got != want {
			t.Errorf("isFillable(%q) = %v", key, got)
		}
	}
	g.Guarded = nil
	if !g.isFillable(ctx, "anything") || g.isGuarded("anything") {
		t.Error("unguarded model")
	}
	var u testUser
	if err := g.fillGuarded(ctx, &u, map[string]any{"nope": 1}); err == nil {
		t.Error("unknown column")
	}
}

// Source: DatabaseEloquentPrunableTest, DatabaseEloquentMassPrunableTest
func TestPrune(t *testing.T) {
	setupLifecycle(t)
	ctx := WithoutEvents(context.Background())
	for i, title := range []string{"keep", "p1", "p2", "p3", "halt-pruning"} {
		p := testPost{Title: title, Votes: int64(-i)}
		must(t, Create(ctx, &p))
		if title == "p3" {
			must(t, Delete(ctx, &p)) // trashed rows are pruned too
		}
	}
	if !IsPrunable[*testPost]() || !IsPrunable[*testLog]() || IsPrunable[*testUser]() {
		t.Error("IsPrunable")
	}
	if n, err := PrunableCount[*testPost](ctx); err != nil || n != 4 {
		t.Errorf("count = %d, %v", n, err)
	}
	var progress []int64
	total, err := Prune[*testPost](context.Background(), PruneOptions{Progress: func(n int64) { progress = append(progress, n) }})
	if total != 3 || !errors.Is(err, errHalt) || pruned != 4 {
		t.Errorf("prune = %d, %v, pruning hooks %d", total, err, pruned)
	}
	if !slices.Equal(progress, []int64{2, 3}) {
		t.Errorf("progress = %v (chunks of 2)", progress)
	}
	left, _ := Query[*testPost](ctx).WithTrashed().OrderBy("id").Pluck(ctx, "title")
	if len(left) != 2 {
		t.Errorf("left = %v", left)
	}

	for _, msg := range []string{"old", "new", "old", "old"} {
		l := testLog{Msg: msg}
		must(t, Create(ctx, &l))
	}
	progress = nil
	total, err = Prune[*testLog](ctx, PruneOptions{Chunk: 2, Progress: func(n int64) { progress = append(progress, n) }})
	if total != 3 || err != nil || !slices.Equal(progress, []int64{2, 3}) {
		t.Errorf("mass prune = %d, %v, %v", total, err, progress)
	}
	if n, _ := Query[*testLog](ctx).Count(ctx); n != 1 {
		t.Errorf("logs left = %d", n)
	}
	if total, err := Prune[*testLog](ctx, PruneOptions{}); total != 0 || err != nil {
		t.Errorf("mass prune nothing = %d, %v", total, err)
	}

	if _, err := Prune[*testUser](ctx, PruneOptions{}); err == nil || !strings.Contains(err.Error(), "User is not prunable") {
		t.Errorf("prune user = %v", err)
	}
	if _, err := PrunableCount[*testUser](ctx); err == nil {
		t.Error("count user")
	}
	if modelName[*unregistered]() != "strata.unregistered" {
		t.Error(modelName[*unregistered]())
	}

	models := PrunableModels()
	var found []string
	for _, m := range models {
		found = append(found, m.Name)
	}
	if !slices.Contains(found, "Post") || !slices.Contains(found, "Log") || slices.Contains(found, "User") {
		t.Errorf("prunable models = %v", found)
	}
	for _, m := range models {
		if m.Name == "Log" {
			if n, err := m.Count(ctx); err != nil || n != 0 {
				t.Errorf("Log count = %d, %v", n, err)
			}
			if n, err := m.Prune(ctx, PruneOptions{Chunk: 10}); err != nil || n != 0 {
				t.Errorf("Log prune = %d, %v", n, err)
			}
		}
	}
}

func firstErr[V any](_ V, err error) error { return err }
