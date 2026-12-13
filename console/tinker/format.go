package tinker

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/katana/expr"
)

// row is a database row: a map that keeps its columns in select order,
// for tables and JSON. Expressions read its columns as fields.
type row struct {
	cols []string
	vals map[string]any
}

func newRow(r database.Record) row { return row{cols: r.Columns(), vals: r.Map()} }

// KatanaField returns the column name.
func (r row) KatanaField(name string) (any, bool) {
	v, ok := r.vals[name]
	return v, ok
}

// MarshalJSON encodes the row as an object with its columns in order.
func (r row) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, c := range r.cols {
		if i > 0 {
			b.WriteByte(',')
		}
		if err := writeJSON(&b, c, ""); err != nil {
			return nil, err
		}
		b.WriteByte(':')
		if err := writeJSON(&b, r.vals[c], ""); err != nil {
			return nil, err
		}
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func writeJSON(b *bytes.Buffer, v any, indent string) error {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		return err
	}
	b.Truncate(b.Len() - 1) // Encode's new line
	return nil
}

// print writes a result: scalars as text, a list of flat rows as a table
// and other lists and maps as indented JSON.
func (s *session) print(v any) {
	if headers, cells, ok := table(v); ok {
		for _, l := range console.TableLines(headers, cells, false) {
			s.out.Writeln(console.Escape(l))
		}
		return
	}
	s.out.Writeln(console.Escape(display(v, "  ")))
}

// display formats v on one line (indent "") or indented.
func display(v any, indent string) string {
	if isScalar(v) {
		if v == nil {
			return "null"
		}
		return expr.ToString(v)
	}
	var b bytes.Buffer
	if err := writeJSON(&b, v, indent); err != nil {
		return expr.ToString(v)
	}
	return b.String()
}

// summary formats v on one line, shortened, for :vars.
func summary(v any) string {
	s := display(v, "")
	if _, ok := v.(string); ok {
		s = string(mustJSON(s))
	}
	if r := []rune(s); len(r) > 80 {
		s = string(r[:79]) + "…"
	}
	return s
}

func mustJSON(v any) []byte {
	var b bytes.Buffer
	if err := writeJSON(&b, v, ""); err != nil {
		return nil
	}
	return b.Bytes()
}

func isScalar(v any) bool {
	switch v.(type) {
	case nil, string, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64,
		float32, float64, json.Number, katana.HTML, time.Time, []byte, connRef:
		return true
	}
	return false
}

// table returns the headers and cells of v when it is a non-empty list
// of rows or maps whose values are all scalars.
func table(v any) ([]string, [][]string, bool) {
	var items []any
	switch x := v.(type) {
	case []any:
		items = x
	case []map[string]any:
		for _, m := range x {
			items = append(items, m)
		}
	default:
		return nil, nil, false
	}
	if len(items) == 0 {
		return nil, nil, false
	}
	var headers []string
	seen := map[string]bool{}
	add := func(cols []string) {
		for _, c := range cols {
			if !seen[c] {
				seen[c] = true
				headers = append(headers, c)
			}
		}
	}
	records := make([]map[string]any, len(items))
	for i, it := range items {
		switch r := it.(type) {
		case row:
			add(r.cols)
			records[i] = r.vals
		case map[string]any:
			add(sortedKeys(r))
			records[i] = r
		default:
			return nil, nil, false
		}
		for _, val := range records[i] {
			if !isScalar(val) {
				return nil, nil, false
			}
		}
	}
	cells := make([][]string, len(records))
	for i, m := range records {
		cells[i] = make([]string, len(headers))
		for j, h := range headers {
			val, ok := m[h]
			switch {
			case !ok:
				cells[i][j] = ""
			case val == nil:
				cells[i][j] = "null"
			default:
				cells[i][j] = strings.ReplaceAll(expr.ToString(val), "\n", " ")
			}
		}
	}
	return headers, cells, true
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
