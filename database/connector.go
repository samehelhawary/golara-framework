package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"sync"
)

// ConnectorFunc builds the driver.Connector for one host of a connection
// configuration. host is "" when the configuration names no host. The
// connector it returns must apply the connection's session settings to every
// new connection; SessionConnector helps with that.
type ConnectorFunc func(cfg ConnectionConfig, host string) (driver.Connector, error)

var (
	connectorsMu sync.RWMutex
	connectors   = map[string]ConnectorFunc{
		"pgsql":   pgsqlConnector,
		"mysql":   mysqlConnector,
		"mariadb": mysqlConnector,
		"sqlite":  sqliteConnector,
	}
)

// RegisterConnector registers the connector of a driver, replacing any
// connector registered under that name.
func RegisterConnector(driverName string, fn ConnectorFunc) {
	connectorsMu.Lock()
	defer connectorsMu.Unlock()
	connectors[driverName] = fn
}

func connectorFor(driverName string) (ConnectorFunc, error) {
	connectorsMu.RLock()
	defer connectorsMu.RUnlock()
	fn, ok := connectors[driverName]
	if !ok {
		return nil, fmt.Errorf("database: unsupported driver [%s]", driverName)
	}
	return fn, nil
}

// SessionConnector wraps base so that setup runs on every new connection
// before the pool hands it out. A setup error closes the connection.
func SessionConnector(base driver.Connector, setup func(ctx context.Context, conn driver.Conn) error) driver.Connector {
	if setup == nil {
		return base
	}
	return &sessionConnector{base: base, setup: setup}
}

type sessionConnector struct {
	base  driver.Connector
	setup func(ctx context.Context, conn driver.Conn) error
}

func (s *sessionConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := s.base.Connect(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.setup(ctx, conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func (s *sessionConnector) Driver() driver.Driver { return s.base.Driver() }

// statementSetup returns a setup func running each statement in order.
func statementSetup(stmts []string) func(ctx context.Context, conn driver.Conn) error {
	if len(stmts) == 0 {
		return nil
	}
	return func(ctx context.Context, conn driver.Conn) error {
		for _, s := range stmts {
			if err := ExecDriverConn(ctx, conn, s); err != nil {
				return err
			}
		}
		return nil
	}
}

// ExecDriverConn runs one statement without arguments on a raw driver
// connection. Connectors use it for session settings.
func ExecDriverConn(ctx context.Context, conn driver.Conn, query string) error {
	if ex, ok := conn.(driver.ExecerContext); ok {
		_, err := ex.ExecContext(sqlContext(ctx), query, nil)
		if !errors.Is(err, driver.ErrSkip) {
			return err
		}
	}
	var (
		stmt driver.Stmt
		err  error
	)
	if p, ok := conn.(driver.ConnPrepareContext); ok {
		stmt, err = p.PrepareContext(sqlContext(ctx), query)
	} else {
		stmt, err = conn.Prepare(query)
	}
	if err != nil {
		return err
	}
	defer stmt.Close()
	if se, ok := stmt.(driver.StmtExecContext); ok {
		_, err = se.ExecContext(sqlContext(ctx), nil)
		return err
	}
	_, err = stmt.Exec(nil) //nolint:staticcheck // fallback for drivers without StmtExecContext
	return err
}

// queryDriverString runs a query returning one string column on a raw
// driver connection.
func queryDriverString(ctx context.Context, conn driver.Conn, query string) (string, error) {
	q, ok := conn.(driver.QueryerContext)
	if !ok {
		return "", fmt.Errorf("database: driver connection cannot run queries")
	}
	rows, err := q.QueryContext(sqlContext(ctx), query, nil)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	dest := make([]driver.Value, len(rows.Columns()))
	if err := rows.Next(dest); err != nil {
		if errors.Is(err, io.EOF) {
			return "", nil
		}
		return "", err
	}
	s, _ := toString(dest[0])
	if b, ok := dest[0].([]byte); ok {
		s = string(b)
	}
	return s, nil
}

// failoverConnector tries its connectors in random order and returns the
// first connection that opens, like the source framework's host lists.
type failoverConnector struct {
	connectors []driver.Connector
}

func (f *failoverConnector) Connect(ctx context.Context) (driver.Conn, error) {
	var errs []error
	for _, i := range rand.Perm(len(f.connectors)) {
		conn, err := f.connectors[i].Connect(ctx)
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

func (f *failoverConnector) Driver() driver.Driver { return f.connectors[0].Driver() }

// openPool opens one database/sql pool for a set of role configurations
// (the read or the write entries of a connection).
func openPool(cfgs []ConnectionConfig) (*sql.DB, error) {
	var list []driver.Connector
	for _, cfg := range cfgs {
		fn, err := connectorFor(cfg.Driver)
		if err != nil {
			return nil, err
		}
		hosts := cfg.Hosts
		if len(hosts) == 0 {
			hosts = []string{""}
		}
		for _, h := range hosts {
			c, err := fn(cfg, h)
			if err != nil {
				return nil, err
			}
			list = append(list, c)
		}
	}
	var conn driver.Connector
	if len(list) == 1 {
		conn = list[0]
	} else {
		conn = &failoverConnector{connectors: list}
	}
	db := sql.OpenDB(conn)
	applyPool(db, cfgs[0])
	return db, nil
}

// limits returns the database/sql pool sizes of p: the open connections
// (0 is unlimited) and the idle ones (0 keeps none).
func (p PoolConfig) limits() (maxOpen, maxIdle int) {
	switch {
	case p.MaxOpen == 0:
		maxOpen = DefaultMaxOpen
	case p.MaxOpen > 0:
		maxOpen = p.MaxOpen
	}
	switch {
	case p.MaxIdle > 0:
		maxIdle = p.MaxIdle
	case p.MaxIdle == 0 && maxOpen > 0:
		maxIdle = maxOpen
	case p.MaxIdle == 0:
		maxIdle = DefaultMaxIdle
	}
	if maxOpen > 0 && maxIdle > maxOpen {
		maxIdle = maxOpen
	}
	return maxOpen, maxIdle
}

func applyPool(db *sql.DB, cfg ConnectionConfig) {
	p := cfg.Pool
	if cfg.Driver == "sqlite" && sqliteInMemory(cfg.Database) {
		// Every connection to an in-memory database sees its own database,
		// and the database is gone once its last connection closes. Keep
		// one connection for the life of the pool, like the source
		// framework's single PDO handle.
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
		db.SetConnMaxLifetime(0)
		db.SetConnMaxIdleTime(0)
		return
	}
	maxOpen, maxIdle := p.limits()
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	if p.MaxLifetime > 0 {
		db.SetConnMaxLifetime(p.MaxLifetime)
	}
	if p.MaxIdleTime > 0 {
		db.SetConnMaxIdleTime(p.MaxIdleTime)
	}
}
