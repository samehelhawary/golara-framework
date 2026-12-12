package validation

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Rules maps attributes (dot notation, "*" wildcards) to their rules. A value
// may be:
//
//   - a rule string, "required|string|max:255";
//   - a list ([]any or []string) whose elements are single rules: a rule
//     string (not split on "|", so a regex may contain one), a list form
//     rule ([]string{"in", "a", "b"}), a Rule, a RuleFn, a func(*Value)
//     error, a RuleStrings value, a *Conditional or a *NestedRules;
//   - a Rule, *Conditional (When) or *NestedRules (ForEach).
//
// A Rules map compiles in sorted attribute order, which decides the order of
// failures. Use RuleList for an explicit order.
type Rules map[string]any

// Field is one attribute and its rules in a RuleList.
type Field struct {
	Attribute string
	Rules     any
}

// RuleList is an ordered form of Rules: failures follow its order, as the
// source framework follows the order of its rules array.
type RuleList []Field

// RuleStrings is implemented by fluent rule builders that compile to rule
// strings (validation/rule): each element is one rule, such as "in:a,b".
type RuleStrings interface {
	RuleStrings() []string
}

// Conditional applies rules only when a condition holds, the source
// framework's Rule::when.
type Conditional struct {
	cond      func(data map[string]any) bool
	rules     any
	otherwise any
}

// When returns rules that apply when cond holds, and otherwise (optional)
// when it does not. cond is a bool or a func(data map[string]any) bool,
// evaluated against the data being validated.
func When(cond any, rules any, otherwise ...any) *Conditional {
	c := &Conditional{rules: rules}
	if len(otherwise) > 0 {
		c.otherwise = otherwise[0]
	}
	switch t := cond.(type) {
	case bool:
		c.cond = func(map[string]any) bool { return t }
	case func(map[string]any) bool:
		c.cond = t
	default:
		panic(fmt.Sprintf("validation: When condition must be a bool or func(map[string]any) bool, got %T", cond))
	}
	return c
}

// NestedRules builds rules per value at validation time, the source
// framework's Rule::forEach.
type NestedRules struct {
	fn func(value any, attribute string, data map[string]any) any
}

// ForEach returns rules built by fn for each value the attribute expands to.
// fn returns anything a Rules value may be, or a Rules map whose keys are
// relative to the attribute ("name" for "items.0.name").
func ForEach(fn func(value any, attribute string, data map[string]any) any) *NestedRules {
	return &NestedRules{fn: fn}
}

// compiledRule is a rule resolved against the registry.
type compiledRule struct {
	name     string // snake_case name; "" for custom rules
	def      *ruleDef
	params   Params
	custom   Rule
	label    string // failure name for custom rules
	implicit bool
	exclude  bool
}

// item is one element of a field's rule list.
type item struct {
	rule   *compiledRule
	cond   *Conditional
	yes    []item
	no     []item
	nested *NestedRules
}

type compiledField struct {
	pattern  string
	wildcard bool
	items    []item
	// whole is set when the attribute's value is a single ForEach: on a
	// wildcard attribute, its rules may then name nested attributes.
	whole *NestedRules
	// conditional is true when items contain a Conditional.
	conditional bool
	// plain is the rule list when there are no conditionals or nested
	// rules, built once and shared (clipped) by every run.
	plain []*compiledRule
}

// Set is a compiled rule set. It is immutable and safe for concurrent use.
type Set struct {
	fields []compiledField
}

// Compile parses and checks the rules.
func (r Rules) Compile() (*Set, error) {
	keys := slices.Sorted(maps.Keys(r))
	list := make(RuleList, len(keys))
	for i, k := range keys {
		list[i] = Field{Attribute: k, Rules: r[k]}
	}
	return list.Compile()
}

// MustCompile is Compile that panics on an error, for rule sets declared at
// package level.
func (r Rules) MustCompile() *Set { return mustSet(r.Compile()) }

// Compile parses and checks the rules.
func (l RuleList) Compile() (*Set, error) {
	s := &Set{fields: make([]compiledField, 0, len(l))}
	for _, f := range l {
		cf := compiledField{pattern: f.Attribute, wildcard: strings.Contains(f.Attribute, "*")}
		if n, ok := f.Rules.(*NestedRules); ok {
			cf.whole = n
		}
		items, err := compileValue(f.Rules)
		if err != nil {
			return nil, fmt.Errorf("validation: %s: %w", f.Attribute, err)
		}
		cf.items = items
		cf.conditional = hasConditional(items)
		cf.plain = plainRules(items)
		s.fields = append(s.fields, cf)
	}
	return s, nil
}

// MustCompile is Compile that panics on an error.
func (l RuleList) MustCompile() *Set { return mustSet(l.Compile()) }

func mustSet(s *Set, err error) *Set {
	if err != nil {
		panic(err)
	}
	return s
}

func hasConditional(items []item) bool {
	for _, it := range items {
		if it.cond != nil {
			return true
		}
	}
	return false
}

// compileValue compiles an attribute's rules value.
func compileValue(v any) ([]item, error) {
	switch t := v.(type) {
	case nil:
		return nil, nil
	case string:
		var out []item
		for _, part := range splitRuleString(t) {
			it, err := compileString(part)
			if err != nil {
				return nil, err
			}
			if it != nil {
				out = append(out, *it)
			}
		}
		return out, nil
	case []string:
		out := make([]item, 0, len(t))
		for _, s := range t {
			it, err := compileString(s)
			if err != nil {
				return nil, err
			}
			if it != nil {
				out = append(out, *it)
			}
		}
		return out, nil
	case []any:
		var out []item
		for _, e := range t {
			items, err := compileElement(e)
			if err != nil {
				return nil, err
			}
			out = append(out, items...)
		}
		return out, nil
	}
	return compileElement(v)
}

// compileElement compiles one element of a rule list.
func compileElement(e any) ([]item, error) {
	switch t := e.(type) {
	case nil:
		return nil, nil
	case string:
		it, err := compileString(t)
		if err != nil || it == nil {
			return nil, err
		}
		return []item{*it}, nil
	case []string:
		it, err := compileSpec(parseArrayRule(t))
		if err != nil || it == nil {
			return nil, err
		}
		return []item{*it}, nil
	case []any:
		parts := make([]string, len(t))
		for i, p := range t {
			parts[i] = fmt.Sprint(p)
		}
		it, err := compileSpec(parseArrayRule(parts))
		if err != nil || it == nil {
			return nil, err
		}
		return []item{*it}, nil
	case RuleStrings:
		var out []item
		for _, s := range t.RuleStrings() {
			it, err := compileString(s)
			if err != nil {
				return nil, err
			}
			if it != nil {
				out = append(out, *it)
			}
		}
		return out, nil
	case *Conditional:
		yes, err := compileValue(t.rules)
		if err != nil {
			return nil, err
		}
		no, err := compileValue(t.otherwise)
		if err != nil {
			return nil, err
		}
		return []item{{cond: t, yes: yes, no: no}}, nil
	case *NestedRules:
		return []item{{nested: t}}, nil
	case func(v *Value) error:
		return []item{{rule: customRule(closureRule(t))}}, nil
	case Rule:
		return []item{{rule: customRule(t)}}, nil
	}
	return nil, fmt.Errorf("unsupported rule value %T", e)
}

func customRule(r Rule) *compiledRule {
	cr := &compiledRule{custom: r, label: ruleLabel(r)}
	if ir, ok := r.(ImplicitRule); ok && ir.Implicit() {
		cr.implicit = true
	}
	return cr
}

func compileString(s string) (*item, error) {
	return compileSpec(parseRule(s))
}

// compileSpec resolves a parsed rule against the registry, checks its
// arguments and runs its Prepare function.
func compileSpec(spec ruleSpec) (*item, error) {
	if spec.name == "" {
		return nil, nil
	}
	def, ok := lookupRule(spec.name)
	if !ok {
		return nil, fmt.Errorf("unknown rule %q", spec.name)
	}
	if len(spec.args) < def.MinArgs {
		return nil, fmt.Errorf("rule %q needs at least %d parameter(s)", spec.name, def.MinArgs)
	}
	if def.MaxArgs > 0 && len(spec.args) > def.MaxArgs {
		return nil, fmt.Errorf("rule %q takes at most %d parameter(s)", spec.name, def.MaxArgs)
	}
	cr := &compiledRule{
		name:     def.Name,
		def:      def,
		params:   Params{Args: spec.args},
		implicit: def.Implicit,
		exclude:  isExcludeRule(def.Name),
	}
	if def.Prepare != nil {
		st, err := def.Prepare(spec.args)
		if err != nil {
			return nil, fmt.Errorf("rule %q: %w", spec.name, err)
		}
		cr.params.State = st
	}
	return &item{rule: cr}, nil
}

func isExcludeRule(name string) bool {
	switch name {
	case "exclude", "exclude_if", "exclude_unless", "exclude_with", "exclude_without":
		return true
	}
	return false
}

// resolve flattens conditionals against data into a plain rule list. Nested
// rules are kept as items.
func resolve(items []item, data map[string]any) []item {
	if !hasConditional(items) {
		return items
	}
	out := make([]item, 0, len(items))
	for _, it := range items {
		if it.cond == nil {
			out = append(out, it)
			continue
		}
		if it.cond.cond(data) {
			out = append(out, resolve(it.yes, data)...)
		} else {
			out = append(out, resolve(it.no, data)...)
		}
	}
	return out
}

// plainRules returns the rules of items when they hold only rules.
func plainRules(items []item) []*compiledRule {
	out := make([]*compiledRule, 0, len(items))
	for _, it := range items {
		if it.rule == nil {
			return nil
		}
		out = append(out, it.rule)
	}
	return slices.Clip(out)
}
