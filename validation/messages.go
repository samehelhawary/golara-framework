package validation

import (
	"slices"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/support/arr"
	"github.com/samehelhawary/golara-framework/support/messagebag"
	"github.com/samehelhawary/golara-framework/support/number"
	"github.com/samehelhawary/golara-framework/support/str"
	"github.com/samehelhawary/golara-framework/translation"
)

// This file turns failures into messages, the source framework's
// FormatsMessages: message lookup (inline, custom translations, size
// variants, the validation.* lines) and the :attribute, :input, :index and
// :position placeholders. Rule placeholders are in replacers.go.

// WithValues sets display names for values, used by :input, :value and
// :values, the source framework's $customValues: attribute → value → name.
func WithValues(m map[string]map[string]string) Option {
	return func(o *options) { o.values = m }
}

// formatter caches what message formatting looks up more than once per
// run.
type formatter struct {
	bag *messagebag.Bag
	tr  *translation.Translator

	customLoaded bool
	custom       []dotLine // validation.custom, flattened
	attrsLoaded  bool
	attrs        []dotLine // validation.attributes, flattened
	inline       []string  // keys of the inline messages, sorted
	inlineAttrs  []string  // keys of the inline attribute names, sorted
}

type dotLine struct{ key, line string }

var defaultTranslator = sync.OnceValue(func() *translation.Translator {
	return translation.MustNew(translation.NewFileLoader(translation.DefaultLang), "en")
})

func (r *Result) formatter() *formatter {
	if r.msgs == nil {
		tr := r.opts.translator
		if tr == nil {
			tr = translation.Default()
		}
		if tr == nil {
			tr = defaultTranslator()
		}
		r.msgs = &formatter{tr: tr, inline: sortedStringKeys(r.opts.messages), inlineAttrs: sortedStringKeys(r.opts.attributes)}
	}
	return r.msgs
}

func sortedStringKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Errors is Bag.
//
// Deprecated: use Bag; Error.Errors returns a map, which Messages gives on
// both types. Errors will be removed in 1.0.
func (r *Result) Errors() *messagebag.Bag { return r.Bag() }

// Bag returns the messages of the failures as a bag, in failure order,
// the source framework's errors(). It is built once; failures added later
// are added to it.
func (r *Result) Bag() *messagebag.Bag {
	f := r.formatter()
	if f.bag == nil {
		bag := messagebag.New()
		for _, attr := range r.failOrder {
			for _, fl := range r.failures[attr] {
				bag.Add(attr, r.formatFailure(attr, fl))
			}
		}
		f.bag = bag
	}
	return f.bag
}

// Messages returns attribute → messages, the source framework's
// errors()->messages().
func (r *Result) Messages() map[string][]string { return r.Bag().Messages() }

// formatFailure returns the message of one failure, the source framework's
// addFailure and validateUsingCustomRule message handling.
func (r *Result) formatFailure(attr string, fl Failure) string {
	if fl.Message != "" {
		msg := fl.Message
		if inline, ok := r.inlineMessage(attr, fl.Rule, ""); ok {
			msg = inline
		}
		return r.makeReplacements(msg, attr, "", nil)
	}
	return r.makeReplacements(r.message(attr, fl.Rule), attr, fl.Rule, fl.Args)
}

// message finds the message line for a failed rule, the source framework's
// getMessage.
func (r *Result) message(attr, rule string) string {
	size := isSizeRule(rule)
	typ := ""
	if size {
		typ = r.attributeType(attr)
	}
	if inline, ok := r.inlineMessage(attr, rule, typ); ok {
		return inline
	}
	customKey := "validation.custom." + attr + "." + rule
	keys := []string{customKey}
	if size {
		keys = []string{customKey + "." + typ, customKey}
	}
	if msg, ok := r.customMessage(keys); ok {
		return msg
	}
	tr := r.formatter().tr
	if size {
		return tr.Get(r.context(), "validation."+rule+"."+typ, nil)
	}
	return tr.Get(r.context(), "validation."+rule, nil)
}

var sizeRules = []string{"size", "between", "min", "max", "gt", "lt", "gte", "lte"}

func isSizeRule(rule string) bool { return slices.Contains(sizeRules, rule) }

// attributeType is the kind of value size messages speak of, the source
// framework's getAttributeType: it follows the rules, not the value.
func (r *Result) attributeType(attr string) string {
	switch {
	case r.hasRule(attr, numericRules...):
		return "numeric"
	case r.hasRule(attr, "array", "list"):
		return "array"
	}
	if v, _ := Get(r.cur, attr); isUploadedFile(v) {
		return "file"
	}
	return "string"
}

// inlineMessage looks up a message given with WithMessages, the source
// framework's getInlineMessage and getFromLocalArray. Size rules also try
// "attribute.rule.type" and "rule.type" first, the flat form of the
// source's nested ['max' => ['string' => ...]].
func (r *Result) inlineMessage(attr, rule, typ string) (string, bool) {
	src := r.opts.messages
	if len(src) == 0 {
		return "", false
	}
	var keys []string
	if typ != "" {
		keys = append(keys, attr+"."+rule+"."+typ, rule+"."+typ)
	}
	keys = append(keys, attr+"."+rule, rule, attr)
	inline := r.formatter().inline
	for _, key := range keys {
		for _, sk := range inline {
			if strings.Contains(sk, "*") {
				if matchSegments(sk, key) {
					return src[sk], true
				}
				continue
			}
			if sk == key {
				return src[sk], true
			}
		}
	}
	return "", false
}

// matchSegments matches key against a pattern whose "*" stands for one
// dotted segment ([^.]*), as the source framework's custom message and
// attribute patterns do.
func matchSegments(pattern, key string) bool {
	i := strings.IndexByte(pattern, '*')
	if i < 0 {
		return pattern == key
	}
	if !strings.HasPrefix(key, pattern[:i]) {
		return false
	}
	key, pattern = key[i:], pattern[i+1:]
	// "*" takes any run that lets the rest match; it never crosses a dot.
	end := strings.IndexByte(key, '.')
	if end < 0 {
		end = len(key)
	}
	for j := 0; j <= end; j++ {
		if matchSegments(pattern, key[j:]) {
			return true
		}
	}
	return false
}

// customMessage looks up validation.custom lines, the source framework's
// getCustomMessageFromTranslator.
func (r *Result) customMessage(keys []string) (string, bool) {
	f := r.formatter()
	for _, key := range keys {
		if msg := f.tr.Get(r.context(), key, nil); msg != key {
			return msg, true
		}
		search := strings.TrimPrefix(key, "validation.custom.")
		for _, l := range r.customLines() {
			if l.key == search || (strings.Contains(l.key, "*") && str.Is(l.key, search)) {
				return l.line, true
			}
		}
	}
	return "", false
}

func (r *Result) customLines() []dotLine {
	f := r.formatter()
	if !f.customLoaded {
		f.custom = r.dotLines("validation.custom")
		f.customLoaded = true
	}
	return f.custom
}

func (r *Result) attributeLines() []dotLine {
	f := r.formatter()
	if !f.attrsLoaded {
		f.attrs = r.dotLines("validation.attributes")
		f.attrsLoaded = true
	}
	return f.attrs
}

// dotLines flattens an array translation line, keys sorted.
func (r *Result) dotLines(key string) []dotLine {
	v := r.formatter().tr.GetAny(r.context(), key, nil)
	if _, ok := v.(map[string]any); !ok {
		return nil
	}
	flat := arr.Dot(v)
	out := make([]dotLine, 0, len(flat))
	for k, line := range flat {
		if s, ok := line.(string); ok {
			out = append(out, dotLine{k, s})
		}
	}
	slices.SortFunc(out, func(a, b dotLine) int { return strings.Compare(a.key, b.key) })
	return out
}

// DisplayableAttribute returns the name :attribute shows for attr, the
// source framework's getDisplayableAttribute: a WithAttributes name, a
// validation.attributes line, the concrete key of a wildcard attribute, or
// the key with underscores as spaces.
func (r *Result) DisplayableAttribute(attr string) string {
	primary := attr
	if st, ok := r.index[attr]; ok && st.pattern != attr {
		primary = st.pattern
	}
	names := []string{attr}
	if primary != attr {
		names = append(names, primary)
	}
	for _, name := range names {
		if s, ok := r.inlineAttribute(name); ok && s != "" {
			return s
		}
		if s, ok := lookupDotLines(r.attributeLines(), name); ok && s != "" {
			return s
		}
	}
	if primary != attr {
		return attr
	}
	return strings.ReplaceAll(str.Snake(attr), "_", " ")
}

func (r *Result) inlineAttribute(name string) (string, bool) {
	src := r.opts.attributes
	if s, ok := src[name]; ok {
		return s, true
	}
	for _, k := range r.formatter().inlineAttrs {
		if strings.Contains(k, "*") && matchSegments(k, name) {
			return src[k], true
		}
	}
	return "", false
}

func lookupDotLines(lines []dotLine, name string) (string, bool) {
	for _, l := range lines {
		if l.key == name {
			return l.line, true
		}
	}
	for _, l := range lines {
		if strings.Contains(l.key, "*") && matchSegments(l.key, name) {
			return l.line, true
		}
	}
	return "", false
}

// DisplayableValue returns the name :input and :values show for a value,
// the source framework's getDisplayableValue.
func (r *Result) DisplayableValue(attr string, value any) string {
	if isArray(value) {
		return "array"
	}
	if names, ok := r.opts.values[attr]; ok {
		if s, ok := names[phpString(value)]; ok {
			return s
		}
	}
	key := "validation.values." + attr + "." + phpString(value)
	if line := r.formatter().tr.Get(r.context(), key, nil); line != key {
		return line
	}
	switch t := value.(type) {
	case bool:
		if t {
			return "true"
		}
		return "false"
	case nil:
		return "empty"
	}
	return phpString(value)
}

func (r *Result) attributeList(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = r.DisplayableAttribute(n)
	}
	return out
}

// makeReplacements fills the placeholders of a message, the source
// framework's makeReplacements. The attribute name and input are swapped
// for tokens first so placeholders inside them are not replaced again.
func (r *Result) makeReplacements(msg, attr, rule string, args []string) string {
	display := r.DisplayableAttribute(attr)
	display = replaceOrdinalPosition(replacePosition(replaceIndex(display, attr), attr), attr)

	values := []string{display, str.Upper(display), str.Ucfirst(display)}
	placeholders := []string{":attribute", ":ATTRIBUTE", ":Attribute"}
	if strings.Contains(msg, ":input") {
		placeholders = append(placeholders, ":input")
		values = append(values, r.inputPlaceholder(attr))
	}
	tokens := make([]string, 0, 2*len(placeholders))
	restore := make([]string, 0, 2*len(placeholders))
	for i, p := range placeholders {
		tok := "\x00golara" + string(rune('0'+i)) + "\x00"
		tokens = append(tokens, p, tok)
		restore = append(restore, tok, values[i])
	}
	msg = strtr(msg, tokens...)
	msg = replaceOrdinalPosition(replacePosition(replaceIndex(msg, attr), attr), attr)

	if fn, ok := replacerFor(rule); ok {
		return fn(strtr(msg, restore...), attr, rule, args, r)
	}
	if fn, ok := builtinReplacers[rule]; ok {
		msg = fn(r, msg, attr, args)
	}
	return strtr(msg, restore...)
}

// inputPlaceholder is the value :input shows, the source framework's
// replaceInputPlaceholder; non-scalar values keep the placeholder.
func (r *Result) inputPlaceholder(attr string) string {
	v, _ := Get(r.cur, attr)
	if v == nil || isScalar(v) {
		return r.DisplayableValue(attr, v)
	}
	return ":input"
}

func replaceIndex(msg, attr string) string { return replaceIndexOrPosition(msg, attr, "index", nil) }

func replacePosition(msg, attr string) string {
	return replaceIndexOrPosition(msg, attr, "position", func(n int) string { return itoa(n + 1) })
}

func replaceOrdinalPosition(msg, attr string) string {
	return replaceIndexOrPosition(msg, attr, "ordinal-position", func(n int) string { return number.Ordinal(n + 1) })
}

// replaceIndexOrPosition replaces :index (the first numeric segment) and
// :first-index, :second-index, ... (each numeric segment), ignoring case,
// the source framework's replaceIndexOrPositionPlaceholder.
func replaceIndexOrPosition(msg, attr, placeholder string, modifier func(int) string) string {
	lower := strings.ToLower(msg)
	if !strings.Contains(lower, ":"+placeholder) && !strings.Contains(lower, "-"+placeholder) {
		return msg
	}
	if modifier == nil {
		modifier = itoa
	}
	n := 1
	for seg := range strings.SplitSeq(attr, ".") {
		if !isNumericString(seg) {
			continue
		}
		v := modifier(phpInt(seg))
		if n == 1 {
			msg = replaceFold(msg, ":"+placeholder, v)
		}
		msg = replaceFold(msg, ":"+indexWord(n)+"-"+placeholder, v)
		n++
	}
	return msg
}

var indexWords = []string{"first", "second", "third", "fourth", "fifth", "sixth", "seventh", "eighth", "ninth", "tenth"}

func indexWord(n int) string {
	if n >= 1 && n <= len(indexWords) {
		return indexWords[n-1]
	}
	return "other"
}

// phpInt converts a numeric segment as (int) does.
func phpInt(s string) int {
	n, ok := parseNumber(strings.TrimSpace(s))
	if !ok {
		return 0
	}
	if n.IsInt() {
		return int(n.Num().Int64())
	}
	f, _ := n.Float64()
	return int(f)
}

func itoa(n int) string { return formatInt(int64(n)) }

// replaceFold replaces every match of old ignoring ASCII case, as
// str_ireplace does.
func replaceFold(s, old, repl string) string {
	if old == "" {
		return s
	}
	lowerOld := strings.ToLower(old)
	var b strings.Builder
	for {
		i := strings.Index(strings.ToLower(s), lowerOld)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteString(repl)
		s = s[i+len(old):]
	}
}

// strtr replaces old/new pairs in one pass, longest match first, as PHP's
// strtr with an array does.
func strtr(s string, pairs ...string) string {
	var firsts [8]byte
	nf := 0
	matched := false
	for i := 0; i+1 < len(pairs); i += 2 {
		old := pairs[i]
		if old == "" || !strings.Contains(s, old) {
			continue
		}
		matched = true
		if nf < len(firsts) && !slices.Contains(firsts[:nf], old[0]) {
			firsts[nf] = old[0]
			nf++
		} else if nf == len(firsts) {
			nf = -1 // too many: check every position
			break
		}
	}
	if !matched {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if nf > 0 && !slices.Contains(firsts[:nf], s[i]) {
			j := i + 1
			for j < len(s) && !slices.Contains(firsts[:nf], s[j]) {
				j++
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		best := -1
		for k := 0; k+1 < len(pairs); k += 2 {
			old := pairs[k]
			if old != "" && strings.HasPrefix(s[i:], old) && (best < 0 || len(old) > len(pairs[best])) {
				best = k
			}
		}
		if best < 0 {
			b.WriteByte(s[i])
			i++
			continue
		}
		b.WriteString(pairs[best+1])
		i += len(pairs[best])
	}
	return b.String()
}
