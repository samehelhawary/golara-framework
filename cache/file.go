package cache

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // the source framework's file names, not a security use
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// fileForever is the expiration the source framework's file store writes
// for values without expiry.
const fileForever = 9999999999

// FileOptions configure a file store: the source framework's file cache
// store keys.
type FileOptions struct {
	// Path is the cache directory (path).
	Path string
	// LockPath is the directory of the locks (lock_path); Path when
	// empty.
	LockPath string
	// Permission is the mode of the files written (permission): 0644 when
	// 0.
	Permission fs.FileMode
	// PHPValues makes Increment write PHP's serialize() form "i:N;", as
	// the source framework does, for a cache shared with PHP applications
	// (see PHPCodec).
	PHPValues bool
}

// File keeps each value in its own file, in the source framework's
// format: the file is named by the sha1 of the key, under two levels of
// directories made of the hash's first two byte pairs, and holds the
// expiration as a ten-digit Unix timestamp followed by the value. Reads
// take a shared and writes an exclusive OS file lock, so processes
// sharing the directory see whole values; with PHP-compatible values
// (PHPCodec) the files are interchangeable with PHP applications'.
type File struct {
	opts  FileOptions
	locks *File // the store of the locks: s itself without a LockPath
}

var (
	_ LockStore   = (*File)(nil)
	_ LockFlusher = (*File)(nil)
)

// NewFile returns a file store.
func NewFile(opts FileOptions) *File {
	if opts.Permission == 0 {
		opts.Permission = 0o644
	}
	s := &File{opts: opts}
	s.locks = s
	if opts.LockPath != "" && opts.LockPath != opts.Path {
		lo := opts
		lo.Path, lo.LockPath = opts.LockPath, ""
		s.locks = &File{opts: lo}
		s.locks.locks = s.locks
	}
	return s
}

// Directory returns the cache directory.
func (s *File) Directory() string { return s.opts.Path }

// Path returns the file of key.
func (s *File) Path(key string) string {
	sum := sha1.Sum([]byte(key)) //nolint:gosec // see the import
	h := hex.EncodeToString(sum[:])
	return filepath.Join(s.opts.Path, h[0:2], h[2:4], h)
}

// fileExpiration is the source's expiration: the Unix time ttl from now,
// or 9999999999 for no expiry.
func fileExpiration(ctx context.Context, ttl time.Duration) int64 {
	secs := ttlSeconds(ttl)
	if secs == 0 {
		return fileForever
	}
	return min(now(ctx)+secs, fileForever)
}

func fileContents(exp int64, value []byte) []byte {
	b := make([]byte, 0, 10+len(value))
	e := strconv.FormatInt(exp, 10)
	for i := len(e); i < 10; i++ {
		b = append(b, '0')
	}
	b = append(b, e...)
	return append(b, value...)
}

// payload is a file's value and expiration.
type payload struct {
	value []byte
	exp   int64
}

// parse splits file contents; ok is false for a broken file.
func parse(contents []byte) (payload, bool) {
	if len(contents) < 10 {
		return payload{}, false
	}
	exp, err := strconv.ParseInt(string(contents[:10]), 10, 64)
	if err != nil {
		return payload{}, false
	}
	return payload{value: contents[10:], exp: exp}, true
}

func (s *File) ensureDir(path string) error {
	return os.MkdirAll(filepath.Dir(path), 0o755) //nolint:gosec // the source framework's 0777 less the usual umask
}

// read returns the live payload at key; an expired or broken file is
// removed.
func (s *File) read(ctx context.Context, key string) (payload, bool, error) {
	f, err := os.Open(s.Path(key))
	if errors.Is(err, fs.ErrNotExist) {
		return payload{}, false, nil
	}
	if err != nil {
		return payload{}, false, err
	}
	if err := lockFile(f, false); err != nil {
		_ = f.Close()
		return payload{}, false, err
	}
	contents, err := io.ReadAll(f)
	_ = unlockFile(f)
	_ = f.Close()
	if err != nil {
		return payload{}, false, err
	}
	p, ok := parse(contents)
	if !ok || now(ctx) >= p.exp {
		_, err := s.Forget(ctx, key)
		return payload{}, false, err
	}
	return p, true, nil
}

// write replaces the file of key under an exclusive lock.
func (s *File) write(key string, contents []byte) error {
	path := s.Path(key)
	if err := s.ensureDir(path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, s.opts.Permission)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := lockFile(f, true); err != nil {
		return err
	}
	defer func() { _ = unlockFile(f) }()
	return rewrite(f, contents)
}

func rewrite(f *os.File, contents []byte) error {
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.WriteAt(contents, 0); err != nil {
		return err
	}
	return nil
}

// update runs fn on the current contents of key's file under an
// exclusive lock; fn returns the new contents, or nil to leave the file.
func (s *File) update(key string, fn func(contents []byte) []byte) error {
	path := s.Path(key)
	if err := s.ensureDir(path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, s.opts.Permission)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := lockFile(f, true); err != nil {
		return err
	}
	defer func() { _ = unlockFile(f) }()
	cur, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if next := fn(cur); next != nil {
		return rewrite(f, next)
	}
	return nil
}

// Get returns the value at key.
func (s *File) Get(ctx context.Context, key string) ([]byte, bool, error) {
	p, ok, err := s.read(ctx, key)
	return p.value, ok, err
}

// Many returns the values at keys.
func (s *File) Many(ctx context.Context, keys []string) (map[string][]byte, error) {
	return manyEach(ctx, s, keys)
}

// Put stores value at key.
func (s *File) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return s.write(key, fileContents(fileExpiration(ctx, ttl), value))
}

// PutMany stores values.
func (s *File) PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	return putManyEach(ctx, s, values, ttl)
}

// Forever stores value at key without expiry.
func (s *File) Forever(ctx context.Context, key string, value []byte) error {
	return s.Put(ctx, key, value, 0)
}

// Add stores value at key when its file is missing or expired, under the
// file's exclusive lock.
func (s *File) Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	added := false
	err := s.update(key, func(cur []byte) []byte {
		if p, ok := parse(cur); ok && now(ctx) < p.exp {
			return nil
		}
		added = true
		return fileContents(fileExpiration(ctx, ttl), value)
	})
	return added, err
}

// Increment adds by to the integer at key, keeping its expiration.
func (s *File) Increment(ctx context.Context, key string, by int64) (int64, error) {
	var (
		out    int64
		badErr error
	)
	err := s.update(key, func(cur []byte) []byte {
		exp := int64(fileForever)
		var n int64
		if p, ok := parse(cur); ok && now(ctx) < p.exp {
			v, ok := parseCounter(p.value)
			if !ok {
				badErr = ErrNotInteger
				return nil
			}
			n, exp = v, p.exp
		}
		out = n + by
		return fileContents(exp, formatCounter(out, s.opts.PHPValues))
	})
	if err == nil {
		err = badErr
	}
	return out, err
}

// Decrement subtracts by from the integer at key.
func (s *File) Decrement(ctx context.Context, key string, by int64) (int64, error) {
	return s.Increment(ctx, key, -by)
}

// Touch sets a new ttl on a live key.
func (s *File) Touch(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if _, err := os.Stat(s.Path(key)); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	touched := false
	err := s.update(key, func(cur []byte) []byte {
		p, ok := parse(cur)
		if !ok || now(ctx) >= p.exp {
			return nil
		}
		touched = true
		return fileContents(fileExpiration(ctx, ttl), p.value)
	})
	return touched, err
}

// Forget removes key's file, and the flexible creation time of key with
// it, as the source does.
func (s *File) Forget(_ context.Context, key string) (bool, error) {
	err := os.Remove(s.Path(key))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := os.Remove(s.Path(FlexibleCreatedKeyPrefix + key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return true, err
	}
	return true, nil
}

// Flush removes every directory of the cache directory (files directly in
// it stay, as in the source).
func (s *File) Flush(context.Context) error { return flushDirs(s.opts.Path) }

func flushDirs(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// FlushLocks removes every lock; it fails with ErrLocksShared without a
// separate lock directory.
func (s *File) FlushLocks(context.Context) error {
	if !s.HasSeparateLockStore() {
		return ErrLocksShared
	}
	return flushDirs(s.locks.opts.Path)
}

// HasSeparateLockStore reports whether locks have their own directory.
func (s *File) HasSeparateLockStore() bool { return s.locks != s }

// Lock returns a lock on name: the source framework's FileLock, a file
// "file-store-lock:{name}" in the lock directory holding the owner.
func (s *File) Lock(name string, ttl time.Duration, owner ...string) Lock {
	o := ""
	if len(owner) > 0 {
		o = owner[0]
	}
	return NewLock(fileLocks{s.locks}, "file-store-lock:"+name, ttl, o)
}

// RestoreLock returns the lock on name for owner.
func (s *File) RestoreLock(name, owner string) Lock { return s.Lock(name, 0, owner) }

// fileLocks is the source framework's FileLock (a CacheLock over the lock
// directory's store). Owners are written serialized as PHP strings, as
// the source does, so lock files are shared with PHP applications.
type fileLocks struct{ s *File }

func phpString(s string) []byte {
	return []byte("s:" + strconv.Itoa(len(s)) + `:"` + s + `";`)
}

func unPHPString(b []byte) string {
	// s:N:"...";
	if i := bytes.IndexByte(b, '"'); i >= 0 && bytes.HasPrefix(b, []byte("s:")) && bytes.HasSuffix(b, []byte(`";`)) && len(b) >= i+3 {
		return string(b[i+1 : len(b)-2])
	}
	return string(b)
}

func (d fileLocks) Acquire(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	return d.s.Add(ctx, name, phpString(owner), ttl)
}

func (d fileLocks) Release(ctx context.Context, name, owner string) (bool, error) {
	cur, ok, err := d.CurrentOwner(ctx, name)
	if err != nil || !ok || cur != owner {
		return false, err
	}
	return d.s.Forget(ctx, name)
}

func (d fileLocks) ForceRelease(ctx context.Context, name string) error {
	_, err := d.s.Forget(ctx, name)
	return err
}

func (d fileLocks) CurrentOwner(ctx context.Context, name string) (string, bool, error) {
	v, ok, err := d.s.Get(ctx, name)
	if err != nil || !ok {
		return "", false, err
	}
	return unPHPString(v), true, nil
}

// Refresh is the source's refreshIfOwned.
func (d fileLocks) Refresh(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	if _, err := os.Stat(d.s.Path(name)); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	refreshed := false
	err := d.s.update(name, func(cur []byte) []byte {
		p, ok := parse(cur)
		if !ok || now(ctx) >= p.exp || unPHPString(p.value) != owner {
			return nil
		}
		refreshed = true
		return fileContents(fileExpiration(ctx, ttl), phpString(owner))
	})
	return refreshed, err
}
