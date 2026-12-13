package database

import (
	"context"
	"database/sql"
)

type pinKey struct{ c *Connection }

// WithPinnedConnection runs fn with every query of this connection in the
// returned ctx on one session taken from the write pool, so session state
// such as "SET FOREIGN_KEY_CHECKS=0" or SQLite pragmas applies to all of
// them. Transactions begun inside also use that session. When ctx already
// carries a transaction or a pinned session of this connection, fn runs on
// it unchanged. The session goes back to the pool when fn returns.
func (c *Connection) WithPinnedConnection(ctx context.Context, fn func(ctx context.Context) error) error {
	if c.Pretending(ctx) || c.currentTx(ctx) != nil || c.pinned(ctx) != nil {
		return fn(ctx)
	}
	w, err := c.Writer()
	if err != nil {
		return err
	}
	conn, err := w.Conn(sqlContext(ctx))
	if err != nil {
		return newQueryError(c, "pin connection", nil, err)
	}
	defer conn.Close()
	return fn(context.WithValue(ctx, pinKey{c}, conn))
}

// pinned returns the session pinned for c in ctx, or nil.
func (c *Connection) pinned(ctx context.Context) *sql.Conn {
	conn, _ := ctx.Value(pinKey{c}).(*sql.Conn)
	return conn
}
