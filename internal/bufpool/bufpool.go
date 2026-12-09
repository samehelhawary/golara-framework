// Package bufpool provides a shared pool of reusable bytes.Buffer values for
// hot paths such as response writing, SQL building and template rendering.
//
// Buffers that grow past MaxRetained bytes are dropped instead of being
// returned to the pool. One oversized response therefore cannot pin a large
// allocation for the lifetime of the process.
package bufpool

import (
	"bytes"
	"sync"
)

// MaxRetained is the largest buffer capacity, in bytes, that Put keeps for reuse.
const MaxRetained = 64 << 10

var pool = sync.Pool{
	New: func() any { return new(bytes.Buffer) },
}

// Get returns an empty buffer from the pool.
func Get() *bytes.Buffer {
	return pool.Get().(*bytes.Buffer)
}

// Put resets b and returns it to the pool. A nil buffer, or one whose
// capacity exceeds MaxRetained, is discarded. The caller must not use b after
// calling Put.
func Put(b *bytes.Buffer) {
	if b == nil || b.Cap() > MaxRetained {
		return
	}
	b.Reset()
	pool.Put(b)
}
