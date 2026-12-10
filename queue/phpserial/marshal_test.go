package phpserial

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func TestMarshal(t *testing.T) {
	type point struct {
		X int    `json:"x"`
		Y string `json:"y"`
	}
	for _, c := range []struct {
		in   any
		want string
	}{
		{nil, "N;"},
		{true, "b:1;"},
		{false, "b:0;"},
		{42, "i:42;"},
		{int8(-1), "i:-1;"},
		{int16(2), "i:2;"},
		{int32(3), "i:3;"},
		{int64(-7), "i:-7;"},
		{uint8(4), "i:4;"},
		{uint16(5), "i:5;"},
		{uint32(6), "i:6;"},
		{uint(7), "i:7;"},
		{uint64(8), "i:8;"},
		{uint64(math.MaxUint64), "d:1.8446744073709552E+19;"},
		{1.5, "d:1.5;"},
		{float32(0.5), "d:0.5;"},
		{1.0, "d:1;"},
		{math.Inf(1), "d:INF;"},
		{math.Inf(-1), "d:-INF;"},
		{json.Number("12"), "i:12;"},
		{json.Number("1.25"), "d:1.25;"},
		{"héllo", `s:6:"héllo";`},
		{[]any{"a", 1}, `a:2:{i:0;s:1:"a";i:1;i:1;}`},
		{map[string]any{"b": 1, "a": "x", "7": true}, `a:3:{i:7;b:1;s:1:"a";s:1:"x";s:1:"b";i:1;}`},
		{point{1, "z"}, `a:2:{s:1:"x";i:1;s:1:"y";s:1:"z";}`},
		{&Array{Keys: []any{int64(0), "k"}, Values: []any{"v", nil}}, `a:2:{i:0;s:1:"v";s:1:"k";N;}`},
		{&Object{Class: `App\Jobs\A`, Order: []string{"a", "b", "c"}, Props: map[string]any{"a": 1, "b": 2, "c": 3},
			Visibility: map[string]string{"b": "protected", "c": `App\Jobs\A`}},
			"O:10:\"App\\Jobs\\A\":3:{s:1:\"a\";i:1;s:4:\"\x00*\x00b\";i:2;s:13:\"\x00App\\Jobs\\A\x00c\";i:3;}"},
	} {
		got, err := Marshal(c.in)
		if err != nil || got != c.want {
			t.Errorf("Marshal(%#v) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

// What Marshal writes, Unmarshal reads back.
func TestMarshalRoundTrip(t *testing.T) {
	in := map[string]any{"list": []any{int64(1), "two", 3.5, nil, false}, "map": map[string]any{"k": "v"}}
	s, err := Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	v, err := Unmarshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if got := Native(v); !reflect.DeepEqual(got, in) {
		t.Errorf("round trip = %#v", got)
	}
	nan, _ := Marshal(math.NaN())
	if f, err := Unmarshal(nan); err != nil || !math.IsNaN(f.(float64)) {
		t.Errorf("NaN = %v %v", f, err)
	}
}

func TestMarshalErrors(t *testing.T) {
	if _, err := Marshal(make(chan int)); err == nil {
		t.Error("a channel was serialized")
	}
	if _, err := Marshal(json.Number("x")); err == nil {
		t.Error("an invalid number was serialized")
	}
	deep := any("x")
	for range maxDepth + 2 {
		deep = []any{deep}
	}
	if _, err := Marshal(deep); err == nil {
		t.Error("no depth limit")
	}
	for _, bad := range []any{[]any{make(chan int)}, map[string]any{"a": make(chan int)}, &Array{Keys: []any{int64(0)}, Values: []any{make(chan int)}},
		&Object{Class: "A", Order: []string{"a"}, Props: map[string]any{"a": make(chan int)}}} {
		if _, err := Marshal(bad); err == nil {
			t.Errorf("Marshal(%T) accepted a channel", bad)
		}
	}
}
