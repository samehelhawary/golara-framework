package arr_test

import (
	"testing"

	"github.com/samehelhawary/golara-framework/support/arr"
)

var benchData = map[string]any{
	"app": map[string]any{
		"name":      "golara",
		"providers": []any{"a", "b", "c"},
		"db":        map[string]any{"connections": map[string]any{"pgsql": map[string]any{"host": "localhost"}}},
	},
}

func BenchmarkGetDeep(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := arr.Get(benchData, "app.db.connections.pgsql.host"); !ok {
			b.Fatal("missing")
		}
	}
}

func BenchmarkGetListIndex(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := arr.Get(benchData, "app.providers.2"); !ok {
			b.Fatal("missing")
		}
	}
}

func BenchmarkSetDeep(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		arr.Set(benchData, "app.db.connections.pgsql.port", 5432)
	}
}

func BenchmarkDot(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = arr.Dot(benchData)
	}
}
