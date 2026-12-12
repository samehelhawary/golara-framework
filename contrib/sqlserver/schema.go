package sqlserver

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// SchemaGrammar is the SQL Server schema grammar. Like the source
// framework's, it quotes identifiers with double quotes (the connection
// runs with QUOTED_IDENTIFIER on) and string literals as N'...'.
type SchemaGrammar struct{ schema.BaseGrammar }

var _ schema.Grammar = SchemaGrammar{}

var (
	ssModifiers      = []string{"Collate", "Nullable", "Default", "Persisted", "Increment"}
	ssSerials        = []string{"tinyInteger", "smallInteger", "mediumInteger", "integer", "bigInteger"}
	ssFluentCommands = []string{schema.CmdDefault}
)

// Modifiers returns the SQL Server column modifiers.
func (SchemaGrammar) Modifiers() []string { return ssModifiers }

// FluentCommands returns the commands added for every column: the default
// constraint of a changed column.
func (SchemaGrammar) FluentCommands() []string { return ssFluentCommands }

// SupportsSchemaTransactions returns true.
func (SchemaGrammar) SupportsSchemaTransactions() bool { return true }

// quoteString quotes s as a Unicode string literal (N'...'), without
// escaping, as the source framework does.
func quoteString(s string) string { return "N'" + s + "'" }

// quoteStrings quotes each string and joins them with ", ".
func quoteStrings(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = quoteString(s)
	}
	return strings.Join(q, ", ")
}

func schemaOrCurrent(schemaName string) string {
	if schemaName != "" {
		return quoteString(schemaName)
	}
	return "schema_name()"
}

func schemaWhere(schemas []string, column string) string {
	switch len(schemas) {
	case 0:
		return ""
	case 1:
		return " and " + column + " = " + quoteString(schemas[0])
	default:
		return " and " + column + " in (" + quoteStrings(schemas) + ")"
	}
}

// CompileSchemas lists the schemas.
func (SchemaGrammar) CompileSchemas(*schema.Compiler) string {
	return "select name, iif(schema_id = schema_id(), 1, 0) as [default] from sys.schemas " +
		"where name not in ('information_schema', 'sys') and name not like 'db[_]%' order by name"
}

// CompileTableExists checks object_id for the table.
func (SchemaGrammar) CompileTableExists(_ *schema.Compiler, schemaName, table string) string {
	name := table
	if schemaName != "" {
		name = schemaName + "." + table
	}
	return "select (case when object_id(" + quoteString(name) + ", 'U') is null then 0 else 1 end) as [exists]"
}

// CompileTables lists the tables with their size.
func (SchemaGrammar) CompileTables(_ *schema.Compiler, schemas []string) string {
	return "select t.name as name, schema_name(t.schema_id) as [schema], sum(u.total_pages) * 8 * 1024 as size " +
		"from sys.tables as t " +
		"join sys.partitions as p on p.object_id = t.object_id " +
		"join sys.allocation_units as u on u.container_id = p.hobt_id " +
		"where t.is_ms_shipped = 0 and t.name <> 'sysdiagrams'" +
		schemaWhere(schemas, "schema_name(t.schema_id)") +
		" group by t.name, t.schema_id " +
		"order by [schema], t.name"
}

// CompileViews lists the views.
func (SchemaGrammar) CompileViews(_ *schema.Compiler, schemas []string) string {
	return "select name, schema_name(v.schema_id) as [schema], definition from sys.views as v " +
		"inner join sys.sql_modules as m on v.object_id = m.object_id " +
		"where v.is_ms_shipped = 0" +
		schemaWhere(schemas, "schema_name(v.schema_id)") +
		" order by [schema], name"
}

// CompileColumns lists the columns of a table.
func (SchemaGrammar) CompileColumns(_ *schema.Compiler, schemaName, table string) string {
	return "select col.name, type.name as type_name, " +
		"col.max_length as length, col.precision as precision, col.scale as places, " +
		"col.is_nullable as nullable, def.definition as [default], " +
		"col.is_identity as autoincrement, col.collation_name as collation, " +
		"com.definition as [expression], is_persisted as [persisted], " +
		"cast(prop.value as nvarchar(max)) as comment " +
		"from sys.columns as col " +
		"join sys.types as type on col.user_type_id = type.user_type_id " +
		"join sys.objects as obj on col.object_id = obj.object_id " +
		"join sys.schemas as scm on obj.schema_id = scm.schema_id " +
		"left join sys.default_constraints def on col.default_object_id = def.object_id and col.object_id = def.parent_object_id " +
		"left join sys.extended_properties as prop on obj.object_id = prop.major_id and col.column_id = prop.minor_id and prop.name = 'MS_Description' " +
		"left join sys.computed_columns as com on col.column_id = com.column_id and col.object_id = com.object_id " +
		"where obj.type in ('U', 'V') and obj.name = " + quoteString(table) + " and scm.name = " + schemaOrCurrent(schemaName) + " " +
		"order by col.column_id"
}

// CompileIndexes lists the indexes of a table.
func (SchemaGrammar) CompileIndexes(_ *schema.Compiler, schemaName, table string) string {
	return "select idx.name as name, string_agg(col.name, ',') within group (order by idxcol.key_ordinal) as columns, " +
		"idx.type_desc as [type], idx.is_unique as [unique], idx.is_primary_key as [primary] " +
		"from sys.indexes as idx " +
		"join sys.tables as tbl on idx.object_id = tbl.object_id " +
		"join sys.schemas as scm on tbl.schema_id = scm.schema_id " +
		"join sys.index_columns as idxcol on idx.object_id = idxcol.object_id and idx.index_id = idxcol.index_id " +
		"join sys.columns as col on idxcol.object_id = col.object_id and idxcol.column_id = col.column_id " +
		"where tbl.name = " + quoteString(table) + " and scm.name = " + schemaOrCurrent(schemaName) + " " +
		"group by idx.name, idx.type_desc, idx.is_unique, idx.is_primary_key"
}

// CompileForeignKeys lists the foreign keys of a table.
func (SchemaGrammar) CompileForeignKeys(_ *schema.Compiler, schemaName, table string) string {
	return "select fk.name as name, " +
		"string_agg(lc.name, ',') within group (order by fkc.constraint_column_id) as columns, " +
		"fs.name as foreign_schema, ft.name as foreign_table, " +
		"string_agg(fc.name, ',') within group (order by fkc.constraint_column_id) as foreign_columns, " +
		"fk.update_referential_action_desc as on_update, " +
		"fk.delete_referential_action_desc as on_delete " +
		"from sys.foreign_keys as fk " +
		"join sys.foreign_key_columns as fkc on fkc.constraint_object_id = fk.object_id " +
		"join sys.tables as lt on lt.object_id = fk.parent_object_id " +
		"join sys.schemas as ls on lt.schema_id = ls.schema_id " +
		"join sys.columns as lc on fkc.parent_object_id = lc.object_id and fkc.parent_column_id = lc.column_id " +
		"join sys.tables as ft on ft.object_id = fk.referenced_object_id " +
		"join sys.schemas as fs on ft.schema_id = fs.schema_id " +
		"join sys.columns as fc on fkc.referenced_object_id = fc.object_id and fkc.referenced_column_id = fc.column_id " +
		"where lt.name = " + quoteString(table) + " and ls.name = " + schemaOrCurrent(schemaName) + " " +
		"group by fk.name, fs.name, ft.name, fk.update_referential_action_desc, fk.delete_referential_action_desc"
}

// CompileEnableForeignKeyConstraints re-enables and re-checks the
// constraints of every table.
func (SchemaGrammar) CompileEnableForeignKeyConstraints(*schema.Compiler) string {
	return `EXEC sp_msforeachtable @command1="print '?'", @command2="ALTER TABLE ? WITH CHECK CHECK CONSTRAINT all";`
}

// CompileDisableForeignKeyConstraints disables the constraints of every
// table.
func (SchemaGrammar) CompileDisableForeignKeyConstraints(*schema.Compiler) string {
	return `EXEC sp_msforeachtable "ALTER TABLE ? NOCHECK CONSTRAINT all";`
}

// CompileDropAllTables drops every table.
func (SchemaGrammar) CompileDropAllTables() string {
	return "EXEC sp_msforeachtable 'DROP TABLE ?'"
}

// CompileDropAllForeignKeys drops every foreign key, so the tables can be
// dropped in any order.
func (SchemaGrammar) CompileDropAllForeignKeys() string {
	return `DECLARE @sql NVARCHAR(MAX) = N'';
            SELECT @sql += 'ALTER TABLE '
                + QUOTENAME(OBJECT_SCHEMA_NAME(parent_object_id)) + '.' + + QUOTENAME(OBJECT_NAME(parent_object_id))
                + ' DROP CONSTRAINT ' + QUOTENAME(name) + ';'
            FROM sys.foreign_keys;

            EXEC sp_executesql @sql;`
}

// CompileDropAllViews drops every view.
func (SchemaGrammar) CompileDropAllViews() string {
	return `DECLARE @sql NVARCHAR(MAX) = N'';
            SELECT @sql += 'DROP VIEW ' + QUOTENAME(OBJECT_SCHEMA_NAME(object_id)) + '.' + QUOTENAME(name) + ';'
            FROM sys.views;

            EXEC sp_executesql @sql;`
}

// CompileCommand compiles the SQL Server commands.
func (g SchemaGrammar) CompileCommand(c *schema.Compiler, bp *schema.Blueprint, cmd *schema.Command) []string {
	one := func(s string) []string { return []string{s} }
	table := func() string { return c.WrapTable(bp) }
	switch cmd.Name {
	case schema.CmdCreate:
		name := table()
		if bp.IsTemporary {
			name = query.NewCompiler(c.G.QueryGrammar(), "#"+c.Prefix()).WrapTable(bp.TableName())
		}
		return one("create table " + name + " (" + strings.Join(schema.ColumnsSQL(c, bp), ", ") + ")")
	case schema.CmdAdd:
		return one("alter table " + table() + " add " + schema.ColumnSQL(c, bp, cmd.Column))
	case schema.CmdRenameColumn:
		return one("sp_rename " + quoteString(table()+"."+c.Wrap(cmd.From)) + ", " + c.Wrap(cmd.To) + ", N'COLUMN'")
	case schema.CmdChange:
		return []string{
			g.CompileDropDefaultConstraint(c, bp, cmd),
			"alter table " + table() + " alter column " + schema.ColumnSQL(c, bp, cmd.Column),
		}
	case schema.CmdPrimary:
		return one("alter table " + table() + " add constraint " + c.Wrap(cmd.Index) + " primary key (" + c.Columnize(cmd.Columns) + ")")
	case schema.CmdUnique:
		return one("create unique index " + c.Wrap(cmd.Index) + " on " + table() + " (" + c.Columnize(cmd.Columns) + ")" + online(cmd))
	case schema.CmdIndex:
		return one("create index " + c.Wrap(cmd.Index) + " on " + table() + " (" + c.Columnize(cmd.Columns) + ")" + online(cmd))
	case schema.CmdSpatialIndex:
		return one("create spatial index " + c.Wrap(cmd.Index) + " on " + table() + " (" + c.Columnize(cmd.Columns) + ")")
	case schema.CmdDefault:
		col := cmd.Column
		if col != nil && col.ChangeValue && col.DefaultValue != nil {
			return one("alter table " + table() + " add default " + c.DefaultValue(col.DefaultValue) + " for " + c.Wrap(col))
		}
		return nil
	case schema.CmdDrop:
		return one("drop table " + table())
	case schema.CmdDropIfExists:
		return one("if object_id(" + quoteString(table()) + ", 'U') is not null drop table " + table())
	case schema.CmdDropColumn:
		return one(g.CompileDropDefaultConstraint(c, bp, cmd) + ";alter table " + table() + " drop column " + strings.Join(c.WrapArray(cmd.Columns), ", "))
	case schema.CmdDropPrimary, schema.CmdDropForeign:
		return one("alter table " + table() + " drop constraint " + c.Wrap(cmd.Index))
	case schema.CmdDropUnique, schema.CmdDropIndex, schema.CmdDropSpatialIndex:
		return one("drop index " + c.Wrap(cmd.Index) + " on " + table())
	case schema.CmdRename:
		return one("sp_rename " + quoteString(table()) + ", " + c.WrapTable(cmd.To))
	case schema.CmdRenameIndex:
		return one("sp_rename " + quoteString(table()+"."+c.Wrap(cmd.From)) + ", " + c.Wrap(cmd.To) + ", N'INDEX'")
	}
	return g.BaseGrammar.CompileCommand(c, bp, cmd)
}

func online(cmd *schema.Command) string {
	if cmd.Online {
		return " with (online = on)"
	}
	return ""
}

// CompileDropDefaultConstraint compiles the batch that drops the default
// constraints of the command's columns (a changed column, or dropped
// columns, which also lose their check constraints): SQL Server refuses to
// alter or drop a column that still has one.
func (SchemaGrammar) CompileDropDefaultConstraint(c *schema.Compiler, bp *schema.Blueprint, cmd *schema.Command) string {
	var names []string
	if cmd.Name == schema.CmdChange {
		names = []string{cmd.Column.Name}
	} else {
		names = cmd.ColumnNames()
	}
	columns := "'" + strings.Join(names, "', '") + "'"
	table := c.WrapTable(bp)
	tableName := quoteString(table)

	var sb strings.Builder
	sb.WriteString("DECLARE @sql NVARCHAR(MAX) = '';")
	sb.WriteString("SELECT @sql += 'ALTER TABLE " + table + " DROP CONSTRAINT ' + OBJECT_NAME([default_object_id]) + ';' ")
	sb.WriteString("FROM sys.columns ")
	sb.WriteString("WHERE [object_id] = OBJECT_ID(" + tableName + ") AND [name] in (" + columns + ") AND [default_object_id] <> 0;")
	if cmd.Name == schema.CmdDropColumn {
		sb.WriteString("SELECT @sql += 'ALTER TABLE " + table + " DROP CONSTRAINT ' + [name] + ';' ")
		sb.WriteString("FROM sys.check_constraints ")
		sb.WriteString("WHERE [parent_object_id] = OBJECT_ID(" + tableName + ") AND COL_NAME([parent_object_id], [parent_column_id]) in (" + columns + ");")
	}
	sb.WriteString("EXEC(@sql)")
	return sb.String()
}

func stringLength(col *schema.ColumnDefinition) int {
	if col.Length != nil && *col.Length > 0 {
		return *col.Length
	}
	return schema.DefaultStringLength()
}

func precision(col *schema.ColumnDefinition) int {
	if col.Precision != nil {
		return *col.Precision
	}
	return 0
}

// ColumnType returns the SQL Server type of a column.
func (g SchemaGrammar) ColumnType(c *schema.Compiler, col *schema.ColumnDefinition) string {
	switch col.Type {
	case "char":
		return fmt.Sprintf("nchar(%d)", stringLength(col))
	case "string":
		return fmt.Sprintf("nvarchar(%d)", stringLength(col))
	case "tinyText":
		return "nvarchar(255)"
	case "text", "mediumText", "longText", "json", "jsonb":
		return "nvarchar(max)"
	case "integer", "mediumInteger":
		return "int"
	case "bigInteger":
		return "bigint"
	case "smallInteger":
		return "smallint"
	case "tinyInteger":
		return "tinyint"
	case "float":
		if p := precision(col); p > 0 {
			return fmt.Sprintf("float(%d)", p)
		}
		return "float"
	case "double":
		return "double precision"
	case "decimal":
		return fmt.Sprintf("decimal(%d, %d)", col.Total, col.Places)
	case "boolean":
		return "bit"
	case "enum":
		return fmt.Sprintf(`nvarchar(255) check ("%s" in (%s))`, col.Name, quoteStrings(col.Allowed))
	case "date":
		if col.UseCurrentValue {
			col.DefaultValue = database.Raw("CAST(GETDATE() AS DATE)")
		}
		return "date"
	case "dateTime", "timestamp":
		if col.UseCurrentValue {
			col.DefaultValue = database.Raw("CURRENT_TIMESTAMP")
		}
		if p := precision(col); p > 0 {
			return fmt.Sprintf("datetime2(%d)", p)
		}
		return "datetime"
	case "dateTimeTz", "timestampTz":
		if col.UseCurrentValue {
			col.DefaultValue = database.Raw("CURRENT_TIMESTAMP")
		}
		if p := precision(col); p > 0 {
			return fmt.Sprintf("datetimeoffset(%d)", p)
		}
		return "datetimeoffset"
	case "time", "timeTz":
		if p := precision(col); p > 0 {
			return fmt.Sprintf("time(%d)", p)
		}
		return "time"
	case "year":
		if col.UseCurrentValue {
			col.DefaultValue = database.Raw("CAST(YEAR(GETDATE()) AS INTEGER)")
		}
		return "int"
	case "binary":
		if col.Length != nil && *col.Length > 0 {
			if col.Fixed {
				return fmt.Sprintf("binary(%d)", *col.Length)
			}
			return fmt.Sprintf("varbinary(%d)", *col.Length)
		}
		return "varbinary(max)"
	case "uuid":
		return "uniqueidentifier"
	case "ipAddress":
		return "nvarchar(45)"
	case "macAddress":
		return "nvarchar(17)"
	case "geometry", "geography":
		return col.Type
	case "computed":
		return "as (" + c.Value(col.Expression) + ")"
	}
	return g.BaseGrammar.ColumnType(c, col)
}

// Modify returns the SQL of a SQL Server column modifier.
func (SchemaGrammar) Modify(c *schema.Compiler, bp *schema.Blueprint, col *schema.ColumnDefinition, modifier string) []string {
	switch modifier {
	case "Collate":
		if col.CollationValue != "" {
			return []string{" collate " + col.CollationValue}
		}
	case "Nullable":
		if col.Type != "computed" {
			if col.IsNullable() {
				return []string{" null"}
			}
			return []string{" not null"}
		}
	case "Default":
		if !col.ChangeValue && col.DefaultValue != nil {
			return []string{" default " + c.DefaultValue(col.DefaultValue)}
		}
	case "Persisted":
		if col.ChangeValue {
			if col.Type == "computed" {
				if col.PersistedValue {
					return []string{" add persisted"}
				}
				return []string{" drop persisted"}
			}
			return nil
		}
		if col.PersistedValue {
			return []string{" persisted"}
		}
	case "Increment":
		if !col.ChangeValue && col.AutoIncrementValue && slices.Contains(ssSerials, col.Type) {
			if bp.HasCommand(schema.CmdPrimary) {
				return []string{" identity"}
			}
			return []string{" identity primary key"}
		}
	}
	return nil
}

// SchemaDialect is the SQL Server builder behaviour: dropping every table
// drops the foreign keys first, and the current schema is the user's
// default schema.
type SchemaDialect struct{ schema.BaseDialect }

var _ schema.Dialect = SchemaDialect{}

// DropAllTables drops every foreign key, then every table.
func (SchemaDialect) DropAllTables(ctx context.Context, b *schema.Builder) error {
	g := SchemaGrammar{}
	if err := b.Statement(ctx, func(*schema.Compiler) string { return g.CompileDropAllForeignKeys() }); err != nil {
		return err
	}
	return b.Statement(ctx, func(*schema.Compiler) string { return g.CompileDropAllTables() })
}

// DropAllViews drops every view.
func (SchemaDialect) DropAllViews(ctx context.Context, b *schema.Builder) error {
	return b.Statement(ctx, func(*schema.Compiler) string { return SchemaGrammar{}.CompileDropAllViews() })
}

// CurrentSchemaName returns the user's default schema.
func (SchemaDialect) CurrentSchemaName(ctx context.Context, b *schema.Builder) (string, error) {
	schemas, err := b.GetSchemas(ctx)
	if err != nil {
		return "", err
	}
	for _, s := range schemas {
		if s.Default {
			return s.Name, nil
		}
	}
	return "", nil
}

// ServerVersion reads the product version ("16.0.4135.4").
func (SchemaDialect) ServerVersion(ctx context.Context, b *schema.Builder) (string, error) {
	v, err := b.Connection().Scalar(ctx, "select cast(serverproperty('ProductVersion') as nvarchar(128))")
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
