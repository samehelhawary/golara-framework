package validation

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/translation"
)

// sizeTypeOf returns the size type of a value ("numeric", "file", "array" or
// "string") for the messages of size rules. The built-in rules replace it
// from size.go.
var sizeTypeOf = func(v *Value) string { return "string" }

// Option configures a validation run.
type Option func(o *options)

type options struct {
	stopOnFirstFailure bool
	after              []func(r *Result)
	keepUnvalidated    bool
	only               func(attr string) bool

	// Message options (messages.go).
	messages   map[string]string
	attributes map[string]string
	translator *translation.Translator
	errorBag   string
	values     map[string]map[string]string
}

// StopOnFirstFailure stops validating after the first attribute that fails.
func StopOnFirstFailure() Option { return func(o *options) { o.stopOnFirstFailure = true } }

// After registers a hook that runs after the rules, the source framework's
// after(); it may add failures with Result.AddFailure.
func After(fn func(r *Result)) Option {
	return func(o *options) { o.after = append(o.after, fn) }
}

// ExcludeUnvalidatedArrayKeys controls whether Validated drops array keys
// that have no rules of their own (true by default, as in the source
// framework).
func ExcludeUnvalidatedArrayKeys(exclude bool) Option {
	return func(o *options) { o.keepUnvalidated = !exclude }
}

// OnlyAttributes keeps only the concrete attributes for which keep returns
// true, as if the others had no rules (the source framework filters the
// exploded rules this way for precognitive requests).
func OnlyAttributes(keep func(attr string) bool) Option {
	return func(o *options) { o.only = keep }
}

// attrState is one concrete attribute and its rules in a run.
type attrState struct {
	attr    string
	pattern string // the rule key, for example "items.*.name"
	rules   []*compiledRule
	indices []string
	removed bool

	// flags, computed once the rules are final
	bail, sometimes, nullable, implicit bool
}

func (st *attrState) computeFlags() {
	for _, cr := range st.rules {
		switch cr.name {
		case "bail":
			st.bail = true
		case "sometimes":
			st.sometimes = true
		case "nullable":
			st.nullable = true
		}
		if cr.def != nil && cr.def.Implicit {
			st.implicit = true
		}
	}
}

// AttributeFailures are the failures of one attribute.
type AttributeFailures struct {
	Attribute string
	Failures  []Failure
}

// Result is the outcome of a validation run. It is not safe for concurrent
// use.
type Result struct {
	ctx  context.Context
	opts options

	cur    map[string]any // current data; copied before the first exclusion
	copied bool

	attrs []*attrState
	index map[string]*attrState
	pool  []attrState // backing storage for attrs

	failOrder []string
	failures  map[string][]Failure
	failed    map[string]map[string][]string
	excluded  map[string]bool

	// msgs caches the formatted messages (messages.go); failures added
	// after they are built are formatted as they come.
	msgs *formatter

	// distinct caches the sibling index of each distinct pattern and mode,
	// built once per run as the source framework caches distinct values.
	distinct map[string]*distinctIndex

	// ruleErr is the first error a rule reported (presence.go).
	ruleErr error
}

// Validate validates data against the set. data is JSON-like (see FromMap
// and FromRequest); it is never modified.
func (s *Set) Validate(ctx context.Context, data map[string]any, opts ...Option) *Result {
	if data == nil {
		data = map[string]any{}
	}
	r := &Result{ctx: ctx, cur: data, index: make(map[string]*attrState, len(s.fields)), pool: make([]attrState, 0, len(s.fields))}
	for _, o := range opts {
		o(&r.opts)
	}
	r.explode(s.fields)
	r.passes()
	return r
}

// explode builds the concrete attributes and their rules, the source
// framework's ValidationRuleParser::explode. Explicit attributes keep their
// position; wildcard expansions are appended in pattern order.
func (r *Result) explode(fields []compiledField) {
	for i := range fields {
		if !fields[i].wildcard {
			r.state(fields[i].pattern)
		}
	}
	for i := range fields {
		f := &fields[i]
		items := resolve(f.items, r.cur)
		if !f.wildcard {
			st := r.index[f.pattern]
			if f.plain != nil {
				st.rules = f.plain
			} else {
				st.rules = r.explicitRules(f.pattern, items)
			}
			continue
		}
		for _, e := range expand(f.pattern, r.cur) {
			if f.whole != nil && !f.conditional {
				r.mergeNested(e, f.whole)
				continue
			}
			if f.plain != nil {
				r.merge(e, f.pattern, f.plain)
			} else {
				r.merge(e, f.pattern, r.explicitRules(e.key, items))
			}
		}
	}
	if keep := r.opts.only; keep != nil {
		kept := r.attrs[:0]
		for _, st := range r.attrs {
			if keep(st.attr) {
				kept = append(kept, st)
			} else {
				delete(r.index, st.attr)
			}
		}
		r.attrs = kept
	}
	for _, st := range r.attrs {
		st.computeFlags()
	}
}

// state returns the attribute's state, creating it at the end.
func (r *Result) state(attr string) *attrState {
	if st, ok := r.index[attr]; ok {
		return st
	}
	if len(r.pool) == cap(r.pool) {
		// Start a new block; pointers into the old one stay valid.
		r.pool = make([]attrState, 0, max(16, 2*cap(r.pool)))
	}
	r.pool = append(r.pool, attrState{attr: attr, pattern: attr})
	st := &r.pool[len(r.pool)-1]
	r.index[attr] = st
	r.attrs = append(r.attrs, st)
	return st
}

func (r *Result) merge(e expanded, pattern string, rules []*compiledRule) {
	st, existed := r.index[e.key]
	if !existed {
		st = r.state(e.key)
		st.indices = e.indices
		st.pattern = pattern
	} else if st.indices == nil {
		st.indices = e.indices
	}
	if st.rules == nil {
		st.rules = rules // shared and clipped: an append copies
		return
	}
	st.rules = append(st.rules, rules...)
}

// explicitRules turns resolved items into rules for one attribute. A
// ForEach inside a list contributes only the rules it builds for the
// attribute itself.
func (r *Result) explicitRules(attr string, items []item) []*compiledRule {
	out := make([]*compiledRule, 0, len(items))
	for _, it := range items {
		switch {
		case it.rule != nil:
			out = append(out, it.rule)
		case it.nested != nil:
			v, _ := Get(r.cur, attr)
			built := it.nested.fn(v, attr, r.cur)
			if isRuleMap(built) {
				continue // keyed rules name nested attributes; ignored here
			}
			sub := mustCompileValue(built)
			out = append(out, r.explicitRules(attr, resolve(sub, r.cur))...)
		}
	}
	return out
}

// mergeNested runs a ForEach that is an attribute's whole value: its rules
// may name nested attributes relative to the expanded key.
func (r *Result) mergeNested(e expanded, n *NestedRules) {
	v, _ := Get(r.cur, e.key)
	built := n.fn(v, e.key, r.cur)
	if !isRuleMap(built) {
		r.merge(e, e.key, r.explicitRules(e.key, resolve(mustCompileValue(built), r.cur)))
		return
	}
	m := toRuleMap(built)
	for _, k := range slices.Sorted(maps.Keys(m)) {
		attr := e.key + "." + k
		items := resolve(mustCompileValue(m[k]), r.cur)
		if !strings.Contains(attr, "*") {
			r.merge(expanded{key: attr, indices: e.indices}, attr, r.explicitRules(attr, items))
			continue
		}
		for _, sub := range expand(attr, r.cur) {
			r.merge(sub, attr, r.explicitRules(sub.key, items))
		}
	}
}

func isRuleMap(v any) bool {
	switch v.(type) {
	case Rules, map[string]any:
		return true
	}
	return false
}

func toRuleMap(v any) map[string]any {
	if m, ok := v.(Rules); ok {
		return m
	}
	return v.(map[string]any)
}

// mustCompileValue compiles rules built at validation time (ForEach). A bad
// rule there is a programming error, so it panics like MustCompile.
func mustCompileValue(v any) []item {
	items, err := compileValue(v)
	if err != nil {
		panic("validation: ForEach: " + err.Error())
	}
	return items
}

// passes runs the rules, the source framework's Validator::passes.
func (r *Result) passes() {
	// One Value is reused for every attribute; rules must not keep it.
	v := &Value{ctx: r.ctx, scope: r}
	for _, st := range r.attrs {
		if r.shouldBeExcluded(st.attr) {
			r.removeAttribute(st)
			continue
		}
		if r.opts.stopOnFirstFailure && len(r.failOrder) > 0 {
			break
		}
		v.Attribute, v.Pattern = st.attr, st.pattern
		for _, cr := range st.rules {
			r.validateAttribute(st, cr, v)
			if r.shouldBeExcluded(st.attr) {
				break
			}
			if r.shouldStopValidating(st) {
				break
			}
		}
	}
	for _, st := range r.attrs {
		if !st.removed && r.shouldBeExcluded(st.attr) {
			r.removeAttribute(st)
		}
	}
	for _, fn := range r.opts.after {
		fn(r)
	}
}

func (r *Result) validateAttribute(st *attrState, cr *compiledRule, v *Value) {
	v.Value, v.Present = Get(r.cur, st.attr)
	validatable := cr.exclude || r.isValidatable(st, cr, v)
	if !validatable {
		return
	}
	if cr.custom != nil {
		if err := cr.custom.Validate(v); err != nil {
			if fl, ok := err.(Failures); ok { //nolint:errorlint // a rule's own result, never wrapped
				for _, f := range fl {
					r.addFailure(st.attr, f)
				}
				return
			}
			r.addFailure(st.attr, Failure{Rule: cr.label, Message: err.Error()})
		}
		return
	}
	p := &cr.params
	if cr.def.Dependent && len(st.indices) > 0 && anyContains(p.Args, "*") {
		args := make([]string, len(p.Args))
		for i, a := range p.Args {
			args[i] = replaceAsterisks(a, st.indices)
		}
		p = &Params{Args: args, State: p.State}
	}
	if cr.def.Fn(v, p) {
		return
	}
	if cr.exclude {
		r.excludeAttribute(st.attr)
		return
	}
	f := Failure{Rule: cr.name, Args: p.Args}
	if cr.def.Size {
		f.SizeType = sizeTypeOf(v)
	}
	r.addFailure(st.attr, f)
}

func anyContains(ss []string, sub string) bool {
	for _, s := range ss {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// isValidatable is the source framework's Validator::isValidatable.
func (r *Result) isValidatable(st *attrState, cr *compiledRule, v *Value) bool {
	// presentOrRuleIsImplicit
	if s, ok := v.Value.(string); ok && trimPHP(s) == "" {
		if !cr.implicit {
			return false
		}
	} else if !v.Present && !cr.implicit {
		return false
	}
	// passesOptionalCheck
	if st.sometimes && !passesOptional(st.attr, v) {
		return false
	}
	// isNotNullIfMarkedAsNullable
	if !cr.implicit && st.nullable && v.Present && v.Value == nil {
		return false
	}
	// hasNotFailedPreviousRuleIfPresenceRule
	if isPresenceRule(cr) && len(r.failures[st.attr]) > 0 {
		return false
	}
	return true
}

// passesOptional mirrors the source framework's passesOptionalCheck: the
// attribute must be a key of the flattened attribute data or of the
// top-level data. A nested attribute holding a non-empty array is therefore
// neither, and "sometimes" skips it, as in the source.
func passesOptional(attr string, v *Value) bool {
	if !v.Present {
		return false
	}
	if !strings.Contains(attr, ".") {
		return true
	}
	switch t := v.Value.(type) {
	case map[string]any:
		return len(t) == 0
	case []any:
		return len(t) == 0
	}
	return true
}

// shouldStopValidating is the source framework's shouldStopValidating:
// bail stops after any failure, and a failed implicit rule stops the
// attribute's other rules.
func (r *Result) shouldStopValidating(st *attrState) bool {
	if st.bail {
		return len(r.failures[st.attr]) > 0
	}
	failed := r.failed[st.attr]
	if len(failed) == 0 || !st.implicit {
		return false
	}
	for name := range failed {
		if def, ok := LookupRule(name); ok && def.Implicit {
			return true
		}
	}
	return false
}

func (r *Result) addFailure(attr string, f Failure) {
	if r.failures == nil {
		r.failures = map[string][]Failure{}
		r.failed = map[string]map[string][]string{}
	}
	if _, ok := r.failures[attr]; !ok {
		r.failOrder = append(r.failOrder, attr)
	}
	r.failures[attr] = append(r.failures[attr], f)
	if r.failed[attr] == nil {
		r.failed[attr] = map[string][]string{}
	}
	args := f.Args
	if args == nil {
		args = []string{}
	}
	r.failed[attr][f.Rule] = args
	if r.msgs != nil && r.msgs.bag != nil {
		r.msgs.bag.Add(attr, r.formatFailure(attr, f))
	}
}

func (r *Result) excludeAttribute(attr string) {
	if r.excluded == nil {
		r.excluded = map[string]bool{}
	}
	r.excluded[attr] = true
}

// shouldBeExcluded reports whether the attribute or one of its parents was
// excluded.
func (r *Result) shouldBeExcluded(attr string) bool {
	if len(r.excluded) == 0 {
		return false
	}
	for i := 0; i <= len(attr); i++ {
		if (i == len(attr) || attr[i] == '.') && r.excluded[attr[:i]] {
			return true
		}
	}
	return false
}

// removeAttribute drops an excluded attribute from the data and the rules.
func (r *Result) removeAttribute(st *attrState) {
	st.removed = true
	if _, ok := Get(r.cur, st.attr); !ok {
		return
	}
	if !r.copied {
		r.cur = deepCopyMap(r.cur)
		r.copied = true
	}
	forget(r.cur, st.attr)
}

// scope implementation.

func (r *Result) data() map[string]any { return r.cur }

func (r *Result) lookup(attr, key string) (any, bool) {
	if st, ok := r.index[attr]; ok {
		key = replaceAsterisks(key, st.indices)
	}
	return Get(r.cur, key)
}

func (r *Result) hasRule(attr string, names ...string) bool {
	st, ok := r.index[attr]
	if !ok || st.removed {
		return false
	}
	for _, cr := range st.rules {
		if cr.name == "" {
			continue
		}
		for _, n := range names {
			if cr.name == n || (needsNormalizingName(n) && cr.name == normalizeName(n)) {
				return true
			}
		}
	}
	return false
}

// resolveKey replaces the asterisks of a dependent key with the
// attribute's wildcard positions.
func (v *Value) resolveKey(key string) string {
	if r, ok := v.scope.(*Result); ok {
		if st, ok := r.index[v.Attribute]; ok {
			return replaceAsterisks(key, st.indices)
		}
	}
	return key
}

// Fails reports whether any rule failed.
func (r *Result) Fails() bool { return len(r.failOrder) > 0 }

// Passes reports whether every rule passed.
func (r *Result) Passes() bool { return len(r.failOrder) == 0 }

// Failures returns the failures in attribute order: the order of the rules,
// with wildcard expansions after the explicit attributes.
func (r *Result) Failures() []AttributeFailures {
	out := make([]AttributeFailures, 0, len(r.failOrder))
	for _, a := range r.failOrder {
		out = append(out, AttributeFailures{Attribute: a, Failures: slices.Clone(r.failures[a])})
	}
	return out
}

// FailuresFor returns the failures of one attribute.
func (r *Result) FailuresFor(attr string) []Failure { return slices.Clone(r.failures[attr]) }

// FailedRules returns attribute → rule → arguments for the failed rules,
// the source framework's failed().
func (r *Result) FailedRules() map[string]map[string][]string {
	out := make(map[string]map[string][]string, len(r.failed))
	for a, m := range r.failed {
		out[a] = maps.Clone(m)
	}
	return out
}

// AddFailure records a failure, for After hooks. A failing exclude rule
// excludes the attribute instead, as in the source framework.
func (r *Result) AddFailure(attr, rule string, args ...string) {
	rule = normalizeName(rule)
	if isExcludeRule(rule) {
		r.excludeAttribute(attr)
		return
	}
	r.addFailure(attr, Failure{Rule: rule, Args: args})
}

// AddError records a failure with a ready message, for After hooks.
func (r *Result) AddError(attr, message string) {
	r.addFailure(attr, Failure{Rule: "closure", Message: message})
}

// Data returns the data after exclusions.
func (r *Result) Data() map[string]any { return r.cur }

// Validated returns the validated data: the values of the attributes that
// have rules, with excluded attributes removed and the nested structure
// rebuilt, the source framework's validated(). It is meaningful when the
// validation passed.
func (r *Result) Validated() map[string]any {
	var parents map[string]bool
	if !r.opts.keepUnvalidated {
		parents = map[string]bool{}
		for _, st := range r.attrs {
			if st.removed {
				continue
			}
			k := st.attr
			for {
				i := strings.LastIndexByte(k, '.')
				if i < 0 {
					break
				}
				k = k[:i]
				parents[k] = true
			}
		}
	}
	out := map[string]any{}
	for _, st := range r.attrs {
		if st.removed {
			continue
		}
		v, ok := Get(r.cur, st.attr)
		if !ok {
			continue
		}
		if parents != nil && v != nil && parents[st.attr] && (r.hasBareRule(st, "array") || r.hasBareRule(st, "list")) {
			continue
		}
		setPath(out, r.cur, st.attr, v)
	}
	return listify(out, r.cur).(map[string]any)
}

// hasBareRule reports whether the attribute has the rule without arguments,
// as the source framework's in_array('array', $rules) does.
func (r *Result) hasBareRule(st *attrState, name string) bool {
	for _, cr := range st.rules {
		if cr.name == name && len(cr.params.Args) == 0 {
			return true
		}
	}
	return false
}

// Safe returns the validated data as a ValidatedInput.
func (r *Result) Safe() *ValidatedInput { return &ValidatedInput{data: r.Validated()} }

// Valid returns the data without the top-level keys that failed.
func (r *Result) Valid() map[string]any {
	bad := r.failedTopLevel()
	out := make(map[string]any, len(r.cur))
	for k, v := range r.cur {
		if !bad[k] {
			out[k] = v
		}
	}
	return out
}

// Invalid returns the failed attributes' values, nested.
func (r *Result) Invalid() map[string]any {
	out := map[string]any{}
	for _, a := range r.failOrder {
		v, ok := Get(r.cur, a)
		if !ok || isNonEmptyContainer(v) {
			continue
		}
		setPath(out, r.cur, a, v)
	}
	return listify(out, r.cur).(map[string]any)
}

func (r *Result) failedTopLevel() map[string]bool {
	bad := map[string]bool{}
	for _, a := range r.failOrder {
		top, _, _ := strings.Cut(a, ".")
		bad[top] = true
	}
	return bad
}

func isNonEmptyContainer(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		return len(t) > 0
	case []any:
		return len(t) > 0
	}
	return false
}

// setPath sets a dotted key in out, creating maps on the way.
func setPath(out map[string]any, _ map[string]any, key string, v any) {
	segs := strings.Split(key, ".")
	cur := out
	for _, s := range segs[:len(segs)-1] {
		// Descend into a copy, as PHP's Arr::set works on a copy: values
		// already set may be shared with the input data.
		var next map[string]any
		switch t := cur[s].(type) {
		case map[string]any:
			next = maps.Clone(t)
		case []any:
			next = make(map[string]any, len(t))
			for i, e := range t {
				next[strconv.Itoa(i)] = e
			}
		default:
			next = map[string]any{}
		}
		cur[s] = next
		cur = next
	}
	cur[segs[len(segs)-1]] = v
}

// listify turns maps built by setPath back into lists where the source data
// had a list and the keys are 0..n-1, so validated data keeps its shape.
func listify(v any, src any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	if list, isList := src.([]any); isList {
		if out, ok := asList(m, list); ok {
			return out
		}
	}
	for k, child := range m {
		var srcChild any
		switch s := src.(type) {
		case map[string]any:
			srcChild = s[k]
		case []any:
			if n, ok := index(k, len(s)); ok {
				srcChild = s[n]
			}
		}
		m[k] = listify(child, srcChild)
	}
	return m
}

func asList(m map[string]any, src []any) ([]any, bool) {
	out := make([]any, len(m))
	for k, child := range m {
		n, err := strconv.Atoi(k)
		if err != nil || n < 0 || n >= len(m) || strconv.Itoa(n) != k {
			return nil, false
		}
		var srcChild any
		if n < len(src) {
			srcChild = src[n]
		}
		out[n] = listify(child, srcChild)
	}
	return out, true
}

// ValidatedInput is the validated data with helpers, the source framework's
// ValidatedInput (returned by safe()).
type ValidatedInput struct {
	data map[string]any
}

// All returns the validated data.
func (in *ValidatedInput) All() map[string]any { return in.data }

// Get returns a value by dotted key.
func (in *ValidatedInput) Get(key string) (any, bool) { return Get(in.data, key) }

// Has reports whether all the keys are present.
func (in *ValidatedInput) Has(keys ...string) bool {
	for _, k := range keys {
		if _, ok := Get(in.data, k); !ok {
			return false
		}
	}
	return true
}

// Only returns the given dotted keys, nested.
func (in *ValidatedInput) Only(keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := Get(in.data, k); ok {
			setPath(out, nil, k, v)
		}
	}
	return listify(out, in.data).(map[string]any)
}

// Except returns the data without the given dotted keys.
func (in *ValidatedInput) Except(keys ...string) map[string]any {
	out := deepCopyMap(in.data)
	for _, k := range keys {
		forget(out, k)
	}
	return out
}

// Merge returns a new ValidatedInput with the given top-level values added.
func (in *ValidatedInput) Merge(items map[string]any) *ValidatedInput {
	out := maps.Clone(in.data)
	if out == nil {
		out = map[string]any{}
	}
	maps.Copy(out, items)
	return &ValidatedInput{data: out}
}

// deepCopyMap copies JSON-like data.
func deepCopyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = deepCopy(v)
	}
	return out
}

func deepCopy(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return deepCopyMap(t)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = deepCopy(e)
		}
		return out
	}
	return v
}

// forget removes a dotted key from JSON-like data. Removing a list element
// leaves the other indices in place by replacing the list with a map, as a
// PHP array keeps its keys.
func forget(data map[string]any, key string) {
	segs := strings.Split(key, ".")
	var parent any = data
	var setParent func(any)
	for i, s := range segs {
		last := i == len(segs)-1
		switch t := parent.(type) {
		case map[string]any:
			if last {
				delete(t, s)
				return
			}
			child, ok := t[s]
			if !ok {
				return
			}
			k := s
			setParent = func(nv any) { t[k] = nv }
			parent = child
		case []any:
			n, ok := index(s, len(t))
			if !ok {
				return
			}
			if last {
				m := make(map[string]any, len(t)-1)
				for j, e := range t {
					if j != n {
						m[strconv.Itoa(j)] = e
					}
				}
				if n == len(t)-1 {
					setParent(t[:n:n])
				} else {
					setParent(m)
				}
				return
			}
			parent = t[n]
			cur := t
			setParent = func(nv any) { cur[n] = nv }
		default:
			return
		}
	}
}

// trimPHP trims like PHP's trim().
func trimPHP(s string) string { return strings.Trim(s, " \n\r\t\v\x00") }

// needsNormalizingName reports whether a rule name given to HasRule is not
// already in canonical form.
func needsNormalizingName(n string) bool {
	for i := 0; i < len(n); i++ {
		if c := n[i]; (c >= 'A' && c <= 'Z') || c == ' ' {
			return true
		}
	}
	return n == "int" || n == "bool"
}
