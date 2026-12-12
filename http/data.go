package http

import (
	"context"
	"encoding/json"
	"fmt"
	stdhttp "net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/support/arr"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// lookup finds a dotted key in the merged input. As in the source
// framework's input(), the body wins over the query string per top-level
// key.
func (c *Ctx) lookup(key string) (any, bool) {
	c.ensureBody()
	top, _, _ := strings.Cut(key, ".")
	if _, ok := c.state.body[top]; ok {
		return arr.Get(c.state.body, key)
	}
	q := c.queryData()
	if q == nil {
		return nil, false
	}
	return arr.Get(q, key)
}

// Input returns the input value at the dotted key from the query string and
// body (JSON, form or multipart fields), or def when it is missing. Uploaded
// files are not included; use FormFile.
func (c *Ctx) Input(key string, def ...any) any {
	if v, ok := c.lookup(key); ok {
		return v
	}
	if len(def) > 0 {
		return def[0]
	}
	return nil
}

// Query returns the query-string value at the dotted key as a string, or
// def when it is missing.
func (c *Ctx) Query(key string, def ...string) string {
	q := c.queryData()
	if q != nil {
		if v, ok := arr.Get(q, key); ok && v != nil {
			return stringify(v)
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	return ""
}

// QueryValue is LookupQuery.
//
// Deprecated: use LookupQuery. QueryValue will be removed in 1.0.
func (c *Ctx) QueryValue(key string) (any, bool) { return c.LookupQuery(key) }

// LookupQuery returns the raw query-string value at the dotted key, which
// may be a string, a list or a map for bracket-style names, and whether it
// is present.
func (c *Ctx) LookupQuery(key string) (any, bool) {
	q := c.queryData()
	if q == nil {
		return nil, false
	}
	return arr.Get(q, key)
}

// QueryAll returns a copy of the decoded query string.
func (c *Ctx) QueryAll() map[string]any {
	out, _ := arr.DeepClone(c.queryData()).(map[string]any)
	if out == nil {
		out = map[string]any{}
	}
	return out
}

// JSONBody returns the decoded JSON body (a map, a list or a scalar), or nil
// when the request has no JSON body. The body is decoded only once.
func (c *Ctx) JSONBody() any {
	c.ensureBody()
	return c.state.jsonValue
}

// All returns the merged query and body input, plus uploaded files as
// *UploadedFile values, as the source framework's all() does.
func (c *Ctx) All() map[string]any {
	c.ensureBody()
	out := map[string]any{}
	for k, v := range c.queryData() {
		out[k] = arr.DeepClone(v)
	}
	for k, v := range c.state.body {
		out[k] = arr.DeepClone(v)
	}
	for k, v := range c.fileTree() {
		if existing, ok := out[k].(map[string]any); ok {
			if fm, ok := v.(map[string]any); ok {
				for fk, fv := range fm {
					existing[fk] = fv
				}
				continue
			}
		}
		out[k] = v
	}
	return out
}

// Keys returns the sorted top-level input keys, including file fields.
func (c *Ctx) Keys() []string {
	all := c.All()
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Only returns the input values at the given dotted keys, nested the same
// way as the input. Missing keys are left out.
func (c *Ctx) Only(keys ...string) map[string]any {
	all := c.All()
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := arr.Get(all, k); ok {
			arr.Set(out, k, v)
		}
	}
	return out
}

// Except returns all input except the values at the given dotted keys.
func (c *Ctx) Except(keys ...string) map[string]any {
	return arr.Except(c.All(), keys...)
}

// Has reports whether every key is present in the input or the uploaded
// files.
func (c *Ctx) Has(keys ...string) bool {
	for _, k := range keys {
		if !c.present(k) {
			return false
		}
	}
	return true
}

// HasAny reports whether at least one key is present.
func (c *Ctx) HasAny(keys ...string) bool {
	return slices.ContainsFunc(keys, c.present)
}

// Missing reports whether every key is absent.
func (c *Ctx) Missing(keys ...string) bool {
	for _, k := range keys {
		if c.present(k) {
			return false
		}
	}
	return true
}

func (c *Ctx) present(key string) bool {
	if _, ok := c.lookup(key); ok {
		return true
	}
	return len(c.filesFor(key)) > 0
}

// Filled reports whether every key is present and not blank. Blank means
// nil, a whitespace-only string, or an empty list or map.
func (c *Ctx) Filled(keys ...string) bool {
	for _, k := range keys {
		if c.blank(k) {
			return false
		}
	}
	return true
}

// AnyFilled is FilledAny.
//
// Deprecated: use FilledAny. AnyFilled will be removed in 1.0.
func (c *Ctx) AnyFilled(keys ...string) bool { return c.FilledAny(keys...) }

// FilledAny reports whether at least one key is filled.
func (c *Ctx) FilledAny(keys ...string) bool {
	for _, k := range keys {
		if !c.blank(k) {
			return true
		}
	}
	return false
}

// IsNotFilled is Blank.
//
// Deprecated: use Blank. IsNotFilled will be removed in 1.0.
func (c *Ctx) IsNotFilled(keys ...string) bool { return c.Blank(keys...) }

// Blank reports whether every key is blank or missing, the opposite of
// FilledAny.
func (c *Ctx) Blank(keys ...string) bool {
	for _, k := range keys {
		if !c.blank(k) {
			return false
		}
	}
	return true
}

func (c *Ctx) blank(key string) bool {
	v, ok := c.lookup(key)
	if !ok {
		return len(c.filesFor(key)) == 0
	}
	return isBlank(v)
}

func isBlank(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(t) == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	}
	return false
}

// Merge adds top-level values to the body input, replacing existing ones.
func (c *Ctx) Merge(values map[string]any) {
	c.ensureBody()
	if c.state.body == nil {
		c.state.body = make(map[string]any, len(values))
	}
	for k, v := range values {
		c.state.body[k] = v
	}
}

// MergeIfMissing adds the values whose keys are missing from the input.
func (c *Ctx) MergeIfMissing(values map[string]any) {
	missing := make(map[string]any, len(values))
	for k, v := range values {
		if c.Missing(k) {
			missing[k] = v
		}
	}
	c.Merge(missing)
}

// InputString returns the input value as a string, or def when it is
// missing. Numbers and booleans are formatted; lists and maps give "". It is
// the source framework's string() input getter; String is the text
// response helper.
func (c *Ctx) InputString(key string, def ...string) string {
	v, ok := c.lookup(key)
	if !ok || v == nil {
		if len(def) > 0 {
			return def[0]
		}
		return ""
	}
	return stringify(v)
}

// Integer returns the input value converted the way PHP's intval does:
// leading digits are used ("12abc" is 12) and anything else is 0. def is
// returned only when the key is missing.
func (c *Ctx) Integer(key string, def ...int) int {
	v, ok := c.lookup(key)
	if !ok {
		if len(def) > 0 {
			return def[0]
		}
		return 0
	}
	return intval(v)
}

// Float returns the input value converted the way PHP's floatval does.
func (c *Ctx) Float(key string, def ...float64) float64 {
	v, ok := c.lookup(key)
	if !ok {
		if len(def) > 0 {
			return def[0]
		}
		return 0
	}
	return floatval(v)
}

// Boolean returns true for "1", "true", "on" and "yes" (any case), true, and
// non-zero numbers, as PHP's FILTER_VALIDATE_BOOLEAN does. def is used only
// when the key is missing.
func (c *Ctx) Boolean(key string, def ...bool) bool {
	v, ok := c.lookup(key)
	if !ok {
		return len(def) > 0 && def[0]
	}
	return boolval(v)
}

// Date parses the input value as a time. With an empty layout, the value is
// parsed with chrono.Parse; otherwise with the layout. loc defaults to UTC.
// A blank or missing value gives the zero time and a nil error.
func (c *Ctx) Date(key, layout string, loc *time.Location) (time.Time, error) {
	if c.blank(key) {
		return time.Time{}, nil
	}
	s := c.InputString(key)
	if loc == nil {
		loc = time.UTC
	}
	if layout == "" {
		// Parse with a clock that reports in loc, so values without an
		// explicit offset are read as wall-clock times in loc.
		return chrono.Parse(chrono.WithClock(c, locClock{ctx: c, loc: loc}), s)
	}
	return time.ParseInLocation(layout, s, loc)
}

// Bind is BindJSON.
//
// Deprecated: use BindJSON. Bind will be removed in 1.0.
func Bind[T any](c *Ctx) (T, error) { return BindJSON[T](c) }

// BindJSON decodes the JSON request body into a T. Malformed JSON gives a
// 400 error, and a body that is not JSON a 415. To read form input into a
// struct, validate it with validation.Validated, which fills the struct
// without reflection.
func BindJSON[T any](c *Ctx) (T, error) {
	var v T
	c.ensureBody()
	if c.state.parseErr != nil {
		return v, c.state.parseErr
	}
	if !c.state.jsonBody {
		return v, errors.HTTP(stdhttp.StatusUnsupportedMediaType,
			"BindJSON supports JSON request bodies only.")
	}
	if len(c.state.raw) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(c.state.raw, &v); err != nil {
		return v, errors.HTTP(stdhttp.StatusBadRequest, "Malformed JSON.").Wrap(err)
	}
	return v, nil
}

func stringify(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "1"
		}
		return ""
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case json.Number:
		return t.String()
	case []any, map[string]any:
		return ""
	case fmt.Stringer:
		return t.String()
	}
	return fmt.Sprint(v)
}

func intval(v any) int {
	switch t := v.(type) {
	case nil:
		return 0
	case bool:
		if t {
			return 1
		}
		return 0
	case float64:
		return int(t)
	case int:
		return t
	case int64:
		return int(t)
	case string:
		return int(leadingFloat(t, true))
	case []any:
		if len(t) > 0 {
			return 1
		}
		return 0
	case map[string]any:
		if len(t) > 0 {
			return 1
		}
		return 0
	}
	return 0
}

func floatval(v any) float64 {
	switch t := v.(type) {
	case string:
		return leadingFloat(t, false)
	case float64:
		return t
	}
	return float64(intval(v))
}

// leadingFloat parses the longest numeric prefix of s after leading
// whitespace, as PHP's numeric string conversion does. intOnly stops at the
// decimal point.
func leadingFloat(s string, intOnly bool) float64 {
	s = strings.TrimLeft(s, " \t\n\r\v\f")
	end := 0
	if end < len(s) && (s[end] == '+' || s[end] == '-') {
		end++
	}
	digits := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
		digits++
	}
	if !intOnly && end < len(s) && s[end] == '.' {
		end++
		for end < len(s) && s[end] >= '0' && s[end] <= '9' {
			end++
			digits++
		}
	}
	if digits == 0 {
		return 0
	}
	if !intOnly && end < len(s) && (s[end] == 'e' || s[end] == 'E') {
		exp := end + 1
		if exp < len(s) && (s[exp] == '+' || s[exp] == '-') {
			exp++
		}
		start := exp
		for exp < len(s) && s[exp] >= '0' && s[exp] <= '9' {
			exp++
		}
		if exp > start {
			end = exp
		}
	}
	f, err := strconv.ParseFloat(strings.TrimSuffix(s[:end], "."), 64)
	if err != nil {
		return 0
	}
	return f
}

func boolval(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t == 1
	case int:
		return t == 1
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "1", "true", "on", "yes":
			return true
		}
	}
	return false
}

// locClock is the ctx's clock viewed in another location.
type locClock struct {
	ctx context.Context
	loc *time.Location
}

func (l locClock) Now() time.Time { return chrono.Now(l.ctx).In(l.loc) }
