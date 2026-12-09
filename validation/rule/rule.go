// Package rule provides fluent builders for validation rules, the source
// framework's Rule facade and rule objects.
//
// Builders compile to rule strings: each implements
// validation.RuleStrings (one element per rule) and fmt.Stringer (the rules
// joined with "|"), so they can be used anywhere a rule is accepted:
//
//	validation.Rules{
//		"status": rule.In("draft", "published"),
//		"born":   rule.Date().BeforeToday(),
//		"avatar": rule.ImageFile().Max("2mb").Dimensions(rule.Dimensions().MaxWidth(1000)),
//	}
//
// The database rules (Exists, Unique) live in validation/dbrule; rules
// that need the gate (Can) come with that package. Password is in this
// package (password.go).
package rule

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/validation"
)

// builder accumulates rule strings in order, without duplicates.
type builder struct{ rules []string }

func (b *builder) add(rules ...string) {
	for _, r := range rules {
		if r != "" && !slices.Contains(b.rules, r) {
			b.rules = append(b.rules, r)
		}
	}
}

// formatValue is PHP's string cast of a rule argument.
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
		return ""
	case float64:
		return phpFloat(t)
	case float32:
		return phpFloat(float64(t))
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// phpFloat is PHP's (string) cast of a float: 14 significant digits.
func phpFloat(f float64) string {
	g := strconv.FormatFloat(f, 'g', 14, 64)
	mant, exp, found := strings.Cut(g, "e")
	if !found {
		return g
	}
	if !strings.Contains(mant, ".") {
		mant += ".0"
	}
	return mant + "E" + exp[:1] + strings.TrimLeft(exp[1:], "0")
}

// quoteList is the source's In::__toString quoting: every value in double
// quotes, inner quotes doubled, so values may contain commas.
func quoteList(values []any) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = `"` + strings.ReplaceAll(formatValue(v), `"`, `""`) + `"`
	}
	return strings.Join(parts, ",")
}

func join[T any](values []T) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = formatValue(v)
	}
	return strings.Join(parts, ",")
}

// --- in / not_in / enum ---------------------------------------------------------

// InRule is the in rule (Rule::in).
type InRule struct {
	name   string
	values []any
}

// In requires the value to be one of values.
func In[T any](values ...T) *InRule { return &InRule{"in", toAny(values)} }

// NotIn requires the value not to be one of values.
func NotIn[T any](values ...T) *InRule { return &InRule{"not_in", toAny(values)} }

func toAny[T any](values []T) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

func (r *InRule) String() string { return r.name + ":" + quoteList(r.values) }

// RuleStrings implements validation.RuleStrings.
func (r *InRule) RuleStrings() []string { return []string{r.String()} }

// EnumRule requires one of an enumeration's cases (Rule::enum). Go has no
// backed enums: pass the cases, typically the constants of a named type.
type EnumRule[T comparable] struct {
	cases        []T
	only, except []T
}

// Enum requires the value to be one of cases.
func Enum[T comparable](cases ...T) *EnumRule[T] { return &EnumRule[T]{cases: cases} }

// Only limits the accepted cases to values.
func (r *EnumRule[T]) Only(values ...T) *EnumRule[T] {
	r.only = append(r.only, values...)
	return r
}

// Except removes values from the accepted cases.
func (r *EnumRule[T]) Except(values ...T) *EnumRule[T] {
	r.except = append(r.except, values...)
	return r
}

// Cases returns the accepted cases.
func (r *EnumRule[T]) Cases() []T {
	var out []T
	for _, c := range r.cases {
		if (len(r.only) == 0 || slices.Contains(r.only, c)) && !slices.Contains(r.except, c) {
			out = append(out, c)
		}
	}
	return out
}

func (r *EnumRule[T]) String() string { return "in:" + quoteList(toAny(r.Cases())) }

// RuleStrings implements validation.RuleStrings.
func (r *EnumRule[T]) RuleStrings() []string { return []string{r.String()} }

// --- array ------------------------------------------------------------------

// ArrayRule is the array rule with optional keys and size constraints
// (Rule::array).
type ArrayRule struct {
	keys []string
	builder
}

// Array requires an array whose keys, if given, are among keys.
func Array(keys ...string) *ArrayRule { return &ArrayRule{keys: keys} }

// Between requires between min and max elements.
func (r *ArrayRule) Between(lo, hi int) *ArrayRule {
	r.add("between:" + strconv.Itoa(lo) + "," + strconv.Itoa(hi))
	return r
}

// Exactly requires n elements.
func (r *ArrayRule) Exactly(n int) *ArrayRule { r.add("size:" + strconv.Itoa(n)); return r }

// Min requires at least n elements.
func (r *ArrayRule) Min(n int) *ArrayRule { r.add("min:" + strconv.Itoa(n)); return r }

// Max requires at most n elements.
func (r *ArrayRule) Max(n int) *ArrayRule { r.add("max:" + strconv.Itoa(n)); return r }

// RuleStrings implements validation.RuleStrings.
func (r *ArrayRule) RuleStrings() []string {
	head := "array"
	if len(r.keys) > 0 {
		head += ":" + strings.Join(r.keys, ",")
	}
	return append([]string{head}, r.rules...)
}

func (r *ArrayRule) String() string { return strings.Join(r.RuleStrings(), "|") }

// --- conditional presence ----------------------------------------------------

// condition adapts the accepted condition forms to validation.When.
func condition(cond any) func(map[string]any) bool {
	switch c := cond.(type) {
	case nil:
		return func(map[string]any) bool { return false }
	case bool:
		return func(map[string]any) bool { return c }
	case func() bool:
		return func(map[string]any) bool { return c() }
	case func(map[string]any) bool:
		return c
	}
	panic(fmt.Sprintf("rule: condition must be a bool, func() bool or func(map[string]any) bool, got %T", cond))
}

// RequiredIf makes the field required when cond holds (Rule::requiredIf).
// cond is a bool, a func() bool or a func(data map[string]any) bool; a
// function is evaluated on every validation.
func RequiredIf(cond any) *validation.Conditional {
	return validation.When(condition(cond), "required")
}

// ProhibitedIf prohibits the field when cond holds (Rule::prohibitedIf).
func ProhibitedIf(cond any) *validation.Conditional {
	return validation.When(condition(cond), "prohibited")
}

// ExcludeIf excludes the field when cond holds (Rule::excludeIf).
func ExcludeIf(cond any) *validation.Conditional {
	return validation.When(condition(cond), "exclude")
}

// --- any_of -------------------------------------------------------------------

// AnyOfRule passes when the value passes any one of its rule sets
// (Rule::anyOf).
type AnyOfRule struct {
	sets  []*validation.Set
	keyed []bool
}

// AnyOf requires the value to pass at least one of the rule sets. A set is
// anything a field accepts ("string|email", []string, a builder); a
// validation.Rules set validates the keys of an array value.
func AnyOf(sets ...any) (*AnyOfRule, error) {
	r := &AnyOfRule{}
	for _, s := range sets {
		rules, keyed := s.(validation.Rules)
		if !keyed {
			rules = validation.Rules{"value": s}
		}
		set, err := rules.Compile()
		if err != nil {
			return nil, err
		}
		r.sets = append(r.sets, set)
		r.keyed = append(r.keyed, keyed)
	}
	return r, nil
}

// MustAnyOf is AnyOf that panics on an invalid rule set.
func MustAnyOf(sets ...any) *AnyOfRule {
	r, err := AnyOf(sets...)
	if err != nil {
		panic(err)
	}
	return r
}

// RuleName names the rule's failures "any_of", as in the source framework.
func (r *AnyOfRule) RuleName() string { return "any_of" }

// Validate implements validation.Rule.
func (r *AnyOfRule) Validate(v *validation.Value) error {
	for i, set := range r.sets {
		data := map[string]any{"value": v.Value}
		if m, ok := v.Value.(map[string]any); ok && r.keyed[i] {
			data = m
		}
		if set.Validate(v.Context(), data).Passes() {
			return nil
		}
	}
	return errAnyOf
}

// errAnyOf is the source's validation.any_of message.
var errAnyOf = errors.New("The :attribute field is invalid.") //nolint:staticcheck,revive // user-facing message
