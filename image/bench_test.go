package image

import "testing"

// BenchmarkCover is the avatar path: a 1920×1080 JPEG covered to 400×400
// and encoded as JPEG.
func BenchmarkCover(b *testing.B) {
	src := fakeJPEG(b, 1920, 1080)
	m := NewManager(Options{})
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	for b.Loop() {
		if _, err := m.FromBytes(src).Cover(400, 400).ToJpg().Quality(80).ToBytes(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkDimensions reads the size from the header only.
func BenchmarkDimensions(b *testing.B) {
	src := fakeJPEG(b, 1920, 1080)
	m := NewManager(Options{})
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := m.FromBytes(src).Dimensions(ctx); err != nil {
			b.Fatal(err)
		}
	}
}
