package cache

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // the source framework names cache files by sha1; not a security measure
	"encoding/hex"
	"errors"
	"io/fs"
	"time"

	"github.com/samehelhawary/golara-framework/filesystem"
)

// StorageOptions configure a storage store: the source framework's
// storage cache store keys.
type StorageOptions struct {
	// Directory is the directory on the disk (path); the disk root when
	// empty.
	Directory string
	// Prefix is prepended to keys before hashing.
	Prefix string
	// PHPValues makes Increment write PHP's serialize() form "i:N;".
	PHPValues bool
}

// Storage keeps each value in a file on a filesystem disk, in the format
// of the file store (a ten-digit expiration followed by the value) under
// the same sha1 directory layout: the source framework's StorageStore.
// Its writes are not atomic across processes beyond what the disk offers.
// Locks are kept as entries of the store, as the source's CacheLock does.
type Storage struct {
	disk filesystem.Disk
	opts StorageOptions
}

var _ LockStore = (*Storage)(nil)

// NewStorage returns a storage store on disk.
func NewStorage(disk filesystem.Disk, opts StorageOptions) *Storage {
	opts.Directory = filesystem.JoinPath(opts.Directory)
	return &Storage{disk: disk, opts: opts}
}

// Disk returns the store's disk.
func (s *Storage) Disk() filesystem.Disk { return s.disk }

// Directory returns the store's directory.
func (s *Storage) Directory() string { return s.opts.Directory }

// Path returns the file of key: the source's path().
func (s *Storage) Path(key string) string {
	sum := sha1.Sum([]byte(s.opts.Prefix + key)) //nolint:gosec // see the import
	h := hex.EncodeToString(sum[:])
	return filesystem.JoinPath(s.opts.Directory, h[0:2], h[2:4], h)
}

// payload returns the live payload at key; an expired or broken file is
// removed, as the source does.
func (s *Storage) payload(ctx context.Context, key string) (payload, bool, error) {
	b, err := s.disk.Get(ctx, s.Path(key))
	if errors.Is(err, fs.ErrNotExist) {
		return payload{}, false, nil
	}
	if err != nil {
		return payload{}, false, err
	}
	p, ok := parse(b)
	if !ok || now(ctx) >= p.exp {
		_, err := s.Forget(ctx, key)
		return payload{}, false, err
	}
	return p, true, nil
}

func (s *Storage) write(ctx context.Context, key string, exp int64, value []byte) error {
	return s.disk.Put(ctx, s.Path(key), bytes.NewReader(fileContents(exp, value)))
}

// Get returns the value at key.
func (s *Storage) Get(ctx context.Context, key string) ([]byte, bool, error) {
	p, ok, err := s.payload(ctx, key)
	return p.value, ok, err
}

// Many returns the values at keys.
func (s *Storage) Many(ctx context.Context, keys []string) (map[string][]byte, error) {
	return manyEach(ctx, s, keys)
}

// Put stores value at key.
func (s *Storage) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return s.write(ctx, key, fileExpiration(ctx, ttl), value)
}

// PutMany stores values.
func (s *Storage) PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	return putManyEach(ctx, s, values, ttl)
}

// Forever stores value at key without expiry.
func (s *Storage) Forever(ctx context.Context, key string, value []byte) error {
	return s.Put(ctx, key, value, 0)
}

// Add stores value when the key is missing or expired. As in the source,
// the check and the write are separate operations.
func (s *Storage) Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	if _, ok, err := s.payload(ctx, key); ok || err != nil {
		return false, err
	}
	return true, s.Put(ctx, key, value, ttl)
}

// Increment adds by to the integer at key, keeping its expiration.
func (s *Storage) Increment(ctx context.Context, key string, by int64) (int64, error) {
	p, ok, err := s.payload(ctx, key)
	if err != nil {
		return 0, err
	}
	var n int64
	exp := int64(fileForever)
	if ok {
		v, isInt := parseCounter(p.value)
		if !isInt {
			return 0, ErrNotInteger
		}
		n, exp = v, p.exp
	}
	n += by
	return n, s.write(ctx, key, exp, formatCounter(n, s.opts.PHPValues))
}

// Decrement subtracts by from the integer at key.
func (s *Storage) Decrement(ctx context.Context, key string, by int64) (int64, error) {
	return s.Increment(ctx, key, -by)
}

// Touch sets a new ttl on a live key.
func (s *Storage) Touch(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	p, ok, err := s.payload(ctx, key)
	if !ok || err != nil {
		return false, err
	}
	return true, s.Put(ctx, key, p.value, ttl)
}

// Forget removes key's file and, when it existed, the flexible creation
// time of key.
func (s *Storage) Forget(ctx context.Context, key string) (bool, error) {
	ok, err := s.disk.Exists(ctx, s.Path(key))
	if err != nil || !ok {
		return false, err
	}
	if err := s.disk.Delete(ctx, s.Path(key)); err != nil {
		return false, err
	}
	return true, s.disk.Delete(ctx, s.Path(FlexibleCreatedKeyPrefix+key))
}

// Flush removes every file of the store: the directory's content, or
// every file of the disk when the store has no directory.
func (s *Storage) Flush(ctx context.Context) error {
	if s.opts.Directory != "" {
		if err := s.disk.DeleteDirectory(ctx, s.opts.Directory); err != nil {
			return err
		}
		return s.disk.MakeDirectory(ctx, s.opts.Directory)
	}
	var files []string
	for fi, err := range s.disk.List(ctx, "", true) {
		if err != nil {
			return err
		}
		if !fi.IsDir {
			files = append(files, fi.Path)
		}
	}
	return s.disk.Delete(ctx, files...)
}

// Lock returns a lock kept as an entry of the store.
func (s *Storage) Lock(name string, ttl time.Duration, owner ...string) Lock {
	o := ""
	if len(owner) > 0 {
		o = owner[0]
	}
	return NewLock(storageLocks{s}, name, ttl, o)
}

// RestoreLock returns the lock name held by owner.
func (s *Storage) RestoreLock(name, owner string) Lock { return s.Lock(name, 0, owner) }

// storageLocks is the source's CacheLock over a storage store.
type storageLocks struct{ s *Storage }

func (l storageLocks) Acquire(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	return l.s.Add(ctx, name, []byte(owner), ttl)
}

func (l storageLocks) Release(ctx context.Context, name, owner string) (bool, error) {
	cur, ok, err := l.CurrentOwner(ctx, name)
	if err != nil || !ok || cur != owner {
		return false, err
	}
	return l.s.Forget(ctx, name)
}

func (l storageLocks) ForceRelease(ctx context.Context, name string) error {
	_, err := l.s.Forget(ctx, name)
	return err
}

func (l storageLocks) CurrentOwner(ctx context.Context, name string) (string, bool, error) {
	v, ok, err := l.s.Get(ctx, name)
	return string(v), ok, err
}

func (l storageLocks) Refresh(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	cur, ok, err := l.CurrentOwner(ctx, name)
	if err != nil || !ok || cur != owner {
		return false, err
	}
	return l.s.Touch(ctx, name, ttl)
}
