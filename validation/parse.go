package validation

import (
	"encoding/csv"
	"fmt"
	"strings"
)

// ruleSpec is one parsed rule before it is resolved against the registry.
type ruleSpec struct {
	name string
	args []string
}

// splitRuleString splits a rule string on "|", as the source framework does
// for string rules. A regex containing "|" must therefore be given in list
// form, where each element is a single rule.
func splitRuleString(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "|")
}

// parseRule parses one rule, "name" or "name:arg1,arg2". The arguments of
// regex and not_regex are kept whole; others are split like a CSV line, so
// quoted arguments may contain commas.
func parseRule(s string) ruleSpec {
	name, params, hasParams := strings.Cut(s, ":")
	spec := ruleSpec{name: normalizeName(name)}
	if !hasParams {
		return spec
	}
	if spec.name == "regex" || spec.name == "not_regex" {
		spec.args = []string{params}
		return spec
	}
	spec.args = parseParameters(params)
	return spec
}

// parseArrayRule parses the list form of a rule: the name followed by its
// arguments, the source framework's ['rule', 'arg', ...].
func parseArrayRule(parts []string) ruleSpec {
	if len(parts) == 0 {
		return ruleSpec{}
	}
	return ruleSpec{name: normalizeName(parts[0]), args: append([]string(nil), parts[1:]...)}
}

// normalizeName normalizes a rule name, mapping the "int" and "bool" aliases
// as the source framework's parser does.
func normalizeName(name string) string {
	n := NormalizeRuleName(name)
	switch n {
	case "int":
		return "integer"
	case "bool":
		return "boolean"
	}
	return n
}

// parseParameters splits rule parameters like PHP's str_getcsv.
func parseParameters(s string) []string {
	if !strings.Contains(s, `"`) {
		return strings.Split(s, ",")
	}
	r := csv.NewReader(strings.NewReader(s))
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	rec, err := r.Read()
	if err != nil || len(rec) == 0 {
		return strings.Split(s, ",")
	}
	return rec
}

// ruleLabel names a custom rule in failures: "closure" for functions, the
// type name otherwise, like the source framework's class name.
func ruleLabel(r Rule) string {
	if n, ok := r.(RuleNamer); ok {
		return n.RuleName()
	}
	switch r.(type) {
	case RuleFn, closureRule:
		return "closure"
	}
	return strings.TrimPrefix(fmt.Sprintf("%T", r), "*")
}

// RuleNamer is implemented by custom rules that name their failures
// (Failure.Rule, and so the message key); others use their Go type name.
type RuleNamer interface {
	RuleName() string
}

// closureRule adapts a plain func(*Value) error.
type closureRule func(v *Value) error

func (fn closureRule) Validate(v *Value) error { return fn(v) }
