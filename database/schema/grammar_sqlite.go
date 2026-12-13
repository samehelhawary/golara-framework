package schema

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

func init() {
	Register("sqlite", SQLiteGrammar{}, SQLiteDialect{})
}

// SQLiteGrammar is the SQLite schema grammar. SQLite cannot alter most of
// a table in place, so changing columns, primary keys and foreign keys
// recreates the table (see AlterCommands and sqliteState).
type SQLiteGrammar struct{ BaseGrammar }

var (
	_ Grammar      = SQLiteGrammar{}
	_ AlterGrammar = SQLiteGrammar{}
)

var (
	sqliteModifiers = []string{"Increment", "Nullable", "Default", "Collate", "VirtualAs", "StoredAs"}
	sqliteSerials   = []string{"bigInteger", "integer", "mediumInteger", "smallInteger", "tinyInteger"}

	errSQLiteSpatialIndexes   = errUnsupported("spatial indexes")
	errSQLiteDropForeignNamed = errUnsupported("dropping foreign keys by name")
	errSQLiteAlterPrimary     = errors.New("schema: SQLite does not support altering primary keys")
	errSQLiteComputed         = errors.New("schema: this database driver requires a type, see the VirtualAs / StoredAs modifiers")
)

// QueryGrammar returns query.SQLiteGrammar.
func (SQLiteGrammar) QueryGrammar() query.Grammar { return query.SQLiteGrammar{} }

// Modifiers returns the SQLite column modifiers.
func (SQLiteGrammar) Modifiers() []string { return sqliteModifiers }

// AlterCommands returns the commands that recreate the table: change,
// primary, dropPrimary, foreign, dropForeign, and dropColumn before SQLite
// 3.35.
func (SQLiteGrammar) AlterCommands(c *Compiler) []string {
	cmds := []string{CmdChange, CmdPrimary, CmdDropPrimary, CmdForeign, CmdDropForeign}
	if versionLess(c.ServerVersion(), "3.35") {
		cmds = append(cmds, CmdDropColumn)
	}
	return cmds
}

// NewBlueprintState reads the table's current columns, indexes and
// foreign keys.
func (SQLiteGrammar) NewBlueprintState(c *Compiler, bp *Blueprint) (BlueprintState, error) {
	return newSQLiteState(c, bp)
}

// --- inspection ------------------------------------------------------------------

func sqliteSchema(schema string) string {
	if schema == "" {
		return "main"
	}
	return schema
}

// CompileSQLCreateStatement selects the SQL that created an object (typ is
// "table", "view", "index"...).
func (SQLiteGrammar) CompileSQLCreateStatement(c *Compiler, schema, name, typ string) string {
	return fmt.Sprintf(`select "sql" from %s.sqlite_master where type = %s and name = %s`,
		c.WrapValue(sqliteSchema(schema)), quoteString(typ), quoteString(name))
}

// CompileDbstatExists checks whether the dbstat virtual table is
// available (table sizes need it).
func (SQLiteGrammar) CompileDbstatExists(*Compiler) string {
	return "select exists (select 1 from pragma_compile_options where compile_options = 'ENABLE_DBSTAT_VTAB') as enabled"
}

// CompileSchemas lists the attached databases.
func (SQLiteGrammar) CompileSchemas(*Compiler) string {
	return `select name, file as path, name = 'main' as "default" from pragma_database_list order by name`
}

// CompileTableExists checks sqlite_master for the table.
func (SQLiteGrammar) CompileTableExists(c *Compiler, schema, table string) string {
	return fmt.Sprintf(`select exists (select 1 from %s.sqlite_master where name = %s and type = 'table') as "exists"`,
		c.WrapValue(sqliteSchema(schema)), quoteString(table))
}

// CompileTables lists the tables without their sizes.
func (g SQLiteGrammar) CompileTables(c *Compiler, schemas []string) string {
	return g.CompileTablesWithSize(c, schemas, false)
}

// CompileTablesWithSize lists the tables of schemas (all attached ones when
// empty) through pragma_table_list (SQLite 3.37+), with their sizes when
// withSize is true.
func (SQLiteGrammar) CompileTablesWithSize(_ *Compiler, schemas []string, withSize bool) string {
	var sb strings.Builder
	sb.WriteString("select tl.name as name, tl.schema as schema")
	if withSize {
		sb.WriteString(", (select sum(s.pgsize) from (select tl.name as name union select il.name as name from " +
			"pragma_index_list(tl.name, tl.schema) as il) as es join dbstat(tl.schema) as s on s.name = es.name) as size")
	}
	sb.WriteString(" from pragma_table_list as tl where")
	switch len(schemas) {
	case 0:
	case 1:
		sb.WriteString(" tl.schema = " + quoteString(schemas[0]) + " and")
	default:
		sb.WriteString(" tl.schema in (" + quoteStrings(schemas) + ") and")
	}
	sb.WriteString(` tl.type in ('table', 'virtual') and tl.name not like 'sqlite\_%' escape '\' order by tl.schema, tl.name`)
	return sb.String()
}

// CompileLegacyTables lists the tables of one schema from sqlite_master,
// for SQLite before 3.37.
func (SQLiteGrammar) CompileLegacyTables(c *Compiler, schema string, withSize bool) string {
	if withSize {
		return fmt.Sprintf("select m.tbl_name as name, %s as schema, sum(s.pgsize) as size from %s.sqlite_master as m "+
			"join dbstat(%s) as s on s.name = m.name "+
			`where m.type in ('table', 'index') and m.tbl_name not like 'sqlite\_%%' escape '\' `+
			"group by m.tbl_name order by m.tbl_name",
			quoteString(schema), c.WrapValue(schema), quoteString(schema))
	}
	return fmt.Sprintf("select name, %s as schema from %s.sqlite_master "+
		`where type = 'table' and name not like 'sqlite\_%%' escape '\' order by name`,
		quoteString(schema), c.WrapValue(schema))
}

// CompileViews lists the views of the first schema (main when none is
// given); SQLiteDialect lists each schema in turn.
func (g SQLiteGrammar) CompileViews(c *Compiler, schemas []string) string {
	return g.CompileSchemaViews(c, firstOr(schemas, "main"))
}

// CompileSchemaViews lists the views of one schema.
func (SQLiteGrammar) CompileSchemaViews(c *Compiler, schema string) string {
	return fmt.Sprintf("select name, %s as schema, sql as definition from %s.sqlite_master where type = 'view' order by name",
		quoteString(schema), c.WrapValue(schema))
}

// CompileColumns lists the columns of a table through pragma_table_xinfo.
func (SQLiteGrammar) CompileColumns(_ *Compiler, schema, table string) string {
	return fmt.Sprintf(`select name, type, not "notnull" as "nullable", dflt_value as "default", pk as "primary", hidden as "extra" `+
		"from pragma_table_xinfo(%s, %s) order by cid asc", quoteString(table), quoteString(sqliteSchema(schema)))
}

// CompileIndexes lists the indexes of a table, including its primary key.
func (SQLiteGrammar) CompileIndexes(_ *Compiler, schema, table string) string {
	t, s := quoteString(table), quoteString(sqliteSchema(schema))
	return fmt.Sprintf(`select 'primary' as name, group_concat(col) as columns, 1 as "unique", 1 as "primary" `+
		"from (select name as col from pragma_table_xinfo(%s, %s) where pk > 0 order by pk, cid) group by name "+
		`union select name, group_concat(col) as columns, "unique", origin = 'pk' as "primary" `+
		"from (select il.*, ii.name as col from pragma_index_list(%s, %s) il, pragma_index_info(il.name, %s) ii order by il.seq, ii.seqno) "+
		`group by name, "unique", "primary"`, t, s, t, s, s)
}

// CompileForeignKeys lists the foreign keys of a table.
func (SQLiteGrammar) CompileForeignKeys(_ *Compiler, schema, table string) string {
	s := quoteString(sqliteSchema(schema))
	return fmt.Sprintf(`select group_concat("from") as columns, %s as foreign_schema, "table" as foreign_table, `+
		`group_concat("to") as foreign_columns, on_update, on_delete `+
		"from (select * from pragma_foreign_key_list(%s, %s) order by id desc, seq) "+
		`group by id, "table", on_update, on_delete`, s, quoteString(table), s)
}

// SupportsSchemaTransactions returns false, as the source framework's
// SQLite grammar does, so migrations run without a transaction on SQLite.
// SQLite can roll DDL back, but it ignores "pragma foreign_keys" inside a
// transaction, and the table rebuild behind a column change, a new
// primary key or a foreign key change turns the foreign keys off around
// its "drop table". In a transaction they would stay on, and dropping the
// old table would run the ON DELETE actions of the tables that reference
// it: a cascade would delete their rows.
func (SQLiteGrammar) SupportsSchemaTransactions() bool { return false }

// CompileEnableForeignKeyConstraints compiles "pragma foreign_keys = 1".
func (g SQLiteGrammar) CompileEnableForeignKeyConstraints(*Compiler) string {
	return g.Pragma("foreign_keys", 1)
}

// CompileDisableForeignKeyConstraints compiles "pragma foreign_keys = 0".
func (g SQLiteGrammar) CompileDisableForeignKeyConstraints(*Compiler) string {
	return g.Pragma("foreign_keys", 0)
}

// Pragma compiles "pragma key" or, with a value, "pragma key = value".
func (SQLiteGrammar) Pragma(key string, value ...any) string {
	if len(value) == 0 || value[0] == nil {
		return "pragma " + key
	}
	return fmt.Sprintf("pragma %s = %v", key, value[0])
}

// CompileDropAllTables deletes the tables, indexes and triggers of a
// schema from sqlite_master (run with writable_schema on).
func (SQLiteGrammar) CompileDropAllTables(c *Compiler, schema string) string {
	return "delete from " + c.WrapValue(sqliteSchema(schema)) + ".sqlite_master where type in ('table', 'index', 'trigger')"
}

// CompileDropAllViews deletes the views of a schema from sqlite_master.
func (SQLiteGrammar) CompileDropAllViews(c *Compiler, schema string) string {
	return "delete from " + c.WrapValue(sqliteSchema(schema)) + ".sqlite_master where type in ('view')"
}

// CompileRebuild compiles "vacuum schema".
func (SQLiteGrammar) CompileRebuild(c *Compiler, schema string) string {
	return "vacuum " + c.WrapValue(sqliteSchema(schema))
}

// --- commands ----------------------------------------------------------------------

// CompileCommand compiles the SQLite commands. Changes, primary keys and
// foreign keys compile nothing on their own: they are part of the create
// statement or of the table recreation ("alter").
func (g SQLiteGrammar) CompileCommand(c *Compiler, bp *Blueprint, cmd *Command) []string {
	one := func(s string) []string { return []string{s} }
	switch cmd.Name {
	case CmdCreate:
		return one(g.compileCreate(c, bp))
	case CmdAdd:
		return one("alter table " + c.WrapTable(bp) + " add column " + ColumnSQL(c, bp, cmd.Column))
	case CmdAlter:
		return g.compileAlter(c, bp)
	case CmdChange, CmdPrimary, CmdForeign, CmdDropPrimary:
		return nil
	case CmdUnique:
		return one(g.compileIndex(c, bp, cmd.Index, cmd.Columns, true))
	case CmdIndex:
		return one(g.compileIndex(c, bp, cmd.Index, cmd.Columns, false))
	case CmdSpatialIndex, CmdDropSpatialIndex:
		c.Fail(errSQLiteSpatialIndexes)
		return nil
	case CmdDrop:
		return one("drop table " + c.WrapTable(bp))
	case CmdDropIfExists:
		return one("drop table if exists " + c.WrapTable(bp))
	case CmdDropColumn:
		if versionLess(c.ServerVersion(), "3.35") {
			return nil // part of the table recreation
		}
		table := c.WrapTable(bp)
		cols := prefixArray("drop column", c.WrapArray(cmd.Columns))
		out := make([]string, len(cols))
		for i, col := range cols {
			out[i] = "alter table " + table + " " + col
		}
		return out
	case CmdDropUnique, CmdDropIndex:
		return one(g.compileDropIndex(c, bp, cmd.Index))
	case CmdDropForeign:
		if len(cmd.Columns) == 0 {
			c.Fail(errSQLiteDropForeignNamed)
		}
		return nil
	case CmdRename:
		return one("alter table " + c.WrapTable(bp) + " rename to " + c.WrapTable(cmd.To))
	case CmdRenameIndex:
		return g.compileRenameIndex(c, bp, cmd)
	}
	return g.BaseGrammar.CompileCommand(c, bp, cmd)
}

func (g SQLiteGrammar) compileCreate(c *Compiler, bp *Blueprint) string {
	create := "create"
	if bp.IsTemporary {
		create = "create temporary"
	}
	var primary *Command
	if ps := bp.CommandsNamed(CmdPrimary); len(ps) > 0 {
		primary = ps[0]
	}
	return create + " table " + c.WrapTable(bp) + " (" + strings.Join(ColumnsSQL(c, bp), ", ") +
		g.foreignKeys(c, bp.CommandsNamed(CmdForeign)) + g.primaryKey(c, primary) + ")"
}

// foreignKeys returns the foreign key clauses of a create statement.
func (SQLiteGrammar) foreignKeys(c *Compiler, keys []*Command) string {
	var sb strings.Builder
	for _, fk := range keys {
		on := any(fk.On)
		if e, ok := fk.Get(sqliteOnExpression).(database.Expression); ok {
			on = e
		}
		sb.WriteString(", foreign key(" + c.Columnize(fk.Columns) + ") references " + c.WrapTable(on) +
			"(" + c.ColumnizeStrings(fk.References) + ")")
		if fk.OnDelete != "" {
			sb.WriteString(" on delete " + fk.OnDelete)
		}
		if fk.OnUpdate != "" {
			sb.WriteString(" on update " + fk.OnUpdate)
		}
	}
	return sb.String()
}

// primaryKey returns the primary key clause of a create statement.
func (SQLiteGrammar) primaryKey(c *Compiler, primary *Command) string {
	if primary == nil {
		return ""
	}
	return ", primary key (" + c.Columnize(primary.Columns) + ")"
}

// schemaAndTable splits the blueprint's table into its schema and name.
func schemaAndTable(c *Compiler, bp *Blueprint) (schema, table string) {
	schema, table, err := c.Builder.ParseSchemaAndTable(bp.table, "")
	c.Fail(err)
	return schema, table
}

func (SQLiteGrammar) compileIndex(c *Compiler, bp *Blueprint, index string, columns []any, unique bool) string {
	schema, table := schemaAndTable(c, bp)
	create := "create index "
	if unique {
		create = "create unique index "
	}
	return create + sqliteSchemaPrefix(c, schema) + c.Wrap(index) + " on " + c.WrapTable(table) + " (" + c.Columnize(columns) + ")"
}

func (SQLiteGrammar) compileDropIndex(c *Compiler, bp *Blueprint, index string) string {
	schema, _ := schemaAndTable(c, bp)
	return "drop index " + sqliteSchemaPrefix(c, schema) + c.Wrap(index)
}

func sqliteSchemaPrefix(c *Compiler, schema string) string {
	if schema == "" {
		return ""
	}
	return c.WrapValue(schema) + "."
}

// compileRenameIndex drops the index and creates it again with the new
// name, reading its columns from the database.
func (g SQLiteGrammar) compileRenameIndex(c *Compiler, bp *Blueprint, cmd *Command) []string {
	indexes, err := c.Builder.GetIndexes(c.Ctx, bp.table)
	if err != nil {
		c.Fail(err)
		return nil
	}
	i := slices.IndexFunc(indexes, func(x query.IndexInfo) bool { return x.Name == cmd.From })
	if i < 0 {
		c.Fail(fmt.Errorf("schema: index [%s] does not exist", cmd.From))
		return nil
	}
	idx := indexes[i]
	if idx.Primary {
		c.Fail(errSQLiteAlterPrimary)
		return nil
	}
	return []string{
		g.compileDropIndex(c, bp, idx.Name),
		g.compileIndex(c, bp, cmd.To, toAny(idx.Columns), idx.Unique),
	}
}

// compileAlter recreates the table from the blueprint state: a temporary
// table with the new definition, the rows copied over, the old table
// dropped and the new one renamed, then the indexes created again. Foreign
// key checks are suspended around it when they are enabled.
func (g SQLiteGrammar) compileAlter(c *Compiler, bp *Blueprint) []string {
	st, ok := bp.State().(*sqliteState)
	if !ok || st == nil {
		c.Fail(errors.New("schema: altering a SQLite table needs the blueprint state"))
		return nil
	}
	var (
		names, columns []string
		autoIncrement  bool
	)
	for _, col := range st.Columns {
		name := c.Wrap(col)
		if col.AutoIncrementValue {
			autoIncrement = true
		}
		if !sqliteGenerated(col) {
			names = append(names, name)
		}
		typ, _ := col.Get(sqliteFullType).(string)
		if typ == "" {
			typ = c.G.ColumnType(c, col)
		}
		columns = append(columns, addModifiers(c, bp, col, name+" "+typ))
	}
	var indexes []string
	for _, idx := range st.Indexes {
		if strings.HasPrefix(idx.Index, "sqlite_") {
			continue
		}
		indexes = append(indexes, g.compileIndex(c, bp, idx.Index, idx.Columns, idx.Name == CmdUnique))
	}

	schema, tableName := schemaAndTable(c, bp)
	temp := sqliteSchemaPrefix(c, schema) + c.WrapValue("__temp__"+c.Prefix()+tableName)
	table := c.WrapTable(bp)
	names2 := strings.Join(names, ", ")

	fkEnabled := false
	if conn := c.Builder.Connection(); conn != nil {
		v, err := conn.Scalar(c.Ctx, g.Pragma("foreign_keys"))
		c.Fail(err)
		fkEnabled = truthy(v)
	}

	primary := ""
	if !autoIncrement {
		primary = g.primaryKey(c, st.PrimaryKey)
	}
	var out []string
	if fkEnabled {
		out = append(out, g.CompileDisableForeignKeyConstraints(c))
	}
	out = append(out,
		"create table "+temp+" ("+strings.Join(columns, ", ")+g.foreignKeys(c, st.ForeignKeys)+primary+")",
		"insert into "+temp+" ("+names2+") select "+names2+" from "+table,
		"drop table "+table,
		"alter table "+temp+" rename to "+c.WrapTable(tableName),
	)
	out = append(out, indexes...)
	if fkEnabled {
		out = append(out, g.CompileEnableForeignKeyConstraints(c))
	}
	return out
}

func sqliteGenerated(col *ColumnDefinition) bool {
	return col.VirtualAsValue != nil || col.VirtualAsJSONValue != "" || col.StoredAsValue != nil || col.StoredAsJSONValue != ""
}

// --- types -------------------------------------------------------------------------

// ColumnType returns the SQLite type of a column.
func (g SQLiteGrammar) ColumnType(c *Compiler, col *ColumnDefinition) string {
	switch col.Type {
	case "char", "string", "uuid", "ipAddress", "macAddress":
		return "varchar"
	case "tinyText", "text", "mediumText", "longText":
		return "text"
	case "integer", "bigInteger", "mediumInteger", "tinyInteger", "smallInteger":
		return "integer"
	case "float":
		return "float"
	case "double":
		return "double"
	case "decimal":
		return "numeric"
	case "boolean":
		return "tinyint(1)"
	case "enum":
		return fmt.Sprintf(`varchar check ("%s" in (%s))`, col.Name, quoteStrings(col.Allowed))
	case "json":
		if truthy(c.ConfigValue("use_native_json")) {
			return "json"
		}
		return "text"
	case "jsonb":
		if truthy(c.ConfigValue("use_native_jsonb")) {
			return "jsonb"
		}
		return "text"
	case "date":
		if col.UseCurrentValue {
			col.DefaultValue = database.Raw("CURRENT_DATE")
		}
		return "date"
	case "dateTime", "dateTimeTz", "timestamp", "timestampTz":
		if col.UseCurrentValue {
			col.DefaultValue = database.Raw("CURRENT_TIMESTAMP")
		}
		return "datetime"
	case "time", "timeTz":
		return "time"
	case "year":
		if col.UseCurrentValue {
			col.DefaultValue = database.Raw("(CAST(strftime('%Y', 'now') AS INTEGER))")
		}
		return "integer"
	case "binary":
		return "blob"
	case "geometry", "geography":
		return "geometry"
	case "computed":
		c.Fail(errSQLiteComputed)
		return ""
	}
	return g.BaseGrammar.ColumnType(c, col)
}

// Modify returns the SQL of a SQLite column modifier.
func (SQLiteGrammar) Modify(c *Compiler, _ *Blueprint, col *ColumnDefinition, modifier string) []string {
	switch modifier {
	case "Increment":
		if slices.Contains(sqliteSerials, col.Type) && col.AutoIncrementValue {
			return []string{" primary key autoincrement"}
		}
	case "Nullable":
		if !sqliteGenerated(col) {
			if col.IsNullable() {
				return nil
			}
			return []string{" not null"}
		}
		if col.NullableValue != nil && !*col.NullableValue {
			return []string{" not null"}
		}
	case "Default":
		if col.DefaultValue != nil && col.VirtualAsValue == nil && col.VirtualAsJSONValue == "" && col.StoredAsValue == nil {
			return []string{" default " + c.DefaultValue(col.DefaultValue)}
		}
	case "Collate":
		if col.CollationValue != "" {
			return []string{" collate '" + col.CollationValue + "'"}
		}
	case "VirtualAs":
		if expr := sqliteGeneratedExpr(c, col.VirtualAsJSONValue, col.VirtualAsValue); expr != "" {
			return []string{" as (" + expr + ")"}
		}
	case "StoredAs":
		if expr := sqliteGeneratedExpr(c, col.StoredAsJSONValue, col.StoredAsValue); expr != "" {
			return []string{" as (" + expr + ") stored"}
		}
	}
	return nil
}

// sqliteGeneratedExpr returns the expression of a generated column: a JSON
// path (wrapped as json_extract when it is a selector) or an expression.
func sqliteGeneratedExpr(c *Compiler, jsonPath string, expr any) string {
	if jsonPath != "" {
		if query.IsJSONSelector(jsonPath) {
			q := c.Query()
			return q.G.WrapJSONSelector(q, jsonPath)
		}
		return jsonPath
	}
	if expr != nil {
		return c.Value(expr)
	}
	return ""
}
