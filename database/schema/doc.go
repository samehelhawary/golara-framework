// Package schema is the schema builder: Builder creates, alters and
// inspects tables, Blueprint describes the changes to one table, and a
// Grammar per database compiles a blueprint to DDL.
//
//	s := schema.For(conn)
//	err := s.Create(ctx, "posts", func(t *schema.Blueprint) {
//		t.ID()
//		t.ForeignID("user_id").Constrained().CascadeOnDelete()
//		t.String("title")
//		t.Text("body").Nullable()
//		t.Timestamps()
//		t.Index("title")
//	})
//
// It ports the source framework's Schema component. Column and command
// attributes that the source keeps in untyped Fluent objects are typed
// fields here (ColumnDefinition, Command); Attributes holds anything a
// dialect needs beyond them.
//
// # Dialects
//
// A database plugs in with Register(driver, grammar, dialect):
//
//   - The Grammar compiles DDL. Dialects embed BaseGrammar and override what
//     differs. Shared steps call overridable steps through c.G, the
//     outermost grammar, so an override is reached from the base code. The
//     three dispatch methods (CompileCommand, ColumnType and Modify) take a
//     command, type or modifier name; a dialect switches on the names it
//     handles and falls back to its parent for the rest.
//   - The Dialect holds the builder behaviour that differs per database:
//     the current schemas, dropping everything, and listings that need more
//     than one query. Dialects embed BaseDialect.
//
// Grammars and dialects are registered for "pgsql", "mysql", "mariadb"
// and "sqlite"; contrib/sqlserver adds "sqlsrv".
package schema
