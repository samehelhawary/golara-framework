package phpserial

import (
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestUnmarshalScalars(t *testing.T) {
	for _, c := range []struct {
		in   string
		want any
	}{
		{"N;", nil},
		{"b:1;", true},
		{"b:0;", false},
		{"i:-42;", int64(-42)},
		{"d:1.5;", 1.5},
		{"d:-0.25;", -0.25},
		{`s:0:"";`, ""},
		{`s:5:"a"b;c";`, `a"b;c`},
		{"s:4:\"\xf0\x9f\x91\x8b\";", "\xf0\x9f\x91\x8b"},
	} {
		got, err := Unmarshal(c.in)
		if err != nil || got != c.want {
			t.Errorf("Unmarshal(%q) = %#v, %v; want %#v", c.in, got, err, c.want)
		}
	}
	for in, want := range map[string]float64{"d:INF;": math.Inf(1), "d:-INF;": math.Inf(-1)} {
		if got, _ := Unmarshal(in); got != want {
			t.Errorf("Unmarshal(%q) = %v", in, got)
		}
	}
	if got, _ := Unmarshal("d:NAN;"); !math.IsNaN(got.(float64)) {
		t.Errorf("NAN = %v", got)
	}
}

func TestUnmarshalArraysAndObjects(t *testing.T) {
	v, err := Unmarshal(`a:3:{i:0;s:1:"x";s:1:"k";a:2:{i:0;b:1;i:1;N;}i:5;d:2;}`)
	if err != nil {
		t.Fatal(err)
	}
	a := v.(*Array)
	if a.Len() != 3 || a.IsList() {
		t.Fatalf("array %+v", a)
	}
	if got, ok := a.Get("5"); !ok || got != 2.0 {
		t.Errorf("Get(\"5\") = %v %v", got, ok)
	}
	if _, ok := a.Get(int64(9)); ok {
		t.Error("missing key found")
	}
	want := map[string]any{"0": "x", "k": []any{true, nil}, "5": 2.0}
	if got := a.Native(); !reflect.DeepEqual(got, want) {
		t.Errorf("Native = %#v", got)
	}
	src := "O:7:\"App\\Job\":4:{s:2:\"id\";i:7;s:8:\"\x00*\x00queue\";s:6:\"emails\";s:12:\"\x00App\\Job\x00key\";s:1:\"k\";i:3;b:1;}"
	v, err = Unmarshal(src)
	if err != nil {
		t.Fatal(err)
	}
	o := v.(*Object)
	if o.Class != `App\Job` || !reflect.DeepEqual(o.Order, []string{"id", "queue", "key", "3"}) {
		t.Fatalf("object %+v", o)
	}
	if o.Visibility["queue"] != "protected" || o.Visibility["key"] != `App\Job` || o.Visibility["id"] != "public" {
		t.Errorf("visibility %v", o.Visibility)
	}
	if q, _ := o.Get("queue"); q != "emails" {
		t.Errorf("queue = %v", q)
	}
	if got := Native(o); !reflect.DeepEqual(got, map[string]any{"id": int64(7), "queue": "emails", "key": "k", "3": true}) {
		t.Errorf("Native = %#v", got)
	}
	if got := Native("s"); got != "s" {
		t.Errorf("Native scalar = %v", got)
	}
	if keyString(1.5) != "1.5" {
		t.Error("keyString")
	}
}

func TestUnmarshalErrors(t *testing.T) {
	for _, in := range []string{
		"", "N", "x:1;", "i:1", "i:x;", "b:;", "d:x;", `s:5:"ab";`, `s:2:"ab"`, `s:-1:"";`, `s:x:"";`, `s:2;"ab";`,
		"a:1:{i:0;}", "a:1:{d:1;i:1;}", "a:-1:{}", "a:x:{}", "a:1;{", "a:1:{i:0;i:1;", "O:1:\"A\":1:{i:0;}", "O:1:\"A\";1:{}",
		"O:1:\"A\":x:{}", "O:1:\"A\":-1:{}", "O:1:\"A\":1;{}", "O:1:\"A\":1:{i:0;i:1;", "O:1:\"A\":1:{d:1;i:1;}", "O:1:\"A\":1:{s:1:\"a\";}",
		"O:x:\"A\":0:{}", `C:1:"A":0:{}`, "r:1;", "i:1;x", "a:1:{N;i:1;}",
	} {
		if _, err := Unmarshal(in); !errors.Is(err, ErrSyntax) {
			t.Errorf("Unmarshal(%q) err = %v", in, err)
		}
	}
	deep := ""
	for range maxDepth + 2 {
		deep += "a:1:{i:0;"
	}
	if _, err := Unmarshal(deep); !errors.Is(err, ErrSyntax) {
		t.Errorf("deep nesting: %v", err)
	}
}
