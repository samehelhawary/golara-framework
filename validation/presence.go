package validation

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
)

// PresenceVerifier counts the records that match a value, for the exists
// and unique rules: the source framework's PresenceVerifierInterface. The
// database implementation is validation/dbrule.Verifier, installed by the
// application at boot.
//
// Unlike the source framework's setConnection, the connection travels in
// the query, so one verifier is safe for concurrent validations.
type PresenceVerifier interface {
	// GetCount counts the records whose Column equals Value, excluding
	// the record whose IDColumn equals ExcludeID when it is not nil.
	GetCount(ctx context.Context, q PresenceQuery) (int64, error)
	// GetMultiCount counts the distinct Column values among Values.
	GetMultiCount(ctx context.Context, q PresenceQuery) (int64, error)
}

// PresenceQuery is one exists or unique check.
type PresenceQuery struct {
	// Connection names the database connection; "" is the default.
	Connection string
	// Table is the table (the source framework's "collection").
	Table string
	// Column is the column compared with the value.
	Column string
	// Value is the value of a GetCount query.
	Value any
	// Values are the values of a GetMultiCount query.
	Values []any
	// ExcludeID, when not nil, excludes the record whose IDColumn has
	// this value (the unique rule's ignored id).
	ExcludeID any
	// IDColumn is the column ExcludeID is compared with; "" is "id".
	IDColumn string
	// Extra are additional conditions, in order.
	Extra []Condition
}

// Condition operators.
const (
	OpEqual    = "="
	OpNotEqual = "!="
	OpNull     = "NULL"
	OpNotNull  = "NOT_NULL"
	OpIn       = "in"
	OpNotIn    = "not in"
)

// Condition is an extra condition of a presence query: Column compared
// with Value (or Values for the in operators) using Operator, or, when
// Query is set, a callback applied to the query in a nested where. The
// database verifier accepts func(*query.Builder) callbacks.
type Condition struct {
	Column   string
	Operator string
	Value    string
	Values   []any
	Query    any
}

// ExtraConditions parses the column/value pairs of a rule string
// ("exists:users,email,account_id,1,deleted_at,NULL"): "NULL" is "is
// null", "NOT_NULL" is "is not null", a leading "!" is "not equal" and
// anything else is "equal". A column without a value is "is null", as in
// the source framework.
func ExtraConditions(segments []string) []Condition {
	out := make([]Condition, 0, len(segments)/2+1)
	for i := 0; i < len(segments); i += 2 {
		column := segments[i]
		if i+1 >= len(segments) {
			out = append(out, Condition{Column: column, Operator: OpNull})
			continue
		}
		value := segments[i+1]
		switch {
		case value == "NULL":
			out = append(out, Condition{Column: column, Operator: OpNull})
		case value == "NOT_NULL":
			out = append(out, Condition{Column: column, Operator: OpNotNull})
		case strings.HasPrefix(value, "!"):
			out = append(out, Condition{Column: column, Operator: OpNotEqual, Value: value[1:]})
		default:
			out = append(out, Condition{Column: column, Operator: OpEqual, Value: value})
		}
	}
	return out
}

// ErrNoPresenceVerifier is reported by the exists and unique rules when no
// verifier is set, the source framework's "Presence verifier has not been
// set." exception.
var ErrNoPresenceVerifier = errors.New("validation: presence verifier has not been set")

type presenceHolder struct{ v PresenceVerifier }

var defaultPresence atomic.Pointer[presenceHolder]

// SetPresenceVerifier sets the verifier the exists and unique rules use
// when the context carries none, and returns the previous one. The
// application sets it at boot.
func SetPresenceVerifier(v PresenceVerifier) PresenceVerifier {
	old := defaultPresence.Swap(&presenceHolder{v: v})
	if old == nil {
		return nil
	}
	return old.v
}

type presenceKey struct{}

// WithPresenceVerifier returns a context whose validations use v.
func WithPresenceVerifier(ctx context.Context, v PresenceVerifier) context.Context {
	return context.WithValue(ctx, presenceKey{}, v)
}

// PresenceVerifierFrom returns the verifier of ctx, or the default set
// with SetPresenceVerifier, or nil.
func PresenceVerifierFrom(ctx context.Context) PresenceVerifier {
	if ctx != nil {
		if v, ok := ctx.Value(presenceKey{}).(PresenceVerifier); ok && v != nil {
			return v
		}
	}
	if h := defaultPresence.Load(); h != nil {
		return h.v
	}
	return nil
}

// ReportError records an error that kept a rule from deciding, such as a
// failed database query; the rule then fails. Result.Err returns the first
// reported error instead of the validation error, so it surfaces as a
// server error, as the exception does in the source framework.
func (v *Value) ReportError(err error) {
	if err == nil {
		return
	}
	if r, ok := v.scope.(*Result); ok {
		if r.ruleErr == nil {
			r.ruleErr = err
		}
		return
	}
	if v.err == nil {
		v.err = err
	}
}

// ReportedError returns the error reported with ReportError on a Value
// built with NewValue (inside a validation run, see Result.RuleError).
func (v *Value) ReportedError() error { return v.err }

// RuleError returns the first error a rule reported with
// Value.ReportError, or nil.
func (r *Result) RuleError() error { return r.ruleErr }

// parseTable splits a rule's table argument into its connection and table
// ("mysql.users" is the users table of the mysql connection), the source
// framework's parseTable.
func parseTable(table string) (connection, name string) {
	if c, t, ok := strings.Cut(table, "."); ok {
		return c, t
	}
	return "", table
}

// queryColumn returns the column a presence rule compares: the given
// column unless it is empty or "NULL", otherwise the attribute's name (its
// last segment for wildcard attributes, unless numeric), the source
// framework's getQueryColumn and guessColumnForQuery.
func queryColumn(column string, v *Value) string {
	if column != "" && column != "NULL" {
		return column
	}
	if strings.Contains(v.Pattern, "*") {
		last := v.Attribute[strings.LastIndexByte(v.Attribute, '.')+1:]
		if _, err := strconv.ParseFloat(last, 64); err != nil {
			return last
		}
	}
	return v.Attribute
}

// countExisting runs an exists check: it reports whether every value
// (each distinct element of an array value) is present, the source
// framework's validateExists after its arguments are resolved.
func countExisting(v *Value, q PresenceQuery) bool {
	expected := int64(1)
	if isArray(v.Value) {
		vals := arrayValues(v.Value)
		seen := make(map[string]bool, len(vals))
		for _, x := range vals {
			seen[phpString(x)] = true
		}
		expected = int64(len(seen))
		if expected == 0 {
			return true
		}
		q.Values = vals
	} else {
		q.Value = v.Value
	}
	pv := PresenceVerifierFrom(v.Context())
	if pv == nil {
		v.ReportError(ErrNoPresenceVerifier)
		return false
	}
	var n int64
	var err error
	if q.Values != nil {
		n, err = pv.GetMultiCount(v.Context(), q)
	} else {
		n, err = pv.GetCount(v.Context(), q)
	}
	if err != nil {
		v.ReportError(err)
		return false
	}
	return n >= expected
}

// countUnique runs a unique check: it reports whether no other record has
// the value, the source framework's validateUnique after its arguments are
// resolved.
func countUnique(v *Value, q PresenceQuery) bool {
	q.Value = v.Value
	pv := PresenceVerifierFrom(v.Context())
	if pv == nil {
		v.ReportError(ErrNoPresenceVerifier)
		return false
	}
	n, err := pv.GetCount(v.Context(), q)
	if err != nil {
		v.ReportError(err)
		return false
	}
	return n == 0
}

// uniqueID resolves the ignored id of a unique rule, the source framework's
// prepareUniqueId followed by stripslashes: "[field]" takes the value of
// another attribute, "null" (any case) is no id, and anything else is
// the id as a string, with integers normalized ("+7" is "7").
func uniqueID(v *Value, id string) any {
	if i := strings.IndexByte(id, '['); i >= 0 {
		if j := strings.LastIndexByte(id, ']'); j > i {
			val, _ := Get(v.Data(), id[i+1:j])
			if val == nil {
				return nil
			}
			id = phpString(val)
		}
	}
	if strings.EqualFold(id, "null") {
		return nil
	}
	if filterInt(id) {
		n, _ := strconv.ParseInt(strings.TrimSpace(id), 10, 64)
		id = strconv.FormatInt(n, 10)
	}
	return stripSlashes(id)
}

// stripSlashes is PHP's stripslashes.
func stripSlashes(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			if i < len(s) {
				if s[i] == '0' {
					b.WriteByte(0)
				} else {
					b.WriteByte(s[i])
				}
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// Source: ValidatesAttributes::validateExists
func ruleExists(v *Value, p *Params) bool {
	conn, table := parseTable(p.Args[0])
	column := ""
	if len(p.Args) > 1 {
		column = p.Args[1]
	}
	var extra []Condition
	if len(p.Args) > 2 {
		extra = ExtraConditions(p.Args[2:])
	}
	return countExisting(v, PresenceQuery{Connection: conn, Table: table, Column: queryColumn(column, v), Extra: extra})
}

// Source: ValidatesAttributes::validateUnique
func ruleUnique(v *Value, p *Params) bool {
	conn, table := parseTable(p.Args[0])
	column := ""
	if len(p.Args) > 1 {
		column = p.Args[1]
	}
	q := PresenceQuery{Connection: conn, Table: table, Column: queryColumn(column, v)}
	if len(p.Args) > 2 {
		q.IDColumn = "id"
		if len(p.Args) > 3 {
			q.IDColumn = p.Args[3]
		}
		q.ExcludeID = uniqueID(v, p.Args[2])
	}
	if len(p.Args) > 4 {
		q.Extra = ExtraConditions(p.Args[4:])
	}
	return countUnique(v, q)
}

func init() {
	registerRule(ruleDef{Name: "exists", Fn: ruleExists, MinArgs: 1, MaxArgs: -1})
	registerRule(ruleDef{Name: "unique", Fn: ruleUnique, MinArgs: 1, MaxArgs: -1, Dependent: true})
}

// isPresenceRule reports whether cr is the exists or unique rule, as a
// string rule or a rule object, which the validator skips once the
// attribute has failed (hasNotFailedPreviousRuleIfPresenceRule).
func isPresenceRule(cr *compiledRule) bool {
	name := cr.name
	if cr.custom != nil {
		name = cr.label
	}
	return name == "unique" || name == "exists"
}
