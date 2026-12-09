package sqlserver

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// Processor processes SQL Server results: insert ids and the schema
// listings.
type Processor struct {
	query.BaseProcessor
}

var _ query.Processor = Processor{}

// insertIDQuery reads the identity of the row inserted by the same batch.
const insertIDQuery = "; select cast(coalesce(scope_identity(), @@identity) as bigint) as [insertid]"

// ErrNoInsertID is returned when the identity of an insert cannot be read.
var ErrNoInsertID = errors.New("sqlserver: unable to retrieve the inserted id")

type pretender interface {
	Pretending(ctx context.Context) bool
}

// ProcessInsertGetID runs the insert and reads scope_identity() in the
// same batch on the write connection (the driver has no LastInsertId).
func (Processor) ProcessInsertGetID(ctx context.Context, b *query.Builder, sql string, values []any, _ string) (any, error) {
	conn := b.Connection()
	if conn == nil {
		return nil, errors.New("sqlserver: the builder has no connection")
	}
	conn.RecordsHaveBeenModified(ctx)
	records, err := conn.SelectFromWriteConnection(ctx, sql+insertIDQuery, values...)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		if p, ok := conn.(pretender); ok && p.Pretending(ctx) {
			return int64(0), nil
		}
		return nil, ErrNoInsertID
	}
	v, _ := records[0].Get("insertid")
	if v == nil {
		return nil, ErrNoInsertID
	}
	return numericID(v), nil
}

// numericID converts an id to int64 when it is numeric.
func numericID(v any) any {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case int32:
		return int64(x)
	case float64:
		return int64(x)
	case []byte:
		return numericID(string(x))
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			return n
		}
		return x
	}
	return v
}

// ProcessColumns formats the column types with their length or precision
// and reads computed columns as generated columns.
func (Processor) ProcessColumns(records []database.Record) []query.ColumnInfo {
	out := make([]query.ColumnInfo, len(records))
	for i, r := range records {
		typeName := str(r, "type_name")
		typ := typeName
		switch typeName {
		case "binary", "varbinary", "char", "varchar", "nchar", "nvarchar":
			if length := str(r, "length"); length == "-1" {
				typ = typeName + "(max)"
			} else {
				typ = typeName + "(" + length + ")"
			}
		case "decimal", "numeric":
			typ = typeName + "(" + str(r, "precision") + "," + str(r, "places") + ")"
		case "float", "datetime2", "datetimeoffset", "time":
			typ = typeName + "(" + str(r, "precision") + ")"
		}
		c := query.ColumnInfo{
			Name: str(r, "name"), TypeName: typeName, Type: typ,
			Collation: strPtr(r, "collation"), Nullable: truthy(r, "nullable"), Default: strPtr(r, "default"),
			AutoIncrement: truthy(r, "autoincrement"), Comment: strPtr(r, "comment"),
		}
		if expr := strPtr(r, "expression"); expr != nil && *expr != "" {
			g := &query.Generation{Type: "virtual", Expression: expr}
			if truthy(r, "persisted") {
				g.Type = "stored"
			}
			c.Generation = g
		}
		out[i] = c
	}
	return out
}

// ProcessIndexes lower-cases index names and types.
func (Processor) ProcessIndexes(records []database.Record) []query.IndexInfo {
	out := make([]query.IndexInfo, len(records))
	for i, r := range records {
		cols := []string{}
		if s := str(r, "columns"); s != "" {
			cols = strings.Split(s, ",")
		}
		out[i] = query.IndexInfo{
			Name: strings.ToLower(str(r, "name")), Columns: cols, Type: strings.ToLower(str(r, "type")),
			Unique: truthy(r, "unique"), Primary: truthy(r, "primary"),
		}
	}
	return out
}

// ProcessForeignKeys turns actions like NO_ACTION into "no action".
func (Processor) ProcessForeignKeys(records []database.Record) []query.ForeignKeyInfo {
	action := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, "_", " ")) }
	out := make([]query.ForeignKeyInfo, len(records))
	for i, r := range records {
		out[i] = query.ForeignKeyInfo{
			Name: str(r, "name"), Columns: strings.Split(str(r, "columns"), ","),
			ForeignSchema: str(r, "foreign_schema"), ForeignTable: str(r, "foreign_table"),
			ForeignColumns: strings.Split(str(r, "foreign_columns"), ","),
			OnUpdate:       action(str(r, "on_update")), OnDelete: action(str(r, "on_delete")),
		}
	}
	return out
}

func str(r database.Record, key string) string {
	v, _ := r.Get(key)
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	}
	return fmt.Sprint(v)
}

func strPtr(r database.Record, key string) *string {
	v, ok := r.Get(key)
	if !ok || v == nil {
		return nil
	}
	s := str(r, key)
	return &s
}

// truthy follows PHP's (bool) cast of a column value.
func truthy(r database.Record, key string) bool {
	v, _ := r.Get(key)
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != "" && x != "0"
	case []byte:
		return len(x) > 0 && string(x) != "0"
	case int64:
		return x != 0
	case int:
		return x != 0
	case int32:
		return x != 0
	case float64:
		return x != 0
	}
	return true
}
