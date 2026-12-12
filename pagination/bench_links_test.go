package pagination

import (
	"context"
	"testing"
)

func BenchmarkPaginationLinks(b *testing.B) {
	p := NewLengthAware(context.Background(), items(15), 750, 15, 25, Options{Path: "http://example.test/users"})
	b.ReportAllocs()
	for b.Loop() {
		if len(p.Links()) == 0 {
			b.Fatal("empty")
		}
	}
}
