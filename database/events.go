package database

import (
	"context"
	"slices"
	"sync"
	"time"
)

// QueryExecuted describes a query that ran (or was pretended).
type QueryExecuted struct {
	SQL        string
	Bindings   []any
	Time       time.Duration
	Connection *Connection
	// ConnectionName is the name of the connection that ran the query.
	ConnectionName string
	// ReadWrite is "read" when the query used the read pool and "write"
	// otherwise (writes and queries inside transactions).
	ReadWrite string
}

// RawSQL returns the query with its bindings substituted, for display.
func (e QueryExecuted) RawSQL() string { return substituteBindings(e.SQL, e.Bindings) }

// LoggedQuery is one entry of the query log.
type LoggedQuery struct {
	SQL      string
	Bindings []any
	Time     time.Duration
}

// TransactionEventKind names a transaction event.
type TransactionEventKind int

// Transaction events, in the order they can happen.
const (
	TransactionBeginning TransactionEventKind = iota
	TransactionCommitting
	TransactionCommitted
	TransactionRolledBack
)

func (k TransactionEventKind) String() string {
	switch k {
	case TransactionBeginning:
		return "beganTransaction"
	case TransactionCommitting:
		return "committing"
	case TransactionCommitted:
		return "committed"
	case TransactionRolledBack:
		return "rollingBack"
	}
	return "unknown"
}

// TransactionEvent is passed to OnTransaction listeners.
type TransactionEvent struct {
	Kind       TransactionEventKind
	Connection *Connection
	// Level is the transaction level after the event: 1 after the outer
	// Begin, 0 after the outer commit or a full rollback.
	Level int
}

type durationHandler struct {
	threshold time.Duration
	fn        func(context.Context, *Connection, QueryExecuted)
	ran       bool
}

// hooks are copied on write and read without locks.
type hooks struct {
	listeners       []func(context.Context, QueryExecuted)
	beforeExecuting []func(ctx context.Context, query string, bindings []any, c *Connection)
	beforeTx        []func(context.Context, *Connection)
	txListeners     []func(context.Context, TransactionEvent)
}

func (c *Connection) updateHooks(fn func(h *hooks)) {
	c.hooksMu.Lock()
	defer c.hooksMu.Unlock()
	h := &hooks{}
	if old := c.hooks.Load(); old != nil {
		h.listeners = slices.Clone(old.listeners)
		h.beforeExecuting = slices.Clone(old.beforeExecuting)
		h.beforeTx = slices.Clone(old.beforeTx)
		h.txListeners = slices.Clone(old.txListeners)
	}
	fn(h)
	c.hooks.Store(h)
}

// Listen registers a listener called after every query, with the time it
// took.
func (c *Connection) Listen(fn func(ctx context.Context, e QueryExecuted)) {
	c.updateHooks(func(h *hooks) { h.listeners = append(h.listeners, fn) })
}

// BeforeExecuting registers a callback run before every query.
func (c *Connection) BeforeExecuting(fn func(ctx context.Context, query string, bindings []any, c *Connection)) {
	c.updateHooks(func(h *hooks) { h.beforeExecuting = append(h.beforeExecuting, fn) })
}

// BeforeStartingTransaction registers a callback run before each Begin.
func (c *Connection) BeforeStartingTransaction(fn func(ctx context.Context, c *Connection)) {
	c.updateHooks(func(h *hooks) { h.beforeTx = append(h.beforeTx, fn) })
}

// OnTransaction registers a listener for the begin, committing, committed
// and rolled back events of the connection's transactions.
func (c *Connection) OnTransaction(fn func(ctx context.Context, e TransactionEvent)) {
	c.updateHooks(func(h *hooks) { h.txListeners = append(h.txListeners, fn) })
}

func (c *Connection) fireTx(ctx context.Context, kind TransactionEventKind, level int) {
	h := c.hooks.Load()
	if h == nil {
		return
	}
	for _, fn := range h.txListeners {
		fn(ctx, TransactionEvent{Kind: kind, Connection: c, Level: level})
	}
}

// EnableQueryLog starts recording queries in the query log.
func (c *Connection) EnableQueryLog() { c.logging.Store(true) }

// DisableQueryLog stops recording queries.
func (c *Connection) DisableQueryLog() { c.logging.Store(false) }

// LoggingQueries reports whether the query log is enabled.
func (c *Connection) LoggingQueries() bool { return c.logging.Load() }

// QueryLog returns a copy of the query log.
func (c *Connection) QueryLog() []LoggedQuery {
	c.logMu.Lock()
	defer c.logMu.Unlock()
	return slices.Clone(c.queryLog)
}

// FlushQueryLog clears the query log.
func (c *Connection) FlushQueryLog() {
	c.logMu.Lock()
	defer c.logMu.Unlock()
	c.queryLog = nil
}

// WhenQueryingForLongerThan registers a handler called once when the total
// time spent in queries on this connection exceeds threshold. Call
// AllowQueryDurationHandlersToRunAgain to rearm the handlers.
//
// The total covers the life of the connection (it is not per request);
// reset it with ResetTotalQueryDuration, for example from a middleware.
func (c *Connection) WhenQueryingForLongerThan(threshold time.Duration, fn func(ctx context.Context, c *Connection, e QueryExecuted)) {
	c.durMu.Lock()
	defer c.durMu.Unlock()
	c.durHandlers = append(c.durHandlers, &durationHandler{threshold: threshold, fn: fn})
	c.hasDurHandlers.Store(true)
}

// AllowQueryDurationHandlersToRunAgain rearms the handlers registered with
// WhenQueryingForLongerThan.
func (c *Connection) AllowQueryDurationHandlersToRunAgain() {
	c.durMu.Lock()
	defer c.durMu.Unlock()
	for _, h := range c.durHandlers {
		h.ran = false
	}
}

// TotalQueryDuration returns the time spent in queries on this connection.
func (c *Connection) TotalQueryDuration() time.Duration {
	return time.Duration(c.totalDuration.Load())
}

// ResetTotalQueryDuration sets the total query duration back to zero.
func (c *Connection) ResetTotalQueryDuration() { c.totalDuration.Store(0) }

// logQuery records a finished query: the query log, listeners and the
// duration handlers.
func (c *Connection) logQuery(ctx context.Context, query string, bindings []any, elapsed time.Duration, readWrite string) {
	c.totalDuration.Add(int64(elapsed))
	if p := pretendFrom(ctx, c); p != nil {
		p.mu.Lock()
		p.queries = append(p.queries, LoggedQuery{SQL: query, Bindings: bindings, Time: elapsed})
		p.mu.Unlock()
	}
	if c.logging.Load() {
		c.logMu.Lock()
		c.queryLog = append(c.queryLog, LoggedQuery{SQL: query, Bindings: bindings, Time: elapsed})
		c.logMu.Unlock()
	}
	h := c.hooks.Load()
	hasListeners := h != nil && len(h.listeners) > 0
	hasDur := c.hasDurHandlers.Load()
	if !hasListeners && !hasDur {
		return
	}
	e := QueryExecuted{SQL: query, Bindings: bindings, Time: elapsed, Connection: c, ConnectionName: c.name, ReadWrite: readWrite}
	if hasListeners {
		for _, fn := range h.listeners {
			fn(ctx, e)
		}
	}
	if hasDur {
		total := c.TotalQueryDuration()
		var due []*durationHandler
		c.durMu.Lock()
		for _, dh := range c.durHandlers {
			if !dh.ran && total > dh.threshold {
				dh.ran = true
				due = append(due, dh)
			}
		}
		c.durMu.Unlock()
		for _, dh := range due {
			dh.fn(ctx, c, e)
		}
	}
}

type pretendKey struct{}

type pretendState struct {
	conn    *Connection
	mu      sync.Mutex
	queries []LoggedQuery
}

func pretendFrom(ctx context.Context, c *Connection) *pretendState {
	if p, ok := ctx.Value(pretendKey{}).(*pretendState); ok && p.conn == c {
		return p
	}
	return nil
}

// Pretend runs fn with a context in which queries on this connection are
// logged but not sent to the database, and returns the logged queries.
// Selects return no rows and writes affect none.
func (c *Connection) Pretend(ctx context.Context, fn func(ctx context.Context) error) ([]LoggedQuery, error) {
	p := &pretendState{conn: c}
	err := fn(context.WithValue(ctx, pretendKey{}, p))
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.queries, err
}

// Pretending reports whether ctx is inside Pretend for this connection.
func (c *Connection) Pretending(ctx context.Context) bool { return pretendFrom(ctx, c) != nil }
