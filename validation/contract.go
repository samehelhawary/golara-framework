package validation

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

// This file is the contract between the validation engine (parser,
// compiled sets, wildcard walker, presence and control rules) and the
// built-in rule implementations. Both sides code against it.

// Value is the attribute being validated, passed to every rule.
type Value struct {
	// Attribute is the concrete dotted key, for example "items.0.name".
	Attribute string
	// Pattern is the rule key it came from, for example "items.*.name".
	Pattern string
	// Value is the attribute's value; nil when it is missing.
	Value any
	// Present reports whether the key exists in the data (even when null).
	Present bool

	ctx   context.Context
	scope scope
	err   error // ReportError outside a run
}

// scope is implemented by the engine; it gives rules access to the rest of
// the validation run.
type scope interface {
	// data returns the whole data under validation.
	data() map[string]any
	// lookup returns the value at a dotted key. Asterisks in key are
	// replaced by the wildcard positions of attr, as the source framework
	// does for dependent rule parameters ("items.*.qty" from "items.3.price"
	// looks up "items.3.qty").
	lookup(attr, key string) (any, bool)
	// hasRule reports whether attr has one of the named rules.
	hasRule(attr string, names ...string) bool
}

// NewValue builds a Value outside the engine, for tests and for rules that
// validate nested values. data may be nil.
func NewValue(ctx context.Context, attribute string, value any, present bool, data map[string]any) *Value {
	return &Value{Attribute: attribute, Pattern: attribute, Value: value, Present: present, ctx: ctx, scope: mapScope(data)}
}

// Context returns the validation context (locale, clock, request values).
func (v *Value) Context() context.Context {
	if v.ctx == nil {
		return context.Background()
	}
	return v.ctx
}

// Data returns all the data under validation.
func (v *Value) Data() map[string]any {
	if v.scope == nil {
		return nil
	}
	return v.scope.data()
}

// Lookup returns the value of another attribute. Asterisks in key take the
// wildcard positions of this attribute.
func (v *Value) Lookup(key string) (any, bool) {
	if v.scope == nil {
		return nil, false
	}
	return v.scope.lookup(v.Attribute, key)
}

// HasRule reports whether this attribute has one of the named rules, for
// rules whose behaviour depends on others (size rules check numeric,
// integer and array).
func (v *Value) HasRule(names ...string) bool {
	if v.scope == nil {
		return false
	}
	return v.scope.hasRule(v.Attribute, names...)
}

// OtherHasRule reports whether another attribute has one of the named rules.
func (v *Value) OtherHasRule(attribute string, names ...string) bool {
	if v.scope == nil {
		return false
	}
	return v.scope.hasRule(attribute, names...)
}

// Params are a rule's arguments as written ("min:3" has Args ["3"]) plus
// the state its Prepare function built once at compile time.
type Params struct {
	Args  []string
	State any
}

// StringRuleFunc checks a rule named in a rule string ("min:3"), with the
// string's arguments in p.Args. It returns true when the value passes.
// Extend and ExtendImplicit register one; RuleFn is a closure used as a
// Rule value instead.
type StringRuleFunc func(v *Value, p *Params) bool

// RuleFunc is StringRuleFunc.
//
// Deprecated: use StringRuleFunc. RuleFunc will be removed in 1.0.
type RuleFunc = StringRuleFunc

// ruleDef describes a built-in (string) rule.
type ruleDef struct {
	// Name is the snake_case rule name, for example "required_if".
	Name string
	// Fn checks the value.
	Fn StringRuleFunc
	// Implicit rules run even when the attribute is missing or empty
	// (required, accepted, present, ...).
	Implicit bool
	// Dependent rules take other attribute names as arguments; asterisks in
	// them are replaced by the attribute's wildcard positions.
	Dependent bool
	// Size rules have per-type messages (validation.min.string,
	// validation.min.numeric, ...).
	Size bool
	// MinArgs is the number of arguments the rule requires. MaxArgs bounds
	// them; -1 means no limit.
	MinArgs, MaxArgs int
	// Prepare, when set, validates the arguments and builds Params.State
	// once at compile time (compiled regexps, parsed dates, sets).
	Prepare func(args []string) (any, error)
}

var (
	registryMu sync.RWMutex
	registry   = map[string]*ruleDef{}
)

// registerRule adds a built-in rule. It is the equivalent of the source
// framework's Validator::extend (and extendImplicit with Implicit set).
// Registering a name twice panics: rules are registered at init.
func registerRule(def ruleDef) {
	if def.Name == "" || def.Fn == nil {
		panic("validation: registerRule needs a name and a function")
	}
	name := normalizeRuleName(def.Name)
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, dup := registry[name]; dup {
		panic(fmt.Sprintf("validation: rule %q registered twice", name))
	}
	d := def
	d.Name = name
	registry[name] = &d
}

// Extend registers a custom string rule, the source framework's
// Validator::extend. fn returns true when the value passes.
func Extend(name string, fn StringRuleFunc) {
	registerRule(ruleDef{Name: name, Fn: fn, MaxArgs: -1})
}

// ExtendImplicit registers a custom rule that also runs for missing or
// empty values, the source framework's Validator::extendImplicit.
func ExtendImplicit(name string, fn StringRuleFunc) {
	registerRule(ruleDef{Name: name, Fn: fn, MaxArgs: -1, Implicit: true})
}

// lookupRule returns a registered rule.
func lookupRule(name string) (*ruleDef, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	d, ok := registry[normalizeRuleName(name)]
	return d, ok
}

// normalizeRuleName returns the canonical snake_case name: "RequiredIf",
// "required_if" and "requiredIf" all give "required_if", as the source
// framework's parser accepts studly and snake names.
func normalizeRuleName(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for i, r := range name {
		if r >= 'A' && r <= 'Z' {
			if i > 0 && name[i-1] != '_' {
				b.WriteByte('_')
			}
			b.WriteRune(r + ('a' - 'A'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Failure is one failed rule on one attribute. Messages are built from it
// (slice 5): the key is "validation.<Rule>" (with a type suffix for size
// rules), the replacements come from Args.
type Failure struct {
	// Rule is the snake_case rule name, or the custom rule's name.
	Rule string
	// Args are the rule's arguments.
	Args []string
	// Message is set by custom rules that return their own message.
	Message string
	// SizeType is "numeric", "file", "array" or "string" for size rules.
	SizeType string
}

// Rule is a custom rule object, the source framework's ValidationRule. A
// nil error passes; the error's message is the validation message (it may
// be a translation key).
type Rule interface {
	Validate(v *Value) error
}

// ImplicitRule is a Rule that runs even when the attribute is missing or
// empty.
type ImplicitRule interface {
	Rule
	Implicit() bool
}

// RuleFn adapts a closure to Rule.
type RuleFn func(v *Value) error

// Validate calls fn.
func (fn RuleFn) Validate(v *Value) error { return fn(v) }

// mapScope is a scope over plain data, without rule information.
type mapScope map[string]any

func (m mapScope) data() map[string]any { return m }

func (m mapScope) lookup(_, key string) (any, bool) { return Get(m, key) }

func (mapScope) hasRule(string, ...string) bool { return false }

// Get returns the value at a dotted key in JSON-like data (maps with string
// keys and slices, as decoded request input is).
func Get(data map[string]any, key string) (any, bool) {
	var cur any = data
	for part := range strings.SplitSeq(key, ".") {
		switch t := cur.(type) {
		case map[string]any:
			v, ok := t[part]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			i, ok := index(part, len(t))
			if !ok {
				return nil, false
			}
			cur = t[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

func index(s string, n int) (int, bool) {
	if s == "" || len(s) > 9 {
		return 0, false
	}
	i := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		i = i*10 + int(r-'0')
	}
	return i, i < n
}
