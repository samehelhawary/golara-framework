package session

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/arr"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/str"
)

// IDLength is the length of session IDs and CSRF tokens.
const IDLength = 40

// Store is one request's session. It is not safe for concurrent use: a
// request owns its Store.
type Store struct {
	id      string
	name    string
	handler Handler
	attrs   map[string]any
	started bool
	enc     *crypt.Encrypter
	ctx     context.Context
}

var _ http.Session = (*Store)(nil)

// NewStore returns a Store named name (the cookie name) backed by handler.
// An invalid or empty id is replaced by a fresh random ID.
func NewStore(name string, handler Handler, id string) *Store {
	s := &Store{name: name, handler: handler, attrs: map[string]any{}, ctx: context.Background()}
	s.SetID(id)
	return s
}

// NewEncryptedStore returns a Store whose stored payload is encrypted with
// enc, the equivalent of the source framework's EncryptedStore.
func NewEncryptedStore(name string, handler Handler, enc *crypt.Encrypter, id string) *Store {
	s := NewStore(name, handler, id)
	s.enc = enc
	return s
}

// Start loads the session data from the handler and makes sure a CSRF token
// exists. ctx is kept for handler calls made later by Regenerate and
// Invalidate.
func (s *Store) Start(ctx context.Context) error {
	s.ctx = ctx
	data, err := s.readFromHandler(ctx)
	if err != nil {
		return err
	}
	maps.Copy(s.attrs, data)
	if !s.Has("_token") {
		s.RegenerateToken()
	}
	s.started = true
	return nil
}

func (s *Store) readFromHandler(ctx context.Context) (map[string]any, error) {
	raw, err := s.handler.Read(ctx, s.id)
	if err != nil {
		return nil, fmt.Errorf("session: read: %w", err)
	}
	if len(raw) == 0 {
		return nil, nil
	}
	if s.enc != nil {
		dec, err := s.enc.Decrypt(string(raw))
		if err != nil {
			// As in the source, an undecryptable payload is an empty session.
			return nil, nil
		}
		raw = dec
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, nil
	}
	return data, nil
}

// Save ages the flash data and writes the session to the handler.
func (s *Store) Save(ctx context.Context) error {
	s.AgeFlashData()
	payload, err := json.Marshal(s.attrs)
	if err != nil {
		return fmt.Errorf("session: encode: %w", err)
	}
	if s.enc != nil {
		enc, err := s.enc.Encrypt(payload)
		if err != nil {
			return fmt.Errorf("session: encrypt: %w", err)
		}
		payload = []byte(enc)
	}
	if err := s.handler.Write(ctx, s.id, payload); err != nil {
		return fmt.Errorf("session: write: %w", err)
	}
	s.started = false
	return nil
}

// AgeFlashData removes the data flashed for the previous request and marks
// this request's flash data as old.
func (s *Store) AgeFlashData() {
	s.Forget(s.stringList("_flash.old")...)
	s.Put("_flash.old", toAnyList(s.stringList("_flash.new")))
	s.Put("_flash.new", []any{})
}

// ID returns the session ID.
func (s *Store) ID() string { return s.id }

// SetID sets the session ID; an invalid ID is replaced by a new random one.
func (s *Store) SetID(id string) {
	if IsValidID(id) {
		s.id = id
		return
	}
	s.id = str.Random(IDLength)
}

// IsValidID reports whether id is a well-formed session ID: 40 ASCII
// letters and digits.
func IsValidID(id string) bool {
	if len(id) != IDLength {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// Name returns the session name (the cookie name).
func (s *Store) Name() string { return s.name }

// SetName sets the session name.
func (s *Store) SetName(name string) { s.name = name }

// IsStarted reports whether Start has run and Save has not.
func (s *Store) IsStarted() bool { return s.started }

// Handler returns the storage handler.
func (s *Store) Handler() Handler { return s.handler }

// SetHandler replaces the storage handler.
func (s *Store) SetHandler(h Handler) { s.handler = h }

// Get returns the value at the dotted key.
func (s *Store) Get(key string) (any, bool) { return arr.Get(s.attrs, key) }

// GetOr returns the value at key, or def when it is missing or nil.
func (s *Store) GetOr(key string, def any) any {
	if v, ok := s.Get(key); ok && v != nil {
		return v
	}
	return def
}

// Put stores value at the dotted key.
func (s *Store) Put(key string, value any) { arr.Set(s.attrs, key, value) }

// PutMany stores several values.
func (s *Store) PutMany(values map[string]any) {
	for k, v := range values {
		s.Put(k, v)
	}
}

// Replace is PutMany, under the source framework's name.
func (s *Store) Replace(values map[string]any) { s.PutMany(values) }

// Has reports whether key is present and not nil.
func (s *Store) Has(key string) bool {
	v, ok := s.Get(key)
	return ok && v != nil
}

// HasAll reports whether every key is present and not nil.
func (s *Store) HasAll(keys ...string) bool {
	for _, k := range keys {
		if !s.Has(k) {
			return false
		}
	}
	return true
}

// HasAny reports whether at least one key is present and not nil.
func (s *Store) HasAny(keys ...string) bool {
	return slices.ContainsFunc(keys, s.Has)
}

// Exists reports whether every key is present, even with a nil value.
func (s *Store) Exists(keys ...string) bool {
	for _, k := range keys {
		if _, ok := s.Get(k); !ok {
			return false
		}
	}
	return true
}

// Missing reports whether any key is absent.
func (s *Store) Missing(keys ...string) bool { return !s.Exists(keys...) }

// Only returns the top-level or dotted keys given.
func (s *Store) Only(keys ...string) map[string]any { return arr.Only(s.attrs, keys...) }

// Except returns all data except the given keys.
func (s *Store) Except(keys ...string) map[string]any { return arr.Except(s.attrs, keys...) }

// All returns a copy of the session data (top-level copy).
func (s *Store) All() map[string]any { return maps.Clone(s.attrs) }

// Pull returns the value at key and removes it.
func (s *Store) Pull(key string) (any, bool) { return arr.Pull(s.attrs, key) }

// Remove is Pull without the found flag.
func (s *Store) Remove(key string) any {
	v, _ := s.Pull(key)
	return v
}

// Forget removes keys.
func (s *Store) Forget(keys ...string) { arr.Forget(s.attrs, keys...) }

// Flush removes all data.
func (s *Store) Flush() { s.attrs = map[string]any{} }

// Increment adds amount (default 1) to the number at key and returns it.
func (s *Store) Increment(key string, amount ...float64) float64 {
	by := 1.0
	if len(amount) > 0 {
		by = amount[0]
	}
	v := toFloat(s.GetOr(key, 0.0)) + by
	s.Put(key, v)
	return v
}

// Decrement subtracts amount (default 1) from the number at key.
func (s *Store) Decrement(key string, amount ...float64) float64 {
	by := 1.0
	if len(amount) > 0 {
		by = amount[0]
	}
	return s.Increment(key, -by)
}

// Push appends value to the list at key.
func (s *Store) Push(key string, value any) {
	list, _ := s.GetOr(key, []any{}).([]any)
	s.Put(key, append(slices.Clone(list), value))
}

// Remember returns the value at key, or stores and returns fn() when it is
// missing or nil.
func (s *Store) Remember(key string, fn func() any) any {
	if v, ok := s.Get(key); ok && v != nil {
		return v
	}
	v := fn()
	s.Put(key, v)
	return v
}

// Flash stores a value for the next request only.
func (s *Store) Flash(key string, value any) {
	s.Put(key, value)
	s.Push("_flash.new", key)
	s.removeFromOldFlashData(key)
}

// Now stores a value for the current request only.
func (s *Store) Now(key string, value any) {
	s.Put(key, value)
	s.Push("_flash.old", key)
}

// Reflash keeps all of the current flash data for another request.
func (s *Store) Reflash() {
	s.mergeNewFlashes(s.stringList("_flash.old"))
	s.Put("_flash.old", []any{})
}

// Keep keeps the given flash keys for another request.
func (s *Store) Keep(keys ...string) {
	s.mergeNewFlashes(keys)
	s.removeFromOldFlashData(keys...)
}

func (s *Store) mergeNewFlashes(keys []string) {
	merged := s.stringList("_flash.new")
	for _, k := range keys {
		if !slices.Contains(merged, k) {
			merged = append(merged, k)
		}
	}
	s.Put("_flash.new", toAnyList(merged))
}

func (s *Store) removeFromOldFlashData(keys ...string) {
	old := s.stringList("_flash.old")
	old = slices.DeleteFunc(old, func(k string) bool { return slices.Contains(keys, k) })
	s.Put("_flash.old", toAnyList(old))
}

// FlashInput flashes the request input, for OldInput on the next request.
func (s *Store) FlashInput(input map[string]any) { s.Flash("_old_input", input) }

// OldInput returns the flashed input at the dotted key.
func (s *Store) OldInput(key string) (any, bool) {
	old, ok := s.Get("_old_input")
	if !ok || old == nil {
		return nil, false
	}
	if key == "" {
		return old, true
	}
	return arr.Get(old, key)
}

// HasOldInput reports whether flashed input exists: any at all when key is
// empty, otherwise a non-nil value at key.
func (s *Store) HasOldInput(key string) bool {
	v, ok := s.OldInput(key)
	if key == "" {
		m, _ := v.(map[string]any)
		return ok && len(m) > 0
	}
	return ok && v != nil
}

// Token returns the CSRF token.
func (s *Store) Token() string {
	t, _ := s.GetOr("_token", "").(string)
	return t
}

// RegenerateToken replaces the CSRF token with a new random one.
func (s *Store) RegenerateToken() { s.Put("_token", str.Random(IDLength)) }

// Migrate gives the session a new ID, keeping its data and leaving the
// old record in the handler until it expires.
func (s *Store) Migrate() error {
	s.id = str.Random(IDLength)
	return nil
}

// MigrateAndDestroy is Migrate, removing the old record from the handler
// first (the source framework's migrate(true)).
func (s *Store) MigrateAndDestroy() error {
	if err := s.handler.Destroy(s.ctx, s.id); err != nil {
		return fmt.Errorf("session: destroy: %w", err)
	}
	return s.Migrate()
}

// Regenerate migrates the session to a new ID and regenerates the CSRF
// token. Call it after login to prevent session fixation.
func (s *Store) Regenerate() error {
	if err := s.Migrate(); err != nil {
		return err
	}
	s.RegenerateToken()
	return nil
}

// RegenerateAndDestroy is Regenerate, removing the old record from the
// handler first (the source framework's regenerate(true)).
func (s *Store) RegenerateAndDestroy() error {
	if err := s.MigrateAndDestroy(); err != nil {
		return err
	}
	s.RegenerateToken()
	return nil
}

// Invalidate removes all data and migrates to a new ID, destroying the old
// record.
func (s *Store) Invalidate() error {
	s.Flush()
	return s.MigrateAndDestroy()
}

// PreviousURL returns the URL recorded for the previous request.
func (s *Store) PreviousURL() string {
	u, _ := s.GetOr("_previous.url", "").(string)
	return u
}

// SetPreviousURL records the URL of the current request.
func (s *Store) SetPreviousURL(url string) { s.Put("_previous.url", url) }

// PreviousRoute returns the route name recorded for the previous request.
func (s *Store) PreviousRoute() string {
	r, _ := s.GetOr("_previous.route", "").(string)
	return r
}

// SetPreviousRoute records the route name of the current request.
func (s *Store) SetPreviousRoute(name string) { s.Put("_previous.route", name) }

// PasswordConfirmed records that the user just confirmed their password
// (auth.password_confirmed_at, Unix seconds).
func (s *Store) PasswordConfirmed() {
	s.Put("auth.password_confirmed_at", chrono.Now(s.ctx).Unix())
}

func (s *Store) stringList(key string) []string {
	v, _ := s.Get(key)
	var out []string
	switch l := v.(type) {
	case []any:
		for _, e := range l {
			if k, ok := e.(string); ok {
				out = append(out, k)
			}
		}
	case []string:
		out = append(out, l...)
	case map[string]any: // a PHP-style list that lost its order; keep the values
		keys := slices.Sorted(maps.Keys(l))
		for _, k := range keys {
			if sv, ok := l[k].(string); ok {
				out = append(out, sv)
			}
		}
	}
	return out
}

func toAnyList(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func toFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case int32:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return 0
}
