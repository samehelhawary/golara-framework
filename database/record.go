package database

import (
	"database/sql"
	"slices"
)

// Record is one row of a result set. Text values come back as strings
// (drivers that return []byte for text are normalised); other values keep
// the driver's type (int64, float64, bool, time.Time, nil...).
type Record struct {
	columns []string
	values  []any
}

// NewRecord returns a record with the given columns and values.
func NewRecord(columns []string, values []any) Record {
	return Record{columns: columns, values: values}
}

// Columns returns the column names, in select order. Do not modify the
// slice: records of one result share it.
func (r Record) Columns() []string { return r.columns }

// Values returns the values, in select order.
func (r Record) Values() []any { return r.values }

// Len returns the number of columns.
func (r Record) Len() int { return len(r.columns) }

// Get returns the value of column and whether the record has it.
func (r Record) Get(column string) (any, bool) {
	if i := slices.Index(r.columns, column); i >= 0 {
		return r.values[i], true
	}
	return nil, false
}

// Value returns the value of column, or nil.
func (r Record) Value(column string) any {
	v, _ := r.Get(column)
	return v
}

// Map returns the record as a map from column to value.
func (r Record) Map() map[string]any {
	m := make(map[string]any, len(r.columns))
	for i, c := range r.columns {
		m[c] = r.values[i]
	}
	return m
}

// scanRecord reads the current row.
func scanRecord(rows *sql.Rows, cols []string) (Record, error) {
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return Record{}, err
	}
	for i, v := range vals {
		if b, ok := v.([]byte); ok {
			vals[i] = string(b)
		}
	}
	return Record{columns: cols, values: vals}, nil
}
