package dbrule

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/validation"
	"github.com/samehelhawary/golara-framework/validation/internal/vkit"
)

// kit is package validation's helpers for rule packages.
var kit = vkit.Load[*validation.Value, validation.PresenceQuery]()

// databaseRule holds the table, column and conditions shared by Exists
// and Unique, the source framework's DatabaseRule trait. Its methods
// return R so calls chain on the concrete rule.
type databaseRule[R any] struct {
	self   R
	table  string
	column string
	// wheres are the conditions that appear in the rule string.
	wheres []validation.Condition
	// using are the in/not-in conditions and callbacks, which do not.
	using []validation.Condition
}

func (d *databaseRule[R]) init(self R, table string, column []string) {
	d.self = self
	d.table = table
	d.column = "NULL"
	if len(column) > 0 && column[0] != "" {
		d.column = column[0]
	}
}

// Where adds "column = value". A nil value is WhereNull and a slice is
// WhereIn. Values compare literally: "NULL" or "!x" are not operators here.
func (d *databaseRule[R]) Where(column string, value any) R {
	if vals, ok := sliceValues(value); ok {
		return d.WhereIn(column, vals...)
	}
	if value == nil {
		return d.WhereNull(column)
	}
	d.wheres = append(d.wheres, validation.Condition{Column: column, Operator: validation.OpEqual, Value: formatValue(value)})
	return d.self
}

// WhereNot adds "column != value". A slice is WhereNotIn.
func (d *databaseRule[R]) WhereNot(column string, value any) R {
	if vals, ok := sliceValues(value); ok {
		return d.WhereNotIn(column, vals...)
	}
	d.wheres = append(d.wheres, validation.Condition{Column: column, Operator: validation.OpNotEqual, Value: formatValue(value)})
	return d.self
}

// WhereNull adds "column is null".
func (d *databaseRule[R]) WhereNull(column string) R {
	d.wheres = append(d.wheres, validation.Condition{Column: column, Operator: validation.OpNull})
	return d.self
}

// WhereNotNull adds "column is not null".
func (d *databaseRule[R]) WhereNotNull(column string) R {
	d.wheres = append(d.wheres, validation.Condition{Column: column, Operator: validation.OpNotNull})
	return d.self
}

// WhereIn adds "column in (values)".
func (d *databaseRule[R]) WhereIn(column string, values ...any) R {
	d.using = append(d.using, validation.Condition{Column: column, Operator: validation.OpIn, Values: values})
	return d.self
}

// WhereNotIn adds "column not in (values)".
func (d *databaseRule[R]) WhereNotIn(column string, values ...any) R {
	d.using = append(d.using, validation.Condition{Column: column, Operator: validation.OpNotIn, Values: values})
	return d.self
}

// WithoutTrashed ignores soft-deleted records (deleted_at, or the given
// column, is null).
func (d *databaseRule[R]) WithoutTrashed(deletedAtColumn ...string) R {
	return d.WhereNull(firstOr(deletedAtColumn, "deleted_at"))
}

// OnlyTrashed considers only soft-deleted records.
func (d *databaseRule[R]) OnlyTrashed(deletedAtColumn ...string) R {
	return d.WhereNotNull(firstOr(deletedAtColumn, "deleted_at"))
}

// Using adds a callback that constrains the query, applied in a nested
// where.
func (d *databaseRule[R]) Using(fn func(q *query.Builder)) R {
	d.using = append(d.using, validation.Condition{Query: fn})
	return d.self
}

// When calls fn with the rule when cond is true (Conditionable).
func (d *databaseRule[R]) When(cond bool, fn func(r R)) R {
	if cond {
		fn(d.self)
	}
	return d.self
}

// Unless calls fn with the rule when cond is false (Conditionable).
func (d *databaseRule[R]) Unless(cond bool, fn func(r R)) R {
	if !cond {
		fn(d.self)
	}
	return d.self
}

// QueryConditions returns the conditions in the order they apply: the
// where conditions, then the in conditions and callbacks.
func (d *databaseRule[R]) QueryConditions() []validation.Condition {
	out := make([]validation.Condition, 0, len(d.wheres)+len(d.using))
	out = append(out, d.wheres...)
	return append(out, d.using...)
}

// formatWheres renders the where conditions for the rule string:
// column,"value" with quotes doubled.
func (d *databaseRule[R]) formatWheres() string {
	parts := make([]string, len(d.wheres))
	for i, w := range d.wheres {
		v := w.Value
		switch w.Operator {
		case validation.OpNotEqual:
			v = "!" + v
		case validation.OpNull, validation.OpNotNull:
			v = w.Operator
		}
		parts[i] = w.Column + `,"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	}
	return strings.Join(parts, ",")
}

// ExistsRule checks that the value exists in a table, the source
// framework's Rules\Exists.
type ExistsRule struct {
	databaseRule[*ExistsRule]
}

// Exists returns a rule checking that the value exists in table (which may
// be "connection.table"), comparing column, or the attribute's name when
// column is omitted.
func Exists(table string, column ...string) *ExistsRule {
	r := &ExistsRule{}
	r.init(r, table, column)
	return r
}

// String returns the rule string, as the source framework's __toString.
func (r *ExistsRule) String() string {
	return strings.TrimRight(fmt.Sprintf("exists:%s,%s,%s", r.table, r.column, r.formatWheres()), ",")
}

// RuleName names the rule's failures "exists".
func (*ExistsRule) RuleName() string { return "exists" }

// Validate runs the exists check.
func (r *ExistsRule) Validate(v *validation.Value) error {
	conn, table := kit.ParseTable(r.table)
	q := validation.PresenceQuery{Connection: conn, Table: table, Column: kit.QueryColumn(r.column, v), Extra: r.QueryConditions()}
	if kit.CountExisting(v, q) {
		return nil
	}
	return validation.Failures{{Rule: "exists", Args: ruleArgs(r.String())}}
}

// UniqueRule checks that the value is not in a table yet, the source
// framework's Rules\Unique.
type UniqueRule struct {
	databaseRule[*UniqueRule]
	ignore   any
	idColumn string
}

// Unique returns a rule checking that no record of table (which may be
// "connection.table") has the value in column, or in the attribute's name
// when column is omitted.
func Unique(table string, column ...string) *UniqueRule {
	r := &UniqueRule{idColumn: "id"}
	r.init(r, table, column)
	return r
}

// Ignore excludes the record whose idColumn (default "id") equals id, for
// updates. Falsy ids (nil, 0, "", "0", false) ignore nothing, as in the
// source framework.
func (r *UniqueRule) Ignore(id any, idColumn ...string) *UniqueRule {
	r.ignore = id
	r.idColumn = firstOr(idColumn, "id")
	return r
}

// String returns the rule string, as the source framework's __toString.
func (r *UniqueRule) String() string {
	ignore := "NULL"
	if truthy(r.ignore) {
		ignore = `"` + addSlashes(formatValue(r.ignore)) + `"`
	}
	return strings.TrimRight(fmt.Sprintf("unique:%s,%s,%s,%s,%s", r.table, r.column, ignore, r.idColumn, r.formatWheres()), ",")
}

// RuleName names the rule's failures "unique".
func (*UniqueRule) RuleName() string { return "unique" }

// Validate runs the unique check.
func (r *UniqueRule) Validate(v *validation.Value) error {
	conn, table := kit.ParseTable(r.table)
	q := validation.PresenceQuery{
		Connection: conn, Table: table, Column: kit.QueryColumn(r.column, v),
		IDColumn: r.idColumn, Extra: r.QueryConditions(),
	}
	if truthy(r.ignore) {
		q.ExcludeID = kit.UniqueID(v, addSlashes(formatValue(r.ignore)))
	}
	if kit.CountUnique(v, q) {
		return nil
	}
	return validation.Failures{{Rule: "unique", Args: ruleArgs(r.String())}}
}

// ruleArgs parses the arguments of a rule string as the source
// framework's str_getcsv does: double-quoted fields may contain commas,
// "" is a quote, and a backslash keeps the next character from closing
// the field (the backslash itself is kept, for stripslashes).
func ruleArgs(rule string) []string {
	_, args, _ := strings.Cut(rule, ":")
	var out []string
	var b strings.Builder
	quoted, start := false, true
	for i := 0; i < len(args); i++ {
		c := args[i]
		switch {
		case quoted && c == '\\' && i+1 < len(args):
			b.WriteByte(c)
			b.WriteByte(args[i+1])
			i++
		case quoted && c == '"':
			if i+1 < len(args) && args[i+1] == '"' {
				b.WriteByte('"')
				i++
				continue
			}
			quoted = false
		case !quoted && c == '"' && start:
			quoted = true
		case !quoted && c == ',':
			out = append(out, b.String())
			b.Reset()
			start = true
			continue
		default:
			b.WriteByte(c)
		}
		start = false
	}
	return append(out, b.String())
}

func firstOr(s []string, def string) string {
	if len(s) > 0 && s[0] != "" {
		return s[0]
	}
	return def
}

// sliceValues returns the elements of common slice types.
func sliceValues(v any) ([]any, bool) {
	switch t := v.(type) {
	case []any:
		return t, true
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out, true
	case []int:
		out := make([]any, len(t))
		for i, n := range t {
			out[i] = n
		}
		return out, true
	case []int64:
		out := make([]any, len(t))
		for i, n := range t {
			out[i] = n
		}
		return out, true
	}
	return nil, false
}

// formatValue is PHP's string cast of a where value, with false as "0"
// (the source framework turns false into 0 before the cast).
func formatValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case fmt.Stringer:
		return t.String()
	case bool:
		if t {
			return "1"
		}
		return "0"
	case float64:
		return phpFloat(t)
	case float32:
		return phpFloat(float64(t))
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// phpFloat formats f as PHP's string cast does.
func phpFloat(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "INF"
	case math.IsInf(f, -1):
		return "-INF"
	case math.IsNaN(f):
		return "NAN"
	}
	if a := math.Abs(f); a != 0 && (a >= 1e15 || a < 1e-4) {
		s := strconv.FormatFloat(f, 'E', -1, 64)
		mant, exp, _ := strings.Cut(s, "E")
		if !strings.Contains(mant, ".") {
			mant += ".0"
		}
		if exp[0] == '+' || exp[0] == '-' {
			sign := exp[:1]
			exp = strings.TrimLeft(exp[1:], "0")
			if exp == "" {
				exp = "0"
			}
			return mant + "E" + sign + exp
		}
		return mant + "E" + exp
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// truthy is PHP's boolean cast of an id.
func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != "" && t != "0"
	case int:
		return t != 0
	case int64:
		return t != 0
	case int32:
		return t != 0
	case uint:
		return t != 0
	case uint64:
		return t != 0
	case float64:
		return t != 0
	}
	return true
}

// addSlashes is PHP's addslashes.
func addSlashes(s string) string {
	if !strings.ContainsAny(s, "'\"\\\x00") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\'', '"', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case 0:
			b.WriteString(`\0`)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
