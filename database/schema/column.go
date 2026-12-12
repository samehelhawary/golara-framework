package schema

import "github.com/samehelhawary/golara-framework/support/str"

// IndexFlag is a fluent index request on a column: Index(), Index("name")
// or, when changing a column, Index(false) to drop the conventional index.
type IndexFlag struct {
	Set     bool   // the flag was given
	Enabled bool   // true: add the index; false: drop it (with Change)
	Name    string // an explicit index name
}

func flag(args []any) IndexFlag {
	f := IndexFlag{Set: true, Enabled: true}
	for _, a := range args {
		switch v := a.(type) {
		case bool:
			f.Enabled = v
		case string:
			f.Name = v
		}
	}
	return f
}

// ColumnDefinition describes one column of a blueprint. The column methods
// of Blueprint return it, and its modifier methods return it for chaining.
// Which modifiers a database honours depends on its grammar.
type ColumnDefinition struct {
	Type string
	Name string

	// Type parameters.
	Length     *int     // char, string, binary
	Precision  *int     // float, date-time types
	Total      int      // decimal
	Places     int      // decimal
	Fixed      bool     // binary
	Allowed    []string // enum, set
	Subtype    string   // geometry, geography
	SRID       int      // geometry, geography
	Expression string   // computed
	Dimensions *int     // vector
	Definition string   // raw column definition

	// Modifiers.
	AutoIncrementValue      bool
	UnsignedValue           bool
	NullableValue           *bool // nil: not given
	DefaultValue            any   // nil: no default
	UseCurrentValue         bool
	UseCurrentOnUpdateValue bool
	CollationValue          string
	CharsetValue            string
	CommentValue            *string
	AfterColumn             string
	FirstValue              bool
	StartingValueValue      *int
	VirtualAsValue          any
	VirtualAsSet            bool
	StoredAsValue           any
	StoredAsSet             bool
	VirtualAsJSONValue      string
	StoredAsJSONValue       string
	GeneratedAsValue        any // nil: none; true: plain identity; string/Expression: sequence options
	AlwaysValue             bool
	InvisibleValue          bool
	PersistedValue          bool
	InstantValue            bool
	LockValue               string
	ChangeValue             bool
	UsingValue              any
	RenameToValue           string

	// Fluent indexes.
	PrimaryFlag      IndexFlag
	UniqueFlag       IndexFlag
	IndexFlag        IndexFlag
	FulltextFlag     IndexFlag
	SpatialIndexFlag IndexFlag
	VectorIndexFlag  IndexFlag

	// Foreign id columns: the table and key column the column references.
	ReferencesTable  string
	ReferencesColumn string

	// Attributes holds dialect-specific attributes.
	Attributes map[string]any

	blueprint *Blueprint
}

// Nullable allows NULL values (Nullable(false) forbids them explicitly).
func (c *ColumnDefinition) Nullable(v ...bool) *ColumnDefinition {
	b := len(v) == 0 || v[0]
	c.NullableValue = &b
	return c
}

// IsNullable reports whether the column allows NULL.
func (c *ColumnDefinition) IsNullable() bool { return c.NullableValue != nil && *c.NullableValue }

// Default sets the default value: a string, number, bool, an Expression
// (inserted as is) or a value with a String method.
func (c *ColumnDefinition) Default(v any) *ColumnDefinition { c.DefaultValue = v; return c }

// Unsigned makes an integer column unsigned (MySQL).
func (c *ColumnDefinition) Unsigned(v ...bool) *ColumnDefinition {
	c.UnsignedValue = len(v) == 0 || v[0]
	return c
}

// AutoIncrement makes an integer column auto-incrementing (and the primary
// key on most databases).
func (c *ColumnDefinition) AutoIncrement() *ColumnDefinition { c.AutoIncrementValue = true; return c }

// From sets the starting value of an auto-incrementing column.
func (c *ColumnDefinition) From(n int) *ColumnDefinition { c.StartingValueValue = &n; return c }

// StartingValue is From.
func (c *ColumnDefinition) StartingValue(n int) *ColumnDefinition { return c.From(n) }

// UseCurrent sets the default to the current date or time.
func (c *ColumnDefinition) UseCurrent() *ColumnDefinition { c.UseCurrentValue = true; return c }

// UseCurrentOnUpdate sets the column to the current time on update (MySQL).
func (c *ColumnDefinition) UseCurrentOnUpdate() *ColumnDefinition {
	c.UseCurrentOnUpdateValue = true
	return c
}

// Collation sets the column collation.
func (c *ColumnDefinition) Collation(v string) *ColumnDefinition { c.CollationValue = v; return c }

// Charset sets the column character set (MySQL).
func (c *ColumnDefinition) Charset(v string) *ColumnDefinition { c.CharsetValue = v; return c }

// Comment sets the column comment.
func (c *ColumnDefinition) Comment(v string) *ColumnDefinition { c.CommentValue = &v; return c }

// After places the column after another column (MySQL).
func (c *ColumnDefinition) After(column string) *ColumnDefinition { c.AfterColumn = column; return c }

// First places the column first in the table (MySQL).
func (c *ColumnDefinition) First() *ColumnDefinition { c.FirstValue = true; return c }

// VirtualAs makes the column a virtual generated column (a string or an
// Expression). VirtualAs(nil) on a changed column drops the generation.
func (c *ColumnDefinition) VirtualAs(expr any) *ColumnDefinition {
	c.VirtualAsValue, c.VirtualAsSet = expr, true
	return c
}

// StoredAs makes the column a stored generated column (a string or an
// Expression). StoredAs(nil) on a changed column drops the generation.
func (c *ColumnDefinition) StoredAs(expr any) *ColumnDefinition {
	c.StoredAsValue, c.StoredAsSet = expr, true
	return c
}

// VirtualAsJSON makes the column a virtual column extracting a JSON path
// (MySQL).
func (c *ColumnDefinition) VirtualAsJSON(path string) *ColumnDefinition {
	c.VirtualAsJSONValue = path
	return c
}

// StoredAsJSON makes the column a stored column extracting a JSON path
// (MySQL).
func (c *ColumnDefinition) StoredAsJSON(path string) *ColumnDefinition {
	c.StoredAsJSONValue = path
	return c
}

// GeneratedAs makes the column an identity column (Postgres), optionally
// with sequence options.
func (c *ColumnDefinition) GeneratedAs(expr ...any) *ColumnDefinition {
	if len(expr) == 0 || expr[0] == nil {
		c.GeneratedAsValue = true
	} else {
		c.GeneratedAsValue = expr[0]
	}
	return c
}

// Always makes an identity column "generated always" (Postgres).
func (c *ColumnDefinition) Always(v ...bool) *ColumnDefinition {
	c.AlwaysValue = len(v) == 0 || v[0]
	return c
}

// Invisible hides the column from "select *" (MySQL).
func (c *ColumnDefinition) Invisible() *ColumnDefinition { c.InvisibleValue = true; return c }

// Persisted makes a computed column persisted (SQL Server).
func (c *ColumnDefinition) Persisted() *ColumnDefinition { c.PersistedValue = true; return c }

// Instant uses algorithm=instant for the column operation (MySQL).
func (c *ColumnDefinition) Instant() *ColumnDefinition { c.InstantValue = true; return c }

// Lock sets the DDL lock mode of the column operation (MySQL).
func (c *ColumnDefinition) Lock(mode string) *ColumnDefinition { c.LockValue = mode; return c }

// Change modifies an existing column instead of adding one.
func (c *ColumnDefinition) Change() *ColumnDefinition { c.ChangeValue = true; return c }

// Using sets the casting expression used when changing the column type
// (Postgres).
func (c *ColumnDefinition) Using(expr any) *ColumnDefinition { c.UsingValue = expr; return c }

// RenameTo renames the column while changing it (MySQL).
func (c *ColumnDefinition) RenameTo(name string) *ColumnDefinition { c.RenameToValue = name; return c }

// SetType changes the column type.
func (c *ColumnDefinition) SetType(t string) *ColumnDefinition { c.Type = t; return c }

// Primary adds a primary key on the column.
func (c *ColumnDefinition) Primary(v ...bool) *ColumnDefinition {
	c.PrimaryFlag = IndexFlag{Set: true, Enabled: len(v) == 0 || v[0]}
	return c
}

// Unique adds a unique index on the column: Unique(), Unique("name"), or
// Unique(false) on a changed column to drop it.
func (c *ColumnDefinition) Unique(nameOrEnabled ...any) *ColumnDefinition {
	c.UniqueFlag = flag(nameOrEnabled)
	return c
}

// Index adds an index on the column (a vector index on vector columns).
func (c *ColumnDefinition) Index(nameOrEnabled ...any) *ColumnDefinition {
	c.IndexFlag = flag(nameOrEnabled)
	return c
}

// Fulltext adds a full text index on the column.
func (c *ColumnDefinition) Fulltext(nameOrEnabled ...any) *ColumnDefinition {
	c.FulltextFlag = flag(nameOrEnabled)
	return c
}

// SpatialIndex adds a spatial index on the column.
func (c *ColumnDefinition) SpatialIndex(nameOrEnabled ...any) *ColumnDefinition {
	c.SpatialIndexFlag = flag(nameOrEnabled)
	return c
}

// VectorIndex adds a vector index on the column.
func (c *ColumnDefinition) VectorIndex(nameOrEnabled ...any) *ColumnDefinition {
	c.VectorIndexFlag = flag(nameOrEnabled)
	return c
}

// Set stores a dialect-specific attribute.
func (c *ColumnDefinition) Set(key string, v any) *ColumnDefinition {
	if c.Attributes == nil {
		c.Attributes = map[string]any{}
	}
	c.Attributes[key] = v
	return c
}

// Get returns a dialect-specific attribute.
func (c *ColumnDefinition) Get(key string) any { return c.Attributes[key] }

// Constrained adds a foreign key on the column that references the column
// (default "id", or the referenced model's key) of table (default: the
// plural of the column name without its "_id" suffix):
//
//	t.ForeignID("user_id").Constrained()          // references users(id)
//	t.ForeignID("author_id").Constrained("users")
//
// The optional arguments are table, column and the constraint name.
func (c *ColumnDefinition) Constrained(args ...string) *ForeignKeyDefinition {
	table, column, index := c.ReferencesTable, c.ReferencesColumn, ""
	if len(args) > 0 && args[0] != "" {
		table = args[0]
	}
	if len(args) > 1 && args[1] != "" {
		column = args[1]
	}
	if len(args) > 2 {
		index = args[2]
	}
	if column == "" {
		column = "id"
	}
	if table == "" {
		table = str.Plural(str.BeforeLast(c.Name, "_"+column))
	}
	return c.References(column, index).On(table)
}

// References adds a foreign key on the column referencing column; finish it
// with On(table).
func (c *ColumnDefinition) References(column string, indexName ...string) *ForeignKeyDefinition {
	name := ""
	if len(indexName) > 0 {
		name = indexName[0]
	}
	return c.blueprint.Foreign(c.Name, name).References(column)
}
