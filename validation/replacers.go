package validation

import (
	"context"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/str"
)

// This file fills the rule placeholders of messages (:min, :other,
// :values, ...), the source framework's ReplacesAttributes.

// Replacer fills the placeholders of a rule's message, the source
// framework's Validator::replacer callbacks. It gets the message with
// :attribute and :input already filled.
type Replacer func(message, attribute, rule string, args []string, r *Result) string

var (
	replacersMu sync.RWMutex
	replacers   = map[string]Replacer{}
)

// RegisterReplacer sets the replacer of a rule's message; it runs instead
// of the built-in one. registerRule at init time.
func RegisterReplacer(rule string, fn Replacer) {
	replacersMu.Lock()
	defer replacersMu.Unlock()
	if fn == nil {
		delete(replacers, rule)
		return
	}
	replacers[rule] = fn
}

func replacerFor(rule string) (Replacer, bool) {
	if rule == "" {
		return nil, false
	}
	replacersMu.RLock()
	defer replacersMu.RUnlock()
	fn, ok := replacers[rule]
	return fn, ok
}

type builtinReplacer func(r *Result, msg, attr string, args []string) string

var builtinReplacers map[string]builtinReplacer

func init() {
	acceptedIf := (*Result).replaceAcceptedIf
	other := (*Result).replaceOther
	in := (*Result).replaceIn
	with := (*Result).replaceWith
	unless := (*Result).replaceMissingUnless
	gt := (*Result).replaceGt
	before := (*Result).replaceBefore
	builtinReplacers = map[string]builtinReplacer{
		"accepted_if": acceptedIf, "declined_if": acceptedIf, "missing_if": acceptedIf,
		"present_if": acceptedIf, "required_if": acceptedIf, "prohibited_if": acceptedIf,

		"between":        replaceBetween,
		"digits_between": replaceBetween,
		"date_format":    first(":format"),
		"decimal":        replaceDecimal,
		"digits":         first(":digits"),
		"encoding":       first(":encoding"),
		"min":            first(":min"),
		"min_digits":     first(":min"),
		"max":            first(":max"),
		"max_digits":     first(":max"),
		"size":           first(":size"),
		"multiple_of":    first(":value"),
		"extensions":     joined(":values"),
		"mimetypes":      joined(":values"),
		"mimes":          joined(":values"),

		"different": other, "same": other, "in_array": other,
		"required_if_accepted": other, "required_if_declined": other,
		"prohibited_if_accepted": other, "prohibited_if_declined": other,

		"missing_unless": unless, "present_unless": unless,

		"missing_with": with, "missing_with_all": with, "present_with": with,
		"present_with_all": with, "required_with": with, "required_with_all": with,
		"required_without": with, "required_without_all": with,

		"in": in, "not_in": in, "in_array_keys": in, "required_array_keys": in,
		"ends_with": in, "doesnt_end_with": in, "starts_with": in,
		"doesnt_start_with": in, "doesnt_contain": in,
		"array_keys": (*Result).replaceArrayKeys,

		"gt": gt, "lt": gt, "gte": gt, "lte": gt,

		"required_unless": (*Result).replaceRequiredUnless, "prohibited_unless": (*Result).replaceRequiredUnless,
		"prohibits": (*Result).replaceProhibits,

		"before": before, "before_or_equal": before, "after": before,
		"after_or_equal": before, "date_equals": before,

		"dimensions": replaceDimensions,
	}
}

func arg(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

// first replaces placeholder with the first argument.
func first(placeholder string) builtinReplacer {
	return func(_ *Result, msg, _ string, args []string) string {
		return strings.ReplaceAll(msg, placeholder, arg(args, 0))
	}
}

// joined replaces placeholder with the arguments joined by ", ".
func joined(placeholder string) builtinReplacer {
	return func(_ *Result, msg, _ string, args []string) string {
		return strings.ReplaceAll(msg, placeholder, strings.Join(args, ", "))
	}
}

func replaceBetween(_ *Result, msg, _ string, args []string) string {
	msg = strings.ReplaceAll(msg, ":min", arg(args, 0))
	return strings.ReplaceAll(msg, ":max", arg(args, 1))
}

func replaceDecimal(_ *Result, msg, _ string, args []string) string {
	v := arg(args, 0)
	if len(args) > 1 {
		v += "-" + args[1]
	}
	return strings.ReplaceAll(msg, ":decimal", v)
}

func replaceDimensions(_ *Result, msg, _ string, args []string) string {
	for _, a := range args {
		if k, v, ok := strings.Cut(a, "="); ok {
			msg = strings.ReplaceAll(msg, ":"+k, v)
		}
	}
	return msg
}

// keepingCase replaces :name, :NAME and :Name for each name/value pair, the
// source framework's replaceWhileKeepingCase.
func keepingCase(msg string, pairs ...string) string {
	out := make([]string, 0, 3*len(pairs))
	for i := 0; i+1 < len(pairs); i += 2 {
		name, v := pairs[i], pairs[i+1]
		out = append(out,
			":"+name, v,
			":"+str.Upper(name), str.Upper(v),
			":"+str.Ucfirst(name), str.Ucfirst(v))
	}
	return strtr(msg, out...)
}

// cased replaces :name, :NAME and :Name with the values joined by sep;
// :Name capitalises each value.
func cased(msg, name string, values []string, sep string) string {
	ucs := make([]string, len(values))
	for i, v := range values {
		ucs[i] = str.Ucfirst(v)
	}
	j := strings.Join(values, sep)
	return strtr(msg,
		":"+name, j,
		":"+str.Upper(name), str.Upper(j),
		":"+str.Ucfirst(name), strings.Join(ucs, sep))
}

func (r *Result) replaceAcceptedIf(msg, _ string, args []string) string {
	o := arg(args, 0)
	v, _ := Get(r.cur, o)
	return keepingCase(msg, "other", r.DisplayableAttribute(o), "value", r.DisplayableValue(o, v))
}

func (r *Result) replaceOther(msg, _ string, args []string) string {
	return keepingCase(msg, "other", r.DisplayableAttribute(arg(args, 0)))
}

func (r *Result) replaceMissingUnless(msg, _ string, args []string) string {
	o := arg(args, 0)
	return strtr(msg, ":other", r.DisplayableAttribute(o), ":value", r.DisplayableValue(o, arg(args, 1)))
}

func (r *Result) replaceWith(msg, _ string, args []string) string {
	return cased(msg, "values", r.attributeList(args), " / ")
}

func (r *Result) replaceProhibits(msg, _ string, args []string) string {
	return cased(msg, "other", r.attributeList(args), " / ")
}

func (r *Result) displayValues(attr string, args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = r.DisplayableValue(attr, a)
	}
	return out
}

func (r *Result) replaceIn(msg, attr string, args []string) string {
	return cased(msg, "values", r.displayValues(attr, args), ", ")
}

func (r *Result) replaceArrayKeys(msg, attr string, args []string) string {
	msg = r.replaceIn(msg, attr, args)
	v, _ := Get(r.cur, attr)
	var unexpected []string
	if isArray(v) {
		for _, k := range arrayKeys(v) {
			if !containsString(args, k) {
				unexpected = append(unexpected, r.DisplayableValue(attr, k))
			}
		}
	}
	return keepingCase(msg, "unexpected", strings.Join(unexpected, ", "))
}

func containsString(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

func (r *Result) replaceRequiredUnless(msg, _ string, args []string) string {
	o := arg(args, 0)
	other := r.DisplayableAttribute(o)
	var rest []string
	if len(args) > 1 {
		rest = args[1:]
	}
	msg = cased(msg, "values", r.displayValues(o, rest), ", ")
	return strtr(msg, ":other", other, ":OTHER", str.Upper(other), ":Other", str.Ucfirst(other))
}

// replaceGt shows the size of the other field's value, or its name when it
// has none, the source framework's replaceGt.
func (r *Result) replaceGt(msg, attr string, args []string) string {
	o := arg(args, 0)
	v, _ := Get(r.cur, o)
	if v == nil {
		return strings.ReplaceAll(msg, ":value", r.DisplayableAttribute(o))
	}
	own, present := Get(r.cur, attr)
	size, ok := sizeOfAs(&Value{Attribute: attr, Value: own, Present: present, ctx: r.context(), scope: r}, v)
	if !ok {
		return strings.ReplaceAll(msg, ":value", phpString(v))
	}
	return strings.ReplaceAll(msg, ":value", formatRat(size))
}

func formatRat(n *big.Rat) string {
	if n.IsInt() {
		return n.Num().String()
	}
	f, _ := n.Float64()
	return formatFloat(f)
}

// replaceBefore shows a date argument as a value, or as a field name when
// it is not a date, the source framework's replaceBefore.
func (r *Result) replaceBefore(msg, attr string, args []string) string {
	d := arg(args, 0)
	if _, ok := parseDateString(d, time.Now()); !ok {
		return strings.ReplaceAll(msg, ":date", r.DisplayableAttribute(d))
	}
	return strings.ReplaceAll(msg, ":date", r.DisplayableValue(attr, d))
}

func (r *Result) context() context.Context {
	if r.ctx == nil {
		return context.Background()
	}
	return r.ctx
}

func isUploadedFile(v any) bool {
	_, ok := v.(*http.UploadedFile)
	return ok
}

func formatInt(n int64) string { return strconv.FormatInt(n, 10) }
