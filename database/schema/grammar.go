package schema

import (
	"context"
	"database/sql/driver"
	"fmt"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// Compiler carries the state of one compilation: the outermost grammar
// (so BaseGrammar's shared steps reach a dialect's overrides), the builder
// (connection, configuration, table prefix), the context for lookups a
// grammar makes while compiling, and the first error.
type Compiler struct {
	G       Grammar
	Builder *Builder
	Ctx     context.Context
	q       *query.Compiler
	err     error
}

// NewCompiler returns a compiler for g on b.
func NewCompiler(ctx context.Context, g Grammar, b *Builder) *Compiler {
	prefix := ""
	if b != nil && b.conn != nil {
		prefix = b.conn.TablePrefix()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return &Compiler{G: g, Builder: b, Ctx: ctx, q: query.NewCompiler(g.QueryGrammar(), prefix)}
}

// Fail records err if no error was recorded yet.
func (c *Compiler) Fail(err error) {
	if c.err == nil && err != nil {
		c.err = err
	}
}

// Err returns the first error recorded (including identifier errors from
// the query grammar).
func (c *Compiler) Err() error {
	if c.err != nil {
		return c.err
	}
	return c.q.Err()
}

// Query returns the query compiler used for identifiers.
func (c *Compiler) Query() *query.Compiler { return c.q }

// Prefix returns the table prefix of the connection.
func (c *Compiler) Prefix() string { return c.q.Prefix }

// Config returns a connection option ("" when unset).
func (c *Compiler) Config(key string) string {
	if c.Builder == nil || c.Builder.conn == nil {
		return ""
	}
	return c.Builder.conn.Config().String(key)
}

// ConfigValue returns a raw connection option.
func (c *Compiler) ConfigValue(key string) any {
	if c.Builder == nil || c.Builder.conn == nil {
		return nil
	}
	return c.Builder.conn.Config().Options[key]
}

// ServerVersion returns the database server version, "" when unknown.
func (c *Compiler) ServerVersion() string {
	if c.Builder == nil {
		return ""
	}
	return c.Builder.ServerVersion(c.Ctx)
}

// Wrap wraps a column name (a string, *ColumnDefinition or Expression).
func (c *Compiler) Wrap(v any) string {
	if col, ok := v.(*ColumnDefinition); ok {
		v = col.Name
	}
	return c.q.Wrap(v)
}

// WrapTable wraps a table name (a string, *Blueprint or Expression) with
// the table prefix.
func (c *Compiler) WrapTable(v any) string {
	if bp, ok := v.(*Blueprint); ok {
		v = bp.table
	}
	return c.q.WrapTable(v)
}

// WrapValue quotes one identifier.
func (c *Compiler) WrapValue(v string) string { return c.G.QueryGrammar().WrapValue(v) }

// WrapArray wraps each column name.
func (c *Compiler) WrapArray(cols []any) []string {
	out := make([]string, len(cols))
	for i, col := range cols {
		out[i] = c.Wrap(col)
	}
	return out
}

// Columnize wraps and joins column names with ", ".
func (c *Compiler) Columnize(cols []any) string { return strings.Join(c.WrapArray(cols), ", ") }

// ColumnizeStrings wraps and joins column names with ", ".
func (c *Compiler) ColumnizeStrings(cols []string) string { return c.Columnize(toAny(cols)) }

// Value returns the SQL of an expression, or v as a string.
func (c *Compiler) Value(v any) string { return c.q.Value(v) }

// QuoteString quotes s with single quotes, as the source framework does
// (without escaping).
func QuoteString(s string) string { return "'" + s + "'" }

// QuoteStrings quotes each string and joins them with ", ".
func QuoteStrings(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = QuoteString(s)
	}
	return strings.Join(q, ", ")
}

// EscapeString doubles the single quotes of s and wraps it in quotes.
func EscapeString(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// PrefixArray prepends prefix and a space to each value.
func PrefixArray(prefix string, values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = prefix + " " + v
	}
	return out
}

// DefaultValue formats a column default: an Expression is inserted as is,
// a bool becomes '1' or '0', and anything else is quoted as a string (a
// driver.Valuer through its value, a fmt.Stringer through String).
func (c *Compiler) DefaultValue(v any) string {
	switch x := v.(type) {
	case database.Expression, *database.Expression, query.GrammarExpression:
		return c.Value(x)
	case bool:
		if x {
			return "'1'"
		}
		return "'0'"
	case string:
		return EscapeString(x)
	case driver.Valuer:
		dv, err := x.Value()
		if err != nil {
			c.Fail(err)
			return "''"
		}
		return c.DefaultValue(dv)
	case fmt.Stringer:
		return EscapeString(x.String())
	case []byte:
		return EscapeString(string(x))
	default:
		return EscapeString(fmt.Sprint(x))
	}
}

// Grammar compiles blueprints and schema queries for one database.
// Implementations embed BaseGrammar and override what differs; shared code
// calls overridable steps through c.G.
type Grammar interface {
	// QueryGrammar is the query grammar used to quote identifiers.
	QueryGrammar() query.Grammar
	// Modifiers lists the column modifiers, in order, that Modify applies.
	Modifiers() []string
	// FluentCommands lists commands added for every column (e.g. "comment").
	FluentCommands() []string
	// SupportsSchemaTransactions reports whether DDL can run in a
	// transaction.
	SupportsSchemaTransactions() bool

	// CompileCommand compiles one blueprint command. It returns nil for a
	// command the grammar does not compile (the command is skipped).
	CompileCommand(c *Compiler, bp *Blueprint, cmd *Command) []string
	// ColumnType returns the SQL type of a column.
	ColumnType(c *Compiler, col *ColumnDefinition) string
	// Modify returns the SQL of one column modifier (several parts when a
	// changed column needs several clauses), or nil.
	Modify(c *Compiler, bp *Blueprint, col *ColumnDefinition, modifier string) []string

	CompileCreateDatabase(c *Compiler, name string) string
	CompileDropDatabaseIfExists(c *Compiler, name string) string
	CompileSchemas(c *Compiler) string
	// CompileTableExists returns "" when the database has no direct query
	// (the builder then searches the table listing).
	CompileTableExists(c *Compiler, schema, table string) string
	CompileTables(c *Compiler, schemas []string) string
	CompileViews(c *Compiler, schemas []string) string
	CompileTypes(c *Compiler, schemas []string) string
	CompileColumns(c *Compiler, schema, table string) string
	CompileIndexes(c *Compiler, schema, table string) string
	CompileForeignKeys(c *Compiler, schema, table string) string
	CompileEnableForeignKeyConstraints(c *Compiler) string
	CompileDisableForeignKeyConstraints(c *Compiler) string
}

// UnsupportedError reports a schema operation the database cannot run.
type UnsupportedError struct {
	Feature string
}

func (e *UnsupportedError) Error() string {
	return "schema: this database driver does not support " + e.Feature
}

// Unsupported returns an *UnsupportedError for feature.
func Unsupported(feature string) error { return &UnsupportedError{Feature: feature} }

// BaseGrammar is the shared schema grammar. Used alone it quotes
// identifiers with double quotes and compiles only the commands every
// database shares.
type BaseGrammar struct{}

var _ Grammar = BaseGrammar{}

// QueryGrammar returns query.BaseGrammar.
func (BaseGrammar) QueryGrammar() query.Grammar { return query.BaseGrammar{} }

// Modifiers returns no modifiers.
func (BaseGrammar) Modifiers() []string { return nil }

// FluentCommands returns no fluent commands.
func (BaseGrammar) FluentCommands() []string { return nil }

// SupportsSchemaTransactions returns false.
func (BaseGrammar) SupportsSchemaTransactions() bool { return false }

// CompileCommand compiles the commands every database shares (rename
// column, foreign key) and fails for the features the base grammar lacks.
func (g BaseGrammar) CompileCommand(c *Compiler, bp *Blueprint, cmd *Command) []string {
	switch cmd.Name {
	case CmdRenameColumn:
		return []string{g.CompileRenameColumn(c, bp, cmd)}
	case CmdForeign:
		return []string{g.CompileForeign(c, bp, cmd)}
	case CmdChange:
		c.Fail(Unsupported("modifying columns"))
	case CmdFulltext:
		c.Fail(Unsupported("fulltext index creation"))
	case CmdDropFullText:
		c.Fail(Unsupported("fulltext index removal"))
	case CmdDropForeign:
		c.Fail(Unsupported("dropping foreign keys"))
	case CmdVectorIndex, CmdDropVectorIndex:
		c.Fail(Unsupported("vector indexes"))
	}
	return nil
}

// CompileRenameColumn compiles "alter table ... rename column ... to ...".
func (BaseGrammar) CompileRenameColumn(c *Compiler, bp *Blueprint, cmd *Command) string {
	return "alter table " + c.WrapTable(bp) + " rename column " + c.Wrap(cmd.From) + " to " + c.Wrap(cmd.To)
}

// CompileForeign compiles "alter table ... add constraint ... foreign key".
func (BaseGrammar) CompileForeign(c *Compiler, bp *Blueprint, cmd *Command) string {
	var sb strings.Builder
	sb.WriteString("alter table ")
	sb.WriteString(c.WrapTable(bp))
	sb.WriteString(" add constraint ")
	sb.WriteString(c.Wrap(cmd.Index))
	sb.WriteString(" foreign key (")
	sb.WriteString(c.Columnize(cmd.Columns))
	sb.WriteString(") references ")
	sb.WriteString(c.WrapTable(cmd.On))
	sb.WriteString(" (")
	sb.WriteString(c.ColumnizeStrings(cmd.References))
	sb.WriteString(")")
	if cmd.OnDelete != "" {
		sb.WriteString(" on delete " + cmd.OnDelete)
	}
	if cmd.OnUpdate != "" {
		sb.WriteString(" on update " + cmd.OnUpdate)
	}
	return sb.String()
}

// ColumnType handles the types every grammar shares (raw) and fails for
// the others.
func (BaseGrammar) ColumnType(c *Compiler, col *ColumnDefinition) string {
	switch col.Type {
	case "raw":
		return col.Definition
	case "computed":
		c.Fail(Unsupported("the computed type"))
	case "vector":
		c.Fail(Unsupported("the vector type"))
	case "tsvector":
		c.Fail(Unsupported("the tsvector type"))
	default:
		c.Fail(Unsupported("the " + col.Type + " type"))
	}
	return ""
}

// Modify applies no modifiers.
func (BaseGrammar) Modify(*Compiler, *Blueprint, *ColumnDefinition, string) []string { return nil }

// CompileCreateDatabase compiles "create database".
func (BaseGrammar) CompileCreateDatabase(c *Compiler, name string) string {
	return "create database " + c.WrapValue(name)
}

// CompileDropDatabaseIfExists compiles "drop database if exists".
func (BaseGrammar) CompileDropDatabaseIfExists(c *Compiler, name string) string {
	return "drop database if exists " + c.WrapValue(name)
}

// CompileSchemas fails: the base grammar cannot list schemas.
func (BaseGrammar) CompileSchemas(c *Compiler) string {
	c.Fail(Unsupported("retrieving schemas"))
	return ""
}

// CompileTableExists returns "" (search the table listing).
func (BaseGrammar) CompileTableExists(*Compiler, string, string) string { return "" }

// CompileTables fails.
func (BaseGrammar) CompileTables(c *Compiler, _ []string) string {
	c.Fail(Unsupported("retrieving tables"))
	return ""
}

// CompileViews fails.
func (BaseGrammar) CompileViews(c *Compiler, _ []string) string {
	c.Fail(Unsupported("retrieving views"))
	return ""
}

// CompileTypes fails.
func (BaseGrammar) CompileTypes(c *Compiler, _ []string) string {
	c.Fail(Unsupported("retrieving user-defined types"))
	return ""
}

// CompileColumns fails.
func (BaseGrammar) CompileColumns(c *Compiler, _, _ string) string {
	c.Fail(Unsupported("retrieving columns"))
	return ""
}

// CompileIndexes fails.
func (BaseGrammar) CompileIndexes(c *Compiler, _, _ string) string {
	c.Fail(Unsupported("retrieving indexes"))
	return ""
}

// CompileForeignKeys fails.
func (BaseGrammar) CompileForeignKeys(c *Compiler, _, _ string) string {
	c.Fail(Unsupported("retrieving foreign keys"))
	return ""
}

// CompileEnableForeignKeyConstraints fails.
func (BaseGrammar) CompileEnableForeignKeyConstraints(c *Compiler) string {
	c.Fail(Unsupported("enabling foreign key constraints"))
	return ""
}

// CompileDisableForeignKeyConstraints fails.
func (BaseGrammar) CompileDisableForeignKeyConstraints(c *Compiler) string {
	c.Fail(Unsupported("disabling foreign key constraints"))
	return ""
}

// --- shared steps for dialects --------------------------------------------

// ColumnSQL returns a column definition: the wrapped name, the type and
// the modifiers.
func ColumnSQL(c *Compiler, bp *Blueprint, col *ColumnDefinition) string {
	return AddModifiers(c, bp, col, c.Wrap(col)+" "+c.G.ColumnType(c, col))
}

// ColumnsSQL returns the definitions of the blueprint's added columns.
func ColumnsSQL(c *Compiler, bp *Blueprint) []string {
	added := bp.AddedColumns()
	out := make([]string, len(added))
	for i, col := range added {
		out[i] = ColumnSQL(c, bp, col)
	}
	return out
}

// AddModifiers appends the grammar's modifiers to sql.
func AddModifiers(c *Compiler, bp *Blueprint, col *ColumnDefinition, sql string) string {
	for _, m := range c.G.Modifiers() {
		for _, part := range c.G.Modify(c, bp, col, m) {
			sql += part
		}
	}
	return sql
}

// CompareVersions compares dotted version strings numerically like PHP's
// version_compare for plain versions: -1, 0 or 1. Text after the numbers
// ("17.2 (Debian)", "10.11.6-MariaDB") is ignored.
func CompareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
	}
	return 0
}

func versionParts(v string) []int {
	var out []int
	for _, seg := range strings.Split(strings.TrimSpace(v), ".") {
		end := 0
		for end < len(seg) && seg[end] >= '0' && seg[end] <= '9' {
			end++
		}
		if end == 0 {
			break
		}
		n, _ := strconv.Atoi(seg[:end])
		out = append(out, n)
		if end < len(seg) {
			break
		}
	}
	return out
}

// VersionLess reports whether a known version v is lower than w. An empty
// (unknown) version is never lower.
func VersionLess(v, w string) bool { return v != "" && CompareVersions(v, w) < 0 }
