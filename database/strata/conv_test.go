package strata

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"
	"time"
)

type valuer struct {
	v   any
	err error
}

func (v valuer) Value() (driver.Value, error) { return v.v, v.err }

type stringer struct{}

func (stringer) String() string { return "str" }

func TestAssign(t *testing.T) {
	tm := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var (
		s   string
		bs  []byte
		i64 int64
		i   int
		i32 int32
		i16 int16
		i8  int8
		u64 uint64
		u   uint
		u32 uint32
		f64 float64
		f32 float32
		b   bool
		ti  time.Time
		a   any
		ns  sql.NullString
		ps  *string
		pi  *int64
		pin *int
		pf  *float64
		pb  *bool
		pt  *time.Time
	)
	ok := []struct {
		dest, v any
		check   func() bool
	}{
		{&s, "x", func() bool { return s == "x" }},
		{&s, []byte("y"), func() bool { return s == "y" }},
		{&s, int64(7), func() bool { return s == "7" }},
		{&s, 8, func() bool { return s == "8" }},
		{&s, 1.5, func() bool { return s == "1.5" }},
		{&s, true, func() bool { return s == "1" }},
		{&s, false, func() bool { return s == "0" }},
		{&s, tm, func() bool { return s == "2026-01-02T03:04:05Z" }},
		{&s, stringer{}, func() bool { return s == "str" }},
		{&s, nil, func() bool { return s == "" }},
		{&s, valuer{v: "from valuer"}, func() bool { return s == "from valuer" }},
		{&bs, []byte("b"), func() bool { return string(bs) == "b" }},
		{&bs, "c", func() bool { return string(bs) == "c" }},
		{&bs, int64(5), func() bool { return string(bs) == "5" }},
		{&bs, nil, func() bool { return bs == nil }},
		{&i64, int64(1), func() bool { return i64 == 1 }},
		{&i64, "12", func() bool { return i64 == 12 }},
		{&i64, []byte("13"), func() bool { return i64 == 13 }},
		{&i64, 2.9, func() bool { return i64 == 2 }},
		{&i64, float32(3), func() bool { return i64 == 3 }},
		{&i64, true, func() bool { return i64 == 1 }},
		{&i64, false, func() bool { return i64 == 0 }},
		{&i64, int32(4), func() bool { return i64 == 4 }},
		{&i64, int16(4), func() bool { return i64 == 4 }},
		{&i64, int8(4), func() bool { return i64 == 4 }},
		{&i64, uint64(4), func() bool { return i64 == 4 }},
		{&i64, uint(4), func() bool { return i64 == 4 }},
		{&i64, uint32(4), func() bool { return i64 == 4 }},
		{&i64, uint16(4), func() bool { return i64 == 4 }},
		{&i64, uint8(4), func() bool { return i64 == 4 }},
		{&i, int64(5), func() bool { return i == 5 }},
		{&i32, int64(6), func() bool { return i32 == 6 }},
		{&i16, int64(7), func() bool { return i16 == 7 }},
		{&i8, int64(8), func() bool { return i8 == 8 }},
		{&u64, int64(9), func() bool { return u64 == 9 }},
		{&u, int64(10), func() bool { return u == 10 }},
		{&u32, int64(11), func() bool { return u32 == 11 }},
		{&f64, 1.25, func() bool { return f64 == 1.25 }},
		{&f64, float32(0.5), func() bool { return f64 == 0.5 }},
		{&f64, "2.5", func() bool { return f64 == 2.5 }},
		{&f64, []byte("3.5"), func() bool { return f64 == 3.5 }},
		{&f64, int64(4), func() bool { return f64 == 4 }},
		{&f64, nil, func() bool { return f64 == 0 }},
		{&f32, 1.5, func() bool { return f32 == 1.5 }},
		{&b, true, func() bool { return b }},
		{&b, "false", func() bool { return !b }},
		{&b, []byte("true"), func() bool { return b }},
		{&b, int64(0), func() bool { return !b }},
		{&b, nil, func() bool { return !b }},
		{&ti, tm, func() bool { return ti.Equal(tm) }},
		{&ti, "2026-01-02 03:04:05", func() bool { return ti.Equal(tm) }},
		{&ti, []byte("2026-01-02"), func() bool { return ti.Equal(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)) }},
		{&ti, nil, func() bool { return ti.IsZero() }},
		{&a, 42, func() bool { return a == 42 }},
		{&ns, "n", func() bool { return ns.Valid && ns.String == "n" }},
		{&ps, "p", func() bool { return ps != nil && *ps == "p" }},
		{&ps, nil, func() bool { return ps == nil }},
		{&pi, int64(3), func() bool { return pi != nil && *pi == 3 }},
		{&pin, int64(4), func() bool { return pin != nil && *pin == 4 }},
		{&pf, 1.5, func() bool { return pf != nil && *pf == 1.5 }},
		{&pb, true, func() bool { return pb != nil && *pb }},
		{&pt, tm, func() bool { return pt != nil && pt.Equal(tm) }},
	}
	for i, c := range ok {
		if err := assign(c.dest, c.v); err != nil || !c.check() {
			t.Errorf("case %d: assign(%T, %#v) = %v", i, c.dest, c.v, err)
		}
	}
	bad := []struct{ dest, v any }{
		{&s, struct{}{}},
		{&bs, struct{}{}},
		{&i64, "x"},
		{&i64, struct{}{}},
		{&f64, "x"},
		{&b, "maybe"},
		{&ti, "not a time"},
		{&ti, 5},
		{&pi, "x"},
		{&struct{}{}, 1},
		{&s, valuer{err: errors.New("valuer")}},
	}
	for i, c := range bad {
		if err := assign(c.dest, c.v); err == nil {
			t.Errorf("bad case %d: assign(%T, %#v) succeeded", i, c.dest, c.v)
		}
	}
}

func TestEquivalent(t *testing.T) {
	tm := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s1, s2 := "a", "a"
	i1, i2 := int64(1), int64(1)
	n1, n2 := 1, 1
	f1, f2 := 1.5, 1.5
	b1, b2 := true, true
	same := [][2]any{
		{nil, nil}, {"a", "a"}, {int64(1), int64(1)}, {[]byte("x"), []byte("x")},
		{tm, tm.In(time.FixedZone("x", 3600))}, {&tm, &tm}, {(*time.Time)(nil), (*time.Time)(nil)},
		{&s1, &s2}, {(*string)(nil), (*string)(nil)}, {&i1, &i2}, {&n1, &n2}, {&f1, &f2}, {&b1, &b2},
		{valuer{v: "v"}, "v"}, {"v", valuer{v: "v"}}, {true, true}, {1.5, 1.5},
	}
	for i, c := range same {
		if !equivalent(c[0], c[1]) {
			t.Errorf("same %d: %#v vs %#v", i, c[0], c[1])
		}
	}
	other := "b"
	diff := [][2]any{
		{nil, "a"}, {"a", "b"}, {int64(1), 1}, {[]byte("x"), []byte("y")}, {[]byte("x"), "x"},
		{tm, tm.Add(time.Second)}, {tm, "x"}, {&tm, (*time.Time)(nil)}, {&s1, &other}, {&s1, (*string)(nil)},
		{[]int{1}, []int{1}}, {map[string]int{}, map[string]int{}},
		{valuer{err: errors.New("x")}, "x"}, {"x", valuer{err: errors.New("x")}},
	}
	for i, c := range diff {
		if equivalent(c[0], c[1]) {
			t.Errorf("diff %d: %#v vs %#v", i, c[0], c[1])
		}
	}
}

func TestKeyHelpers(t *testing.T) {
	for _, v := range []any{nil, int64(0), 0, int32(0), uint64(0), uint(0), "", []byte{}} {
		if !isZeroKey(v) {
			t.Errorf("isZeroKey(%#v) = false", v)
		}
	}
	for _, v := range []any{int64(1), 1, "a", []byte("a"), 1.5} {
		if isZeroKey(v) {
			t.Errorf("isZeroKey(%#v) = true", v)
		}
	}
	tm := time.Now()
	var nilTime *time.Time
	for _, v := range []any{nil, time.Time{}, nilTime, &time.Time{}} {
		if !isUnset(v) {
			t.Errorf("isUnset(%#v) = false", v)
		}
	}
	for _, v := range []any{tm, &tm, "x"} {
		if isUnset(v) {
			t.Errorf("isUnset(%#v) = true", v)
		}
	}
	if normalizeKey(int32(3)) != int64(3) || normalizeKey([]byte("k")) != "k" || normalizeKey("s") != "s" {
		t.Error("normalizeKey")
	}
	if ids, ok := keyList([]string{"a"}); !ok || len(ids) != 1 {
		t.Error("keyList strings")
	}
	if ids, ok := keyList([]int{1, 2}); !ok || len(ids) != 2 {
		t.Error("keyList ints")
	}
	if _, ok := keyList(5); ok {
		t.Error("keyList scalar")
	}
}

func TestFillQueryOnAndSyncOriginal(t *testing.T) {
	conn := setup(t)
	ctx := context.Background()
	var u testUser
	// A qualified key is not mass assignable (the source's isFillable
	// refuses keys with a dot); ForceFill accepts it.
	must(t, Fill(&u, map[string]any{"name": "a", "email": "a@x", "users.votes": int64(3)}))
	if u.Name != "a" || u.Votes != 0 {
		t.Errorf("Fill = %+v", u)
	}
	must(t, ForceFill(&u, map[string]any{"users.votes": int64(3)}))
	if u.Votes != 3 {
		t.Errorf("ForceFill = %+v", u)
	}
	if err := Fill(&u, map[string]any{"nope": 1}); err == nil {
		t.Error("Fill unknown column")
	}
	if err := Fill(&u, map[string]any{"votes": "many"}); err == nil {
		t.Error("Fill bad value")
	}
	if err := Fill(&unregistered{}, nil); err == nil {
		t.Error("Fill unregistered")
	}
	must(t, Save(ctx, &u))
	got, err := QueryOn[*testUser](conn).Get(ctx)
	if err != nil || len(got) != 1 {
		t.Fatalf("QueryOn = %v %v", got, err)
	}
	if _, err := QueryOn[*unregistered](conn).Get(ctx); err == nil {
		t.Error("QueryOn unregistered")
	}
	u.Name = "b"
	SyncOriginal(&u)
	if IsDirty(&u) {
		t.Error("dirty after SyncOriginal")
	}
	SyncOriginal(&unregistered{})
	if GetOriginal(&unregistered{}) != nil || GetChanges(&unregistered{}) != nil {
		t.Error("unregistered original/changes")
	}
	var fresh testUser
	if GetOriginal(&fresh) != nil {
		t.Error("original of a new model")
	}
	if WasRecentlyCreated(&unregistered{}) || IsDirty(&unregistered{}, "x") {
		t.Error("unregistered state")
	}
	if IsDirty(&u, "nope") {
		t.Error("IsDirty unknown column")
	}
}

func TestNamedConnection(t *testing.T) {
	setup(t)
	ctx := context.Background()
	type onOther struct{ Model }
	Register(&Meta[*onOther]{
		Name: "OnOther", Table: "others", PrimaryKey: "id", Connection: "missing",
		Ptr:   func(*onOther, int) any { return nil },
		Value: func(*onOther, int) any { return nil },
		State: func(m *onOther) *State { return m.StrataState() },
	})
	if _, err := Query[*onOther](ctx).Get(ctx); err == nil {
		t.Error("query on a missing named connection")
	}
	if Key(&onOther{}) != nil {
		t.Error("Key without a primary key column")
	}
	var o onOther
	o.StrataState().Exists = true
	if err := Delete(ctx, &o); err == nil {
		t.Error("Delete on a missing named connection")
	}
}
