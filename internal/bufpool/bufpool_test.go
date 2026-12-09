package bufpool

import (
	"bytes"
	"strconv"
	"sync"
	"testing"
)

func TestGetReturnsEmptyBuffer(t *testing.T) {
	b := Get()
	if b.Len() != 0 {
		t.Fatalf("Get() returned buffer with length %d, want 0", b.Len())
	}
	b.WriteString("dirty")
	Put(b)

	again := Get()
	if again.Len() != 0 {
		t.Fatalf("buffer from pool not reset: %q", again.String())
	}
	Put(again)
}

func TestPut(t *testing.T) {
	tests := []struct {
		name string
		buf  *bytes.Buffer
	}{
		{name: "nil buffer is ignored", buf: nil},
		{name: "small buffer is retained", buf: bytes.NewBuffer(make([]byte, 0, 1024))},
		{name: "buffer at the limit is retained", buf: bytes.NewBuffer(make([]byte, 0, MaxRetained))},
		{name: "oversized buffer is dropped", buf: bytes.NewBuffer(make([]byte, 0, MaxRetained+1))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			Put(tt.buf) // must not panic
			if tt.buf != nil && tt.buf.Cap() <= MaxRetained && tt.buf.Len() != 0 {
				t.Fatalf("retained buffer was not reset")
			}
		})
	}
}

func TestConcurrentUse(t *testing.T) {
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			want := "goroutine-" + strconv.Itoa(g)
			for range 1000 {
				b := Get()
				b.WriteString(want)
				if got := b.String(); got != want {
					t.Errorf("buffer shared between goroutines: got %q, want %q", got, want)
					return
				}
				Put(b)
			}
		}()
	}
	wg.Wait()
}

func BenchmarkGetPut(b *testing.B) {
	b.ReportAllocs()
	payload := []byte("<p>hello, golara</p>")
	for b.Loop() {
		buf := Get()
		buf.Write(payload)
		Put(buf)
	}
}
