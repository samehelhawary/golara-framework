// Package query provides the fluent query builder and the SQL grammars.
//
// A Builder collects the parts of one query (columns, joins, wheres,
// groups, havings, orders, limits, unions, locks) and their bindings, kept
// per clause type in the source framework's order: select, from, join,
// where, groupBy, having, order, union, unionOrder. A Grammar compiles the
// parts to SQL with "?" placeholders; the database connection rewrites
// them for drivers that number their parameters (Postgres: $1, $2...).
//
//	users, err := query.Table(conn, "users").
//		Select("id", "email").
//		Where("active", true).
//		WhereIn("role", []string{"admin", "owner"}).
//		OrderByDesc("created_at").
//		Limit(20).
//		Get(ctx)
//
// Builder methods record the first misuse (an invalid operator, an
// unsupported clause for the grammar...) instead of panicking; ToSQL and
// every method that runs the query return it. Err reports it early.
//
// Grammars: Postgres ships in this package (driver "pgsql"); MySQL,
// MariaDB and SQLite follow, and SQL Server lives in a contrib module.
// RegisterGrammar plugs in others. A grammar embeds BaseGrammar and
// overrides the methods its database compiles differently; BaseGrammar
// dispatches every overridable step through Compiler.G, so an override is
// seen by the shared code too.
package query
