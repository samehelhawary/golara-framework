package strata

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unsafe"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// buildIndex fills the column-name index and the primary key position.
func (meta *Meta[T]) buildIndex() {
	meta.indexOnce.Do(func() {
		meta.index = make(map[string]int, len(meta.Columns))
		for i, c := range meta.Columns {
			meta.index[c] = i
		}
		meta.pk = -1
		if i, ok := meta.index[meta.PrimaryKey]; ok {
			meta.pk = i
		}
		for _, c := range meta.ReadOnly {
			if i, ok := meta.index[c]; ok {
				if meta.readonly == nil {
					meta.readonly = make([]bool, len(meta.Columns))
				}
				meta.readonly[i] = true
			}
		}
		for _, rel := range meta.Relations {
			if rel.touches() {
				meta.touching = append(meta.touching, rel)
			}
		}
	})
}

// column returns the index of a column; a "table.column" name is matched
// by its last segment.
func (meta *Meta[T]) column(name string) (int, bool) {
	meta.buildIndex()
	if i, ok := meta.index[name]; ok {
		return i, true
	}
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		i, ok := meta.index[name[dot+1:]]
		return i, ok
	}
	return 0, false
}

// isReadOnly reports whether column i is a ReadOnly column: scanned
// when selected, never written or dirty-checked.
func (meta *Meta[T]) isReadOnly(i int) bool {
	ro := meta.readOnlyMask()
	return ro != nil && ro[i]
}

// readOnlyMask returns the ReadOnly flags by column index, or nil when
// the model has none; loops fetch it once.
func (meta *Meta[T]) readOnlyMask() []bool {
	meta.buildIndex()
	return meta.readonly
}

// keyIndex returns the primary key column index, or -1.
func (meta *Meta[T]) keyIndex() int {
	meta.buildIndex()
	return meta.pk
}

// key returns the primary key value of m, or nil.
func (meta *Meta[T]) key(m T) any {
	if i := meta.keyIndex(); i >= 0 {
		return meta.Value(m, i)
	}
	return nil
}

// qualify returns "table.column".
func (meta *Meta[T]) qualify(column string) string {
	if strings.Contains(column, ".") {
		return column
	}
	return meta.Table + "." + column
}

// set assigns a value to column i of m.
func (meta *Meta[T]) set(m T, i int, v any) error {
	if err := meta.assign(m, i, v); err != nil {
		return fmt.Errorf("strata: %s.%s: %w", meta.Name, meta.Columns[i], err)
	}
	return nil
}

// assign stores v in column i of m: through strata's own conversions,
// then, for a value they cannot convert, through the generated Assign,
// then by the kind of the field, for named types over the basic types
// that the generator cannot see into (an enum of another package).
func (meta *Meta[T]) assign(m T, i int, v any) error {
	dest := meta.Ptr(m, i)
	err := assign(dest, v)
	if err == nil || !errors.Is(err, errUnassignable) {
		return err
	}
	if meta.Assign != nil {
		if ok, aerr := meta.Assign(m, i, v); ok {
			return aerr
		}
	}
	if ok, kerr := assignKind(dest, v); ok {
		return kerr
	}
	if meta.Assign == nil {
		return fmt.Errorf("%w (a nullable custom cast needs the Assign that \"golara gen models\" writes: run it again)", err)
	}
	return err
}

// fill assigns attributes by column name; unknown columns are an error.
func (meta *Meta[T]) fill(m T, attrs map[string]any) error {
	for c, v := range attrs {
		i, ok := meta.column(c)
		if !ok {
			return fmt.Errorf("strata: %s has no column %q", meta.Name, c)
		}
		if err := meta.set(m, i, v); err != nil {
			return err
		}
	}
	return nil
}

// Key returns the primary key value of m (the source framework's getKey).
func Key[T any](m T) any {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil
	}
	return meta.key(m)
}

// Exists reports whether m was loaded from or saved to the database.
func Exists[T any](m T) bool {
	meta, err := MetaOf[T]()
	return err == nil && meta.Model(m).st().exists
}

// WasRecentlyCreated reports whether m was inserted by its last save. m
// may be held as an interface: any pointer to a struct that embeds Model
// is read, and anything else, or a nil pointer, is false.
func WasRecentlyCreated[T any](m T) bool {
	h, ok := any(m).(interface{ strataModel() *Model })
	if !ok || (*[2]unsafe.Pointer)(unsafe.Pointer(&h))[1] == nil {
		return false
	}
	return h.strataModel().state.wasRecentlyCreated
}

// conn resolves the connection of the model: its own connection name,
// else the one named in ctx (database.WithConnection), else the default,
// on the manager of ctx (database.WithManager), else the default manager.
func (meta *Meta[T]) conn(ctx context.Context) (*database.Connection, error) {
	m := database.ManagerFrom(ctx)
	if m == nil {
		return nil, database.ErrNoManager
	}
	if meta.Connection != "" {
		return m.Connection(meta.Connection)
	}
	return m.For(ctx)
}

// --- timestamps --------------------------------------------------------------

type noTimestampsKey struct{}

// WithoutTimestamps returns a context in which saves and bulk updates do
// not maintain the timestamp columns (the source framework's
// Model::withoutTimestamps).
func WithoutTimestamps(ctx context.Context) context.Context {
	return context.WithValue(ctx, noTimestampsKey{}, true)
}

// usesTimestamps reports whether saves in ctx maintain the timestamps.
func (meta *Meta[T]) usesTimestamps(ctx context.Context) bool {
	if !meta.Timestamps {
		return false
	}
	off, _ := ctx.Value(noTimestampsKey{}).(bool)
	return !off
}

// FreshTimestamp returns the current time from the clock in ctx, without
// sub-second precision: the source framework stores timestamps in its
// "Y-m-d H:i:s" date format, so models hold whole seconds. The time is in
// the zone set with SetLocation (config app.timezone in an application),
// else in the zone of the clock.
func FreshTimestamp(ctx context.Context) time.Time {
	now := chrono.Now(ctx).Truncate(time.Second)
	if loc := location.Load(); loc != nil {
		now = now.In(loc)
	}
	return now
}

// isUnset reports whether a timestamp value counts as not set: nil, a
// zero time or a nil time pointer.
func isUnset(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case time.Time:
		return x.IsZero()
	case *time.Time:
		return x == nil || x.IsZero()
	}
	return false
}

// isZeroKey reports whether a primary key value is unset.
func isZeroKey(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case int64:
		return x == 0
	case int:
		return x == 0
	case int32:
		return x == 0
	case uint64:
		return x == 0
	case uint:
		return x == 0
	case string:
		return x == ""
	case []byte:
		return len(x) == 0
	}
	return false
}

// --- errors ------------------------------------------------------------------

// ErrModelNotFound matches every *NotFoundError with errors.Is.
var ErrModelNotFound = errors.New("strata: model not found")

// NotFoundError is returned by the OrFail methods when no model matches,
// the source framework's ModelNotFoundException. It maps to HTTP 404.
// Read the model and keys with errors.As:
//
//	var nf *strata.NotFoundError
//	if errors.As(err, &nf) { log.Info(ctx, "missing", "model", nf.Model) }
type NotFoundError struct {
	// Model is the model name.
	Model string
	// IDs are the keys that were looked up, if any.
	IDs []any
}

// Error returns the source framework's message: "No query results for
// model [User] 1, 2", or "No query results for model [User]." without ids.
func (e *NotFoundError) Error() string {
	msg := "No query results for model [" + e.Model + "]"
	if len(e.IDs) == 0 {
		return msg + "."
	}
	parts := make([]string, len(e.IDs))
	for i, id := range e.IDs {
		parts[i] = fmt.Sprint(id)
	}
	return msg + " " + strings.Join(parts, ", ")
}

// Is makes errors.Is(err, ErrModelNotFound) and query.ErrRecordNotFound
// match.
func (e *NotFoundError) Is(target error) bool {
	return target == ErrModelNotFound || target == query.ErrRecordNotFound
}

// StatusCode maps the error to HTTP 404, as the source framework renders
// ModelNotFoundException.
func (e *NotFoundError) StatusCode() int { return 404 }

// ShouldntReport keeps the error out of the logs (errors.ShouldntReport):
// the source framework turns ModelNotFoundException into a 404
// HttpException, which it never reports.
func (e *NotFoundError) ShouldntReport() {}

func (meta *Meta[T]) notFound(ids ...any) error {
	return &NotFoundError{Model: meta.Name, IDs: ids}
}
