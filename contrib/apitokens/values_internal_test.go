package apitokens

import (
	"testing"
	"time"
)

func TestValueConversions(t *testing.T) {
	ints := []any{int64(7), 7, int32(7), uint64(7), float64(7), []byte("7"), "7"}
	for _, v := range ints {
		if toInt64(v) != 7 {
			t.Errorf("toInt64(%#v)", v)
		}
		if !sameID(normalizeID(v), int64(7)) {
			t.Errorf("normalizeID(%#v) = %#v", v, normalizeID(v))
		}
	}
	if toInt64(true) != 0 || normalizeID(nil) != nil || normalizeID([]byte("u-1")) != "u-1" || normalizeID(true) != "true" {
		t.Error("odd values")
	}
	if toString(int64(3)) != "3" || toString(3) != "3" || toString(nil) != "" || toString(1.5) != "1.5" {
		t.Error("toString")
	}
	if !sameID(nil, nil) || sameID(nil, 1) || !sameID("1", int64(1)) {
		t.Error("sameID")
	}
	now := time.Now()
	if p, err := toTimePtr(now); err != nil || !p.Equal(now) {
		t.Error("time value")
	}
	if p, err := toTimePtr(""); err != nil || p != nil {
		t.Error("empty time")
	}
	if _, err := toTimePtr(42); err == nil {
		t.Error("int as time")
	}
}
