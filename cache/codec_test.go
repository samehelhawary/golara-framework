package cache

import (
	"testing"
)

// PHP-compatible values: the source framework's serialize() forms.
func TestPHPCodec(t *testing.T) {
	c := PHPCodec{}
	for v, want := range map[any]string{"hello": `s:5:"hello";`, 42: "i:42;", true: "b:1;"} {
		got, err := c.Marshal(v)
		check(t, err)
		if string(got) != want {
			t.Errorf("Marshal(%v) = %s, want %s", v, got, want)
		}
	}
	b, _ := c.Marshal([]byte("raw"))
	if string(b) != `s:3:"raw";` {
		t.Errorf("bytes = %s", b)
	}
	raw := PHPCodec{RawNumbers: true}
	for v, want := range map[any]string{42: "42", int64(7): "7", int32(3): "3", 1.5: "1.5", "s": `s:1:"s";`} {
		got, _ := raw.Marshal(v)
		if string(got) != want {
			t.Errorf("raw Marshal(%v) = %s", v, got)
		}
	}

	var s string
	check(t, c.Unmarshal([]byte(`s:5:"hello";`), &s))
	check(t, c.Unmarshal([]byte(`i:12;`), &s))
	if s != "12" {
		t.Errorf("int into string = %q", s)
	}
	var n int
	check(t, c.Unmarshal([]byte("i:42;"), &n))
	check(t, c.Unmarshal([]byte("43"), &n))
	if n != 43 {
		t.Errorf("raw int = %d", n)
	}
	var n64 int64
	check(t, c.Unmarshal([]byte("i:9;"), &n64))
	var f float64
	check(t, c.Unmarshal([]byte("d:1.5;"), &f))
	check(t, c.Unmarshal([]byte("2.5"), &f))
	check(t, c.Unmarshal([]byte("i:2;"), &f))
	if f != 2 {
		t.Errorf("float = %v", f)
	}
	var bl bool
	check(t, c.Unmarshal([]byte("b:1;"), &bl))
	var bs []byte
	check(t, c.Unmarshal([]byte(`s:2:"hi";`), &bs))
	var a any
	check(t, c.Unmarshal([]byte(`a:1:{s:1:"k";i:1;}`), &a))
	var m map[string]int
	check(t, c.Unmarshal([]byte(`a:1:{s:1:"k";i:1;}`), &m))
	if m["k"] != 1 {
		t.Errorf("map = %v", m)
	}
	type user struct{ Name string }
	ub, err := c.Marshal(user{"Tim"})
	check(t, err)
	var u user
	check(t, c.Unmarshal(ub, &u))
	if u.Name != "Tim" {
		t.Errorf("struct = %+v", u)
	}
	if string(bs) != "hi" || !bl || n64 != 9 || s != "12" || a == nil {
		t.Error("decoded values")
	}

	// Mismatches.
	for _, tc := range []struct {
		data string
		v    any
	}{
		{"b:1;", &s}, {"b:1;", &bs}, {`s:1:"x";`, &n}, {`s:1:"x";`, &n64}, {`s:1:"x";`, &f}, {"i:1;", &bl},
		{"garbage", &a}, {`a:1:{s:1:"k";s:1:"v";}`, &m},
	} {
		if err := c.Unmarshal([]byte(tc.data), tc.v); err == nil {
			t.Errorf("Unmarshal(%s, %T) succeeded", tc.data, tc.v)
		}
	}
}

func TestJSONCodec(t *testing.T) {
	c := JSONCodec{}
	b, _ := c.Marshal([]byte("raw"))
	var out []byte
	check(t, c.Unmarshal(b, &out))
	if string(out) != "raw" {
		t.Errorf("bytes = %q", out)
	}
}

func TestCounters(t *testing.T) {
	for in, want := range map[string]int64{"5": 5, "i:6;": 6, "-3": -3} {
		if n, ok := parseCounter([]byte(in)); !ok || n != want {
			t.Errorf("parseCounter(%q) = %d %v", in, n, ok)
		}
	}
	for _, bad := range []string{"x", "i:x;", ""} {
		if _, ok := parseCounter([]byte(bad)); ok {
			t.Errorf("parseCounter(%q) accepted", bad)
		}
	}
	if string(formatCounter(4, true)) != "i:4;" || string(formatCounter(4, false)) != "4" {
		t.Error("formatCounter")
	}
}
