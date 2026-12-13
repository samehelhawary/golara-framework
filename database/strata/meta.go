package strata

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/internal/reflectx"
)

// This file is the contract between "golara gen models" and the strata
// runtime. The generator writes, for every //golara:model struct Post,
// an init function that calls Register with a *Meta[*Post]; the runtime
// reads only the Meta, never the struct through reflection.
//
// Columns are addressed by their index in Meta.Columns. The generator
// emits the column constants, field pointers and values in that order.

// KeyKind is the Go kind of a model's primary key, the source framework's
// $keyType.
type KeyKind string

// The key kinds.
const (
	KeyInt    KeyKind = "int"
	KeyString KeyKind = "string" // UUID and ULID keys
)

// UniqueIDKind is the kind of unique ID a model generates on insert.
type UniqueIDKind string

// The unique ID kinds.
const (
	UniqueIDUUID  UniqueIDKind = "uuid"  // ordered UUID, version 7 (HasUuids)
	UniqueIDUUID4 UniqueIDKind = "uuid4" // HasVersion4Uuids
	UniqueIDULID  UniqueIDKind = "ulid"  // HasUlids
)

// Meta describes one model type: its table, keys, columns and the
// generated accessors the runtime uses to scan, insert and update it.
// "golara gen models" writes it, and applications read it through MetaOf;
// they do not build one. The accessor fields (AppendJSON, Ptr, Value,
// Model, New, Copy, NewN) are for generated code and for the framework's
// own packages. They are outside the compatibility promise of the 1.x
// API: a minor release may change them together with the generator, so
// run "golara gen models" again after upgrading.
type Meta[T any] struct {
	// Name is the Go type name ("User"); it names the model in errors.
	Name string
	// Table is the table name: the //golara:model table= option, or the
	// snake_case plural of the type name, as the source framework does.
	Table string
	// Connection is the connection name; "" uses the default connection.
	Connection string
	// PrimaryKey is the primary key column ("id").
	PrimaryKey string
	// KeyType is KeyInt or KeyString (UUID/ULID keys), as the source's
	// $keyType.
	KeyType KeyKind
	// Incrementing is true when the database generates the key.
	Incrementing bool
	// Timestamps is true when the model maintains CreatedAt/UpdatedAt.
	Timestamps bool
	// CreatedAt and UpdatedAt are the timestamp columns ("created_at",
	// "updated_at"); "" disables one of them, as setting the source's
	// CREATED_AT or UPDATED_AT constant to null does.
	CreatedAt, UpdatedAt string
	// Columns lists the database columns in field order.
	Columns []string
	// Track enables dirty tracking (the default); "//golara:model notrack"
	// turns it off, so saves write every column.
	Track bool

	// SoftDelete is the soft-delete column ("deleted_at") when the model
	// embeds SoftDeletes or sets the softdeletes=column option; "" when
	// the model does not soft delete.
	SoftDelete string
	// UniqueIDs is the kind of unique ID generated on insert for the
	// UniqueIDColumns that are empty: UniqueIDUUID (ordered, version 7:
	// the source's HasUuids), UniqueIDUUID4 (HasVersion4Uuids) or
	// UniqueIDULID (HasUlids); "" generates none. The generator sets it from an embedded UUIDModel
	// or ULIDModel or the uuid, uuid4 and ulid options.
	UniqueIDs UniqueIDKind
	// UniqueIDColumns are the columns that receive unique IDs (the
	// source's uniqueIds); the generator defaults it to the primary key.
	UniqueIDColumns []string
	// Relations lists the model's relations, in field order. The
	// generator emits one *Relation per rel:"..." field (see relation.go)
	// and the same values in the <Model>Rel variable.
	Relations []Relationship[T]

	// Fillable and Guarded are the mass-assignment lists (the source's
	// $fillable and $guarded) used by Fill and the attribute-map helpers.
	// The generator fills them from fields tagged fillable:"" and
	// guarded:""; a model with neither tag is totally guarded
	// (Guarded = ["*"]), as in the source, unless it has the
	// "//golara:model unguarded" option.
	Fillable, Guarded []string
	// ReadOnly lists columns that are scanned when a query selects them
	// but never inserted, updated or dirty-checked: fields that hold
	// aggregates ("posts_count" from WithCount) or other computed
	// selects. The generator fills it from fields tagged readonly:"".
	ReadOnly []string

	// Serialization (the source's HidesAttributes, $appends and
	// serializeDate), used by MarshalJSON and ToMap. Keys are column
	// names and snake-cased relation names ("profile_photo").
	//
	// Hidden lists keys left out of the output (fields tagged hidden:"");
	// Visible, when not empty, is the only keys shown (visible:"").
	Hidden, Visible []string
	// Appends are computed values added to the output (the source's
	// $appends), from the appends=a|b model option naming methods of the
	// model: appends=full_name calls FullName().
	Appends []Append[T]
	// DateFormat is the Go layout of every time value in the output; ""
	// uses the source's default, ISO-8601 in UTC with microseconds
	// ("2006-01-02T15:04:05.000000Z"). DateFormats overrides it per key
	// (fields tagged format:"2006-01-02"; the source's date:/datetime:
	// cast formats).
	DateFormat  string
	DateFormats map[string]string
	// AppendJSON appends the JSON of column i of m to b, formatting a
	// time with layout ("" for the default), without boxing the basic
	// values (the genapi.AppendJSON* helpers). The generator emits it;
	// without it MarshalJSON encodes the values Value returns.
	AppendJSON func(b []byte, m T, i int, layout string) ([]byte, error)

	// Ptr returns a scan destination for column i, for sql.Rows.Scan:
	// normally a pointer to the field. A column whose Go type cannot hold
	// NULL may return a NULL-tolerant destination that stores the zero
	// value instead (the generator decides; it must not allocate per row
	// for common types).
	Ptr func(m T, i int) any
	// Assign stores v in column i of m when the conversions strata does
	// itself cannot: a pointer field whose element it would need
	// reflection to allocate, such as a nullable custom cast (Discount
	// *Money). It reports whether it handled v. The generator emits it,
	// through genapi.AssignPointer, for models with such fields; it is
	// optional.
	Assign func(m T, i int, v any) (bool, error)
	// Value returns the value of column i, for inserts, updates and
	// dirty checks.
	Value func(m T, i int) any
	// Model returns the model's embedded Model: &m.Model.
	Model func(m T) *Model
	// New returns a new zero model: new(Post).
	New func() T
	// Copy copies src into dst: *dst = *src.
	Copy func(dst, src T)
	// NewN returns the first of n new zero models stored contiguously,
	// one allocation: &make([]Post, n)[0]. Scanning hands out the rows
	// of a result from such blocks.
	NewN func(n int) T

	// The runtime fills these lazily; generated code leaves them unset.
	serialOnce sync.Once
	serial     serialInfo
	indexOnce  sync.Once
	index      map[string]int
	pk         int
	// readonly marks the ReadOnly columns by index; nil when there are
	// none, so the write and dirty paths pay one nil check.
	readonly []bool
	// touching lists the relations with the touch option.
	touching []Relationship[T]
	// size is the size of the model struct, to step through a NewN
	// block; Register sets it.
	size uintptr
	// zoneCols are the time fields converted to the SetLocation zone
	// when a row is loaded; timeCols fills it on first use.
	zoneOnce sync.Once
	zoneCols []timeCol
	// dbDefaults marks, by column index, the columns an insert leaves to
	// their database default when the field is zero (UseDatabaseDefaults);
	// nil when there are none.
	dbDefaults atomic.Pointer[[]bool]
}

// modelState is the per-instance runtime state of a model, embedded through
// Model: whether the row exists in the database and the original column
// values used for dirty tracking. The runtime owns its contents.
type modelState struct {
	// exists reports whether the model was loaded from or saved to the
	// database (the source framework's $exists).
	exists bool
	// wasRecentlyCreated is true after an insert (the source's
	// $wasRecentlyCreated).
	wasRecentlyCreated bool
	// lazyGuard is set on models of a multi-row result while
	// PreventLazyLoading is on: loading one of their relations on its own
	// is a lazy-loading violation.
	lazyGuard bool
	// original is a copy of the model as last loaded or saved (a T with
	// a cleared State); nil when tracking is off or before loading. Read
	// it with OriginalModel or Original.
	original any
	// changes holds the columns written by the last save, by name.
	changes map[string]any
	// loaded has bit i set when Meta.Relations[i] has been loaded into
	// the model (eagerly or with Load), the source's relationLoaded.
	// Models with more than 64 relations track the rest in extra.
	loaded uint64
	// extra holds the rarely used state, so every model (and every
	// dirty-tracking copy) stays small: nil for most models.
	extra *stateExtra
}

// stateExtra is the rarely used part of State.
type stateExtra struct {
	// loadedMore holds the loaded flags of relations past the 64th.
	loadedMore map[int]bool
	// pivot holds the pivot row of a model loaded through a
	// belongsToMany relation (the source's $model->pivot), by column.
	pivot map[string]any
	// throughKey is the intermediate model's key of a model loaded
	// through a HasOneThrough or HasManyThrough relation (the source's
	// laravel_through_key attribute).
	throughKey any
	// aggregates holds the results of WithCount, WithSum... (and other
	// selected columns the model has no field for) by alias
	// ("posts_count"); read them with Aggregate.
	aggregates map[string]any
	// aggKeys is the order of the aggregates (the select order).
	aggKeys []string
	// pivotInfo describes the pivot row: its column order, accessor and
	// timestamp columns.
	pivotInfo *pivotKeys
	// serial holds the instance serialization overrides (MakeHidden,
	// SetVisible, SetAppends...).
	serial *serialOverride
}

// more returns the extra state, allocating it on first use.
func (s *modelState) more() *stateExtra {
	if s.extra == nil {
		s.extra = &stateExtra{}
	}
	return s.extra
}

// pivotRow returns the pivot row, or nil.
func (s *modelState) pivotRow() map[string]any {
	if s.extra == nil {
		return nil
	}
	return s.extra.pivot
}

// Append is a computed value added to a model's serialized output.
type Append[T any] struct {
	// Name is the output key ("full_name").
	Name string
	// Value returns the value for m.
	Value func(m T) any
}

// Model is embedded by models. It carries the runtime State; the key and
// timestamp fields are declared by the model itself (or by embedding
// IDModel, which adds the common ID, CreatedAt and UpdatedAt fields).
type Model struct {
	state modelState
}

// IDModel is Model plus the common columns of the source framework's
// default model: an auto-incrementing id and the two timestamps.
type IDModel struct {
	Model
	ID        int64     `db:"id"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

// UUIDModel is Model plus a string id that receives an ordered UUID on
// insert and the two timestamps: the source framework's HasUuids.
type UUIDModel struct {
	Model
	ID        string    `db:"id"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

// ULIDModel is UUIDModel with a ULID id: the source's HasUlids.
type ULIDModel struct {
	Model
	ID        string    `db:"id"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

// SoftDeletes is embedded by models that soft delete (the source's
// SoftDeletes trait): deleting sets DeletedAt instead of removing the
// row, and queries leave trashed rows out unless asked for them.
type SoftDeletes struct {
	DeletedAt *time.Time `db:"deleted_at"`
}

// st returns the runtime state.
func (m *Model) st() *modelState { return &m.state }

// strataModel lets Strata find the embedded Model of a value it only has
// as an interface.
func (m *Model) strataModel() *Model { return m }

var (
	metasMu sync.RWMutex
	metas   = map[any]any{}
)

// metaKey is a distinct comparable key per model type, without reflect.
func metaKey[T any]() any { return (*T)(nil) }

// Register installs the Meta of model type T. It is for generated code,
// which calls it from init; registering a type twice replaces the earlier
// Meta.
func Register[T any](m *Meta[T]) {
	if name := fmt.Sprintf("%T", *new(T)); name == "" || name[0] != '*' {
		panic("strata: Register[" + name + "]: model type arguments are pointers, as Register[*" + name + "]")
	}
	defaultAllocators(m)
	m.size = reflectx.ElemSize[T]()
	metasMu.Lock()
	defer metasMu.Unlock()
	metas[metaKey[T]()] = m
}

// MetaOf returns the registered Meta of T. It returns an error telling
// the developer to run "golara gen models" when T was never generated.
//
// The Meta is the one the runtime uses, shared by every caller: read it,
// do not change it. Writing to its fields, slices or maps is a data race
// with every query on T.
func MetaOf[T any]() (*Meta[T], error) {
	metasMu.RLock()
	m, ok := metas[metaKey[T]()]
	metasMu.RUnlock()
	if !ok {
		var zero T
		if name := fmt.Sprintf("%T", zero); !strings.HasPrefix(name, "*") {
			return nil, fmt.Errorf("strata: %s is not a model type: model type arguments are pointers, as *%s", name, name)
		}
		return nil, fmt.Errorf("strata: %T is not a registered model; mark it //golara:model and run \"golara gen models\"", zero)
	}
	return m.(*Meta[T]), nil
}
