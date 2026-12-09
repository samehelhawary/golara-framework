package omap_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/support/omap"
)

func TestZeroValueUsable(t *testing.T) {
	var m omap.Map[string, int]
	if m.Len() != 0 || m.Has("a") {
		t.Fatal("zero map not empty")
	}
	if _, ok := m.Get("a"); ok {
		t.Fatal("zero map Get found a key")
	}
	if m.Delete("a") {
		t.Fatal("zero map Delete reported success")
	}
	m.Set("a", 1)
	if v, ok := m.Get("a"); !ok || v != 1 {
		t.Fatalf("Get = %v, %v", v, ok)
	}
}

func TestNilMapReads(t *testing.T) {
	var m *omap.Map[string, int]
	if m.Len() != 0 || m.Has("x") || m.Delete("x") {
		t.Fatal("nil map not empty")
	}
	if _, ok := m.Get("x"); ok {
		t.Fatal("nil Get")
	}
	if _, _, ok := m.First(); ok {
		t.Fatal("nil First")
	}
	if _, _, ok := m.Last(); ok {
		t.Fatal("nil Last")
	}
	for range m.All() {
		t.Fatal("nil All yielded")
	}
	b, err := m.MarshalJSON()
	if err != nil || string(b) != "null" {
		t.Fatalf("nil MarshalJSON = %s, %v", b, err)
	}
}

func TestSetKeepsPosition(t *testing.T) {
	m := omap.Of(omap.P("b", 1), omap.P("a", 2), omap.P("c", 3))
	m.Set("b", 10)
	if got := m.Keys(); !slices.Equal(got, []string{"b", "a", "c"}) {
		t.Fatalf("Keys = %v", got)
	}
	if got := m.Values(); !slices.Equal(got, []int{10, 2, 3}) {
		t.Fatalf("Values = %v", got)
	}
	if m.GetOr("zz", 7) != 7 || m.GetOr("a", 7) != 2 {
		t.Fatal("GetOr")
	}
}

func TestDeleteAndReinsert(t *testing.T) {
	m := omap.Of(omap.P("a", 1), omap.P("b", 2), omap.P("c", 3))
	if !m.Delete("b") || m.Delete("b") {
		t.Fatal("Delete result")
	}
	m.Set("b", 4)
	if got := m.Keys(); !slices.Equal(got, []string{"a", "c", "b"}) {
		t.Fatalf("Keys = %v", got)
	}
	k, v, ok := m.First()
	if !ok || k != "a" || v != 1 {
		t.Fatalf("First = %v %v %v", k, v, ok)
	}
	m.Delete("b")
	k, v, ok = m.Last()
	if !ok || k != "c" || v != 3 {
		t.Fatalf("Last = %v %v %v", k, v, ok)
	}
}

func TestCompaction(t *testing.T) {
	m := omap.New[int, int](0)
	for i := range 1000 {
		m.Set(i, i)
	}
	for i := 0; i < 1000; i += 2 {
		m.Delete(i)
	}
	if m.Len() != 500 {
		t.Fatalf("Len = %d", m.Len())
	}
	want := 1
	for k, v := range m.All() {
		if k != want || v != want {
			t.Fatalf("got %d=%d, want %d", k, v, want)
		}
		want += 2
	}
	for i := 1; i < 1000; i += 2 {
		if v, ok := m.Get(i); !ok || v != i {
			t.Fatalf("Get(%d) = %d %v after compaction", i, v, ok)
		}
	}
}

func TestIterationStopsEarly(t *testing.T) {
	m := omap.Of(omap.P(1, "a"), omap.P(2, "b"), omap.P(3, "c"))
	n := 0
	for range m.All() {
		n++
		if n == 2 {
			break
		}
	}
	if n != 2 {
		t.Fatalf("n = %d", n)
	}
}

func TestCloneClearToMap(t *testing.T) {
	m := omap.Of(omap.P("a", 1), omap.P("b", 2))
	m.Delete("a")
	c := m.Clone()
	c.Set("z", 9)
	if m.Has("z") || c.Len() != 2 {
		t.Fatal("Clone shares storage")
	}
	if got := c.ToMap(); len(got) != 2 || got["b"] != 2 {
		t.Fatalf("ToMap = %v", got)
	}
	c.Clear()
	if c.Len() != 0 || c.Has("b") {
		t.Fatal("Clear")
	}
	c.Set("q", 1)
	if got := c.Keys(); !slices.Equal(got, []string{"q"}) {
		t.Fatalf("Keys after Clear = %v", got)
	}
}

func TestJSONRoundTripKeepsOrder(t *testing.T) {
	src := `{"z":1,"a":{"nested":true},"m":[1,2]}`
	var m omap.Map[string, any]
	if err := json.Unmarshal([]byte(src), &m); err != nil {
		t.Fatal(err)
	}
	if got := m.Keys(); !slices.Equal(got, []string{"z", "a", "m"}) {
		t.Fatalf("Keys = %v", got)
	}
	out, err := json.Marshal(&m)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != src {
		t.Fatalf("Marshal = %s", out)
	}
}

func TestJSONIntKeys(t *testing.T) {
	m := omap.Of(omap.P(3, "c"), omap.P(1, "a"))
	out, err := json.Marshal(m)
	if err != nil || string(out) != `{"3":"c","1":"a"}` {
		t.Fatalf("Marshal = %s %v", out, err)
	}
	var back omap.Map[int, string]
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if got := back.Keys(); !slices.Equal(got, []int{3, 1}) {
		t.Fatalf("Keys = %v", got)
	}
}

func TestJSONOtherKeys(t *testing.T) {
	cases := []struct {
		name string
		got  func() ([]byte, error)
		want string
	}{
		{"int8", func() ([]byte, error) { return json.Marshal(omap.Of(omap.P(int8(-1), 0))) }, `{"-1":0}`},
		{"int16", func() ([]byte, error) { return json.Marshal(omap.Of(omap.P(int16(2), 0))) }, `{"2":0}`},
		{"int32", func() ([]byte, error) { return json.Marshal(omap.Of(omap.P(int32(3), 0))) }, `{"3":0}`},
		{"int64", func() ([]byte, error) { return json.Marshal(omap.Of(omap.P(int64(4), 0))) }, `{"4":0}`},
		{"uint", func() ([]byte, error) { return json.Marshal(omap.Of(omap.P(uint(5), 0))) }, `{"5":0}`},
		{"uint8", func() ([]byte, error) { return json.Marshal(omap.Of(omap.P(uint8(6), 0))) }, `{"6":0}`},
		{"uint16", func() ([]byte, error) { return json.Marshal(omap.Of(omap.P(uint16(7), 0))) }, `{"7":0}`},
		{"uint32", func() ([]byte, error) { return json.Marshal(omap.Of(omap.P(uint32(8), 0))) }, `{"8":0}`},
		{"uint64", func() ([]byte, error) { return json.Marshal(omap.Of(omap.P(uint64(9), 0))) }, `{"9":0}`},
	}
	for _, c := range cases {
		b, err := c.got()
		if err != nil || string(b) != c.want {
			t.Errorf("%s: %s %v", c.name, b, err)
		}
	}
	if _, err := json.Marshal(omap.Of(omap.P(1.5, 0))); err == nil {
		t.Error("float key marshalled")
	}
	var f omap.Map[float64, int]
	if err := json.Unmarshal([]byte(`{"1":1}`), &f); err == nil {
		t.Error("float key unmarshalled")
	}
	var i64 omap.Map[int64, int]
	var u64 omap.Map[uint64, int]
	if json.Unmarshal([]byte(`{"7":1}`), &i64) != nil || json.Unmarshal([]byte(`{"8":1}`), &u64) != nil {
		t.Error("int64/uint64 keys")
	}
	if !i64.Has(7) || !u64.Has(8) {
		t.Error("int64/uint64 keys missing")
	}
}

func TestUnmarshalErrors(t *testing.T) {
	var m omap.Map[string, int]
	for _, in := range []string{`[1]`, `{"a":"x"}`, `{"a":`, ``} {
		if err := json.Unmarshal([]byte(in), &m); err == nil {
			t.Errorf("Unmarshal(%q) succeeded", in)
		}
	}
	if err := m.UnmarshalJSON([]byte(`null`)); err != nil {
		t.Errorf("null: %v", err)
	}
	var im omap.Map[int, int]
	if err := json.Unmarshal([]byte(`{"x":1}`), &im); err == nil {
		t.Error("non-numeric int key accepted")
	}
}

func ExampleMap() {
	m := omap.Of(omap.P("first", 1), omap.P("second", 2))
	m.Set("third", 3)
	m.Delete("first")
	for k, v := range m.All() {
		fmt.Println(k, v)
	}
	b, _ := json.Marshal(m)
	fmt.Println(string(b))
	// Output:
	// second 2
	// third 3
	// {"second":2,"third":3}
}
