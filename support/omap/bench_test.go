package omap_test

import (
	"strconv"
	"testing"

	"github.com/samehelhawary/golara-framework/support/omap"
)

var keys = func() []string {
	k := make([]string, 1024)
	for i := range k {
		k[i] = "key-" + strconv.Itoa(i)
	}
	return k
}()

func BenchmarkSet(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		m := omap.New[string, int](len(keys))
		for i, k := range keys {
			m.Set(k, i)
		}
	}
}

func BenchmarkGet(b *testing.B) {
	m := omap.New[string, int](len(keys))
	for i, k := range keys {
		m.Set(k, i)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		if _, ok := m.Get(keys[i&1023]); !ok {
			b.Fatal("missing")
		}
	}
}

func BenchmarkAll(b *testing.B) {
	m := omap.New[string, int](len(keys))
	for i, k := range keys {
		m.Set(k, i)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		sum := 0
		for _, v := range m.All() {
			sum += v
		}
		_ = sum
	}
}
