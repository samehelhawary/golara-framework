package schema

import (
	"context"
	"fmt"
)

// MySQLDialect is the MySQL and MariaDB builder behaviour: the schema is
// the connection's database, and dropping all tables turns foreign key
// checks off around the drop.
type MySQLDialect struct{ BaseDialect }

var _ Dialect = MySQLDialect{}

// Instant asks MySQL to run a drop column command with
// algorithm=instant.
func (c *Command) Instant(v ...bool) *Command {
	return c.Set("instant", len(v) == 0 || v[0])
}

// Lock sets the DDL lock mode of a command (MySQL), such as a drop column
// command.
func (c *Command) Lock(mode string) *Command {
	c.LockMode = mode
	return c
}

// myDropper is implemented by MySQLGrammar and grammars embedding it.
type myDropper interface {
	CompileDropAllTables(c *Compiler, tables []string) string
	CompileDropAllViews(c *Compiler, views []string) string
}

func myDropGrammar(c *Compiler) myDropper {
	if d, ok := c.G.(myDropper); ok {
		return d
	}
	return MySQLGrammar{}
}

// CurrentSchemaListing returns the connection's database.
func (MySQLDialect) CurrentSchemaListing(_ context.Context, b *Builder) ([]string, error) {
	if db := b.conn.DatabaseName(); db != "" {
		return []string{db}, nil
	}
	return nil, nil
}

// pinned runs fn on one pooled connection (a transaction) unless ctx
// already carries one: MySQL session settings such as FOREIGN_KEY_CHECKS
// apply to a single connection.
func pinned(ctx context.Context, b *Builder, fn func(ctx context.Context) error) error {
	if b.conn.TransactionLevel(ctx) > 0 {
		return fn(ctx)
	}
	return b.conn.Transaction(ctx, fn)
}

// DropAllTables drops the tables of the connection's database with foreign
// key checks off.
func (d MySQLDialect) DropAllTables(ctx context.Context, b *Builder) error {
	schemas, err := d.CurrentSchemaListing(ctx, b)
	if err != nil {
		return err
	}
	tables, err := b.GetTableListing(ctx, true, schemas...)
	if err != nil || len(tables) == 0 {
		return err
	}
	return pinned(ctx, b, func(ctx context.Context) error {
		return b.WithoutForeignKeyConstraints(ctx, func(ctx context.Context) error {
			return b.Statement(ctx, func(c *Compiler) string { return myDropGrammar(c).CompileDropAllTables(c, tables) })
		})
	})
}

// DropAllViews drops the views of the connection's database.
func (d MySQLDialect) DropAllViews(ctx context.Context, b *Builder) error {
	schemas, err := d.CurrentSchemaListing(ctx, b)
	if err != nil {
		return err
	}
	views, err := b.GetViews(ctx, schemas...)
	if err != nil || len(views) == 0 {
		return err
	}
	names := make([]string, len(views))
	for i, v := range views {
		names[i] = v.SchemaQualifiedName
	}
	return b.Statement(ctx, func(c *Compiler) string { return myDropGrammar(c).CompileDropAllViews(c, names) })
}

// ServerVersion reads "select version()" (MariaDB servers report
// "...-MariaDB").
func (MySQLDialect) ServerVersion(ctx context.Context, b *Builder) (string, error) {
	v, err := b.conn.Scalar(ctx, "select version()")
	if err != nil || v == nil {
		return "", err
	}
	switch x := v.(type) {
	case string:
		return x, nil
	case []byte:
		return string(x), nil
	default:
		return fmt.Sprint(x), nil
	}
}
