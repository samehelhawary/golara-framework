package strata

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/support/str"
)

func wmFresh(ctx context.Context, t *testing.T, m *wmCounter) *wmCounter {
	t.Helper()
	f, ok, err := Fresh(ctx, m)
	if err != nil || !ok {
		t.Fatalf("Fresh = %v %v", ok, err)
	}
	return f
}

// Source: DatabaseEloquentIntegrationTest::testIncrementAndDecrementAreScopedToTheModelKey
func TestModelIncrementScopedToKey(t *testing.T) {
	ctx, _, _ := wmSetup(t)
	counter := wmCounter{Name: "a", Foo: 2}
	other := wmCounter{Name: "b", Foo: 2}
	must(t, Create(ctx, &counter))
	must(t, Create(ctx, &other))

	n, err := Increment(ctx, &counter, "foo", 3)
	if err != nil || n != 1 || counter.Foo != 5 || IsDirty(&counter) {
		t.Fatalf("Increment = %d %v foo %d dirty %v", n, err, counter.Foo, Dirty(&counter))
	}
	if wmFresh(ctx, t, &counter).Foo != 5 || wmFresh(ctx, t, &other).Foo != 2 {
		t.Error("increment not scoped to the key")
	}
	_, err = Decrement(ctx, &counter, "foo", 1)
	must(t, err)
	if counter.Foo != 4 || wmFresh(ctx, t, &counter).Foo != 4 || wmFresh(ctx, t, &other).Foo != 2 {
		t.Errorf("Decrement foo = %d", counter.Foo)
	}
}

// Source: DatabaseEloquentIntegrationTest::testIncrementAndDecrementEachAreScopedToTheModelKey,
// testIncrementEachWithExtraColumns, testIncrementEachOnANonExistingModelUpdatesEveryRow,
// testConfiguredAttributesAreRefreshedAfterIncrementAndDecrement
func TestModelIncrementEach(t *testing.T) {
	ctx, _, _ := wmSetup(t)
	counter := wmCounter{Name: "a", Foo: 2, Bar: 5}
	other := wmCounter{Name: "b", Foo: 2, Bar: 5}
	must(t, Create(ctx, &counter))
	must(t, Create(ctx, &other))

	n, err := IncrementEach(ctx, &counter, map[string]any{"foo": 1, "bar": 2})
	if err != nil || n != 1 || counter.Foo != 3 || counter.Bar != 7 || IsDirty(&counter) {
		t.Fatalf("IncrementEach = %d %v %+v", n, err, counter)
	}
	if f := wmFresh(ctx, t, &counter); f.Foo != 3 || f.Bar != 7 {
		t.Errorf("fresh = %+v", f)
	}
	n, err = DecrementEach(ctx, &counter, map[string]any{"foo": 3, "bar": 2})
	if err != nil || n != 1 || counter.Foo != 0 || counter.Bar != 5 {
		t.Fatalf("DecrementEach = %d %v %+v", n, err, counter)
	}
	if f := wmFresh(ctx, t, &other); f.Foo != 2 || f.Bar != 5 {
		t.Errorf("other = %+v", f)
	}

	// Extra columns are written and set on the model.
	n, err = IncrementEach(ctx, &counter, map[string]any{"foo": 5}, map[string]any{"name": "test"})
	if err != nil || n != 1 || counter.Foo != 5 || counter.Name != "test" {
		t.Fatalf("extra = %d %v %+v", n, err, counter)
	}
	if f := wmFresh(ctx, t, &counter); f.Name != "test" || f.Foo != 5 {
		t.Errorf("fresh extra = %+v", f)
	}
	if Changes(&counter)["name"] != "test" {
		t.Errorf("changes = %v", Changes(&counter))
	}

	// A model that does not exist increments every row.
	n, err = IncrementEach(ctx, &wmCounter{}, map[string]any{"foo": 1})
	if err != nil || n != 2 {
		t.Fatalf("every row = %d %v", n, err)
	}
	foos, err := Query[*wmCounter](ctx).OrderBy("id").Pluck(ctx, "foo")
	if err != nil || fmt.Sprint(foos) != "[6 3]" {
		t.Errorf("foos = %v %v", foos, err)
	}
	n, err = DecrementEach(ctx, &wmCounter{}, map[string]any{"foo": 1})
	if err != nil || n != 2 {
		t.Errorf("DecrementEach every row = %d %v", n, err)
	}
	if n, err := Increment(ctx, &wmCounter{}, "bar", 1); err != nil || n != 2 {
		t.Errorf("Increment every row = %d %v", n, err)
	}
	if n, err := Query[*wmCounter](ctx).Where("name", "b").DecrementEach(ctx, map[string]any{"bar": 1}, map[string]any{"category": 3}); err != nil || n != 1 {
		t.Errorf("Q.DecrementEach = %d %v", n, err)
	}
	if f := wmFresh(ctx, t, &other); f.Bar != 5 || f.Category == nil || *f.Category != 3 {
		t.Errorf("Q.DecrementEach row = %+v", f)
	}
}

// Source: DatabaseEloquentIntegrationTest::testIncrementAndDecrementFireModelEvents,
// testQuietIncrementAndDecrementDoNotFireModelEvents,
// testQuietIncrementAndDecrementWithExtraColumnsLeaveTheExtraColumnsDirty
func TestModelIncrementEvents(t *testing.T) {
	ctx, _, events := wmSetup(t)
	counter := wmCounter{Name: "a", Foo: 4, Bar: 4}
	must(t, Create(ctx, &counter))
	events.take()

	for _, step := range []func() (int64, error){
		func() (int64, error) { return Increment(ctx, &counter, "foo", 1) },
		func() (int64, error) { return Decrement(ctx, &counter, "foo", 1) },
		func() (int64, error) { return IncrementEach(ctx, &counter, map[string]any{"foo": 1}) },
		func() (int64, error) { return DecrementEach(ctx, &counter, map[string]any{"foo": 1}) },
	} {
		_, err := step()
		must(t, err)
	}
	want := strings.Repeat("updating updated ", 4)
	if got := strings.Join(events.take(), " ") + " "; got != want {
		t.Errorf("events = %s", got)
	}

	for _, step := range []func() (int64, error){
		func() (int64, error) { return IncrementQuietly(ctx, &counter, "foo", 1) },
		func() (int64, error) { return DecrementQuietly(ctx, &counter, "foo", 2) },
		func() (int64, error) { return IncrementEachQuietly(ctx, &counter, map[string]any{"bar": 1}) },
		func() (int64, error) { return DecrementEachQuietly(ctx, &counter, map[string]any{"bar": 3}) },
	} {
		_, err := step()
		must(t, err)
	}
	if got := events.take(); len(got) != 0 {
		t.Errorf("quiet events = %v", got)
	}
	if f := wmFresh(ctx, t, &counter); counter.Foo != 3 || counter.Bar != 2 || f.Foo != 3 || f.Bar != 2 || IsDirty(&counter) {
		t.Errorf("quiet = %+v fresh %+v", counter, f)
	}

	_, err := IncrementQuietly(ctx, &counter, "foo", 1, map[string]any{"category": 1})
	must(t, err)
	if counter.Foo != 4 || counter.Category == nil || *counter.Category != 1 || !IsDirty(&counter, "category") || IsDirty(&counter, "foo") {
		t.Errorf("extra dirty = %+v %v", counter, Dirty(&counter))
	}
	_, err = DecrementEachQuietly(ctx, &counter, map[string]any{"bar": 1}, map[string]any{"category": 2})
	must(t, err)
	if counter.Bar != 1 || *counter.Category != 2 || !IsDirty(&counter, "category") || len(events.take()) != 0 {
		t.Errorf("each extra dirty = %+v", counter)
	}
}

// Source: DatabaseEloquentIntegrationTest::testIncrementEachReturnsFalseWhenTheUpdatingEventIsCancelled
func TestModelIncrementCancelled(t *testing.T) {
	ctx, _, _ := wmSetup(t)
	counter := wmCounter{Name: "a", Foo: 1}
	must(t, Create(ctx, &counter))
	halt := errors.New("halt")
	On(Updating, func(context.Context, *wmCounter) error { return halt })
	n, err := IncrementEach(ctx, &counter, map[string]any{"foo": 1})
	if !errors.Is(err, halt) || n != 0 {
		t.Fatalf("cancelled = %d %v", n, err)
	}
	// The field changes before the event fires; the row does not.
	if counter.Foo != 2 || wmFresh(ctx, t, &counter).Foo != 1 {
		t.Errorf("foo = %d", counter.Foo)
	}
}

// Source: EloquentModelCustomCastingTest::testModelWithCustomCastsWorkWithCustomIncrementDecrement
// (decimal and float columns keep their kind)
func TestModelIncrementKinds(t *testing.T) {
	ctx, _, _ := wmSetup(t)
	amount, _ := NewDecimal[Scale2]("1.25")
	counter := wmCounter{Name: "a", Score: 1.5, Amount: amount}
	must(t, Create(ctx, &counter))
	_, err := IncrementEach(ctx, &counter, map[string]any{"score": 0.25, "amount": "2.50"})
	must(t, err)
	if counter.Score != 1.75 || counter.Amount.String() != "3.75" {
		t.Errorf("kinds = %v %s", counter.Score, counter.Amount)
	}
	if f := wmFresh(ctx, t, &counter); f.Score != 1.75 || f.Amount.String() != "3.75" {
		t.Errorf("fresh kinds = %v %s", f.Score, f.Amount)
	}
	_, err = Increment(ctx, &counter, "foo", 1.5)
	must(t, err)
	if counter.Foo != 1 {
		t.Errorf("int column with float amount = %d", counter.Foo)
	}
	_, err = Decrement(ctx, &counter, "category", 2)
	must(t, err)
	if counter.Category == nil || *counter.Category != -2 {
		t.Errorf("nil column = %v", counter.Category)
	}
	if _, err := Increment(ctx, &counter, "nope", 1); err == nil {
		t.Error("unknown column")
	}
	if _, err := Increment(ctx, &counter, "name", 1); err == nil {
		t.Error("text column")
	}
	if _, err := Increment(ctx, &counter, "foo", 1, map[string]any{"nope": 1}); err == nil {
		t.Error("unknown extra column")
	}
	if _, err := Increment(ctx, &unregistered{}, "x", 1); err == nil {
		t.Error("unregistered")
	}
	if _, err := Query[*unregistered](ctx).IncrementEach(ctx, map[string]any{"x": 1}); err == nil {
		t.Error("unregistered Q")
	}

	for _, c := range []struct {
		cur, amount any
		neg         bool
		want        string
	}{
		{int64(2), 3, false, "5"},
		{int64(2), "3", true, "-1"},
		{int64(2), "0.5", false, "2.5"},
		{"1.10", 1, false, "2.1"},
		{1.5, 1, true, "0.5"},
		{nil, 4, false, "4"},
		{new(int), int32(2), false, "2"},
		{(*int)(nil), 1, false, "1"},
		{new(int32), 1, false, "1"},
		{(*int32)(nil), 1, false, "1"},
		{(*int64)(nil), 1, false, "1"},
		{new(float64), 0.5, false, "0.5"},
		{(*float64)(nil), 2, false, "2"},
		{float32(1), float32(1), false, "2"},
		{int64(1), float32(1), true, "0"},
	} {
		got, err := addAmount(c.cur, c.amount, c.neg)
		if err != nil || fmt.Sprint(got) != c.want {
			t.Errorf("addAmount(%v, %v, %v) = %v %v, want %s", c.cur, c.amount, c.neg, got, err, c.want)
		}
	}
	for _, c := range [][2]any{{"x", 1}, {"1", "y"}, {[]byte("1"), struct{}{}}, {1.5, "y"}, {struct{}{}, 1}, {1, struct{}{}}, {int64(1), "z.z"}, {badValuer{}, 1}} {
		if _, err := addAmount(c[0], c[1], false); err == nil {
			t.Errorf("addAmount(%v, %v) = nil error", c[0], c[1])
		}
	}
}

type badValuer struct{}

func (badValuer) Value() (driver.Value, error) { return nil, errors.New("bad") }

// Source: DatabaseEloquentBuilderCreateOrFirstTest::testIncrementOrCreateMethodIncrementsExistingRecord,
// testIncrementOrCreateMethodCreatesNewRecord, testIncrementOrCreateMethodIncrementParametersArePassed,
// testIncrementOrCreateMethodExtraParametersArePassedWhenCreating
func TestIncrementOrCreate(t *testing.T) {
	ctx, _, _ := wmSetup(t)
	q := func() *Q[*wmCounter] { return Query[*wmCounter](ctx) }

	created, err := q().IncrementOrCreate(ctx, map[string]any{"name": "foo"}, IncrementOptions{Column: "foo"})
	if err != nil || !WasRecentlyCreated(created) || created.Foo != 1 || created.CreatedAt.IsZero() {
		t.Fatalf("creates = %+v %v", created, err)
	}
	got, err := q().IncrementOrCreate(ctx, map[string]any{"name": "foo"}, IncrementOptions{Column: "foo"})
	if err != nil || WasRecentlyCreated(got) || got.ID != created.ID || got.Foo != 2 || wmFresh(ctx, t, got).Foo != 2 {
		t.Fatalf("increments = %+v %v", got, err)
	}
	got, err = q().IncrementOrCreate(ctx, map[string]any{"name": "foo"}, IncrementOptions{Column: "foo", Step: 2, Extra: map[string]any{"bar": 9}})
	if err != nil || got.Foo != 4 || got.Bar != 9 || wmFresh(ctx, t, got).Bar != 9 {
		t.Fatalf("parameters = %+v %v", got, err)
	}
	extra, err := q().IncrementOrCreate(ctx, map[string]any{"name": "bar"}, IncrementOptions{Column: "foo", Default: 1, Step: 2, Extra: map[string]any{"bar": 7}})
	if err != nil || !WasRecentlyCreated(extra) || extra.Foo != 1 || extra.Bar != 7 {
		t.Fatalf("extra when creating = %+v %v", extra, err)
	}
	// An empty column is "count", which counters do not have.
	if _, err := q().IncrementOrCreate(ctx, map[string]any{"name": "baz"}, IncrementOptions{}); err == nil {
		t.Error("default column count")
	}
	if _, err := Query[*unregistered](ctx).IncrementOrCreate(ctx, nil, IncrementOptions{Column: "x"}); err == nil {
		t.Error("unregistered")
	}
}

// Source: DatabaseEloquentBuilderCreateOrFirstTest::testIncrementOrCreateMethodRetrievesRecordCreatedJustNow
// (the replica misses the row; the unique violation reads it from the writer)
func TestIncrementOrCreateReadsTheWriter(t *testing.T) {
	dir := t.TempDir()
	w, r := filepath.Join(dir, "write.db"), filepath.Join(dir, "read.db")
	for _, f := range []string{w, r} {
		must(t, os.WriteFile(f, nil, 0o600))
	}
	cfg, err := database.ParseConnectionConfig("rw", map[string]any{
		"driver": "sqlite",
		"write":  map[string]any{"database": w},
		"read":   []any{map[string]any{"database": r}},
	})
	must(t, err)
	m := database.NewManager(database.Config{Default: "rw", Connections: map[string]database.ConnectionConfig{"rw": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() {
		database.SetDefault(prev)
		_ = m.Close()
	})
	conn, err := m.Connection()
	must(t, err)
	reader, err := conn.Reader()
	must(t, err)
	ctx, _, _ := wmPrepare(t, conn, "sqlite")
	for _, s := range wmTables("sqlite")[:2] {
		_, err := reader.ExecContext(ctx, s)
		must(t, err)
	}
	err = conn.Insert(ctx, "insert into wm_counters (name, foo, created_at, updated_at) values ('foo', 1, '2026-01-01 00:00:00', '2026-01-01 00:00:00')")
	must(t, err)
	got, err := Query[*wmCounter](ctx).IncrementOrCreate(ctx, map[string]any{"name": "foo"}, IncrementOptions{Column: "foo"})
	if err != nil || WasRecentlyCreated(got) || got.ID != 1 || got.Foo != 2 {
		t.Fatalf("got %+v %v", got, err)
	}
	f, _, err := Query[*wmCounter](ctx).UseWriteConnection().Find(ctx, 1)
	if err != nil || f.Foo != 2 {
		t.Errorf("writer row = %+v", f)
	}
}

// Source: DatabaseEloquentModelTest::testInsertOrIgnoreProcessWithIncrementing,
// testInsertOrIgnoreProcessWithConflict, testInsertOrIgnoreProcessWithNamedUnique,
// testInsertOrIgnoreThrowsOnExistingModel
func TestSaveOrIgnore(t *testing.T) {
	ctx, _, events := wmSetup(t)
	m := wmCounter{Name: "taylor"}
	ok, err := SaveOrIgnore(ctx, &m)
	if err != nil || !ok || m.ID != 1 || !Exists(&m) || !WasRecentlyCreated(&m) || IsDirty(&m) || m.CreatedAt.IsZero() {
		t.Fatalf("insert = %v %v %+v", ok, err, m)
	}
	if got := strings.Join(events.take(), " "); got != "saving creating created saved" {
		t.Errorf("events = %s", got)
	}

	for _, unique := range [][]string{nil, {"name"}} {
		dup := wmCounter{Name: "taylor"}
		ok, err = SaveOrIgnore(ctx, &dup, unique...)
		if err != nil || ok || Exists(&dup) || WasRecentlyCreated(&dup) {
			t.Fatalf("conflict %v = %v %v %+v", unique, ok, err, dup)
		}
		if got := strings.Join(events.take(), " "); got != "saving creating" {
			t.Errorf("conflict events = %s", got)
		}
	}
	if n, _ := Query[*wmCounter](ctx).Count(ctx); n != 1 {
		t.Errorf("count = %d", n)
	}

	if _, err := SaveOrIgnore(ctx, &m); !errors.Is(err, ErrExistingModel) {
		t.Errorf("existing = %v", err)
	}
	if _, err := SaveOrIgnore(ctx, &unregistered{}); err == nil {
		t.Error("unregistered")
	}
	halt := errors.New("halt")
	for _, e := range []Event{Saving, Creating, Created, Saved} {
		FlushEventListeners[*wmCounter]()
		On(e, func(context.Context, *wmCounter) error { return halt })
		c := wmCounter{Name: "halt-" + e.String()}
		if _, err := SaveOrIgnore(ctx, &c); !errors.Is(err, halt) {
			t.Errorf("%s halt = %v", e, err)
		}
	}
	FlushEventListeners[*wmCounter]()
	if _, err := SaveOrIgnore(ctx, &wmCounter{Name: "x"}, []string{}...); err != nil {
		t.Errorf("empty variadic = %v", err)
	}
	// Unique IDs are set before creating.
	u := wmUnique{Name: "u"}
	ok, err = SaveOrIgnore(ctx, &u)
	if err != nil || !ok || u.UUID == "" || u.ID == 0 {
		t.Errorf("unique ids = %v %v %+v", ok, err, u)
	}
}

// Source: DatabaseEloquentModelTest::testInsertOrIgnoreProcessWithNonIncrementing
func TestSaveOrIgnoreNonIncrementing(t *testing.T) {
	ctx, _, _ := wmSetup(t)
	meta, _ := MetaOf[*wmNode]()
	meta.Incrementing = false
	t.Cleanup(func() { meta.Incrementing = true })
	n := wmNode{ID: 7, Name: "taylor"}
	ok, err := SaveOrIgnore(ctx, &n)
	if err != nil || !ok || n.ID != 7 || !Exists(&n) || !WasRecentlyCreated(&n) {
		t.Fatalf("non-incrementing = %v %v %+v", ok, err, n)
	}
}

// Source: DatabaseEloquentModelTest::testPushNoRelations, testPushEmptyOneRelation,
// testPushOneRelation, testPushEmptyManyRelation, testPushManyRelation
func TestPush(t *testing.T) {
	ctx, _, _ := wmSetup(t)
	root := wmNode{Name: "taylor"}
	must(t, Push(ctx, &root))
	if root.ID != 1 || !Exists(&root) {
		t.Fatalf("no relations = %+v", root)
	}

	empty := wmNode{Name: "empty"}
	must(t, RelSet(wmNodeRel.Parent, &empty))
	must(t, RelSet(wmNodeRel.Children, &empty))
	must(t, Push(ctx, &empty))
	if empty.ID != 2 || empty.Parent != nil || len(empty.Children) != 0 {
		t.Fatalf("empty relations = %+v", empty)
	}

	one := wmNode{Name: "one"}
	must(t, RelSet(wmNodeRel.Parent, &one, &wmNode{Name: "related1"}))
	must(t, Push(ctx, &one))
	if one.ID != 3 || one.Parent.ID != 4 || !Exists(one.Parent) {
		t.Fatalf("one relation = %+v %+v", one, one.Parent)
	}

	many := wmNode{Name: "many"}
	must(t, RelSet(wmNodeRel.Children, &many, &wmNode{Name: "related1b"}, &wmNode{Name: "related2"}))
	must(t, Push(ctx, &many))
	if many.ID != 5 || many.Children[0].ID != 6 || many.Children[1].ID != 7 {
		t.Fatalf("many relation = %+v", many)
	}

	// Changes to loaded models are saved; relations not loaded are not.
	many.Children[0].Name = "renamed"
	many.Name = "many2"
	must(t, PushQuietly(ctx, &many))
	got, err := FindOrFail[*wmNode](ctx, 6)
	if err != nil || got.Name != "renamed" {
		t.Errorf("nested change = %+v %v", got, err)
	}
	if err := Push(ctx, &unregistered{}); err == nil {
		t.Error("unregistered")
	}
	bad := wmNode{Name: "bad"}
	must(t, RelSet(wmNodeRel.Children, &bad, &wmNode{Name: strings.Repeat("x", 3)}))
	FlushEventListeners[*wmNode]()
	t.Cleanup(FlushEventListeners[*wmNode])
	halt := errors.New("halt")
	On(Saving, func(_ context.Context, n *wmNode) error {
		if n.Name == "xxx" {
			return halt
		}
		return nil
	})
	if err := Push(ctx, &bad); !errors.Is(err, halt) {
		t.Errorf("nested error = %v", err)
	}
	bad2 := wmNode{Name: "xxx"}
	if err := Push(ctx, &bad2); !errors.Is(err, halt) {
		t.Errorf("own error = %v", err)
	}
	bad3 := wmNode{Name: "bad3"}
	must(t, RelSet(wmNodeRel.Parent, &bad3, &wmNode{Name: "xxx"}))
	if err := Push(ctx, &bad3); !errors.Is(err, halt) {
		t.Errorf("one error = %v", err)
	}
}

// Source: DatabaseEloquentModelTest::testPushCircularRelations
func TestPushCircularRelations(t *testing.T) {
	ctx, log, _ := wmSetup(t)
	parent := &wmNode{ID: 1, Name: "parent"}
	must(t, RelSet(wmNodeRel.Parent, parent))
	parent.Parent = parent
	children := []*wmNode{{ID: 2, ParentID: 1, Name: "c1"}, {ID: 3, ParentID: 1, Name: "c2"}}
	for i := range children {
		must(t, RelSet(wmNodeRel.Parent, children[i]))
		children[i].Parent = parent
		must(t, RelSet(wmNodeRel.Children, children[i]))
	}
	must(t, RelSet(wmNodeRel.Children, parent))
	parent.Children = children
	log.reset()
	must(t, Push(ctx, parent))
	if log.count() != 3 {
		t.Errorf("queries = %d: %v", log.count(), log.sql)
	}
	if n, _ := Query[*wmNode](ctx).Count(ctx); n != 3 {
		t.Errorf("rows = %d", n)
	}
}

// Source: DatabaseEloquentModelTest::testPushOneRelation (a MorphTo target and the
// models of a pivot relation are pushed too)
func TestPushMorphAndPivot(t *testing.T) {
	ctx, _, _ := mpSetup(t)
	c := mpComment{Body: "hi"}
	must(t, RelSet(mpCommentable, &c, &Morph{Type: "post", Model: &mpPost{Title: "p"}}))
	must(t, Push(ctx, &c))
	p, _ := As[*mpPost](c.Commentable)
	if c.ID == 0 || p.ID == 0 {
		t.Errorf("morph push = %+v %+v", c, p)
	}
	none := mpComment{Body: "none"}
	must(t, RelSet(mpCommentable, &none))
	must(t, Push(ctx, &none))
	odd := mpComment{Body: "odd"}
	must(t, RelSet(mpCommentable, &odd, &Morph{Type: "nope", Model: &mpPost{}}))
	must(t, Push(ctx, &odd))
	wrong := mpComment{Body: "wrong"}
	must(t, RelSet(mpCommentable, &wrong, &Morph{Type: "post", Model: &mpVideo{}}))
	must(t, Push(ctx, &wrong))
	post := mpPost{Title: "tagged"}
	must(t, RelSet(mpPostTags, &post, &mpTag{Name: "go"}))
	must(t, Push(ctx, &post))
	if post.Tags[0].ID == 0 {
		t.Errorf("pivot push = %+v", post.Tags)
	}
}

// Source: DatabaseEloquentModelTest::testDiscardChanges
func TestDiscardChanges(t *testing.T) {
	ctx, _, _ := wmSetup(t)
	n := wmNode{Name: "Taylor Otwell"}
	if !IsDirty(&n) {
		t.Fatal("new model is clean")
	}
	must(t, DiscardChanges(&n))
	if n.Name != "" || n.ID != 0 {
		t.Errorf("new model = %+v", n)
	}

	c := wmCounter{Name: "a", Foo: 1}
	must(t, Create(ctx, &c))
	must(t, RelSet(wmNodeRel.Children, &n, &wmNode{Name: "kept"}))
	c.Foo = 9
	c.Name = "b"
	if !IsDirty(&c) {
		t.Fatal("not dirty")
	}
	must(t, DiscardChanges(&c))
	if c.Foo != 1 || c.Name != "a" || IsDirty(&c) || !Exists(&c) || len(Changes(&c)) != 0 {
		t.Errorf("discard = %+v", c)
	}
	// Relations stay as they are.
	saved := wmNode{Name: "n"}
	must(t, Create(ctx, &saved))
	must(t, RelSet(wmNodeRel.Children, &saved, &wmNode{Name: "kept"}))
	saved.Name = "changed"
	must(t, DiscardChanges(&saved))
	if saved.Name != "n" || len(saved.Children) != 1 || !wmNodeRel.Children.isLoaded(&saved) {
		t.Errorf("relations = %+v", saved)
	}
	if err := DiscardChanges(&unregistered{}); err == nil {
		t.Error("unregistered")
	}
	if err := DiscardChanges(&testTag{}); err == nil {
		t.Error("no tracking")
	}
}

// Source: DatabaseEloquentModelTest::testDiscardChangesWithCasts
func TestDiscardChangesWithCasts(t *testing.T) {
	ctx, _, _ := wmSetup(t)
	d := wmDoc{Data: NewJSON(map[string]any{"line_one": "123 Main Street"})}
	must(t, Create(ctx, &d))
	d.Data.V["line_one"] = "changed in place"
	if !IsDirty(&d) {
		t.Fatal("in-place change not dirty")
	}
	must(t, DiscardChanges(&d))
	if d.Data.V["line_one"] != "123 Main Street" || IsDirty(&d) {
		t.Errorf("json = %v", d.Data.V)
	}
	empty := wmDoc{}
	must(t, Create(ctx, &empty))
	empty.Data = NewJSON(map[string]any{"a": 1})
	must(t, DiscardChanges(&empty))
	if empty.Data.V != nil {
		t.Errorf("null json = %v", empty.Data.V)
	}

	var e Encrypted[string]
	e.plain = []byte("secret")
	e.V = "changed"
	e.strataRestore()
	if e.V != "secret" {
		t.Errorf("encrypted restore = %q", e.V)
	}
	e.plain = nil
	e.strataRestore()
	if e.V != "" {
		t.Errorf("encrypted null restore = %q", e.V)
	}
}

// Source: DatabaseEloquentModelTest::testUsesOverriddenHandlerWhenDiscardingAttributes
func TestHandleDiscardedAttributeViolation(t *testing.T) {
	PreventSilentlyDiscardingAttributes(true)
	var (
		gotModel any
		gotKeys  []string
		gotErr   *MassAssignmentError
	)
	HandleDiscardedAttributeViolationUsing(func(model any, keys []string, err *MassAssignmentError) error {
		gotModel, gotKeys, gotErr = model, keys, err
		return nil
	})
	t.Cleanup(func() {
		PreventSilentlyDiscardingAttributes(false)
		HandleDiscardedAttributeViolationUsing(nil)
	})
	cm, _ := MetaOf[*wmCounter]()
	cm.Guarded = []string{"name", "foo"}
	t.Cleanup(func() { cm.Guarded = nil })
	var p wmCounter
	must(t, Fill(&p, map[string]any{"bar": 2, "Foo": "bar"}))
	if _, ok := gotModel.(*wmCounter); !ok || !slices.Equal(gotKeys, []string{"Foo"}) || gotErr == nil ||
		gotErr.Error() != "Add [Foo] to fillable property to allow mass assignment on [Counter]." || p.Bar != 2 {
		t.Errorf("handler = %T %v %v %d", gotModel, gotKeys, gotErr, p.Bar)
	}
	var u testUser
	meta, _ := MetaOf[*testUser]()
	meta.Fillable = []string{"name"}
	t.Cleanup(func() { meta.Fillable = nil })
	must(t, Fill(&u, map[string]any{"name": "n", "email": "e"}))
	if !slices.Equal(gotKeys, []string{"email"}) || !strings.HasPrefix(gotErr.Error(), "Add fillable property [email]") {
		t.Errorf("discarded = %v %v", gotKeys, gotErr)
	}
	stop := errors.New("stop")
	HandleDiscardedAttributeViolationUsing(func(any, []string, *MassAssignmentError) error { return stop })
	if err := Fill(&p, map[string]any{"Foo": "bar"}); !errors.Is(err, stop) {
		t.Errorf("handler error = %v", err)
	}
}

// Source: DatabaseEloquentIntegrationTest::testCanFillAndInsert
func TestFillAndInsert(t *testing.T) {
	ctx, log, _ := wmSetup(t)
	log.reset()
	must(t, Query[*wmCounter](ctx).FillAndInsert(ctx,
		map[string]any{"name": "taylor"},
		map[string]any{"name": "nuno", "amount": "1.5"},
		map[string]any{"name": "tim", "created_at": "2025-01-02 02:00:55", "updated_at": "2025-02-19 11:41:13"},
	))
	if log.count() != 1 {
		t.Errorf("queries = %d", log.count())
	}
	all, err := Query[*wmCounter](ctx).OrderBy("id").Get(ctx)
	must(t, err)
	if len(all) != 3 || all[0].ID != 1 || all[1].Amount.String() != "1.50" {
		t.Fatalf("rows = %+v", all)
	}
	now := FreshTimestamp(ctx)
	for _, c := range all[:2] {
		if !c.CreatedAt.Equal(now) || !c.UpdatedAt.Equal(now) {
			t.Errorf("timestamps = %v %v", c.CreatedAt, c.UpdatedAt)
		}
	}
	if all[2].CreatedAt.Format("2006-01-02 15:04:05") != "2025-01-02 02:00:55" || all[2].UpdatedAt.Format("2006-01-02") != "2025-02-19" {
		t.Errorf("given timestamps = %v %v", all[2].CreatedAt, all[2].UpdatedAt)
	}

	log.reset()
	must(t, Query[*wmDoc](ctx).FillAndInsert(ctx,
		map[string]any{"id": 1, "data": map[string]any{"album": "Keep It Like a Secret"}},
		map[string]any{"id": 2, "data": `{"album":"You In Reverse"}`},
	))
	docs, err := Query[*wmDoc](ctx).OrderBy("id").Get(ctx)
	must(t, err)
	if log.count() != 2 || len(docs) != 2 || docs[0].Data.V["album"] != "Keep It Like a Secret" || docs[1].Data.V["album"] != "You In Reverse" {
		t.Errorf("json rows = %+v (%d queries)", docs, log.count())
	}
	if err := Query[*wmCounter](ctx).FillAndInsert(ctx); err != nil {
		t.Errorf("no rows = %v", err)
	}
	if err := Query[*wmCounter](ctx).FillAndInsert(ctx, map[string]any{"nope": 1}); err == nil {
		t.Error("unknown column")
	}
	if err := Query[*unregistered](ctx).FillAndInsert(ctx, map[string]any{}); err == nil {
		t.Error("unregistered")
	}
	if _, err := Query[*unregistered](ctx).FillAndInsertOrIgnore(ctx, map[string]any{}); err == nil {
		t.Error("unregistered or ignore")
	}
	if _, err := Query[*unregistered](ctx).FillAndInsertGetID(ctx, map[string]any{}); err == nil {
		t.Error("unregistered get id")
	}
	if n, err := Query[*wmCounter](ctx).FillAndInsertOrIgnore(ctx); n != 0 || err != nil {
		t.Errorf("or ignore no rows = %d %v", n, err)
	}
}

func fakeUUIDs(t *testing.T, ids ...string) {
	t.Helper()
	seq := make([]uuid.UUID, len(ids))
	for i, s := range ids {
		seq[i] = uuid.MustParse(s)
	}
	str.FakeUUIDs(t, seq...)
}

// Source: DatabaseEloquentIntegrationTest::testCanFillAndInsertWithUniqueStringIds
func TestFillAndInsertWithUniqueStringIDs(t *testing.T) {
	ctx, _, _ := wmSetup(t)
	fakeUUIDs(t, "00000000-0000-7000-0000-000000000000", "11111111-0000-7000-0000-000000000000", "22222222-0000-7000-0000-000000000000")
	must(t, Query[*wmUnique](ctx).FillAndInsert(ctx,
		map[string]any{"name": "Taylor", "role": 1, "role_string": "admin"},
		map[string]any{"name": "Nuno", "role": 1, "role_string": "admin"},
		map[string]any{"name": "Dries", "uuid": "bbbb0000-0000-7000-0000-000000000000"},
		map[string]any{"name": "Chris"},
	))
	got, err := Query[*wmUnique](ctx).OrderBy("id").Get(ctx)
	must(t, err)
	want := []string{"00000000-0000-7000-0000-000000000000", "11111111-0000-7000-0000-000000000000", "bbbb0000-0000-7000-0000-000000000000", "22222222-0000-7000-0000-000000000000"}
	for i, u := range got {
		if u.UUID != want[i] {
			t.Errorf("%s uuid = %s, want %s", u.Name, u.UUID, want[i])
		}
	}
	if got[0].Role != 1 || got[0].RoleString != "admin" || got[3].Role != 0 {
		t.Errorf("roles = %+v", got)
	}
}

// Source: DatabaseEloquentIntegrationTest::testFillAndInsertOrIgnore
func TestFillAndInsertOrIgnore(t *testing.T) {
	ctx, _, _ := wmSetup(t)
	fakeUUIDs(t, "00000000-0000-7000-0000-000000000000", "11111111-0000-7000-0000-000000000000", "22222222-0000-7000-0000-000000000000")
	n, err := Query[*wmUnique](ctx).FillAndInsertOrIgnore(ctx, map[string]any{"id": 1, "name": "Taylor", "role": 1})
	if err != nil || n != 1 {
		t.Fatalf("first = %d %v", n, err)
	}
	n, err = Query[*wmUnique](ctx).FillAndInsertOrIgnore(ctx,
		map[string]any{"id": 1, "name": "Taylor", "role": 1},
		map[string]any{"id": 2, "name": "Nuno"},
	)
	if err != nil || n != 1 {
		t.Fatalf("second = %d %v", n, err)
	}
	got, err := Query[*wmUnique](ctx).OrderBy("id").Get(ctx)
	must(t, err)
	if len(got) != 2 || got[0].UUID != "00000000-0000-7000-0000-000000000000" || got[1].UUID != "22222222-0000-7000-0000-000000000000" || got[1].Role != 0 {
		t.Errorf("rows = %+v", got)
	}
}

// Source: DatabaseEloquentIntegrationTest::testFillAndInsertGetId
func TestFillAndInsertGetID(t *testing.T) {
	ctx, log, _ := wmSetup(t)
	fakeUUIDs(t, "00000000-0000-7000-0000-000000000000")
	log.reset()
	id, err := Query[*wmUnique](ctx).FillAndInsertGetID(ctx, map[string]any{"name": "Taylor", "role": 1, "role_string": "admin"})
	if err != nil || id != 1 || log.count() != 1 {
		t.Fatalf("id = %d %v (%d queries)", id, err, log.count())
	}
	sole, err := Query[*wmUnique](ctx).Sole(ctx)
	if err != nil || sole.ID != id || sole.UUID != "00000000-0000-7000-0000-000000000000" {
		t.Errorf("sole = %+v %v", sole, err)
	}
	if _, err := Query[*wmUnique](ctx).FillAndInsertGetID(ctx, map[string]any{"nope": 1}); err == nil {
		t.Error("unknown column")
	}
}
