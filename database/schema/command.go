package schema

// Command names. A blueprint is a list of commands; the grammar compiles
// each one (CompileCommand) and skips names it does not know.
const (
	CmdCreate                      = "create"
	CmdAdd                         = "add"
	CmdChange                      = "change"
	CmdDrop                        = "drop"
	CmdDropIfExists                = "dropIfExists"
	CmdDropColumn                  = "dropColumn"
	CmdRenameColumn                = "renameColumn"
	CmdRename                      = "rename"
	CmdPrimary                     = "primary"
	CmdUnique                      = "unique"
	CmdIndex                       = "index"
	CmdFulltext                    = "fulltext"
	CmdSpatialIndex                = "spatialIndex"
	CmdVectorIndex                 = "vectorIndex"
	CmdForeign                     = "foreign"
	CmdDropPrimary                 = "dropPrimary"
	CmdDropUnique                  = "dropUnique"
	CmdDropIndex                   = "dropIndex"
	CmdDropFullText                = "dropFullText"
	CmdDropSpatialIndex            = "dropSpatialIndex"
	CmdDropVectorIndex             = "dropVectorIndex"
	CmdDropForeign                 = "dropForeign"
	CmdRenameIndex                 = "renameIndex"
	CmdTableComment                = "tableComment"
	CmdComment                     = "comment"
	CmdAutoIncrementStartingValues = "autoIncrementStartingValues"
	CmdDefault                     = "default"
	CmdAlter                       = "alter"

	// cmdColumn is the placeholder of a column added to an existing table;
	// it becomes CmdAdd or CmdChange when the blueprint is compiled.
	cmdColumn = "#column"
)

// Command is one blueprint command. Index and foreign key commands are
// configured through IndexDefinition and ForeignKeyDefinition.
type Command struct {
	Name string

	// Indexes.
	Index         string
	Columns       []any // column names, or Expressions for raw indexes
	Algorithm     string
	OperatorClass string
	Online        bool
	Language      string

	// Constraints (Postgres).
	Deferrable         *bool
	InitiallyImmediate *bool
	NullsNotDistinct   *bool
	NotValid           bool

	// DDL options (MySQL).
	LockMode string
	Inplace  bool

	// Foreign keys.
	On         string
	References []string
	OnDelete   string
	OnUpdate   string

	// Renames.
	From string
	To   string

	// Column commands (add, change, comment, ...).
	Column *ColumnDefinition

	// Table comment.
	Comment string

	// ShouldBeSkipped makes the blueprint skip the command.
	ShouldBeSkipped bool

	// Attributes holds dialect-specific attributes.
	Attributes map[string]any
}

// Set stores a dialect-specific attribute.
func (c *Command) Set(key string, v any) *Command {
	if c.Attributes == nil {
		c.Attributes = map[string]any{}
	}
	c.Attributes[key] = v
	return c
}

// Get returns a dialect-specific attribute.
func (c *Command) Get(key string) any { return c.Attributes[key] }

// ColumnNames returns the command's columns as strings (expressions give
// their SQL).
func (c *Command) ColumnNames() []string {
	out := make([]string, len(c.Columns))
	for i, col := range c.Columns {
		out[i] = columnName(col)
	}
	return out
}

func boolp(v []bool) *bool {
	b := len(v) == 0 || v[0]
	return &b
}

// IndexDefinition configures an index command.
type IndexDefinition struct{ *Command }

// Algorithm sets the index algorithm (MySQL, Postgres).
func (d *IndexDefinition) Algorithm(a string) *IndexDefinition { d.Command.Algorithm = a; return d }

// Deferrable makes a unique index deferrable (Postgres).
func (d *IndexDefinition) Deferrable(v ...bool) *IndexDefinition {
	d.Command.Deferrable = boolp(v)
	return d
}

// InitiallyImmediate sets when a deferrable unique index is checked
// (Postgres).
func (d *IndexDefinition) InitiallyImmediate(v ...bool) *IndexDefinition {
	d.Command.InitiallyImmediate = boolp(v)
	return d
}

// Inplace uses algorithm=inplace for the index operation (MySQL).
func (d *IndexDefinition) Inplace(v ...bool) *IndexDefinition {
	d.Command.Inplace = len(v) == 0 || v[0]
	return d
}

// Language sets the language of a full text index (Postgres).
func (d *IndexDefinition) Language(l string) *IndexDefinition { d.Command.Language = l; return d }

// Lock sets the DDL lock mode of the index operation (MySQL).
func (d *IndexDefinition) Lock(mode string) *IndexDefinition { d.LockMode = mode; return d }

// NullsNotDistinct treats NULLs as equal in a unique index (Postgres).
func (d *IndexDefinition) NullsNotDistinct(v ...bool) *IndexDefinition {
	d.Command.NullsNotDistinct = boolp(v)
	return d
}

// Online creates the index without locking the table (Postgres, SQL
// Server).
func (d *IndexDefinition) Online(v ...bool) *IndexDefinition {
	d.Command.Online = len(v) == 0 || v[0]
	return d
}

// ForeignKeyDefinition configures a foreign key command.
type ForeignKeyDefinition struct{ *Command }

// References sets the referenced columns.
func (d *ForeignKeyDefinition) References(columns ...string) *ForeignKeyDefinition {
	d.Command.References = columns
	return d
}

// On sets the referenced table.
func (d *ForeignKeyDefinition) On(table string) *ForeignKeyDefinition { d.Command.On = table; return d }

// OnDelete sets the ON DELETE action.
func (d *ForeignKeyDefinition) OnDelete(action string) *ForeignKeyDefinition {
	d.Command.OnDelete = action
	return d
}

// OnUpdate sets the ON UPDATE action.
func (d *ForeignKeyDefinition) OnUpdate(action string) *ForeignKeyDefinition {
	d.Command.OnUpdate = action
	return d
}

// CascadeOnUpdate cascades updates.
func (d *ForeignKeyDefinition) CascadeOnUpdate() *ForeignKeyDefinition { return d.OnUpdate("cascade") }

// RestrictOnUpdate restricts updates.
func (d *ForeignKeyDefinition) RestrictOnUpdate() *ForeignKeyDefinition {
	return d.OnUpdate("restrict")
}

// NullOnUpdate sets the key to null on update.
func (d *ForeignKeyDefinition) NullOnUpdate() *ForeignKeyDefinition { return d.OnUpdate("set null") }

// NoActionOnUpdate takes no action on update.
func (d *ForeignKeyDefinition) NoActionOnUpdate() *ForeignKeyDefinition {
	return d.OnUpdate("no action")
}

// CascadeOnDelete cascades deletes.
func (d *ForeignKeyDefinition) CascadeOnDelete() *ForeignKeyDefinition { return d.OnDelete("cascade") }

// RestrictOnDelete restricts deletes.
func (d *ForeignKeyDefinition) RestrictOnDelete() *ForeignKeyDefinition {
	return d.OnDelete("restrict")
}

// NullOnDelete sets the key to null on delete.
func (d *ForeignKeyDefinition) NullOnDelete() *ForeignKeyDefinition { return d.OnDelete("set null") }

// NoActionOnDelete takes no action on delete.
func (d *ForeignKeyDefinition) NoActionOnDelete() *ForeignKeyDefinition {
	return d.OnDelete("no action")
}

// Deferrable makes the constraint deferrable (Postgres).
func (d *ForeignKeyDefinition) Deferrable(v ...bool) *ForeignKeyDefinition {
	d.Command.Deferrable = boolp(v)
	return d
}

// InitiallyImmediate sets when a deferrable constraint is checked
// (Postgres).
func (d *ForeignKeyDefinition) InitiallyImmediate(v ...bool) *ForeignKeyDefinition {
	d.Command.InitiallyImmediate = boolp(v)
	return d
}

// NotValid adds the constraint without checking existing rows (Postgres).
func (d *ForeignKeyDefinition) NotValid() *ForeignKeyDefinition { d.Command.NotValid = true; return d }

// Inplace uses algorithm=inplace for the foreign key operation (MySQL).
func (d *ForeignKeyDefinition) Inplace(v ...bool) *ForeignKeyDefinition {
	d.Command.Inplace = len(v) == 0 || v[0]
	return d
}

// Lock sets the DDL lock mode of the foreign key operation (MySQL).
func (d *ForeignKeyDefinition) Lock(mode string) *ForeignKeyDefinition {
	d.LockMode = mode
	return d
}
