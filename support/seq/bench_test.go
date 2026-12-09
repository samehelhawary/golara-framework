package seq

import "testing"

func BenchmarkSeqMapFilterTake(b *testing.B) {
	b.ReportAllocs()
	src := TimesInt(10_000)
	for b.Loop() {
		s := Take(Filter(Map(src, func(v int) int { return v * 3 }), func(v int) bool { return v%2 == 0 }), 5_000)
		total := 0
		for v := range s {
			total += v
		}
		_ = total
	}
}

func BenchmarkChunk(b *testing.B) {
	b.ReportAllocs()
	src := TimesInt(10_000)
	for b.Loop() {
		n := 0
		for c := range Chunk(src, 100) {
			n += len(c)
		}
		_ = n
	}
}
