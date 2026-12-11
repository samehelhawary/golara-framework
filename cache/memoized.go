package cache

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/container"
)

// Memoized keeps the values a Repository returns in memory, so reading a
// key again does not reach the store: the source framework's
// MemoizedStore (Cache::memo()). Writes go to the Repository and drop
// the memoized value. Misses are memoized too. Use it for one request or
// job (Manager.Memo): values changed by other processes are not seen.
type Memoized struct {
	repo   *Repository
	parent *Memoized // the untagged memo of a tagged one

	mu     sync.Mutex
	values map[string]memoValue
	tagged map[string]*Repository
}

type memoValue struct {
	value []byte
	ok    bool
}

var (
	_ LockStore   = (*Memoized)(nil)
	_ LockFlusher = (*Memoized)(nil)
)

// NewMemoized returns a memoizing store over repo.
func NewMemoized(repo *Repository) *Memoized {
	return &Memoized{repo: repo, values: map[string]memoValue{}, tagged: map[string]*Repository{}}
}

// Repository returns the memoized Repository.
func (m *Memoized) Repository() *Repository { return m.repo }

func (m *Memoized) forget(keys ...string) {
	m.mu.Lock()
	for _, k := range keys {
		delete(m.values, k)
	}
	m.mu.Unlock()
}

// Get returns the memoized value at key, reading it once.
func (m *Memoized) Get(ctx context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	mv, hit := m.values[key]
	m.mu.Unlock()
	if hit {
		return append([]byte(nil), mv.value...), mv.ok, nil
	}
	v, ok, err := m.repo.Get(ctx, key)
	if err != nil {
		return nil, false, err
	}
	m.mu.Lock()
	m.values[key] = memoValue{value: v, ok: ok}
	m.mu.Unlock()
	return append([]byte(nil), v...), ok, nil
}

// Many returns the memoized values at keys, reading the others at once.
func (m *Memoized) Many(ctx context.Context, keys []string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(keys))
	var missing []string
	m.mu.Lock()
	for _, k := range keys {
		if mv, hit := m.values[k]; hit {
			if mv.ok {
				out[k] = append([]byte(nil), mv.value...)
			}
		} else {
			missing = append(missing, k)
		}
	}
	m.mu.Unlock()
	if len(missing) == 0 {
		return out, nil
	}
	got, err := m.repo.Many(ctx, missing)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	for _, k := range missing {
		v, ok := got[k]
		m.values[k] = memoValue{value: v, ok: ok}
		if ok {
			out[k] = append([]byte(nil), v...)
		}
	}
	m.mu.Unlock()
	return out, nil
}

func repoTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return NoExpiry
	}
	return ttl
}

// Put stores value through the Repository.
func (m *Memoized) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	m.forget(key)
	return m.repo.Put(ctx, key, value, repoTTL(ttl))
}

// PutMany stores values through the Repository.
func (m *Memoized) PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	m.mu.Lock()
	for k := range values {
		delete(m.values, k)
	}
	m.mu.Unlock()
	return m.repo.PutMany(ctx, values, repoTTL(ttl))
}

// Add stores value through the Repository when key has no value.
func (m *Memoized) Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	m.forget(key)
	return m.repo.Add(ctx, key, value, repoTTL(ttl))
}

// Forever stores value through the Repository.
func (m *Memoized) Forever(ctx context.Context, key string, value []byte) error {
	m.forget(key)
	return m.repo.Forever(ctx, key, value)
}

// Increment increments through the Repository.
func (m *Memoized) Increment(ctx context.Context, key string, by int64) (int64, error) {
	m.forget(key)
	return m.repo.Increment(ctx, key, by)
}

// Decrement decrements through the Repository.
func (m *Memoized) Decrement(ctx context.Context, key string, by int64) (int64, error) {
	m.forget(key)
	return m.repo.Decrement(ctx, key, by)
}

// Touch sets a new ttl through the Repository.
func (m *Memoized) Touch(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	m.forget(key)
	return m.repo.Touch(ctx, key, repoTTL(ttl))
}

// Forget removes key through the Repository.
func (m *Memoized) Forget(ctx context.Context, key string) (bool, error) {
	m.forget(key)
	return m.repo.Forget(ctx, key)
}

// Flush drops the memoized values and flushes the Repository. On the
// untagged memo it drops the tagged ones too; on a tagged one it drops
// those of every tag set (their tags may overlap), as the source does.
func (m *Memoized) Flush(ctx context.Context) error {
	root := m
	if m.parent != nil {
		root = m.parent
	} else {
		m.clearValues()
	}
	root.mu.Lock()
	tagged := make([]*Repository, 0, len(root.tagged))
	for _, t := range root.tagged {
		tagged = append(tagged, t)
	}
	root.mu.Unlock()
	for _, t := range tagged {
		if tm, ok := t.store.(*Memoized); ok {
			tm.clearValues()
		}
	}
	return m.repo.Flush(ctx)
}

func (m *Memoized) clearValues() {
	m.mu.Lock()
	clear(m.values)
	m.mu.Unlock()
}

// tagged returns the memoized tagged Repository of names (the source's
// MemoizedTaggedCache), one per set of names.
func (m *Memoized) taggedRepo(names []string, inner, outer *Repository) *Repository {
	key := strings.Join(names, "\x00")
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.tagged[key]; ok {
		return t
	}
	tm := NewMemoized(inner)
	tm.parent = m
	t := NewRepository(tm, WithName(outer.name), WithCodec(outer.codec), WithDefaultTTL(outer.defaultTTL))
	m.tagged[key] = t
	return t
}

// Lock returns a lock of the Repository's store; its operations fail with
// ErrLocksNotSupported when that store has no locks.
func (m *Memoized) Lock(name string, ttl time.Duration, owner ...string) Lock {
	if lp, ok := m.repo.store.(LockProvider); ok {
		return lp.Lock(name, ttl, owner...)
	}
	o := ""
	if len(owner) > 0 {
		o = owner[0]
	}
	return NewLock(unsupportedLocks{}, name, ttl, o)
}

// RestoreLock returns the lock on name for owner.
func (m *Memoized) RestoreLock(name, owner string) Lock { return m.Lock(name, 0, owner) }

// FlushLocks flushes the locks of the Repository's store.
func (m *Memoized) FlushLocks(ctx context.Context) error {
	lf, ok := m.repo.store.(LockFlusher)
	if !ok {
		return ErrFlushLocksNotSupported
	}
	return lf.FlushLocks(ctx)
}

// HasSeparateLockStore reports the Repository's store's.
func (m *Memoized) HasSeparateLockStore() bool {
	lf, ok := m.repo.store.(LockFlusher)
	return ok && lf.HasSeparateLockStore()
}

// unsupportedLocks fails every operation.
type unsupportedLocks struct{}

func (unsupportedLocks) Acquire(context.Context, string, string, time.Duration) (bool, error) {
	return false, ErrLocksNotSupported
}

func (unsupportedLocks) Release(context.Context, string, string) (bool, error) {
	return false, ErrLocksNotSupported
}

func (unsupportedLocks) ForceRelease(context.Context, string) error { return ErrLocksNotSupported }

func (unsupportedLocks) CurrentOwner(context.Context, string) (string, bool, error) {
	return "", false, ErrLocksNotSupported
}

func (unsupportedLocks) Refresh(context.Context, string, string, time.Duration) (bool, error) {
	return false, ErrLocksNotSupported
}

// Memos holds the memoized Repositories of one request or job (see
// Manager.Memo). The foundation package binds it as a scoped service; it
// can also be carried with WithMemos.
type Memos struct {
	mu    sync.Mutex
	repos map[string]*Repository
}

// NewMemos returns an empty set.
func NewMemos() *Memos { return &Memos{repos: map[string]*Repository{}} }

type memosKey struct{}

// WithMemos returns a copy of ctx carrying a new Memos: Manager.Memo
// memoizes in it for as long as ctx is used.
func WithMemos(ctx context.Context) context.Context {
	return context.WithValue(ctx, memosKey{}, NewMemos())
}

// memosFrom returns the Memos of ctx: the one WithMemos put there, else
// the scoped one of ctx's container scope.
func memosFrom(ctx context.Context) *Memos {
	if m, ok := ctx.Value(memosKey{}).(*Memos); ok {
		return m
	}
	if s, ok := container.ScopeFrom(ctx); ok && container.Has[*Memos](s) {
		if m, err := container.Make[*Memos](s); err == nil {
			return m
		}
	}
	return nil
}
