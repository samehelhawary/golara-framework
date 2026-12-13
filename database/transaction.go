package database

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"sync"
)

type txKey struct{}

// txScope holds the transactions of one context chain: the state of each
// connection and the after-commit records of all of them.
type txScope struct {
	mu     sync.Mutex
	states map[*Connection]*txState
	mgr    txManager
}

type txState struct {
	tx    *sql.Tx
	level int
}

func scopeFrom(ctx context.Context) *txScope {
	s, _ := ctx.Value(txKey{}).(*txScope)
	return s
}

func ensureScope(ctx context.Context) (context.Context, *txScope) {
	if s := scopeFrom(ctx); s != nil {
		return ctx, s
	}
	s := &txScope{states: map[*Connection]*txState{}, mgr: txManager{current: map[*Connection]*txRecord{}}}
	return context.WithValue(ctx, txKey{}, s), s
}

// currentTx returns the open transaction of c in ctx, or nil.
func (c *Connection) currentTx(ctx context.Context) *sql.Tx {
	s := scopeFrom(ctx)
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.states[c]; st != nil {
		return st.tx
	}
	return nil
}

// TransactionLevel returns the transaction nesting level of this connection
// in ctx: 0 outside a transaction, 1 in the outer transaction, 2 in the
// first savepoint and so on.
func (c *Connection) TransactionLevel(ctx context.Context) int {
	s := scopeFrom(ctx)
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.states[c]; st != nil {
		return st.level
	}
	return 0
}

func (c *Connection) savepointSQL(level int) string {
	if c.driver == "sqlsrv" {
		return "SAVE TRANSACTION trans" + strconv.Itoa(level)
	}
	return "SAVEPOINT trans" + strconv.Itoa(level)
}

func (c *Connection) rollbackToSQL(level int) string {
	if c.driver == "sqlsrv" {
		return "ROLLBACK TRANSACTION trans" + strconv.Itoa(level)
	}
	return "ROLLBACK TO SAVEPOINT trans" + strconv.Itoa(level)
}

// Begin starts a transaction and returns the context that carries it. When
// ctx already carries a transaction of this connection, Begin creates a
// savepoint instead (trans2, trans3...) and returns ctx itself.
func (c *Connection) Begin(ctx context.Context) (context.Context, error) {
	if h := c.hooks.Load(); h != nil {
		for _, cb := range h.beforeTx {
			cb(ctx, c)
		}
	}
	ctx, s := ensureScope(ctx)
	pretending := c.Pretending(ctx)
	s.mu.Lock()
	st := s.states[c]
	if st == nil {
		st = &txState{}
		s.states[c] = st
	}
	switch {
	case st.level == 0 && !pretending:
		tx, err := c.beginTx(ctx)
		if err != nil {
			s.mu.Unlock()
			return ctx, err
		}
		st.tx = tx
	case st.level > 0 && st.tx != nil:
		if _, err := st.tx.ExecContext(sqlContext(ctx), c.savepointSQL(st.level+1)); err != nil {
			s.mu.Unlock()
			return ctx, newQueryError(c, c.savepointSQL(st.level+1), nil, err)
		}
	}
	st.level++
	level := st.level
	s.mgr.begin(c, level)
	s.mu.Unlock()
	c.fireTx(ctx, TransactionBeginning, level)
	return ctx, nil
}

func (c *Connection) beginTx(ctx context.Context) (*sql.Tx, error) {
	if p := c.pinned(ctx); p != nil {
		tx, err := p.BeginTx(sqlContext(ctx), nil)
		if err != nil {
			return nil, newQueryError(c, "begin", nil, err)
		}
		return tx, nil
	}
	w, err := c.Writer()
	if err != nil {
		return nil, err
	}
	tx, err := w.BeginTx(sqlContext(ctx), nil)
	if err != nil && IsLostConnection(err) {
		tx, err = w.BeginTx(sqlContext(ctx), nil)
	}
	if err != nil {
		return nil, newQueryError(c, "begin", nil, err)
	}
	return tx, nil
}

// Commit commits the innermost transaction level of this connection in ctx.
// Only the outer level commits on the server; inner levels just close the
// level. After the outer commit the after-commit callbacks run. It returns
// ErrNoTransaction when ctx carries no transaction of this connection.
func (c *Connection) Commit(ctx context.Context) error {
	s := scopeFrom(ctx)
	if s == nil {
		return ErrNoTransaction
	}
	s.mu.Lock()
	st := s.states[c]
	if st == nil || st.level == 0 {
		s.mu.Unlock()
		return ErrNoTransaction
	}
	if st.level == 1 {
		s.mu.Unlock()
		c.fireTx(ctx, TransactionCommitting, 1)
		s.mu.Lock()
		if st.tx != nil {
			err := st.tx.Commit()
			st.tx = nil
			if err != nil {
				st.level = 0
				cbs := s.mgr.rollback(c, 0)
				s.mu.Unlock()
				runAll(cbs)
				return newQueryError(c, "commit", nil, err)
			}
		}
	}
	committed := st.level
	st.level--
	level := st.level
	cbs := s.mgr.commit(c, committed, level)
	s.mu.Unlock()
	runAll(cbs)
	c.fireTx(ctx, TransactionCommitted, level)
	return nil
}

// Rollback rolls back the innermost transaction level of this connection in
// ctx, or down to toLevel when given (0 rolls back everything). An invalid
// level does nothing.
func (c *Connection) Rollback(ctx context.Context, toLevel ...int) error {
	s := scopeFrom(ctx)
	if s == nil {
		return nil
	}
	s.mu.Lock()
	st := s.states[c]
	if st == nil {
		s.mu.Unlock()
		return nil
	}
	to := st.level - 1
	if len(toLevel) > 0 {
		to = toLevel[0]
	}
	if to < 0 || to >= st.level {
		s.mu.Unlock()
		return nil
	}
	err := c.performRollback(ctx, st, to)
	if err != nil && to > 0 && !IsLostConnection(err) {
		s.mu.Unlock()
		return err
	}
	if err != nil && to > 0 {
		// The connection is gone, and the transaction with it.
		to = 0
		st.tx = nil
	}
	st.level = to
	cbs := s.mgr.rollback(c, to)
	s.mu.Unlock()
	runAll(cbs)
	c.fireTx(ctx, TransactionRolledBack, to)
	return err
}

// performRollback runs the rollback statement. The caller holds s.mu.
func (c *Connection) performRollback(ctx context.Context, st *txState, to int) error {
	if st.tx == nil {
		return nil
	}
	if to == 0 {
		err := st.tx.Rollback()
		st.tx = nil
		if err != nil && !errors.Is(err, sql.ErrTxDone) {
			return newQueryError(c, "rollback", nil, err)
		}
		return nil
	}
	q := c.rollbackToSQL(to + 1)
	if _, err := st.tx.ExecContext(sqlContext(ctx), q); err != nil {
		return newQueryError(c, q, nil, err)
	}
	return nil
}

// Transaction runs fn in a transaction (a savepoint when ctx is already in
// one) and commits when fn returns nil. When fn returns an error or panics
// the transaction is rolled back. Deadlocks and serialization failures are
// retried up to attempts times (default 1) at the outer level; at a nested
// level they return a *DeadlockError so that the outer transaction retries.
func (c *Connection) Transaction(ctx context.Context, fn func(ctx context.Context) error, attempts ...int) error {
	maxAttempts := 1
	if len(attempts) > 0 && attempts[0] > 1 {
		maxAttempts = attempts[0]
	}
	var err error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		var tctx context.Context
		tctx, err = c.Begin(ctx)
		if err != nil {
			return err
		}
		if err = c.callInTransaction(tctx, fn); err != nil {
			retry, rerr := c.handleTransactionError(tctx, err, attempt, maxAttempts)
			if retry {
				continue
			}
			return rerr
		}
		if err = c.Commit(tctx); err != nil {
			if IsConcurrencyError(err) && attempt < maxAttempts {
				continue
			}
			return err
		}
		return nil
	}
	return err
}

// TransactionValue is Transaction for a function returning a value.
func TransactionValue[T any](ctx context.Context, c *Connection, fn func(ctx context.Context) (T, error), attempts ...int) (T, error) {
	var out T
	err := c.Transaction(ctx, func(ctx context.Context) error {
		v, err := fn(ctx)
		if err == nil {
			out = v
		}
		return err
	}, attempts...)
	if err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

func (c *Connection) callInTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	defer func() {
		if r := recover(); r != nil {
			_ = c.Rollback(ctx)
			panic(r)
		}
	}()
	return fn(ctx)
}

func (c *Connection) handleTransactionError(ctx context.Context, err error, attempt, maxAttempts int) (bool, error) {
	if IsConcurrencyError(err) {
		s := scopeFrom(ctx)
		s.mu.Lock()
		st := s.states[c]
		if st != nil && st.level > 1 {
			_ = c.performRollback(ctx, st, st.level-1)
			st.level--
			cbs := s.mgr.rollback(c, st.level)
			s.mu.Unlock()
			runAll(cbs)
			return false, &DeadlockError{Err: err}
		}
		s.mu.Unlock()
	}
	if rbErr := c.Rollback(ctx); rbErr != nil {
		return false, errors.Join(err, rbErr)
	}
	if IsConcurrencyError(err) && attempt < maxAttempts {
		return true, nil
	}
	return false, err
}

// AfterCommit runs fn after the outer transaction in ctx commits, or now
// when ctx carries no transaction. A callback registered in a savepoint is
// dropped when that savepoint (or an outer level) rolls back.
func AfterCommit(ctx context.Context, fn func(ctx context.Context)) {
	if s := scopeFrom(ctx); s != nil {
		s.mu.Lock()
		ok := s.mgr.addCallback(func() { fn(ctx) })
		s.mu.Unlock()
		if ok {
			return
		}
	}
	fn(ctx)
}

// BeginTestTransaction starts a transaction that wraps a whole test, the
// way the source framework's RefreshDatabase and DatabaseTransactions
// traits do. Code under test sees an ordinary connection: its own
// transactions become savepoints, and after-commit callbacks run when
// those commit (or at once outside them), since the test transaction
// itself is never committed. Roll it back with Rollback(ctx, 0) when the
// test ends.
func (c *Connection) BeginTestTransaction(ctx context.Context) (context.Context, error) {
	ctx, err := c.Begin(ctx)
	if err != nil {
		return ctx, err
	}
	s := scopeFrom(ctx)
	s.mu.Lock()
	if s.mgr.base == nil {
		s.mgr.base = map[*Connection]int{}
	}
	s.mgr.base[c] = s.states[c].level
	s.mu.Unlock()
	return ctx, nil
}

// ShareTransactions returns ctx carrying the transactions open in from,
// so queries made with ctx run inside them. Tests use it to put each
// request inside the test transaction.
func ShareTransactions(ctx, from context.Context) context.Context {
	if s := scopeFrom(from); s != nil {
		return context.WithValue(ctx, txKey{}, s)
	}
	return ctx
}

// AfterRollback runs fn when the innermost transaction level in ctx rolls
// back. Outside a transaction it does nothing.
func AfterRollback(ctx context.Context, fn func(ctx context.Context)) {
	if s := scopeFrom(ctx); s != nil {
		s.mu.Lock()
		s.mgr.addRollbackCallback(func() { fn(ctx) })
		s.mu.Unlock()
	}
}

// AfterCommit is the package AfterCommit; the source framework exposes it on
// the connection too.
func (c *Connection) AfterCommit(ctx context.Context, fn func(ctx context.Context)) {
	AfterCommit(ctx, fn)
}

// AfterRollback is the package AfterRollback.
func (c *Connection) AfterRollback(ctx context.Context, fn func(ctx context.Context)) {
	AfterRollback(ctx, fn)
}

func runAll(fns []func()) {
	for _, fn := range fns {
		fn()
	}
}

// --- transaction records ------------------------------------------------

// txRecord is one transaction level and the callbacks attached to it.
type txRecord struct {
	conn       *Connection
	level      int
	parent     *txRecord
	onCommit   []func()
	onRollback []func()
}

// txManager tracks the transaction levels of all connections of a scope so
// that after-commit callbacks run only once the outer transaction commits,
// following the source framework's transactions manager.
type txManager struct {
	pending   []*txRecord
	committed []*txRecord
	current   map[*Connection]*txRecord
	// base is the level of a connection's test transaction (see
	// BeginTestTransaction): commits down to it count as outer commits.
	base map[*Connection]int
}

func (m *txManager) begin(c *Connection, level int) {
	r := &txRecord{conn: c, level: level, parent: m.current[c]}
	m.pending = append(m.pending, r)
	m.current[c] = r
}

// commit stages the committed levels and returns the callbacks to run when
// the outer level was committed.
func (m *txManager) commit(c *Connection, committedLevel, newLevel int) []func() {
	atOrAbove := func(r *txRecord) bool { return r.conn == c && r.level >= committedLevel }
	for _, r := range m.pending {
		if atOrAbove(r) {
			m.committed = append(m.committed, r)
		}
	}
	m.pending = slices.DeleteFunc(m.pending, atOrAbove)
	if cur := m.current[c]; cur != nil {
		m.current[c] = cur.parent
	}
	if newLevel != m.base[c] {
		return nil
	}
	var out []func()
	m.committed = slices.DeleteFunc(m.committed, func(r *txRecord) bool {
		if r.conn != c {
			return false
		}
		out = append(out, r.onCommit...)
		return true
	})
	return out
}

// rollback drops the levels above newLevel and returns their rollback
// callbacks.
func (m *txManager) rollback(c *Connection, newLevel int) []func() {
	if newLevel == 0 {
		return m.removeAll(c)
	}
	m.pending = slices.DeleteFunc(m.pending, func(r *txRecord) bool { return r.conn == c && r.level > newLevel })
	var out []func()
	for cur := m.current[c]; cur != nil; cur = m.current[c] {
		out = append(out, m.removeCommittedChildren(cur)...)
		out = append(out, cur.onRollback...)
		m.current[c] = cur.parent
		if next := m.current[c]; next == nil || next.level <= newLevel {
			break
		}
	}
	return out
}

func (m *txManager) removeAll(c *Connection) []func() {
	var recs []*txRecord
	for _, r := range m.committed {
		if r.conn == c {
			recs = append(recs, r)
		}
	}
	for r := m.current[c]; r != nil; r = r.parent {
		recs = append(recs, r)
	}
	slices.SortStableFunc(recs, func(a, b *txRecord) int { return cmp.Compare(b.level, a.level) })
	var out []func()
	for _, r := range recs {
		out = append(out, r.onRollback...)
	}
	delete(m.current, c)
	m.pending = slices.DeleteFunc(m.pending, func(r *txRecord) bool { return r.conn == c })
	m.committed = slices.DeleteFunc(m.committed, func(r *txRecord) bool { return r.conn == c })
	return out
}

func (m *txManager) removeCommittedChildren(parent *txRecord) []func() {
	var removed []*txRecord
	m.committed = slices.DeleteFunc(m.committed, func(r *txRecord) bool {
		if r.conn == parent.conn && r.parent == parent {
			removed = append(removed, r)
			return true
		}
		return false
	})
	var out []func()
	for _, r := range removed {
		out = append(out, m.removeCommittedChildren(r)...)
	}
	for _, r := range removed {
		out = append(out, r.onRollback...)
	}
	return out
}

func (m *txManager) addCallback(fn func()) bool {
	if len(m.pending) == 0 {
		return false
	}
	last := m.pending[len(m.pending)-1]
	if last.level <= m.base[last.conn] {
		return false // only the test transaction is open: run now
	}
	last.onCommit = append(last.onCommit, fn)
	return true
}

func (m *txManager) addRollbackCallback(fn func()) {
	if len(m.pending) > 0 {
		last := m.pending[len(m.pending)-1]
		last.onRollback = append(last.onRollback, fn)
	}
}
