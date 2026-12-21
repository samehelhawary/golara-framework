package database

import (
	"context"
	"database/sql"
	"fmt"
	"iter"
	"sync"
	"sync/atomic"
	"time"
)

// executor is what both *sql.DB and *sql.Tx provide.
type executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Connection is a named database connection: a write pool, an optional read
// pool, the connection's hooks and its query log. It is safe for concurrent
// use. Transactions are carried by the context, not by the Connection.
type Connection struct {
	name   string
	driver string
	// rewrite converts ? placeholders to the driver's style, or is nil.
	rewrite func(string) string
	cfg     ConnectionConfig
	prefix  atomic.Pointer[string]

	mu     sync.Mutex
	writer *sql.DB
	reader *sql.DB
	opener func() (writer, reader *sql.DB, err error)

	hooksMu sync.Mutex
	hooks   atomic.Pointer[hooks]

	logging  atomic.Bool
	logMu    sync.Mutex
	queryLog []LoggedQuery

	durMu          sync.Mutex
	durHandlers    []*durationHandler
	hasDurHandlers atomic.Bool
	totalDuration  atomic.Int64

	// version caches ServerVersion.
	version atomic.Pointer[string]
}

// Open returns a connection for cfg using the registered connector of its
// driver. The pools are opened lazily, on the first query.
func Open(cfg ConnectionConfig) (*Connection, error) {
	if _, err := connectorFor(cfg.Driver); err != nil {
		return nil, err
	}
	c := newConnection(cfg)
	c.opener = func() (*sql.DB, *sql.DB, error) {
		writes := cfg.Write
		if len(writes) == 0 {
			writes = []ConnectionConfig{cfg}
		}
		w, err := openPool(writes)
		if err != nil {
			return nil, nil, err
		}
		if len(cfg.Read) == 0 {
			return w, w, nil
		}
		r, err := openPool(cfg.Read)
		if err != nil {
			_ = w.Close()
			return nil, nil, err
		}
		return w, r, nil
	}
	return c, nil
}

// NewConnection returns a connection over existing pools. reader may be nil
// to read from writer. Use it from a Manager.Extend factory or in tests;
// Disconnect closes the pools and the connection cannot reopen them.
func NewConnection(cfg ConnectionConfig, writer, reader *sql.DB) *Connection {
	c := newConnection(cfg)
	if reader == nil {
		reader = writer
	}
	c.writer, c.reader = writer, reader
	c.opener = func() (*sql.DB, *sql.DB, error) {
		return nil, nil, fmt.Errorf("database: connection [%s] was disconnected and cannot reconnect", cfg.Name)
	}
	return c
}

func newConnection(cfg ConnectionConfig) *Connection {
	c := &Connection{name: cfg.Name, driver: cfg.Driver, cfg: cfg, rewrite: placeholderRewriter(cfg.Driver)}
	p := cfg.Prefix
	c.prefix.Store(&p)
	return c
}

// Name returns the connection name.
func (c *Connection) Name() string { return c.name }

// DriverName returns the driver name: pgsql, mysql, mariadb, sqlite...
func (c *Connection) DriverName() string { return c.driver }

// Config returns the connection configuration.
func (c *Connection) Config() ConnectionConfig { return c.cfg }

// DatabaseName returns the configured database name.
func (c *Connection) DatabaseName() string { return c.cfg.Database }

// TablePrefix returns the table prefix.
func (c *Connection) TablePrefix() string { return *c.prefix.Load() }

// SetTablePrefix sets the table prefix.
func (c *Connection) SetTablePrefix(prefix string) { c.prefix.Store(&prefix) }

// Raw returns an Expression holding sql.
func (c *Connection) Raw(sql string) Expression { return Raw(sql) }

func (c *Connection) pools() (*sql.DB, *sql.DB, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.writer == nil {
		w, r, err := c.opener()
		if err != nil {
			return nil, nil, err
		}
		c.writer, c.reader = w, r
	}
	return c.writer, c.reader, nil
}

// Writer returns the write pool, opening it if needed.
func (c *Connection) Writer() (*sql.DB, error) {
	w, _, err := c.pools()
	return w, err
}

// Reader returns the read pool (the write pool when the connection has no
// read configuration), opening it if needed.
func (c *Connection) Reader() (*sql.DB, error) {
	_, r, err := c.pools()
	return r, err
}

// Disconnect closes the pools. The next query opens new ones.
func (c *Connection) Disconnect() error {
	c.mu.Lock()
	w, r := c.writer, c.reader
	c.writer, c.reader = nil, nil
	c.mu.Unlock()
	var err error
	if r != nil && r != w {
		err = r.Close()
	}
	if w != nil {
		if e := w.Close(); e != nil && err == nil {
			err = e
		}
	}
	return err
}

// Reconnect closes the pools, opens new ones and pings the write pool.
func (c *Connection) Reconnect(ctx context.Context) error {
	if err := c.Disconnect(); err != nil {
		return err
	}
	return c.Ping(ctx)
}

// Ping verifies a connection to the write pool can be made. Inside a
// transaction of ctx, or on a pinned connection, it pings through that
// instead: the pool may have no free connection while they are open, as
// an in-memory SQLite database in a test transaction (RefreshDatabase).
func (c *Connection) Ping(ctx context.Context) error {
	if tx := c.currentTx(ctx); tx != nil {
		var one int
		return tx.QueryRowContext(ctx, "SELECT 1").Scan(&one)
	}
	if p := c.pinned(ctx); p != nil {
		return p.PingContext(ctx)
	}
	w, err := c.Writer()
	if err != nil {
		return err
	}
	return w.PingContext(ctx)
}

// executor picks where a query runs: the transaction of ctx, the write pool
// or the read pool. It reports "read" or "write" for the events.
func (c *Connection) executor(ctx context.Context, write bool) (executor, string, error) {
	if tx := c.currentTx(ctx); tx != nil {
		return tx, "write", nil
	}
	if p := c.pinned(ctx); p != nil {
		return p, "write", nil
	}
	w, r, err := c.pools()
	if err != nil {
		return nil, "", err
	}
	if write || r == w || c.readsFromWriter(ctx) {
		return w, "write", nil
	}
	return r, "read", nil
}

// run executes one query with the before-hooks, error wrapping, the
// lost-connection retry and the query log.
func (c *Connection) run(ctx context.Context, query string, bindings []any, write bool, fn func(ex executor, q string, args []any) error) error {
	if h := c.hooks.Load(); h != nil {
		for _, cb := range h.beforeExecuting {
			cb(ctx, query, bindings, c)
		}
	}
	start := time.Now()
	rw := "write"
	if !c.Pretending(ctx) {
		q := query
		if c.rewrite != nil {
			q = c.rewrite(query)
		}
		var (
			ex  executor
			err error
		)
		ex, rw, err = c.executor(ctx, write)
		if err == nil {
			err = fn(ex, q, bindings)
			if err != nil && IsLostConnection(err) && c.TransactionLevel(ctx) == 0 {
				// The pool drops a broken connection; one retry gets a new one.
				if ex, rw, err = c.executor(ctx, write); err == nil {
					err = fn(ex, q, bindings)
				}
			}
		}
		if err != nil {
			return newQueryError(c, query, bindings, err)
		}
	}
	c.logQuery(ctx, query, bindings, time.Since(start), rw)
	return nil
}

func (c *Connection) selectRecords(ctx context.Context, query string, bindings []any, write bool, limit int) ([]Record, error) {
	var out []Record
	err := c.run(ctx, query, bindings, write, func(ex executor, q string, args []any) error {
		out = out[:0]
		rows, err := ex.QueryContext(sqlContext(ctx), q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		cols, err := rows.Columns()
		if err != nil {
			return err
		}
		for rows.Next() {
			rec, err := scanRecord(rows, cols)
			if err != nil {
				return err
			}
			out = append(out, rec)
			if limit > 0 && len(out) == limit {
				break
			}
		}
		return rows.Err()
	})
	return out, err
}

// Select runs a select and returns its rows. It reads from the read pool
// unless ctx is in a transaction or the sticky / write-read rules apply.
func (c *Connection) Select(ctx context.Context, query string, bindings ...any) ([]Record, error) {
	return c.selectRecords(ctx, query, bindings, false, 0)
}

// SelectFromWriteConnection runs a select on the write pool.
func (c *Connection) SelectFromWriteConnection(ctx context.Context, query string, bindings ...any) ([]Record, error) {
	return c.selectRecords(ctx, query, bindings, true, 0)
}

// SelectMaps runs a select and returns its rows as maps.
func (c *Connection) SelectMaps(ctx context.Context, query string, bindings ...any) ([]map[string]any, error) {
	recs, err := c.Select(ctx, query, bindings...)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, len(recs))
	for i, r := range recs {
		out[i] = r.Map()
	}
	return out, nil
}

// SelectOne runs a select and returns its first row, and false when there
// is none.
func (c *Connection) SelectOne(ctx context.Context, query string, bindings ...any) (Record, bool, error) {
	recs, err := c.selectRecords(ctx, query, bindings, false, 1)
	if err != nil || len(recs) == 0 {
		return Record{}, false, err
	}
	return recs[0], true, nil
}

// Scalar runs a select and returns the single column of its first row, or
// nil when there is no row. It returns ErrMultipleColumnsSelected when the
// query selects more than one column.
func (c *Connection) Scalar(ctx context.Context, query string, bindings ...any) (any, error) {
	rec, ok, err := c.SelectOne(ctx, query, bindings...)
	if err != nil || !ok {
		return nil, err
	}
	if rec.Len() > 1 {
		return nil, ErrMultipleColumnsSelected
	}
	return rec.values[0], nil
}

// Cursor runs a select and yields its rows one at a time without loading
// them all. Stop the loop early to close the rows. Cursor holds a pool
// connection until the loop ends.
func (c *Connection) Cursor(ctx context.Context, query string, bindings ...any) iter.Seq2[Record, error] {
	return func(yield func(Record, error) bool) {
		var rows *sql.Rows
		err := c.run(ctx, query, bindings, false, func(ex executor, q string, args []any) error {
			var err error
			rows, err = ex.QueryContext(sqlContext(ctx), q, args...)
			return err
		})
		if err != nil {
			yield(Record{}, err)
			return
		}
		if rows == nil { // pretending
			return
		}
		defer rows.Close()
		cols, err := rows.Columns()
		if err != nil {
			yield(Record{}, newQueryError(c, query, bindings, err))
			return
		}
		for rows.Next() {
			rec, err := scanRecord(rows, cols)
			if err != nil {
				yield(Record{}, newQueryError(c, query, bindings, err))
				return
			}
			if !yield(rec, nil) {
				return
			}
		}
		if err := rows.Err(); err != nil {
			yield(Record{}, newQueryError(c, query, bindings, err))
		}
	}
}

// Query runs a query and returns the driver rows, for callers that scan
// into their own types. The caller must close the rows. Pretend contexts
// return an error, as there is nothing to scan.
func (c *Connection) Query(ctx context.Context, query string, bindings ...any) (*sql.Rows, error) {
	if c.Pretending(ctx) {
		return nil, fmt.Errorf("database: Query cannot run while pretending")
	}
	var rows *sql.Rows
	err := c.run(ctx, query, bindings, false, func(ex executor, q string, args []any) error {
		var err error
		rows, err = ex.QueryContext(sqlContext(ctx), q, args...)
		return err
	})
	return rows, err
}

// Exec runs a statement on the write pool and returns the driver result
// (LastInsertId, RowsAffected). It marks the records as modified. Pretend
// contexts return a nil result.
func (c *Connection) Exec(ctx context.Context, query string, bindings ...any) (sql.Result, error) {
	var res sql.Result
	err := c.run(ctx, query, bindings, true, func(ex executor, q string, args []any) error {
		var err error
		res, err = ex.ExecContext(sqlContext(ctx), q, args...)
		return err
	})
	if err == nil {
		c.RecordsHaveBeenModified(ctx)
	}
	return res, err
}

// Insert runs an insert statement.
func (c *Connection) Insert(ctx context.Context, query string, bindings ...any) error {
	return c.Statement(ctx, query, bindings...)
}

// Update runs an update statement and returns the number of affected rows.
func (c *Connection) Update(ctx context.Context, query string, bindings ...any) (int64, error) {
	return c.AffectingStatement(ctx, query, bindings...)
}

// Delete runs a delete statement and returns the number of affected rows.
func (c *Connection) Delete(ctx context.Context, query string, bindings ...any) (int64, error) {
	return c.AffectingStatement(ctx, query, bindings...)
}

// Statement runs a statement that returns no rows.
func (c *Connection) Statement(ctx context.Context, query string, bindings ...any) error {
	_, err := c.Exec(ctx, query, bindings...)
	return err
}

// AffectingStatement runs a statement and returns the number of affected
// rows. Records are marked modified only when rows were affected.
func (c *Connection) AffectingStatement(ctx context.Context, query string, bindings ...any) (int64, error) {
	var n int64
	err := c.run(ctx, query, bindings, true, func(ex executor, q string, args []any) error {
		res, err := ex.ExecContext(sqlContext(ctx), q, args...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	if err == nil && n > 0 {
		c.RecordsHaveBeenModified(ctx)
	}
	return n, err
}

// Unprepared runs raw SQL without bindings or placeholder rewriting, for
// statements that cannot be prepared. Several statements in one string run
// on pgsql and sqlite; mysql needs the multi_statements option.
func (c *Connection) Unprepared(ctx context.Context, query string) error {
	err := c.run(ctx, query, nil, true, func(ex executor, _ string, _ []any) error {
		_, err := ex.ExecContext(sqlContext(ctx), query)
		return err
	})
	if err == nil {
		c.RecordsHaveBeenModified(ctx)
	}
	return err
}

// --- read/write selection ---------------------------------------------

type stickyKey struct{}

type stickyScope struct {
	mu       sync.Mutex
	modified map[*Connection]bool
}

// WithStickyScope returns a context that tracks writes, so that sticky
// connections read from the write pool after a write made with that context.
// An HTTP middleware typically installs one per request.
func WithStickyScope(ctx context.Context) context.Context {
	return context.WithValue(ctx, stickyKey{}, &stickyScope{modified: map[*Connection]bool{}})
}

func stickyFrom(ctx context.Context) *stickyScope {
	s, _ := ctx.Value(stickyKey{}).(*stickyScope)
	return s
}

// RecordsHaveBeenModified marks that this connection wrote in the sticky
// scope of ctx. It does nothing without a scope.
func (c *Connection) RecordsHaveBeenModified(ctx context.Context) {
	if s := stickyFrom(ctx); s != nil {
		s.mu.Lock()
		s.modified[c] = true
		s.mu.Unlock()
	}
}

// HasModifiedRecords reports whether this connection wrote in the sticky
// scope of ctx.
func (c *Connection) HasModifiedRecords(ctx context.Context) bool {
	s := stickyFrom(ctx)
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.modified[c]
}

// ForgetRecordModificationState clears the write mark of this connection in
// the sticky scope of ctx.
func (c *Connection) ForgetRecordModificationState(ctx context.Context) {
	if s := stickyFrom(ctx); s != nil {
		s.mu.Lock()
		delete(s.modified, c)
		s.mu.Unlock()
	}
}

type useWriteKey struct{}

// UseWriteConnectionWhenReading returns a context in which reads on this
// connection use the write pool.
func (c *Connection) UseWriteConnectionWhenReading(ctx context.Context) context.Context {
	prev, _ := ctx.Value(useWriteKey{}).([]*Connection)
	next := make([]*Connection, len(prev), len(prev)+1)
	copy(next, prev)
	return context.WithValue(ctx, useWriteKey{}, append(next, c))
}

func (c *Connection) readsFromWriter(ctx context.Context) bool {
	if list, ok := ctx.Value(useWriteKey{}).([]*Connection); ok {
		for _, x := range list {
			if x == c {
				return true
			}
		}
	}
	return c.cfg.Sticky && c.HasModifiedRecords(ctx)
}
