package rule

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/validation"
	"github.com/samehelhawary/golara-framework/validation/internal/vkit"
)

// kit is package validation's helpers for rule packages.
var kit = vkit.Load[*validation.Value, validation.PresenceQuery]()

// --- date -------------------------------------------------------------------

// DateRule is the date rule with comparisons (Rule::date).
type DateRule struct {
	format string
	builder
}

// Date requires a date.
func Date() *DateRule { return &DateRule{} }

// DateTime requires a date with a time, "Y-m-d H:i:s" (Rule::dateTime).
func DateTime() *DateRule { return Date().Format("Y-m-d H:i:s") }

// Format requires the PHP date format instead of any date.
func (r *DateRule) Format(format string) *DateRule { r.format = format; return r }

// BeforeToday requires a date before today.
func (r *DateRule) BeforeToday() *DateRule { return r.Before("today") }

// AfterToday requires a date after today.
func (r *DateRule) AfterToday() *DateRule { return r.After("today") }

// TodayOrBefore requires today or an earlier date.
func (r *DateRule) TodayOrBefore() *DateRule { return r.BeforeOrEqual("today") }

// TodayOrAfter requires today or a later date.
func (r *DateRule) TodayOrAfter() *DateRule { return r.AfterOrEqual("today") }

// Past requires a moment before now.
func (r *DateRule) Past() *DateRule { return r.Before("now") }

// Future requires a moment after now.
func (r *DateRule) Future() *DateRule { return r.After("now") }

// NowOrPast requires now or earlier.
func (r *DateRule) NowOrPast() *DateRule { return r.BeforeOrEqual("now") }

// NowOrFuture requires now or later.
func (r *DateRule) NowOrFuture() *DateRule { return r.AfterOrEqual("now") }

// Before requires a date before date (a time.Time, a date string or a field).
func (r *DateRule) Before(date any) *DateRule { r.add("before:" + r.date(date)); return r }

// After requires a date after date.
func (r *DateRule) After(date any) *DateRule { r.add("after:" + r.date(date)); return r }

// BeforeOrEqual requires date or an earlier date.
func (r *DateRule) BeforeOrEqual(date any) *DateRule {
	r.add("before_or_equal:" + r.date(date))
	return r
}

// AfterOrEqual requires date or a later date.
func (r *DateRule) AfterOrEqual(date any) *DateRule {
	r.add("after_or_equal:" + r.date(date))
	return r
}

// Between requires a date strictly between from and to.
func (r *DateRule) Between(from, to any) *DateRule { return r.After(from).Before(to) }

// BetweenOrEqual requires a date between from and to, inclusive.
func (r *DateRule) BetweenOrEqual(from, to any) *DateRule {
	return r.AfterOrEqual(from).BeforeOrEqual(to)
}

// Equals requires the same date as date.
func (r *DateRule) Equals(date any) *DateRule { r.add("date_equals:" + r.date(date)); return r }

func (r *DateRule) date(d any) string {
	if t, ok := d.(time.Time); ok {
		format := r.format
		if format == "" {
			format = "Y-m-d"
		}
		return kit.FormatDate(t, format)
	}
	return formatValue(d)
}

// RuleStrings implements validation.RuleStrings.
func (r *DateRule) RuleStrings() []string {
	head := "date"
	if r.format != "" {
		head = "date_format:" + r.format
	}
	return append([]string{head}, r.rules...)
}

func (r *DateRule) String() string { return strings.Join(r.RuleStrings(), "|") }

// --- email ------------------------------------------------------------------

// EmailRule is the email rule with validation modes (Rule::email).
type EmailRule struct{ modes []string }

// Email requires an email address.
func Email() *EmailRule { return &EmailRule{} }

func (r *EmailRule) mode(m string) *EmailRule {
	for _, x := range r.modes {
		if x == m {
			return r
		}
	}
	r.modes = append(r.modes, m)
	return r
}

// RFCCompliant checks RFC 5322 syntax; strict rejects constructs that only
// produce warnings.
func (r *EmailRule) RFCCompliant(strict bool) *EmailRule {
	if strict {
		return r.mode("strict")
	}
	return r.mode("rfc")
}

// Strict is RFCCompliant(true).
func (r *EmailRule) Strict() *EmailRule { return r.RFCCompliant(true) }

// ValidateMXRecord requires the domain to accept mail (DNS).
func (r *EmailRule) ValidateMXRecord() *EmailRule { return r.mode("dns") }

// PreventSpoofing rejects addresses mixing writing systems.
func (r *EmailRule) PreventSpoofing() *EmailRule { return r.mode("spoof") }

// WithNativeValidation applies PHP's filter_var check, allowing Unicode
// local parts when allowUnicode is set.
func (r *EmailRule) WithNativeValidation(allowUnicode bool) *EmailRule {
	if allowUnicode {
		return r.mode("filter_unicode")
	}
	return r.mode("filter")
}

func (r *EmailRule) String() string {
	if len(r.modes) == 0 {
		return "email"
	}
	return "email:" + strings.Join(r.modes, ",")
}

// RuleStrings implements validation.RuleStrings.
func (r *EmailRule) RuleStrings() []string { return []string{r.String()} }

// --- files --------------------------------------------------------------------

// FileRule is the file rule with type, size and encoding constraints
// (Rules\File).
type FileRule struct {
	head       string
	types      []string
	extensions []string
	minKB      *int64
	maxKB      *int64
	encoding   string
	dimensions *DimensionsRule
	extra      []string
}

// File requires an uploaded file.
func File() *FileRule { return &FileRule{head: "file"} }

// ImageFile requires an uploaded image; allowSVG also accepts SVG.
func ImageFile(allowSVG ...bool) *FileRule {
	if len(allowSVG) > 0 && allowSVG[0] {
		return &FileRule{head: "file", extra: []string{"image:allow_svg"}}
	}
	return &FileRule{head: "file", extra: []string{"image"}}
}

// Types limits the file to MIME types ("image/png", "image/*") or
// extensions guessed from the content ("png").
func (r *FileRule) Types(types ...string) *FileRule { r.types = append(r.types, types...); return r }

// Extensions limits the client file name's extension.
func (r *FileRule) Extensions(ext ...string) *FileRule {
	for _, e := range ext {
		r.extensions = append(r.extensions, strings.ToLower(e))
	}
	return r
}

// Size requires exactly size: kilobytes as a number, or a string with a
// kb, mb, gb or tb suffix (1000-based).
func (r *FileRule) Size(size any) *FileRule {
	kb := toKilobytes(size)
	r.minKB, r.maxKB = &kb, &kb
	return r
}

// Between requires a size between lo and hi.
func (r *FileRule) Between(lo, hi any) *FileRule {
	a, b := toKilobytes(lo), toKilobytes(hi)
	r.minKB, r.maxKB = &a, &b
	return r
}

// Min requires at least size.
func (r *FileRule) Min(size any) *FileRule { kb := toKilobytes(size); r.minKB = &kb; return r }

// Max requires at most size.
func (r *FileRule) Max(size any) *FileRule { kb := toKilobytes(size); r.maxKB = &kb; return r }

// Encoding requires the file's content to be valid in the encoding.
func (r *FileRule) Encoding(enc string) *FileRule { r.encoding = enc; return r }

// Dimensions adds image dimension constraints.
func (r *FileRule) Dimensions(d *DimensionsRule) *FileRule { r.dimensions = d; return r }

// Rules appends further rules.
func (r *FileRule) Rules(rules ...string) *FileRule { r.extra = append(r.extra, rules...); return r }

// toKilobytes is the source's File::toKilobytes. It panics on an unknown
// suffix, as the source throws.
func toKilobytes(size any) int64 {
	s, ok := size.(string)
	if !ok {
		f, err := strconv.ParseFloat(formatValue(size), 64)
		if err != nil {
			panic(fmt.Sprintf("rule: invalid file size %v", size))
		}
		return int64(math.Round(f))
	}
	s = strings.ToLower(strings.TrimSpace(s))
	mult := map[string]float64{"kb": 1, "mb": 1e3, "gb": 1e6, "tb": 1e9}[suffix(s)]
	if mult == 0 {
		panic("rule: invalid file size suffix in " + strconv.Quote(s))
	}
	f, _ := strconv.ParseFloat(strings.TrimSpace(s[:len(s)-2]), 64)
	return int64(math.Round(f * mult))
}

func suffix(s string) string {
	if len(s) < 2 {
		return ""
	}
	return s[len(s)-2:]
}

// RuleStrings implements validation.RuleStrings.
func (r *FileRule) RuleStrings() []string {
	out := []string{r.head}
	var mimetypes, mimes []string
	for _, t := range r.types {
		if strings.Contains(t, "/") {
			mimetypes = append(mimetypes, t)
		} else {
			mimes = append(mimes, t)
		}
	}
	if len(mimetypes) > 0 {
		out = append(out, "mimetypes:"+strings.Join(mimetypes, ","))
	}
	if len(mimes) > 0 {
		out = append(out, "mimes:"+strings.Join(mimes, ","))
	}
	if len(r.extensions) > 0 {
		out = append(out, "extensions:"+strings.Join(r.extensions, ","))
	}
	i64 := func(n int64) string { return strconv.FormatInt(n, 10) }
	switch {
	case r.minKB == nil && r.maxKB == nil:
	case r.maxKB == nil:
		out = append(out, "min:"+i64(*r.minKB))
	case r.minKB == nil:
		out = append(out, "max:"+i64(*r.maxKB))
	case *r.minKB != *r.maxKB:
		out = append(out, "between:"+i64(*r.minKB)+","+i64(*r.maxKB))
	default:
		out = append(out, "size:"+i64(*r.minKB))
	}
	if r.encoding != "" {
		out = append(out, "encoding:"+r.encoding)
	}
	out = append(out, r.extra...)
	if r.dimensions != nil && len(r.dimensions.constraints) > 0 {
		out = append(out, r.dimensions.String())
	}
	return out
}

func (r *FileRule) String() string { return strings.Join(r.RuleStrings(), "|") }

// DimensionsRule is the dimensions rule (Rule::dimensions).
type DimensionsRule struct{ constraints []string }

// Dimensions starts image dimension constraints.
func Dimensions() *DimensionsRule { return &DimensionsRule{} }

func (r *DimensionsRule) set(key string, v any) *DimensionsRule {
	prefix := key + "="
	for i, c := range r.constraints {
		if strings.HasPrefix(c, prefix) {
			r.constraints[i] = prefix + formatValue(v)
			return r
		}
	}
	r.constraints = append(r.constraints, prefix+formatValue(v))
	return r
}

// Width requires the exact width in pixels.
func (r *DimensionsRule) Width(px int) *DimensionsRule { return r.set("width", px) }

// Height requires the exact height in pixels.
func (r *DimensionsRule) Height(px int) *DimensionsRule { return r.set("height", px) }

// MinWidth requires at least px wide.
func (r *DimensionsRule) MinWidth(px int) *DimensionsRule { return r.set("min_width", px) }

// MinHeight requires at least px high.
func (r *DimensionsRule) MinHeight(px int) *DimensionsRule { return r.set("min_height", px) }

// MaxWidth requires at most px wide.
func (r *DimensionsRule) MaxWidth(px int) *DimensionsRule { return r.set("max_width", px) }

// MaxHeight requires at most px high.
func (r *DimensionsRule) MaxHeight(px int) *DimensionsRule { return r.set("max_height", px) }

// Ratio requires the width/height ratio: a number or "3/2".
func (r *DimensionsRule) Ratio(ratio any) *DimensionsRule { return r.set("ratio", ratio) }

// MinRatio requires at least the ratio.
func (r *DimensionsRule) MinRatio(ratio any) *DimensionsRule { return r.set("min_ratio", ratio) }

// MaxRatio requires at most the ratio.
func (r *DimensionsRule) MaxRatio(ratio any) *DimensionsRule { return r.set("max_ratio", ratio) }

// RatioBetween requires a ratio between lo and hi.
func (r *DimensionsRule) RatioBetween(lo, hi any) *DimensionsRule {
	return r.MinRatio(lo).MaxRatio(hi)
}

func (r *DimensionsRule) String() string {
	return "dimensions:" + strings.Join(r.constraints, ",")
}

// RuleStrings implements validation.RuleStrings.
func (r *DimensionsRule) RuleStrings() []string { return []string{r.String()} }

// --- numeric ------------------------------------------------------------------

// NumericRule is the numeric rule with constraints (Rule::numeric).
type NumericRule struct{ builder }

// Numeric requires a number; strict refuses numeric strings.
func Numeric(strict ...bool) *NumericRule {
	r := &NumericRule{}
	if len(strict) > 0 && strict[0] {
		r.add("numeric:strict")
	} else {
		r.add("numeric")
	}
	return r
}

func num(v any) string { return formatValue(v) }

// Between requires a value between lo and hi.
func (r *NumericRule) Between(lo, hi any) *NumericRule {
	r.add("between:" + num(lo) + "," + num(hi))
	return r
}

// Decimal requires lo (to hi) decimal places.
func (r *NumericRule) Decimal(lo int, hi ...int) *NumericRule {
	s := "decimal:" + strconv.Itoa(lo)
	if len(hi) > 0 {
		s += "," + strconv.Itoa(hi[0])
	}
	r.add(s)
	return r
}

// Different requires a value different from field.
func (r *NumericRule) Different(field string) *NumericRule { r.add("different:" + field); return r }

// Digits requires an integer of n digits.
func (r *NumericRule) Digits(n int) *NumericRule {
	r.Integer().add("digits:" + strconv.Itoa(n))
	return r
}

// DigitsBetween requires an integer of lo to hi digits.
func (r *NumericRule) DigitsBetween(lo, hi int) *NumericRule {
	r.Integer().add("digits_between:" + strconv.Itoa(lo) + "," + strconv.Itoa(hi))
	return r
}

// GreaterThan requires a value greater than field.
func (r *NumericRule) GreaterThan(field string) *NumericRule { r.add("gt:" + field); return r }

// GreaterThanOrEqualTo requires a value at least field.
func (r *NumericRule) GreaterThanOrEqualTo(field string) *NumericRule {
	r.add("gte:" + field)
	return r
}

// Integer requires an integer; strict refuses numeric strings.
func (r *NumericRule) Integer(strict ...bool) *NumericRule {
	if len(strict) > 0 && strict[0] {
		r.add("integer:strict")
	} else {
		r.add("integer")
	}
	return r
}

// LessThan requires a value less than field.
func (r *NumericRule) LessThan(field string) *NumericRule { r.add("lt:" + field); return r }

// LessThanOrEqualTo requires a value at most field.
func (r *NumericRule) LessThanOrEqualTo(field string) *NumericRule {
	r.add("lte:" + field)
	return r
}

// Max requires at most v.
func (r *NumericRule) Max(v any) *NumericRule { r.add("max:" + num(v)); return r }

// MaxDigits requires at most n digits.
func (r *NumericRule) MaxDigits(n int) *NumericRule { r.add("max_digits:" + strconv.Itoa(n)); return r }

// Min requires at least v.
func (r *NumericRule) Min(v any) *NumericRule { r.add("min:" + num(v)); return r }

// MinDigits requires at least n digits.
func (r *NumericRule) MinDigits(n int) *NumericRule { r.add("min_digits:" + strconv.Itoa(n)); return r }

// MultipleOf requires a multiple of v.
func (r *NumericRule) MultipleOf(v any) *NumericRule { r.add("multiple_of:" + num(v)); return r }

// Same requires the same value as field.
func (r *NumericRule) Same(field string) *NumericRule { r.add("same:" + field); return r }

// Exactly requires the integer n.
func (r *NumericRule) Exactly(n int) *NumericRule {
	r.Integer().add("size:" + strconv.Itoa(n))
	return r
}

// RuleStrings implements validation.RuleStrings.
func (r *NumericRule) RuleStrings() []string { return append([]string(nil), r.rules...) }

func (r *NumericRule) String() string { return strings.Join(r.rules, "|") }

// --- string -------------------------------------------------------------------

// StringRule is the string rule with constraints (Rule::string).
type StringRule struct{ builder }

// String requires a string.
func String() *StringRule { r := &StringRule{}; r.add("string"); return r }

func ascii(name string, a []bool) string {
	if len(a) > 0 && a[0] {
		return name + ":ascii"
	}
	return name
}

// Alpha requires letters only (ASCII letters with ascii).
func (r *StringRule) Alpha(ascii_ ...bool) *StringRule { r.add(ascii("alpha", ascii_)); return r }

// AlphaDash requires letters, digits, dashes and underscores.
func (r *StringRule) AlphaDash(ascii_ ...bool) *StringRule {
	r.add(ascii("alpha_dash", ascii_))
	return r
}

// AlphaNumeric requires letters and digits.
func (r *StringRule) AlphaNumeric(ascii_ ...bool) *StringRule {
	r.add(ascii("alpha_num", ascii_))
	return r
}

// ASCII requires 7-bit ASCII.
func (r *StringRule) ASCII() *StringRule { r.add("ascii"); return r }

// Between requires lo to hi characters.
func (r *StringRule) Between(lo, hi int) *StringRule {
	r.add("between:" + strconv.Itoa(lo) + "," + strconv.Itoa(hi))
	return r
}

// DoesntEndWith forbids the endings.
func (r *StringRule) DoesntEndWith(v ...string) *StringRule {
	r.add("doesnt_end_with:" + join(v))
	return r
}

// DoesntStartWith forbids the prefixes.
func (r *StringRule) DoesntStartWith(v ...string) *StringRule {
	r.add("doesnt_start_with:" + join(v))
	return r
}

// EndsWith requires one of the endings.
func (r *StringRule) EndsWith(v ...string) *StringRule { r.add("ends_with:" + join(v)); return r }

// Exactly requires n characters.
func (r *StringRule) Exactly(n int) *StringRule { r.add("size:" + strconv.Itoa(n)); return r }

// Lowercase requires lower case.
func (r *StringRule) Lowercase() *StringRule { r.add("lowercase"); return r }

// Max requires at most n characters.
func (r *StringRule) Max(n int) *StringRule { r.add("max:" + strconv.Itoa(n)); return r }

// Min requires at least n characters.
func (r *StringRule) Min(n int) *StringRule { r.add("min:" + strconv.Itoa(n)); return r }

// StartsWith requires one of the prefixes.
func (r *StringRule) StartsWith(v ...string) *StringRule {
	r.add("starts_with:" + join(v))
	return r
}

// Uppercase requires upper case.
func (r *StringRule) Uppercase() *StringRule { r.add("uppercase"); return r }

// RuleStrings implements validation.RuleStrings.
func (r *StringRule) RuleStrings() []string { return append([]string(nil), r.rules...) }

func (r *StringRule) String() string { return strings.Join(r.rules, "|") }

// --- url, uuid ---------------------------------------------------------------------

// URLRule is the url rule (Rule::url).
type URLRule struct{ protocols []string }

// URL requires a URL.
func URL() *URLRule { return &URLRule{} }

// Protocols limits the accepted schemes.
func (r *URLRule) Protocols(p ...string) *URLRule { r.protocols = append(r.protocols, p...); return r }

func (r *URLRule) String() string {
	if len(r.protocols) == 0 {
		return "url"
	}
	return "url:" + strings.Join(r.protocols, ",")
}

// RuleStrings implements validation.RuleStrings.
func (r *URLRule) RuleStrings() []string { return []string{r.String()} }

// UUIDRule is the uuid rule (Rule::uuid).
type UUIDRule struct{ version string }

// UUID requires a UUID.
func UUID() *UUIDRule { return &UUIDRule{} }

// Version requires a UUID version: 0 (nil) to 8, or "max".
func (r *UUIDRule) Version(v any) *UUIDRule { r.version = formatValue(v); return r }

func (r *UUIDRule) String() string {
	if r.version == "" {
		return "uuid"
	}
	return "uuid:" + r.version
}

// RuleStrings implements validation.RuleStrings.
func (r *UUIDRule) RuleStrings() []string { return []string{r.String()} }
