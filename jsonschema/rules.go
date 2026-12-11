package jsonschema

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/validation"
	"github.com/samehelhawary/golara-framework/validation/rule"
)

// Rules converts an object schema's properties to validation rules, the
// source framework's JsonSchema::rules. Nested objects and array items
// become dotted attributes ("address.city", "tags.*"), in the source's
// order. The result is a validation.RuleList; compile it with Compile.
//
// A property name containing "." is refused: the source escapes it
// ("v1\.0"), which the validation engine does not support.
func Rules(t Type) (validation.RuleList, error) { return RulesFromSchema(t.ToSchema()) }

// MustRules is Rules that panics on an error, for rule sets declared at
// package level.
func MustRules(t Type) validation.RuleList {
	r, err := Rules(t)
	if err != nil {
		panic(err)
	}
	return r
}

// RulesFromSchema converts a serialized or decoded schema (ToSchema,
// DecodeSchema) to validation rules.
func RulesFromSchema(s *Schema) (validation.RuleList, error) {
	c := &converter{}
	rs := newRuleSet()
	if err := c.properties(s, "", false, rs); err != nil {
		return nil, err
	}
	return rs.list(), nil
}

// RulesFromMap converts a schema held in plain maps (properties in sorted
// order) to validation rules.
func RulesFromMap(m map[string]any) (validation.RuleList, error) {
	s, _ := toSchema(m).(*Schema)
	return RulesFromSchema(s)
}

// ruleSet keeps attributes in insertion order; add follows PHP's
// $rules += [...] (the first rules for an attribute win).
type ruleSet struct {
	keys  []string
	rules map[string][]any
}

func newRuleSet() *ruleSet { return &ruleSet{rules: map[string][]any{}} }

func (r *ruleSet) add(attr string, rules []any) {
	if _, ok := r.rules[attr]; ok {
		return
	}
	r.keys = append(r.keys, attr)
	r.rules[attr] = rules
}

func (r *ruleSet) appendTo(attr string, rule any) {
	if _, ok := r.rules[attr]; !ok {
		r.keys = append(r.keys, attr)
	}
	r.rules[attr] = append(r.rules[attr], rule)
}

func (r *ruleSet) merge(o *ruleSet) {
	for _, k := range o.keys {
		r.add(k, o.rules[k])
	}
}

func (r *ruleSet) list() validation.RuleList {
	out := make(validation.RuleList, len(r.keys))
	for i, k := range r.keys {
		out[i] = validation.Field{Attribute: k, Rules: r.rules[k]}
	}
	return out
}

type converter struct{ nodes int }

func (c *converter) properties(s *Schema, prefix string, nested bool, rs *ruleSet) error {
	if s == nil {
		return nil
	}
	required := map[string]bool{}
	if list, ok := s.vals["required"].([]any); ok {
		for _, r := range list {
			required[stringValue(r)] = true
		}
	}
	props, _ := s.vals["properties"].(*Schema)
	for _, name := range props.Keys() {
		if strings.Contains(name, ".") {
			return invalid("the property name [%s] contains a dot, which a validation attribute cannot express", name)
		}
		attr := name
		if nested {
			attr = prefix + "." + name
		}
		p, ok := props.vals[name].(*Schema)
		if !ok {
			return invalid("unable to represent the schema for property [%s]; boolean schemas are not supported", name)
		}
		sub := newRuleSet()
		if err := c.rules(p, attr, required[name], nested, sub); err != nil {
			return err
		}
		rs.merge(sub)
	}
	return nil
}

func (c *converter) rules(s *Schema, attr string, required, nested bool, rs *ruleSet) error {
	c.nodes++
	if c.nodes > MaxNodes {
		return invalid("the JSON Schema is too large to convert to validation rules; it expands beyond [%d] fragments", MaxNodes)
	}
	rules := presenceRules(s, required, nested)
	if raw, ok := get(s, "anyOf"); ok {
		branches, _ := raw.([]any)
		m, err := c.anyOf(branches)
		if err != nil {
			return err
		}
		rules = append(rules, m)
		rs.add(attr, append(rules, enumRules(s)...))
		return nil
	}
	types := typesOf(s)
	if len(types) > 1 {
		branches := make([]any, len(types))
		for i, t := range types {
			branches[i] = s.Clone().Set("type", t)
		}
		m, err := c.anyOf(branches)
		if err != nil {
			return err
		}
		rs.add(attr, append(rules, m))
		return nil
	}
	typ := ""
	if len(types) == 1 {
		typ = types[0]
	}
	tr, err := typeRules(typ, s)
	if err != nil {
		return err
	}
	rs.add(attr, append(rules, tr...))
	return c.nested(typ, s, attr, rs)
}

func presenceRules(s *Schema, required, nested bool) []any {
	nullable := isNullable(s)
	switch {
	case required && !nested:
		if nullable {
			return []any{"present", "nullable", rejectEmptyString{}}
		}
		return []any{"required"}
	case nullable:
		return []any{"sometimes", "nullable", rejectEmptyString{}}
	case required:
		return []any{"sometimes", "filled"}
	}
	return []any{"sometimes", rejectEmptyString{}}
}

func (c *converter) nested(typ string, s *Schema, attr string, rs *ruleSet) error {
	switch typ {
	case "object":
		return c.properties(s, attr, true, rs)
	case "array":
	default:
		return nil
	}
	if items, ok := get(s, "items"); ok {
		is, ok := items.(*Schema)
		if !ok {
			return invalid(`tuple and boolean JSON Schema "items" are not supported`)
		}
		if err := c.rules(is, attr+".*", false, false, rs); err != nil {
			return err
		}
	}
	if v, ok := get(s, "uniqueItems"); ok && truthy(v) {
		rs.appendTo(attr+".*", "distinct:strict")
	}
	return nil
}

func typeRules(typ string, s *Schema) ([]any, error) {
	var rules []any
	switch typ {
	case "string":
		rules = append([]any{"string"}, stringRules(s)...)
	case "integer":
		rules = append([]any{"integer"}, numberRules(s)...)
	case "number":
		rules = append([]any{"numeric"}, numberRules(s)...)
	case "boolean":
		rules = []any{"boolean"}
	case "array":
		rules = append([]any{"list"}, bounds(s, "minItems", "maxItems")...)
		if v, ok := get(s, "uniqueItems"); ok && truthy(v) {
			rules = append(rules, distinctArrayItems{})
		}
	case "object":
		rules = objectRules(s)
	}
	return append(rules, enumRules(s)...), nil
}

func stringRules(s *Schema) []any {
	rules := bounds(s, "minLength", "maxLength")
	if v, ok := get(s, "pattern"); ok {
		rules = append(rules, "regex:/"+escapeDelimiter(stringValue(v))+"/u")
	}
	f, _ := get(s, "format")
	switch f {
	case "email":
		rules = append(rules, "email")
	case "uri", "url":
		rules = append(rules, "url")
	case "uuid":
		rules = append(rules, "uuid")
	case "date":
		rules = append(rules, "date_format:Y-m-d")
	case "date-time":
		rules = append(rules, `regex:/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/i`, "date")
	}
	return rules
}

func numberRules(s *Schema) []any {
	rules := bounds(s, "minimum", "maximum")
	if v, ok := get(s, "exclusiveMinimum"); ok {
		if _, _, num := number(v); num {
			rules = append(rules, "gt:"+numberString(v))
		}
	}
	if v, ok := get(s, "exclusiveMaximum"); ok {
		if _, _, num := number(v); num {
			rules = append(rules, "lt:"+numberString(v))
		}
	}
	if v, ok := get(s, "multipleOf"); ok {
		rules = append(rules, "multiple_of:"+numberString(v))
	}
	return rules
}

func objectRules(s *Schema) []any {
	rules := []any{"array"}
	if v, _ := s.Get("additionalProperties"); v == false {
		props, _ := s.vals["properties"].(*Schema)
		if props.Len() == 0 {
			rules = []any{"array", "max:0"}
		} else {
			rules = []any{"array:" + parameters(props.Keys())}
		}
	}
	if list, ok := s.vals["required"].([]any); ok && len(list) > 0 {
		keys := make([]string, len(list))
		for i, k := range list {
			keys[i] = stringValue(k)
		}
		rules = append(rules, "required_array_keys:"+parameters(keys))
	}
	return rules
}

func enumRules(s *Schema) []any {
	raw, ok := get(s, "enum")
	if !ok {
		return nil
	}
	values, _ := raw.([]any)
	if slices.ContainsFunc(values, isArrayValue) {
		return []any{matchesEnum{values}}
	}
	return []any{rule.In(values...)}
}

func isArrayValue(v any) bool {
	switch v.(type) {
	case []any, *Schema, map[string]any:
		return true
	}
	return false
}

func (c *converter) anyOf(branches []any) (*matchesAnyOf, error) {
	m := &matchesAnyOf{}
	for _, b := range branches {
		bs, ok := b.(*Schema)
		if !ok {
			return nil, invalid("unable to represent the schema for an anyOf branch; boolean schemas are not supported")
		}
		if bs.vals["type"] == "null" {
			continue
		}
		rs := newRuleSet()
		if err := c.rules(bs, "value", true, false, rs); err != nil {
			return nil, err
		}
		set, err := rs.list().Compile()
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		m.branches = append(m.branches, set)
	}
	return m, nil
}

func bounds(s *Schema, minKey, maxKey string) []any {
	var rules []any
	if v, ok := get(s, minKey); ok {
		rules = append(rules, "min:"+numberString(v))
	}
	if v, ok := get(s, maxKey); ok {
		rules = append(rules, "max:"+numberString(v))
	}
	return rules
}

// numberString is PHP's string interpolation of a number.
func numberString(v any) string {
	if f, isInt, ok := number(v); ok && !isInt {
		return strconv.FormatFloat(f, 'G', 14, 64)
	}
	return stringValue(v)
}

func typesOf(s *Schema) []string {
	var out []string
	switch t := s.vals["type"].(type) {
	case string:
		if t != "null" {
			out = append(out, t)
		}
	case []any:
		for _, v := range t {
			if n, ok := v.(string); ok && n != "null" {
				out = append(out, n)
			}
		}
	}
	return out
}

func isNullable(s *Schema) bool {
	switch t := s.vals["type"].(type) {
	case string:
		if t == "null" {
			return true
		}
	case []any:
		if slices.Contains(t, any("null")) {
			return true
		}
	}
	if list, ok := s.vals["anyOf"].([]any); ok {
		for _, b := range list {
			if bs, ok := b.(*Schema); ok && bs.vals["type"] == "null" {
				return true
			}
		}
	}
	return false
}

// parameters quotes rule parameters, doubling embedded quotes.
func parameters(values []string) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	}
	return strings.Join(parts, ",")
}

// escapeDelimiter escapes each "/" not already escaped (preceded by an odd
// number of backslashes), so the pattern fits between / delimiters.
func escapeDelimiter(p string) string {
	var b strings.Builder
	backslashes := 0
	for _, r := range p {
		if r == '/' && backslashes%2 == 0 {
			b.WriteByte('\\')
		}
		if r == '\\' {
			backslashes++
		} else {
			backslashes = 0
		}
		b.WriteRune(r)
	}
	return b.String()
}

// rejectEmptyString fails an empty string, even on an optional attribute:
// the source's RejectEmptyString (an implicit rule).
type rejectEmptyString struct{}

func (rejectEmptyString) RuleName() string { return "filled" }
func (rejectEmptyString) Implicit() bool   { return true }
func (rejectEmptyString) Validate(v *validation.Value) error {
	if s, ok := v.Value.(string); ok && s == "" {
		return validation.Failures{{Rule: "filled"}}
	}
	return nil
}

// distinctArrayItems fails when two array (or object) items are equal,
// comparing objects regardless of key order: the source's
// DistinctArrayItems. Scalar items are left to distinct:strict.
type distinctArrayItems struct{}

func (distinctArrayItems) RuleName() string { return "distinct" }
func (distinctArrayItems) Validate(v *validation.Value) error {
	items, _ := v.Value.([]any)
	seen := map[string]bool{}
	for _, item := range items {
		if !isArrayValue(item) {
			continue
		}
		k := canonical(item)
		if seen[k] {
			return validation.Failures{{Rule: "distinct"}}
		}
		seen[k] = true
	}
	return nil
}

// matchesEnum compares a value with an enum holding arrays: scalars
// strictly, arrays structurally (object keys in any order). The source's
// MatchesEnum.
type matchesEnum struct{ values []any }

func (matchesEnum) RuleName() string { return "in" }
func (m matchesEnum) Validate(v *validation.Value) error {
	want := canonical(v.Value)
	array := isArrayValue(v.Value)
	for _, allowed := range m.values {
		if isArrayValue(allowed) == array && canonical(allowed) == want {
			return nil
		}
	}
	return validation.Failures{{Rule: "in"}}
}

// matchesAnyOf passes when the value passes any branch's rules (keyed by
// "value"), the source's MatchesAnyOf.
type matchesAnyOf struct{ branches []*validation.Set }

func (*matchesAnyOf) RuleName() string { return "any_of" }
func (m *matchesAnyOf) Validate(v *validation.Value) error {
	data := map[string]any{"value": v.Value}
	for _, set := range m.branches {
		if set.Validate(v.Context(), data).Passes() {
			return nil
		}
	}
	return validation.Failures{{Rule: "any_of"}}
}

// canonical renders a value for strict comparison: types are kept apart
// (1 and "1" differ), numbers compare by value, object keys are sorted
// (the source ksorts associative arrays), list order is kept.
func canonical(v any) string {
	var b strings.Builder
	writeCanonical(&b, v)
	return b.String()
}

func writeCanonical(b *strings.Builder, v any) {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		fmt.Fprintf(b, "b:%t", t)
	case string:
		b.WriteString("s:" + strconv.Quote(t))
	case []any:
		b.WriteByte('[')
		for i, e := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanonical(b, e)
		}
		b.WriteByte(']')
	case *Schema:
		writeCanonical(b, t.ToMap())
	case map[string]any:
		b.WriteByte('{')
		for i, k := range slices.Sorted(maps.Keys(t)) {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.Quote(k) + ":")
			writeCanonical(b, t[k])
		}
		b.WriteByte('}')
	default:
		if f, _, ok := number(t); ok {
			b.WriteString("n:" + strconv.FormatFloat(f, 'g', -1, 64))
			return
		}
		fmt.Fprintf(b, "%T:%v", t, t)
	}
}
