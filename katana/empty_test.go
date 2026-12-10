package katana

import (
	"context"
	"testing"
)

// Source: BladeBoolTest::testCompileBool (runtime semantics)
func TestBool(t *testing.T) {
	cases := []struct {
		v    any
		want string
	}{{123, "true"}, {true, "true"}, {false, "false"}, {nil, "false"}, {"", "false"}, {"0", "true"}, {struct{ A int }{1}, "true"}}
	for _, c := range cases {
		w := NewWriter(context.Background())
		Bool(w, c.v)
		if w.String() != c.want {
			t.Errorf("Bool(%#v) = %q, want %q", c.v, w.String(), c.want)
		}
	}
}
