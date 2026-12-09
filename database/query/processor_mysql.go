package query

import (
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

// MySQLProcessor processes MySQL results. Insert ids come from the
// driver's last insert id (BaseProcessor).
type MySQLProcessor struct {
	BaseProcessor
}

var _ Processor = MySQLProcessor{}

// MariaDBProcessor processes MariaDB results; it is the MySQL processor.
type MariaDBProcessor struct {
	MySQLProcessor
}

var _ Processor = MariaDBProcessor{}

// ProcessColumns reads the information_schema column listing: nullable is
// "YES", auto increment and generation come from "extra", and an empty
// comment is nil.
func (MySQLProcessor) ProcessColumns(records []database.Record) []ColumnInfo {
	out := make([]ColumnInfo, len(records))
	for i, r := range records {
		extra := recString(r, "extra")
		c := ColumnInfo{
			Name: recString(r, "name"), TypeName: recString(r, "type_name"), Type: recString(r, "type"),
			Collation: recStringPtr(r, "collation"), Nullable: recString(r, "nullable") == "YES",
			Default: recStringPtr(r, "default"), AutoIncrement: extra == "auto_increment",
		}
		if truthy(mustGet(r, "comment")) {
			c.Comment = recStringPtr(r, "comment")
		}
		if truthy(mustGet(r, "expression")) {
			g := &Generation{Expression: recStringPtr(r, "expression")}
			switch extra {
			case "STORED GENERATED":
				g.Type = "stored"
			case "VIRTUAL GENERATED":
				g.Type = "virtual"
			}
			c.Generation = g
		}
		out[i] = c
	}
	return out
}

// ProcessIndexes lower-cases names and types; the "primary" index is the
// primary key.
func (MySQLProcessor) ProcessIndexes(records []database.Record) []IndexInfo {
	out := make([]IndexInfo, len(records))
	for i, r := range records {
		name := strings.ToLower(recString(r, "name"))
		out[i] = IndexInfo{
			Name: name, Columns: splitList(recString(r, "columns")),
			Type: strings.ToLower(recString(r, "type")), Unique: recBool(r, "unique"), Primary: name == "primary",
		}
	}
	return out
}

// ProcessForeignKeys lower-cases the referential actions.
func (MySQLProcessor) ProcessForeignKeys(records []database.Record) []ForeignKeyInfo {
	out := make([]ForeignKeyInfo, len(records))
	for i, r := range records {
		out[i] = ForeignKeyInfo{
			Name: recString(r, "name"), Columns: strings.Split(recString(r, "columns"), ","),
			ForeignSchema: recString(r, "foreign_schema"), ForeignTable: recString(r, "foreign_table"),
			ForeignColumns: strings.Split(recString(r, "foreign_columns"), ","),
			OnUpdate:       strings.ToLower(recString(r, "on_update")), OnDelete: strings.ToLower(recString(r, "on_delete")),
		}
	}
	return out
}
