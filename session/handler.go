package session

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Handler stores session payloads. Implementations must be safe for
// concurrent use. Read returns an empty slice (not an error) for a missing
// or expired session. The current time comes from chrono.Now(ctx), so tests
// can control expiry with a fake clock.
type Handler interface {
	Read(ctx context.Context, id string) ([]byte, error)
	Write(ctx context.Context, id string, data []byte) error
	Destroy(ctx context.Context, id string) error
	// GC removes sessions older than maxLifetime and returns how many.
	GC(ctx context.Context, maxLifetime time.Duration) (int, error)
}

// ErrInvalidID is returned by handlers for an ID that is not safe to use as
// a storage key.
var ErrInvalidID = stderrors.New("session: invalid session id")

func safeID(id string) bool {
	if id == "" || len(id) > 255 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// FileHandler stores each session in a file named after its ID.
type FileHandler struct {
	dir      string
	lifetime time.Duration
}

// NewFileHandler returns a handler that stores sessions in dir. A session is
// readable for minutes after its last write. The directory is created on
// first write.
func NewFileHandler(dir string, minutes int) *FileHandler {
	return &FileHandler{dir: dir, lifetime: time.Duration(minutes) * time.Minute}
}

// Dir returns the storage directory.
func (h *FileHandler) Dir() string { return h.dir }

// Read returns the session file's contents when it was modified within the
// lifetime.
func (h *FileHandler) Read(ctx context.Context, id string) ([]byte, error) {
	if !safeID(id) {
		return nil, nil
	}
	path := filepath.Join(h.dir, id)
	info, err := os.Stat(path)
	if err != nil {
		if stderrors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if info.ModTime().Before(chrono.Now(ctx).Add(-h.lifetime).Truncate(time.Second)) {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if stderrors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// Write stores data atomically (a temporary file renamed into place) and
// sets the file's modification time to now, so expiry follows the session
// clock.
func (h *FileHandler) Write(ctx context.Context, id string, data []byte) error {
	if !safeID(id) {
		return ErrInvalidID
	}
	if err := os.MkdirAll(h.dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(h.dir, ".tmp-"+id+"-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	now := chrono.Now(ctx)
	_ = os.Chtimes(tmpName, now, now)
	if err := os.Rename(tmpName, filepath.Join(h.dir, id)); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// Destroy removes the session file. A missing file is not an error.
func (h *FileHandler) Destroy(_ context.Context, id string) error {
	if !safeID(id) {
		return nil
	}
	err := os.Remove(filepath.Join(h.dir, id))
	if stderrors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// GC removes session files (not dot files) last modified maxLifetime or
// more ago.
func (h *FileHandler) GC(ctx context.Context, maxLifetime time.Duration) (int, error) {
	entries, err := os.ReadDir(h.dir)
	if err != nil {
		if stderrors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	cutoff := chrono.Now(ctx).Add(-maxLifetime)
	deleted := 0
	var errs []error
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if !info.ModTime().After(cutoff) {
			if err := os.Remove(filepath.Join(h.dir, e.Name())); err != nil && !stderrors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
				continue
			}
			deleted++
		}
	}
	return deleted, stderrors.Join(errs...)
}

// MemoryHandler keeps sessions in process memory, the equivalent of the
// source framework's array driver. It is meant for tests and single-process
// development.
type MemoryHandler struct {
	mu       sync.Mutex
	lifetime time.Duration
	storage  map[string]memoryEntry
}

type memoryEntry struct {
	data []byte
	at   time.Time
}

// NewMemoryHandler returns a memory handler whose sessions expire minutes
// after their last write.
func NewMemoryHandler(minutes int) *MemoryHandler {
	return &MemoryHandler{lifetime: time.Duration(minutes) * time.Minute, storage: map[string]memoryEntry{}}
}

// Read returns the stored data when it is within the lifetime.
func (h *MemoryHandler) Read(ctx context.Context, id string) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e, ok := h.storage[id]
	if !ok || e.at.Before(chrono.Now(ctx).Add(-h.lifetime)) {
		return nil, nil
	}
	return append([]byte(nil), e.data...), nil
}

// Write stores a copy of data.
func (h *MemoryHandler) Write(ctx context.Context, id string, data []byte) error {
	h.mu.Lock()
	h.storage[id] = memoryEntry{data: append([]byte(nil), data...), at: chrono.Now(ctx)}
	h.mu.Unlock()
	return nil
}

// Destroy removes the session.
func (h *MemoryHandler) Destroy(_ context.Context, id string) error {
	h.mu.Lock()
	delete(h.storage, id)
	h.mu.Unlock()
	return nil
}

// GC removes sessions written more than maxLifetime ago.
func (h *MemoryHandler) GC(ctx context.Context, maxLifetime time.Duration) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	cutoff := chrono.Now(ctx).Add(-maxLifetime)
	n := 0
	for id, e := range h.storage {
		if e.at.Before(cutoff) {
			delete(h.storage, id)
			n++
		}
	}
	return n, nil
}

// Len returns the number of stored sessions.
func (h *MemoryHandler) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.storage)
}

// NullHandler stores nothing.
type NullHandler struct{}

// NewNullHandler returns a handler that stores nothing.
func NewNullHandler() NullHandler { return NullHandler{} }

// Read returns no data.
func (NullHandler) Read(context.Context, string) ([]byte, error) { return nil, nil }

// Write discards data.
func (NullHandler) Write(context.Context, string, []byte) error { return nil }

// Destroy does nothing.
func (NullHandler) Destroy(context.Context, string) error { return nil }

// GC does nothing.
func (NullHandler) GC(context.Context, time.Duration) (int, error) { return 0, nil }

// QueuedCookie is a response cookie the cookie handler wants set. Minutes
// is the cookie lifetime: 0 is a browser session cookie and a negative value
// deletes the cookie.
type QueuedCookie struct {
	Name    string
	Value   string
	Minutes int
}

// CookieHandler stores the session payload in a cookie named after the
// session ID. The shared handler returned by the Manager is a template; call
// ForRequest once per request. See the package documentation for the
// protocol.
type CookieHandler struct {
	minutes       int
	expireOnClose bool
	read          func(name string) (string, bool)

	mu     sync.Mutex
	queued []QueuedCookie
}

// NewCookieHandler returns a cookie handler template. minutes is the session
// lifetime; with expireOnClose the cookie is a browser session cookie.
func NewCookieHandler(minutes int, expireOnClose bool) *CookieHandler {
	return &CookieHandler{minutes: minutes, expireOnClose: expireOnClose}
}

// ForRequest returns a handler for one request. read returns a request
// cookie's (already decrypted) value, for example http.Ctx.Cookie.
func (h *CookieHandler) ForRequest(read func(name string) (string, bool)) *CookieHandler {
	return &CookieHandler{minutes: h.minutes, expireOnClose: h.expireOnClose, read: read}
}

type cookiePayload struct {
	Data    string `json:"data"`
	Expires int64  `json:"expires"`
}

// Read decodes the session cookie and returns its data when it has not
// expired.
func (h *CookieHandler) Read(ctx context.Context, id string) ([]byte, error) {
	if h.read == nil {
		return nil, nil
	}
	raw, ok := h.read(id)
	if !ok || raw == "" {
		return nil, nil
	}
	var p cookiePayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, nil
	}
	if chrono.Now(ctx).Unix() > p.Expires {
		return nil, nil
	}
	return []byte(p.Data), nil
}

// Write queues the session cookie.
func (h *CookieHandler) Write(ctx context.Context, id string, data []byte) error {
	v, err := json.Marshal(cookiePayload{
		Data:    string(data),
		Expires: chrono.Now(ctx).Add(time.Duration(h.minutes) * time.Minute).Unix(),
	})
	if err != nil {
		return fmt.Errorf("session: cookie payload: %w", err)
	}
	minutes := h.minutes
	if h.expireOnClose {
		minutes = 0
	}
	h.queue(QueuedCookie{Name: id, Value: string(v), Minutes: minutes})
	return nil
}

// Destroy queues a cookie that deletes the session cookie.
func (h *CookieHandler) Destroy(_ context.Context, id string) error {
	h.queue(QueuedCookie{Name: id, Minutes: -1})
	return nil
}

// GC does nothing: browsers expire cookies.
func (h *CookieHandler) GC(context.Context, time.Duration) (int, error) { return 0, nil }

// Queued returns the cookies to set on the response, in order.
func (h *CookieHandler) Queued() []QueuedCookie {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]QueuedCookie(nil), h.queued...)
}

func (h *CookieHandler) queue(q QueuedCookie) {
	h.mu.Lock()
	h.queued = append(h.queued, q)
	h.mu.Unlock()
}
