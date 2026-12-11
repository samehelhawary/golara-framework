package cache

import (
	"context"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// DBResolver resolves database connections; *database.Manager is one.
type DBResolver interface {
	Connection(name ...string) (*database.Connection, error)
}

// DatabaseOptions configure a database store: the source framework's
// database cache store keys.
type DatabaseOptions struct {
	Connection     string // connection: "" for the default
	Table          string // table: "cache" by default
	LockConnection string // lock_connection: Connection by default
	LockTable      string // lock_table: "cache_locks" by default
	Prefix         string // the cache prefix, prepended to keys and lock names
	// LockLottery are the odds that acquiring a lock prunes expired locks
	// (lock_lottery): 2 in 100 by default; {0, 0} disables it.
	LockLottery [2]int
	// LockTimeout is how long a lock without a ttl is held (lock_timeout):
	// a day by default.
	LockTimeout time.Duration
	// PHPValues makes Increment write PHP's serialize() form "i:N;", as
	// the source framework's database store does, for a cache shared
	// with PHP applications (see PHPCodec).
	PHPValues bool
}

// foreverSeconds is the source framework's database forever: ten years.
const foreverSeconds = 315360000

// Database stores values in the cache table and locks in the cache_locks
// table, with the source framework's schemas (see Columns and
// LockColumns), so locks are shared with PHP applications using the same
// tables and prefix.
type Database struct {
	db   DBResolver
	opts DatabaseOptions
}

var (
	_ LockStore   = (*Database)(nil)
	_ LockFlusher = (*Database)(nil)
)

// NewDatabase returns a database store.
func NewDatabase(db DBResolver, opts DatabaseOptions) *Database {
	if opts.Table == "" {
		opts.Table = "cache"
	}
	if opts.LockTable == "" {
		opts.LockTable = "cache_locks"
	}
	if opts.LockConnection == "" {
		opts.LockConnection = opts.Connection
	}
	if opts.LockLottery == [2]int{} {
		opts.LockLottery = [2]int{2, 100}
	}
	if opts.LockTimeout <= 0 {
		opts.LockTimeout = 24 * time.Hour
	}
	return &Database{db: db, opts: opts}
}

// Columns defines the cache table, the source framework's cache
// migration:
//
//	s.Create(ctx, "cache", cache.Columns)
func Columns(t *schema.Blueprint) {
	t.String("key").Primary()
	t.MediumText("value")
	t.BigInteger("expiration").Index()
}

// LockColumns defines the cache_locks table.
func LockColumns(t *schema.Blueprint) {
	t.String("key").Primary()
	t.String("owner")
	t.BigInteger("expiration").Index()
}

func (s *Database) conn(name string) (*database.Connection, error) {
	if name == "" {
		return s.db.Connection()
	}
	return s.db.Connection(name)
}

func (s *Database) table() (*query.Builder, *database.Connection, error) {
	c, err := s.conn(s.opts.Connection)
	if err != nil {
		return nil, nil, err
	}
	return query.Table(c, s.opts.Table).UseWriteConnection(), c, nil
}

func now(ctx context.Context) int64 { return chrono.Now(ctx).Unix() }

// encodedPrefix marks values stored base64 encoded: text columns on
// Postgres and SQLite cannot hold NUL bytes.
const encodedPrefix = "base64:"

func encodeValue(driver string, v []byte) string {
	s := string(v)
	if (driver == "pgsql" || driver == "sqlite") && strings.ContainsRune(s, 0) || strings.HasPrefix(s, encodedPrefix) {
		return encodedPrefix + base64.StdEncoding.EncodeToString(v)
	}
	return s
}

func decodeValue(v any) ([]byte, error) {
	var s string
	switch x := v.(type) {
	case string:
		s = x
	case []byte:
		s = string(x)
	case nil:
		return nil, nil
	default:
		s = fmt.Sprint(x)
	}
	if rest, ok := strings.CutPrefix(s, encodedPrefix); ok {
		return base64.StdEncoding.DecodeString(rest)
	}
	return []byte(s), nil
}

func toInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case int32:
		return int64(x)
	case uint64:
		return int64(x) //nolint:gosec // expirations fit
	case float64:
		return int64(x)
	case []byte:
		n, _ := strconv.ParseInt(string(x), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}

func expiration(ctx context.Context, ttl time.Duration) int64 {
	if s := ttlSeconds(ttl); s > 0 {
		return now(ctx) + s
	}
	return now(ctx) + foreverSeconds
}

// Get returns the value at key; an expired row is deleted.
func (s *Database) Get(ctx context.Context, key string) ([]byte, bool, error) {
	q, _, err := s.table()
	if err != nil {
		return nil, false, err
	}
	k := s.opts.Prefix + key
	rec, ok, err := q.Clone().Where("key", k).First(ctx)
	if err != nil || !ok {
		return nil, false, err
	}
	if toInt64(rec.Value("expiration")) <= now(ctx) {
		// forgetIfExpired: the flexible creation time goes too.
		_, err := q.Clone().WhereIn("key", []any{k, s.opts.Prefix + FlexibleCreatedKeyPrefix + key}).Where("expiration", "<=", now(ctx)).Delete(ctx)
		return nil, false, err
	}
	v, err := decodeValue(rec.Value("value"))
	if err != nil {
		return nil, false, err
	}
	return v, true, nil
}

// Many returns the values at keys in one query; expired rows are
// deleted.
func (s *Database) Many(ctx context.Context, keys []string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	q, _, err := s.table()
	if err != nil {
		return nil, err
	}
	full := make([]any, len(keys))
	byFull := make(map[string]string, len(keys))
	for i, k := range keys {
		full[i] = s.opts.Prefix + k
		byFull[s.opts.Prefix+k] = k
	}
	recs, err := q.Clone().WhereIn("key", full).Get(ctx)
	if err != nil {
		return nil, err
	}
	var expired []any
	t := now(ctx)
	for _, rec := range recs {
		k, _ := decodeValue(rec.Value("key"))
		if toInt64(rec.Value("expiration")) <= t {
			expired = append(expired, string(k))
			continue
		}
		v, err := decodeValue(rec.Value("value"))
		if err != nil {
			return nil, err
		}
		if orig, ok := byFull[string(k)]; ok {
			out[orig] = v
		}
	}
	if len(expired) > 0 {
		if _, err := q.Clone().WhereIn("key", expired).Where("expiration", "<=", t).Delete(ctx); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// PutMany stores values in one upsert.
func (s *Database) PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	if len(values) == 0 {
		return nil
	}
	q, c, err := s.table()
	if err != nil {
		return err
	}
	exp := expiration(ctx, ttl)
	rows := make([]map[string]any, 0, len(values))
	for k, v := range values {
		rows = append(rows, map[string]any{"key": s.opts.Prefix + k, "value": encodeValue(c.DriverName(), v), "expiration": exp})
	}
	_, err = q.Upsert(ctx, rows, []string{"key"}, []any{"value", "expiration"})
	return err
}

// Forever stores value at key for the source's forever: ten years.
func (s *Database) Forever(ctx context.Context, key string, value []byte) error {
	return s.Put(ctx, key, value, 0)
}

// Decrement subtracts by from the integer at key.
func (s *Database) Decrement(ctx context.Context, key string, by int64) (int64, error) {
	return s.Increment(ctx, key, -by)
}

// Touch sets a new expiration on a live key.
func (s *Database) Touch(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	q, _, err := s.table()
	if err != nil {
		return false, err
	}
	n, err := q.Where("key", s.opts.Prefix+key).Where("expiration", ">", now(ctx)).
		Update(ctx, map[string]any{"expiration": expiration(ctx, ttl)})
	return n > 0, err
}

// Flush deletes every row of the cache table, whatever its prefix, as
// the source does.
func (s *Database) Flush(ctx context.Context) error {
	q, _, err := s.table()
	if err != nil {
		return err
	}
	_, err = q.Delete(ctx)
	return err
}

// FlushLocks deletes every row of the lock table; it fails with
// ErrLocksShared when locks use the cache table.
func (s *Database) FlushLocks(ctx context.Context) error {
	if !s.HasSeparateLockStore() {
		return ErrLocksShared
	}
	q, _, err := dbLocks{s}.table()
	if err != nil {
		return err
	}
	_, err = q.Delete(ctx)
	return err
}

// HasSeparateLockStore reports whether the lock table is not the cache
// table.
func (s *Database) HasSeparateLockStore() bool { return s.opts.LockTable != s.opts.Table }

// Put stores value at key.
func (s *Database) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	q, c, err := s.table()
	if err != nil {
		return err
	}
	row := map[string]any{"key": s.opts.Prefix + key, "value": encodeValue(c.DriverName(), value), "expiration": expiration(ctx, ttl)}
	_, err = q.Upsert(ctx, []map[string]any{row}, []string{"key"}, []any{"value", "expiration"})
	return err
}

// Add stores value at key when it is missing or expired.
func (s *Database) Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	if _, ok, err := s.Get(ctx, key); err != nil || ok {
		return false, err
	}
	q, c, err := s.table()
	if err != nil {
		return false, err
	}
	row := map[string]any{"key": s.opts.Prefix + key, "value": encodeValue(c.DriverName(), value), "expiration": expiration(ctx, ttl)}
	return insertIfMissing(ctx, q, c, row)
}

// insertIfMissing inserts row unless its key exists; SQL Server has no
// insert-or-ignore, so a duplicate key error means "exists" there.
func insertIfMissing(ctx context.Context, q *query.Builder, c *database.Connection, row map[string]any) (bool, error) {
	if c.DriverName() == "sqlsrv" {
		err := q.Clone().Insert(ctx, row)
		if err == nil {
			return true, nil
		}
		if database.IsUniqueConstraintViolation(err) {
			return false, nil
		}
		return false, err
	}
	n, err := q.Clone().InsertOrIgnore(ctx, row)
	return n > 0, err
}

// Forget removes key.
func (s *Database) Forget(ctx context.Context, key string) (bool, error) {
	q, _, err := s.table()
	if err != nil {
		return false, err
	}
	n, err := q.Clone().Where("key", s.opts.Prefix+key).Delete(ctx)
	if err != nil {
		return false, err
	}
	// The flexible creation time of key goes with it, as in the source.
	_, err = q.Clone().Where("key", s.opts.Prefix+FlexibleCreatedKeyPrefix+key).Delete(ctx)
	return n > 0, err
}

// Increment adds by to the integer at key, in a transaction that locks
// the row.
func (s *Database) Increment(ctx context.Context, key string, by int64) (int64, error) {
	q, c, err := s.table()
	if err != nil {
		return 0, err
	}
	k := s.opts.Prefix + key
	var out int64
	err = c.Transaction(ctx, func(ctx context.Context) error {
		rec, ok, err := q.Clone().Where("key", k).LockForUpdate().First(ctx)
		if err != nil {
			return err
		}
		if !ok || toInt64(rec.Value("expiration")) <= now(ctx) {
			if ok {
				if _, err := q.Clone().Where("key", k).Delete(ctx); err != nil {
					return err
				}
			}
			out = by
			return q.Clone().Insert(ctx, map[string]any{"key": k, "value": string(formatCounter(by, s.opts.PHPValues)), "expiration": now(ctx) + foreverSeconds})
		}
		v, err := decodeValue(rec.Value("value"))
		if err != nil {
			return err
		}
		cur, ok := parseCounter(v)
		if !ok {
			return ErrNotInteger
		}
		out = cur + by
		_, err = q.Clone().Where("key", k).Update(ctx, map[string]any{"value": string(formatCounter(out, s.opts.PHPValues))})
		return err
	})
	return out, err
}

// Lock returns a lock on name, kept in the lock table.
func (s *Database) Lock(name string, ttl time.Duration, owner ...string) Lock {
	o := ""
	if len(owner) > 0 {
		o = owner[0]
	}
	return NewLock(dbLocks{s}, s.opts.Prefix+name, ttl, o)
}

// RestoreLock returns the lock on name for owner.
func (s *Database) RestoreLock(name, owner string) Lock { return s.Lock(name, 0, owner) }

// dbLocks is the source framework's DatabaseLock.
type dbLocks struct{ s *Database }

func (d dbLocks) table() (*query.Builder, *database.Connection, error) {
	c, err := d.s.conn(d.s.opts.LockConnection)
	if err != nil {
		return nil, nil, err
	}
	return query.Table(c, d.s.opts.LockTable).UseWriteConnection(), c, nil
}

func (d dbLocks) expiresAt(ctx context.Context, ttl time.Duration) int64 {
	if s := ttlSeconds(ttl); s > 0 {
		return now(ctx) + s
	}
	return now(ctx) + int64(d.s.opts.LockTimeout/time.Second)
}

func (d dbLocks) Acquire(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	q, c, err := d.table()
	if err != nil {
		return false, err
	}
	exp := d.expiresAt(ctx, ttl)
	acquired, err := insertIfMissing(ctx, q, c, map[string]any{"key": name, "owner": owner, "expiration": exp})
	if err != nil {
		// A concurrency error inside a transaction must abort it; anywhere
		// else the lock is simply taken.
		if c.TransactionLevel(ctx) > 0 && database.IsConcurrencyError(err) {
			return false, err
		}
		acquired = false
	}
	if !acquired {
		n, err := q.Clone().Where("key", name).Where(func(w *query.Builder) {
			w.Where("owner", owner).OrWhere("expiration", "<=", now(ctx))
		}).Update(ctx, map[string]any{"owner": owner, "expiration": exp})
		if err != nil {
			return false, err
		}
		acquired = n >= 1
	}
	if l := d.s.opts.LockLottery; l[1] > 0 && rand.IntN(l[1])+1 <= l[0] { //nolint:gosec // a lottery, not a secret
		if err := d.prune(ctx, q, c); err != nil {
			return acquired, err
		}
	}
	return acquired, nil
}

// prune deletes expired locks.
func (d dbLocks) prune(ctx context.Context, q *query.Builder, c *database.Connection) error {
	_, err := q.Clone().Where("expiration", "<=", now(ctx)).Delete(ctx)
	if err != nil && database.IsConcurrencyError(err) && c.TransactionLevel(ctx) == 0 {
		return nil
	}
	return err
}

func (d dbLocks) Release(ctx context.Context, name, owner string) (bool, error) {
	q, c, err := d.table()
	if err != nil {
		return false, err
	}
	n, err := q.Where("key", name).Where("owner", owner).Delete(ctx)
	if err != nil {
		if database.IsConcurrencyError(err) && c.TransactionLevel(ctx) == 0 {
			return true, nil
		}
		return false, err
	}
	return n > 0, nil
}

func (d dbLocks) ForceRelease(ctx context.Context, name string) error {
	q, _, err := d.table()
	if err != nil {
		return err
	}
	_, err = q.Where("key", name).Delete(ctx)
	return err
}

func (d dbLocks) CurrentOwner(ctx context.Context, name string) (string, bool, error) {
	q, _, err := d.table()
	if err != nil {
		return "", false, err
	}
	rec, ok, err := q.Where("key", name).Where("expiration", ">", now(ctx)).First(ctx)
	if err != nil || !ok {
		return "", false, err
	}
	v, err := decodeValue(rec.Value("owner"))
	return string(v), err == nil, err
}

func (d dbLocks) Refresh(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	q, _, err := d.table()
	if err != nil {
		return false, err
	}
	n, err := q.Where("key", name).Where("owner", owner).Where("expiration", ">", now(ctx)).
		Update(ctx, map[string]any{"expiration": d.expiresAt(ctx, ttl)})
	return n >= 1, err
}

// PruneExpiredLocks deletes the expired locks.
func (s *Database) PruneExpiredLocks(ctx context.Context) error {
	d := dbLocks{s}
	q, c, err := d.table()
	if err != nil {
		return err
	}
	return d.prune(ctx, q, c)
}
