package cache

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"
)

func BenchmarkMemoryGet(b *testing.B) {
	ctx := context.Background()
	m := NewMemory()
	for i := range 1024 {
		_ = m.Put(ctx, "key:"+strconv.Itoa(i), []byte("value value value"), time.Hour)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		if _, ok, _ := m.Get(ctx, "key:512"); !ok {
			b.Fatal("miss")
		}
	}
}

func BenchmarkMemoryGetParallel(b *testing.B) {
	ctx := context.Background()
	m := NewMemory()
	keys := make([]string, 1024)
	for i := range keys {
		keys[i] = "key:" + strconv.Itoa(i)
		_ = m.Put(ctx, keys[i], []byte("value"), time.Hour)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			_, _, _ = m.Get(ctx, keys[i&1023])
			i++
		}
	})
}

func BenchmarkRememberHit(b *testing.B) {
	ctx := context.Background()
	r := NewRepository(NewMemory())
	fn := func(context.Context) (int, error) { return 42, nil }
	if _, err := Remember(ctx, r, "answer", time.Hour, fn); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if v, _ := Remember(ctx, r, "answer", time.Hour, fn); v != 42 {
			b.Fatal(v)
		}
	}
}

func BenchmarkRepositoryGetBytes(b *testing.B) {
	ctx := context.Background()
	r := NewRepository(NewMemory())
	_ = r.Put(ctx, "k", []byte("v"), time.Hour)
	b.ReportAllocs()
	for b.Loop() {
		_, _, _ = r.Get(ctx, "k")
	}
}

// BenchmarkRedisGet needs GOLARA_REDIS_URL.
func BenchmarkRedisGet(b *testing.B) {
	if os.Getenv("GOLARA_REDIS_URL") == "" {
		b.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	m := redisManager(b)
	ctx := context.Background()
	conn, _ := m.Connection()
	s := NewRedis(conn, nil, "golara-bench-")
	_ = s.Put(ctx, "k", []byte("value"), time.Minute)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, ok, err := s.Get(ctx, "k"); err != nil || !ok {
			b.Fatal(err)
		}
	}
}
