package query

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/str"
)

// WhereType names the kind of a where clause; grammars dispatch on it.
type WhereType string

// The where clause kinds of the source framework.
const (
	WhereTypeBasic           WhereType = "Basic"
	WhereTypeExpression      WhereType = "Expression"
	WhereTypeRaw             WhereType = "raw"
	WhereTypeColumn          WhereType = "Column"
	WhereTypeJSONBoolean     WhereType = "JsonBoolean"
	WhereTypeBitwise         WhereType = "Bitwise"
	WhereTypeNullSafeEquals  WhereType = "NullSafeEquals"
	WhereTypeBinary          WhereType = "Binary"
	WhereTypeLike            WhereType = "Like"
	WhereTypeIn              WhereType = "In"
	WhereTypeNotIn           WhereType = "NotIn"
	WhereTypeInRaw           WhereType = "InRaw"
	WhereTypeNotInRaw        WhereType = "NotInRaw"
	WhereTypeNull            WhereType = "Null"
	WhereTypeNotNull         WhereType = "NotNull"
	WhereTypeBetween         WhereType = "between"
	WhereTypeBetweenColumns  WhereType = "betweenColumns"
	WhereTypeValueBetween    WhereType = "valueBetween"
	WhereTypeDate            WhereType = "Date"
	WhereTypeTime            WhereType = "Time"
	WhereTypeDay             WhereType = "Day"
	WhereTypeMonth           WhereType = "Month"
	WhereTypeYear            WhereType = "Year"
	WhereTypeNested          WhereType = "Nested"
	WhereTypeSub             WhereType = "Sub"
	WhereTypeExists          WhereType = "Exists"
	WhereTypeNotExists       WhereType = "NotExists"
	WhereTypeRowValues       WhereType = "RowValues"
	WhereTypeJSONContains    WhereType = "JsonContains"
	WhereTypeJSONOverlaps    WhereType = "JsonOverlaps"
	WhereTypeJSONContainsKey WhereType = "JsonContainsKey"
	WhereTypeJSONLength      WhereType = "JsonLength"
	WhereTypeFullText        WhereType = "Fulltext"
)

// Where is one where clause. Which fields are used depends on Type.
type Where struct {
	Type          WhereType
	Boolean       string // and, or, and not, or not
	Column        any
	Operator      string
	Value         any
	Values        []any
	Columns       []any
	Query         *Builder
	First         any
	Second        any
	Not           bool
	CaseSensitive bool
	SQL           any // raw SQL: string or expression
	Options       FullTextOptions
}

// FullTextOptions are the options of a full text where clause.
type FullTextOptions struct {
	Language string // Postgres text search configuration (default english)
	Mode     string // Postgres: plain (default), phrase, websearch, raw; MySQL: natural (default), boolean
	Expanded bool   // MySQL: with query expansion
	Vector   bool   // Postgres: the columns are already tsvectors
}

// ErrIllegalOperatorAndValue is recorded when a comparison operator other
// than =, <=>, <> or != is used with a nil value.
var ErrIllegalOperatorAndValue = errors.New("query: illegal operator and value combination")

// operatorArgs splits the variadic (value) or (operator, value) arguments
// of Where and friends, following the source framework: one argument is
// the value compared with "=".
func (b *Builder) operatorArgs(args []any) (operator, value any, ok bool) {
	switch len(args) {
	case 0:
		return nil, nil, true
	case 1:
		return "=", args[0], true
	case 2:
		operator, value = args[0], args[1]
		if b.invalidOperatorAndValue(operator, value) {
			b.fail(ErrIllegalOperatorAndValue)
			return nil, nil, false
		}
		return operator, value, true
	}
	b.failf("too many arguments: want (value) or (operator, value), got %d values", len(args))
	return nil, nil, false
}

func (b *Builder) invalidOperatorAndValue(operator, value any) bool {
	op, ok := operator.(string)
	if value != nil || !ok {
		return false
	}
	return containsString(builderOperators, op) && op != "=" && op != "<=>" && op != "<>" && op != "!="
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// invalidOperator reports whether operator is not a known operator of the
// builder or its grammar.
func (b *Builder) invalidOperator(operator any) bool {
	op, ok := operator.(string)
	if !ok {
		return true
	}
	op = strings.ToLower(op)
	return !containsString(builderOperators, op) && !containsString(b.grammar.Operators(), op)
}

func (b *Builder) isBitwiseOperator(operator string) bool {
	op := strings.ToLower(operator)
	return containsString(builderBitwiseOperators, op) || containsString(b.grammar.BitwiseOperators(), op)
}

// Where adds a basic where clause. Forms:
//
//	Where("votes", 100)                      // = 100
//	Where("votes", ">", 100)
//	Where("name")                            // is null
//	Where(func(q *query.Builder) {...})      // nested (...)
//	Where(func(j *query.JoinClause) {...})   // nested, inside a join
//	Where(map[string]any{"a": 1, "b": 2})    // nested, keys sorted
//	Where([][]any{{"a", 1}, {"b", ">", 2}})  // nested, in order
//	Where(sub, ">", 1)                       // (subquery) > 1
//	Where("id", "in", sub)                   // "id" in (subquery)
//	Where(cond)                              // a ConditionExpression
func (b *Builder) Where(column any, args ...any) *Builder {
	op, value, ok := b.operatorArgs(args)
	if !ok {
		return b
	}
	return b.where(column, op, value, "and")
}

// OrWhere adds an "or" where clause; see Where.
func (b *Builder) OrWhere(column any, args ...any) *Builder {
	op, value, ok := b.operatorArgs(args)
	if !ok {
		return b
	}
	return b.where(column, op, value, "or")
}

// WhereNot adds an "and not" where clause; see Where.
func (b *Builder) WhereNot(column any, args ...any) *Builder {
	return b.whereNot(column, args, "and")
}

// OrWhereNot adds an "or not" where clause; see Where.
func (b *Builder) OrWhereNot(column any, args ...any) *Builder {
	return b.whereNot(column, args, "or")
}

func (b *Builder) whereNot(column any, args []any, boolean string) *Builder {
	op, value, ok := b.operatorArgs(args)
	if !ok {
		return b
	}
	if isConditionList(column) {
		return b.WhereNested(func(q *Builder) {
			q.where(column, op, value, boolean)
		}, boolean+" not")
	}
	return b.where(column, op, value, boolean+" not")
}

// WhereWith adds a where clause with an explicit boolean ("and", "or",
// "and not", "or not"); operator nil means "=".
func (b *Builder) WhereWith(column, operator, value any, boolean string) *Builder {
	return b.where(column, operator, value, boolean)
}

func isConditionList(v any) bool {
	switch v.(type) {
	case map[string]any, [][]any:
		return true
	}
	return false
}

func (b *Builder) where(column, operator, value any, boolean string) *Builder {
	if c, ok := column.(ConditionExpression); ok && c.IsCondition() {
		b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeExpression, Column: c, Boolean: boolean})
		return b
	}
	if isConditionList(column) {
		return b.addArrayOfWheres(column, boolean, false)
	}
	if fn, ok := column.(func(*Builder)); ok && operator == nil {
		return b.WhereNested(fn, boolean)
	}
	if fn, ok := column.(func(*JoinClause)); ok && operator == nil {
		// Nested conditions inside a join, where the closure also needs On.
		q := b.forNestedWhere()
		fn(&JoinClause{q})
		return b.AddNestedWhereQuery(q, boolean)
	}
	if isQueryable(column) && operator != nil {
		sub, bindings, err := b.createSub(column)
		if err != nil {
			return b.fail(err)
		}
		b.addBindings(BindingWhere, bindings)
		return b.where(Raw("("+sub+")"), operator, value, boolean)
	}
	if operator == nil {
		operator = "="
	} else if b.invalidOperator(operator) {
		value, operator = operator, "="
	}
	op := operator.(string)
	if isQueryable(value) {
		return b.whereSub(column, op, value, boolean)
	}
	if value == nil {
		return b.whereNull([]any{column}, boolean, op != "=" && op != "<=>")
	}
	typ := WhereTypeBasic
	columnString, _ := column.(string)
	if columnString == "" {
		columnString, _ = expressionValue(b.grammar, column)
	}
	if strings.Contains(columnString, "->") {
		if v, ok := value.(bool); ok {
			value = Raw(strconv.FormatBool(v))
			if _, ok := column.(string); ok {
				typ = WhereTypeJSONBoolean
			}
		}
	}
	if b.isBitwiseOperator(op) {
		typ = WhereTypeBitwise
	}
	if op == "<=>" {
		typ = WhereTypeNullSafeEquals
	}
	b.q.Wheres = append(b.q.Wheres, Where{Type: typ, Column: column, Operator: op, Value: value, Boolean: boolean})
	if !isExpression(value) {
		b.addBinding(BindingWhere, flattenValue(value))
	}
	return b
}

// addArrayOfWheres adds a list of conditions as one nested group.
func (b *Builder) addArrayOfWheres(list any, boolean string, columns bool) *Builder {
	return b.WhereNested(func(q *Builder) {
		add := func(col any, args []any) {
			if columns {
				q.whereColumn(col, args, boolean)
				return
			}
			op, value, ok := q.operatorArgs(args)
			if !ok {
				return
			}
			if len(args) == 0 {
				op = nil
			}
			q.where(col, op, value, boolean)
		}
		switch x := list.(type) {
		case map[string]any:
			for _, k := range sortedKeys(x) {
				add(k, []any{"=", x[k]})
			}
		case [][]any:
			for _, cond := range x {
				if len(cond) == 0 {
					continue
				}
				add(cond[0], cond[1:])
			}
		}
	}, boolean)
}

// WhereColumn compares two columns: WhereColumn("a", "b"),
// WhereColumn("a", ">", "b"), or a [][]any list of such comparisons.
func (b *Builder) WhereColumn(first any, args ...any) *Builder {
	return b.whereColumn(first, args, "and")
}

// OrWhereColumn adds an "or" column comparison.
func (b *Builder) OrWhereColumn(first any, args ...any) *Builder {
	return b.whereColumn(first, args, "or")
}

func (b *Builder) whereColumn(first any, args []any, boolean string) *Builder {
	if isConditionList(first) {
		if m, ok := first.(map[string]any); ok {
			list := make([][]any, 0, len(m))
			for _, k := range sortedKeys(m) {
				list = append(list, []any{k, "=", m[k]})
			}
			first = list
		}
		return b.addArrayOfWheres(first, boolean, true)
	}
	var operator, second any
	switch len(args) {
	case 0:
	case 1:
		operator = args[0]
	case 2:
		operator, second = args[0], args[1]
	default:
		return b.failf("too many arguments to WhereColumn: %d", len(args))
	}
	if operator == nil {
		operator = "="
	} else if b.invalidOperator(operator) {
		second, operator = operator, "="
	}
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeColumn, First: first, Operator: operator.(string), Second: second, Boolean: boolean})
	return b
}

// WhereRaw adds a raw where clause with its bindings.
func (b *Builder) WhereRaw(sql any, bindings ...any) *Builder {
	return b.whereRaw(sql, bindings, "and")
}

// OrWhereRaw adds a raw "or" where clause.
func (b *Builder) OrWhereRaw(sql any, bindings ...any) *Builder {
	return b.whereRaw(sql, bindings, "or")
}

func (b *Builder) whereRaw(sql any, bindings []any, boolean string) *Builder {
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeRaw, SQL: sql, Boolean: boolean})
	b.addBindings(BindingWhere, flattenBindings(bindings))
	return b
}

// flattenBindings expands slice arguments of raw bindings.
func flattenBindings(bindings []any) []any {
	for _, v := range bindings {
		if _, ok := toAnySlice(v); ok {
			out := make([]any, 0, len(bindings))
			for _, v := range bindings {
				if vs, ok := toAnySlice(v); ok {
					out = append(out, flattenBindings(vs)...)
				} else {
					out = append(out, v)
				}
			}
			return out
		}
	}
	return bindings
}

// WhereVectorSimilarTo keeps rows whose vector column is within
// 1-minSimilarity of vector and orders by distance (when order is true).
func (b *Builder) WhereVectorSimilarTo(column string, vector any, minSimilarity float64, order bool) *Builder {
	b.WhereVectorDistanceLessThan(column, vector, 1-minSimilarity)
	if order {
		b.OrderByVectorDistance(column, vector)
	}
	return b
}

// WhereVectorDistanceLessThan keeps rows whose vector distance to vector
// is at most maxDistance.
func (b *Builder) WhereVectorDistanceLessThan(column string, vector any, maxDistance float64) *Builder {
	return b.whereVectorDistanceLessThan(column, vector, maxDistance, "and")
}

// OrWhereVectorDistanceLessThan is the "or" form of
// WhereVectorDistanceLessThan.
func (b *Builder) OrWhereVectorDistanceLessThan(column string, vector any, maxDistance float64) *Builder {
	return b.whereVectorDistanceLessThan(column, vector, maxDistance, "or")
}

func (b *Builder) whereVectorDistanceLessThan(column string, vector any, maxDistance float64, boolean string) *Builder {
	if err := b.ensureVectors(); err != nil {
		return b.fail(err)
	}
	enc, err := encodeVector(vector)
	if err != nil {
		return b.fail(err)
	}
	expr := b.grammar.CompileVectorDistanceExpression(b.compiler(), column)
	return b.whereRaw(expr+" <= ?", []any{enc, maxDistance}, boolean)
}

// ErrVectorsUnsupported is recorded when the grammar has no vector
// distance support.
var ErrVectorsUnsupported = errors.New("query: vector distance queries are only supported by Postgres and MariaDB")

func (b *Builder) ensureVectors() error {
	if !b.grammar.SupportsVectorDistance() {
		return ErrVectorsUnsupported
	}
	return nil
}

func encodeVector(v any) (string, error) {
	if s, ok := v.(string); ok {
		return "", fmt.Errorf("query: string vectors (embeddings of %q) are not supported; pass a []float32 or []float64", s)
	}
	return jsonEncode(v)
}

// WhereBinary adds a binary (case and accent sensitive) comparison
// (MySQL).
func (b *Builder) WhereBinary(column string, value any) *Builder {
	return b.whereBinary(column, value, "and", false)
}

// OrWhereBinary is the "or" form of WhereBinary.
func (b *Builder) OrWhereBinary(column string, value any) *Builder {
	return b.whereBinary(column, value, "or", false)
}

// WhereNotBinary negates WhereBinary.
func (b *Builder) WhereNotBinary(column string, value any) *Builder {
	return b.whereBinary(column, value, "and", true)
}

// OrWhereNotBinary is the "or" form of WhereNotBinary.
func (b *Builder) OrWhereNotBinary(column string, value any) *Builder {
	return b.whereBinary(column, value, "or", true)
}

func (b *Builder) whereBinary(column string, value any, boolean string, not bool) *Builder {
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeBinary, Column: column, Value: value, Boolean: boolean, Not: not})
	b.addBinding(BindingWhere, value)
	return b
}

// WhereLike adds a like comparison, case-insensitive unless caseSensitive
// is true.
func (b *Builder) WhereLike(column, value any, caseSensitive ...bool) *Builder {
	return b.whereLike(column, value, firstBool(caseSensitive), "and", false)
}

// OrWhereLike is the "or" form of WhereLike.
func (b *Builder) OrWhereLike(column, value any, caseSensitive ...bool) *Builder {
	return b.whereLike(column, value, firstBool(caseSensitive), "or", false)
}

// WhereNotLike adds a not-like comparison.
func (b *Builder) WhereNotLike(column, value any, caseSensitive ...bool) *Builder {
	return b.whereLike(column, value, firstBool(caseSensitive), "and", true)
}

// OrWhereNotLike is the "or" form of WhereNotLike.
func (b *Builder) OrWhereNotLike(column, value any, caseSensitive ...bool) *Builder {
	return b.whereLike(column, value, firstBool(caseSensitive), "or", true)
}

func firstBool(v []bool) bool { return len(v) > 0 && v[0] }

func (b *Builder) whereLike(column, value any, caseSensitive bool, boolean string, not bool) *Builder {
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeLike, Column: column, Value: value, CaseSensitive: caseSensitive, Boolean: boolean, Not: not})
	b.addBinding(BindingWhere, b.grammar.PrepareWhereLikeBinding(value, caseSensitive))
	return b
}

// WhereNullSafeEquals adds a null-safe equality ("is not distinct from",
// MySQL "<=>").
func (b *Builder) WhereNullSafeEquals(column, value any) *Builder {
	return b.whereNullSafeEquals(column, value, "and")
}

// OrWhereNullSafeEquals is the "or" form of WhereNullSafeEquals.
func (b *Builder) OrWhereNullSafeEquals(column, value any) *Builder {
	return b.whereNullSafeEquals(column, value, "or")
}

func (b *Builder) whereNullSafeEquals(column, value any, boolean string) *Builder {
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeNullSafeEquals, Column: column, Value: value, Boolean: boolean})
	if !isExpression(value) {
		b.addBinding(BindingWhere, flattenValue(value))
	}
	return b
}

// WhereIn adds "column in (values)". values is a slice or a subquery.
func (b *Builder) WhereIn(column, values any) *Builder {
	return b.whereIn(column, values, "and", false)
}

// OrWhereIn is the "or" form of WhereIn.
func (b *Builder) OrWhereIn(column, values any) *Builder {
	return b.whereIn(column, values, "or", false)
}

// WhereNotIn adds "column not in (values)".
func (b *Builder) WhereNotIn(column, values any) *Builder {
	return b.whereIn(column, values, "and", true)
}

// OrWhereNotIn is the "or" form of WhereNotIn.
func (b *Builder) OrWhereNotIn(column, values any) *Builder {
	return b.whereIn(column, values, "or", true)
}

// WhereInWith adds an in clause with an explicit boolean.
func (b *Builder) WhereInWith(column, values any, boolean string, not bool) *Builder {
	return b.whereIn(column, values, boolean, not)
}

func (b *Builder) whereIn(column, values any, boolean string, not bool) *Builder {
	typ := WhereTypeIn
	if not {
		typ = WhereTypeNotIn
	}
	var list []any
	if isQueryable(values) {
		sub, bindings, err := b.createSub(values)
		if err != nil {
			return b.fail(err)
		}
		list = []any{Raw(sub)}
		b.addBindings(BindingWhere, bindings)
	} else if vs, ok := toAnySlice(values); ok {
		list = vs
	} else if values == nil {
		list = nil
	} else {
		return b.failf("WhereIn values must be a slice or a subquery, got %T", values)
	}
	copied := false
	for i, v := range list {
		if inner, nested := toAnySlice(v); nested {
			// One-element arrays are flattened, as the source does;
			// anything deeper is rejected.
			if len(inner) != 1 {
				return b.failf("nested arrays may not be passed to whereIn method")
			}
			if !copied {
				list, copied = append([]any(nil), list...), true
			}
			list[i] = inner[0]
		}
	}
	b.q.Wheres = append(b.q.Wheres, Where{Type: typ, Column: column, Values: list, Boolean: boolean})
	b.addBindings(BindingWhere, CleanBindings(list))
	return b
}

// WhereIntegerInRaw adds "column in (1, 2, 3)" with the integers inlined
// instead of bound. Values are converted to integers.
func (b *Builder) WhereIntegerInRaw(column, values any) *Builder {
	return b.whereIntegerInRaw(column, values, "and", false)
}

// OrWhereIntegerInRaw is the "or" form of WhereIntegerInRaw.
func (b *Builder) OrWhereIntegerInRaw(column, values any) *Builder {
	return b.whereIntegerInRaw(column, values, "or", false)
}

// WhereIntegerNotInRaw adds "column not in (1, 2, 3)" with inlined
// integers.
func (b *Builder) WhereIntegerNotInRaw(column, values any) *Builder {
	return b.whereIntegerInRaw(column, values, "and", true)
}

// OrWhereIntegerNotInRaw is the "or" form of WhereIntegerNotInRaw.
func (b *Builder) OrWhereIntegerNotInRaw(column, values any) *Builder {
	return b.whereIntegerInRaw(column, values, "or", true)
}

func (b *Builder) whereIntegerInRaw(column, values any, boolean string, not bool) *Builder {
	typ := WhereTypeInRaw
	if not {
		typ = WhereTypeNotInRaw
	}
	vs, ok := toAnySlice(values)
	if !ok && values != nil {
		return b.failf("WhereIntegerInRaw values must be a slice, got %T", values)
	}
	vs = flattenBindings(vs)
	ints := make([]any, len(vs))
	for i, v := range vs {
		ints[i] = toInt64(v)
	}
	b.q.Wheres = append(b.q.Wheres, Where{Type: typ, Column: column, Values: ints, Boolean: boolean})
	return b
}

// toInt64 converts v like PHP's (int) cast.
func toInt64(v any) int64 {
	switch x := v.(type) {
	case int:
		return int64(x)
	case int8:
		return int64(x)
	case int16:
		return int64(x)
	case int32:
		return int64(x)
	case int64:
		return x
	case uint:
		return int64(x)
	case uint8:
		return int64(x)
	case uint16:
		return int64(x)
	case uint32:
		return int64(x)
	case uint64:
		return int64(x)
	case float32:
		return int64(x)
	case float64:
		return int64(x)
	case bool:
		if x {
			return 1
		}
		return 0
	case string:
		return leadingInt(x)
	case []byte:
		return leadingInt(string(x))
	case fmt.Stringer:
		return leadingInt(x.String())
	}
	return 0
}

// leadingInt converts the leading numeric prefix of s like PHP's (int)
// cast: "12abc" is 12 and "1e3" or "2.9x" are truncated floats (1000, 2).
func leadingInt(s string) int64 {
	s = strings.TrimLeft(s, " \t\n\r\v\f")
	end, digits := 0, 0
	if end < len(s) && (s[end] == '-' || s[end] == '+') {
		end++
	}
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end, digits = end+1, digits+1
	}
	intEnd, isFloat := end, false
	if end < len(s) && s[end] == '.' {
		j := end + 1
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j, digits = j+1, digits+1
		}
		if j > end+1 || intEnd > 0 && s[intEnd-1] >= '0' && s[intEnd-1] <= '9' {
			end, isFloat = j, true
		}
	}
	if digits > 0 && end < len(s) && (s[end] == 'e' || s[end] == 'E') {
		j := end + 1
		if j < len(s) && (s[j] == '-' || s[j] == '+') {
			j++
		}
		k := j
		for k < len(s) && s[k] >= '0' && s[k] <= '9' {
			k++
		}
		if k > j {
			end, isFloat = k, true
		}
	}
	if digits == 0 {
		return 0
	}
	if isFloat {
		f, err := strconv.ParseFloat(s[:end], 64)
		if err != nil {
			return 0
		}
		return int64(f)
	}
	n, err := strconv.ParseInt(s[:intEnd], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// WhereNull adds "column is null" for each column.
func (b *Builder) WhereNull(columns ...any) *Builder {
	return b.whereNull(flattenColumns(columns), "and", false)
}

// OrWhereNull adds "or column is null".
func (b *Builder) OrWhereNull(columns ...any) *Builder {
	return b.whereNull(flattenColumns(columns), "or", false)
}

// WhereNotNull adds "column is not null" for each column.
func (b *Builder) WhereNotNull(columns ...any) *Builder {
	return b.whereNull(flattenColumns(columns), "and", true)
}

// OrWhereNotNull adds "or column is not null".
func (b *Builder) OrWhereNotNull(columns ...any) *Builder {
	return b.whereNull(flattenColumns(columns), "or", true)
}

func (b *Builder) whereNull(columns []any, boolean string, not bool) *Builder {
	typ := WhereTypeNull
	if not {
		typ = WhereTypeNotNull
	}
	for _, col := range columns {
		b.q.Wheres = append(b.q.Wheres, Where{Type: typ, Column: col, Boolean: boolean})
	}
	return b
}

// WhereBetween adds "column between min and max". values holds the bounds
// (only the first two are used).
func (b *Builder) WhereBetween(column, values any) *Builder {
	return b.whereBetween(column, values, "and", false)
}

// OrWhereBetween is the "or" form of WhereBetween.
func (b *Builder) OrWhereBetween(column, values any) *Builder {
	return b.whereBetween(column, values, "or", false)
}

// WhereNotBetween adds "column not between min and max".
func (b *Builder) WhereNotBetween(column, values any) *Builder {
	return b.whereBetween(column, values, "and", true)
}

// OrWhereNotBetween is the "or" form of WhereNotBetween.
func (b *Builder) OrWhereNotBetween(column, values any) *Builder {
	return b.whereBetween(column, values, "or", true)
}

func (b *Builder) whereBetween(column, values any, boolean string, not bool) *Builder {
	if isQueryable(column) {
		sub, bindings, err := b.createSub(column)
		if err != nil {
			return b.fail(err)
		}
		b.addBindings(BindingWhere, bindings)
		return b.whereBetween(Raw("("+sub+")"), values, boolean, not)
	}
	vs, err := betweenValues(values)
	if err != nil {
		return b.fail(err)
	}
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeBetween, Column: column, Values: vs, Boolean: boolean, Not: not})
	b.addBindings(BindingWhere, firstTwo(CleanBindings(flattenBindings(vs))))
	return b
}

// DatePeriod is a period whose bounds WhereBetween and HavingBetween use.
type DatePeriod struct {
	Start, End time.Time
}

func betweenValues(values any) ([]any, error) {
	switch x := values.(type) {
	case DatePeriod:
		return []any{x.Start, x.End}, nil
	case [2]any:
		return x[:], nil
	case [2]time.Time:
		return []any{x[0], x[1]}, nil
	}
	if vs, ok := toAnySlice(values); ok {
		return vs, nil
	}
	return nil, fmt.Errorf("query: between values must be a slice or a DatePeriod, got %T", values)
}

func firstTwo(vs []any) []any {
	if len(vs) > 2 {
		return vs[:2]
	}
	return vs
}

// WhereBetweenColumns adds "column between first and second" with column
// bounds.
func (b *Builder) WhereBetweenColumns(column any, columns []any) *Builder {
	return b.whereBetweenColumns(column, columns, "and", false)
}

// OrWhereBetweenColumns is the "or" form of WhereBetweenColumns.
func (b *Builder) OrWhereBetweenColumns(column any, columns []any) *Builder {
	return b.whereBetweenColumns(column, columns, "or", false)
}

// WhereNotBetweenColumns negates WhereBetweenColumns.
func (b *Builder) WhereNotBetweenColumns(column any, columns []any) *Builder {
	return b.whereBetweenColumns(column, columns, "and", true)
}

// OrWhereNotBetweenColumns is the "or" form of WhereNotBetweenColumns.
func (b *Builder) OrWhereNotBetweenColumns(column any, columns []any) *Builder {
	return b.whereBetweenColumns(column, columns, "or", true)
}

func (b *Builder) whereBetweenColumns(column any, columns []any, boolean string, not bool) *Builder {
	if isQueryable(column) {
		sub, bindings, err := b.createSub(column)
		if err != nil {
			return b.fail(err)
		}
		b.addBindings(BindingWhere, bindings)
		return b.whereBetweenColumns(Raw("("+sub+")"), columns, boolean, not)
	}
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeBetweenColumns, Column: column, Values: columns, Boolean: boolean, Not: not})
	return b
}

// WhereValueBetween adds "value between column1 and column2".
func (b *Builder) WhereValueBetween(value any, columns []any) *Builder {
	return b.whereValueBetween(value, columns, "and", false)
}

// OrWhereValueBetween is the "or" form of WhereValueBetween.
func (b *Builder) OrWhereValueBetween(value any, columns []any) *Builder {
	return b.whereValueBetween(value, columns, "or", false)
}

// WhereValueNotBetween negates WhereValueBetween.
func (b *Builder) WhereValueNotBetween(value any, columns []any) *Builder {
	return b.whereValueBetween(value, columns, "and", true)
}

// OrWhereValueNotBetween is the "or" form of WhereValueNotBetween.
func (b *Builder) OrWhereValueNotBetween(value any, columns []any) *Builder {
	return b.whereValueBetween(value, columns, "or", true)
}

func (b *Builder) whereValueBetween(value any, columns []any, boolean string, not bool) *Builder {
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeValueBetween, Value: value, Columns: columns, Boolean: boolean, Not: not})
	if !isExpression(value) {
		b.addBinding(BindingWhere, value)
	}
	return b
}

// --- date based wheres ----------------------------------------------------

// dateArgs resolves (value) or (operator, value) for the date wheres.
func (b *Builder) dateArgs(args []any) (string, any, bool) {
	op, value, ok := b.operatorArgs(args)
	if !ok {
		return "", nil, false
	}
	if len(args) == 0 {
		b.failf("missing value")
		return "", nil, false
	}
	if b.invalidOperator(op) {
		value, op = op, "="
	}
	return op.(string), flattenValue(value), true
}

// WhereDate compares the date part of column: WhereDate("created_at",
// "2026-01-02") or WhereDate("created_at", ">", t).
func (b *Builder) WhereDate(column any, args ...any) *Builder {
	return b.whereDate(column, args, "and")
}

// OrWhereDate is the "or" form of WhereDate.
func (b *Builder) OrWhereDate(column any, args ...any) *Builder {
	return b.whereDate(column, args, "or")
}

func (b *Builder) whereDate(column any, args []any, boolean string) *Builder {
	op, value, ok := b.dateArgs(args)
	if !ok {
		return b
	}
	if t, ok := value.(time.Time); ok {
		value = t.Format("2006-01-02")
	}
	return b.addDateBasedWhere(WhereTypeDate, column, op, value, boolean)
}

// WhereTime compares the time part of column.
func (b *Builder) WhereTime(column any, args ...any) *Builder {
	return b.whereTime(column, args, "and")
}

// OrWhereTime is the "or" form of WhereTime.
func (b *Builder) OrWhereTime(column any, args ...any) *Builder {
	return b.whereTime(column, args, "or")
}

func (b *Builder) whereTime(column any, args []any, boolean string) *Builder {
	op, value, ok := b.dateArgs(args)
	if !ok {
		return b
	}
	if t, ok := value.(time.Time); ok {
		value = t.Format("15:04:05")
	}
	return b.addDateBasedWhere(WhereTypeTime, column, op, value, boolean)
}

// WhereDay compares the day of the month of column.
func (b *Builder) WhereDay(column any, args ...any) *Builder {
	return b.whereDayMonth(WhereTypeDay, column, args, "and")
}

// OrWhereDay is the "or" form of WhereDay.
func (b *Builder) OrWhereDay(column any, args ...any) *Builder {
	return b.whereDayMonth(WhereTypeDay, column, args, "or")
}

// WhereMonth compares the month of column.
func (b *Builder) WhereMonth(column any, args ...any) *Builder {
	return b.whereDayMonth(WhereTypeMonth, column, args, "and")
}

// OrWhereMonth is the "or" form of WhereMonth.
func (b *Builder) OrWhereMonth(column any, args ...any) *Builder {
	return b.whereDayMonth(WhereTypeMonth, column, args, "or")
}

func (b *Builder) whereDayMonth(typ WhereType, column any, args []any, boolean string) *Builder {
	op, value, ok := b.dateArgs(args)
	if !ok {
		return b
	}
	if t, ok := value.(time.Time); ok {
		if typ == WhereTypeDay {
			value = t.Format("02")
		} else {
			value = t.Format("01")
		}
	}
	if !isExpression(value) {
		value = fmt.Sprintf("%02d", toInt64(value))
	}
	return b.addDateBasedWhere(typ, column, op, value, boolean)
}

// WhereYear compares the year of column.
func (b *Builder) WhereYear(column any, args ...any) *Builder {
	return b.whereYear(column, args, "and")
}

// OrWhereYear is the "or" form of WhereYear.
func (b *Builder) OrWhereYear(column any, args ...any) *Builder {
	return b.whereYear(column, args, "or")
}

func (b *Builder) whereYear(column any, args []any, boolean string) *Builder {
	op, value, ok := b.dateArgs(args)
	if !ok {
		return b
	}
	if t, ok := value.(time.Time); ok {
		value = t.Format("2006")
	}
	return b.addDateBasedWhere(WhereTypeYear, column, op, value, boolean)
}

func (b *Builder) addDateBasedWhere(typ WhereType, column any, op string, value any, boolean string) *Builder {
	b.q.Wheres = append(b.q.Wheres, Where{Type: typ, Column: column, Operator: op, Value: value, Boolean: boolean})
	if !isExpression(value) {
		b.addBinding(BindingWhere, value)
	}
	return b
}

// WherePast keeps rows whose columns are before now.
func (b *Builder) WherePast(columns ...any) *Builder {
	return b.wherePastOrFuture(columns, "<", "and")
}

// WhereNowOrPast keeps rows whose columns are now or before.
func (b *Builder) WhereNowOrPast(columns ...any) *Builder {
	return b.wherePastOrFuture(columns, "<=", "and")
}

// OrWherePast is the "or" form of WherePast.
func (b *Builder) OrWherePast(columns ...any) *Builder {
	return b.wherePastOrFuture(columns, "<", "or")
}

// OrWhereNowOrPast is the "or" form of WhereNowOrPast.
func (b *Builder) OrWhereNowOrPast(columns ...any) *Builder {
	return b.wherePastOrFuture(columns, "<=", "or")
}

// WhereFuture keeps rows whose columns are after now.
func (b *Builder) WhereFuture(columns ...any) *Builder {
	return b.wherePastOrFuture(columns, ">", "and")
}

// WhereNowOrFuture keeps rows whose columns are now or after.
func (b *Builder) WhereNowOrFuture(columns ...any) *Builder {
	return b.wherePastOrFuture(columns, ">=", "and")
}

// OrWhereFuture is the "or" form of WhereFuture.
func (b *Builder) OrWhereFuture(columns ...any) *Builder {
	return b.wherePastOrFuture(columns, ">", "or")
}

// OrWhereNowOrFuture is the "or" form of WhereNowOrFuture.
func (b *Builder) OrWhereNowOrFuture(columns ...any) *Builder {
	return b.wherePastOrFuture(columns, ">=", "or")
}

func (b *Builder) wherePastOrFuture(columns []any, op, boolean string) *Builder {
	now := chrono.Default().Now()
	for _, col := range flattenColumns(columns) {
		b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeBasic, Column: col, Operator: op, Value: now, Boolean: boolean})
		b.addBinding(BindingWhere, now)
	}
	return b
}

// WhereToday keeps rows whose date columns are today.
func (b *Builder) WhereToday(columns ...any) *Builder {
	return b.whereTodayBeforeOrAfter(columns, "=", "and")
}

// WhereBeforeToday keeps rows whose date columns are before today.
func (b *Builder) WhereBeforeToday(columns ...any) *Builder {
	return b.whereTodayBeforeOrAfter(columns, "<", "and")
}

// WhereTodayOrBefore keeps rows whose date columns are today or before.
func (b *Builder) WhereTodayOrBefore(columns ...any) *Builder {
	return b.whereTodayBeforeOrAfter(columns, "<=", "and")
}

// WhereAfterToday keeps rows whose date columns are after today.
func (b *Builder) WhereAfterToday(columns ...any) *Builder {
	return b.whereTodayBeforeOrAfter(columns, ">", "and")
}

// WhereTodayOrAfter keeps rows whose date columns are today or after.
func (b *Builder) WhereTodayOrAfter(columns ...any) *Builder {
	return b.whereTodayBeforeOrAfter(columns, ">=", "and")
}

// OrWhereToday is the "or" form of WhereToday.
func (b *Builder) OrWhereToday(columns ...any) *Builder {
	return b.whereTodayBeforeOrAfter(columns, "=", "or")
}

// OrWhereBeforeToday is the "or" form of WhereBeforeToday.
func (b *Builder) OrWhereBeforeToday(columns ...any) *Builder {
	return b.whereTodayBeforeOrAfter(columns, "<", "or")
}

// OrWhereTodayOrBefore is the "or" form of WhereTodayOrBefore.
func (b *Builder) OrWhereTodayOrBefore(columns ...any) *Builder {
	return b.whereTodayBeforeOrAfter(columns, "<=", "or")
}

// OrWhereAfterToday is the "or" form of WhereAfterToday.
func (b *Builder) OrWhereAfterToday(columns ...any) *Builder {
	return b.whereTodayBeforeOrAfter(columns, ">", "or")
}

// OrWhereTodayOrAfter is the "or" form of WhereTodayOrAfter.
func (b *Builder) OrWhereTodayOrAfter(columns ...any) *Builder {
	return b.whereTodayBeforeOrAfter(columns, ">=", "or")
}

func (b *Builder) whereTodayBeforeOrAfter(columns []any, op, boolean string) *Builder {
	today := chrono.Default().Now().Format("2006-01-02")
	for _, col := range flattenColumns(columns) {
		b.addDateBasedWhere(WhereTypeDate, col, op, today, boolean)
	}
	return b
}

// --- nested, sub, exists ----------------------------------------------------

// WhereNested adds the wheres fn adds to a fresh query as one
// parenthesised group. boolean defaults to "and".
func (b *Builder) WhereNested(fn func(*Builder), boolean ...string) *Builder {
	q := b.forNestedWhere()
	fn(q)
	return b.AddNestedWhereQuery(q, firstString(boolean, "and"))
}

func firstString(v []string, def string) string {
	if len(v) > 0 && v[0] != "" {
		return v[0]
	}
	return def
}

func (b *Builder) forNestedWhere() *Builder {
	q := b.NewQuery()
	q.q.From = b.q.From
	return q
}

// ForNestedWhere returns a fresh query for building nested wheres.
func (b *Builder) ForNestedWhere() *Builder { return b.forNestedWhere() }

// AddNestedWhereQuery adds q's wheres as one parenthesised group.
func (b *Builder) AddNestedWhereQuery(q *Builder, boolean ...string) *Builder {
	if q.err != nil {
		b.fail(q.err)
	}
	if len(q.q.Wheres) > 0 {
		b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeNested, Query: q, Boolean: firstString(boolean, "and")})
		b.addBindings(BindingWhere, q.bindings[BindingWhere])
	}
	return b
}

func (b *Builder) whereSub(column any, op string, sub any, boolean string) *Builder {
	q := b.subBuilder(sub)
	if q == nil {
		return b
	}
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeSub, Column: column, Operator: op, Query: q, Boolean: boolean})
	b.addBindings(BindingWhere, q.Bindings())
	return b
}

// subBuilder resolves a queryable argument to a builder.
func (b *Builder) subBuilder(sub any) *Builder {
	switch x := sub.(type) {
	case func(*Builder):
		q := b.forSubQuery()
		x(q)
		return q
	case Subquery:
		return x.ToBase()
	}
	b.failf("a subquery must be a query builder or a func(*query.Builder), got %T", sub)
	return nil
}

// WhereExists adds "exists (subquery)".
func (b *Builder) WhereExists(sub any) *Builder { return b.whereExists(sub, "and", false) }

// OrWhereExists adds "or exists (subquery)".
func (b *Builder) OrWhereExists(sub any) *Builder { return b.whereExists(sub, "or", false) }

// WhereNotExists adds "not exists (subquery)".
func (b *Builder) WhereNotExists(sub any) *Builder { return b.whereExists(sub, "and", true) }

// OrWhereNotExists adds "or not exists (subquery)".
func (b *Builder) OrWhereNotExists(sub any) *Builder { return b.whereExists(sub, "or", true) }

func (b *Builder) whereExists(sub any, boolean string, not bool) *Builder {
	q := b.subBuilder(sub)
	if q == nil {
		return b
	}
	return b.AddWhereExistsQuery(q, boolean, not)
}

// AddWhereExistsQuery adds an exists clause for q.
func (b *Builder) AddWhereExistsQuery(q *Builder, boolean string, not bool) *Builder {
	typ := WhereTypeExists
	if not {
		typ = WhereTypeNotExists
	}
	b.q.Wheres = append(b.q.Wheres, Where{Type: typ, Query: q, Boolean: boolean})
	b.addBindings(BindingWhere, q.Bindings())
	return b
}

// WhereRowValues adds "(a, b) op (?, ?)".
func (b *Builder) WhereRowValues(columns []any, operator string, values []any) *Builder {
	return b.whereRowValues(columns, operator, values, "and")
}

// OrWhereRowValues is the "or" form of WhereRowValues.
func (b *Builder) OrWhereRowValues(columns []any, operator string, values []any) *Builder {
	return b.whereRowValues(columns, operator, values, "or")
}

func (b *Builder) whereRowValues(columns []any, operator string, values []any, boolean string) *Builder {
	if len(columns) != len(values) {
		return b.failf("the number of columns must match the number of values")
	}
	if b.invalidOperator(operator) {
		return b.failf("invalid operator passed to whereRowValues method")
	}
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeRowValues, Columns: columns, Operator: operator, Values: values, Boolean: boolean})
	b.addBindings(BindingWhere, CleanBindings(values))
	return b
}

// --- json -----------------------------------------------------------------

// WhereJSONContains keeps rows whose JSON column contains value.
func (b *Builder) WhereJSONContains(column string, value any) *Builder {
	return b.whereJSON(WhereTypeJSONContains, column, value, "and", false)
}

// OrWhereJSONContains is the "or" form of WhereJSONContains.
func (b *Builder) OrWhereJSONContains(column string, value any) *Builder {
	return b.whereJSON(WhereTypeJSONContains, column, value, "or", false)
}

// WhereJSONDoesntContain negates WhereJSONContains.
func (b *Builder) WhereJSONDoesntContain(column string, value any) *Builder {
	return b.whereJSON(WhereTypeJSONContains, column, value, "and", true)
}

// OrWhereJSONDoesntContain is the "or" form of WhereJSONDoesntContain.
func (b *Builder) OrWhereJSONDoesntContain(column string, value any) *Builder {
	return b.whereJSON(WhereTypeJSONContains, column, value, "or", true)
}

// WhereJSONOverlaps keeps rows whose JSON column shares a value with value.
func (b *Builder) WhereJSONOverlaps(column string, value any) *Builder {
	return b.whereJSON(WhereTypeJSONOverlaps, column, value, "and", false)
}

// OrWhereJSONOverlaps is the "or" form of WhereJSONOverlaps.
func (b *Builder) OrWhereJSONOverlaps(column string, value any) *Builder {
	return b.whereJSON(WhereTypeJSONOverlaps, column, value, "or", false)
}

// WhereJSONDoesntOverlap negates WhereJSONOverlaps.
func (b *Builder) WhereJSONDoesntOverlap(column string, value any) *Builder {
	return b.whereJSON(WhereTypeJSONOverlaps, column, value, "and", true)
}

// OrWhereJSONDoesntOverlap is the "or" form of WhereJSONDoesntOverlap.
func (b *Builder) OrWhereJSONDoesntOverlap(column string, value any) *Builder {
	return b.whereJSON(WhereTypeJSONOverlaps, column, value, "or", true)
}

func (b *Builder) whereJSON(typ WhereType, column string, value any, boolean string, not bool) *Builder {
	b.q.Wheres = append(b.q.Wheres, Where{Type: typ, Column: column, Value: value, Boolean: boolean, Not: not})
	if !isExpression(value) {
		v, err := b.grammar.PrepareBindingForJSONContains(value)
		if err != nil {
			return b.fail(err)
		}
		b.addBinding(BindingWhere, v)
	}
	return b
}

// WhereJSONContainsKey keeps rows whose JSON column has the key path.
func (b *Builder) WhereJSONContainsKey(column string) *Builder {
	return b.whereJSONContainsKey(column, "and", false)
}

// OrWhereJSONContainsKey is the "or" form of WhereJSONContainsKey.
func (b *Builder) OrWhereJSONContainsKey(column string) *Builder {
	return b.whereJSONContainsKey(column, "or", false)
}

// WhereJSONDoesntContainKey negates WhereJSONContainsKey.
func (b *Builder) WhereJSONDoesntContainKey(column string) *Builder {
	return b.whereJSONContainsKey(column, "and", true)
}

// OrWhereJSONDoesntContainKey is the "or" form of
// WhereJSONDoesntContainKey.
func (b *Builder) OrWhereJSONDoesntContainKey(column string) *Builder {
	return b.whereJSONContainsKey(column, "or", true)
}

func (b *Builder) whereJSONContainsKey(column, boolean string, not bool) *Builder {
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeJSONContainsKey, Column: column, Boolean: boolean, Not: not})
	return b
}

// WhereJSONLength compares the length of a JSON array:
// WhereJSONLength("options->languages", 0) or (..., ">", 1).
func (b *Builder) WhereJSONLength(column string, args ...any) *Builder {
	return b.whereJSONLength(column, args, "and")
}

// OrWhereJSONLength is the "or" form of WhereJSONLength.
func (b *Builder) OrWhereJSONLength(column string, args ...any) *Builder {
	return b.whereJSONLength(column, args, "or")
}

func (b *Builder) whereJSONLength(column string, args []any, boolean string) *Builder {
	op, value, ok := b.dateArgs(args)
	if !ok {
		return b
	}
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeJSONLength, Column: column, Operator: op, Value: value, Boolean: boolean})
	if !isExpression(value) {
		b.addBinding(BindingWhere, toInt64(value))
	}
	return b
}

// DynamicWhere adds the wheres named by a dynamic method such as
// "whereNameAndEmail", one parameter per column (the source framework's
// __call where handling).
func (b *Builder) DynamicWhere(method string, params ...any) *Builder {
	finder := strings.TrimPrefix(strings.TrimPrefix(method, "where"), "Where")
	connector := "and"
	index := 0
	for _, seg := range splitDynamic(finder) {
		if seg == "And" || seg == "Or" {
			connector = strings.ToLower(seg)
			continue
		}
		if index >= len(params) {
			return b.failf("missing parameter %d for dynamic where %q", index, method)
		}
		b.where(str.Snake(seg), "=", params[index], connector)
		index++
	}
	return b
}

// splitDynamic splits "NameAndEmailOrAge" on And/Or followed by an upper
// case letter, keeping the delimiters.
func splitDynamic(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		for _, d := range []string{"And", "Or"} {
			j := i + len(d)
			if strings.HasPrefix(s[i:], d) && j < len(s) && s[j] >= 'A' && s[j] <= 'Z' {
				out = append(out, s[start:i], d)
				start = j
				i = j - 1
				break
			}
		}
	}
	return append(out, s[start:])
}

// WhereFullText adds a full text search on columns (a column name or a
// slice of names).
func (b *Builder) WhereFullText(columns, value any, options ...FullTextOptions) *Builder {
	return b.whereFullText(columns, value, options, "and")
}

// OrWhereFullText is the "or" form of WhereFullText.
func (b *Builder) OrWhereFullText(columns, value any, options ...FullTextOptions) *Builder {
	return b.whereFullText(columns, value, options, "or")
}

func (b *Builder) whereFullText(columns, value any, options []FullTextOptions, boolean string) *Builder {
	var opts FullTextOptions
	if len(options) > 0 {
		opts = options[0]
	}
	cols, ok := toAnySlice(columns)
	if !ok {
		cols = []any{columns}
	}
	b.q.Wheres = append(b.q.Wheres, Where{Type: WhereTypeFullText, Columns: cols, Value: value, Options: opts, Boolean: boolean})
	b.addBinding(BindingWhere, value)
	return b
}

// WhereAll adds a nested group comparing every column with the same
// operator and value, joined with "and".
func (b *Builder) WhereAll(columns []any, args ...any) *Builder {
	return b.whereAllAny(columns, args, "and", "and")
}

// OrWhereAll is the "or" form of WhereAll.
func (b *Builder) OrWhereAll(columns []any, args ...any) *Builder {
	return b.whereAllAny(columns, args, "or", "and")
}

// WhereAny adds a nested group comparing the columns with the same
// operator and value, joined with "or".
func (b *Builder) WhereAny(columns []any, args ...any) *Builder {
	return b.whereAllAny(columns, args, "and", "or")
}

// OrWhereAny is the "or" form of WhereAny.
func (b *Builder) OrWhereAny(columns []any, args ...any) *Builder {
	return b.whereAllAny(columns, args, "or", "or")
}

// WhereNone adds "not (a = ? or b = ?)".
func (b *Builder) WhereNone(columns []any, args ...any) *Builder {
	return b.whereAllAny(columns, args, "and not", "or")
}

// OrWhereNone is the "or" form of WhereNone.
func (b *Builder) OrWhereNone(columns []any, args ...any) *Builder {
	return b.whereAllAny(columns, args, "or not", "or")
}

func (b *Builder) whereAllAny(columns []any, args []any, boolean, inner string) *Builder {
	op, value, ok := b.operatorArgs(args)
	if !ok {
		return b
	}
	return b.WhereNested(func(q *Builder) {
		for _, col := range columns {
			q.where(col, op, value, inner)
		}
	}, boolean)
}

// MergeWheres appends wheres and their where bindings, as built by another
// query (Strata uses it to apply scopes).
func (b *Builder) MergeWheres(wheres []Where, bindings []any) *Builder {
	b.q.Wheres = append(b.q.Wheres, wheres...)
	b.bindings[BindingWhere] = append(b.bindings[BindingWhere], bindings...)
	return b
}
