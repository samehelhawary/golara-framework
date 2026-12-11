package filesystem_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/filesystem"
)

var payload1K = bytes.Repeat([]byte("x"), 1024)

func benchLocal(b *testing.B) *filesystem.Local {
	b.Helper()
	l, err := filesystem.NewLocal(filesystem.LocalOptions{Root: b.TempDir()})
	if err != nil {
		b.Fatal(err)
	}
	return l
}

func BenchmarkLocalPut1K(b *testing.B) {
	ctx, l := context.Background(), benchLocal(b)
	b.ReportAllocs()
	for b.Loop() {
		if err := l.Put(ctx, "bench/file.bin", bytes.NewReader(payload1K)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLocalGet1K(b *testing.B) {
	ctx, l := context.Background(), benchLocal(b)
	if err := l.Put(ctx, "bench/file.bin", bytes.NewReader(payload1K)); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := l.Get(ctx, "bench/file.bin"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMemoryGet(b *testing.B) {
	ctx, m := context.Background(), filesystem.NewMemory()
	if err := m.Put(ctx, "bench/file.bin", bytes.NewReader(payload1K)); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := m.Get(ctx, "bench/file.bin"); err != nil {
			b.Fatal(err)
		}
	}
}
