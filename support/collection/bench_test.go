package collection

import "testing"

func BenchmarkCollectionMapFilter10k(b *testing.B) {
	b.ReportAllocs()
	c := Range(1, 10_000)
	for b.Loop() {
		out := Map(c, func(v int) int { return v * 3 }).Filter(isEven)
		if out.Count() != 5_000 {
			b.Fatal(out.Count())
		}
	}
}

func BenchmarkGroupBy(b *testing.B) {
	b.ReportAllocs()
	c := Range(1, 10_000)
	for b.Loop() {
		g := GroupBy(c, func(v int) int { return v % 100 })
		if g.Len() != 100 {
			b.Fatal(g.Len())
		}
	}
}

func BenchmarkSortBy10k(b *testing.B) {
	b.ReportAllocs()
	c := Range(1, 10_000).Shuffle()
	for b.Loop() {
		SortBy(c, func(v int) int { return -v })
	}
}
