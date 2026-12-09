package query

import (
	"regexp"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

// SQLiteProcessor processes SQLite results.
type SQLiteProcessor struct {
	BaseProcessor
}

var _ Processor = SQLiteProcessor{}

// ProcessColumns processes a column listing without the table's create
// statement, so collations and generation expressions are unknown.
func (p SQLiteProcessor) ProcessColumns(records []database.Record) []ColumnInfo {
	return p.ProcessColumnsSQL(records, "")
}

// ProcessColumnsSQL processes a pragma table_xinfo listing. createSQL is
// the table's create statement, from which collations and generation
// expressions are read. An integer column is auto-incrementing when it is
// the table's only primary key column.
func (SQLiteProcessor) ProcessColumnsSQL(records []database.Record, createSQL string) []ColumnInfo {
	var primaries int64
	for _, r := range records {
		primaries += recInt(r, "primary")
	}
	hasPrimaryKey := primaries == 1
	out := make([]ColumnInfo, len(records))
	for i, r := range records {
		name := recString(r, "name")
		typ := strings.ToLower(recString(r, "type"))
		typeName, _, _ := strings.Cut(typ, "(")
		col := ColumnInfo{
			Name: name, TypeName: typeName, Type: typ,
			Nullable:      recBool(r, "nullable"),
			Default:       recStringPtr(r, "default"),
			AutoIncrement: hasPrimaryKey && recBool(r, "primary") && typ == "integer",
		}
		safe := regexp.QuoteMeta(name)
		if m := regexp.MustCompile(`(?i)\b` + safe + `\b[^,(]+(?:\([^()]+\)[^,]*)?(?:(?:default|check|as)\s*(?:\(.*?\))?[^,]*)*collate\s+["'` + "`" + `]?(\w+)`).FindStringSubmatch(createSQL); m != nil {
			collation := strings.ToLower(m[1])
			col.Collation = &collation
		}
		switch recInt(r, "extra") {
		case 2, 3:
			g := &Generation{Type: "virtual"}
			if recInt(r, "extra") == 3 {
				g.Type = "stored"
			}
			if m := regexp.MustCompile(`(?i)\b` + safe + `\b[^,]+\s+as\s+\(((?:[^()]+|\((?:[^()]+|\([^()]*\))*\))*)\)`).FindStringSubmatch(createSQL); m != nil {
				expr := m[1]
				g.Expression = &expr
			}
			col.Generation = g
		}
		out[i] = col
	}
	return out
}

// ProcessIndexes lower-cases names and drops the "primary" entry when the
// listing has more than one primary index.
func (SQLiteProcessor) ProcessIndexes(records []database.Record) []IndexInfo {
	out := make([]IndexInfo, 0, len(records))
	primaries := 0
	for _, r := range records {
		idx := IndexInfo{
			Name:    strings.ToLower(recString(r, "name")),
			Columns: splitList(recString(r, "columns")),
			Unique:  recBool(r, "unique"),
			Primary: recBool(r, "primary"),
		}
		if idx.Primary {
			primaries++
		}
		out = append(out, idx)
	}
	if primaries > 1 {
		kept := out[:0]
		for _, idx := range out {
			if idx.Name != "primary" {
				kept = append(kept, idx)
			}
		}
		out = kept
	}
	return out
}

// ProcessForeignKeys reads the foreign key listing; SQLite foreign keys
// have no names.
func (SQLiteProcessor) ProcessForeignKeys(records []database.Record) []ForeignKeyInfo {
	out := make([]ForeignKeyInfo, len(records))
	for i, r := range records {
		out[i] = ForeignKeyInfo{
			Columns:        strings.Split(recString(r, "columns"), ","),
			ForeignSchema:  recString(r, "foreign_schema"),
			ForeignTable:   recString(r, "foreign_table"),
			ForeignColumns: strings.Split(recString(r, "foreign_columns"), ","),
			OnUpdate:       strings.ToLower(recString(r, "on_update")),
			OnDelete:       strings.ToLower(recString(r, "on_delete")),
		}
	}
	return out
}
