package feature_test

import (
	"context"
	"encoding/json"
	"errors"
	stdhttp "net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/feature"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

type user struct {
	ID    int64
	Admin bool
}

func (u *user) AuthIdentifier() any { return u.ID }

type team struct{ Slug string }

func (t team) FeatureScope() string { return "team|" + t.Slug }

// wrapped is a user the auth services wrap around a model.
type wrapped struct{ m *user }

func (w wrapped) AuthModel() any { return w.m }

var ctx = context.Background()

func TestScopeKey(t *testing.T) {
	var guest *user
	for _, c := range []struct {
		scope any
		want  string
	}{
		{nil, feature.NullScope},
		{guest, feature.NullScope},
		{"acme", "acme"},
		{42, "42"},
		{uint8(7), "7"},
		{&user{ID: 3}, "feature_test.user|3"},
		{wrapped{&user{ID: 4}}, "feature_test.user|4"},
		{team{"red"}, "team|red"},
	} {
		got, err := feature.ScopeKey(c.scope)
		if err != nil || got != c.want {
			t.Errorf("ScopeKey(%#v) = %q, %v; want %q", c.scope, got, err, c.want)
		}
	}
	if _, err := feature.ScopeKey(3.5); !errors.Is(err, feature.ErrScope) {
		t.Errorf("a float scope: err = %v", err)
	}
}

func newManager(current any) (*feature.Manager, *feature.Memory) {
	store := feature.NewMemory()
	m := feature.New(store).ResolveScopeUsing(func(context.Context) (any, error) { return current, nil })
	return m, store
}

func TestResolvedValuesAreStored(t *testing.T) {
	admin, member := &user{ID: 1, Admin: true}, &user{ID: 2}
	m, store := newManager(admin)
	calls := 0
	m.Define("new-dashboard", feature.Func(func(_ context.Context, u *user) bool {
		calls++
		return u.Admin
	}))

	if !m.Active(ctx, "new-dashboard") || m.For(member).Active(ctx, "new-dashboard") {
		t.Fatal("the resolver's values were not used")
	}
	// Stored: a changed user keeps the value of the first check.
	member.Admin = true
	if m.For(member).Active(ctx, "new-dashboard") || calls != 2 {
		t.Errorf("resolved again: calls %d", calls)
	}
	if v, ok, _ := store.Get(ctx, "new-dashboard", "feature_test.user|2"); !ok || string(v) != "false" {
		t.Errorf("stored %s, %v", v, ok)
	}
}

func TestTypedResolversSkipOtherScopes(t *testing.T) {
	m, store := newManager(nil) // a guest
	m.Define("beta", feature.Func(func(_ context.Context, u *user) bool { return true }))

	if m.Active(ctx, "beta") || m.For(team{"red"}).Active(ctx, "beta") {
		t.Error("a guest or a team got a user feature")
	}
	if !m.For(wrapped{&user{ID: 9}}).Active(ctx, "beta") {
		t.Error("a wrapped user did not match its model")
	}
	if names, _ := store.Stored(ctx); !slices.Equal(names, []string{"beta"}) {
		t.Errorf("stored %v", names)
	}
	if _, ok, _ := store.Get(ctx, "beta", feature.NullScope); ok {
		t.Error("the skipped guest was stored")
	}
}

func TestValuesAndVariants(t *testing.T) {
	m, _ := newManager(&user{ID: 1})
	feature.SetDefault(m)
	t.Cleanup(func() { feature.SetDefault(nil) })
	m.Define("purchase-button", feature.Unscoped(func(context.Context) string { return "blue" }))
	m.Define("limits", feature.Static(map[string]any{"uploads": 10}))
	m.Define("off", feature.Static(false))

	if v, err := m.Value(ctx, "purchase-button"); err != nil || v != "blue" {
		t.Errorf("Value = %v, %v", v, err)
	}
	if s, err := feature.ValueAs[string](ctx, "purchase-button"); err != nil || s != "blue" {
		t.Errorf("ValueAs = %q, %v", s, err)
	}
	type limits struct{ Uploads int }
	if l, err := feature.ValueAs[limits](ctx, "limits"); err != nil || l.Uploads != 10 {
		t.Errorf("ValueAs[limits] = %+v, %v", l, err)
	}
	if s, err := feature.ValueAs[string](ctx, "off"); err != nil || s != "" {
		t.Errorf("an inactive feature as a string = %q, %v", s, err)
	}
	if b, err := feature.ValueAs[bool](ctx, "off", &user{ID: 2}); err != nil || b {
		t.Errorf("ValueAs[bool] = %v, %v", b, err)
	}
	vals, err := m.Values(ctx, "purchase-button", "off", "unknown")
	if err != nil || vals["purchase-button"] != "blue" || vals["off"] != false || vals["unknown"] != false {
		t.Errorf("Values = %v, %v", vals, err)
	}
	if !m.AllActive(ctx, "purchase-button", "limits") || m.AllActive(ctx, "limits", "off") ||
		!m.SomeActive(ctx, "off", "limits") || m.SomeActive(ctx, "off", "unknown") {
		t.Error("AllActive or SomeActive")
	}
}

func TestChanges(t *testing.T) {
	u1, u2 := &user{ID: 1}, &user{ID: 2}
	m, _ := newManager(u1)
	m.Define("beta", feature.Static(false))

	if err := m.Activate(ctx, "beta"); err != nil || !m.Active(ctx, "beta") || m.For(u2).Active(ctx, "beta") {
		t.Fatalf("Activate: %v", err)
	}
	if err := m.For(u2).Activate(ctx, "beta", "v2"); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.For(u2).Value(ctx, "beta"); v != "v2" {
		t.Errorf("Activate with a value: %v", v)
	}
	if err := m.Deactivate(ctx, "beta"); err != nil || m.Active(ctx, "beta") {
		t.Errorf("Deactivate: %v", err)
	}

	// For everyone with a stored value; a new scope still resolves.
	if err := m.ActivateForEveryone(ctx, "beta"); err != nil {
		t.Fatal(err)
	}
	if !m.Active(ctx, "beta") || !m.For(u2).Active(ctx, "beta") || m.For(&user{ID: 3}).Active(ctx, "beta") {
		t.Error("ActivateForEveryone")
	}
	if err := m.DeactivateForEveryone(ctx, "beta"); err != nil || m.Active(ctx, "beta") || m.For(u2).Active(ctx, "beta") {
		t.Errorf("DeactivateForEveryone: %v", err)
	}

	// Forget and Purge: the definition decides again.
	m.Define("beta", feature.Static(true))
	if err := m.Forget(ctx, "beta"); err != nil || !m.Active(ctx, "beta") || m.For(u2).Active(ctx, "beta") {
		t.Errorf("Forget: %v", err)
	}
	if err := m.Purge(ctx); err != nil || !m.For(u2).Active(ctx, "beta") {
		t.Errorf("Purge: %v", err)
	}
	if got := m.Defined(); !slices.Equal(got, []string{"beta"}) {
		t.Errorf("Defined = %v", got)
	}
}

func TestEventsAndErrors(t *testing.T) {
	m, _ := newManager(&user{ID: 1})
	d := events.New()
	var got []string
	events.Listen(d, func(_ context.Context, e feature.Resolved) error { got = append(got, "resolved:"+e.Name); return nil })
	events.Listen(d, func(_ context.Context, e feature.UnknownResolved) error {
		got = append(got, "unknown:"+e.Name)
		return nil
	})
	events.Listen(d, func(_ context.Context, e feature.Updated) error { got = append(got, "updated:"+e.Name); return nil })
	m.SetEvents(d)
	var reported []error
	m.ReportErrorsUsing(func(_ context.Context, err error) { reported = append(reported, err) })

	m.Define("a", feature.Static(true))
	m.Define("broken", feature.FuncErr(func(context.Context, *user) (bool, error) { return false, errors.New("down") }))
	m.Active(ctx, "a")
	m.Active(ctx, "a") // stored: no second Resolved
	m.Active(ctx, "typo")
	_ = m.Activate(ctx, "a")
	if want := []string{"resolved:a", "unknown:typo", "updated:a"}; !slices.Equal(got, want) {
		t.Errorf("events %v, want %v", got, want)
	}

	if m.Active(ctx, "broken") || len(reported) != 1 {
		t.Errorf("a failing resolver: reported %v", reported)
	}
	if _, err := m.Value(ctx, "broken"); err == nil {
		t.Error("Value hid the resolver's error")
	}
	if _, err := m.For(3.5).Value(ctx, "a"); !errors.Is(err, feature.ErrScope) {
		t.Errorf("an unidentifiable scope: %v", err)
	}
}

func TestLottery(t *testing.T) {
	m, _ := newManager(nil)
	m.Define("all", feature.Lottery(1, 1)).Define("none", feature.Lottery(0, 10))
	on := 0
	for i := range 50 {
		if !m.For(i).Active(ctx, "all") || m.For(i).Active(ctx, "none") {
			t.Fatal("certain odds were not")
		}
		if m.For(i).Active(ctx, "all") {
			on++
		}
	}
	if on != 50 {
		t.Errorf("on %d", on)
	}
}

func TestFake(t *testing.T) {
	m, store := newManager(&user{ID: 1})
	m.Define("beta", feature.Static(false))
	t.Run("faked", func(t *testing.T) {
		feature.Fake(t, map[string]any{"beta": true, "color": "green"})
		if !m.Active(ctx, "beta") || !m.For(nil).Active(ctx, "beta") {
			t.Error("the fake was not used")
		}
		if v, _ := m.Value(ctx, "color"); v != "green" {
			t.Errorf("color %v", v)
		}
	})
	if m.Active(ctx, "beta") {
		t.Error("the fake outlived its test")
	}
	if names, _ := store.Stored(ctx); !slices.Equal(names, []string{"beta"}) {
		t.Errorf("stored %v (the fake must store nothing)", names)
	}
}

// countingStore counts the reads of a store.
type countingStore struct {
	feature.Store
	gets int
}

func (s *countingStore) Get(ctx context.Context, name, scope string) (json.RawMessage, bool, error) {
	s.gets++
	return s.Store.Get(ctx, name, scope)
}

func serve(t *testing.T, register func(r *routing.Router)) *routing.Router {
	t.Helper()
	r := routing.New()
	register(r)
	if err := r.Compile(); err != nil {
		t.Fatal(err)
	}
	return r
}

func get(r stdhttp.Handler, target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(stdhttp.MethodGet, target, nil))
	return w
}

func TestARequestReadsEachValueOnce(t *testing.T) {
	store := &countingStore{Store: feature.NewMemory()}
	m := feature.New(store).Define("beta", feature.Static(true))
	r := serve(t, func(r *routing.Router) {
		r.Get("/", func(c *http.Ctx) error {
			for range 3 {
				m.Active(c, "beta")
			}
			_ = m.Deactivate(c, "beta") // seen by the same request
			if m.Active(c, "beta") {
				t.Error("the request did not see its own change")
			}
			return c.String(200, "ok")
		})
	})
	if w := get(r, "/"); w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	if store.gets != 1 {
		t.Errorf("the store was read %d times", store.gets)
	}
	get(r, "/")
	if store.gets != 2 {
		t.Errorf("a second request did not read the store: %d", store.gets)
	}
}

func TestMiddlewareAndProp(t *testing.T) {
	m, _ := newManager(&user{ID: 1})
	m.Define("on", feature.Static(true)).Define("off", feature.Static(false)).Define("color", feature.Static("blue"))
	r := serve(t, func(r *routing.Router) {
		r.AliasMiddleware(feature.MiddlewareName, feature.Factory(m))
		r.Get("/on", func(c *http.Ctx) error { return c.String(200, "ok") }).Middleware(feature.Using("on"))
		r.Get("/off", func(c *http.Ctx) error { return c.String(200, "ok") }).Middleware(feature.Using("on", "off"))
		r.Get("/props", func(c *http.Ctx) error { return c.JSON(200, m.Prop("on", "color")(c)) })
	})
	if w := get(r, "/on"); w.Code != 200 {
		t.Errorf("/on: %d", w.Code)
	}
	if w := get(r, "/off"); w.Code != 400 {
		t.Errorf("/off: %d", w.Code)
	}
	if w := get(r, "/props"); w.Body.String() != `{"color":"blue","on":true}` {
		t.Errorf("props %s", w.Body.String())
	}
	m.RespondWhenInactive(func(c *http.Ctx, names []string) error { return c.String(404, "gone") })
	if w := get(r, "/off"); w.Code != 404 {
		t.Errorf("/off with RespondWhenInactive: %d", w.Code)
	}
	if feature.Using("a", "b") != "features:a,b" {
		t.Error("Using")
	}
}

func TestDatabaseStore(t *testing.T) {
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	dbm := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	t.Cleanup(func() { _ = dbm.Close() })
	conn, err := dbm.Connection()
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.For(conn).Create(ctx, "features", feature.Columns); err != nil {
		t.Fatal(err)
	}
	store := feature.NewDatabase(dbm, feature.DatabaseOptions{})

	if _, ok, err := store.Get(ctx, "a", "s1"); ok || err != nil {
		t.Fatalf("empty table: %v, %v", ok, err)
	}
	if v, err := store.Add(ctx, "a", "s1", []byte(`"x"`)); err != nil || string(v) != `"x"` {
		t.Fatalf("Add: %s, %v", v, err)
	}
	if v, err := store.Add(ctx, "a", "s1", []byte(`"y"`)); err != nil || string(v) != `"x"` {
		t.Errorf("a second Add replaced the value: %s, %v", v, err)
	}
	must(t, store.Set(ctx, "a", "s1", []byte(`true`)))
	must(t, store.Set(ctx, "a", "s2", []byte(`false`)))
	must(t, store.Set(ctx, "b", "s1", []byte(`1`)))
	if v, _, _ := store.Get(ctx, "a", "s1"); string(v) != "true" {
		t.Errorf("Set: %s", v)
	}
	must(t, store.SetForAllScopes(ctx, "a", []byte(`"all"`)))
	if v, _, _ := store.Get(ctx, "a", "s2"); string(v) != `"all"` {
		t.Errorf("SetForAllScopes: %s", v)
	}
	if v, _, _ := store.Get(ctx, "b", "s1"); string(v) != "1" {
		t.Errorf("SetForAllScopes changed another feature: %s", v)
	}
	must(t, store.Delete(ctx, "a", "s2"))
	if _, ok, _ := store.Get(ctx, "a", "s2"); ok {
		t.Error("Delete")
	}
	if names, err := store.Stored(ctx); err != nil || !slices.Equal(names, []string{"a", "b"}) {
		t.Errorf("Stored = %v, %v", names, err)
	}
	must(t, store.Purge(ctx, "a"))
	if names, _ := store.Stored(ctx); !slices.Equal(names, []string{"b"}) {
		t.Errorf("Purge(a) left %v", names)
	}
	must(t, store.Purge(ctx))
	if names, _ := store.Stored(ctx); len(names) != 0 {
		t.Errorf("Purge() left %v", names)
	}

	// Through a manager.
	m := feature.New(store).Define("beta", feature.Func(func(_ context.Context, u *user) bool { return u.Admin }))
	if !m.For(&user{ID: 1, Admin: true}).Active(ctx, "beta") {
		t.Error("the database store's manager")
	}
	if v, ok, _ := store.Get(ctx, "beta", "feature_test.user|1"); !ok || string(v) != "true" {
		t.Errorf("stored %s", v)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
