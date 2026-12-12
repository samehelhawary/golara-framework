package schema

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/support/str"
)

// Model is a type a foreign id column can reference (ForeignIDFor). Only
// TableName is required; the key defaults to an auto-incrementing integer
// "id" and the foreign key column to the singular table name plus "_id".
// Implement KeyNamer, KeyTyper or ForeignKeyNamer to change them.
type Model interface {
	TableName() string
}

// KeyNamer gives a model's primary key column.
type KeyNamer interface{ KeyName() string }

// KeyTyper gives a model's primary key type: "int" (default), "uuid" or
// "ulid".
type KeyTyper interface{ KeyType() string }

// ForeignKeyNamer gives the column that references a model from other
// tables.
type ForeignKeyNamer interface{ ForeignKey() string }

func modelKey(m Model) string {
	if k, ok := m.(KeyNamer); ok {
		return k.KeyName()
	}
	return "id"
}

func modelKeyType(m Model) string {
	if k, ok := m.(KeyTyper); ok {
		return k.KeyType()
	}
	return "int"
}

func modelForeignKey(m Model) string {
	if k, ok := m.(ForeignKeyNamer); ok {
		return k.ForeignKey()
	}
	return str.Singular(m.TableName()) + "_" + modelKey(m)
}

// Blueprint describes the changes to one table. Column methods return the
// column for chaining modifiers; index methods return an IndexDefinition;
// Foreign returns a ForeignKeyDefinition.
type Blueprint struct {
	builder  *Builder
	table    string
	columns  []*ColumnDefinition
	commands []*Command
	state    BlueprintState
	prepared bool
	err      error

	// EngineName, CharsetName and CollationName are table options (MySQL).
	EngineName    string
	CharsetName   string
	CollationName string
	// IsTemporary creates a temporary table.
	IsTemporary bool
	// AfterColumn places the columns added next after this column (MySQL).
	AfterColumn string
}

// BlueprintState tracks a table's columns, indexes and foreign keys while
// the commands of a blueprint compile, for databases (SQLite) that alter a
// table by recreating it. The grammar creates it through AlterGrammar.
type BlueprintState interface {
	Update(cmd *Command)
}

// NewBlueprint returns an empty blueprint for table on the builder's
// connection.
func NewBlueprint(b *Builder, table string, fn ...func(*Blueprint)) *Blueprint {
	bp := &Blueprint{builder: b, table: table}
	for _, f := range fn {
		f(bp)
	}
	return bp
}

// TableName returns the table the blueprint describes.
func (bp *Blueprint) TableName() string { return bp.table }

// Builder returns the blueprint's schema builder.
func (bp *Blueprint) Builder() *Builder { return bp.builder }

// Columns returns the columns of the blueprint.
func (bp *Blueprint) Columns() []*ColumnDefinition { return bp.columns }

// Commands returns the commands of the blueprint. Columns added to an
// existing table appear as add or change commands once the blueprint is
// compiled.
func (bp *Blueprint) Commands() []*Command { return bp.commands }

// State returns the blueprint state, or nil.
func (bp *Blueprint) State() BlueprintState { return bp.state }

// SetState sets the blueprint state (used by grammars that implement
// AlterGrammar).
func (bp *Blueprint) SetState(s BlueprintState) { bp.state = s }

// Err returns the first error recorded while describing the blueprint.
func (bp *Blueprint) Err() error { return bp.err }

func (bp *Blueprint) fail(err error) {
	if bp.err == nil && err != nil {
		bp.err = err
	}
}

// AddedColumns returns the columns to add (not changed ones).
func (bp *Blueprint) AddedColumns() []*ColumnDefinition {
	var out []*ColumnDefinition
	for _, c := range bp.columns {
		if !c.ChangeValue {
			out = append(out, c)
		}
	}
	return out
}

// ChangedColumns returns the columns to change.
func (bp *Blueprint) ChangedColumns() []*ColumnDefinition {
	var out []*ColumnDefinition
	for _, c := range bp.columns {
		if c.ChangeValue {
			out = append(out, c)
		}
	}
	return out
}

// Creating reports whether the blueprint creates its table.
func (bp *Blueprint) Creating() bool { return bp.HasCommand(CmdCreate) }

// HasCommand reports whether the blueprint has a command named name.
func (bp *Blueprint) HasCommand(name string) bool {
	for _, c := range bp.commands {
		if c.Name == name {
			return true
		}
	}
	return false
}

// CommandsNamed returns the commands named name.
func (bp *Blueprint) CommandsNamed(name string) []*Command {
	var out []*Command
	for _, c := range bp.commands {
		if c.Name == name {
			out = append(out, c)
		}
	}
	return out
}

// Build compiles the blueprint and runs its statements on the connection.
func (bp *Blueprint) Build(ctx context.Context) error {
	stmts, err := bp.ToSQL(ctx)
	if err != nil {
		return err
	}
	conn := bp.builder.conn
	for _, s := range stmts {
		if err := conn.Statement(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

// ToSQL compiles the blueprint to its DDL statements. The implied commands
// (fluent indexes, fluent commands, add/change) are added on the first
// call, so later calls return the same statements.
func (bp *Blueprint) ToSQL(ctx context.Context) ([]string, error) {
	if bp.err != nil {
		return nil, bp.err
	}
	if bp.builder == nil {
		return nil, errNoBuilder
	}
	c := bp.builder.compiler(ctx)
	if !bp.prepared {
		bp.prepared = true
		bp.addImpliedCommands(c)
	}
	if bp.err != nil {
		return nil, bp.err
	}
	var out []string
	for _, cmd := range bp.commands {
		if cmd.ShouldBeSkipped {
			continue
		}
		if bp.state != nil {
			bp.state.Update(cmd)
		}
		out = append(out, c.G.CompileCommand(c, bp, cmd)...)
		if err := c.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// --- implied commands ------------------------------------------------------

// FluentPrimarySkipper is implemented by grammars (MySQL) that define the
// primary key of a changed auto-increment column inline, so a fluent
// Primary on it adds no command.
type FluentPrimarySkipper interface {
	SkipsFluentPrimaryOnAutoIncrementChange() bool
}

// AlterGrammar is implemented by grammars (SQLite) that recreate a table to
// alter it: the commands named by AlterCommands are followed by an "alter"
// command, and the blueprint gets a state from NewBlueprintState.
type AlterGrammar interface {
	AlterCommands(c *Compiler) []string
	NewBlueprintState(c *Compiler, bp *Blueprint) (BlueprintState, error)
}

// VectorIndexDefaulter is implemented by grammars with their own default
// vector index algorithm and operator class (MariaDB).
type VectorIndexDefaulter interface {
	VectorIndexDefaults() (algorithm, operatorClass string)
}

func (bp *Blueprint) addImpliedCommands(c *Compiler) {
	bp.addFluentIndexes(c)
	bp.addFluentCommands(c)
	if !bp.Creating() {
		for _, cmd := range bp.commands {
			if cmd.Name == cmdColumn {
				if cmd.Column.ChangeValue {
					cmd.Name = CmdChange
				} else {
					cmd.Name = CmdAdd
				}
			}
		}
		bp.addAlterCommands(c)
	}
}

func (bp *Blueprint) addFluentIndexes(c *Compiler) {
	skipPrimary := false
	if s, ok := c.G.(FluentPrimarySkipper); ok {
		skipPrimary = s.SkipsFluentPrimaryOnAutoIncrementChange()
	}
	for _, col := range bp.columns {
		kinds := []struct {
			name string
			f    *IndexFlag
		}{
			{CmdPrimary, &col.PrimaryFlag},
			{CmdUnique, &col.UniqueFlag},
			{CmdIndex, &col.IndexFlagValue},
			{CmdFulltext, &col.FulltextFlag},
			{CmdSpatialIndex, &col.SpatialIndexFlag},
			{CmdVectorIndex, &col.VectorIndexFlag},
		}
		for _, k := range kinds {
			if k.name == CmdPrimary && skipPrimary && col.AutoIncrementValue && col.ChangeValue {
				break
			}
			if !k.f.Set {
				continue
			}
			name := k.name
			if name == CmdIndex && col.Type == "vector" {
				name = CmdVectorIndex
			}
			switch {
			case !k.f.Enabled:
				if col.ChangeValue {
					bp.dropIndexCommand(dropName(k.name), k.name, []string{col.Name})
				}
			default:
				bp.addIndexByName(name, col.Name, k.f.Name)
			}
			*k.f = IndexFlag{}
			break
		}
	}
}

func dropName(kind string) string {
	switch kind {
	case CmdPrimary:
		return CmdDropPrimary
	case CmdUnique:
		return CmdDropUnique
	case CmdIndex:
		return CmdDropIndex
	case CmdFulltext:
		return CmdDropFullText
	case CmdSpatialIndex:
		return CmdDropSpatialIndex
	default:
		return CmdDropVectorIndex
	}
}

func (bp *Blueprint) addIndexByName(kind, column, name string) {
	switch kind {
	case CmdVectorIndex:
		bp.VectorIndex(column, name)
	case CmdSpatialIndex:
		bp.SpatialIndex(column, name)
	default:
		bp.indexCommand(kind, []any{column}, name, "", "")
	}
}

func (bp *Blueprint) addFluentCommands(c *Compiler) {
	names := c.G.FluentCommands()
	if len(names) == 0 {
		return
	}
	for _, col := range bp.columns {
		for _, n := range names {
			bp.AddCommand(n).Column = col
		}
	}
}

func (bp *Blueprint) addAlterCommands(c *Compiler) {
	ag, ok := c.G.(AlterGrammar)
	if !ok {
		return
	}
	alter := map[string]bool{}
	for _, n := range ag.AlterCommands(c) {
		alter[n] = true
	}
	var (
		cmds     []*Command
		lastWas  bool
		hasAlter bool
	)
	for _, cmd := range bp.commands {
		if alter[cmd.Name] {
			hasAlter, lastWas = true, true
		} else if lastWas {
			cmds = append(cmds, &Command{Name: CmdAlter})
			lastWas = false
		}
		cmds = append(cmds, cmd)
	}
	if lastWas {
		cmds = append(cmds, &Command{Name: CmdAlter})
	}
	if hasAlter {
		st, err := ag.NewBlueprintState(c, bp)
		if err != nil {
			bp.fail(err)
		}
		bp.state = st
	}
	bp.commands = cmds
}

// --- table commands ----------------------------------------------------------

// Create marks the table to be created.
func (bp *Blueprint) Create() *Command { return bp.AddCommand(CmdCreate) }

// Engine sets the storage engine (MySQL).
func (bp *Blueprint) Engine(e string) { bp.EngineName = e }

// InnoDB uses the InnoDB storage engine (MySQL).
func (bp *Blueprint) InnoDB() { bp.EngineName = "InnoDB" }

// Charset sets the table character set (MySQL).
func (bp *Blueprint) Charset(c string) { bp.CharsetName = c }

// Collation sets the table collation.
func (bp *Blueprint) Collation(c string) { bp.CollationName = c }

// Temporary makes the table temporary.
func (bp *Blueprint) Temporary() { bp.IsTemporary = true }

// Drop drops the table.
func (bp *Blueprint) Drop() *Command { return bp.AddCommand(CmdDrop) }

// DropIfExists drops the table if it exists.
func (bp *Blueprint) DropIfExists() *Command { return bp.AddCommand(CmdDropIfExists) }

// DropColumn drops columns.
func (bp *Blueprint) DropColumn(columns ...string) *Command {
	cmd := bp.AddCommand(CmdDropColumn)
	cmd.Columns = toAny(columns)
	return cmd
}

// RenameColumn renames a column.
func (bp *Blueprint) RenameColumn(from, to string) *Command {
	cmd := bp.AddCommand(CmdRenameColumn)
	cmd.From, cmd.To = from, to
	return cmd
}

// DropPrimary drops the primary key: by name, by columns ([]string), or the
// conventional one when no argument is given.
func (bp *Blueprint) DropPrimary(index ...any) *Command {
	var idx any
	if len(index) > 0 {
		idx = index[0]
	}
	return bp.dropIndexArg(CmdDropPrimary, CmdPrimary, idx)
}

// DropUnique drops a unique index by name or by columns ([]string).
func (bp *Blueprint) DropUnique(index any) *Command {
	return bp.dropIndexArg(CmdDropUnique, CmdUnique, index)
}

// DropIndex drops an index by name or by columns ([]string).
func (bp *Blueprint) DropIndex(index any) *Command {
	return bp.dropIndexArg(CmdDropIndex, CmdIndex, index)
}

// DropFullText drops a full text index by name or by columns ([]string).
func (bp *Blueprint) DropFullText(index any) *Command {
	return bp.dropIndexArg(CmdDropFullText, CmdFulltext, index)
}

// DropSpatialIndex drops a spatial index by name or by columns ([]string).
func (bp *Blueprint) DropSpatialIndex(index any) *Command {
	return bp.dropIndexArg(CmdDropSpatialIndex, CmdSpatialIndex, index)
}

// DropVectorIndex drops a vector index by name or by columns ([]string).
func (bp *Blueprint) DropVectorIndex(index any) *Command {
	return bp.dropIndexArg(CmdDropVectorIndex, CmdVectorIndex, index)
}

// DropForeign drops a foreign key by name or by columns ([]string).
func (bp *Blueprint) DropForeign(index any) *Command {
	return bp.dropIndexArg(CmdDropForeign, CmdForeign, index)
}

// DropConstrainedForeignID drops a column and its foreign key.
func (bp *Blueprint) DropConstrainedForeignID(column string) *Command {
	bp.DropForeign([]string{column})
	return bp.DropColumn(column)
}

// DropForeignIDFor drops the column referencing model.
func (bp *Blueprint) DropForeignIDFor(m Model, column ...string) *Command {
	return bp.DropColumn(firstOr(column, modelForeignKey(m)))
}

// DropConstrainedForeignIDFor drops the column referencing model and its
// foreign key.
func (bp *Blueprint) DropConstrainedForeignIDFor(m Model, column ...string) *Command {
	return bp.DropConstrainedForeignID(firstOr(column, modelForeignKey(m)))
}

// RenameIndex renames an index.
func (bp *Blueprint) RenameIndex(from, to string) *Command {
	cmd := bp.AddCommand(CmdRenameIndex)
	cmd.From, cmd.To = from, to
	return cmd
}

// DropTimestamps drops created_at and updated_at.
func (bp *Blueprint) DropTimestamps() { bp.DropColumn("created_at", "updated_at") }

// DropTimestampsTz drops created_at and updated_at.
func (bp *Blueprint) DropTimestampsTz() { bp.DropTimestamps() }

// DropSoftDeletes drops the soft delete column (default deleted_at).
func (bp *Blueprint) DropSoftDeletes(column ...string) {
	bp.DropColumn(firstOr(column, "deleted_at"))
}

// DropSoftDeletesTz drops the soft delete column (default deleted_at).
func (bp *Blueprint) DropSoftDeletesTz(column ...string) { bp.DropSoftDeletes(column...) }

// DropRememberToken drops remember_token.
func (bp *Blueprint) DropRememberToken() { bp.DropColumn("remember_token") }

// DropMorphs drops the columns and index of a polymorphic relation.
func (bp *Blueprint) DropMorphs(name string, indexName ...string) {
	idx := firstOr(indexName, "")
	if idx == "" {
		idx = bp.CreateIndexName(CmdIndex, []string{name + "_type", name + "_id"})
	}
	bp.DropIndex(idx)
	bp.DropColumn(name+"_type", name+"_id")
}

// Rename renames the table.
func (bp *Blueprint) Rename(to string) *Command {
	cmd := bp.AddCommand(CmdRename)
	cmd.To = to
	return cmd
}

// Primary adds a primary key. columns is a column name, a []string or a
// []any (which may hold Expressions); the optional arguments are the index
// name and algorithm.
func (bp *Blueprint) Primary(columns any, nameAlgorithm ...string) *IndexDefinition {
	return bp.indexCommand(CmdPrimary, colsOf(columns), firstOr(nameAlgorithm, ""), at(nameAlgorithm, 1), "")
}

// Unique adds a unique index (see Primary for the arguments).
func (bp *Blueprint) Unique(columns any, nameAlgorithm ...string) *IndexDefinition {
	return bp.indexCommand(CmdUnique, colsOf(columns), firstOr(nameAlgorithm, ""), at(nameAlgorithm, 1), "")
}

// Index adds an index (see Primary for the arguments).
func (bp *Blueprint) Index(columns any, nameAlgorithm ...string) *IndexDefinition {
	return bp.indexCommand(CmdIndex, colsOf(columns), firstOr(nameAlgorithm, ""), at(nameAlgorithm, 1), "")
}

// FullText adds a full text index (see Primary for the arguments).
func (bp *Blueprint) FullText(columns any, nameAlgorithm ...string) *IndexDefinition {
	return bp.indexCommand(CmdFulltext, colsOf(columns), firstOr(nameAlgorithm, ""), at(nameAlgorithm, 1), "")
}

// SpatialIndex adds a spatial index; the optional arguments are the index
// name and operator class.
func (bp *Blueprint) SpatialIndex(columns any, nameOperatorClass ...string) *IndexDefinition {
	return bp.indexCommand(CmdSpatialIndex, colsOf(columns), firstOr(nameOperatorClass, ""), "", at(nameOperatorClass, 1))
}

// VectorIndex adds a vector index (hnsw with vector_cosine_ops, or the
// grammar's defaults).
func (bp *Blueprint) VectorIndex(column string, name ...string) *IndexDefinition {
	algorithm, opClass := "hnsw", "vector_cosine_ops"
	if bp.builder != nil {
		if d, ok := bp.builder.grammar.(VectorIndexDefaulter); ok {
			algorithm, opClass = d.VectorIndexDefaults()
		}
	}
	return bp.indexCommand(CmdVectorIndex, []any{column}, firstOr(name, ""), algorithm, opClass)
}

// RawIndex adds an index on a raw expression.
func (bp *Blueprint) RawIndex(expression, name string) *IndexDefinition {
	return bp.Index([]any{database.Raw(expression)}, name)
}

// Foreign adds a foreign key on columns (a name or a []string); finish it
// with References and On.
func (bp *Blueprint) Foreign(columns any, name ...string) *ForeignKeyDefinition {
	d := bp.indexCommand(CmdForeign, colsOf(columns), firstOr(name, ""), "", "")
	return &ForeignKeyDefinition{Command: d.Command}
}

// Comment sets the table comment.
func (bp *Blueprint) Comment(comment string) *Command {
	cmd := bp.AddCommand(CmdTableComment)
	cmd.Comment = comment
	return cmd
}

// --- columns -------------------------------------------------------------------

// ID adds an auto-incrementing big integer primary key (default "id").
func (bp *Blueprint) ID(column ...string) *ColumnDefinition {
	return bp.BigIncrements(firstOr(column, "id"))
}

// Increments adds an auto-incrementing unsigned integer primary key.
func (bp *Blueprint) Increments(column string) *ColumnDefinition {
	return bp.UnsignedInteger(column).AutoIncrement()
}

// IntegerIncrements is Increments.
func (bp *Blueprint) IntegerIncrements(column string) *ColumnDefinition {
	return bp.Increments(column)
}

// TinyIncrements adds an auto-incrementing unsigned tiny integer key.
func (bp *Blueprint) TinyIncrements(column string) *ColumnDefinition {
	return bp.UnsignedTinyInteger(column).AutoIncrement()
}

// SmallIncrements adds an auto-incrementing unsigned small integer key.
func (bp *Blueprint) SmallIncrements(column string) *ColumnDefinition {
	return bp.UnsignedSmallInteger(column).AutoIncrement()
}

// MediumIncrements adds an auto-incrementing unsigned medium integer key.
func (bp *Blueprint) MediumIncrements(column string) *ColumnDefinition {
	return bp.UnsignedMediumInteger(column).AutoIncrement()
}

// BigIncrements adds an auto-incrementing unsigned big integer key.
func (bp *Blueprint) BigIncrements(column string) *ColumnDefinition {
	return bp.UnsignedBigInteger(column).AutoIncrement()
}

// Char adds a char column (default length: DefaultStringLength).
func (bp *Blueprint) Char(column string, length ...int) *ColumnDefinition {
	c := bp.AddColumn("char", column)
	c.Length = stringLength(length)
	return c
}

// String adds a varchar column (default length: DefaultStringLength).
func (bp *Blueprint) String(column string, length ...int) *ColumnDefinition {
	c := bp.AddColumn("string", column)
	c.Length = stringLength(length)
	return c
}

func stringLength(length []int) *int {
	if len(length) > 0 && length[0] > 0 {
		return intPtr(length[0])
	}
	if n := DefaultStringLength(); n > 0 {
		return intPtr(n)
	}
	return nil
}

// TinyText adds a tiny text column.
func (bp *Blueprint) TinyText(column string) *ColumnDefinition {
	return bp.AddColumn("tinyText", column)
}

// Text adds a text column.
func (bp *Blueprint) Text(column string) *ColumnDefinition { return bp.AddColumn("text", column) }

// MediumText adds a medium text column.
func (bp *Blueprint) MediumText(column string) *ColumnDefinition {
	return bp.AddColumn("mediumText", column)
}

// LongText adds a long text column.
func (bp *Blueprint) LongText(column string) *ColumnDefinition {
	return bp.AddColumn("longText", column)
}

// Integer adds an integer column; chain AutoIncrement or Unsigned.
func (bp *Blueprint) Integer(column string) *ColumnDefinition { return bp.AddColumn("integer", column) }

// TinyInteger adds a tiny integer column.
func (bp *Blueprint) TinyInteger(column string) *ColumnDefinition {
	return bp.AddColumn("tinyInteger", column)
}

// SmallInteger adds a small integer column.
func (bp *Blueprint) SmallInteger(column string) *ColumnDefinition {
	return bp.AddColumn("smallInteger", column)
}

// MediumInteger adds a medium integer column.
func (bp *Blueprint) MediumInteger(column string) *ColumnDefinition {
	return bp.AddColumn("mediumInteger", column)
}

// BigInteger adds a big integer column.
func (bp *Blueprint) BigInteger(column string) *ColumnDefinition {
	return bp.AddColumn("bigInteger", column)
}

// UnsignedInteger adds an unsigned integer column.
func (bp *Blueprint) UnsignedInteger(column string) *ColumnDefinition {
	return bp.Integer(column).Unsigned()
}

// UnsignedTinyInteger adds an unsigned tiny integer column.
func (bp *Blueprint) UnsignedTinyInteger(column string) *ColumnDefinition {
	return bp.TinyInteger(column).Unsigned()
}

// UnsignedSmallInteger adds an unsigned small integer column.
func (bp *Blueprint) UnsignedSmallInteger(column string) *ColumnDefinition {
	return bp.SmallInteger(column).Unsigned()
}

// UnsignedMediumInteger adds an unsigned medium integer column.
func (bp *Blueprint) UnsignedMediumInteger(column string) *ColumnDefinition {
	return bp.MediumInteger(column).Unsigned()
}

// UnsignedBigInteger adds an unsigned big integer column.
func (bp *Blueprint) UnsignedBigInteger(column string) *ColumnDefinition {
	return bp.BigInteger(column).Unsigned()
}

// ForeignID adds an unsigned big integer column meant to reference another
// table; chain Constrained or References.
func (bp *Blueprint) ForeignID(column string) *ColumnDefinition {
	return bp.UnsignedBigInteger(column)
}

// ForeignIDFor adds the column referencing model: an integer, UUID or ULID
// column depending on the model's key type, named after the model's
// foreign key unless column is given. Constrained then references the
// model's table and key.
func (bp *Blueprint) ForeignIDFor(m Model, column ...string) *ColumnDefinition {
	name := firstOr(column, modelForeignKey(m))
	var c *ColumnDefinition
	switch modelKeyType(m) {
	case "uuid":
		c = bp.ForeignUUID(name)
	case "ulid":
		c = bp.ForeignULID(name)
	default:
		c = bp.ForeignID(name)
	}
	c.ReferencesTable, c.ReferencesColumn = m.TableName(), modelKey(m)
	return c
}

// ForeignUUIDFor adds a UUID column referencing model.
func (bp *Blueprint) ForeignUUIDFor(m Model, column ...string) *ColumnDefinition {
	c := bp.ForeignUUID(firstOr(column, modelForeignKey(m)))
	c.ReferencesTable, c.ReferencesColumn = m.TableName(), modelKey(m)
	return c
}

// ForeignULIDFor adds a ULID column referencing model.
func (bp *Blueprint) ForeignULIDFor(m Model, column ...string) *ColumnDefinition {
	c := bp.ForeignULID(firstOr(column, modelForeignKey(m)))
	c.ReferencesTable, c.ReferencesColumn = m.TableName(), modelKey(m)
	return c
}

// Float adds a float column (precision 53 unless given).
func (bp *Blueprint) Float(column string, precision ...int) *ColumnDefinition {
	c := bp.AddColumn("float", column)
	c.Precision = intPtr(53)
	if len(precision) > 0 {
		c.Precision = intPtr(precision[0])
	}
	return c
}

// Double adds a double column.
func (bp *Blueprint) Double(column string) *ColumnDefinition { return bp.AddColumn("double", column) }

// Decimal adds a decimal column: Decimal("price") is decimal(8, 2);
// Decimal("price", 10, 4) gives total and places.
func (bp *Blueprint) Decimal(column string, totalPlaces ...int) *ColumnDefinition {
	c := bp.AddColumn("decimal", column)
	c.Total, c.Places = 8, 2
	if len(totalPlaces) > 0 {
		c.Total = totalPlaces[0]
	}
	if len(totalPlaces) > 1 {
		c.Places = totalPlaces[1]
	}
	return c
}

// Boolean adds a boolean column.
func (bp *Blueprint) Boolean(column string) *ColumnDefinition { return bp.AddColumn("boolean", column) }

// Enum adds an enum column.
func (bp *Blueprint) Enum(column string, allowed []string) *ColumnDefinition {
	c := bp.AddColumn("enum", column)
	c.Allowed = allowed
	return c
}

// Set adds a set column (MySQL).
func (bp *Blueprint) Set(column string, allowed []string) *ColumnDefinition {
	c := bp.AddColumn("set", column)
	c.Allowed = allowed
	return c
}

// JSON adds a json column.
func (bp *Blueprint) JSON(column string) *ColumnDefinition { return bp.AddColumn("json", column) }

// JSONB adds a jsonb column.
func (bp *Blueprint) JSONB(column string) *ColumnDefinition { return bp.AddColumn("jsonb", column) }

// Date adds a date column.
func (bp *Blueprint) Date(column string) *ColumnDefinition { return bp.AddColumn("date", column) }

func (bp *Blueprint) timeColumn(typ, column string, precision []int) *ColumnDefinition {
	c := bp.AddColumn(typ, column)
	if len(precision) > 0 {
		c.Precision = intPtr(precision[0])
	} else if p, ok := DefaultTimePrecision(); ok {
		c.Precision = intPtr(p)
	}
	return c
}

// DateTime adds a date-time column (precision: DefaultTimePrecision unless
// given).
func (bp *Blueprint) DateTime(column string, precision ...int) *ColumnDefinition {
	return bp.timeColumn("dateTime", column, precision)
}

// DateTimeTz adds a date-time column with time zone.
func (bp *Blueprint) DateTimeTz(column string, precision ...int) *ColumnDefinition {
	return bp.timeColumn("dateTimeTz", column, precision)
}

// Time adds a time column.
func (bp *Blueprint) Time(column string, precision ...int) *ColumnDefinition {
	return bp.timeColumn("time", column, precision)
}

// TimeTz adds a time column with time zone.
func (bp *Blueprint) TimeTz(column string, precision ...int) *ColumnDefinition {
	return bp.timeColumn("timeTz", column, precision)
}

// Timestamp adds a timestamp column.
func (bp *Blueprint) Timestamp(column string, precision ...int) *ColumnDefinition {
	return bp.timeColumn("timestamp", column, precision)
}

// TimestampTz adds a timestamp column with time zone.
func (bp *Blueprint) TimestampTz(column string, precision ...int) *ColumnDefinition {
	return bp.timeColumn("timestampTz", column, precision)
}

// Timestamps adds nullable created_at and updated_at timestamps.
func (bp *Blueprint) Timestamps(precision ...int) []*ColumnDefinition {
	return []*ColumnDefinition{
		bp.Timestamp("created_at", precision...).Nullable(),
		bp.Timestamp("updated_at", precision...).Nullable(),
	}
}

// NullableTimestamps is Timestamps.
func (bp *Blueprint) NullableTimestamps(precision ...int) []*ColumnDefinition {
	return bp.Timestamps(precision...)
}

// TimestampsTz adds nullable created_at and updated_at timestamps with time
// zone.
func (bp *Blueprint) TimestampsTz(precision ...int) []*ColumnDefinition {
	return []*ColumnDefinition{
		bp.TimestampTz("created_at", precision...).Nullable(),
		bp.TimestampTz("updated_at", precision...).Nullable(),
	}
}

// NullableTimestampsTz is TimestampsTz.
func (bp *Blueprint) NullableTimestampsTz(precision ...int) []*ColumnDefinition {
	return bp.TimestampsTz(precision...)
}

// Datetimes adds nullable created_at and updated_at date-time columns.
func (bp *Blueprint) Datetimes(precision ...int) []*ColumnDefinition {
	return []*ColumnDefinition{
		bp.DateTime("created_at", precision...).Nullable(),
		bp.DateTime("updated_at", precision...).Nullable(),
	}
}

// columnAndPrecision reads the optional (column string, precision int)
// arguments of the soft delete columns.
func columnAndPrecision(def string, args []any) (string, []int) {
	column, precision := def, []int(nil)
	for _, a := range args {
		switch v := a.(type) {
		case string:
			column = v
		case int:
			precision = []int{v}
		}
	}
	return column, precision
}

// SoftDeletes adds a nullable deleted_at timestamp. The optional arguments
// are the column name (string) and precision (int).
func (bp *Blueprint) SoftDeletes(columnPrecision ...any) *ColumnDefinition {
	c, p := columnAndPrecision("deleted_at", columnPrecision)
	return bp.Timestamp(c, p...).Nullable()
}

// SoftDeletesTz adds a nullable deleted_at timestamp with time zone.
func (bp *Blueprint) SoftDeletesTz(columnPrecision ...any) *ColumnDefinition {
	c, p := columnAndPrecision("deleted_at", columnPrecision)
	return bp.TimestampTz(c, p...).Nullable()
}

// SoftDeletesDatetime adds a nullable deleted_at date-time column.
func (bp *Blueprint) SoftDeletesDatetime(columnPrecision ...any) *ColumnDefinition {
	c, p := columnAndPrecision("deleted_at", columnPrecision)
	return bp.DateTime(c, p...).Nullable()
}

// Year adds a year column.
func (bp *Blueprint) Year(column string) *ColumnDefinition { return bp.AddColumn("year", column) }

// Binary adds a binary column. The optional arguments are the length (int)
// and whether it is fixed-length (bool).
func (bp *Blueprint) Binary(column string, lengthFixed ...any) *ColumnDefinition {
	c := bp.AddColumn("binary", column)
	for _, a := range lengthFixed {
		switch v := a.(type) {
		case int:
			c.Length = intPtr(v)
		case bool:
			c.Fixed = v
		}
	}
	return c
}

// UUID adds a uuid column (default "uuid").
func (bp *Blueprint) UUID(column ...string) *ColumnDefinition {
	return bp.AddColumn("uuid", firstOr(column, "uuid"))
}

// ForeignUUID adds a uuid column meant to reference another table.
func (bp *Blueprint) ForeignUUID(column string) *ColumnDefinition {
	return bp.AddColumn("uuid", column)
}

// ULID adds a char(26) column. The optional arguments are the column name
// (string, default "ulid") and length (int).
func (bp *Blueprint) ULID(columnLength ...any) *ColumnDefinition {
	column, length := "ulid", 26
	for _, a := range columnLength {
		switch v := a.(type) {
		case string:
			column = v
		case int:
			length = v
		}
	}
	return bp.Char(column, length)
}

// ForeignULID adds a char(26) column meant to reference another table.
func (bp *Blueprint) ForeignULID(column string, length ...int) *ColumnDefinition {
	c := bp.AddColumn("char", column)
	c.Length = intPtr(firstOr(length, 26))
	return c
}

// IPAddress adds an IP address column (default "ip_address").
func (bp *Blueprint) IPAddress(column ...string) *ColumnDefinition {
	return bp.AddColumn("ipAddress", firstOr(column, "ip_address"))
}

// MACAddress adds a MAC address column (default "mac_address").
func (bp *Blueprint) MACAddress(column ...string) *ColumnDefinition {
	return bp.AddColumn("macAddress", firstOr(column, "mac_address"))
}

// Geometry adds a geometry column. The optional arguments are the subtype
// (string) and SRID (int, default 0).
func (bp *Blueprint) Geometry(column string, subtypeSRID ...any) *ColumnDefinition {
	return bp.spatial("geometry", column, 0, subtypeSRID)
}

// Geography adds a geography column. The optional arguments are the
// subtype (string) and SRID (int, default 4326).
func (bp *Blueprint) Geography(column string, subtypeSRID ...any) *ColumnDefinition {
	return bp.spatial("geography", column, 4326, subtypeSRID)
}

func (bp *Blueprint) spatial(typ, column string, srid int, args []any) *ColumnDefinition {
	c := bp.AddColumn(typ, column)
	c.SRID = srid
	for _, a := range args {
		switch v := a.(type) {
		case string:
			c.Subtype = v
		case int:
			c.SRID = v
		}
	}
	return c
}

// Computed adds a computed column (SQL Server).
func (bp *Blueprint) Computed(column, expression string) *ColumnDefinition {
	c := bp.AddColumn("computed", column)
	c.Expression = expression
	return c
}

// Vector adds a vector column.
func (bp *Blueprint) Vector(column string, dimensions ...int) *ColumnDefinition {
	c := bp.AddColumn("vector", column)
	if len(dimensions) > 0 && dimensions[0] != 0 {
		c.Dimensions = intPtr(dimensions[0])
	}
	return c
}

// Tsvector adds a tsvector column (Postgres).
func (bp *Blueprint) Tsvector(column string) *ColumnDefinition {
	return bp.AddColumn("tsvector", column)
}

// morphArgs reads the optional index name and "after" column.
func morphArgs(args []string) (index, after string) { return at(args, 0), at(args, 1) }

// Morphs adds the type and id columns of a polymorphic relation and an
// index on them, using DefaultMorphKeyType for the id. The optional
// arguments are the index name and the column to add them after.
func (bp *Blueprint) Morphs(name string, indexAfter ...string) {
	switch DefaultMorphKeyType() {
	case "uuid":
		bp.UUIDMorphs(name, indexAfter...)
	case "ulid":
		bp.ULIDMorphs(name, indexAfter...)
	default:
		bp.NumericMorphs(name, indexAfter...)
	}
}

// NullableMorphs adds nullable polymorphic columns.
func (bp *Blueprint) NullableMorphs(name string, indexAfter ...string) {
	switch DefaultMorphKeyType() {
	case "uuid":
		bp.NullableUUIDMorphs(name, indexAfter...)
	case "ulid":
		bp.NullableULIDMorphs(name, indexAfter...)
	default:
		bp.NullableNumericMorphs(name, indexAfter...)
	}
}

func (bp *Blueprint) morphs(name string, args []string, nullable bool, id func(string) *ColumnDefinition) {
	index, after := morphArgs(args)
	t := bp.String(name + "_type").After(after)
	i := id(name + "_id")
	if after != "" {
		i.After(name + "_type")
	}
	if nullable {
		t.Nullable()
		i.Nullable()
	}
	bp.Index([]string{name + "_type", name + "_id"}, index)
}

// NumericMorphs adds polymorphic columns with an unsigned big integer id.
func (bp *Blueprint) NumericMorphs(name string, indexAfter ...string) {
	bp.morphs(name, indexAfter, false, bp.UnsignedBigInteger)
}

// NullableNumericMorphs adds nullable polymorphic columns with an integer
// id.
func (bp *Blueprint) NullableNumericMorphs(name string, indexAfter ...string) {
	bp.morphs(name, indexAfter, true, bp.UnsignedBigInteger)
}

// UUIDMorphs adds polymorphic columns with a UUID id.
func (bp *Blueprint) UUIDMorphs(name string, indexAfter ...string) {
	bp.morphs(name, indexAfter, false, func(c string) *ColumnDefinition { return bp.UUID(c) })
}

// NullableUUIDMorphs adds nullable polymorphic columns with a UUID id.
func (bp *Blueprint) NullableUUIDMorphs(name string, indexAfter ...string) {
	bp.morphs(name, indexAfter, true, func(c string) *ColumnDefinition { return bp.UUID(c) })
}

// ULIDMorphs adds polymorphic columns with a ULID id.
func (bp *Blueprint) ULIDMorphs(name string, indexAfter ...string) {
	bp.morphs(name, indexAfter, false, func(c string) *ColumnDefinition { return bp.ULID(c) })
}

// NullableULIDMorphs adds nullable polymorphic columns with a ULID id.
func (bp *Blueprint) NullableULIDMorphs(name string, indexAfter ...string) {
	bp.morphs(name, indexAfter, true, func(c string) *ColumnDefinition { return bp.ULID(c) })
}

// RememberToken adds a nullable remember_token varchar(100).
func (bp *Blueprint) RememberToken() *ColumnDefinition {
	return bp.String("remember_token", 100).Nullable()
}

// RawColumn adds a column with a raw type definition.
func (bp *Blueprint) RawColumn(column, definition string) *ColumnDefinition {
	c := bp.AddColumn("raw", column)
	c.Definition = definition
	return c
}

// AddColumn adds a column of type typ.
func (bp *Blueprint) AddColumn(typ, name string) *ColumnDefinition {
	return bp.AddColumnDefinition(&ColumnDefinition{Type: typ, Name: name})
}

// AddColumnDefinition adds a column definition.
func (bp *Blueprint) AddColumnDefinition(c *ColumnDefinition) *ColumnDefinition {
	c.blueprint = bp
	bp.columns = append(bp.columns, c)
	if !bp.Creating() {
		bp.commands = append(bp.commands, &Command{Name: cmdColumn, Column: c})
	}
	if bp.AfterColumn != "" {
		c.After(bp.AfterColumn)
		bp.AfterColumn = c.Name
	}
	return c
}

// After adds the columns fn adds after column (MySQL).
func (bp *Blueprint) After(column string, fn func(*Blueprint)) {
	bp.AfterColumn = column
	fn(bp)
	bp.AfterColumn = ""
}

// RemoveColumn removes a column from the blueprint.
func (bp *Blueprint) RemoveColumn(name string) *Blueprint {
	cols := bp.columns[:0]
	for _, c := range bp.columns {
		if c.Name != name {
			cols = append(cols, c)
		}
	}
	bp.columns = cols
	cmds := bp.commands[:0]
	for _, c := range bp.commands {
		if c.Column == nil || c.Name != cmdColumn || c.Column.Name != name {
			cmds = append(cmds, c)
		}
	}
	bp.commands = cmds
	return bp
}

// AddCommand appends a command named name and returns it. Grammars compile
// custom command names in CompileCommand.
func (bp *Blueprint) AddCommand(name string) *Command {
	cmd := &Command{Name: name}
	bp.commands = append(bp.commands, cmd)
	return cmd
}

func (bp *Blueprint) indexCommand(typ string, columns []any, index, algorithm, operatorClass string) *IndexDefinition {
	if index == "" {
		names := make([]string, len(columns))
		for i, c := range columns {
			names[i] = columnName(c)
		}
		index = bp.CreateIndexName(typ, names)
	}
	cmd := bp.AddCommand(typ)
	cmd.Index, cmd.Columns, cmd.Algorithm, cmd.OperatorClass = index, columns, algorithm, operatorClass
	return &IndexDefinition{Command: cmd}
}

func (bp *Blueprint) dropIndexCommand(command, typ string, columns []string) *Command {
	return bp.indexCommand(command, toAny(columns), bp.CreateIndexName(typ, columns), "", "").Command
}

func (bp *Blueprint) dropIndexArg(command, typ string, index any) *Command {
	switch v := index.(type) {
	case []string:
		return bp.dropIndexCommand(command, typ, v)
	case []any:
		names := make([]string, len(v))
		for i, c := range v {
			names[i] = columnName(c)
		}
		return bp.dropIndexCommand(command, typ, names)
	case string:
		return bp.indexCommand(command, nil, v, "", "").Command
	case nil:
		return bp.indexCommand(command, nil, bp.CreateIndexName(typ, nil), "", "").Command
	default:
		bp.fail(fmt.Errorf("schema: %s takes an index name or a []string of columns, got %T", command, index))
		return &Command{Name: command}
	}
}

// CreateIndexName returns the conventional index name: table, columns and
// type joined by "_", lower case, with "-" and "." replaced by "_". The
// table prefix is included when the connection's prefix_indexes option is
// set.
func (bp *Blueprint) CreateIndexName(typ string, columns []string) string {
	table := bp.table
	if bp.builder != nil && truthy(bp.builder.conn.Config().Options["prefix_indexes"]) {
		prefix := bp.builder.conn.TablePrefix()
		if i := strings.LastIndexByte(table, '.'); i >= 0 {
			table = table[:i] + "." + prefix + table[i+1:]
		} else {
			table = prefix + table
		}
	}
	index := strings.ToLower(table + "_" + strings.Join(columns, "_") + "_" + typ)
	return strings.NewReplacer("-", "_", ".", "_").Replace(index)
}

// --- helpers ---------------------------------------------------------------------

func columnName(c any) string {
	switch v := c.(type) {
	case string:
		return v
	case database.Expression:
		return v.SQL
	case *database.Expression:
		return v.SQL
	case *ColumnDefinition:
		return v.Name
	default:
		return fmt.Sprint(v)
	}
}

func colsOf(columns any) []any {
	switch v := columns.(type) {
	case string:
		return []any{v}
	case []string:
		return toAny(v)
	case []any:
		return v
	case nil:
		return nil
	default:
		return []any{v}
	}
}

func toAny(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

func firstOr[T comparable](v []T, def T) T {
	var zero T
	if len(v) > 0 && v[0] != zero {
		return v[0]
	}
	return def
}

func at(v []string, i int) string {
	if i < len(v) {
		return v[i]
	}
	return ""
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != "" && x != "0" && !strings.EqualFold(x, "false")
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	default:
		return true
	}
}

// errNoBuilder is returned for a blueprint created without a builder.
var errNoBuilder = errors.New("schema: the blueprint has no schema builder")
