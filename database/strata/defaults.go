package strata

import (
	"context"
	"database/sql/driver"
	"fmt"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/internal/reflectx"
)

// UseDatabaseDefaults names columns of model type T that are left to
// their database default on insert: when Save, Create or SaveOrIgnore
// inserts a model whose field for one of these columns holds its zero
// value ("", 0, false, a zero time, a nil pointer, a cast that stores
// NULL), the column is left out of the INSERT, so the default of the migration applies, and the
// value the database stored is read back into the model before the
// created event.
//
//	// users.role is $table->string("role")->default("member")
//	if err := strata.UseDatabaseDefaults[*User]("role"); err != nil { ... }
//	u := &User{Name: "Ada"}
//	err := strata.Create(ctx, u) // u.Role is "member"
//
// Without it an insert writes every column, so the zero value of a field
// replaces the column default: a Go field is always "set", unlike an
// attribute of the source framework, which inserts only the attributes
// that were assigned. The price of the option is that the zero value
// itself cannot be inserted into such a column through a model (it can
// be written by an update, or with Query.Insert), and one extra select by
// key after an insert that left a column out. A model without a primary
// key is not read back.
//
// Call it at boot, before the first insert of T; the columns add to
// those of earlier calls. An unknown column is an error. The bulk
// helpers (FillAndInsert and the others) still write every column, since
// the rows of one statement share their column list.
func UseDatabaseDefaults[T any](columns ...string) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	mask := make([]bool, len(meta.Columns))
	if cur := meta.dbDefaults.Load(); cur != nil {
		copy(mask, *cur)
	}
	for _, c := range columns {
		i, ok := meta.index0(c)
		if !ok {
			return fmt.Errorf("strata: %s has no column %q", meta.Name, c)
		}
		mask[i] = true
	}
	meta.dbDefaults.Store(&mask)
	return nil
}

// index0 returns the index of an unqualified column.
func (meta *Meta[T]) index0(name string) (int, bool) {
	meta.buildIndex()
	i, ok := meta.index[name]
	return i, ok
}

// withoutDefaults drops from an insert row the UseDatabaseDefaults
// columns whose value is the zero value, and returns their indexes.
func (meta *Meta[T]) withoutDefaults(row query.Row) (query.Row, []int) {
	p := meta.dbDefaults.Load()
	if p == nil {
		return row, nil
	}
	mask := *p
	var omitted []int
	out := row[:0]
	for _, pair := range row {
		if i, ok := meta.index0(pair.Column); ok && mask[i] && isZeroValue(pair.Value) {
			omitted = append(omitted, i)
			continue
		}
		out = append(out, pair)
	}
	return out, omitted
}

// isZeroValue reports whether a column value is the zero value of its
// type.
func isZeroValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case bool:
		return !x
	case int64:
		return x == 0
	case int:
		return x == 0
	case float64:
		return x == 0
	case time.Time:
		return x.IsZero()
	case driver.Valuer:
		// A cast or a sql.Null value that stores NULL is zero. A nil
		// pointer is left to IsEmpty: its Value method may not take one.
		if !reflectx.IsNil(v) {
			if dv, err := x.Value(); err == nil && dv == nil {
				return true
			}
		}
	}
	return reflectx.IsEmpty(v)
}

// readDefaults reads the columns an insert left to their database
// default back into m, from the write connection.
func (meta *Meta[T]) readDefaults(ctx context.Context, conn *database.Connection, m T, omitted []int) error {
	pk := meta.keyIndex()
	if len(omitted) == 0 || pk < 0 {
		return nil
	}
	columns := make([]any, len(omitted))
	for j, i := range omitted {
		columns[j] = meta.Columns[i]
	}
	rec, ok, err := query.Table(conn, meta.Table).UseWriteConnection().
		Where(meta.PrimaryKey, "=", meta.Value(m, pk)).First(ctx, columns...)
	if err != nil || !ok {
		return err
	}
	for _, i := range omitted {
		if v, ok := rec.Get(meta.Columns[i]); ok {
			if err := meta.set(m, i, v); err != nil {
				return err
			}
		}
	}
	return nil
}
