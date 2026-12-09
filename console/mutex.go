package console

import (
	"context"
	stderrors "errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Mutex guards isolated commands. Acquire returns ok false when the lock is
// held by another run. Call release when the command finishes.
//
// FileMutex is the default. A cache-backed mutex, for runs on several
// machines, arrives with the cache package.
type Mutex interface {
	Acquire(ctx context.Context, name string, ttl time.Duration) (release func(), ok bool, err error)
}

// FileMutex is a Mutex backed by lock files in Dir. A lock file is created
// exclusively and holds its expiry time; an expired lock is taken over.
// It only coordinates processes that share the directory.
type FileMutex struct {
	Dir string
	// Now returns the current time; tests may replace it. Default time.Now.
	Now func() time.Time
}

var unsafeLockChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func (m *FileMutex) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *FileMutex) path(name string) string {
	return filepath.Join(m.Dir, unsafeLockChars.ReplaceAllString(name, "-")+".lock")
}

// Acquire implements Mutex.
func (m *FileMutex) Acquire(_ context.Context, name string, ttl time.Duration) (func(), bool, error) {
	if ttl <= 0 {
		ttl = time.Hour
	}
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return nil, false, err
	}
	path := m.path(name)
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			expires := m.now().Add(ttl).UnixNano()
			_, werr := f.WriteString(strconv.FormatInt(expires, 10))
			cerr := f.Close()
			if werr != nil || cerr != nil {
				_ = os.Remove(path)
				return nil, false, stderrors.Join(werr, cerr)
			}
			return func() { _ = os.Remove(path) }, true, nil
		}
		if !stderrors.Is(err, fs.ErrExist) {
			return nil, false, err
		}
		if !m.expired(path) {
			return nil, false, nil
		}
		// The previous holder's lock has expired: take it over.
		if err := os.Remove(path); err != nil && !stderrors.Is(err, fs.ErrNotExist) {
			return nil, false, err
		}
	}
	return nil, false, nil
}

func (m *FileMutex) expired(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return stderrors.Is(err, fs.ErrNotExist)
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		// A lock file that cannot be read was probably being written; keep it.
		return false
	}
	return m.now().UnixNano() >= n
}

// Held reports whether a live lock exists for name.
func (m *FileMutex) Held(name string) bool {
	path := m.path(name)
	if _, err := os.Stat(path); err != nil {
		return false
	}
	return !m.expired(path)
}
