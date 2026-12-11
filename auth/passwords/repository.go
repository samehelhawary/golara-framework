package passwords

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/str"
)

// timeFormat is how creation times are stored, the source's Y-m-d H:i:s.
const timeFormat = time.DateTime

// NewToken returns a new plain reset token: the HMAC-SHA256 (hex) of 40
// random characters, keyed with key.
func NewToken(key []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(str.Random(40)))
	return hex.EncodeToString(m.Sum(nil))
}

// RepositoryOptions configure a token repository.
type RepositoryOptions struct {
	// Hasher hashes the stored tokens.
	Hasher auth.Hasher
	// HashKey keys the token generator (app.key, base64-decoded).
	HashKey []byte
	// Expire is how long a token is valid (60 minutes in the source
	// skeleton).
	Expire time.Duration
	// Throttle is the minimum time between two tokens for a user; zero
	// disables throttling.
	Throttle time.Duration
}

// DatabaseTokenRepository keeps tokens in a table (email, token,
// created_at), the source framework's DatabaseTokenRepository.
type DatabaseTokenRepository struct {
	db         auth.ConnectionResolver
	connection string
	table      string
	opts       RepositoryOptions
}

var _ TokenRepository = (*DatabaseTokenRepository)(nil)

// NewDatabaseTokenRepository returns a repository over table on the named
// connection ("" for the default).
func NewDatabaseTokenRepository(db auth.ConnectionResolver, connection, table string, opts RepositoryOptions) *DatabaseTokenRepository {
	return &DatabaseTokenRepository{db: db, connection: connection, table: table, opts: opts}
}

func (r *DatabaseTokenRepository) query() (*query.Builder, error) {
	var names []string
	if r.connection != "" {
		names = []string{r.connection}
	}
	conn, err := r.db.Connection(names...)
	if err != nil {
		return nil, err
	}
	return query.Table(conn, r.table).UseWriteConnection(), nil
}

// Create deletes the user's tokens and stores a new one.
func (r *DatabaseTokenRepository) Create(ctx context.Context, user CanResetPassword) (string, error) {
	if err := r.Delete(ctx, user); err != nil {
		return "", err
	}
	token := NewToken(r.opts.HashKey)
	hashed, err := r.opts.Hasher.Make(token)
	if err != nil {
		return "", err
	}
	q, err := r.query()
	if err != nil {
		return "", err
	}
	err = q.Insert(ctx, map[string]any{
		"email":      user.EmailForPasswordReset(),
		"token":      hashed,
		"created_at": chrono.Now(ctx).Format(timeFormat),
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func (r *DatabaseTokenRepository) record(ctx context.Context, user CanResetPassword) (hashed string, created time.Time, ok bool, err error) {
	q, err := r.query()
	if err != nil {
		return "", time.Time{}, false, err
	}
	rec, found, err := q.Where("email", user.EmailForPasswordReset()).First(ctx)
	if err != nil || !found {
		return "", time.Time{}, false, err
	}
	created, ok = parseTime(rec.Value("created_at"), chrono.Now(ctx).Location())
	return toString(rec.Value("token")), created, ok, nil
}

// Exists reports whether the token matches the user's unexpired one.
func (r *DatabaseTokenRepository) Exists(ctx context.Context, user CanResetPassword, token string) (bool, error) {
	hashed, created, ok, err := r.record(ctx, user)
	if err != nil || !ok {
		return false, err
	}
	return !expired(ctx, created, r.opts.Expire) && r.opts.Hasher.Check(token, hashed), nil
}

// RecentlyCreatedToken reports whether the user's token is within the
// throttle window.
func (r *DatabaseTokenRepository) RecentlyCreatedToken(ctx context.Context, user CanResetPassword) (bool, error) {
	_, created, ok, err := r.record(ctx, user)
	if err != nil || !ok {
		return false, err
	}
	return recentlyCreated(ctx, created, r.opts.Throttle), nil
}

// Delete removes the user's tokens.
func (r *DatabaseTokenRepository) Delete(ctx context.Context, user CanResetPassword) error {
	q, err := r.query()
	if err != nil {
		return err
	}
	_, err = q.Where("email", user.EmailForPasswordReset()).Delete(ctx)
	return err
}

// DeleteExpired removes the tokens older than the expiry.
func (r *DatabaseTokenRepository) DeleteExpired(ctx context.Context) error {
	q, err := r.query()
	if err != nil {
		return err
	}
	before := chrono.Now(ctx).Add(-r.opts.Expire).Format(timeFormat)
	_, err = q.Where("created_at", "<", before).Delete(ctx)
	return err
}

// CacheStore is the part of a cache repository the cache token repository
// uses; *cache.Repository implements it.
type CacheStore interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Put(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Forget(ctx context.Context, key string) (bool, error)
}

// CacheTokenRepository keeps tokens in the cache under the sha256 of the
// email, the source framework's CacheTokenRepository. Entries expire with
// the tokens, so DeleteExpired does nothing.
type CacheTokenRepository struct {
	cache CacheStore
	opts  RepositoryOptions
}

var _ TokenRepository = (*CacheTokenRepository)(nil)

// NewCacheTokenRepository returns a repository over the cache.
func NewCacheTokenRepository(cache CacheStore, opts RepositoryOptions) *CacheTokenRepository {
	return &CacheTokenRepository{cache: cache, opts: opts}
}

// CacheKey returns the cache key of the user's token.
func (r *CacheTokenRepository) CacheKey(user CanResetPassword) string {
	sum := sha256.Sum256([]byte(user.EmailForPasswordReset()))
	return hex.EncodeToString(sum[:])
}

// Create stores a new token for the user.
func (r *CacheTokenRepository) Create(ctx context.Context, user CanResetPassword) (string, error) {
	if err := r.Delete(ctx, user); err != nil {
		return "", err
	}
	token := NewToken(r.opts.HashKey)
	hashed, err := r.opts.Hasher.Make(token)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal([2]string{hashed, chrono.Now(ctx).Format(timeFormat)})
	if err != nil {
		return "", err
	}
	return token, r.cache.Put(ctx, r.CacheKey(user), b, r.opts.Expire)
}

func (r *CacheTokenRepository) record(ctx context.Context, user CanResetPassword) (string, time.Time, bool, error) {
	b, ok, err := r.cache.Get(ctx, r.CacheKey(user))
	if err != nil || !ok {
		return "", time.Time{}, false, err
	}
	var rec [2]string
	if json.Unmarshal(b, &rec) != nil || rec[0] == "" {
		return "", time.Time{}, false, nil
	}
	created, ok := parseTime(rec[1], chrono.Now(ctx).Location())
	return rec[0], created, ok, nil
}

// Exists reports whether the token matches the user's unexpired one.
func (r *CacheTokenRepository) Exists(ctx context.Context, user CanResetPassword, token string) (bool, error) {
	hashed, created, ok, err := r.record(ctx, user)
	if err != nil || !ok {
		return false, err
	}
	return !expired(ctx, created, r.opts.Expire) && r.opts.Hasher.Check(token, hashed), nil
}

// RecentlyCreatedToken reports whether the user's token is within the
// throttle window.
func (r *CacheTokenRepository) RecentlyCreatedToken(ctx context.Context, user CanResetPassword) (bool, error) {
	_, created, ok, err := r.record(ctx, user)
	if err != nil || !ok {
		return false, err
	}
	return recentlyCreated(ctx, created, r.opts.Throttle), nil
}

// Delete removes the user's token.
func (r *CacheTokenRepository) Delete(ctx context.Context, user CanResetPassword) error {
	_, err := r.cache.Forget(ctx, r.CacheKey(user))
	return err
}

// DeleteExpired does nothing: the cache expires the entries.
func (r *CacheTokenRepository) DeleteExpired(context.Context) error { return nil }

func expired(ctx context.Context, created time.Time, expire time.Duration) bool {
	return !created.Add(expire).After(chrono.Now(ctx))
}

func recentlyCreated(ctx context.Context, created time.Time, throttle time.Duration) bool {
	if throttle <= 0 {
		return false
	}
	return created.Add(throttle).After(chrono.Now(ctx))
}

// parseTime reads a created_at value: a time from the driver, or a
// Y-m-d H:i:s string in loc.
func parseTime(v any, loc *time.Location) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		return t, true
	case string, []byte:
		s := toString(t)
		for _, layout := range []string{timeFormat, time.RFC3339Nano, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02T15:04:05"} {
			if p, err := time.ParseInLocation(layout, s, loc); err == nil {
				return p, true
			}
		}
	}
	return time.Time{}, false
}

func toString(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case []byte:
		return string(s)
	}
	return ""
}
