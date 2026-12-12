package schema

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// Dialect is the schema builder behaviour that differs per database.
// Implementations embed BaseDialect and override what differs.
type Dialect interface {
	CreateDatabase(ctx context.Context, b *Builder, name string) error
	DropDatabaseIfExists(ctx context.Context, b *Builder, name string) error
	// GetTables lists the tables of schemas (all visible schemas when
	// empty).
	GetTables(ctx context.Context, b *Builder, schemas []string) ([]query.TableInfo, error)
	GetViews(ctx context.Context, b *Builder, schemas []string) ([]query.ViewInfo, error)
	// GetColumns lists the columns of table (already prefixed) in schema
	// ("" for the current one).
	GetColumns(ctx context.Context, b *Builder, schema, table string) ([]query.ColumnInfo, error)
	DropAllTables(ctx context.Context, b *Builder) error
	DropAllViews(ctx context.Context, b *Builder) error
	DropAllTypes(ctx context.Context, b *Builder) error
	// CurrentSchemaListing returns the schemas the connection searches, or
	// nil when the database has no such notion.
	CurrentSchemaListing(ctx context.Context, b *Builder) ([]string, error)
	CurrentSchemaName(ctx context.Context, b *Builder) (string, error)
	// ServerVersion returns the server version ("" when unknown).
	ServerVersion(ctx context.Context, b *Builder) (string, error)
}

// Driver is the schema support of one database driver.
type Driver struct {
	Grammar Grammar
	Dialect Dialect
}

var (
	driversMu sync.RWMutex
	drivers   = map[string]Driver{
		"pgsql": {Grammar: PostgresGrammar{}, Dialect: PostgresDialect{}},
	}
)

// Register sets the schema grammar and dialect of a driver. A nil dialect
// is BaseDialect.
func Register(driver string, g Grammar, d Dialect) {
	if d == nil {
		d = BaseDialect{}
	}
	driversMu.Lock()
	defer driversMu.Unlock()
	drivers[driver] = Driver{Grammar: g, Dialect: d}
}

// Lookup returns the schema support registered for a driver.
func Lookup(driver string) (Driver, bool) {
	driversMu.RLock()
	defer driversMu.RUnlock()
	d, ok := drivers[driver]
	return d, ok
}

// Builder creates, alters, drops and inspects tables on one connection.
type Builder struct {
	conn      *database.Connection
	grammar   Grammar
	dialect   Dialect
	processor query.Processor
	err       error

	versionMu sync.Mutex
	version   *string
}

// For returns the schema builder of conn, with the grammar and dialect
// registered for its driver. An unknown driver yields a builder whose
// methods return an error.
func For(conn *database.Connection) *Builder {
	d, ok := Lookup(conn.DriverName())
	var p query.Processor
	if qd, qok := query.GrammarFor(conn.DriverName()); qok {
		p = qd.Processor
	}
	b := New(conn, d.Grammar, d.Dialect, p)
	if !ok {
		b.err = fmt.Errorf("schema: no schema grammar registered for driver %q", conn.DriverName())
	}
	return b
}

// New returns a builder on conn with an explicit grammar, dialect and
// processor (nil: BaseGrammar, BaseDialect, query.BaseProcessor).
func New(conn *database.Connection, g Grammar, d Dialect, p query.Processor) *Builder {
	if g == nil {
		g = BaseGrammar{}
	}
	if d == nil {
		d = BaseDialect{}
	}
	if p == nil {
		p = query.BaseProcessor{}
	}
	return &Builder{conn: conn, grammar: g, dialect: d, processor: p}
}

// Connection returns the builder's connection.
func (b *Builder) Connection() *database.Connection { return b.conn }

// Grammar returns the schema grammar.
func (b *Builder) Grammar() Grammar { return b.grammar }

// Dialect returns the schema dialect.
func (b *Builder) Dialect() Dialect { return b.dialect }

// Processor returns the processor of the schema listings.
func (b *Builder) Processor() query.Processor { return b.processor }

// Err returns the error of a builder created for an unknown driver.
func (b *Builder) Err() error { return b.err }

func (b *Builder) compiler(ctx context.Context) *Compiler { return NewCompiler(ctx, b.grammar, b) }

// compile runs fn on a new compiler and returns its SQL or error.
func (b *Builder) compile(ctx context.Context, fn func(c *Compiler) string) (string, error) {
	if b.err != nil {
		return "", b.err
	}
	c := b.compiler(ctx)
	sql := fn(c)
	return sql, c.Err()
}

// Statement compiles fn and runs the statement.
func (b *Builder) Statement(ctx context.Context, fn func(c *Compiler) string) error {
	sql, err := b.compile(ctx, fn)
	if err != nil {
		return err
	}
	return b.conn.Statement(ctx, sql)
}

// Select compiles fn and returns the rows read from the write connection.
func (b *Builder) Select(ctx context.Context, fn func(c *Compiler) string) ([]database.Record, error) {
	sql, err := b.compile(ctx, fn)
	if err != nil {
		return nil, err
	}
	return b.conn.SelectFromWriteConnection(ctx, sql)
}

// ServerVersion returns the server version reported by the dialect,
// cached; "" when unknown.
func (b *Builder) ServerVersion(ctx context.Context) string {
	b.versionMu.Lock()
	defer b.versionMu.Unlock()
	if b.version == nil {
		v, err := b.dialect.ServerVersion(ctx, b)
		if err != nil {
			return ""
		}
		b.version = &v
	}
	return *b.version
}

// SetServerVersion overrides the server version (for compiling without a
// database, or in tests).
func (b *Builder) SetServerVersion(v string) {
	b.versionMu.Lock()
	defer b.versionMu.Unlock()
	b.version = &v
}

// --- table operations --------------------------------------------------------

// Blueprint returns a new blueprint for table.
func (b *Builder) Blueprint(table string, fn ...func(*Blueprint)) *Blueprint {
	return NewBlueprint(b, table, fn...)
}

func (b *Builder) build(ctx context.Context, bp *Blueprint) error {
	if b.err != nil {
		return b.err
	}
	return bp.Build(ctx)
}

// Create creates table.
func (b *Builder) Create(ctx context.Context, table string, fn func(*Blueprint)) error {
	bp := b.Blueprint(table)
	bp.Create()
	fn(bp)
	return b.build(ctx, bp)
}

// Table alters table.
func (b *Builder) Table(ctx context.Context, table string, fn func(*Blueprint)) error {
	return b.build(ctx, b.Blueprint(table, fn))
}

// Drop drops table.
func (b *Builder) Drop(ctx context.Context, table string) error {
	return b.build(ctx, b.Blueprint(table, func(bp *Blueprint) { bp.Drop() }))
}

// DropIfExists drops table if it exists.
func (b *Builder) DropIfExists(ctx context.Context, table string) error {
	return b.build(ctx, b.Blueprint(table, func(bp *Blueprint) { bp.DropIfExists() }))
}

// DropColumns drops columns of table.
func (b *Builder) DropColumns(ctx context.Context, table string, columns ...string) error {
	return b.Table(ctx, table, func(bp *Blueprint) { bp.DropColumn(columns...) })
}

// Rename renames a table.
func (b *Builder) Rename(ctx context.Context, from, to string) error {
	return b.build(ctx, b.Blueprint(from, func(bp *Blueprint) { bp.Rename(to) }))
}

// CreateDatabase creates a database.
func (b *Builder) CreateDatabase(ctx context.Context, name string) error {
	if b.err != nil {
		return b.err
	}
	return b.dialect.CreateDatabase(ctx, b, name)
}

// DropDatabaseIfExists drops a database if it exists.
func (b *Builder) DropDatabaseIfExists(ctx context.Context, name string) error {
	if b.err != nil {
		return b.err
	}
	return b.dialect.DropDatabaseIfExists(ctx, b, name)
}

// DropAllTables drops every table of the current schemas.
func (b *Builder) DropAllTables(ctx context.Context) error {
	if b.err != nil {
		return b.err
	}
	return b.dialect.DropAllTables(ctx, b)
}

// DropAllViews drops every view of the current schemas.
func (b *Builder) DropAllViews(ctx context.Context) error {
	if b.err != nil {
		return b.err
	}
	return b.dialect.DropAllViews(ctx, b)
}

// DropAllTypes drops every user-defined type of the current schemas.
func (b *Builder) DropAllTypes(ctx context.Context) error {
	if b.err != nil {
		return b.err
	}
	return b.dialect.DropAllTypes(ctx, b)
}

// EnableForeignKeyConstraints enables foreign key checks.
func (b *Builder) EnableForeignKeyConstraints(ctx context.Context) error {
	return b.Statement(ctx, b.grammar.CompileEnableForeignKeyConstraints)
}

// DisableForeignKeyConstraints disables foreign key checks.
func (b *Builder) DisableForeignKeyConstraints(ctx context.Context) error {
	return b.Statement(ctx, b.grammar.CompileDisableForeignKeyConstraints)
}

// WithoutForeignKeyConstraints runs fn with foreign key checks disabled,
// enabling them again afterwards.
func (b *Builder) WithoutForeignKeyConstraints(ctx context.Context, fn func(ctx context.Context) error) error {
	// The toggle is session state, so pin one pooled session for the
	// disable, fn and the enable.
	return b.conn.WithPinnedConnection(ctx, func(ctx context.Context) (err error) {
		if err := b.DisableForeignKeyConstraints(ctx); err != nil {
			return err
		}
		defer func() {
			if e := b.EnableForeignKeyConstraints(ctx); err == nil {
				err = e
			}
		}()
		return fn(ctx)
	})
}

// EnsureExtensionExists creates a Postgres extension if it does not exist,
// optionally in schema.
func (b *Builder) EnsureExtensionExists(ctx context.Context, name string, schema ...string) error {
	if b.conn.DriverName() != "pgsql" {
		return fmt.Errorf("schema: extensions are only supported by Postgres")
	}
	return b.Statement(ctx, func(c *Compiler) string {
		sql := "create extension if not exists " + c.Wrap(name)
		if s := firstOr(schema, ""); s != "" {
			sql += " schema " + c.Wrap(s)
		}
		return sql
	})
}

// EnsureVectorExtensionExists creates the Postgres "vector" extension.
func (b *Builder) EnsureVectorExtensionExists(ctx context.Context, schema ...string) error {
	return b.EnsureExtensionExists(ctx, "vector", schema...)
}

// --- inspection ----------------------------------------------------------------

// ParseSchemaAndTable splits "schema.table" into its parts. defaultSchema
// is used when the reference has no schema. A reference with more than two
// parts is an error.
func (b *Builder) ParseSchemaAndTable(reference, defaultSchema string) (schema, table string, err error) {
	segs := strings.Split(reference, ".")
	if len(segs) > 2 {
		return "", "", fmt.Errorf("schema: using three-part references is not supported, you may use a connection to %q instead", segs[0])
	}
	if len(segs) == 2 {
		return segs[0], segs[1], nil
	}
	return defaultSchema, segs[0], nil
}

// ParseSchemaAndTableCurrent is ParseSchemaAndTable with the current
// schema as the default.
func (b *Builder) ParseSchemaAndTableCurrent(ctx context.Context, reference string) (schema, table string, err error) {
	schema, table, err = b.ParseSchemaAndTable(reference, "")
	if err != nil || schema != "" {
		return schema, table, err
	}
	schema, err = b.CurrentSchemaName(ctx)
	return schema, table, err
}

// CurrentSchemaListing returns the schemas the connection searches.
func (b *Builder) CurrentSchemaListing(ctx context.Context) ([]string, error) {
	return b.dialect.CurrentSchemaListing(ctx, b)
}

// CurrentSchemaName returns the current schema ("" when none).
func (b *Builder) CurrentSchemaName(ctx context.Context) (string, error) {
	return b.dialect.CurrentSchemaName(ctx, b)
}

// prefixed parses a table reference and adds the table prefix.
func (b *Builder) prefixed(reference string) (schema, table string, err error) {
	schema, table, err = b.ParseSchemaAndTable(reference, "")
	return schema, b.conn.TablePrefix() + table, err
}

// GetSchemas lists the schemas.
func (b *Builder) GetSchemas(ctx context.Context) ([]query.SchemaInfo, error) {
	rows, err := b.Select(ctx, b.grammar.CompileSchemas)
	if err != nil {
		return nil, err
	}
	return b.processor.ProcessSchemas(rows), nil
}

// HasTable reports whether table ("table" or "schema.table") exists.
func (b *Builder) HasTable(ctx context.Context, table string) (bool, error) {
	schema, name, err := b.prefixed(table)
	if err != nil {
		return false, err
	}
	sql, err := b.compile(ctx, func(c *Compiler) string { return c.G.CompileTableExists(c, schema, name) })
	if err != nil {
		return false, err
	}
	if sql != "" {
		v, err := b.conn.Scalar(ctx, sql)
		if err != nil {
			return false, err
		}
		return truthy(v), nil
	}
	if schema == "" {
		if schema, err = b.CurrentSchemaName(ctx); err != nil {
			return false, err
		}
	}
	tables, err := b.GetTables(ctx, nonEmpty(schema)...)
	if err != nil {
		return false, err
	}
	for _, t := range tables {
		if strings.EqualFold(t.Name, name) {
			return true, nil
		}
	}
	return false, nil
}

// HasView reports whether view ("view" or "schema.view") exists.
func (b *Builder) HasView(ctx context.Context, view string) (bool, error) {
	schema, name, err := b.prefixed(view)
	if err != nil {
		return false, err
	}
	if schema == "" {
		if schema, err = b.CurrentSchemaName(ctx); err != nil {
			return false, err
		}
	}
	views, err := b.GetViews(ctx, nonEmpty(schema)...)
	if err != nil {
		return false, err
	}
	for _, v := range views {
		if strings.EqualFold(v.Name, name) {
			return true, nil
		}
	}
	return false, nil
}

func nonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

// GetTables lists the tables of schemas (all visible schemas when none
// are given).
func (b *Builder) GetTables(ctx context.Context, schemas ...string) ([]query.TableInfo, error) {
	if b.err != nil {
		return nil, b.err
	}
	return b.dialect.GetTables(ctx, b, schemas)
}

// GetTableListing returns the table names, schema-qualified when
// schemaQualified is true.
func (b *Builder) GetTableListing(ctx context.Context, schemaQualified bool, schemas ...string) ([]string, error) {
	tables, err := b.GetTables(ctx, schemas...)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(tables))
	for i, t := range tables {
		out[i] = t.Name
		if schemaQualified {
			out[i] = t.SchemaQualifiedName
		}
	}
	return out, nil
}

// GetViews lists the views of schemas.
func (b *Builder) GetViews(ctx context.Context, schemas ...string) ([]query.ViewInfo, error) {
	if b.err != nil {
		return nil, b.err
	}
	return b.dialect.GetViews(ctx, b, schemas)
}

// GetTypes lists the user-defined types of schemas.
func (b *Builder) GetTypes(ctx context.Context, schemas ...string) ([]query.TypeInfo, error) {
	rows, err := b.Select(ctx, func(c *Compiler) string { return c.G.CompileTypes(c, schemas) })
	if err != nil {
		return nil, err
	}
	return b.processor.ProcessTypes(rows), nil
}

// HasColumn reports whether table has column (case-insensitive).
func (b *Builder) HasColumn(ctx context.Context, table, column string) (bool, error) {
	return b.HasColumns(ctx, table, column)
}

// HasColumns reports whether table has all columns (case-insensitive).
func (b *Builder) HasColumns(ctx context.Context, table string, columns ...string) (bool, error) {
	listing, err := b.GetColumnListing(ctx, table)
	if err != nil {
		return false, err
	}
	for _, c := range columns {
		if !slices.ContainsFunc(listing, func(l string) bool { return strings.EqualFold(l, c) }) {
			return false, nil
		}
	}
	return true, nil
}

// WhenTableHasColumn alters table with fn when it has column.
func (b *Builder) WhenTableHasColumn(ctx context.Context, table, column string, fn func(*Blueprint)) error {
	return b.when(ctx, table, column, true, fn)
}

// WhenTableDoesntHaveColumn alters table with fn when it lacks column.
func (b *Builder) WhenTableDoesntHaveColumn(ctx context.Context, table, column string, fn func(*Blueprint)) error {
	return b.when(ctx, table, column, false, fn)
}

func (b *Builder) when(ctx context.Context, table, column string, want bool, fn func(*Blueprint)) error {
	has, err := b.HasColumn(ctx, table, column)
	if err != nil {
		return err
	}
	if has == want {
		return b.Table(ctx, table, fn)
	}
	return nil
}

// WhenTableHasIndex alters table with fn when it has the index (see
// HasIndex).
func (b *Builder) WhenTableHasIndex(ctx context.Context, table string, index any, fn func(*Blueprint), typ ...string) error {
	return b.whenIndex(ctx, table, index, true, fn, typ)
}

// WhenTableDoesntHaveIndex alters table with fn when it lacks the index.
func (b *Builder) WhenTableDoesntHaveIndex(ctx context.Context, table string, index any, fn func(*Blueprint), typ ...string) error {
	return b.whenIndex(ctx, table, index, false, fn, typ)
}

func (b *Builder) whenIndex(ctx context.Context, table string, index any, want bool, fn func(*Blueprint), typ []string) error {
	has, err := b.HasIndex(ctx, table, index, typ...)
	if err != nil {
		return err
	}
	if has == want {
		return b.Table(ctx, table, fn)
	}
	return nil
}

// GetColumnType returns the type name of column ("varchar"), or the full
// type ("varchar(255)") when fullDefinition is true.
func (b *Builder) GetColumnType(ctx context.Context, table, column string, fullDefinition ...bool) (string, error) {
	col, ok, err := b.GetColumn(ctx, table, column)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("schema: there is no column with name %q on table %q", column, table)
	}
	if len(fullDefinition) > 0 && fullDefinition[0] {
		return col.Type, nil
	}
	return col.TypeName, nil
}

// GetColumnListing returns the column names of table.
func (b *Builder) GetColumnListing(ctx context.Context, table string) ([]string, error) {
	cols, err := b.GetColumns(ctx, table)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.Name
	}
	return out, nil
}

// GetColumn returns one column of table (case-insensitive).
func (b *Builder) GetColumn(ctx context.Context, table, column string) (query.ColumnInfo, bool, error) {
	cols, err := b.GetColumns(ctx, table)
	if err != nil {
		return query.ColumnInfo{}, false, err
	}
	for _, c := range cols {
		if strings.EqualFold(c.Name, column) {
			return c, true, nil
		}
	}
	return query.ColumnInfo{}, false, nil
}

// GetColumns lists the columns of table.
func (b *Builder) GetColumns(ctx context.Context, table string) ([]query.ColumnInfo, error) {
	if b.err != nil {
		return nil, b.err
	}
	schema, name, err := b.prefixed(table)
	if err != nil {
		return nil, err
	}
	return b.dialect.GetColumns(ctx, b, schema, name)
}

// GetIndexes lists the indexes of table.
func (b *Builder) GetIndexes(ctx context.Context, table string) ([]query.IndexInfo, error) {
	schema, name, err := b.prefixed(table)
	if err != nil {
		return nil, err
	}
	rows, err := b.Select(ctx, func(c *Compiler) string { return c.G.CompileIndexes(c, schema, name) })
	if err != nil {
		return nil, err
	}
	return b.processor.ProcessIndexes(rows), nil
}

// GetIndexListing returns the index names of table.
func (b *Builder) GetIndexListing(ctx context.Context, table string) ([]string, error) {
	idx, err := b.GetIndexes(ctx, table)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(idx))
	for i, x := range idx {
		out[i] = x.Name
	}
	return out, nil
}

// HasIndex reports whether table has an index named index (a string,
// matched in lower case) or on exactly the columns index ([]string). typ
// optionally requires "primary", "unique" or an index type ("btree").
func (b *Builder) HasIndex(ctx context.Context, table string, index any, typ ...string) (bool, error) {
	t := strings.ToLower(firstOr(typ, ""))
	indexes, err := b.GetIndexes(ctx, table)
	if err != nil {
		return false, err
	}
	name, cols := indexArg(index, true)
	for _, x := range indexes {
		typeMatches := t == "" || (t == "primary" && x.Primary) || (t == "unique" && x.Unique) || t == x.Type
		if (cols == nil && x.Name == name || cols != nil && slices.Equal(x.Columns, cols)) && typeMatches {
			return true, nil
		}
	}
	return false, nil
}

func indexArg(index any, lower bool) (string, []string) {
	switch v := index.(type) {
	case []string:
		return "", v
	case string:
		if lower {
			v = strings.ToLower(v)
		}
		return v, nil
	default:
		return fmt.Sprint(v), nil
	}
}

// HasForeignKey reports whether table has a foreign key named foreignKey
// (a string) or on exactly the columns foreignKey ([]string).
func (b *Builder) HasForeignKey(ctx context.Context, table string, foreignKey any) (bool, error) {
	keys, err := b.GetForeignKeys(ctx, table)
	if err != nil {
		return false, err
	}
	name, cols := indexArg(foreignKey, false)
	for _, k := range keys {
		if cols == nil && k.Name == name || cols != nil && slices.Equal(k.Columns, cols) {
			return true, nil
		}
	}
	return false, nil
}

// GetForeignKeys lists the foreign keys of table.
func (b *Builder) GetForeignKeys(ctx context.Context, table string) ([]query.ForeignKeyInfo, error) {
	schema, name, err := b.prefixed(table)
	if err != nil {
		return nil, err
	}
	rows, err := b.Select(ctx, func(c *Compiler) string { return c.G.CompileForeignKeys(c, schema, name) })
	if err != nil {
		return nil, err
	}
	return b.processor.ProcessForeignKeys(rows), nil
}

// --- BaseDialect -------------------------------------------------------------------

// BaseDialect is the shared builder behaviour.
type BaseDialect struct{}

var _ Dialect = BaseDialect{}

// CreateDatabase runs the grammar's create database statement.
func (BaseDialect) CreateDatabase(ctx context.Context, b *Builder, name string) error {
	return b.Statement(ctx, func(c *Compiler) string { return c.G.CompileCreateDatabase(c, name) })
}

// DropDatabaseIfExists runs the grammar's drop database statement.
func (BaseDialect) DropDatabaseIfExists(ctx context.Context, b *Builder, name string) error {
	return b.Statement(ctx, func(c *Compiler) string { return c.G.CompileDropDatabaseIfExists(c, name) })
}

// GetTables runs the grammar's table listing.
func (BaseDialect) GetTables(ctx context.Context, b *Builder, schemas []string) ([]query.TableInfo, error) {
	rows, err := b.Select(ctx, func(c *Compiler) string { return c.G.CompileTables(c, schemas) })
	if err != nil {
		return nil, err
	}
	return b.processor.ProcessTables(rows), nil
}

// GetViews runs the grammar's view listing.
func (BaseDialect) GetViews(ctx context.Context, b *Builder, schemas []string) ([]query.ViewInfo, error) {
	rows, err := b.Select(ctx, func(c *Compiler) string { return c.G.CompileViews(c, schemas) })
	if err != nil {
		return nil, err
	}
	return b.processor.ProcessViews(rows), nil
}

// GetColumns runs the grammar's column listing.
func (BaseDialect) GetColumns(ctx context.Context, b *Builder, schema, table string) ([]query.ColumnInfo, error) {
	rows, err := b.Select(ctx, func(c *Compiler) string { return c.G.CompileColumns(c, schema, table) })
	if err != nil {
		return nil, err
	}
	return b.processor.ProcessColumns(rows), nil
}

// DropAllTables is unsupported.
func (BaseDialect) DropAllTables(context.Context, *Builder) error {
	return errUnsupported("dropping all tables")
}

// DropAllViews is unsupported.
func (BaseDialect) DropAllViews(context.Context, *Builder) error {
	return errUnsupported("dropping all views")
}

// DropAllTypes is unsupported.
func (BaseDialect) DropAllTypes(context.Context, *Builder) error {
	return errUnsupported("dropping all types")
}

// CurrentSchemaListing returns nil.
func (BaseDialect) CurrentSchemaListing(context.Context, *Builder) ([]string, error) { return nil, nil }

// CurrentSchemaName returns the first schema of the listing.
func (BaseDialect) CurrentSchemaName(ctx context.Context, b *Builder) (string, error) {
	l, err := b.dialect.CurrentSchemaListing(ctx, b)
	if err != nil || len(l) == 0 {
		return "", err
	}
	return l[0], nil
}

// ServerVersion returns "" (unknown).
func (BaseDialect) ServerVersion(context.Context, *Builder) (string, error) { return "", nil }
