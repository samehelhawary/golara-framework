package cache

// The cache events: the source framework's Illuminate\Cache\Events. A
// Repository dispatches them through its events dispatcher (see
// WithEvents and Manager.SetEvents) only when something listens. Tags are
// the tag names of a tagged Repository. Values are the stored bytes.

// RetrievingKey is dispatched before a key is read.
type RetrievingKey struct {
	StoreName, Key string
	Tags           []string
}

// RetrievingManyKeys is dispatched before keys are read at once.
type RetrievingManyKeys struct {
	StoreName string
	Keys      []string
	Tags      []string
}

// CacheHit is dispatched when a key is found.
type CacheHit struct { //nolint:revive // the source framework\'s event name
	StoreName, Key string
	Value          []byte
	Tags           []string
}

// CacheMissed is dispatched when a key is not found.
type CacheMissed struct { //nolint:revive // the source framework\'s event name
	StoreName, Key string
	Tags           []string
}

// WritingKey is dispatched before a key is written. Seconds is the time
// to live, 0 for none.
type WritingKey struct {
	StoreName, Key string
	Value          []byte
	Seconds        int64
	Tags           []string
}

// WritingManyKeys is dispatched before keys are written at once.
type WritingManyKeys struct {
	StoreName string
	Keys      []string
	Values    [][]byte
	Seconds   int64
	Tags      []string
}

// KeyWritten is dispatched after a key is written.
type KeyWritten struct {
	StoreName, Key string
	Value          []byte
	Seconds        int64
	Tags           []string
}

// KeyWriteFailed is dispatched when writing a key fails.
type KeyWriteFailed struct {
	StoreName, Key string
	Value          []byte
	Seconds        int64
	Tags           []string
}

// ForgettingKey is dispatched before a key is removed.
type ForgettingKey struct {
	StoreName, Key string
	Tags           []string
}

// KeyForgotten is dispatched after a key is removed.
type KeyForgotten struct {
	StoreName, Key string
	Tags           []string
}

// KeyForgetFailed is dispatched when a key could not be removed.
type KeyForgetFailed struct {
	StoreName, Key string
	Tags           []string
}

// CacheFlushing is dispatched before a store (or a tag set) is flushed.
type CacheFlushing struct { //nolint:revive // the source framework\'s event name
	StoreName string
	Tags      []string
}

// CacheFlushed is dispatched after a store (or a tag set) is flushed.
type CacheFlushed struct { //nolint:revive // the source framework\'s event name
	StoreName string
	Tags      []string
}

// CacheFlushFailed is dispatched when flushing a store fails.
type CacheFlushFailed struct { //nolint:revive // the source framework\'s event name
	StoreName string
	Tags      []string
}

// CacheLocksFlushing is dispatched before a store's locks are flushed.
type CacheLocksFlushing struct{ StoreName string } //nolint:revive // the source framework\'s event name

// CacheLocksFlushed is dispatched after a store's locks are flushed.
type CacheLocksFlushed struct{ StoreName string } //nolint:revive // the source framework\'s event name

// CacheLocksFlushFailed is dispatched when flushing locks fails.
type CacheLocksFlushFailed struct{ StoreName string } //nolint:revive // the source framework\'s event name

// CacheFailedOver is dispatched when a store of a failover store fails
// and the next one is tried; it is not repeated while the store keeps
// failing.
type CacheFailedOver struct { //nolint:revive // the source framework\'s event name
	StoreName string
	Err       error
}
