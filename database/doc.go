// Package database provides database connections, the connection manager,
// read/write splitting and transactions.
//
// A Manager resolves named connections from configuration
// (database.default and database.connections.*). Each Connection wraps one
// database/sql pool for writes and, when the configuration has a "read"
// section, a second pool for reads. Drivers: pgsql (pgx), mysql and mariadb
// (go-sql-driver/mysql) and sqlite (modernc.org/sqlite, pure Go). Other
// drivers plug in with RegisterConnector or Manager.Extend.
//
// Queries use "?" placeholders on every driver; on pgsql they are rewritten
// to $1, $2... before they reach the driver ("??" is a literal "?").
//
// Transactions live in the context. Begin returns a context that carries the
// transaction; every query made with that context (or one derived from it)
// on the same connection runs inside it. Nested Begin calls create
// savepoints named trans2, trans3 and so on:
//
//	err := conn.Transaction(ctx, func(ctx context.Context) error {
//		if err := conn.Insert(ctx, "insert into users (name) values (?)", "Ada"); err != nil {
//			return err
//		}
//		database.AfterCommit(ctx, func(ctx context.Context) { notify(ctx) })
//		return nil
//	}, 3)
package database
