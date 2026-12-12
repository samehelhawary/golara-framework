package schema

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// Attribute keys the SQLite state stores on columns and commands read from
// the database.
const (
	// sqliteFullType is a column's full type as the database reports it.
	sqliteFullType = "full_type_definition"
	// sqliteOnExpression is the already wrapped table a foreign key read
	// from the database references (it is not prefixed again).
	sqliteOnExpression = "on_expression"
)

// sqliteState is the blueprint state of a SQLite table being recreated: its
// columns, primary key, indexes and foreign keys, read from the database
// and then updated by each command of the blueprint.
type sqliteState struct {
	Columns     []*ColumnDefinition
	PrimaryKey  *Command
	Indexes     []*Command
	ForeignKeys []*Command
}

var _ BlueprintState = (*sqliteState)(nil)

// newSQLiteState reads the current definition of the blueprint's table.
func newSQLiteState(c *Compiler, bp *Blueprint) (*sqliteState, error) {
	b, ctx := c.Builder, c.Ctx
	cols, err := b.GetColumns(ctx, bp.table)
	if err != nil {
		return nil, err
	}
	indexes, err := b.GetIndexes(ctx, bp.table)
	if err != nil {
		return nil, err
	}
	fks, err := b.GetForeignKeys(ctx, bp.table)
	if err != nil {
		return nil, err
	}
	st := &sqliteState{}
	for _, ci := range cols {
		nullable := ci.Nullable
		col := &ColumnDefinition{Name: ci.Name, Type: ci.TypeName, NullableValue: &nullable, AutoIncrementValue: ci.AutoIncrement}
		col.Set(sqliteFullType, ci.Type)
		if ci.Default != nil {
			col.DefaultValue = database.Raw("(" + *ci.Default + ")")
		}
		if ci.Collation != nil {
			col.CollationValue = *ci.Collation
		}
		if ci.Comment != nil {
			col.Comment(*ci.Comment)
		}
		if g := ci.Generation; g != nil && g.Expression != nil {
			switch g.Type {
			case "virtual":
				col.VirtualAs(*g.Expression)
			case "stored":
				col.StoredAs(*g.Expression)
			}
		}
		st.Columns = append(st.Columns, col)
	}
	for _, idx := range indexes {
		name := CmdIndex
		switch {
		case idx.Primary:
			name = CmdPrimary
		case idx.Unique:
			name = CmdUnique
		}
		cmd := &Command{Name: name, Index: idx.Name, Columns: toAny(idx.Columns)}
		if name == CmdPrimary {
			if st.PrimaryKey == nil {
				st.PrimaryKey = cmd
			}
			continue
		}
		st.Indexes = append(st.Indexes, cmd)
	}
	for _, fk := range fks {
		cmd := &Command{Name: CmdForeign, Columns: toAny(fk.Columns), On: fk.ForeignTable,
			References: fk.ForeignColumns, OnUpdate: fk.OnUpdate, OnDelete: fk.OnDelete}
		cmd.Set(sqliteOnExpression, database.Raw(c.Wrap(fk.ForeignTable)))
		st.ForeignKeys = append(st.ForeignKeys, cmd)
	}
	return st, nil
}

// Update applies one blueprint command to the state.
func (s *sqliteState) Update(cmd *Command) {
	switch cmd.Name {
	case CmdAdd:
		s.Columns = append(s.Columns, cmd.Column)
	case CmdChange:
		for i, col := range s.Columns {
			if col.Name == cmd.Column.Name {
				s.Columns[i] = cmd.Column
				break
			}
		}
	case CmdRenameColumn:
		for _, col := range s.Columns {
			if col.Name == cmd.From {
				col.Name = cmd.To
				break
			}
		}
		rename := func(c *Command) {
			for i, col := range c.Columns {
				if columnName(col) == cmd.From {
					c.Columns[i] = cmd.To
				}
			}
		}
		if s.PrimaryKey != nil {
			rename(s.PrimaryKey)
		}
		for _, idx := range s.Indexes {
			rename(idx)
		}
		for _, fk := range s.ForeignKeys {
			rename(fk)
		}
	case CmdDropColumn:
		drop := cmd.ColumnNames()
		s.Columns = slices.DeleteFunc(s.Columns, func(c *ColumnDefinition) bool { return slices.Contains(drop, c.Name) })
	case CmdPrimary:
		s.PrimaryKey = cmd
	case CmdUnique, CmdIndex:
		s.Indexes = append(s.Indexes, cmd)
	case CmdRenameIndex:
		for _, idx := range s.Indexes {
			if idx.Index == cmd.From {
				idx.Index = cmd.To
				break
			}
		}
	case CmdForeign:
		s.ForeignKeys = append(s.ForeignKeys, cmd)
	case CmdDropPrimary:
		s.PrimaryKey = nil
	case CmdDropIndex, CmdDropUnique:
		s.Indexes = slices.DeleteFunc(s.Indexes, func(c *Command) bool { return c.Index == cmd.Index })
	case CmdDropForeign:
		drop := cmd.ColumnNames()
		s.ForeignKeys = slices.DeleteFunc(s.ForeignKeys, func(c *Command) bool { return slices.Equal(c.ColumnNames(), drop) })
	}
}

// SQLiteDialect is the SQLite builder behaviour: databases are files, the
// schemas are the attached databases, and dropping everything rewrites
// sqlite_master or empties the database file.
type SQLiteDialect struct{ BaseDialect }

var _ Dialect = SQLiteDialect{}

func sqliteGrammarOf(b *Builder) SQLiteGrammar {
	if g, ok := b.grammar.(SQLiteGrammar); ok {
		return g
	}
	return SQLiteGrammar{}
}

// CreateDatabase creates an empty database file (emptying an existing
// one).
func (SQLiteDialect) CreateDatabase(_ context.Context, _ *Builder, name string) error {
	return os.WriteFile(name, nil, 0o644)
}

// DropDatabaseIfExists deletes a database file.
func (SQLiteDialect) DropDatabaseIfExists(_ context.Context, _ *Builder, name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// GetTables lists the tables, with their sizes when the dbstat table is
// available. Before SQLite 3.37 each schema is read from sqlite_master.
func (SQLiteDialect) GetTables(ctx context.Context, b *Builder, schemas []string) ([]query.TableInfo, error) {
	g := sqliteGrammarOf(b)
	withSize := false
	if v, err := b.conn.Scalar(ctx, g.CompileDbstatExists(nil)); err == nil {
		withSize = truthy(v)
	}
	if versionLess(b.ServerVersion(ctx), "3.37.0") {
		if len(schemas) == 0 {
			all, err := b.GetSchemas(ctx)
			if err != nil {
				return nil, err
			}
			for _, s := range all {
				schemas = append(schemas, s.Name)
			}
		}
		var rows []database.Record
		for _, s := range schemas {
			r, err := b.Select(ctx, func(c *Compiler) string { return g.CompileLegacyTables(c, s, withSize) })
			if err != nil {
				return nil, err
			}
			rows = append(rows, r...)
		}
		return b.processor.ProcessTables(rows), nil
	}
	rows, err := b.Select(ctx, func(c *Compiler) string { return g.CompileTablesWithSize(c, schemas, withSize) })
	if err != nil {
		return nil, err
	}
	return b.processor.ProcessTables(rows), nil
}

// GetViews lists the views of each schema (all attached ones when none
// are given).
func (d SQLiteDialect) GetViews(ctx context.Context, b *Builder, schemas []string) ([]query.ViewInfo, error) {
	if len(schemas) == 0 {
		all, err := b.GetSchemas(ctx)
		if err != nil {
			return nil, err
		}
		for _, s := range all {
			schemas = append(schemas, s.Name)
		}
	}
	g := sqliteGrammarOf(b)
	var rows []database.Record
	for _, s := range schemas {
		r, err := b.Select(ctx, func(c *Compiler) string { return g.CompileSchemaViews(c, s) })
		if err != nil {
			return nil, err
		}
		rows = append(rows, r...)
	}
	return b.processor.ProcessViews(rows), nil
}

// columnsSQLProcessor is implemented by query.SQLiteProcessor: it reads
// collations and generation expressions from the create statement.
type columnsSQLProcessor interface {
	ProcessColumnsSQL(records []database.Record, createSQL string) []query.ColumnInfo
}

// GetColumns lists the columns of a table, reading collations and
// generated column expressions from its create statement.
func (SQLiteDialect) GetColumns(ctx context.Context, b *Builder, schema, table string) ([]query.ColumnInfo, error) {
	g := sqliteGrammarOf(b)
	rows, err := b.Select(ctx, func(c *Compiler) string { return g.CompileColumns(c, schema, table) })
	if err != nil {
		return nil, err
	}
	p, ok := b.processor.(columnsSQLProcessor)
	if !ok {
		return b.processor.ProcessColumns(rows), nil
	}
	sql, err := b.compile(ctx, func(c *Compiler) string { return g.CompileSQLCreateStatement(c, schema, table, "table") })
	if err != nil {
		return nil, err
	}
	v, err := b.conn.Scalar(ctx, sql)
	if err != nil {
		return nil, err
	}
	return p.ProcessColumnsSQL(rows, sqliteString(v)), nil
}

func sqliteString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return fmt.Sprint(x)
	}
}

// sqliteMemory reports whether path names an in-memory database.
func sqliteMemory(path string) bool {
	return path == "" || path == ":memory:" || strings.Contains(path, "?mode=memory") ||
		strings.Contains(path, "&mode=memory") || strings.HasPrefix(path, "file::memory:")
}

// DropAllTables drops everything in each schema: a database file is
// emptied; an in-memory database has its sqlite_master rows deleted (with
// writable_schema on) and is vacuumed.
func (d SQLiteDialect) DropAllTables(ctx context.Context, b *Builder) error {
	return d.dropAll(ctx, b, true)
}

// DropAllViews deletes the views of each schema from sqlite_master and
// vacuums it.
func (d SQLiteDialect) DropAllViews(ctx context.Context, b *Builder) error {
	return d.dropAll(ctx, b, false)
}

func (d SQLiteDialect) dropAll(ctx context.Context, b *Builder, tables bool) error {
	schemas, err := d.CurrentSchemaListing(ctx, b)
	if err != nil {
		return err
	}
	g := sqliteGrammarOf(b)
	for _, schema := range schemas {
		if tables {
			path, err := d.schemaPath(ctx, b, schema)
			if err != nil {
				return err
			}
			if !sqliteMemory(path) {
				if err := d.RefreshDatabaseFile(path); err != nil {
					return err
				}
				continue
			}
		}
		// writable_schema is a per-connection setting: run the statements
		// in one transaction so they share a pooled connection.
		err := b.conn.Transaction(ctx, func(ctx context.Context) error {
			if _, err := d.Pragma(ctx, b, "writable_schema", 1); err != nil {
				return err
			}
			if err := b.Statement(ctx, func(c *Compiler) string {
				if tables {
					return g.CompileDropAllTables(c, schema)
				}
				return g.CompileDropAllViews(c, schema)
			}); err != nil {
				return err
			}
			_, err := d.Pragma(ctx, b, "writable_schema", 0)
			return err
		})
		if err != nil {
			return err
		}
		if err := b.Statement(ctx, func(c *Compiler) string { return g.CompileRebuild(c, schema) }); err != nil {
			return err
		}
	}
	return nil
}

// schemaPath returns the database file of a schema: the connection's
// database for main, the attached file otherwise.
func (SQLiteDialect) schemaPath(ctx context.Context, b *Builder, schema string) (string, error) {
	if schema == "main" {
		return b.conn.Config().Database, nil
	}
	all, err := b.GetSchemas(ctx)
	if err != nil {
		return "", err
	}
	for _, s := range all {
		if s.Name == schema {
			return s.Path, nil
		}
	}
	return "", nil
}

// Pragma reads a pragma (no value) or sets it.
func (SQLiteDialect) Pragma(ctx context.Context, b *Builder, key string, value ...any) (any, error) {
	sql := sqliteGrammarOf(b).Pragma(key, value...)
	if len(value) == 0 || value[0] == nil {
		return b.conn.Scalar(ctx, sql)
	}
	return nil, b.conn.Statement(ctx, sql)
}

// RefreshDatabaseFile empties a database file.
func (SQLiteDialect) RefreshDatabaseFile(path string) error {
	return os.WriteFile(path, nil, 0o644)
}

// CurrentSchemaListing returns "main".
func (SQLiteDialect) CurrentSchemaListing(context.Context, *Builder) ([]string, error) {
	return []string{"main"}, nil
}

// CurrentSchemaName returns "main".
func (SQLiteDialect) CurrentSchemaName(context.Context, *Builder) (string, error) {
	return "main", nil
}

// ServerVersion reads sqlite_version().
func (SQLiteDialect) ServerVersion(ctx context.Context, b *Builder) (string, error) {
	v, err := b.conn.Scalar(ctx, "select sqlite_version()")
	if err != nil {
		return "", err
	}
	return sqliteString(v), nil
}
