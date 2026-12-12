package validation

import (
	"math"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
)

// The presence, acceptance, prohibition and exclusion rules, and the
// sometimes, bail and nullable markers, ported from the source framework's
// ValidatesAttributes.

func init() {
	pass := func(*Value, *Params) bool { return true }
	for _, d := range []ruleDef{
		{Name: "sometimes", Fn: pass},
		{Name: "bail", Fn: pass},
		{Name: "nullable", Fn: pass},

		{Name: "required", Fn: func(v *Value, _ *Params) bool { return isRequired(v.Value) }, Implicit: true},
		{Name: "required_if", Fn: validateRequiredIf, Implicit: true, Dependent: true, MinArgs: 2, MaxArgs: -1},
		{Name: "required_if_accepted", Fn: whenOther(isAccepted, requiredCheck), Implicit: true, Dependent: true, MinArgs: 1, MaxArgs: -1},
		{Name: "required_if_declined", Fn: whenOther(isDeclined, requiredCheck), Implicit: true, Dependent: true, MinArgs: 1, MaxArgs: -1},
		{Name: "required_unless", Fn: dependent(false, requiredCheck), Implicit: true, Dependent: true, MinArgs: 2, MaxArgs: -1},
		{Name: "required_with", Fn: func(v *Value, p *Params) bool {
			return allFailingRequired(v, p.Args) || isRequired(v.Value)
		}, Implicit: true, Dependent: true, MinArgs: 1, MaxArgs: -1},
		{Name: "required_with_all", Fn: func(v *Value, p *Params) bool {
			return anyFailingRequired(v, p.Args) || isRequired(v.Value)
		}, Implicit: true, Dependent: true, MinArgs: 1, MaxArgs: -1},
		{Name: "required_without", Fn: func(v *Value, p *Params) bool {
			return !anyFailingRequired(v, p.Args) || isRequired(v.Value)
		}, Implicit: true, Dependent: true, MinArgs: 1, MaxArgs: -1},
		{Name: "required_without_all", Fn: func(v *Value, p *Params) bool {
			return !allFailingRequired(v, p.Args) || isRequired(v.Value)
		}, Implicit: true, Dependent: true, MinArgs: 1, MaxArgs: -1},
		{Name: "required_array_keys", Fn: validateRequiredArrayKeys, MinArgs: 1, MaxArgs: -1},

		{Name: "present", Fn: func(v *Value, _ *Params) bool { return v.Present }, Implicit: true},
		{Name: "present_if", Fn: dependent(true, presentCheck), Implicit: true, Dependent: true, MinArgs: 2, MaxArgs: -1},
		{Name: "present_unless", Fn: dependent(false, presentCheck), Implicit: true, Dependent: true, MinArgs: 2, MaxArgs: -1},
		{Name: "present_with", Fn: func(v *Value, p *Params) bool {
			return !hasAny(v, p.Args) || v.Present
		}, Implicit: true, Dependent: true, MinArgs: 1, MaxArgs: -1},
		{Name: "present_with_all", Fn: func(v *Value, p *Params) bool {
			return !hasAll(v, p.Args) || v.Present
		}, Implicit: true, Dependent: true, MinArgs: 1, MaxArgs: -1},

		{Name: "missing", Fn: func(v *Value, _ *Params) bool { return !v.Present }, Implicit: true},
		{Name: "missing_if", Fn: dependent(true, missingCheck), Implicit: true, Dependent: true, MinArgs: 2, MaxArgs: -1},
		{Name: "missing_unless", Fn: dependent(false, missingCheck), Implicit: true, Dependent: true, MinArgs: 2, MaxArgs: -1},
		{Name: "missing_with", Fn: func(v *Value, p *Params) bool {
			return !hasAny(v, p.Args) || !v.Present
		}, Implicit: true, Dependent: true, MinArgs: 1, MaxArgs: -1},
		{Name: "missing_with_all", Fn: func(v *Value, p *Params) bool {
			return !hasAll(v, p.Args) || !v.Present
		}, Implicit: true, Dependent: true, MinArgs: 1, MaxArgs: -1},

		{Name: "filled", Fn: func(v *Value, _ *Params) bool { return !v.Present || isRequired(v.Value) }, Implicit: true},

		{Name: "prohibited", Fn: func(v *Value, _ *Params) bool { return !isRequired(v.Value) }, Dependent: true},
		{Name: "prohibited_if", Fn: dependent(true, prohibitedCheck), Dependent: true, MinArgs: 2, MaxArgs: -1},
		{Name: "prohibited_if_accepted", Fn: whenOther(isAccepted, prohibitedCheck), Dependent: true, MinArgs: 1, MaxArgs: -1},
		{Name: "prohibited_if_declined", Fn: whenOther(isDeclined, prohibitedCheck), Dependent: true, MinArgs: 1, MaxArgs: -1},
		{Name: "prohibited_unless", Fn: dependent(false, prohibitedCheck), Dependent: true, MinArgs: 2, MaxArgs: -1},
		{Name: "prohibits", Fn: validateProhibits, Dependent: true, MaxArgs: -1},

		{Name: "accepted", Fn: func(v *Value, _ *Params) bool { return isAccepted(v.Value) }, Implicit: true},
		{Name: "accepted_if", Fn: dependent(true, func(v *Value) bool { return isAccepted(v.Value) }), Implicit: true, Dependent: true, MinArgs: 2, MaxArgs: -1},
		{Name: "declined", Fn: func(v *Value, _ *Params) bool { return isDeclined(v.Value) }, Implicit: true},
		{Name: "declined_if", Fn: dependent(true, func(v *Value) bool { return isDeclined(v.Value) }), Implicit: true, Dependent: true, MinArgs: 2, MaxArgs: -1},

		{Name: "exclude", Fn: func(*Value, *Params) bool { return false }},
		{Name: "exclude_if", Fn: validateExcludeIf, Dependent: true, MinArgs: 2, MaxArgs: -1},
		{Name: "exclude_unless", Fn: func(v *Value, p *Params) bool {
			values, other := parseDependent(v, p.Args)
			return inLoose(other, values)
		}, Dependent: true, MinArgs: 2, MaxArgs: -1},
		{Name: "exclude_with", Fn: func(v *Value, p *Params) bool {
			_, ok := v.Lookup(p.Args[0])
			return !ok
		}, Dependent: true, MinArgs: 1, MaxArgs: -1},
		{Name: "exclude_without", Fn: func(v *Value, p *Params) bool {
			return !anyFailingRequired(v, p.Args)
		}, Dependent: true, MinArgs: 1, MaxArgs: -1},
	} {
		registerRule(d)
	}
}

func requiredCheck(v *Value) bool   { return isRequired(v.Value) }
func presentCheck(v *Value) bool    { return v.Present }
func missingCheck(v *Value) bool    { return !v.Present }
func prohibitedCheck(v *Value) bool { return !isRequired(v.Value) }

// dependent builds an "_if" (when true) or "_unless" (when false) rule:
// check runs when the other attribute's value is (or is not) one of the
// listed values.
func dependent(when bool, check func(v *Value) bool) StringRuleFunc {
	return func(v *Value, p *Params) bool {
		values, other := parseDependent(v, p.Args)
		if inLoose(other, values) == when {
			return check(v)
		}
		return true
	}
}

// whenOther builds the "_if_accepted" and "_if_declined" rules.
func whenOther(cond func(any) bool, check func(v *Value) bool) StringRuleFunc {
	return func(v *Value, p *Params) bool {
		other, _ := v.Lookup(p.Args[0])
		if cond(other) {
			return check(v)
		}
		return true
	}
}

func validateRequiredIf(v *Value, p *Params) bool {
	if _, ok := v.Lookup(p.Args[0]); !ok {
		return true
	}
	return dependent(true, requiredCheck)(v, p)
}

func validateExcludeIf(v *Value, p *Params) bool {
	if _, ok := v.Lookup(p.Args[0]); !ok {
		return true
	}
	values, other := parseDependent(v, p.Args)
	return !inLoose(other, values)
}

func validateRequiredArrayKeys(v *Value, p *Params) bool {
	switch t := v.Value.(type) {
	case map[string]any:
		for _, k := range p.Args {
			if _, ok := t[k]; !ok {
				return false
			}
		}
		return true
	case []any:
		for _, k := range p.Args {
			if _, ok := index(k, len(t)); !ok {
				return false
			}
		}
		return true
	}
	return false
}

func validateProhibits(v *Value, p *Params) bool {
	if !isRequired(v.Value) {
		return true
	}
	for _, other := range p.Args {
		o, _ := v.Lookup(other)
		if isRequired(o) {
			return false
		}
	}
	return true
}

func anyFailingRequired(v *Value, keys []string) bool {
	for _, k := range keys {
		o, _ := v.Lookup(k)
		if !isRequired(o) {
			return true
		}
	}
	return false
}

func allFailingRequired(v *Value, keys []string) bool {
	for _, k := range keys {
		o, _ := v.Lookup(k)
		if isRequired(o) {
			return false
		}
	}
	return true
}

func hasAny(v *Value, keys []string) bool {
	for _, k := range keys {
		if _, ok := v.Lookup(k); ok {
			return true
		}
	}
	return false
}

func hasAll(v *Value, keys []string) bool {
	for _, k := range keys {
		if _, ok := v.Lookup(k); !ok {
			return false
		}
	}
	return true
}

// isRequired is the source framework's validateRequired: null, a blank
// string, an empty array and a file without a path fail.
func isRequired(value any) bool {
	switch t := value.(type) {
	case nil:
		return false
	case string:
		return trimPHP(t) != ""
	case []any:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	case []string:
		return len(t) > 0
	case map[string]string:
		return len(t) > 0
	case *http.UploadedFile:
		return t != nil
	}
	return true
}

// isAccepted matches 'yes', 'on', '1', 1, true and 'true' strictly.
func isAccepted(value any) bool {
	switch t := value.(type) {
	case string:
		return t == "yes" || t == "on" || t == "1" || t == "true"
	case bool:
		return t
	}
	n, ok := presInt(value)
	return ok && n == 1
}

// isDeclined matches 'no', 'off', '0', 0, false and 'false' strictly.
func isDeclined(value any) bool {
	switch t := value.(type) {
	case string:
		return t == "no" || t == "off" || t == "0" || t == "false"
	case bool:
		return !t
	}
	n, ok := presInt(value)
	return ok && n == 0
}

// presInt returns integral numbers (JSON numbers decode as float64; PHP
// decodes integral ones as int).
func presInt(v any) (int64, bool) {
	switch t := v.(type) {
	case int:
		return int64(t), true
	case int8:
		return int64(t), true
	case int16:
		return int64(t), true
	case int32:
		return int64(t), true
	case int64:
		return t, true
	case uint:
		return int64(t), true
	case uint8:
		return int64(t), true
	case uint16:
		return int64(t), true
	case uint32:
		return int64(t), true
	case uint64:
		return int64(t), true
	case float64:
		if t == math.Trunc(t) && !math.IsInf(t, 0) {
			return int64(t), true
		}
	case float32:
		if f := float64(t); f == math.Trunc(f) {
			return int64(f), true
		}
	}
	return 0, false
}

// parseDependent is the source framework's parseDependentRuleParameters:
// the other attribute's value and the listed values, converted to booleans
// when the other attribute is a boolean (or has the boolean rule) and to
// null when it is null.
func parseDependent(v *Value, args []string) ([]any, any) {
	other, _ := v.Lookup(args[0])
	values := make([]any, len(args)-1)
	for i, a := range args[1:] {
		values[i] = a
	}
	_, isBool := other.(bool)
	if isBool || v.OtherHasRule(v.resolveKey(args[0]), "boolean") {
		for i, a := range values {
			switch a {
			case "true":
				values[i] = true
			case "false":
				values[i] = false
			}
		}
	}
	if other == nil {
		for i, a := range values {
			if s, ok := a.(string); ok && strings.ToLower(s) == "null" {
				values[i] = nil
			}
		}
	}
	return values, other
}

// inLoose is PHP's in_array, strict when other is a bool or null.
func inLoose(other any, values []any) bool {
	_, isBool := other.(bool)
	strict := other == nil || isBool
	for _, val := range values {
		if strict {
			if val == nil && other == nil {
				return true
			}
			if b, ok := val.(bool); ok && isBool && b == other.(bool) {
				return true
			}
			continue
		}
		if presLooseEqual(other, val) {
			return true
		}
	}
	return false
}

// presLooseEqual compares like PHP 8's == for a data value and a rule argument
// (a string, bool or null).
func presLooseEqual(a, b any) bool {
	switch bv := b.(type) {
	case nil:
		return !presTruthy(a)
	case bool:
		return presTruthy(a) == bv
	case string:
		switch at := a.(type) {
		case string:
			if an, ok := presNumeric(at); ok {
				if bn, ok := presNumeric(bv); ok {
					return an == bn
				}
			}
			return at == bv
		case bool:
			return at == presTruthy(bv)
		case map[string]any, []any:
			return false
		}
		if an, ok := presFloat(a); ok {
			if bn, ok := presNumeric(bv); ok {
				return an == bn
			}
			return presFormatNumber(an) == bv
		}
	}
	return false
}

func presTruthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != "" && t != "0"
	case []any:
		return len(t) > 0
	case map[string]any:
		return len(t) > 0
	}
	if f, ok := presFloat(v); ok {
		return f != 0
	}
	return true
}

func presFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	}
	if n, ok := presInt(v); ok {
		return float64(n), true
	}
	return 0, false
}

// numeric parses a PHP numeric string (leading and trailing whitespace
// allowed).
func presNumeric(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if c := s[0]; (c < '0' || c > '9') && c != '-' && c != '+' && c != '.' {
		return 0, false // fast path: avoids ParseFloat's error allocation
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || strings.ContainsAny(s, "xXpP_") || strings.EqualFold(s, "inf") || strings.EqualFold(s, "infinity") {
		return 0, false
	}
	return f, true
}

func presFormatNumber(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}
