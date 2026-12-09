package schema

import (
	"fmt"

	"github.com/samehelhawary/golara-framework/database/query"
)

func init() {
	Register("mariadb", MariaDBGrammar{}, MySQLDialect{})
}

// MariaDBGrammar is the MariaDB schema grammar: the MySQL grammar with
// MariaDB's JSON columns, uuid type, vector indexes and spatial reference
// syntax.
type MariaDBGrammar struct{ MySQLGrammar }

var (
	_ Grammar              = MariaDBGrammar{}
	_ VectorIndexDefaulter = MariaDBGrammar{}
)

func (MariaDBGrammar) isMariaDB() {}

// QueryGrammar returns query.MariaDBGrammar (json_value selectors).
func (MariaDBGrammar) QueryGrammar() query.Grammar { return query.MariaDBGrammar{} }

// VectorIndexDefaults returns no algorithm and MariaDB's index options.
func (MariaDBGrammar) VectorIndexDefaults() (algorithm, operatorClass string) {
	return "", "M=6 DISTANCE=cosine"
}

// CompileColumns lists the columns of a table, reporting longtext columns
// with a json_valid check constraint as json.
func (MariaDBGrammar) CompileColumns(_ *Compiler, schema, table string) string {
	isJSON := "c.data_type = 'longtext' and exists (select 1 from information_schema.check_constraints k " +
		"where k.constraint_schema = c.table_schema and k.table_name = c.table_name " +
		"and k.check_clause = concat('json_valid(`', replace(c.column_name, '`', '``'), '`)'))"
	return fmt.Sprintf("select c.column_name as `name`, if(%s, 'json', c.data_type) as `type_name`, "+
		"if(%s, 'json', c.column_type) as `type`, "+
		"c.collation_name as `collation`, c.is_nullable as `nullable`, "+
		"c.column_default as `default`, c.column_comment as `comment`, "+
		"c.generation_expression as `expression`, c.extra as `extra` "+
		"from information_schema.columns c where c.table_schema = %s and c.table_name = %s "+
		"order by c.ordinal_position asc", isJSON, isJSON, mySchemaOrCurrent(schema), QuoteString(table))
}

// CompileCommand adds MariaDB's vector index commands to the MySQL ones.
func (g MariaDBGrammar) CompileCommand(c *Compiler, bp *Blueprint, cmd *Command) []string {
	switch cmd.Name {
	case CmdVectorIndex:
		lock := ""
		if cmd.LockMode != "" {
			lock = ", lock=" + cmd.LockMode
		}
		return []string{"alter table " + c.WrapTable(bp) + " add vector index " + c.Wrap(cmd.Index) +
			"(" + c.Columnize(cmd.Columns) + ") " + cmd.OperatorClass + lock}
	case CmdDropVectorIndex:
		return []string{"alter table " + c.WrapTable(bp) + " drop index " + c.Wrap(cmd.Index)}
	}
	return g.MySQLGrammar.CompileCommand(c, bp, cmd)
}

// ColumnType uses the native uuid type from MariaDB 10.7.
func (g MariaDBGrammar) ColumnType(c *Compiler, col *ColumnDefinition) string {
	if col.Type == "uuid" {
		if VersionLess(c.ServerVersion(), "10.7.0") {
			return "char(36)"
		}
		return "uuid"
	}
	return g.MySQLGrammar.ColumnType(c, col)
}
