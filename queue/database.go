package queue

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// DatabaseOptions configure a database queue: the source framework's
// database queue connection keys.
type DatabaseOptions struct {
	// Connection is the database connection ("" for the default).
	Connection string
	// Table is the jobs table ("jobs" by default).
	Table string
	// RetryAfter is how long a reserved job may run before it is handed
	// out again (retry_after, 60 seconds by default). The same fallback
	// applies to a configured connection without the key, as in the
	// source framework; the framework's default configuration sets 90.
	RetryAfter time.Duration
	// Now is the clock (time.Now when nil).
	Now func() time.Time
}

// DatabaseDriver is the source framework's DatabaseQueue: jobs are rows
// of the jobs table (Columns builds it), reserved inside a transaction
// that locks the row it picks; on Postgres, MySQL 8, MariaDB 10.6 and SQL
// Server the lock skips the rows other workers hold.
type DatabaseDriver struct {
	db   DBResolver
	opts DatabaseOptions

	lockOnce sync.Once
	lock     any
}

// NewDatabaseDriver returns a database queue.
func NewDatabaseDriver(db DBResolver, o DatabaseOptions) *DatabaseDriver {
	if o.Table == "" {
		o.Table = "jobs"
	}
	if o.RetryAfter == 0 {
		o.RetryAfter = 60 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &DatabaseDriver{db: db, opts: o}
}

// DatabaseDriverFactory builds "database" drivers from their configuration
// (connection, table, queue, retry_after) on the connections of db.
func DatabaseDriverFactory(db func() DBResolver) DriverFactory {
	return func(c DriverConfig) (Driver, error) {
		r := db()
		if r == nil {
			return nil, fmt.Errorf("queue: the [%s] connection needs a database", c.Name)
		}
		return NewDatabaseDriver(r, DatabaseOptions{
			Connection: c.String("connection", ""),
			Table:      c.String("table", "jobs"),
			RetryAfter: time.Duration(c.Int("retry_after", 60)) * time.Second,
			Now:        c.Manager.clock,
		}), nil
	}
}

// Columns builds the jobs table, the source framework's jobs migration
// stub.
func Columns(t *schema.Blueprint) {
	t.BigIncrements("id")
	t.String("queue").Index()
	t.LongText("payload")
	t.UnsignedSmallInteger("attempts")
	t.UnsignedInteger("reserved_at").Nullable()
	t.UnsignedInteger("available_at")
	t.UnsignedInteger("created_at")
}

func (d *DatabaseDriver) conn() (*database.Connection, error) {
	if d.opts.Connection == "" {
		return d.db.Connection()
	}
	return d.db.Connection(d.opts.Connection)
}

func (d *DatabaseDriver) table() (*query.Builder, *database.Connection, error) {
	c, err := d.conn()
	if err != nil {
		return nil, nil, err
	}
	return query.Table(c, d.opts.Table).UseWriteConnection(), c, nil
}

func (d *DatabaseDriver) now() int64 { return d.opts.Now().Unix() }

func (d *DatabaseDriver) record(queue string, payload []byte, delay time.Duration, attempts int64) map[string]any {
	return map[string]any{
		"queue":        queue,
		"attempts":     attempts,
		"reserved_at":  nil,
		"available_at": d.opts.Now().Add(delay).Unix(),
		"created_at":   d.now(),
		"payload":      string(payload),
	}
}

// Push inserts payload, available after delay.
func (d *DatabaseDriver) Push(ctx context.Context, queue string, payload []byte, delay time.Duration) (string, error) {
	return d.insert(ctx, queue, payload, delay, 0)
}

func (d *DatabaseDriver) insert(ctx context.Context, queue string, payload []byte, delay time.Duration, attempts int64) (string, error) {
	q, _, err := d.table()
	if err != nil {
		return "", err
	}
	// A busy or locked database did not insert the row: the insert is
	// tried again, as pops, deletes and releases are. SQLite in WAL mode
	// reports a write that lost the race to another writer as busy at
	// once, without waiting for busy_timeout.
	var id int64
	for attempt := 1; ; attempt++ {
		id, err = q.Clone().InsertGetID(ctx, d.record(queue, payload, delay, attempts))
		if err == nil || attempt >= txAttempts || !database.IsConcurrencyError(err) || ctx.Err() != nil {
			break
		}
		time.Sleep(time.Duration(attempt) * 10 * time.Millisecond)
	}
	if err != nil {
		return "", fmt.Errorf("queue: database push: %w", err)
	}
	return strconv.FormatInt(id, 10), nil
}

// lockForPopping is the source framework's getLockForPopping: a lock that
// skips locked rows where the database has one, a plain lock otherwise.
func (d *DatabaseDriver) lockForPopping(c *database.Connection) any {
	d.lockOnce.Do(func() {
		driver, version := c.DriverName(), ""
		// Only MySQL, MariaDB, Vitess and PostgreSQL pick their lock by
		// version. Reading it takes a pooled connection, which on an
		// in-memory SQLite database (one connection) may be held by a
		// transaction: the read would wait for it, in vain.
		if driver != "sqlite" && driver != "sqlsrv" {
			version = c.ServerVersion()
		}
		d.lock = popLock(driver, version)
	})
	return d.lock
}

func popLock(driver, version string) any {
	switch {
	case strings.Contains(version, "MariaDB"):
		driver = "mariadb"
		version = strings.TrimPrefix(version, "5.5.5-")
		version, _, _ = strings.Cut(version, "-")
	case strings.Contains(version, "vitess"), strings.Contains(version, "PlanetScale"):
		driver = "vitess"
		version, _, _ = strings.Cut(version, "-")
	}
	switch {
	case driver == "mysql" && versionAtLeast(version, "8.0.1"),
		driver == "mariadb" && versionAtLeast(version, "10.6.0"),
		driver == "pgsql" && versionAtLeast(version, "9.5"),
		driver == "vitess" && versionAtLeast(version, "19.0"):
		return "FOR UPDATE SKIP LOCKED"
	case driver == "sqlsrv":
		return "with(rowlock,updlock,readpast)"
	}
	return true
}

// versionAtLeast compares dotted versions numerically ("8.4.3" >= "8.0.1").
func versionAtLeast(v, least string) bool {
	a, b := strings.Split(v, "."), strings.Split(least, ".")
	for i := 0; i < len(a) || i < len(b); i++ {
		x, y := versionPart(a, i), versionPart(b, i)
		if x != y {
			return x > y
		}
	}
	return true
}

func versionPart(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	p := parts[i]
	end := 0
	for end < len(p) && p[end] >= '0' && p[end] <= '9' {
		end++
	}
	n, _ := strconv.Atoi(p[:end])
	return n
}

// Pop reserves the oldest job of queue that is available, or reserved
// longer than retry_after ago.
func (d *DatabaseDriver) Pop(ctx context.Context, queue string) (RawJob, error) {
	q, c, err := d.table()
	if err != nil {
		return nil, err
	}
	var job *dbJob
	err = c.Transaction(ctx, func(ctx context.Context) error {
		now := d.now()
		expiration := d.opts.Now().Add(-d.opts.RetryAfter).Unix()
		rec, ok, err := q.Clone().
			Lock(d.lockForPopping(c)).
			Where("queue", queue).
			Where(func(q *query.Builder) {
				q.Where(func(q *query.Builder) {
					q.WhereNull("reserved_at").Where("available_at", "<=", now)
				})
				q.OrWhere(func(q *query.Builder) {
					q.Where("reserved_at", "<=", expiration)
				})
			}).
			OrderBy("id", "asc").
			First(ctx)
		if err != nil || !ok {
			return err
		}
		j := &dbJob{d: d, queue: queue, id: toInt64(rec.Value("id")), attempts: toInt64(rec.Value("attempts")) + 1, payload: toBytes(rec.Value("payload"))}
		// The source framework's markJobAsReserved; the attempts condition
		// keeps a database without row locks (SQLite) from handing the
		// same reservation out twice.
		n, err := q.Clone().Where("id", j.id).Where("attempts", j.attempts-1).
			Update(ctx, map[string]any{"reserved_at": now, "attempts": j.attempts})
		if err != nil || n == 0 {
			return err
		}
		job = j
		return nil
	}, txAttempts)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil //nolint:nilerr // a pop cut short by its ctx finds no job
		}
		return nil, fmt.Errorf("queue: database pop: %w", err)
	}
	if job == nil {
		return nil, nil
	}
	return job, nil
}

// Size counts the jobs of queue.
func (d *DatabaseDriver) Size(ctx context.Context, queue string) (int64, error) {
	q, _, err := d.table()
	if err != nil {
		return 0, err
	}
	return q.Where("queue", queue).Count(ctx)
}

// PendingSize counts the jobs of queue that are available.
func (d *DatabaseDriver) PendingSize(ctx context.Context, queue string) (int64, error) {
	q, _, err := d.table()
	if err != nil {
		return 0, err
	}
	return q.Where("queue", queue).WhereNull("reserved_at").Where("available_at", "<=", d.now()).Count(ctx)
}

// DelayedSize counts the jobs of queue that are not available yet.
func (d *DatabaseDriver) DelayedSize(ctx context.Context, queue string) (int64, error) {
	q, _, err := d.table()
	if err != nil {
		return 0, err
	}
	return q.Where("queue", queue).WhereNull("reserved_at").Where("available_at", ">", d.now()).Count(ctx)
}

// ReservedSize counts the jobs of queue that are reserved.
func (d *DatabaseDriver) ReservedSize(ctx context.Context, queue string) (int64, error) {
	q, _, err := d.table()
	if err != nil {
		return 0, err
	}
	return q.Where("queue", queue).WhereNotNull("reserved_at").Count(ctx)
}

// OldestPending returns the available_at of the oldest available job,
// the source framework's creationTimeOfOldestPendingJob.
func (d *DatabaseDriver) OldestPending(ctx context.Context, queue string) (time.Time, bool, error) {
	q, _, err := d.table()
	if err != nil {
		return time.Time{}, false, err
	}
	rec, ok, err := q.Where("queue", queue).WhereNull("reserved_at").Where("available_at", "<=", d.now()).
		OrderBy("available_at", "asc").First(ctx, "available_at")
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return time.Unix(toInt64(rec.Value("available_at")), 0), true, nil
}

// Clear deletes the jobs of queue.
func (d *DatabaseDriver) Clear(ctx context.Context, queue string) (int64, error) {
	q, _, err := d.table()
	if err != nil {
		return 0, err
	}
	return q.Where("queue", queue).Delete(ctx)
}

// txAttempts is how often a pop, delete or release transaction runs when
// it fails on a deadlock or a busy database (the source runs it once):
// they are safe to repeat, and SQLite reports concurrent writers as busy.
const txAttempts = 3

// dbJob is a reserved row.
type dbJob struct {
	d        *DatabaseDriver
	queue    string
	id       int64
	attempts int64
	payload  []byte
}

func (j *dbJob) ID() string    { return strconv.FormatInt(j.id, 10) }
func (j *dbJob) Body() []byte  { return j.payload }
func (j *dbJob) Attempts() int { return int(j.attempts) }

// deleteRow deletes the row if it is still there, the source framework's
// deleteReserved.
func (j *dbJob) deleteRow(ctx context.Context, q *query.Builder) error {
	_, ok, err := q.Clone().LockForUpdate().Where("id", j.id).First(ctx, "id")
	if err != nil || !ok {
		return err
	}
	_, err = q.Clone().Where("id", j.id).Delete(ctx)
	return err
}

func (j *dbJob) Delete(ctx context.Context) error {
	q, c, err := j.d.table()
	if err != nil {
		return err
	}
	if err := c.Transaction(ctx, func(ctx context.Context) error { return j.deleteRow(ctx, q) }, txAttempts); err != nil {
		return fmt.Errorf("queue: database delete: %w", err)
	}
	return nil
}

// Release deletes the row and inserts the job again, available after
// delay, with its attempts: the source framework's deleteAndRelease.
func (j *dbJob) Release(ctx context.Context, delay time.Duration) error {
	q, c, err := j.d.table()
	if err != nil {
		return err
	}
	err = c.Transaction(ctx, func(ctx context.Context) error {
		if err := j.deleteRow(ctx, q); err != nil {
			return err
		}
		_, err := q.Clone().InsertGetID(ctx, j.d.record(j.queue, j.payload, delay, j.attempts))
		return err
	}, txAttempts)
	if err != nil {
		return fmt.Errorf("queue: database release: %w", err)
	}
	return nil
}

func toInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case int32:
		return int64(x)
	case int16:
		return int64(x)
	case uint64:
		return int64(x) //nolint:gosec // ids and counters fit
	case uint32:
		return int64(x)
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

func toBytes(v any) []byte {
	switch x := v.(type) {
	case []byte:
		return append([]byte(nil), x...)
	case string:
		return []byte(x)
	}
	return nil
}
