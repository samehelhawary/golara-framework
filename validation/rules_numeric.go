package validation

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

func init() {
	registerRule(ruleDef{Name: "numeric", Fn: ruleNumeric, MaxArgs: 1})
	registerRule(ruleDef{Name: "integer", Fn: ruleInteger, MaxArgs: 1})
	registerRule(ruleDef{Name: "decimal", Fn: ruleDecimal, MinArgs: 1, MaxArgs: 2, Prepare: intArgs})
	registerRule(ruleDef{Name: "digits", Fn: ruleDigits, MinArgs: 1, MaxArgs: 1, Prepare: intArgs})
	registerRule(ruleDef{Name: "digits_between", Fn: ruleDigitsBetween, MinArgs: 2, MaxArgs: 2, Prepare: intArgs})
	registerRule(ruleDef{Name: "min_digits", Fn: ruleMinDigits, MinArgs: 1, MaxArgs: 1, Prepare: intArgs})
	registerRule(ruleDef{Name: "max_digits", Fn: ruleMaxDigits, MinArgs: 1, MaxArgs: 1, Prepare: intArgs})
	registerRule(ruleDef{Name: "multiple_of", Fn: ruleMultipleOf, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "boolean", Fn: ruleBoolean, MaxArgs: 1})
	registerRule(ruleDef{Name: "size", Fn: sizeRule(func(c int) bool { return c == 0 }), Size: true, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "min", Fn: sizeRule(func(c int) bool { return c >= 0 }), Size: true, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "max", Fn: sizeRule(func(c int) bool { return c <= 0 }), Size: true, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "between", Fn: ruleBetween, Size: true, MinArgs: 2, MaxArgs: 2})
	registerRule(ruleDef{Name: "gt", Fn: compareRule(func(c int) bool { return c > 0 }), Size: true, Dependent: true, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "gte", Fn: compareRule(func(c int) bool { return c >= 0 }), Size: true, Dependent: true, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "lt", Fn: compareRule(func(c int) bool { return c < 0 }), Size: true, Dependent: true, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "lte", Fn: compareRule(func(c int) bool { return c <= 0 }), Size: true, Dependent: true, MinArgs: 1, MaxArgs: 1})
}

// intArgs checks that every argument is an integer and returns them.
func intArgs(args []string) (any, error) {
	out := make([]int, len(args))
	for i, a := range args {
		n, ok := argInt(a)
		if !ok {
			return nil, fmt.Errorf("argument %q must be an integer", a)
		}
		out[i] = n
	}
	return out, nil
}

func ints(p *Params) []int {
	if s, ok := p.State.([]int); ok {
		return s
	}
	s, _ := intArgs(p.Args)
	if s == nil {
		return make([]int, len(p.Args))
	}
	return s.([]int)
}

// Source: ValidatesAttributes::validateNumeric
func ruleNumeric(v *Value, p *Params) bool {
	if len(p.Args) > 0 && p.Args[0] == "strict" && isString(v.Value) {
		return false
	}
	return isNumeric(v.Value)
}

// Source: ValidatesAttributes::validateInteger (filter_var FILTER_VALIDATE_INT)
func ruleInteger(v *Value, p *Params) bool {
	if len(p.Args) > 0 && p.Args[0] == "strict" {
		return isInt(v.Value) && !isString(v.Value)
	}
	return filterInt(v.Value)
}

// filterInt is PHP's filter_var(FILTER_VALIDATE_INT).
func filterInt(v any) bool {
	switch v.(type) {
	case nil:
		return false
	case []any, map[string]any:
		return false
	}
	if b, ok := v.(bool); ok {
		return b // true casts to "1", false to ""
	}
	s := strings.Trim(phpString(v), " \t\n\r\v")
	if s == "" {
		return false
	}
	digits := strings.TrimLeft(s, "+-")
	if len(s)-len(digits) > 1 || digits == "" {
		return false
	}
	if len(digits) > 1 && digits[0] == '0' {
		return false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return false
		}
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}

var decimalRe = regexp.MustCompile(`^[+-]?\d*\.?(\d*)$`)

// Source: ValidatesAttributes::validateDecimal
func ruleDecimal(v *Value, p *Params) bool {
	if !isNumeric(v.Value) {
		return false
	}
	m := decimalRe.FindStringSubmatch(phpString(v.Value))
	if m == nil {
		return false
	}
	places := len(m[1])
	n := ints(p)
	if len(n) == 1 {
		return places == n[0]
	}
	return places >= n[0] && places <= n[1]
}

// digitString returns the value's string form when it is made of digits.
func digitString(v any) (string, bool) {
	s, ok := stringOrNumber(v)
	if !ok {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return "", false
		}
	}
	return s, true
}

// Source: ValidatesAttributes::validateDigits
func ruleDigits(v *Value, p *Params) bool {
	s, ok := digitString(v.Value)
	return ok && len(s) == ints(p)[0]
}

// Source: ValidatesAttributes::validateDigitsBetween
func ruleDigitsBetween(v *Value, p *Params) bool {
	s, ok := digitString(v.Value)
	n := ints(p)
	return ok && len(s) >= n[0] && len(s) <= n[1]
}

// Source: ValidatesAttributes::validateMinDigits
func ruleMinDigits(v *Value, p *Params) bool {
	s, ok := digitString(v.Value)
	return ok && len(s) >= ints(p)[0]
}

// Source: ValidatesAttributes::validateMaxDigits
func ruleMaxDigits(v *Value, p *Params) bool {
	s, ok := digitString(v.Value)
	return ok && len(s) <= ints(p)[0]
}

// Source: ValidatesAttributes::validateMultipleOf
func ruleMultipleOf(v *Value, p *Params) bool {
	if !isNumeric(v.Value) || !isNumericString(p.Args[0]) || strings.ContainsAny(p.Args[0], "\v\f") {
		return false
	}
	num, ok1 := parseNumber(trimNumber(v.Value))
	den, ok2 := numberArg(p.Args[0])
	if !ok1 || !ok2 {
		return false
	}
	switch {
	case num.Sign() == 0 && den.Sign() == 0:
		return false
	case num.Sign() == 0:
		return true
	case den.Sign() == 0:
		return false
	}
	return new(big.Rat).Quo(num, den).IsInt()
}

// Source: ValidatesAttributes::validateBoolean
func ruleBoolean(v *Value, p *Params) bool {
	if _, ok := v.Value.(bool); ok {
		return true
	}
	if len(p.Args) > 0 && p.Args[0] == "strict" {
		return false
	}
	if t, ok := v.Value.(string); ok {
		return t == "0" || t == "1"
	}
	// Whole float64 values count as ints: JSON decodes 1 to float64 where
	// PHP decodes it to int.
	if isInt(v.Value) {
		s := phpString(v.Value)
		return s == "0" || s == "1"
	}
	return false
}

// sizeRule builds size, min and max: the value's size compared to the
// argument.
func sizeRule(ok func(cmp int) bool) StringRuleFunc {
	return func(v *Value, p *Params) bool {
		size, sok := sizeOf(v)
		arg, aok := numberArg(p.Args[0])
		return sok && aok && ok(size.Cmp(arg))
	}
}

// Source: ValidatesAttributes::validateBetween
func ruleBetween(v *Value, p *Params) bool {
	size, ok := sizeOf(v)
	lo, ok1 := numberArg(p.Args[0])
	hi, ok2 := numberArg(p.Args[1])
	return ok && ok1 && ok2 && size.Cmp(lo) >= 0 && size.Cmp(hi) <= 0
}

// compareRule builds gt, gte, lt and lte. Source: ValidatesAttributes::validateGt
func compareRule(ok func(cmp int) bool) StringRuleFunc {
	return func(v *Value, p *Params) bool {
		param := p.Args[0]
		other, _ := v.Lookup(param)
		paramNumeric := isNumeric(param)

		if other == nil && isNumeric(v.Value) && paramNumeric {
			size, sok := sizeOf(v)
			arg, aok := numberArg(param)
			return sok && aok && ok(size.Cmp(arg))
		}
		if paramNumeric {
			return false
		}
		if hasNumericRule(v) && isNumeric(v.Value) && isNumeric(other) {
			a, ok1 := parseNumber(trimNumber(v.Value))
			b, ok2 := parseNumber(trimNumber(other))
			return ok1 && ok2 && ok(a.Cmp(b))
		}
		if phpType(v.Value) != phpType(other) {
			return false
		}
		a, ok1 := sizeOf(v)
		b, ok2 := sizeOfAs(v, other)
		return ok1 && ok2 && ok(a.Cmp(b))
	}
}
