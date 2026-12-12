package schema

import (
	"fmt"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// PostgresGrammar is the Postgres schema grammar.
type PostgresGrammar struct{ BaseGrammar }

var _ Grammar = PostgresGrammar{}

var (
	pgModifiers      = []string{"Collate", "Nullable", "Default", "VirtualAs", "StoredAs", "GeneratedAs", "Increment"}
	pgSerials        = []string{"bigInteger", "integer", "mediumInteger", "smallInteger", "tinyInteger"}
	pgFluentCommands = []string{CmdAutoIncrementStartingValues, CmdComment}
)

// QueryGrammar returns query.PostgresGrammar.
func (PostgresGrammar) QueryGrammar() query.Grammar { return query.PostgresGrammar{} }

// Modifiers returns the Postgres column modifiers.
func (PostgresGrammar) Modifiers() []string { return pgModifiers }

// FluentCommands returns the commands added for every column: the
// auto-increment starting value and the column comment.
func (PostgresGrammar) FluentCommands() []string { return pgFluentCommands }

// SupportsSchemaTransactions returns true.
func (PostgresGrammar) SupportsSchemaTransactions() bool { return true }

// CompileCreateDatabase adds the connection charset as the encoding.
func (g PostgresGrammar) CompileCreateDatabase(c *Compiler, name string) string {
	sql := g.BaseGrammar.CompileCreateDatabase(c, name)
	if cs := c.Config("charset"); cs != "" {
		sql += " encoding " + c.WrapValue(cs)
	}
	return sql
}

// CompileSchemas lists the schemas.
func (g PostgresGrammar) CompileSchemas(*Compiler) string {
	return `select nspname as name, nspname = current_schema() as "default" from pg_namespace where ` +
		pgSchemaWhere(nil, "nspname") + " order by nspname"
}

func pgSchemaOrCurrent(schema string) string {
	if schema != "" {
		return quoteString(schema)
	}
	return "current_schema()"
}

// CompileTableExists checks pg_class for the table.
func (PostgresGrammar) CompileTableExists(_ *Compiler, schema, table string) string {
	return fmt.Sprintf("select exists (select 1 from pg_class c, pg_namespace n where "+
		"n.nspname = %s and c.relname = %s and c.relkind in ('r', 'p') and n.oid = c.relnamespace)",
		pgSchemaOrCurrent(schema), quoteString(table))
}

// CompileTables lists the tables.
func (PostgresGrammar) CompileTables(_ *Compiler, schemas []string) string {
	return "select c.relname as name, n.nspname as schema, pg_total_relation_size(c.oid) as size, " +
		"obj_description(c.oid, 'pg_class') as comment from pg_class c, pg_namespace n " +
		"where c.relkind in ('r', 'p') and n.oid = c.relnamespace and " +
		"not exists (select 1 from pg_depend d where d.objid = c.oid and d.deptype = 'e') and " +
		pgSchemaWhere(schemas, "n.nspname") +
		" order by n.nspname, c.relname"
}

// CompileViews lists the views.
func (PostgresGrammar) CompileViews(_ *Compiler, schemas []string) string {
	return "select viewname as name, schemaname as schema, definition from pg_views where " +
		"not exists (select 1 from pg_depend d where d.objid = format('%I.%I', schemaname, viewname)::regclass and d.deptype = 'e') and " +
		pgSchemaWhere(schemas, "schemaname") +
		" order by schemaname, viewname"
}

// CompileTypes lists the user-defined types.
func (PostgresGrammar) CompileTypes(_ *Compiler, schemas []string) string {
	return "select t.typname as name, n.nspname as schema, t.typtype as type, t.typcategory as category, " +
		"((t.typinput = 'array_in'::regproc and t.typoutput = 'array_out'::regproc) or t.typtype = 'm') as implicit " +
		"from pg_type t join pg_namespace n on n.oid = t.typnamespace " +
		"left join pg_class c on c.oid = t.typrelid " +
		"left join pg_type el on el.oid = t.typelem " +
		"left join pg_class ce on ce.oid = el.typrelid " +
		"where ((t.typrelid = 0 and (ce.relkind = 'c' or ce.relkind is null)) or c.relkind = 'c') " +
		"and not exists (select 1 from pg_depend d where d.objid in (t.oid, t.typelem) and d.deptype = 'e') and " +
		pgSchemaWhere(schemas, "n.nspname")
}

// pgSchemaWhere compares column with the schemas, or excludes the system
// schemas when none are given.
func pgSchemaWhere(schemas []string, column string) string {
	switch len(schemas) {
	case 0:
		return column + " <> 'information_schema' and " + column + ` not like 'pg\_%'`
	case 1:
		return column + " = " + quoteString(schemas[0])
	default:
		return column + " in (" + quoteStrings(schemas) + ")"
	}
}

// CompileColumns lists the columns of a table; servers before 9.1 and 12
// lack collations and generated columns.
func (PostgresGrammar) CompileColumns(c *Compiler, schema, table string) string {
	v := c.ServerVersion()
	collation := "(select tc.collcollate from pg_catalog.pg_collation tc where tc.oid = a.attcollation) as collation, "
	if versionLess(v, "9.1") {
		collation = "null as collation, "
	}
	generated := "a.attgenerated as generated, "
	if versionLess(v, "12.0") {
		generated = "'' as generated, "
	}
	return "select a.attname as name, t.typname as type_name, format_type(a.atttypid, a.atttypmod) as type, " +
		collation +
		"not a.attnotnull as nullable, " +
		"(select pg_get_expr(adbin, adrelid) from pg_attrdef where c.oid = pg_attrdef.adrelid and pg_attrdef.adnum = a.attnum) as default, " +
		generated +
		"col_description(c.oid, a.attnum) as comment " +
		"from pg_attribute a, pg_class c, pg_type t, pg_namespace n " +
		"where c.relname = " + quoteString(table) + " and n.nspname = " + pgSchemaOrCurrent(schema) +
		" and a.attnum > 0 and a.attrelid = c.oid and a.atttypid = t.oid and n.oid = c.relnamespace " +
		"order by a.attnum"
}

// CompileIndexes lists the indexes of a table.
func (PostgresGrammar) CompileIndexes(_ *Compiler, schema, table string) string {
	return "select ic.relname as name, string_agg(a.attname, ',' order by indseq.ord) as columns, " +
		`am.amname as "type", i.indisunique as "unique", i.indisprimary as "primary" ` +
		"from pg_index i " +
		"join pg_class tc on tc.oid = i.indrelid " +
		"join pg_namespace tn on tn.oid = tc.relnamespace " +
		"join pg_class ic on ic.oid = i.indexrelid " +
		"join pg_am am on am.oid = ic.relam " +
		"join lateral unnest(i.indkey) with ordinality as indseq(num, ord) on true " +
		"left join pg_attribute a on a.attrelid = i.indrelid and a.attnum = indseq.num " +
		"where tc.relname = " + quoteString(table) + " and tn.nspname = " + pgSchemaOrCurrent(schema) + " " +
		"group by ic.relname, am.amname, i.indisunique, i.indisprimary"
}

// CompileForeignKeys lists the foreign keys of a table.
func (PostgresGrammar) CompileForeignKeys(_ *Compiler, schema, table string) string {
	return "select c.conname as name, " +
		"string_agg(la.attname, ',' order by conseq.ord) as columns, " +
		"fn.nspname as foreign_schema, fc.relname as foreign_table, " +
		"string_agg(fa.attname, ',' order by conseq.ord) as foreign_columns, " +
		"c.confupdtype as on_update, c.confdeltype as on_delete " +
		"from pg_constraint c " +
		"join pg_class tc on c.conrelid = tc.oid " +
		"join pg_namespace tn on tn.oid = tc.relnamespace " +
		"join pg_class fc on c.confrelid = fc.oid " +
		"join pg_namespace fn on fn.oid = fc.relnamespace " +
		"join lateral unnest(c.conkey) with ordinality as conseq(num, ord) on true " +
		"join pg_attribute la on la.attrelid = c.conrelid and la.attnum = conseq.num " +
		"join pg_attribute fa on fa.attrelid = c.confrelid and fa.attnum = c.confkey[conseq.ord] " +
		"where c.contype = 'f' and tc.relname = " + quoteString(table) + " and tn.nspname = " + pgSchemaOrCurrent(schema) + " " +
		"group by c.conname, fn.nspname, fc.relname, c.confupdtype, c.confdeltype"
}

// CompileEnableForeignKeyConstraints makes constraints immediate.
func (PostgresGrammar) CompileEnableForeignKeyConstraints(*Compiler) string {
	return "SET CONSTRAINTS ALL IMMEDIATE;"
}

// CompileDisableForeignKeyConstraints defers constraints.
func (PostgresGrammar) CompileDisableForeignKeyConstraints(*Compiler) string {
	return "SET CONSTRAINTS ALL DEFERRED;"
}

// CompileDropAllTables drops tables (schema-qualified names) with cascade.
func (PostgresGrammar) CompileDropAllTables(c *Compiler, tables []string) string {
	return "drop table " + strings.Join(pgEscapeNames(c, tables), ", ") + " cascade"
}

// CompileDropAllViews drops views with cascade.
func (PostgresGrammar) CompileDropAllViews(c *Compiler, views []string) string {
	return "drop view " + strings.Join(pgEscapeNames(c, views), ", ") + " cascade"
}

// CompileDropAllTypes drops types with cascade.
func (PostgresGrammar) CompileDropAllTypes(c *Compiler, types []string) string {
	return "drop type " + strings.Join(pgEscapeNames(c, types), ", ") + " cascade"
}

// CompileDropAllDomains drops domains with cascade.
func (PostgresGrammar) CompileDropAllDomains(c *Compiler, domains []string) string {
	return "drop domain " + strings.Join(pgEscapeNames(c, domains), ", ") + " cascade"
}

// pgEscapeNames quotes each dot-separated segment of names (no prefix).
func pgEscapeNames(c *Compiler, names []string) []string {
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

// CompileCommand compiles the Postgres commands.
func (g PostgresGrammar) CompileCommand(c *Compiler, bp *Blueprint, cmd *Command) []string {
	one := func(s string) []string { return []string{s} }
	switch cmd.Name {
	case CmdCreate:
		create := "create"
		if bp.IsTemporary {
			create = "create temporary"
		}
		return one(create + " table " + c.WrapTable(bp) + " (" + strings.Join(ColumnsSQL(c, bp), ", ") + ")")
	case CmdAdd:
		return one("alter table " + c.WrapTable(bp) + " add column " + ColumnSQL(c, bp, cmd.Column))
	case CmdAutoIncrementStartingValues:
		return g.compileAutoIncrementStartingValues(c, bp, cmd)
	case CmdChange:
		return one(g.compileChange(c, bp, cmd.Column))
	case CmdPrimary:
		return one("alter table " + c.WrapTable(bp) + " add primary key (" + c.Columnize(cmd.Columns) + ")")
	case CmdUnique:
		return g.compileUnique(c, bp, cmd)
	case CmdIndex:
		return one(g.compileIndex(c, bp, cmd, c.Columnize(cmd.Columns)))
	case CmdFulltext:
		lang := cmd.Language
		if lang == "" {
			lang = "english"
		}
		parts := make([]string, len(cmd.Columns))
		for i, col := range cmd.Columns {
			parts[i] = "to_tsvector(" + quoteString(lang) + ", " + c.Wrap(col) + ")"
		}
		return one("create index " + concurrently(cmd) + c.Wrap(cmd.Index) + " on " + c.WrapTable(bp) +
			" using gin ((" + strings.Join(parts, " || ") + "))")
	case CmdSpatialIndex:
		cmd.Algorithm = "gist"
		if cmd.OperatorClass != "" {
			return one(g.compileIndex(c, bp, cmd, g.columnizeWithOperatorClass(c, cmd)))
		}
		return one(g.compileIndex(c, bp, cmd, c.Columnize(cmd.Columns)))
	case CmdVectorIndex:
		return one(g.compileIndex(c, bp, cmd, g.columnizeWithOperatorClass(c, cmd)))
	case CmdForeign:
		sql := g.CompileForeign(c, bp, cmd)
		sql += deferrable(cmd)
		if cmd.NotValid {
			sql += " not valid"
		}
		return one(sql)
	case CmdDrop:
		return one("drop table " + c.WrapTable(bp))
	case CmdDropIfExists:
		return one("drop table if exists " + c.WrapTable(bp))
	case CmdDropColumn:
		return one("alter table " + c.WrapTable(bp) + " " + strings.Join(prefixArray("drop column", c.WrapArray(cmd.Columns)), ", "))
	case CmdDropPrimary:
		_, table, err := c.Builder.ParseSchemaAndTable(bp.table, "")
		c.Fail(err)
		return one("alter table " + c.WrapTable(bp) + " drop constraint " + c.Wrap(c.Prefix()+table+"_pkey"))
	case CmdDropUnique, CmdDropForeign:
		return one("alter table " + c.WrapTable(bp) + " drop constraint " + c.Wrap(cmd.Index))
	case CmdDropIndex, CmdDropFullText, CmdDropSpatialIndex, CmdDropVectorIndex:
		return one("drop index " + g.wrapIndex(c, bp, cmd.Index))
	case CmdRename:
		return one("alter table " + c.WrapTable(bp) + " rename to " + c.WrapTable(cmd.To))
	case CmdRenameIndex:
		return one("alter index " + g.wrapIndex(c, bp, cmd.From) + " rename to " + c.Wrap(cmd.To))
	case CmdComment:
		col := cmd.Column
		if col.CommentValue == nil && !col.ChangeValue {
			return nil
		}
		comment := "NULL"
		if col.CommentValue != nil {
			comment = escapeString(*col.CommentValue)
		}
		return one("comment on column " + c.WrapTable(bp) + "." + c.Wrap(col.Name) + " is " + comment)
	case CmdTableComment:
		return one("comment on table " + c.WrapTable(bp) + " is " + escapeString(cmd.Comment))
	}
	return g.BaseGrammar.CompileCommand(c, bp, cmd)
}

func concurrently(cmd *Command) string {
	if cmd.Online {
		return "concurrently "
	}
	return ""
}

func deferrable(cmd *Command) string {
	sql := ""
	if cmd.Deferrable != nil {
		if *cmd.Deferrable {
			sql += " deferrable"
		} else {
			sql += " not deferrable"
		}
	}
	if cmd.Deferrable != nil && *cmd.Deferrable && cmd.InitiallyImmediate != nil {
		if *cmd.InitiallyImmediate {
			sql += " initially immediate"
		} else {
			sql += " initially deferred"
		}
	}
	return sql
}

func (PostgresGrammar) compileIndex(c *Compiler, bp *Blueprint, cmd *Command, columns string) string {
	using := ""
	if cmd.Algorithm != "" {
		using = " using " + cmd.Algorithm
	}
	return "create index " + concurrently(cmd) + c.Wrap(cmd.Index) + " on " + c.WrapTable(bp) + using + " (" + columns + ")"
}

func (PostgresGrammar) columnizeWithOperatorClass(c *Compiler, cmd *Command) string {
	parts := make([]string, len(cmd.Columns))
	for i, col := range cmd.Columns {
		parts[i] = c.Wrap(col) + " " + cmd.OperatorClass
	}
	return strings.Join(parts, ", ")
}

func (PostgresGrammar) compileUnique(c *Compiler, bp *Blueprint, cmd *Command) []string {
	unique := "unique"
	if cmd.NullsNotDistinct != nil {
		if *cmd.NullsNotDistinct {
			unique += " nulls not distinct"
		} else {
			unique += " nulls distinct"
		}
	}
	var create, sql string
	if cmd.Online || cmd.Algorithm != "" {
		using := ""
		if cmd.Algorithm != "" {
			using = " using " + cmd.Algorithm
		}
		create = "create unique index " + concurrently(cmd) + c.Wrap(cmd.Index) + " on " + c.WrapTable(bp) + using + " (" + c.Columnize(cmd.Columns) + ")"
		sql = "alter table " + c.WrapTable(bp) + " add constraint " + c.Wrap(cmd.Index) + " unique using index " + c.Wrap(cmd.Index)
	} else {
		sql = "alter table " + c.WrapTable(bp) + " add constraint " + c.Wrap(cmd.Index) + " " + unique + " (" + c.Columnize(cmd.Columns) + ")"
	}
	sql += deferrable(cmd)
	if create != "" {
		return []string{create, sql}
	}
	return []string{sql}
}

func (PostgresGrammar) compileAutoIncrementStartingValues(c *Compiler, bp *Blueprint, cmd *Command) []string {
	col := cmd.Column
	if !col.AutoIncrementValue || col.StartingValueValue == nil || *col.StartingValueValue == 0 {
		return nil
	}
	return []string{fmt.Sprintf("select setval(pg_get_serial_sequence(%s, %s), %d, false)",
		quoteString(c.WrapTable(bp)), quoteString(col.Name), *col.StartingValueValue)}
}

func (g PostgresGrammar) compileChange(c *Compiler, bp *Blueprint, col *ColumnDefinition) string {
	first := "type " + c.G.ColumnType(c, col) + strings.Join(c.G.Modify(c, bp, col, "Collate"), "")
	if col.UsingValue != nil {
		if u := c.Value(col.UsingValue); u != "" {
			first += " using " + u
		}
	}
	changes := []string{first}
	for _, m := range c.G.Modifiers() {
		if m == "Collate" {
			continue
		}
		changes = append(changes, c.G.Modify(c, bp, col, m)...)
	}
	return "alter table " + c.WrapTable(bp) + " " + strings.Join(prefixArray("alter column "+c.Wrap(col), changes), ", ")
}

// wrapIndex qualifies an index name with the schema of the blueprint's
// table.
func (PostgresGrammar) wrapIndex(c *Compiler, bp *Blueprint, index string) string {
	schema, _, err := c.Builder.ParseSchemaAndTable(bp.table, "")
	c.Fail(err)
	if schema != "" && !strings.Contains(index, ".") {
		return c.WrapValue(schema) + "." + c.Wrap(index)
	}
	return c.Wrap(index)
}

func pgSerial(col *ColumnDefinition, serial, plain string) string {
	if col.AutoIncrementValue && col.GeneratedAsValue == nil && !col.ChangeValue {
		return serial
	}
	return plain
}

func precisionSuffix(col *ColumnDefinition) string {
	if col.Precision == nil {
		return ""
	}
	return fmt.Sprintf("(%d)", *col.Precision)
}

// ColumnType returns the Postgres type of a column.
func (g PostgresGrammar) ColumnType(c *Compiler, col *ColumnDefinition) string {
	switch col.Type {
	case "char":
		if col.Length != nil && *col.Length > 0 {
			return fmt.Sprintf("char(%d)", *col.Length)
		}
		return "char"
	case "string":
		if col.Length != nil && *col.Length > 0 {
			return fmt.Sprintf("varchar(%d)", *col.Length)
		}
		return "varchar"
	case "tinyText":
		return "varchar(255)"
	case "text", "mediumText", "longText":
		return "text"
	case "integer", "mediumInteger":
		return pgSerial(col, "serial", "integer")
	case "bigInteger":
		return pgSerial(col, "bigserial", "bigint")
	case "smallInteger", "tinyInteger":
		return pgSerial(col, "smallserial", "smallint")
	case "float":
		if col.Precision != nil && *col.Precision > 0 {
			return fmt.Sprintf("float(%d)", *col.Precision)
		}
		return "float"
	case "double":
		return "double precision"
	case "real":
		return "real"
	case "decimal":
		return fmt.Sprintf("decimal(%d, %d)", col.Total, col.Places)
	case "boolean":
		return "boolean"
	case "enum":
		return fmt.Sprintf(`varchar(255) check ("%s" in (%s))`, col.Name, quoteStrings(col.Allowed))
	case "json":
		return "json"
	case "jsonb":
		return "jsonb"
	case "date":
		if col.UseCurrentValue {
			col.DefaultValue = database.Raw("CURRENT_DATE")
		}
		return "date"
	case "dateTime", "timestamp":
		if col.UseCurrentValue {
			col.DefaultValue = database.Raw("CURRENT_TIMESTAMP")
		}
		return "timestamp" + precisionSuffix(col) + " without time zone"
	case "dateTimeTz", "timestampTz":
		if col.UseCurrentValue {
			col.DefaultValue = database.Raw("CURRENT_TIMESTAMP")
		}
		return "timestamp" + precisionSuffix(col) + " with time zone"
	case "time":
		return "time" + precisionSuffix(col) + " without time zone"
	case "timeTz":
		return "time" + precisionSuffix(col) + " with time zone"
	case "year":
		if col.UseCurrentValue {
			col.DefaultValue = database.Raw("EXTRACT(YEAR FROM CURRENT_DATE)")
		}
		return pgSerial(col, "serial", "integer")
	case "binary":
		return "bytea"
	case "uuid":
		return "uuid"
	case "ipAddress":
		return "inet"
	case "macAddress":
		return "macaddr"
	case "geometry", "geography":
		if col.Subtype != "" {
			srid := ""
			if col.SRID != 0 {
				srid = fmt.Sprintf(",%d", col.SRID)
			}
			return col.Type + "(" + strings.ToLower(col.Subtype) + srid + ")"
		}
		return col.Type
	case "vector":
		if col.Dimensions != nil {
			return fmt.Sprintf("vector(%d)", *col.Dimensions)
		}
		return "vector"
	case "tsvector":
		return "tsvector"
	}
	return g.BaseGrammar.ColumnType(c, col)
}

// Modify returns the SQL of a Postgres column modifier.
func (g PostgresGrammar) Modify(c *Compiler, bp *Blueprint, col *ColumnDefinition, modifier string) []string {
	switch modifier {
	case "Collate":
		if col.CollationValue != "" {
			return []string{" collate " + c.WrapValue(col.CollationValue)}
		}
	case "Nullable":
		if col.ChangeValue {
			if col.IsNullable() {
				return []string{"drop not null"}
			}
			return []string{"set not null"}
		}
		if col.IsNullable() {
			return []string{" null"}
		}
		return []string{" not null"}
	case "Default":
		if col.ChangeValue {
			if !col.AutoIncrementValue || col.GeneratedAsValue != nil {
				if col.DefaultValue == nil {
					return []string{"drop default"}
				}
				return []string{"set default " + c.DefaultValue(col.DefaultValue)}
			}
			return nil
		}
		if col.DefaultValue != nil {
			return []string{" default " + c.DefaultValue(col.DefaultValue)}
		}
	case "VirtualAs":
		return pgGenerated(c, col, col.VirtualAsSet, col.VirtualAsValue, "virtual")
	case "StoredAs":
		return pgGenerated(c, col, col.StoredAsSet, col.StoredAsValue, "stored")
	case "GeneratedAs":
		sql := ""
		if col.GeneratedAsValue != nil {
			kind := "by default"
			if col.AlwaysValue {
				kind = "always"
			}
			opts := ""
			if _, isBool := col.GeneratedAsValue.(bool); !isBool {
				if v := c.Value(col.GeneratedAsValue); v != "" {
					opts = " (" + v + ")"
				}
			}
			sql = " generated " + kind + " as identity" + opts
		}
		if col.ChangeValue {
			var changes []string
			if !col.AutoIncrementValue || sql != "" {
				changes = append(changes, "drop identity if exists")
			}
			if sql != "" {
				changes = append(changes, "add "+sql)
			}
			return changes
		}
		if sql != "" {
			return []string{sql}
		}
	case "Increment":
		if !col.ChangeValue && !bp.HasCommand(CmdPrimary) &&
			(slices.Contains(pgSerials, col.Type) || col.GeneratedAsValue != nil) && col.AutoIncrementValue {
			return []string{" primary key"}
		}
	}
	return nil
}

func pgGenerated(c *Compiler, col *ColumnDefinition, set bool, expr any, kind string) []string {
	if col.ChangeValue {
		if set {
			if expr == nil {
				return []string{"drop expression if exists"}
			}
			c.Fail(errUnsupported("modifying generated columns"))
		}
		return nil
	}
	if expr != nil {
		return []string{" generated always as (" + c.Value(expr) + ") " + kind}
	}
	return nil
}
