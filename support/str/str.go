package str

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/support/inflector"
)

// After returns the remainder of subject after the first occurrence of
// search. An empty or missing search returns subject unchanged.
func After(subject, search string) string {
	if search == "" {
		return subject
	}

	if _, after, ok := strings.Cut(subject, search); ok {
		return after
	}

	return subject
}

// AfterLast returns the remainder of subject after the last occurrence of
// search.
func AfterLast(subject, search string) string {
	if search == "" {
		return subject
	}

	i := strings.LastIndex(subject, search)
	if i < 0 {
		return subject
	}

	return subject[i+len(search):]
}

// Before returns the portion of subject before the first occurrence of
// search.
func Before(subject, search string) string {
	if search == "" {
		return subject
	}

	if before, _, ok := strings.Cut(subject, search); ok {
		return before
	}

	return subject
}

// BeforeLast returns the portion of subject before the last occurrence of
// search.
func BeforeLast(subject, search string) string {
	if search == "" {
		return subject
	}

	i := strings.LastIndex(subject, search)
	if i < 0 {
		return subject
	}

	return subject[:i]
}

// Between returns the portion of subject between the first from and the last
// to.
func Between(subject, from, to string) string {
	if from == "" || to == "" {
		return subject
	}

	return BeforeLast(After(subject, from), to)
}

// BetweenFirst returns the smallest portion of subject between from and to.
func BetweenFirst(subject, from, to string) string {
	if from == "" || to == "" {
		return subject
	}

	return Before(After(subject, from), to)
}

// CharAt returns the character at rune index i; a negative index counts from
// the end. ok is false when the index is out of range.
func CharAt(subject string, index int) (char string, ok bool) {
	n := runeCount(subject)
	if (index < 0 && index < -n) || (index >= 0 && index > n-1) {
		return "", false
	}

	return mbSubstr(subject, index, intPtr(1)), true
}

// ChopStart removes the first of needles that subject starts with.
func ChopStart(subject string, needles ...string) string {
	for _, n := range needles {
		if n != "" && strings.HasPrefix(subject, n) {
			return subject[len(n):]
		}
	}

	return subject
}

// ChopEnd removes the first of needles that subject ends with.
func ChopEnd(subject string, needles ...string) string {
	for _, n := range needles {
		if n != "" && strings.HasSuffix(subject, n) {
			return subject[:len(subject)-len(n)]
		}
	}

	return subject
}

// Contains reports whether haystack contains any of needles. Empty needles
// never match.
func Contains(haystack string, needles ...string) bool {
	for _, n := range needles {
		if n != "" && strings.Contains(haystack, n) {
			return true
		}
	}

	return false
}

// ContainsFold is Contains ignoring case.
func ContainsFold(haystack string, needles ...string) bool {
	haystack = strings.ToLower(haystack)
	for _, n := range needles {
		if n != "" && strings.Contains(haystack, strings.ToLower(n)) {
			return true
		}
	}

	return false
}

// ContainsAll reports whether haystack contains every one of needles. No
// needles means false.
func ContainsAll(haystack string, needles ...string) bool {
	for _, n := range needles {
		if !Contains(haystack, n) {
			return false
		}
	}

	return len(needles) > 0
}

// ContainsAllFold is ContainsAll ignoring case.
func ContainsAllFold(haystack string, needles ...string) bool {
	for _, n := range needles {
		if !ContainsFold(haystack, n) {
			return false
		}
	}

	return len(needles) > 0
}

// DoesntContain is the negation of Contains.
func DoesntContain(haystack string, needles ...string) bool {
	return !Contains(haystack, needles...)
}

// DoesntContainFold is the negation of ContainsFold.
func DoesntContainFold(haystack string, needles ...string) bool {
	return !ContainsFold(haystack, needles...)
}

// Deduplicate replaces runs of each of characters with a single instance.
// With no characters it collapses runs of spaces.
func Deduplicate(s string, characters ...string) string {
	if len(characters) == 0 {
		characters = []string{" "}
	}

	for _, c := range characters {
		if c == "" {
			continue
		}

		double := c + c
		if !strings.Contains(s, double) {
			continue
		}

		var b strings.Builder
		b.Grow(len(s))

		for {
			i := strings.Index(s, double)
			if i < 0 {
				b.WriteString(s)

				break
			}

			b.WriteString(s[:i+len(c)])
			s = s[i+len(c):]

			for strings.HasPrefix(s, c) {
				s = s[len(c):]
			}
		}

		s = b.String()
	}

	return s
}

// StartsWith reports whether haystack starts with any of needles.
func StartsWith(haystack string, needles ...string) bool {
	for _, n := range needles {
		if n != "" && strings.HasPrefix(haystack, n) {
			return true
		}
	}

	return false
}

// DoesntStartWith is the negation of StartsWith.
func DoesntStartWith(haystack string, needles ...string) bool {
	return !StartsWith(haystack, needles...)
}

// EndsWith reports whether haystack ends with any of needles.
func EndsWith(haystack string, needles ...string) bool {
	for _, n := range needles {
		if n != "" && strings.HasSuffix(haystack, n) {
			return true
		}
	}

	return false
}

// DoesntEndWith is the negation of EndsWith.
func DoesntEndWith(haystack string, needles ...string) bool {
	return !EndsWith(haystack, needles...)
}

// Finish caps value with a single instance of cap.
func Finish(value, capValue string) string {
	if capValue == "" {
		return value
	}

	for strings.HasSuffix(value, capValue) {
		value = value[:len(value)-len(capValue)]
	}

	return value + capValue
}

// Start begins value with a single instance of prefix.
func Start(value, prefix string) string {
	if prefix == "" {
		return value
	}

	for strings.HasPrefix(value, prefix) {
		value = value[len(prefix):]
	}

	return prefix + value
}

// Wrap surrounds value with before and after; after defaults to before.
func Wrap(value, before string, after ...string) string {
	a := before
	if len(after) > 0 {
		a = after[0]
	}

	return before + value + a
}

// Unwrap removes before from the start and after (default before) from the
// end of value, when present.
func Unwrap(value, before string, after ...string) string {
	a := before
	if len(after) > 0 {
		a = after[0]
	}

	if StartsWith(value, before) {
		value = value[len(before):]
	}

	if EndsWith(value, a) {
		value = value[:len(value)-len(a)]
	}

	return value
}

// Is reports whether value matches pattern, where '*' matches any run of
// characters (including newlines).
func Is(pattern, value string) bool {
	return wildcard(pattern, value, false)
}

// IsFold is Is ignoring case.
func IsFold(pattern, value string) bool {
	return wildcard(pattern, value, true)
}

// IsAny reports whether value matches any of patterns.
func IsAny(value string, patterns ...string) bool {
	for _, p := range patterns {
		if wildcard(p, value, false) {
			return true
		}
	}

	return false
}

// IsAnyFold is IsAny ignoring case.
func IsAnyFold(value string, patterns ...string) bool {
	for _, p := range patterns {
		if wildcard(p, value, true) {
			return true
		}
	}

	return false
}

// wildcard matches value against a glob where only '*' is special. It runs
// in O(len(pattern)·len(value)) worst case with no allocation.
func wildcard(pattern, value string, fold bool) bool {
	if pattern == "*" || pattern == value {
		return true
	}

	if fold && strings.EqualFold(pattern, value) {
		return true
	}

	p, v := 0, 0
	starP, starV := -1, 0

	for v < len(value) {
		if p < len(pattern) && pattern[p] == '*' {
			starP, starV = p, v
			p++

			continue
		}

		if p < len(pattern) {
			pr, ps := utf8.DecodeRuneInString(pattern[p:])
			vr, vs := utf8.DecodeRuneInString(value[v:])

			if pr == vr || (fold && equalFoldRune(pr, vr)) {
				p += ps
				v += vs

				continue
			}
		}

		if starP < 0 {
			return false
		}

		_, vs := utf8.DecodeRuneInString(value[starV:])
		starV += vs
		p, v = starP+1, starV
	}

	for p < len(pattern) && pattern[p] == '*' {
		p++
	}

	return p == len(pattern)
}

func equalFoldRune(a, b rune) bool {
	if a == b {
		return true
	}

	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}

	return false
}

// IsASCII reports whether value is 7-bit ASCII.
func IsASCII(value string) bool {
	return isASCII(value)
}

// IsJSON reports whether value is valid JSON.
func IsJSON(value string) bool {
	return json.Valid([]byte(value))
}

// Length returns the number of characters (runes) in value.
func Length(value string) int {
	return runeCount(value)
}

// Lower converts value to lower case.
func Lower(value string) string {
	return strings.ToLower(value)
}

// Upper converts value to upper case, applying full case mapping (ß → SS).
func Upper(value string) string {
	if !needsFullUpper(value) {
		return strings.ToUpper(value)
	}

	var b strings.Builder
	b.Grow(len(value) + 4)

	for _, r := range value {
		if m, ok := specialUpper[r]; ok {
			b.WriteString(m)

			continue
		}

		b.WriteRune(unicode.ToUpper(r))
	}

	return b.String()
}

// specialUpper holds the common one-to-many upper-case mappings of Unicode
// SpecialCasing.txt that simple case mapping misses.
var specialUpper = map[rune]string{
	'ß': "SS", 'ŉ': "ʼN", 'ǰ': "J̌", 'ﬀ': "FF", 'ﬁ': "FI", 'ﬂ': "FL",
	'ﬃ': "FFI", 'ﬄ': "FFL", 'ﬅ': "ST", 'ﬆ': "ST",
}

func needsFullUpper(s string) bool {
	if isASCII(s) {
		return false
	}

	for _, r := range s {
		if _, ok := specialUpper[r]; ok {
			return true
		}
	}

	return false
}

// Mask replaces the characters of s from index (for length characters, or
// to the end) with the first character of char. A negative index counts
// from the end.
func Mask(s, char string, index int, length ...int) string {
	if char == "" {
		return s
	}

	var lp *int
	if len(length) > 0 {
		lp = &length[0]
	}

	segment := mbSubstr(s, index, lp)
	if segment == "" {
		return s
	}

	n := runeCount(s)
	startIndex := index

	if index < 0 {
		if index < -n {
			startIndex = 0
		} else {
			startIndex = n + index
		}
	}

	segLen := runeCount(segment)
	first, _ := utf8.DecodeRuneInString(char)

	var b strings.Builder
	b.WriteString(mbSubstr(s, 0, intPtr(startIndex)))
	b.WriteString(strings.Repeat(string(first), segLen))
	b.WriteString(mbSubstr(s, startIndex+segLen, nil))

	return b.String()
}

// Match returns the first capture group of re in subject, or the whole match
// when re has no groups. It returns "" when nothing matches.
func Match(re *regexp.Regexp, subject string) string {
	m := re.FindStringSubmatch(subject)
	if m == nil {
		return ""
	}

	if len(m) > 1 {
		return m[1]
	}

	return m[0]
}

// IsMatch reports whether subject matches any of res.
func IsMatch(subject string, res ...*regexp.Regexp) bool {
	for _, re := range res {
		if re.MatchString(subject) {
			return true
		}
	}

	return false
}

// MatchAll returns every match of re in subject: the first capture group of
// each match when re has groups, otherwise the whole matches.
func MatchAll(re *regexp.Regexp, subject string) []string {
	all := re.FindAllStringSubmatch(subject, -1)
	if len(all) == 0 {
		return []string{}
	}

	idx := 0
	if re.NumSubexp() > 0 {
		idx = 1
	}

	out := make([]string, len(all))
	for i, m := range all {
		out[i] = m[idx]
	}

	return out
}

// Numbers removes every character that is not an ASCII digit.
func Numbers(value string) string {
	b := make([]byte, 0, len(value))
	for i := 0; i < len(value); i++ {
		if value[i] >= '0' && value[i] <= '9' {
			b = append(b, value[i])
		}
	}

	return string(b)
}

// PadBoth pads both sides of value to length characters with pad (default a
// space); the right side gets the extra character when the padding is odd.
func PadBoth(value string, length int, pad ...string) string {
	return mbPad(value, length, padString(pad), true, true)
}

// PadLeft pads the left side of value to length characters.
func PadLeft(value string, length int, pad ...string) string {
	return mbPad(value, length, padString(pad), true, false)
}

// PadRight pads the right side of value to length characters.
func PadRight(value string, length int, pad ...string) string {
	return mbPad(value, length, padString(pad), false, true)
}

func padString(pad []string) string {
	if len(pad) == 0 {
		return " "
	}

	return pad[0]
}

func mbPad(value string, length int, pad string, left, right bool) string {
	diff := length - runeCount(value)
	if diff <= 0 || pad == "" {
		return value
	}

	l, r := 0, 0

	switch {
	case left && right:
		l, r = diff/2, diff-diff/2
	case left:
		l = diff
	default:
		r = diff
	}

	return repeatRunes(pad, l) + value + repeatRunes(pad, r)
}

// repeatRunes returns n runes of pad repeated cyclically.
func repeatRunes(pad string, n int) string {
	if n == 0 {
		return ""
	}

	pr := []rune(pad)
	out := make([]rune, n)

	for i := range out {
		out[i] = pr[i%len(pr)]
	}

	return string(out)
}

// ParseCallback splits a "Class@method" callback into class and method. When
// there is no method, def is returned in its place.
func ParseCallback(callback, def string) (class, method string) {
	if strings.Contains(callback, "@anonymous\x00") {
		if strings.Count(callback, "@") > 1 {
			return BeforeLast(callback, "@"), AfterLast(callback, "@")
		}

		return callback, def
	}

	if c, m, ok := strings.Cut(callback, "@"); ok {
		return c, m
	}

	return callback, def
}

// Plural returns the plural form of an English word. count defaults to 2.
func Plural(value string, count ...int) string {
	return inflector.Plural(value, countOr2(count))
}

// Counted returns the plural form of value for count, prefixed with the
// formatted count ("1,000 orders").
func Counted(value string, count int) string {
	return formatThousands(count) + " " + inflector.Plural(value, count)
}

// PluralStudly pluralises the last word of a studly-caps string.
func PluralStudly(value string, count ...int) string {
	cut := 0

	for i := len(value) - 1; i > 0; i-- {
		if value[i] >= 'A' && value[i] <= 'Z' {
			cut = i

			break
		}
	}

	return value[:cut] + inflector.Plural(value[cut:], countOr2(count))
}

// PluralPascal is an alias of PluralStudly.
func PluralPascal(value string, count ...int) string {
	return PluralStudly(value, count...)
}

// Singular returns the singular form of an English word.
func Singular(value string) string {
	return inflector.Singular(value)
}

func countOr2(count []int) int {
	if len(count) == 0 {
		return 2
	}

	return count[0]
}

func formatThousands(n int) string {
	s := strconv.Itoa(n)

	var b strings.Builder

	if s[0] == '-' {
		b.WriteByte('-')
		s = s[1:]
	}

	for i := range len(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}

		b.WriteByte(s[i])
	}

	return b.String()
}

// Position returns the rune index of the first needle in haystack at or
// after offset (negative offsets count from the end). ok is false when the
// needle is not found or the offset is out of range.
func Position(haystack, needle string, offset int) (pos int, ok bool) {
	n := runeCount(haystack)
	if offset < 0 {
		offset += n
	}

	if offset < 0 || offset > n {
		return 0, false
	}

	from := runeOffset(haystack, offset)

	i := strings.Index(haystack[from:], needle)
	if i < 0 {
		return 0, false
	}

	return offset + runeCount(haystack[from:from+i]), true
}

// Repeat repeats s times times. It panics when times is negative, like
// strings.Repeat.
func Repeat(s string, times int) string {
	return strings.Repeat(s, times)
}

// ReplaceArray replaces each occurrence of search in subject, in order, with
// the next element of replace. Once replace runs out, search itself is kept.
func ReplaceArray(search string, replace []string, subject string) string {
	if search == "" {
		return subject
	}

	segments := strings.Split(subject, search)

	var b strings.Builder
	b.WriteString(segments[0])

	for i, seg := range segments[1:] {
		if i < len(replace) {
			b.WriteString(replace[i])
		} else {
			b.WriteString(search)
		}

		b.WriteString(seg)
	}

	return b.String()
}

// Replace replaces every occurrence of search in subject with replace.
func Replace(search, replace, subject string) string {
	if search == "" {
		return subject
	}

	return strings.ReplaceAll(subject, search, replace)
}

// ReplaceMany replaces each search[i] with replace[i] in turn (a missing
// replacement is ""), like str_replace with arrays.
func ReplaceMany(search, replace []string, subject string) string {
	for i, s := range search {
		r := ""
		if i < len(replace) {
			r = replace[i]
		}

		subject = Replace(s, r, subject)
	}

	return subject
}

// ReplaceFold is Replace ignoring case. ASCII search terms fold ASCII letters
// only; other terms use Unicode simple case folding.
func ReplaceFold(search, replace, subject string) string {
	return ReplaceManyFold([]string{search}, []string{replace}, subject)
}

// ReplaceManyFold is ReplaceMany ignoring case.
func ReplaceManyFold(search, replace []string, subject string) string {
	unicodeOK := utf8.ValidString(subject)
	for _, s := range search {
		unicodeOK = unicodeOK && utf8.ValidString(s)
	}

	for i, term := range search {
		if term == "" {
			continue
		}

		r := ""
		if i < len(replace) {
			r = replace[i]
		}

		if !unicodeOK || isASCII(term) {
			subject = asciiFoldReplace(term, r, subject)

			continue
		}

		re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(term))
		subject = re.ReplaceAllLiteralString(subject, r)
	}

	return subject
}

// asciiFoldReplace is str_ireplace for one term: ASCII letters compare
// case-insensitively, every other byte must match exactly.
func asciiFoldReplace(search, replace, subject string) string {
	if len(search) > len(subject) {
		return subject
	}

	var b strings.Builder

	last := 0
	for i := 0; i+len(search) <= len(subject); {
		if asciiEqualFold(subject[i:i+len(search)], search) {
			b.WriteString(subject[last:i])
			b.WriteString(replace)
			i += len(search)
			last = i

			continue
		}

		i++
	}

	if last == 0 {
		return subject
	}

	b.WriteString(subject[last:])

	return b.String()
}

func asciiEqualFold(a, b string) bool {
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if x == y {
			continue
		}

		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}

		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}

		if x != y {
			return false
		}
	}

	return true
}

// ReplaceFirst replaces the first occurrence of search in subject.
func ReplaceFirst(search, replace, subject string) string {
	if search == "" {
		return subject
	}

	return strings.Replace(subject, search, replace, 1)
}

// ReplaceStart replaces search with replace only when subject starts with it.
func ReplaceStart(search, replace, subject string) string {
	if search == "" || !strings.HasPrefix(subject, search) {
		return subject
	}

	return replace + subject[len(search):]
}

// ReplaceLast replaces the last occurrence of search in subject.
func ReplaceLast(search, replace, subject string) string {
	if search == "" {
		return subject
	}

	i := strings.LastIndex(subject, search)
	if i < 0 {
		return subject
	}

	return subject[:i] + replace + subject[i+len(search):]
}

// ReplaceEnd replaces search with replace only when subject ends with it.
func ReplaceEnd(search, replace, subject string) string {
	if search == "" || !strings.HasSuffix(subject, search) {
		return subject
	}

	return subject[:len(subject)-len(search)] + replace
}

// ReplaceMatches replaces matches of re in subject with the template replace
// ($1 / ${name} expand). limit < 0 replaces every match.
func ReplaceMatches(re *regexp.Regexp, replace, subject string, limit int) string {
	if limit < 0 {
		return re.ReplaceAllString(subject, replace)
	}

	return replaceN(re, subject, limit, func(dst []byte, m []int) []byte {
		return re.ExpandString(dst, replace, subject, m)
	})
}

// ReplaceMatchesFunc replaces matches of re in subject with fn applied to
// the match and its groups. limit < 0 replaces every match.
func ReplaceMatchesFunc(re *regexp.Regexp, fn func(groups []string) string, subject string, limit int) string {
	return replaceN(re, subject, limit, func(dst []byte, m []int) []byte {
		groups := make([]string, len(m)/2)
		for i := range groups {
			if m[2*i] >= 0 {
				groups[i] = subject[m[2*i]:m[2*i+1]]
			}
		}

		return append(dst, fn(groups)...)
	})
}

func replaceN(re *regexp.Regexp, subject string, limit int, repl func([]byte, []int) []byte) string {
	all := re.FindAllStringSubmatchIndex(subject, limit)
	if len(all) == 0 {
		return subject
	}

	out := make([]byte, 0, len(subject))
	last := 0

	for _, m := range all {
		out = append(out, subject[last:m[0]]...)
		out = repl(out, m)
		last = m[1]
	}

	return string(append(out, subject[last:]...))
}

// Remove removes every occurrence of each search term from subject.
func Remove(subject string, search ...string) string {
	for _, s := range search {
		subject = Replace(s, "", subject)
	}

	return subject
}

// RemoveFold is Remove ignoring case.
func RemoveFold(subject string, search ...string) string {
	return ReplaceManyFold(search, nil, subject)
}

// Reverse reverses the characters of value.
func Reverse(value string) string {
	r := []rune(value)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}

	return string(r)
}

// Substr returns the characters of s from start for length characters (to
// the end when length is omitted). Negative values count from the end.
func Substr(s string, start int, length ...int) string {
	if len(length) > 0 {
		return mbSubstr(s, start, &length[0])
	}

	return mbSubstr(s, start, nil)
}

// SubstrCount counts the non-overlapping occurrences of needle in the part
// of haystack selected by offset and length (see Substr).
func SubstrCount(haystack, needle string, offset int, length ...int) int {
	if needle == "" {
		return 0
	}

	return strings.Count(Substr(haystack, offset, length...), needle)
}

// SubstrReplace replaces the characters of s starting at offset (for length
// characters, or to the end) with replace.
func SubstrReplace(s, replace string, offset int, length ...int) string {
	l := runeCount(s)
	if len(length) > 0 {
		l = length[0]
	}

	return mbSubstr(s, 0, intPtr(offset)) + replace + mbSubstr(mbSubstr(s, offset, nil), l, nil)
}

// Swap replaces the keys of m found in subject with their values, longest
// key first and without re-replacing output (strtr semantics).
func Swap(m map[string]string, subject string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			keys = append(keys, k)
		}
	}

	if len(keys) == 0 {
		return subject
	}

	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}

		return keys[i] < keys[j]
	})

	pairs := make([]string, 0, 2*len(keys))
	for _, k := range keys {
		pairs = append(pairs, k, m[k])
	}

	return strings.NewReplacer(pairs...).Replace(subject)
}

// Take returns the first limit characters of s, or the last -limit
// characters when limit is negative.
func Take(s string, limit int) string {
	if limit < 0 {
		return mbSubstr(s, limit, nil)
	}

	return mbSubstr(s, 0, &limit)
}

// ToBase64 encodes s with standard, padded Base64.
func ToBase64(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

// FromBase64 decodes standard Base64, with or without padding.
func FromBase64(s string) (string, error) {
	enc := base64.StdEncoding
	if !strings.HasSuffix(s, "=") && len(s)%4 != 0 {
		enc = base64.RawStdEncoding
	}

	b, err := enc.DecodeString(s)
	if err != nil {
		return "", err
	}

	return string(b), nil
}

// Lcfirst lower-cases the first character of s.
func Lcfirst(s string) string {
	return mbLcfirst(s)
}

// Ucfirst upper-cases (title-cases) the first character of s.
func Ucfirst(s string) string {
	return mbUcfirst(s)
}

// Ucwords upper-cases the first lower-case letter of each word. Words are
// delimited by separators, which default to " \t\r\n\f\v".
func Ucwords(s string, separators ...string) string {
	seps := " \t\r\n\f\v"
	if len(separators) > 0 {
		seps = separators[0]
	}

	var b strings.Builder
	b.Grow(len(s))

	atStart := true

	for _, r := range s {
		if atStart && unicode.IsLower(r) {
			r = unicode.ToUpper(r)
		}

		b.WriteRune(r)
		atStart = strings.ContainsRune(seps, r)
	}

	return b.String()
}

// Ucsplit splits s before each upper-case letter.
func Ucsplit(s string) []string {
	out := []string{}
	start := 0

	for i, r := range s {
		if i > start && unicode.IsUpper(r) {
			out = append(out, s[start:i])
			start = i
		}
	}

	if start < len(s) {
		out = append(out, s[start:])
	}

	return out
}
