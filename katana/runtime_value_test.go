package katana

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

type tdPost struct {
	ID    int      `json:"id"`
	Title string   `json:"title"`
	Score float64  `json:"score"`
	Big   uint64   `json:"big"`
	Tags  []string `json:"tags"`
}

func TestToData(t *testing.T) {
	got, err := ToData([]tdPost{{ID: 1, Title: "A", Score: 1.5, Big: math.MaxUint64, Tags: []string{"x"}}})
	if err != nil {
		t.Fatal(err)
	}
	want := []any{map[string]any{"id": 1, "title": "A", "score": 1.5, "big": float64(math.MaxUint64), "tags": []any{"x"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v\nwant %#v", got, want)
	}
	if v, err := ToData(nil); v != nil || err != nil {
		t.Errorf("nil = %v, %v", v, err)
	}
	if v, _ := ToData(2.0); v != 2 {
		t.Errorf("2.0 = %#v", v)
	}
	if v, _ := ToData(1e300); v != 1e300 {
		t.Errorf("1e300 = %#v", v)
	}
	if _, err := ToData(func() {}); err == nil {
		t.Error("a func converted")
	}
	if _, err := ToData(rawJSON("{")); err == nil {
		t.Error("bad JSON converted")
	}
	if v := numbers(map[string]any{"n": json.Number("x")}); v.(map[string]any)["n"] != "x" {
		t.Errorf("bad number = %#v", v)
	}
}

type rawJSON string

func (r rawJSON) MarshalJSON() ([]byte, error) { return []byte(r), nil }

func TestLoopKatanaField(t *testing.T) {
	w := NewWriter(context.Background())
	outer := w.PushLoop(2)
	outer.Next()
	inner := w.PushLoop(3)
	inner.Next()
	var rv RuntimeValue = inner
	want := map[string]any{"index": 0, "Iteration": 1, "remaining": 2, "Count": 3, "first": true, "Last": false,
		"even": false, "Odd": true, "depth": 2, "Parent": outer}
	for name, v := range want {
		got, ok := rv.KatanaField(name)
		if !ok || got != v {
			t.Errorf("%s = %v, %v", name, got, ok)
		}
	}
	if p, ok := outer.KatanaField("parent"); !ok || p != nil {
		t.Errorf("top parent = %#v", p)
	}
	if _, ok := rv.KatanaField("nope"); ok {
		t.Error("unknown field found")
	}
}
