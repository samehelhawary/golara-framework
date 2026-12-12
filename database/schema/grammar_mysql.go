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
	Register("mysql", MySQLGrammar{}, MySQLDialect{})
}

// MySQLGrammar is the MySQL schema grammar. MariaDBGrammar embeds it.
type MySQLGrammar struct{ BaseGrammar }

var (
	_ Grammar              = MySQLGrammar{}
	_ FluentPrimarySkipper = MySQLGrammar{}
)

var (
	myModifiers = []string{
		"Unsigned", "Charset", "Collate", "VirtualAs", "StoredAs", "Nullable",
		"Default", "OnUpdate", "Invisible", "Increment", "Comment", "After", "First",
	}
	mySerials          = []string{"bigInteger", "integer", "mediumInteger", "smallInteger", "tinyInteger"}
	myFluentCommands   = []string{CmdAutoIncrementStartingValues}
	myGeometrySubtypes = []string{"point", "linestring", "polygon", "geometrycollection", "multipoint", "multilinestring", "multipolygon"}
)

// errMySQLComputed is the error of the computed column type, which MySQL
// replaces with the VirtualAs / StoredAs modifiers.
var errMySQLComputed = errors.New("schema: this database driver requires a type, see the VirtualAs / StoredAs modifiers")

// mariaDBMarker is implemented by MariaDBGrammar (and grammars embedding
// it).
type mariaDBMarker interface{ isMariaDB() }

// myIsMaria reports whether the grammar compiles for MariaDB: a MariaDB
// grammar, or a MySQL connection whose server reports MariaDB.
func myIsMaria(c *Compiler) bool {
	if _, ok := c.G.(mariaDBMarker); ok {
		return true
	}
	return strings.Contains(c.ServerVersion(), "MariaDB")
}

// myCurrentDefaults reports whether the server accepts expression defaults
// such as (CURDATE()): MariaDB, MySQL 8.0.13 and later, or an unknown
// version.
func myCurrentDefaults(c *Compiler) bool {
	return myIsMaria(c) || !versionLess(c.ServerVersion(), "8.0.13")
}

// QueryGrammar returns query.MySQLGrammar.
func (MySQLGrammar) QueryGrammar() query.Grammar { return query.MySQLGrammar{} }

// Modifiers returns the MySQL column modifiers.
func (MySQLGrammar) Modifiers() []string { return myModifiers }

// FluentCommands returns the auto-increment starting value command.
func (MySQLGrammar) FluentCommands() []string { return myFluentCommands }

// SkipsFluentPrimaryOnAutoIncrementChange returns true: a changed
// auto-increment column keeps its primary key inline.
func (MySQLGrammar) SkipsFluentPrimaryOnAutoIncrementChange() bool { return true }

// CompileCreateDatabase adds the connection charset and collation.
func (g MySQLGrammar) CompileCreateDatabase(c *Compiler, name string) string {
	sql := g.BaseGrammar.CompileCreateDatabase(c, name)
	if cs := c.Config("charset"); cs != "" {
		sql += " default character set " + c.WrapValue(cs)
	}
	if co := c.Config("collation"); co != "" {
		sql += " default collate " + c.WrapValue(co)
	}
	return sql
}

// mySchemaWhere compares column with the schemas, or excludes the system
// schemas when none are given.
func mySchemaWhere(schemas []string, column string) string {
	switch len(schemas) {
	case 0:
		return column + " not in ('information_schema', 'mysql', 'ndbinfo', 'performance_schema', 'sys')"
	case 1:
		return column + " = " + quoteString(schemas[0])
	default:
		return column + " in (" + quoteStrings(schemas) + ")"
	}
}

func mySchemaOrCurrent(schema string) string {
	if schema != "" {
		return quoteString(schema)
	}
	return "schema()"
}

// CompileSchemas lists the schemas (databases).
func (MySQLGrammar) CompileSchemas(*Compiler) string {
	return "select schema_name as name, schema_name = schema() as `default` from information_schema.schemata where " +
		mySchemaWhere(nil, "schema_name") + " order by schema_name"
}

// CompileTableExists checks information_schema.tables.
func (MySQLGrammar) CompileTableExists(_ *Compiler, schema, table string) string {
	return fmt.Sprintf("select exists (select 1 from information_schema.tables where "+
		"table_schema = %s and table_name = %s and table_type in ('BASE TABLE', 'SYSTEM VERSIONED')) as `exists`",
		mySchemaOrCurrent(schema), quoteString(table))
}

// CompileTables lists the tables.
func (MySQLGrammar) CompileTables(_ *Compiler, schemas []string) string {
	return "select table_name as `name`, table_schema as `schema`, (data_length + index_length) as `size`, " +
		"table_comment as `comment`, engine as `engine`, table_collation as `collation` " +
		"from information_schema.tables where table_type in ('BASE TABLE', 'SYSTEM VERSIONED') and " +
		mySchemaWhere(schemas, "table_schema") +
		" order by table_schema, table_name"
}

// CompileViews lists the views.
func (MySQLGrammar) CompileViews(_ *Compiler, schemas []string) string {
	return "select table_name as `name`, table_schema as `schema`, view_definition as `definition` " +
		"from information_schema.views where " +
		mySchemaWhere(schemas, "table_schema") +
		" order by table_schema, table_name"
}

// CompileColumns lists the columns of a table.
func (MySQLGrammar) CompileColumns(_ *Compiler, schema, table string) string {
	return fmt.Sprintf("select column_name as `name`, data_type as `type_name`, column_type as `type`, "+
		"collation_name as `collation`, is_nullable as `nullable`, "+
		"column_default as `default`, column_comment as `comment`, "+
		"generation_expression as `expression`, extra as `extra` "+
		"from information_schema.columns where table_schema = %s and table_name = %s "+
		"order by ordinal_position asc", mySchemaOrCurrent(schema), quoteString(table))
}

// CompileIndexes lists the indexes of a table.
func (MySQLGrammar) CompileIndexes(_ *Compiler, schema, table string) string {
	return fmt.Sprintf("select index_name as `name`, group_concat(column_name order by seq_in_index) as `columns`, "+
		"index_type as `type`, not non_unique as `unique` "+
		"from information_schema.statistics where table_schema = %s and table_name = %s "+
		"group by index_name, index_type, non_unique", mySchemaOrCurrent(schema), quoteString(table))
}

// CompileForeignKeys lists the foreign keys of a table.
func (MySQLGrammar) CompileForeignKeys(_ *Compiler, schema, table string) string {
	s, t := mySchemaOrCurrent(schema), quoteString(table)
	return "select kc.constraint_name as `name`, " +
		"group_concat(kc.column_name order by kc.ordinal_position) as `columns`, " +
		"kc.referenced_table_schema as `foreign_schema`, " +
		"kc.referenced_table_name as `foreign_table`, " +
		"group_concat(kc.referenced_column_name order by kc.ordinal_position) as `foreign_columns`, " +
		"rc.update_rule as `on_update`, " +
		"rc.delete_rule as `on_delete` " +
		"from information_schema.key_column_usage kc join information_schema.referential_constraints rc " +
		"on kc.constraint_schema = rc.constraint_schema and kc.constraint_name = rc.constraint_name " +
		"where kc.table_schema = " + s + " and kc.table_name = " + t + " and kc.referenced_table_name is not null " +
		"and rc.constraint_schema = " + s + " and rc.table_name = " + t + " " +
		"group by kc.constraint_name, kc.referenced_table_schema, kc.referenced_table_name, rc.update_rule, rc.delete_rule"
}

// CompileEnableForeignKeyConstraints turns foreign key checks on.
func (MySQLGrammar) CompileEnableForeignKeyConstraints(*Compiler) string {
	return "SET FOREIGN_KEY_CHECKS=1;"
}

// CompileDisableForeignKeyConstraints turns foreign key checks off.
func (MySQLGrammar) CompileDisableForeignKeyConstraints(*Compiler) string {
	return "SET FOREIGN_KEY_CHECKS=0;"
}

// CompileDropAllTables drops tables (schema-qualified names allowed).
func (MySQLGrammar) CompileDropAllTables(c *Compiler, tables []string) string {
	return "drop table " + strings.Join(myEscapeNames(c, tables), ", ")
}

// CompileDropAllViews drops views.
func (MySQLGrammar) CompileDropAllViews(c *Compiler, views []string) string {
	return "drop view " + strings.Join(myEscapeNames(c, views), ", ")
}

// myEscapeNames quotes each dot-separated segment of names (no prefix).
func myEscapeNames(c *Compiler, names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		segs := strings.Split(n, ".")
		for j, s := range segs {
			segs[j] = c.WrapValue(s)
		}
		out[i] = strings.Join(segs, ".")
	}
	return out
}

// myInstantLock returns the ", algorithm=instant" and ", lock=..." DDL
// options.
func myInstantLock(instant bool, lock string) string {
	sql := ""
	if instant {
		sql += ", algorithm=instant"
	}
	if lock != "" {
		sql += ", lock=" + lock
	}
	return sql
}

// myInplaceLock returns the ", algorithm=inplace" and ", lock=..." DDL
// options of an index or foreign key command.
func myInplaceLock(cmd *Command) string {
	sql := ""
	if cmd.Inplace {
		sql += ", algorithm=inplace"
	}
	if cmd.LockMode != "" {
		sql += ", lock=" + cmd.LockMode
	}
	return sql
}

// CompileCommand compiles the MySQL commands.
func (g MySQLGrammar) CompileCommand(c *Compiler, bp *Blueprint, cmd *Command) []string {
	one := func(s string) []string { return []string{s} }
	switch cmd.Name {
	case CmdCreate:
		return one(g.compileCreate(c, bp))
	case CmdAdd:
		col := cmd.Column
		return one("alter table " + c.WrapTable(bp) + " add " + ColumnSQL(c, bp, col) + myInstantLock(col.InstantValue, col.LockValue))
	case CmdAutoIncrementStartingValues:
		col := cmd.Column
		if col.AutoIncrementValue && col.StartingValueValue != nil && *col.StartingValueValue != 0 {
			return one(fmt.Sprintf("alter table %s auto_increment = %d", c.WrapTable(bp), *col.StartingValueValue))
		}
		return nil
	case CmdRenameColumn:
		return one(g.compileRenameColumn(c, bp, cmd))
	case CmdChange:
		return one(g.compileChange(c, bp, cmd.Column))
	case CmdPrimary:
		using := ""
		if cmd.Algorithm != "" {
			using = "using " + cmd.Algorithm
		}
		return one("alter table " + c.WrapTable(bp) + " add primary key " + using + "(" + c.Columnize(cmd.Columns) + ")" + myInplaceLock(cmd))
	case CmdUnique:
		return one(g.compileKey(c, bp, cmd, "unique"))
	case CmdIndex:
		return one(g.compileKey(c, bp, cmd, "index"))
	case CmdFulltext:
		return one(g.compileKey(c, bp, cmd, "fulltext"))
	case CmdSpatialIndex:
		return one(g.compileKey(c, bp, cmd, "spatial index"))
	case CmdDrop:
		return one("drop table " + c.WrapTable(bp))
	case CmdDropIfExists:
		return one("drop table if exists " + c.WrapTable(bp))
	case CmdDropColumn:
		instant, _ := cmd.Get("instant").(bool)
		return one("alter table " + c.WrapTable(bp) + " " + strings.Join(prefixArray("drop", c.WrapArray(cmd.Columns)), ", ") +
			myInstantLock(instant, cmd.LockMode))
	case CmdDropPrimary:
		return one("alter table " + c.WrapTable(bp) + " drop primary key")
	case CmdDropUnique, CmdDropIndex, CmdDropFullText, CmdDropSpatialIndex:
		return one("alter table " + c.WrapTable(bp) + " drop index " + c.Wrap(cmd.Index))
	case CmdForeign:
		return one(g.CompileForeign(c, bp, cmd) + myInplaceLock(cmd))
	case CmdDropForeign:
		return one("alter table " + c.WrapTable(bp) + " drop foreign key " + c.Wrap(cmd.Index))
	case CmdRename:
		return one("rename table " + c.WrapTable(bp) + " to " + c.WrapTable(cmd.To))
	case CmdRenameIndex:
		return one("alter table " + c.WrapTable(bp) + " rename index " + c.Wrap(cmd.From) + " to " + c.Wrap(cmd.To))
	case CmdTableComment:
		return one("alter table " + c.WrapTable(bp) + " comment = " + escapeString(cmd.Comment))
	}
	return g.BaseGrammar.CompileCommand(c, bp, cmd)
}

// compileCreate compiles "create table" with the primary key inline, the
// table (or connection) charset, collation and engine.
func (MySQLGrammar) compileCreate(c *Compiler, bp *Blueprint) string {
	parts := ColumnsSQL(c, bp)
	if pks := bp.CommandsNamed(CmdPrimary); len(pks) > 0 {
		pk := pks[0]
		using := ""
		if pk.Algorithm != "" {
			using = "using " + pk.Algorithm
		}
		parts = append(parts, "primary key "+using+"("+c.Columnize(pk.Columns)+")")
		pk.ShouldBeSkipped = true
	}
	create := "create"
	if bp.IsTemporary {
		create = "create temporary"
	}
	sql := create + " table " + c.WrapTable(bp) + " (" + strings.Join(parts, ", ") + ")"
	if bp.CharsetName != "" {
		sql += " default character set " + bp.CharsetName
	} else if cs := c.Config("charset"); cs != "" {
		sql += " default character set " + cs
	}
	if bp.CollationName != "" {
		sql += " collate '" + bp.CollationName + "'"
	} else if co := c.Config("collation"); co != "" {
		sql += " collate '" + co + "'"
	}
	if bp.EngineName != "" {
		sql += " engine = " + bp.EngineName
	} else if e := c.Config("engine"); e != "" {
		sql += " engine = " + e
	}
	return sql
}

// compileKey compiles "alter table ... add <type> name(columns)".
func (MySQLGrammar) compileKey(c *Compiler, bp *Blueprint, cmd *Command, typ string) string {
	using := ""
	if cmd.Algorithm != "" {
		using = " using " + cmd.Algorithm
	}
	return "alter table " + c.WrapTable(bp) + " add " + typ + " " + c.Wrap(cmd.Index) + using +
		"(" + c.Columnize(cmd.Columns) + ")" + myInplaceLock(cmd)
}

// compileChange compiles "modify" (or "change" when the column is renamed).
func (MySQLGrammar) compileChange(c *Compiler, bp *Blueprint, col *ColumnDefinition) string {
	verb, rename := "modify", ""
	if col.RenameToValue != "" {
		verb, rename = "change", " "+c.Wrap(col.RenameToValue)
	}
	sql := "alter table " + c.WrapTable(bp) + " " + verb + " " + c.Wrap(col) + rename + " " + c.G.ColumnType(c, col)
	return addModifiers(c, bp, col, sql) + myInstantLock(col.InstantValue, col.LockValue)
}

// compileRenameColumn uses "rename column" on MySQL 8.0.3+ and MariaDB
// 10.5.2+, and "change" with the column's current definition before.
func (g MySQLGrammar) compileRenameColumn(c *Compiler, bp *Blueprint, cmd *Command) string {
	v := c.ServerVersion()
	if maria := myIsMaria(c); maria && versionLess(v, "10.5.2") || !maria && versionLess(v, "8.0.3") {
		return g.compileLegacyRenameColumn(c, bp, cmd)
	}
	return g.CompileRenameColumn(c, bp, cmd)
}

var myLegacyTypes = map[string]string{
	"bigint":    "bigInteger",
	"int":       "integer",
	"mediumint": "mediumInteger",
	"smallint":  "smallInteger",
	"tinyint":   "tinyInteger",
}

func (MySQLGrammar) compileLegacyRenameColumn(c *Compiler, bp *Blueprint, cmd *Command) string {
	if c.Builder == nil {
		c.Fail(errNoBuilder)
		return ""
	}
	cols, err := c.Builder.GetColumns(c.Ctx, bp.TableName())
	if err != nil {
		c.Fail(err)
		return ""
	}
	idx := slices.IndexFunc(cols, func(ci query.ColumnInfo) bool { return ci.Name == cmd.From })
	if idx < 0 {
		c.Fail(fmt.Errorf("schema: column %q not found on table %q", cmd.From, bp.TableName()))
		return ""
	}
	info := cols[idx]
	typ := info.TypeName
	if t, ok := myLegacyTypes[typ]; ok {
		typ = t
	}
	nullable := info.Nullable
	col := &ColumnDefinition{Name: info.Name, Type: typ, ChangeValue: true, NullableValue: &nullable, AutoIncrementValue: info.AutoIncrement}
	if d := info.Default; d != nil && *d != "" {
		if strings.HasPrefix(strings.ToLower(*d), "current_timestamp") || *d == "NULL" {
			col.DefaultValue = database.Raw(*d)
		} else {
			col.DefaultValue = *d
		}
	}
	if info.Collation != nil {
		col.CollationValue = *info.Collation
	}
	col.CommentValue = info.Comment
	if gen := info.Generation; gen != nil && gen.Expression != nil {
		switch gen.Type {
		case "virtual":
			col.VirtualAsValue = *gen.Expression
		case "stored":
			col.StoredAsValue = *gen.Expression
		}
	}
	return "alter table " + c.WrapTable(bp) + " change " + c.Wrap(cmd.From) + " " + c.Wrap(cmd.To) + " " +
		addModifiers(c, bp, col, info.Type)
}

// myPrecision returns the fractional-seconds precision of a column (0 when
// none).
func myPrecision(col *ColumnDefinition) int {
	if col.Precision == nil {
		return 0
	}
	return *col.Precision
}

// myCurrentTime handles UseCurrent and UseCurrentOnUpdate of datetime and
// timestamp columns and returns typ with the precision.
func myCurrentTime(col *ColumnDefinition, typ string) string {
	current := "CURRENT_TIMESTAMP"
	p := myPrecision(col)
	if p > 0 {
		current = fmt.Sprintf("CURRENT_TIMESTAMP(%d)", p)
	}
	if col.UseCurrentValue {
		col.DefaultValue = database.Raw(current)
	}
	if col.UseCurrentOnUpdateValue {
		col.Set("onUpdate", database.Raw(current))
	}
	if p > 0 {
		return fmt.Sprintf("%s(%d)", typ, p)
	}
	return typ
}

func myLength(typ string, col *ColumnDefinition) string {
	if col.Length == nil {
		return typ
	}
	return fmt.Sprintf("%s(%d)", typ, *col.Length)
}

// ColumnType returns the MySQL type of a column.
func (g MySQLGrammar) ColumnType(c *Compiler, col *ColumnDefinition) string {
	switch col.Type {
	case "char":
		return myLength("char", col)
	case "string":
		return myLength("varchar", col)
	case "tinyText":
		return "tinytext"
	case "text":
		return "text"
	case "mediumText":
		return "mediumtext"
	case "longText":
		return "longtext"
	case "bigInteger":
		return "bigint"
	case "integer":
		return "int"
	case "mediumInteger":
		return "mediumint"
	case "smallInteger":
		return "smallint"
	case "tinyInteger":
		return "tinyint"
	case "float":
		if col.Precision != nil && *col.Precision > 0 {
			return fmt.Sprintf("float(%d)", *col.Precision)
		}
		return "float"
	case "double":
		return "double"
	case "decimal":
		return fmt.Sprintf("decimal(%d, %d)", col.Total, col.Places)
	case "boolean":
		return "tinyint(1)"
	case "enum":
		return "enum(" + quoteStrings(col.Allowed) + ")"
	case "set":
		return "set(" + quoteStrings(col.Allowed) + ")"
	case "json", "jsonb":
		return "json"
	case "date":
		if col.UseCurrentValue && myCurrentDefaults(c) {
			col.DefaultValue = database.Raw("(CURDATE())")
		}
		return "date"
	case "dateTime", "dateTimeTz":
		return myCurrentTime(col, "datetime")
	case "timestamp", "timestampTz":
		return myCurrentTime(col, "timestamp")
	case "time", "timeTz":
		if p := myPrecision(col); p > 0 {
			return fmt.Sprintf("time(%d)", p)
		}
		return "time"
	case "year":
		if col.UseCurrentValue && myCurrentDefaults(c) {
			col.DefaultValue = database.Raw("(YEAR(CURDATE()))")
		}
		return "year"
	case "binary":
		if col.Length != nil && *col.Length > 0 {
			if col.Fixed {
				return fmt.Sprintf("binary(%d)", *col.Length)
			}
			return fmt.Sprintf("varbinary(%d)", *col.Length)
		}
		return "blob"
	case "uuid":
		return "char(36)"
	case "ipAddress":
		return "varchar(45)"
	case "macAddress":
		return "varchar(17)"
	case "geometry", "geography":
		subtype := strings.ToLower(col.Subtype)
		if !slices.Contains(myGeometrySubtypes, subtype) {
			subtype = "geometry"
		}
		switch {
		case col.SRID != 0 && myIsMaria(c):
			return fmt.Sprintf("%s ref_system_id=%d", subtype, col.SRID)
		case col.SRID != 0:
			return fmt.Sprintf("%s srid %d", subtype, col.SRID)
		}
		return subtype
	case "computed":
		c.Fail(errMySQLComputed)
		return ""
	case "vector":
		if col.Dimensions != nil {
			return fmt.Sprintf("vector(%d)", *col.Dimensions)
		}
		return "vector"
	}
	return g.BaseGrammar.ColumnType(c, col)
}

// myJSONExpression wraps a JSON selector ("column->path") of a generated
// column; other expressions are used as is.
func myJSONExpression(c *Compiler, expr string) string {
	if query.IsJSONSelector(expr) {
		return c.Wrap(expr)
	}
	return expr
}

// myAddSlashes escapes quotes, backslashes and NUL like PHP's addslashes.
func myAddSlashes(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'', '"', '\\':
			b.WriteByte('\\')
			b.WriteByte(s[i])
		case 0:
			b.WriteString(`\0`)
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// Modify returns the SQL of a MySQL column modifier.
func (MySQLGrammar) Modify(c *Compiler, bp *Blueprint, col *ColumnDefinition, modifier string) []string {
	one := func(s string) []string { return []string{s} }
	switch modifier {
	case "Unsigned":
		if col.UnsignedValue {
			return one(" unsigned")
		}
	case "Charset":
		if col.CharsetValue != "" {
			return one(" character set " + col.CharsetValue)
		}
	case "Collate":
		if col.CollationValue != "" {
			return one(" collate '" + col.CollationValue + "'")
		}
	case "VirtualAs":
		if col.VirtualAsJSONValue != "" {
			return one(" as (" + myJSONExpression(c, col.VirtualAsJSONValue) + ")")
		}
		if col.VirtualAsValue != nil {
			return one(" as (" + c.Value(col.VirtualAsValue) + ")")
		}
	case "StoredAs":
		if col.StoredAsJSONValue != "" {
			return one(" as (" + myJSONExpression(c, col.StoredAsJSONValue) + ") stored")
		}
		if col.StoredAsValue != nil {
			return one(" as (" + c.Value(col.StoredAsValue) + ") stored")
		}
	case "Nullable":
		if col.VirtualAsValue == nil && col.VirtualAsJSONValue == "" && col.StoredAsValue == nil && col.StoredAsJSONValue == "" {
			if col.IsNullable() {
				return one(" null")
			}
			return one(" not null")
		}
		if col.NullableValue != nil && !*col.NullableValue {
			return one(" not null")
		}
	case "Default":
		if col.DefaultValue != nil {
			return one(" default " + c.DefaultValue(col.DefaultValue))
		}
	case "OnUpdate":
		if v := col.Get("onUpdate"); v != nil {
			return one(" on update " + c.Value(v))
		}
	case "Invisible":
		if col.InvisibleValue {
			return one(" invisible")
		}
	case "Increment":
		if slices.Contains(mySerials, col.Type) && col.AutoIncrementValue {
			primary := col.PrimaryFlag.Set && col.PrimaryFlag.Enabled
			if bp.HasCommand(CmdPrimary) || col.ChangeValue && !primary {
				return one(" auto_increment")
			}
			return one(" auto_increment primary key")
		}
	case "Comment":
		if col.CommentValue != nil {
			return one(" comment '" + myAddSlashes(*col.CommentValue) + "'")
		}
	case "After":
		if col.AfterColumn != "" {
			return one(" after " + c.Wrap(col.AfterColumn))
		}
	case "First":
		if col.FirstValue {
			return one(" first")
		}
	}
	return nil
}
