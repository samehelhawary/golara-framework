package strata

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// testMember is a model whose table has column defaults. Its Ptr returns
// the kind of NULL-tolerant time destination generated code uses.
type testMember struct {
	IDModel
	Name   string
	Role   string
	Level  int64
	Active bool
	Seen   *time.Time
}

// testNullTime is a scan destination defined over time.Time.
type testNullTime time.Time

func (n *testNullTime) Scan(v any) error {
	switch x := v.(type) {
	case nil:
		*n = testNullTime{}
	case time.Time:
		*n = testNullTime(x)
	}
	return nil
}

func init() {
	Register(&Meta[*testMember]{
		Name: "Member", Table: "members", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		Columns: []string{"id", "name", "role", "level", "active", "seen", "created_at", "updated_at"},
		Ptr: func(m *testMember, i int) any {
			return []any{&m.ID, &m.Name, &m.Role, &m.Level, &m.Active, &m.Seen, (*testNullTime)(&m.CreatedAt), (*testNullTime)(&m.UpdatedAt)}[i]
		},
		Value: func(m *testMember, i int) any {
			return []any{m.ID, m.Name, m.Role, m.Level, m.Active, m.Seen, m.CreatedAt, m.UpdatedAt}[i]
		},
		Model: func(m *testMember) *Model { return &m.Model },
	})
}

func setupMembers(t *testing.T) context.Context {
	t.Helper()
	conn := setup(t)
	ctx := context.Background()
	must(t, conn.Statement(ctx, `create table members (
		id integer primary key autoincrement,
		name text not null,
		role text not null default 'member',
		level integer not null default 3,
		active boolean not null default 1,
		seen datetime,
		created_at datetime,
		updated_at datetime
	)`))
	return ctx
}

// An insert writes every column, so a zero field replaces the column
// default, unless the column is named with UseDatabaseDefaults.
func TestUseDatabaseDefaults(t *testing.T) {
	ctx := setupMembers(t)
	meta, _ := MetaOf[*testMember]()
	t.Cleanup(func() { meta.dbDefaults.Store(nil) })

	plain := &testMember{Name: "a"}
	must(t, Create(ctx, plain))
	if plain.Role != "" || plain.Level != 0 {
		t.Fatalf("without the option the zero values are kept, got %q %d", plain.Role, plain.Level)
	}
	if f, _, err := Find[*testMember](ctx, plain.ID); err != nil || f.Role != "" || f.Level != 0 || f.Active {
		t.Fatalf("without the option the zero values are stored, got %+v %v", f, err)
	}

	if err := UseDatabaseDefaults[*testMember]("nope"); err == nil || !strings.Contains(err.Error(), `no column "nope"`) {
		t.Fatalf("unknown column: %v", err)
	}
	must(t, UseDatabaseDefaults[*testMember]("role"))
	must(t, UseDatabaseDefaults[*testMember]("level", "active")) // adds to the first call

	var seen string
	On(Created, func(_ context.Context, m *testMember) error { seen = m.Role; return nil })
	t.Cleanup(func() { FlushEventListeners[*testMember]() })

	m := &testMember{Name: "b"}
	must(t, Create(ctx, m))
	if m.Role != "member" || m.Level != 3 || !m.Active {
		t.Fatalf("the model holds the stored defaults after the insert, got %q %d %v", m.Role, m.Level, m.Active)
	}
	if seen != "member" {
		t.Fatalf("the created event sees the default, got %q", seen)
	}
	if IsDirty(m) {
		t.Fatalf("the model is clean after the insert, dirty: %v", Dirty(m))
	}
	f, _, err := Find[*testMember](ctx, m.ID)
	must(t, err)
	if f.Role != "member" || f.Level != 3 || !f.Active {
		t.Fatalf("stored: %+v", f)
	}

	// A set value is written, and a zero value can still be written by
	// an update.
	set := &testMember{Name: "c", Role: "admin", Level: 9}
	must(t, Create(ctx, set))
	if set.Role != "admin" || set.Level != 9 || !set.Active {
		t.Fatalf("set values: %+v", set)
	}
	set.Level = 0
	must(t, Save(ctx, set))
	if f, _, _ := Find[*testMember](ctx, set.ID); f.Level != 0 || f.Role != "admin" {
		t.Fatalf("after the update: %+v", f)
	}

	// SaveOrIgnore follows the same rule.
	ig := &testMember{Name: "d"}
	if ok, err := SaveOrIgnore(ctx, ig); err != nil || !ok || ig.Role != "member" {
		t.Fatalf("SaveOrIgnore: %v %v %q", ok, err, ig.Role)
	}
}

// Timestamps are set in the configured zone, and loaded times are
// converted to it without changing their instant.
func TestSetLocation(t *testing.T) {
	ctx := setupMembers(t)
	loc := time.FixedZone("app", 5*3600)
	prev := SetLocation(loc)
	t.Cleanup(func() { SetLocation(prev) })
	if Location() != loc {
		t.Fatal("Location")
	}

	if got := FreshTimestamp(ctx); got.Location() != loc || time.Since(got) > time.Minute {
		t.Fatalf("FreshTimestamp: %v", got)
	}
	m := &testMember{Name: "a"}
	must(t, Create(ctx, m))
	if m.CreatedAt.Location() != loc || m.UpdatedAt.Location() != loc {
		t.Fatalf("stamped in %v, want %v", m.CreatedAt.Location(), loc)
	}

	// A row written in another zone: the instant is kept, the zone is
	// the configured one, for a time.Time behind a generated destination,
	// a *time.Time and a plain time.Time.
	at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.FixedZone("other", -3*3600))
	conn, err := meta0(t).conn(ctx)
	must(t, err)
	must(t, conn.Statement(ctx, "insert into members (name, seen, created_at) values (?, ?, ?)", "raw", at, at))
	must(t, conn.Statement(ctx, "insert into users (name, email, born, created_at, updated_at) values (?, ?, ?, ?, ?)", "raw", "raw@x", at, at, at))

	f, err := Query[*testMember](ctx).Where("name", "raw").FirstOrFail(ctx)
	must(t, err)
	if !f.CreatedAt.Equal(at) || f.CreatedAt.Location() != loc {
		t.Fatalf("created_at: %v", f.CreatedAt)
	}
	if f.Seen == nil || !f.Seen.Equal(at) || f.Seen.Location() != loc {
		t.Fatalf("seen: %v", f.Seen)
	}
	if !f.UpdatedAt.IsZero() {
		t.Fatalf("a NULL time stays zero, got %v", f.UpdatedAt)
	}
	if IsDirty(f) {
		t.Fatalf("a loaded model is clean, dirty: %v", Dirty(f))
	}
	u, err := Query[*testUser](ctx).Where("name", "raw").FirstOrFail(ctx)
	must(t, err)
	if !u.CreatedAt.Equal(at) || u.CreatedAt.Location() != loc || u.Born == nil || u.Born.Location() != loc {
		t.Fatalf("user times: %v %v", u.CreatedAt, u.Born)
	}

	// The default JSON stays in UTC.
	b, err := MarshalJSON(f)
	must(t, err)
	if !strings.Contains(string(b), `"created_at":"2026-03-01T13:00:00.000000Z"`) {
		t.Fatalf("json: %s", b)
	}

	// Without a location the driver's zone is kept.
	SetLocation(nil)
	g, err := Query[*testMember](ctx).Where("name", "raw").FirstOrFail(ctx)
	must(t, err)
	if g.CreatedAt.Location() == loc || !g.CreatedAt.Equal(at) {
		t.Fatalf("without a location: %v", g.CreatedAt)
	}
}

func meta0(t *testing.T) *Meta[*testMember] {
	t.Helper()
	meta, err := MetaOf[*testMember]()
	must(t, err)
	return meta
}

// An encrypted column is serialized as its decrypted value, as in the
// source framework: hiding it is up to the model.
func TestEncryptedSerializesDecrypted(t *testing.T) {
	b, err := json.Marshal(struct {
		Secret Encrypted[string] `json:"secret"`
	}{NewEncrypted("s3cret")})
	must(t, err)
	if string(b) != `{"secret":"s3cret"}` {
		t.Fatalf("got %s", b)
	}
}

type looseObserver struct{ calls int }

// Created has no error result: it is not an event method.
func (o *looseObserver) Created(context.Context, *testMember) { o.calls++ }

func (o *looseObserver) Saved(context.Context, *testMember) error { o.calls++; return nil }

// Observe skips a method with an event's name and another signature, as
// documented: one observer may serve several model types.
func TestObserveSkipsOtherSignatures(t *testing.T) {
	ctx := setupMembers(t)
	t.Cleanup(func() { FlushEventListeners[*testMember]() })
	loose := &looseObserver{}
	must(t, Observe[*testMember](loose))
	must(t, Create(ctx, &testMember{Name: "a"}))
	if loose.calls != 1 {
		t.Fatalf("calls = %d, want 1 (Saved only)", loose.calls)
	}
}

// SameModel compares models held as interfaces by type and key.
func TestSameModel(t *testing.T) {
	ctx := setupMembers(t)
	a := &testMember{Name: "a"}
	b := &testMember{Name: "b"}
	must(t, Create(ctx, a))
	must(t, Create(ctx, b))
	again, _, err := Find[*testMember](ctx, a.ID)
	must(t, err)
	u := &testUser{Name: "u", Email: "u@x"}
	must(t, Create(ctx, u))

	if a == again || !SameModel(a, again) || !SameModel(a, a) {
		t.Fatal("two copies of one row are the same model")
	}
	for name, pair := range map[string][2]any{
		"other row":    {a, b},
		"other type":   {a, u},
		"no key":       {&testMember{}, &testMember{}},
		"nil":          {nil, a},
		"nil model":    {(*testMember)(nil), (*testMember)(nil)},
		"not a model":  {&struct{ ID int }{1}, &struct{ ID int }{1}},
		"not pointers": {1, 1},
	} {
		if SameModel(pair[0], pair[1]) {
			t.Errorf("%s: SameModel is true", name)
		}
	}
}

// A model's times are written in the SetLocation zone on insert and on
// update, as query bindings are, so that SQLite, which stores times as
// text, holds every time of a model in one zone and compares them by
// instant.
func TestTimesWrittenInLocation(t *testing.T) {
	ctx := setupMembers(t)
	loc := time.FixedZone("app", 5*3600)
	prev := SetLocation(loc)
	t.Cleanup(func() { SetLocation(prev) })

	other := time.FixedZone("other", -3*3600)
	seen := time.Date(2026, 3, 1, 10, 0, 0, 0, other)
	m := &testMember{Name: "a", Seen: &seen}
	must(t, Create(ctx, m))
	conn, err := meta0(t).conn(ctx)
	must(t, err)
	raw := func() (string, string) {
		r, _, err := conn.SelectOne(ctx, "select cast(seen as text) as seen, cast(created_at as text) as created from members where id = ?", m.ID)
		must(t, err)
		s, _ := r.Get("seen")
		c, _ := r.Get("created")
		return s.(string), c.(string)
	}
	s, c := raw()
	if !strings.Contains(s, "18:00:00") || !strings.Contains(s, "+05:00") {
		t.Errorf("seen stored as %q, want 2026-03-01 18:00:00 +05:00", s)
	}
	if !strings.Contains(c, "+05:00") {
		t.Errorf("created_at stored as %q, want the +05:00 zone", c)
	}

	later := time.Date(2026, 3, 2, 1, 30, 0, 0, other)
	m.Seen = &later
	must(t, Save(ctx, m))
	if s, _ := raw(); !strings.Contains(s, "2026-03-02 09:30:00") || !strings.Contains(s, "+05:00") {
		t.Errorf("seen updated as %q, want 2026-03-02 09:30:00 +05:00", s)
	}
	if m.Seen.Location() != other {
		t.Error("the model's own value was changed")
	}
}
