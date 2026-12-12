package strata

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

var t0 = time.Date(2026, 12, 9, 10, 30, 15, 123456789, time.UTC)

func clockCtx() (context.Context, *chrono.Fake) {
	f := chrono.NewFake(t0)
	return chrono.WithClock(context.Background(), f), f
}

// Source: DatabaseEloquentIntegrationTest::testBasicModelRetrieval,
// DatabaseEloquentModelTest::testInsertProcess, testTimestampsAreReturnedAsObjects
func TestCreateAndFind(t *testing.T) {
	setup(t)
	ctx, _ := clockCtx()
	u := testUser{Name: "taylor", Email: "taylor@example.com"}
	must(t, Create(ctx, &u))
	if u.ID != 1 || !Exists(&u) || !WasRecentlyCreated(&u) {
		t.Fatalf("after insert: id=%d exists=%v recent=%v", u.ID, Exists(&u), WasRecentlyCreated(&u))
	}
	want := t0.Truncate(time.Second)
	if !u.CreatedAt.Equal(want) || !u.UpdatedAt.Equal(want) {
		t.Errorf("timestamps = %v %v, want %v", u.CreatedAt, u.UpdatedAt, want)
	}
	if IsDirty(&u) {
		t.Errorf("new model dirty after save: %v", Dirty(&u))
	}

	got, ok, err := Find[*testUser](ctx, 1)
	must(t, err)
	if !ok || got.Name != "taylor" || got.Email != "taylor@example.com" || !got.CreatedAt.Equal(want) {
		t.Fatalf("Find = %+v, %v", got, ok)
	}
	if !Exists(got) || WasRecentlyCreated(got) || IsDirty(got) {
		t.Errorf("loaded model state: exists=%v recent=%v dirty=%v", Exists(got), WasRecentlyCreated(got), Dirty(got))
	}
	if !Is(&u, got) || IsNot(&u, got) {
		t.Error("Is: same row")
	}
	if _, ok, _ := Find[*testUser](ctx, 99); ok {
		t.Error("Find(99) found a row")
	}
	if Key(got) != int64(1) {
		t.Errorf("Key = %v", Key(got))
	}
}

// Source: DatabaseEloquentIntegrationTest::testUpdateOnlyWritesDirtyAttributesAndFiresEvents,
// DatabaseEloquentModelTest::testUpdateProcess, testUpdateProcessDoesntOverrideTimestamps
func TestUpdateWritesOnlyDirtyColumns(t *testing.T) {
	conn := setup(t)
	ctx, clock := clockCtx()
	u := testUser{Name: "taylor", Email: "t@example.com"}
	must(t, Create(ctx, &u))

	var log []string
	conn.Listen(func(_ context.Context, e database.QueryExecuted) { log = append(log, e.SQL) })

	// Nothing changed: no query (source: save returns true without updating).
	must(t, Save(ctx, &u))
	if len(log) != 0 {
		t.Fatalf("clean save ran %v", log)
	}

	clock.Travel(time.Hour)
	u.Name = "otwell"
	if !IsDirty(&u) || !IsDirty(&u, "name") || IsDirty(&u, "email") || IsClean(&u, "name") {
		t.Fatalf("dirty = %v", Dirty(&u))
	}
	if d := Dirty(&u); len(d) != 1 || d["name"] != "otwell" {
		t.Errorf("Dirty = %v", d)
	}
	if o := Original(&u); o["name"] != "taylor" {
		t.Errorf("Original = %v", o)
	}
	must(t, Save(ctx, &u))
	if len(log) != 1 || log[0] != `update "users" set "name" = ?, "updated_at" = ? where "id" = ?` {
		t.Fatalf("update SQL = %v", log)
	}
	if !u.UpdatedAt.Equal(t0.Add(time.Hour).Truncate(time.Second)) || !u.CreatedAt.Equal(t0.Truncate(time.Second)) {
		t.Errorf("timestamps after update = %v / %v", u.CreatedAt, u.UpdatedAt)
	}
	if !WasChanged(&u) || !WasChanged(&u, "name") || WasChanged(&u, "email") {
		t.Errorf("changes = %v", Changes(&u))
	}
	if c := Changes(&u); len(c) != 2 {
		t.Errorf("Changes = %v", c)
	}
	if IsDirty(&u) {
		t.Error("dirty after save")
	}

	// An explicit updated_at is kept (testUpdateDoesNotOverrideExplicitTimestamps).
	explicit := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	u.UpdatedAt = explicit
	u.Votes = 7
	must(t, Save(ctx, &u))
	fresh, _, err := Fresh(ctx, &u)
	must(t, err)
	if !fresh.UpdatedAt.Equal(explicit) || fresh.Votes != 7 {
		t.Errorf("fresh = %+v", fresh)
	}

	// WithoutTimestamps leaves updated_at alone (testUpdateWithoutTimestampsLeavesTheUpdatedAtColumnAlone).
	clock.Travel(time.Hour)
	u.Votes = 8
	must(t, Save(WithoutTimestamps(ctx), &u))
	if !u.UpdatedAt.Equal(explicit) {
		t.Errorf("updated_at changed without timestamps: %v", u.UpdatedAt)
	}
}

// Source: DatabaseEloquentIntegrationTest::testUpdateUsesTheOriginalPrimaryKey
func TestUpdateUsesOriginalKey(t *testing.T) {
	setup(t)
	ctx := context.Background()
	u := seedUsers(t, "a")[0]
	u.ID = 50
	u.Name = "moved"
	must(t, Save(ctx, u))
	got, ok, err := Find[*testUser](ctx, 50)
	must(t, err)
	if !ok || got.Name != "moved" {
		t.Fatalf("Find(50) = %+v, %v", got, ok)
	}
	if _, ok, _ := Find[*testUser](ctx, 1); ok {
		t.Error("old key still present")
	}
}

// Source: DatabaseEloquentModelTest::testDeleteProperlyDeletesModel,
// DatabaseEloquentIntegrationTest::testDeleteRemovesTheModelOnly
func TestDelete(t *testing.T) {
	setup(t)
	ctx := context.Background()
	us := seedUsers(t, "a", "b")
	must(t, Delete(ctx, us[0]))
	if Exists(us[0]) {
		t.Error("exists after delete")
	}
	n, err := Query[*testUser](ctx).Count(ctx)
	must(t, err)
	if n != 1 {
		t.Errorf("count = %d", n)
	}
	// Deleting a model that does not exist is a no-op.
	must(t, Delete(ctx, us[0]))
	must(t, Delete(ctx, &testUser{}))
}

// Source: DatabaseEloquentModelTest::testFreshMethodReturnsNewInstance,
// testRefreshMethodRefreshesInstance, testFreshMethodNullWhenModelDoesntExist
func TestFreshAndRefresh(t *testing.T) {
	conn := setup(t)
	ctx := context.Background()
	u := seedUsers(t, "a")[0]
	_, err := conn.Update(ctx, `update users set name = 'changed'`)
	must(t, err)
	f, ok, err := Fresh(ctx, u)
	must(t, err)
	if !ok || f.Name != "changed" || u.Name != "a" {
		t.Fatalf("Fresh = %+v (original %q)", f, u.Name)
	}
	must(t, Refresh(ctx, u))
	if u.Name != "changed" || IsDirty(u) {
		t.Errorf("Refresh = %+v dirty=%v", u, Dirty(u))
	}
	var unsaved testUser
	if _, ok, err := Fresh(ctx, &unsaved); ok || err != nil {
		t.Error("Fresh of unsaved model")
	}
	must(t, Refresh(ctx, &unsaved))
	_, err = conn.Delete(ctx, `delete from users`)
	must(t, err)
	var nf *NotFoundError
	if err := Refresh(ctx, u); !errors.As(err, &nf) {
		t.Errorf("Refresh of deleted row = %v", err)
	}
}

// Source: DatabaseEloquentModelTest::testReplicateCreatesANewModelInstanceWithSameAttributeValues,
// DatabaseEloquentIntegrationTest::testConfiguredAttributesAreExcludedWhenReplicating
func TestReplicate(t *testing.T) {
	setup(t)
	ctx := context.Background()
	u := seedUsers(t, "a")[0]
	bio := "hi"
	u.Bio = &bio
	c, err := Replicate(ctx, u, "email")
	must(t, err)
	if c.ID != 0 || !c.CreatedAt.IsZero() || !c.UpdatedAt.IsZero() || c.Email != "" || c.Name != "a" || *c.Bio != "hi" || Exists(c) {
		t.Fatalf("Replicate = %+v", c)
	}
	c.Email = "copy@example.com"
	must(t, Create(ctx, c))
	if c.ID != 2 {
		t.Errorf("replica id = %d", c.ID)
	}
}

// Source: DatabaseEloquentModelTest::testTouchMethodUpdatesTimestamps (touch)
func TestTouch(t *testing.T) {
	setup(t)
	ctx, clock := clockCtx()
	u := testUser{Name: "a", Email: "a@x"}
	must(t, Create(ctx, &u))
	clock.Travel(time.Minute)
	must(t, Touch(ctx, &u))
	fresh, _, _ := Fresh(ctx, &u)
	if !fresh.UpdatedAt.Equal(t0.Add(time.Minute).Truncate(time.Second)) {
		t.Errorf("touched updated_at = %v", fresh.UpdatedAt)
	}
	clock.Travel(time.Minute)
	must(t, Touch(ctx, &u, "born"))
	fresh, _, _ = Fresh(ctx, &u)
	if fresh.Born == nil || !fresh.Born.Equal(t0.Add(2*time.Minute).Truncate(time.Second)) {
		t.Errorf("touched born = %v", fresh.Born)
	}
	if err := Touch(ctx, &u, "nope"); err == nil {
		t.Error("touch of unknown column")
	}
	tag := testTag{Slug: "go", Label: "Go"}
	must(t, Create(ctx, &tag))
	must(t, Touch(ctx, &tag)) // no timestamps: nothing to do
}

// Source: DatabaseEloquentModelTest::testNonIncrementingKeysAreNotTouchedOnInsert (string keys)
func TestStringKeyWithoutTracking(t *testing.T) {
	conn := setup(t)
	ctx := context.Background()
	tag := testTag{Slug: "go", Label: "Go"}
	must(t, Create(ctx, &tag))
	if tag.Slug != "go" || !Exists(&tag) {
		t.Fatalf("tag = %+v", tag)
	}
	var log []string
	conn.Listen(func(_ context.Context, e database.QueryExecuted) { log = append(log, e.SQL) })
	// Without tracking every column is written.
	tag.Label = "Golang"
	must(t, Save(ctx, &tag))
	if len(log) != 1 || log[0] != `update "tags" set "slug" = ?, "label" = ? where "slug" = ?` {
		t.Errorf("update = %v", log)
	}
	if !IsDirty(&tag) || Original(&tag) != nil {
		t.Error("untracked models are always dirty and have no original")
	}
	got, err := FindOrFail[*testTag](ctx, "go")
	must(t, err)
	if got.Label != "Golang" {
		t.Errorf("tag = %+v", got)
	}
}

// Source: DatabaseEloquentBuilderTest::testFindOrFailMethodThrowsModelNotFoundException,
// DatabaseEloquentIntegrationTest::testFindOrFailWithMultipleIdsThrowsModelNotFoundException
func TestNotFoundErrors(t *testing.T) {
	setup(t)
	ctx := context.Background()
	seedUsers(t, "a", "b")
	_, err := FindOrFail[*testUser](ctx, 9)
	if err == nil || err.Error() != "No query results for model [User] 9" {
		t.Fatalf("FindOrFail = %v", err)
	}
	if !errors.Is(err, ErrModelNotFound) || !errors.Is(err, query.ErrRecordNotFound) {
		t.Error("errors.Is")
	}
	var nf *NotFoundError
	if !errors.As(err, &nf) || nf.StatusCode() != 404 {
		t.Error("errors.As / status")
	}
	_, err = Query[*testUser](ctx).FindManyOrFail(ctx, []any{1, 2, 3, 4, 3})
	if err == nil || err.Error() != "No query results for model [User] 3, 4" {
		t.Errorf("FindManyOrFail = %v", err)
	}
	got, err := Query[*testUser](ctx).FindManyOrFail(ctx, []any{1, int64(2), 2})
	if err != nil || len(got) != 2 {
		t.Errorf("FindManyOrFail(found) = %v, %v", got, err)
	}
	_, err = Query[*testUser](ctx).Where("name", "zzz").FirstOrFail(ctx)
	if err == nil || err.Error() != "No query results for model [User]." {
		t.Errorf("FirstOrFail = %v", err)
	}
	_, err = Query[*testUser](ctx).Where("name", "zzz").Sole(ctx)
	if !errors.Is(err, ErrModelNotFound) {
		t.Errorf("Sole none = %v", err)
	}
	var multi *query.MultipleRecordsFoundError
	if _, err = Query[*testUser](ctx).Sole(ctx); !errors.As(err, &multi) || multi.Count != 2 {
		t.Errorf("Sole many = %v", err)
	}
	s, err := Query[*testUser](ctx).Where("name", "a").Sole(ctx)
	if err != nil || s.Name != "a" {
		t.Errorf("Sole = %v, %v", s, err)
	}
}

// Source: DatabaseEloquentIntegrationTest::testFindOrReturnsTheModelOrTheCallbackResult
func TestFindOrFirstOr(t *testing.T) {
	setup(t)
	ctx := context.Background()
	seedUsers(t, "a")
	fallback := func() (*testUser, error) { return &testUser{Name: "fallback"}, nil }
	m, err := Query[*testUser](ctx).FindOr(ctx, 1, fallback)
	if err != nil || m.Name != "a" {
		t.Errorf("FindOr(1) = %v %v", m, err)
	}
	m, _ = Query[*testUser](ctx).FindOr(ctx, 2, fallback)
	if m.Name != "fallback" {
		t.Errorf("FindOr(2) = %v", m)
	}
	m, _ = Query[*testUser](ctx).Where("name", "x").FirstOr(ctx, fallback)
	if m.Name != "fallback" {
		t.Errorf("FirstOr = %v", m)
	}
	m, ok, err := Query[*testUser](ctx).FirstWhere(ctx, "name", "a")
	if err != nil || !ok || m.Name != "a" {
		t.Errorf("FirstWhere = %v %v %v", m, ok, err)
	}
	many, err := Query[*testUser](ctx).FindMany(ctx, nil)
	if err != nil || many != nil {
		t.Errorf("FindMany(nil) = %v %v", many, err)
	}
}

// Source: DatabaseEloquentIntegrationTest::testFirstOrNew, testFirstOrCreate,
// testCreateOrFirst, testCreateOrFirstWithinTransaction, testUpdateOrCreate
func TestFirstOrCreateFamily(t *testing.T) {
	conn := setup(t)
	ctx := context.Background()
	q := func() *Q[*testUser] { return Query[*testUser](ctx) }

	n, err := q().FirstOrNew(ctx, map[string]any{"email": "a@x"}, map[string]any{"name": "A"})
	must(t, err)
	if Exists(n) || n.Name != "A" || n.Email != "a@x" {
		t.Fatalf("FirstOrNew = %+v", n)
	}

	c, err := q().FirstOrCreate(ctx, map[string]any{"email": "a@x"}, map[string]any{"name": "A"})
	must(t, err)
	if !WasRecentlyCreated(c) || c.ID != 1 {
		t.Fatalf("FirstOrCreate (create) = %+v", c)
	}
	c2, err := q().FirstOrCreate(ctx, map[string]any{"email": "a@x"}, map[string]any{"name": "other"})
	must(t, err)
	if WasRecentlyCreated(c2) || c2.ID != 1 || c2.Name != "A" {
		t.Fatalf("FirstOrCreate (find) = %+v", c2)
	}
	f, err := q().FirstOrNew(ctx, map[string]any{"email": "a@x"}, nil)
	must(t, err)
	if !Exists(f) {
		t.Error("FirstOrNew found nothing")
	}

	// CreateOrFirst: the unique email already exists, so the existing row returns.
	e, err := q().CreateOrFirst(ctx, map[string]any{"email": "a@x"}, map[string]any{"name": "dup"})
	must(t, err)
	if e.ID != 1 || e.Name != "A" || WasRecentlyCreated(e) {
		t.Fatalf("CreateOrFirst (existing) = %+v", e)
	}
	// Inside a transaction the failed insert is rolled back to a savepoint.
	must(t, conn.Transaction(ctx, func(ctx context.Context) error {
		e, err := Query[*testUser](ctx).CreateOrFirst(ctx, map[string]any{"email": "a@x"}, map[string]any{"name": "dup"})
		if err != nil || e.ID != 1 {
			t.Errorf("CreateOrFirst in tx = %+v %v", e, err)
		}
		_, err = Query[*testUser](ctx).CreateOrFirst(ctx, map[string]any{"email": "b@x"}, map[string]any{"name": "B"})
		return err
	}))
	if n, _ := q().Count(ctx); n != 2 {
		t.Errorf("count after tx = %d", n)
	}
	// A violation that is not on the attributes is returned.
	if _, err := q().CreateOrFirst(ctx, map[string]any{"name": "Z"}, map[string]any{"email": "a@x"}); !database.IsUniqueConstraintViolation(err) {
		t.Errorf("CreateOrFirst non-attribute violation = %v", err)
	}

	up, err := q().UpdateOrCreate(ctx, map[string]any{"email": "a@x"}, map[string]any{"name": "updated"})
	must(t, err)
	if up.ID != 1 || up.Name != "updated" || WasRecentlyCreated(up) {
		t.Fatalf("UpdateOrCreate (update) = %+v", up)
	}
	nw, err := q().UpdateOrCreate(ctx, map[string]any{"email": "new@x"}, map[string]any{"name": "new"})
	must(t, err)
	if !WasRecentlyCreated(nw) || nw.Name != "new" {
		t.Fatalf("UpdateOrCreate (create) = %+v", nw)
	}

	if _, err := q().Create(ctx, map[string]any{"nope": 1}); err == nil {
		t.Error("Create with an unknown column")
	}
}

// Source: DatabaseEloquentBuilderTest::testUpdateMethodWithTimestamps (updated_at qualified),
// DatabaseEloquentIntegrationTest::testIncrementEachWithExtraColumns
func TestBulkWrites(t *testing.T) {
	conn := setup(t)
	ctx, _ := clockCtx()
	seedUsers(t, "a", "b", "c")
	var log []string
	conn.Listen(func(_ context.Context, e database.QueryExecuted) { log = append(log, e.SQL) })

	n, err := Query[*testUser](ctx).Where("votes", ">", 1).Update(ctx, map[string]any{"name": "x"})
	must(t, err)
	if n != 2 || log[0] != `update "users" set "name" = ?, "updated_at" = ? where "votes" > ?` {
		t.Fatalf("Update = %d %v", n, log)
	}
	n, err = Query[*testUser](ctx).Where("name", "a").Increment(ctx, "votes", 5, map[string]any{"bio": "inc"})
	must(t, err)
	u, _, _ := Query[*testUser](ctx).Where("name", "a").First(ctx)
	if n != 1 || u.Votes != 6 || u.Bio == nil || *u.Bio != "inc" || !u.UpdatedAt.Equal(t0.Truncate(time.Second)) {
		t.Errorf("Increment = %d %+v", n, u)
	}
	_, err = Query[*testUser](ctx).Where("name", "a").Decrement(ctx, "votes", 2)
	must(t, err)
	u, _, _ = Query[*testUser](ctx).Where("name", "a").First(ctx)
	if u.Votes != 4 {
		t.Errorf("Decrement votes = %d", u.Votes)
	}

	_, err = Query[*testUser](ctx).Upsert(ctx, []map[string]any{
		{"email": "a@example.com", "name": "a2", "votes": 1},
		{"email": "z@example.com", "name": "z", "votes": 1},
	}, []string{"email"}, nil)
	must(t, err)
	all, _ := Query[*testUser](ctx).OrderBy("id").Get(ctx)
	if got := names(all); !slices.Equal(got, []string{"a2", "x", "x", "z"}) {
		t.Errorf("after upsert = %v", got)
	}
	if all[3].CreatedAt.IsZero() || all[3].UpdatedAt.IsZero() {
		t.Error("upsert did not add timestamps")
	}
	n, err = Query[*testUser](ctx).Upsert(ctx, nil, []string{"email"}, nil)
	if n != 0 || err != nil {
		t.Errorf("empty upsert = %d %v", n, err)
	}

	must(t, Query[*testTag](ctx).Insert(ctx, map[string]any{"slug": "a", "label": "A"}))
	n, err = Query[*testUser](ctx).Where("name", "x").Delete(ctx)
	if n != 2 || err != nil {
		t.Errorf("Delete = %d %v", n, err)
	}

	// Without timestamps no updated_at is added.
	log = nil
	_, err = Query[*testTag](WithoutTimestamps(ctx)).Update(ctx, map[string]any{"label": "B"})
	must(t, err)
	if log[0] != `update "tags" set "label" = ?` {
		t.Errorf("tag update = %v", log)
	}
}

// Source: DatabaseEloquentBuilderTest::testUpdateWithTimestampValue,
// testUpdateWithQualifiedTimestampValue, testUpdateWithAlias
func TestUpdatedAtQualification(t *testing.T) {
	setup(t)
	ctx, _ := clockCtx()
	q := Query[*testUser](ctx)
	pairs := qWithUpdatedAt(ctx, q, map[string]any{"foo": "bar", "updated_at": nil})
	if len(pairs) != 2 || pairs[1].Column != "users.updated_at" || pairs[1].Value != nil {
		t.Errorf("explicit updated_at = %v", pairs)
	}
	pairs = qWithUpdatedAt(ctx, q, map[string]any{"users.updated_at": "x"})
	if len(pairs) != 1 || pairs[0].Value != "x" {
		t.Errorf("qualified updated_at = %v", pairs)
	}
	aliased := Query[*testUser](ctx)
	aliased.Builder().From("users as alias")
	pairs = qWithUpdatedAt(ctx, aliased, map[string]any{"foo": 1})
	if pairs[1].Column != "alias.updated_at" {
		t.Errorf("alias = %v", pairs)
	}
}

func TestUnregisteredModel(t *testing.T) {
	setup(t)
	ctx := context.Background()
	if _, err := MetaOf[*unregistered](); err == nil {
		t.Fatal("MetaOf(unregistered) = nil error")
	}
	q := Query[*unregistered](ctx)
	if _, err := q.Where("a", 1).Get(ctx); err == nil {
		t.Error("Get on unregistered model")
	}
	if _, _, err := Find[*unregistered](ctx, 1); err == nil {
		t.Error("Find on unregistered model")
	}
	var u unregistered
	if Save(ctx, &u) == nil || Delete(ctx, &u) == nil || Touch(ctx, &u) == nil || Refresh(ctx, &u) == nil {
		t.Error("writes on unregistered model")
	}
	if IsDirty(&u) || Exists(&u) || Key(&u) != nil || Dirty(&u) != nil || WasChanged(&u) || Is(&u, &u) {
		t.Error("state of unregistered model")
	}
	if _, err := Replicate(context.Background(), &u); err == nil {
		t.Error("Replicate of unregistered")
	}
}

func TestNoDefaultManager(t *testing.T) {
	prev := database.SetDefault(nil)
	t.Cleanup(func() { database.SetDefault(prev) })
	ctx := context.Background()
	if _, err := Query[*testUser](ctx).Get(ctx); !errors.Is(err, database.ErrNoManager) {
		t.Errorf("Get = %v", err)
	}
	if err := Save(ctx, &testUser{}); !errors.Is(err, database.ErrNoManager) {
		t.Errorf("Save = %v", err)
	}
}

// The original is a shallow copy: in-place changes behind a pointer field
// are not dirty, reassigning the field is.
func TestOriginalAliasing(t *testing.T) {
	setup(t)
	ctx := context.Background()
	bio := "old"
	u := testUser{Name: "a", Email: "a@x", Bio: &bio}
	must(t, Create(ctx, &u))
	got, _, err := Find[*testUser](ctx, u.ID)
	must(t, err)

	*got.Bio = "mutated in place"
	if IsDirty(got, "bio") {
		t.Error("in-place change through a pointer field counted as dirty")
	}
	nb := "reassigned"
	got.Bio = &nb
	if !IsDirty(got, "bio") {
		t.Error("reassigned pointer field not dirty")
	}

	o, ok := OriginalModel(got)
	if !ok || o.Name != "a" || Exists(o) || Original(o) != nil {
		t.Errorf("OriginalModel = %+v %v (state must be cleared)", o, ok)
	}
	must(t, Save(ctx, got))
	// The new original does not retain the previous one.
	o, _ = OriginalModel(got)
	if _, nested := OriginalModel(o); nested {
		t.Error("original retains a previous original")
	}
	if _, ok := OriginalModel(&testUser{}); ok {
		t.Error("OriginalModel of a new model")
	}
	if _, ok := OriginalModel(&unregistered{}); ok {
		t.Error("OriginalModel of an unregistered model")
	}
}

// WasRecentlyCreated reads a model held as an interface, and is false for
// a nil pointer and for values that are not models.
func TestWasRecentlyCreatedOfAny(t *testing.T) {
	u := &testUser{}
	u.st().wasRecentlyCreated = true
	var held any = u
	var nilUser *testUser
	if !WasRecentlyCreated(u) || !WasRecentlyCreated(held) {
		t.Error("created model not reported")
	}
	if WasRecentlyCreated(nilUser) || WasRecentlyCreated(any(nilUser)) || WasRecentlyCreated(any(3)) || WasRecentlyCreated[any](nil) {
		t.Error("nil pointer or non-model reported as created")
	}
}
