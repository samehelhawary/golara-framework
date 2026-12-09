package query

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

// Processor post-processes query results for one database: insert ids and
// the schema listings the schema builder reads.
type Processor interface {
	ProcessSelect(b *Builder, records []database.Record) []database.Record
	ProcessInsertGetID(ctx context.Context, b *Builder, sql string, values []any, sequence string) (any, error)
	ProcessSchemas(records []database.Record) []SchemaInfo
	ProcessTables(records []database.Record) []TableInfo
	ProcessViews(records []database.Record) []ViewInfo
	ProcessTypes(records []database.Record) []TypeInfo
	ProcessColumns(records []database.Record) []ColumnInfo
	ProcessIndexes(records []database.Record) []IndexInfo
	ProcessForeignKeys(records []database.Record) []ForeignKeyInfo
}

// SchemaInfo describes one schema (database).
type SchemaInfo struct {
	Name    string
	Path    string // SQLite only
	Default bool
}

// TableInfo describes one table.
type TableInfo struct {
	Name                string
	Schema              string
	SchemaQualifiedName string
	Size                *int64
	Comment             *string
	Collation           *string
	Engine              *string
}

// ViewInfo describes one view.
type ViewInfo struct {
	Name                string
	Schema              string
	SchemaQualifiedName string
	Definition          string
}

// TypeInfo describes one user-defined type (Postgres).
type TypeInfo struct {
	Name                string
	Schema              string
	SchemaQualifiedName string
	Implicit            bool
	Type                string
	Category            string
}

// Generation describes a generated column.
type Generation struct {
	Type       string // stored or virtual
	Expression *string
}

// ColumnInfo describes one column.
type ColumnInfo struct {
	Name          string
	TypeName      string
	Type          string
	Collation     *string
	Nullable      bool
	Default       *string
	AutoIncrement bool
	Comment       *string
	Generation    *Generation
}

// IndexInfo describes one index.
type IndexInfo struct {
	Name    string
	Columns []string
	Type    string
	Unique  bool
	Primary bool
}

// ForeignKeyInfo describes one foreign key.
type ForeignKeyInfo struct {
	Name           string
	Columns        []string
	ForeignSchema  string
	ForeignTable   string
	ForeignColumns []string
	OnUpdate       string
	OnDelete       string
}

// BaseProcessor is the shared processor.
type BaseProcessor struct{}

var _ Processor = BaseProcessor{}

// ProcessSelect returns the records unchanged.
func (BaseProcessor) ProcessSelect(_ *Builder, records []database.Record) []database.Record {
	return records
}

// ProcessInsertGetID runs the insert and returns the driver's last insert
// id.
func (BaseProcessor) ProcessInsertGetID(ctx context.Context, b *Builder, sql string, values []any, _ string) (any, error) {
	res, err := b.conn.Exec(ctx, sql, values...)
	if err != nil {
		return nil, err
	}
	if res == nil { // pretending
		return int64(0), nil
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return id, nil
}

// ProcessSchemas reads name, path and default.
func (BaseProcessor) ProcessSchemas(records []database.Record) []SchemaInfo {
	out := make([]SchemaInfo, len(records))
	for i, r := range records {
		out[i] = SchemaInfo{Name: recString(r, "name"), Path: recString(r, "path"), Default: recBool(r, "default")}
	}
	return out
}

// ProcessTables reads name, schema, size, comment, collation and engine.
func (BaseProcessor) ProcessTables(records []database.Record) []TableInfo {
	out := make([]TableInfo, len(records))
	for i, r := range records {
		t := TableInfo{Name: recString(r, "name"), Schema: recString(r, "schema")}
		t.SchemaQualifiedName = t.Name
		if recPresent(r, "schema") {
			t.SchemaQualifiedName = t.Schema + "." + t.Name
		}
		if recPresent(r, "size") {
			n := recInt(r, "size")
			t.Size = &n
		}
		t.Comment = recStringPtr(r, "comment")
		t.Collation = recStringPtr(r, "collation")
		t.Engine = recStringPtr(r, "engine")
		out[i] = t
	}
	return out
}

// ProcessViews reads name, schema and definition.
func (BaseProcessor) ProcessViews(records []database.Record) []ViewInfo {
	out := make([]ViewInfo, len(records))
	for i, r := range records {
		v := ViewInfo{Name: recString(r, "name"), Schema: recString(r, "schema"), Definition: recString(r, "definition")}
		v.SchemaQualifiedName = v.Name
		if recPresent(r, "schema") {
			v.SchemaQualifiedName = v.Schema + "." + v.Name
		}
		out[i] = v
	}
	return out
}

// ProcessTypes reads the type listing as is.
func (BaseProcessor) ProcessTypes(records []database.Record) []TypeInfo {
	out := make([]TypeInfo, len(records))
	for i, r := range records {
		t := TypeInfo{Name: recString(r, "name"), Schema: recString(r, "schema"), Implicit: recBool(r, "implicit"), Type: recString(r, "type"), Category: recString(r, "category")}
		t.SchemaQualifiedName = t.Schema + "." + t.Name
		out[i] = t
	}
	return out
}

// ProcessColumns reads the column listing as is.
func (BaseProcessor) ProcessColumns(records []database.Record) []ColumnInfo {
	out := make([]ColumnInfo, len(records))
	for i, r := range records {
		out[i] = ColumnInfo{
			Name: recString(r, "name"), TypeName: recString(r, "type_name"), Type: recString(r, "type"),
			Collation: recStringPtr(r, "collation"), Nullable: recBool(r, "nullable"), Default: recStringPtr(r, "default"),
			AutoIncrement: recBool(r, "auto_increment"), Comment: recStringPtr(r, "comment"),
		}
	}
	return out
}

// ProcessIndexes reads the index listing as is (columns comma separated).
func (BaseProcessor) ProcessIndexes(records []database.Record) []IndexInfo {
	out := make([]IndexInfo, len(records))
	for i, r := range records {
		out[i] = IndexInfo{Name: recString(r, "name"), Columns: splitList(recString(r, "columns")), Type: recString(r, "type"), Unique: recBool(r, "unique"), Primary: recBool(r, "primary")}
	}
	return out
}

// ProcessForeignKeys reads the foreign key listing as is.
func (BaseProcessor) ProcessForeignKeys(records []database.Record) []ForeignKeyInfo {
	out := make([]ForeignKeyInfo, len(records))
	for i, r := range records {
		out[i] = ForeignKeyInfo{
			Name: recString(r, "name"), Columns: splitList(recString(r, "columns")),
			ForeignSchema: recString(r, "foreign_schema"), ForeignTable: recString(r, "foreign_table"),
			ForeignColumns: splitList(recString(r, "foreign_columns")),
			OnUpdate:       strings.ToLower(recString(r, "on_update")), OnDelete: strings.ToLower(recString(r, "on_delete")),
		}
	}
	return out
}

// --- record helpers -------------------------------------------------------

func splitList(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}

func recPresent(r database.Record, key string) bool {
	v, ok := r.Get(key)
	return ok && v != nil
}

func recString(r database.Record, key string) string {
	v, _ := r.Get(key)
	return anyString(v)
}

func recStringPtr(r database.Record, key string) *string {
	v, ok := r.Get(key)
	if !ok || v == nil {
		return nil
	}
	s := anyString(v)
	return &s
}

func anyString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case bool:
		if x {
			return "1"
		}
		return ""
	}
	return fmt.Sprint(v)
}

func recBool(r database.Record, key string) bool {
	v, _ := r.Get(key)
	return truthy(v)
}

// truthy follows PHP's (bool) cast.
func truthy(v any) bool {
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

func recInt(r database.Record, key string) int64 {
	v, _ := r.Get(key)
	return toInt64(v)
}

// numericID converts an id to int64 when it is numeric, like PHP's
// is_numeric($id) ? (int) $id : $id.
func numericID(v any) any {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case int32:
		return int64(x)
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	case []byte:
		return numericID(string(x))
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return int64(f)
		}
		return x
	}
	return v
}

// PostgresProcessor processes Postgres results.
type PostgresProcessor struct {
	BaseProcessor
}

var _ Processor = PostgresProcessor{}

// ErrNoInsertID is returned when an insert returned no id row.
var ErrNoInsertID = errors.New("query: the insert returned no id")

// ProcessInsertGetID runs the "insert ... returning" statement on the
// write connection and reads the id column.
func (PostgresProcessor) ProcessInsertGetID(ctx context.Context, b *Builder, sql string, values []any, sequence string) (any, error) {
	b.conn.RecordsHaveBeenModified(ctx)
	records, err := b.conn.SelectFromWriteConnection(ctx, sql, values...)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, ErrNoInsertID
	}
	if sequence == "" {
		sequence = "id"
	}
	v, ok := records[0].Get(sequence)
	if !ok {
		return nil, fmt.Errorf("query: the insert did not return the %q column", sequence)
	}
	return numericID(v), nil
}

var pgTypeKinds = map[string]string{"b": "base", "c": "composite", "d": "domain", "e": "enum", "p": "pseudo", "r": "range", "m": "multirange"}

var pgTypeCategories = map[string]string{
	"a": "array", "b": "boolean", "c": "composite", "d": "date_time", "e": "enum", "g": "geometric",
	"i": "network_address", "n": "numeric", "p": "pseudo", "r": "range", "s": "string", "t": "timespan",
	"u": "user_defined", "v": "bit_string", "x": "unknown", "z": "internal_use",
}

// ProcessTypes maps the pg_type kind and category codes to names.
func (PostgresProcessor) ProcessTypes(records []database.Record) []TypeInfo {
	out := make([]TypeInfo, len(records))
	for i, r := range records {
		t := TypeInfo{Name: recString(r, "name"), Schema: recString(r, "schema"), Implicit: recBool(r, "implicit")}
		t.SchemaQualifiedName = t.Schema + "." + t.Name
		t.Type = pgTypeKinds[strings.ToLower(recString(r, "type"))]
		t.Category = pgTypeCategories[strings.ToLower(recString(r, "category"))]
		out[i] = t
	}
	return out
}

// ProcessColumns detects serial columns and generated columns.
func (PostgresProcessor) ProcessColumns(records []database.Record) []ColumnInfo {
	out := make([]ColumnInfo, len(records))
	for i, r := range records {
		def := recStringPtr(r, "default")
		generated := recString(r, "generated")
		isGenerated := truthy(mustGet(r, "generated"))
		c := ColumnInfo{
			Name: recString(r, "name"), TypeName: recString(r, "type_name"), Type: recString(r, "type"),
			Collation: recStringPtr(r, "collation"), Nullable: recBool(r, "nullable"),
			AutoIncrement: def != nil && strings.HasPrefix(*def, "nextval("),
			Comment:       recStringPtr(r, "comment"),
		}
		if isGenerated {
			g := &Generation{Expression: def}
			switch generated {
			case "s":
				g.Type = "stored"
			case "v":
				g.Type = "virtual"
			}
			c.Generation = g
		} else {
			c.Default = def
		}
		out[i] = c
	}
	return out
}

func mustGet(r database.Record, key string) any {
	v, _ := r.Get(key)
	return v
}

// ProcessIndexes lower-cases names and types.
func (PostgresProcessor) ProcessIndexes(records []database.Record) []IndexInfo {
	out := make([]IndexInfo, len(records))
	for i, r := range records {
		out[i] = IndexInfo{
			Name: strings.ToLower(recString(r, "name")), Columns: splitList(recString(r, "columns")),
			Type: strings.ToLower(recString(r, "type")), Unique: recBool(r, "unique"), Primary: recBool(r, "primary"),
		}
	}
	return out
}

var pgFKActions = map[string]string{"a": "no action", "r": "restrict", "c": "cascade", "n": "set null", "d": "set default"}

// ProcessForeignKeys maps the pg_constraint action codes to names.
func (PostgresProcessor) ProcessForeignKeys(records []database.Record) []ForeignKeyInfo {
	out := make([]ForeignKeyInfo, len(records))
	for i, r := range records {
		out[i] = ForeignKeyInfo{
			Name: recString(r, "name"), Columns: strings.Split(recString(r, "columns"), ","),
			ForeignSchema: recString(r, "foreign_schema"), ForeignTable: recString(r, "foreign_table"),
			ForeignColumns: strings.Split(recString(r, "foreign_columns"), ","),
			OnUpdate:       pgFKActions[strings.ToLower(recString(r, "on_update"))],
			OnDelete:       pgFKActions[strings.ToLower(recString(r, "on_delete"))],
		}
	}
	return out
}
