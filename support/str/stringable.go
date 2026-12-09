package str

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"hash/fnv"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Stringable is an immutable string value with fluent helper methods. Every
// method returns a new value; the zero value is the empty string.
type Stringable struct {
	value string
}

// Of returns a Stringable wrapping s.
func Of(s string) Stringable {
	return Stringable{value: s}
}

// String returns the underlying string.
func (s Stringable) String() string { return s.value }

// Value returns the underlying string.
func (s Stringable) Value() string { return s.value }

// ToString returns the underlying string.
func (s Stringable) ToString() string { return s.value }

// MarshalJSON encodes the value as a JSON string.
func (s Stringable) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.value)
}

// After returns the remainder after the first occurrence of search.
func (s Stringable) After(search string) Stringable { return Of(After(s.value, search)) }

// AfterLast returns the remainder after the last occurrence of search.
func (s Stringable) AfterLast(search string) Stringable { return Of(AfterLast(s.value, search)) }

// Append appends values.
func (s Stringable) Append(values ...string) Stringable {
	return Of(s.value + strings.Join(values, ""))
}

// Prepend prepends values.
func (s Stringable) Prepend(values ...string) Stringable {
	return Of(strings.Join(values, "") + s.value)
}

// NewLine appends count line feeds (default one).
func (s Stringable) NewLine(count ...int) Stringable {
	n := 1
	if len(count) > 0 {
		n = count[0]
	}

	return Of(s.value + strings.Repeat("\n", n))
}

// Ascii transliterates the value to ASCII.
func (s Stringable) Ascii(language ...string) Stringable { return Of(Ascii(s.value, language...)) }

// Transliterate converts the value to its closest ASCII representation.
func (s Stringable) Transliterate(unknown string, strict bool) Stringable {
	return Of(Transliterate(s.value, unknown, strict))
}

// Basename returns the trailing path component, without suffix when given.
func (s Stringable) Basename(suffix ...string) Stringable {
	return Of(basename(s.value, suffix...))
}

// Dirname returns the parent path, levels levels up (default 1).
func (s Stringable) Dirname(levels ...int) Stringable {
	n := 1
	if len(levels) > 0 {
		n = levels[0]
	}

	v := s.value
	for range n {
		v = dirname(v)
	}

	return Of(v)
}

// ClassBasename returns the last segment of a backslash- or slash-separated
// class path.
func (s Stringable) ClassBasename() Stringable {
	return Of(basename(strings.ReplaceAll(s.value, `\`, "/")))
}

// CharAt returns the character at index (see CharAt).
func (s Stringable) CharAt(index int) (string, bool) { return CharAt(s.value, index) }

// ChopStart removes the first matching prefix of needles.
func (s Stringable) ChopStart(needles ...string) Stringable {
	return Of(ChopStart(s.value, needles...))
}

// ChopEnd removes the first matching suffix of needles.
func (s Stringable) ChopEnd(needles ...string) Stringable { return Of(ChopEnd(s.value, needles...)) }

// Before returns the portion before the first occurrence of search.
func (s Stringable) Before(search string) Stringable { return Of(Before(s.value, search)) }

// BeforeLast returns the portion before the last occurrence of search.
func (s Stringable) BeforeLast(search string) Stringable { return Of(BeforeLast(s.value, search)) }

// Between returns the portion between from and the last to.
func (s Stringable) Between(from, to string) Stringable { return Of(Between(s.value, from, to)) }

// BetweenFirst returns the smallest portion between from and to.
func (s Stringable) BetweenFirst(from, to string) Stringable {
	return Of(BetweenFirst(s.value, from, to))
}

// Camel converts the value to camel case.
func (s Stringable) Camel() Stringable { return Of(Camel(s.value)) }

// Contains reports whether the value contains any of needles.
func (s Stringable) Contains(needles ...string) bool { return Contains(s.value, needles...) }

// ContainsFold is Contains ignoring case.
func (s Stringable) ContainsFold(needles ...string) bool { return ContainsFold(s.value, needles...) }

// ContainsAll reports whether the value contains all of needles.
func (s Stringable) ContainsAll(needles ...string) bool { return ContainsAll(s.value, needles...) }

// ContainsAllFold is ContainsAll ignoring case.
func (s Stringable) ContainsAllFold(needles ...string) bool {
	return ContainsAllFold(s.value, needles...)
}

// DoesntContain reports whether the value contains none of needles.
func (s Stringable) DoesntContain(needles ...string) bool { return DoesntContain(s.value, needles...) }

// DoesntContainFold is DoesntContain ignoring case.
func (s Stringable) DoesntContainFold(needles ...string) bool {
	return DoesntContainFold(s.value, needles...)
}

// ConvertCase converts the case of the value.
func (s Stringable) ConvertCase(mode CaseMode) Stringable { return Of(ConvertCase(s.value, mode)) }

// Counted returns the plural form for count with the count prepended.
func (s Stringable) Counted(count int) Stringable { return Of(Counted(s.value, count)) }

// Deduplicate collapses runs of characters (default a space).
func (s Stringable) Deduplicate(characters ...string) Stringable {
	return Of(Deduplicate(s.value, characters...))
}

// EndsWith reports whether the value ends with any of needles.
func (s Stringable) EndsWith(needles ...string) bool { return EndsWith(s.value, needles...) }

// DoesntEndWith reports whether the value ends with none of needles.
func (s Stringable) DoesntEndWith(needles ...string) bool { return DoesntEndWith(s.value, needles...) }

// Exactly reports whether the value equals other.
func (s Stringable) Exactly(other string) bool { return s.value == other }

// Excerpt extracts the text around phrase (see Excerpt).
func (s Stringable) Excerpt(phrase string, opts ...ExcerptOption) (string, bool) {
	return Excerpt(s.value, phrase, opts...)
}

// Explode splits the value on delimiter. A positive limit caps the number of
// parts (the last holds the rest); a negative limit drops that many parts
// from the end; 0 counts as 1.
func (s Stringable) Explode(delimiter string, limit ...int) []string {
	return explode(s.value, delimiter, limit...)
}

func explode(value, delimiter string, limit ...int) []string {
	if delimiter == "" {
		return []string{value}
	}

	if len(limit) == 0 {
		return strings.Split(value, delimiter)
	}

	l := limit[0]

	switch {
	case l > 0:
		return strings.SplitN(value, delimiter, l)
	case l == 0:
		return []string{value}
	default:
		parts := strings.Split(value, delimiter)
		if -l >= len(parts) {
			return []string{}
		}

		return parts[:len(parts)+l]
	}
}

// Split splits the value around matches of re. limit < 0 means no limit.
func (s Stringable) Split(re *regexp.Regexp, limit ...int) []string {
	n := -1
	if len(limit) > 0 && limit[0] > 0 {
		n = limit[0]
	}

	return re.Split(s.value, n)
}

// SplitLength splits the value into chunks of length characters.
func (s Stringable) SplitLength(length int) []string {
	r := []rune(s.value)
	if length < 1 || len(r) == 0 {
		return []string{}
	}

	out := make([]string, 0, (len(r)+length-1)/length)
	for i := 0; i < len(r); i += length {
		out = append(out, string(r[i:min(i+length, len(r))]))
	}

	return out
}

// Finish caps the value with a single instance of capValue.
func (s Stringable) Finish(capValue string) Stringable { return Of(Finish(s.value, capValue)) }

// Is reports whether the value matches the wildcard pattern.
func (s Stringable) Is(pattern string) bool { return Is(pattern, s.value) }

// IsFold is Is ignoring case.
func (s Stringable) IsFold(pattern string) bool { return IsFold(pattern, s.value) }

// IsASCII reports whether the value is 7-bit ASCII.
func (s Stringable) IsASCII() bool { return IsASCII(s.value) }

// IsJSON reports whether the value is valid JSON.
func (s Stringable) IsJSON() bool { return IsJSON(s.value) }

// IsURL reports whether the value is a valid URL.
func (s Stringable) IsURL(protocols ...string) bool { return IsURL(s.value, protocols...) }

// IsUUID reports whether the value is a UUID.
func (s Stringable) IsUUID() bool { return IsUUID(s.value) }

// IsUUIDVersion reports whether the value is a UUID of version.
func (s Stringable) IsUUIDVersion(version int) bool { return IsUUIDVersion(s.value, version) }

// IsULID reports whether the value is a ULID.
func (s Stringable) IsULID() bool { return IsULID(s.value) }

// IsEmpty reports whether the value is "".
func (s Stringable) IsEmpty() bool { return s.value == "" }

// IsNotEmpty reports whether the value is not "".
func (s Stringable) IsNotEmpty() bool { return s.value != "" }

// IsBlank reports whether the value is empty after trimming ASCII
// whitespace and NUL.
func (s Stringable) IsBlank() bool { return strings.Trim(s.value, phpWhitespace) == "" }

// IsNotBlank is the negation of IsBlank.
func (s Stringable) IsNotBlank() bool { return !s.IsBlank() }

// Kebab converts the value to kebab case.
func (s Stringable) Kebab() Stringable { return Of(Kebab(s.value)) }

// Length returns the number of characters.
func (s Stringable) Length() int { return Length(s.value) }

// Limit cuts the value to limit display columns.
func (s Stringable) Limit(limit int, end ...string) Stringable {
	return Of(Limit(s.value, limit, end...))
}

// LimitPreserveWords cuts the value without splitting words.
func (s Stringable) LimitPreserveWords(limit int, end ...string) Stringable {
	return Of(LimitPreserveWords(s.value, limit, end...))
}

// Lower converts the value to lower case.
func (s Stringable) Lower() Stringable { return Of(Lower(s.value)) }

// Markdown converts the value from GitHub-flavoured Markdown to HTML.
func (s Stringable) Markdown() (Stringable, error) {
	out, err := Markdown(s.value)

	return Of(out), err
}

// InlineMarkdown converts the value from inline Markdown to HTML.
func (s Stringable) InlineMarkdown() (Stringable, error) {
	out, err := InlineMarkdown(s.value)

	return Of(out), err
}

// Mask masks part of the value with char.
func (s Stringable) Mask(char string, index int, length ...int) Stringable {
	return Of(Mask(s.value, char, index, length...))
}

// Match returns the first match (or first group) of re.
func (s Stringable) Match(re *regexp.Regexp) Stringable { return Of(Match(re, s.value)) }

// IsMatch reports whether the value matches any of res.
func (s Stringable) IsMatch(res ...*regexp.Regexp) bool { return IsMatch(s.value, res...) }

// MatchAll returns every match (or first group) of re.
func (s Stringable) MatchAll(re *regexp.Regexp) []string { return MatchAll(re, s.value) }

// Test reports whether the value matches re.
func (s Stringable) Test(re *regexp.Regexp) bool { return re.MatchString(s.value) }

// Numbers keeps only the ASCII digits.
func (s Stringable) Numbers() Stringable { return Of(Numbers(s.value)) }

// PadBoth pads both sides to length characters.
func (s Stringable) PadBoth(length int, pad ...string) Stringable {
	return Of(PadBoth(s.value, length, pad...))
}

// PadLeft pads the left side to length characters.
func (s Stringable) PadLeft(length int, pad ...string) Stringable {
	return Of(PadLeft(s.value, length, pad...))
}

// PadRight pads the right side to length characters.
func (s Stringable) PadRight(length int, pad ...string) Stringable {
	return Of(PadRight(s.value, length, pad...))
}

// ParseCallback splits a "Class@method" callback.
func (s Stringable) ParseCallback(def string) (class, method string) {
	return ParseCallback(s.value, def)
}

// Pipe returns fn applied to the value.
func (s Stringable) Pipe(fn func(string) string) Stringable { return Of(fn(s.value)) }

// Tap calls fn with the value and returns the value unchanged.
func (s Stringable) Tap(fn func(Stringable)) Stringable {
	fn(s)

	return s
}

// Plural returns the plural form (count defaults to 2).
func (s Stringable) Plural(count ...int) Stringable { return Of(Plural(s.value, count...)) }

// PluralStudly pluralises the last word of a studly string.
func (s Stringable) PluralStudly(count ...int) Stringable {
	return Of(PluralStudly(s.value, count...))
}

// PluralPascal is an alias of PluralStudly.
func (s Stringable) PluralPascal(count ...int) Stringable {
	return Of(PluralPascal(s.value, count...))
}

// Position returns the character index of needle at or after offset.
func (s Stringable) Position(needle string, offset int) (int, bool) {
	return Position(s.value, needle, offset)
}

// Remove removes every occurrence of each search term.
func (s Stringable) Remove(search ...string) Stringable { return Of(Remove(s.value, search...)) }

// RemoveFold is Remove ignoring case.
func (s Stringable) RemoveFold(search ...string) Stringable {
	return Of(RemoveFold(s.value, search...))
}

// Reverse reverses the characters.
func (s Stringable) Reverse() Stringable { return Of(Reverse(s.value)) }

// Repeat repeats the value times times.
func (s Stringable) Repeat(times int) Stringable { return Of(Repeat(s.value, times)) }

// Replace replaces every search with replace.
func (s Stringable) Replace(search, replace string) Stringable {
	return Of(Replace(search, replace, s.value))
}

// ReplaceFold is Replace ignoring case.
func (s Stringable) ReplaceFold(search, replace string) Stringable {
	return Of(ReplaceFold(search, replace, s.value))
}

// ReplaceMany replaces search[i] with replace[i] in turn.
func (s Stringable) ReplaceMany(search, replace []string) Stringable {
	return Of(ReplaceMany(search, replace, s.value))
}

// ReplaceArray replaces search sequentially with the elements of replace.
func (s Stringable) ReplaceArray(search string, replace []string) Stringable {
	return Of(ReplaceArray(search, replace, s.value))
}

// ReplaceFirst replaces the first occurrence of search.
func (s Stringable) ReplaceFirst(search, replace string) Stringable {
	return Of(ReplaceFirst(search, replace, s.value))
}

// ReplaceStart replaces search when the value starts with it.
func (s Stringable) ReplaceStart(search, replace string) Stringable {
	return Of(ReplaceStart(search, replace, s.value))
}

// ReplaceLast replaces the last occurrence of search.
func (s Stringable) ReplaceLast(search, replace string) Stringable {
	return Of(ReplaceLast(search, replace, s.value))
}

// ReplaceEnd replaces search when the value ends with it.
func (s Stringable) ReplaceEnd(search, replace string) Stringable {
	return Of(ReplaceEnd(search, replace, s.value))
}

// ReplaceMatches replaces matches of re with the template replace. limit < 0
// (or omitted) replaces every match.
func (s Stringable) ReplaceMatches(re *regexp.Regexp, replace string, limit ...int) Stringable {
	return Of(ReplaceMatches(re, replace, s.value, limitOr(limit)))
}

// ReplaceMatchesFunc replaces matches of re with fn of the match groups.
func (s Stringable) ReplaceMatchesFunc(re *regexp.Regexp, fn func([]string) string, limit ...int) Stringable {
	return Of(ReplaceMatchesFunc(re, fn, s.value, limitOr(limit)))
}

func limitOr(limit []int) int {
	if len(limit) == 0 {
		return -1
	}

	return limit[0]
}

// Scan parses the value according to a sscanf-style format (see Scan).
func (s Stringable) Scan(format string) []string { return Scan(s.value, format) }

// Squish collapses inner whitespace and trims the ends.
func (s Stringable) Squish() Stringable { return Of(Squish(s.value)) }

// Start begins the value with a single instance of prefix.
func (s Stringable) Start(prefix string) Stringable { return Of(Start(s.value, prefix)) }

// StripTags removes HTML and PHP tags, keeping allowed ones.
func (s Stringable) StripTags(allowed ...string) Stringable {
	return Of(StripTags(s.value, allowed...))
}

// Upper converts the value to upper case.
func (s Stringable) Upper() Stringable { return Of(Upper(s.value)) }

// Title converts the value to title case.
func (s Stringable) Title() Stringable { return Of(Title(s.value)) }

// Headline converts the value to space-separated capitalised words.
func (s Stringable) Headline() Stringable { return Of(Headline(s.value)) }

// Initials returns the first letter of each word.
func (s Stringable) Initials(capitalize bool) Stringable { return Of(Initials(s.value, capitalize)) }

// Apa converts the value to APA-style title case.
func (s Stringable) Apa() Stringable { return Of(Apa(s.value)) }

// Singular returns the singular form.
func (s Stringable) Singular() Stringable { return Of(Singular(s.value)) }

// Slug converts the value to a URL slug.
func (s Stringable) Slug(separator ...string) Stringable { return Of(Slug(s.value, separator...)) }

// SlugWith converts the value to a URL slug with explicit options.
func (s Stringable) SlugWith(o SlugOptions) Stringable { return Of(SlugWith(s.value, o)) }

// Snake converts the value to snake case.
func (s Stringable) Snake(delimiter ...string) Stringable { return Of(Snake(s.value, delimiter...)) }

// StartsWith reports whether the value starts with any of needles.
func (s Stringable) StartsWith(needles ...string) bool { return StartsWith(s.value, needles...) }

// DoesntStartWith reports whether the value starts with none of needles.
func (s Stringable) DoesntStartWith(needles ...string) bool {
	return DoesntStartWith(s.value, needles...)
}

// Studly converts the value to studly caps.
func (s Stringable) Studly() Stringable { return Of(Studly(s.value)) }

// StudlyNormalize converts the value to studly caps, lower-casing acronyms.
func (s Stringable) StudlyNormalize() Stringable { return Of(StudlyNormalize(s.value)) }

// Pascal is an alias of Studly.
func (s Stringable) Pascal() Stringable { return Of(Pascal(s.value)) }

// Substr returns a portion of the value by character offsets.
func (s Stringable) Substr(start int, length ...int) Stringable {
	return Of(Substr(s.value, start, length...))
}

// SubstrCount counts occurrences of needle.
func (s Stringable) SubstrCount(needle string, offset int, length ...int) int {
	return SubstrCount(s.value, needle, offset, length...)
}

// SubstrReplace replaces a portion of the value.
func (s Stringable) SubstrReplace(replace string, offset int, length ...int) Stringable {
	return Of(SubstrReplace(s.value, replace, offset, length...))
}

// Swap replaces the keys of m with their values (strtr semantics).
func (s Stringable) Swap(m map[string]string) Stringable { return Of(Swap(m, s.value)) }

// Take returns the first (or, when negative, last) limit characters.
func (s Stringable) Take(limit int) Stringable { return Of(Take(s.value, limit)) }

// Trim trims whitespace and invisible characters, or chars when given.
func (s Stringable) Trim(chars ...string) Stringable { return Of(Trim(s.value, chars...)) }

// Ltrim trims the start of the value.
func (s Stringable) Ltrim(chars ...string) Stringable { return Of(Ltrim(s.value, chars...)) }

// Rtrim trims the end of the value.
func (s Stringable) Rtrim(chars ...string) Stringable { return Of(Rtrim(s.value, chars...)) }

// Lcfirst lower-cases the first character.
func (s Stringable) Lcfirst() Stringable { return Of(Lcfirst(s.value)) }

// Ucfirst upper-cases the first character.
func (s Stringable) Ucfirst() Stringable { return Of(Ucfirst(s.value)) }

// Ucwords upper-cases the first letter of each word.
func (s Stringable) Ucwords(separators ...string) Stringable {
	return Of(Ucwords(s.value, separators...))
}

// Ucsplit splits the value before each upper-case letter.
func (s Stringable) Ucsplit() []string { return Ucsplit(s.value) }

// Words limits the value to a number of words.
func (s Stringable) Words(words int, end ...string) Stringable {
	return Of(Words(s.value, words, end...))
}

// WordCount counts the words of the value.
func (s Stringable) WordCount(characters ...string) int { return WordCount(s.value, characters...) }

// WordWrap wraps the value to width characters.
func (s Stringable) WordWrap(width int, brk string, cut bool) Stringable {
	return Of(WordWrap(s.value, width, brk, cut))
}

// Wrap surrounds the value with before and after (default before).
func (s Stringable) Wrap(before string, after ...string) Stringable {
	return Of(Wrap(s.value, before, after...))
}

// Unwrap removes before and after (default before) from the ends.
func (s Stringable) Unwrap(before string, after ...string) Stringable {
	return Of(Unwrap(s.value, before, after...))
}

// ToBase64 encodes the value with Base64.
func (s Stringable) ToBase64() Stringable { return Of(ToBase64(s.value)) }

// FromBase64 decodes the value from Base64.
func (s Stringable) FromBase64() (Stringable, error) {
	out, err := FromBase64(s.value)

	return Of(out), err
}

// ErrUnsupportedHash is returned by Hash for an unknown algorithm.
var ErrUnsupportedHash = errors.New("str: unsupported hash algorithm")

// Hash returns the lower-case hex digest of the value. Supported algorithms
// are md5, sha1, sha224, sha256, sha384, sha512, crc32b, fnv132, fnv1a32,
// fnv164 and fnv1a64.
func (s Stringable) Hash(algorithm string) (Stringable, error) {
	var h hash.Hash

	switch strings.ToLower(algorithm) {
	case "md5":
		h = md5.New()
	case "sha1":
		h = sha1.New()
	case "sha224":
		h = sha256.New224()
	case "sha256":
		h = sha256.New()
	case "sha384":
		h = sha512.New384()
	case "sha512":
		h = sha512.New()
	case "crc32b":
		h = crc32.NewIEEE()
	case "fnv132":
		h = fnv.New32()
	case "fnv1a32":
		h = fnv.New32a()
	case "fnv164":
		h = fnv.New64()
	case "fnv1a64":
		h = fnv.New64a()
	default:
		return Stringable{}, fmt.Errorf("%w: %s", ErrUnsupportedHash, algorithm)
	}

	_, _ = h.Write([]byte(s.value))

	return Of(hex.EncodeToString(h.Sum(nil))), nil
}

// ToInteger parses a leading integer in base (default 10) like PHP intval:
// leading whitespace and a sign are accepted, parsing stops at the first
// invalid character, and no digits give 0. Base 0 detects 0x, 0o, 0b and 0
// prefixes. Out-of-range values saturate.
func (s Stringable) ToInteger(base ...int) int {
	b := 10
	if len(base) > 0 {
		b = base[0]
	}

	return parseIntPrefix(s.value, b)
}

// ToFloat parses the longest leading decimal number like a PHP float cast;
// no number gives 0.
func (s Stringable) ToFloat() float64 {
	v := strings.TrimLeft(s.value, " \t\n\r\v\f")
	end := floatPrefixLen(v)

	f, err := strconv.ParseFloat(v[:end], 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0
	}

	return f
}

// ToBoolean reports whether the value is "1", "true", "on" or "yes"
// (ignoring case and surrounding whitespace).
func (s Stringable) ToBoolean() bool {
	switch strings.ToLower(strings.TrimSpace(s.value)) {
	case "1", "true", "on", "yes":
		return true
	default:
		return false
	}
}

// ToDate parses the value with the given time layout (default RFC 3339).
func (s Stringable) ToDate(layout ...string) (time.Time, error) {
	l := time.RFC3339
	if len(layout) > 0 {
		l = layout[0]
	}

	return time.Parse(l, s.value)
}

// ---------------------------------------------------------------------------
// Conditionals

// Callback transforms a Stringable inside a conditional.
type Callback func(Stringable) Stringable

// When returns fn(s) when cond is true, otherwise def(s) when def is given,
// otherwise s.
func (s Stringable) When(cond bool, fn Callback, def ...Callback) Stringable {
	if cond {
		return fn(s)
	}

	if len(def) > 0 && def[0] != nil {
		return def[0](s)
	}

	return s
}

// Unless is When with the condition negated.
func (s Stringable) Unless(cond bool, fn Callback, def ...Callback) Stringable {
	return s.When(!cond, fn, def...)
}

// WhenContains applies fn when the value contains any of needles.
func (s Stringable) WhenContains(needles []string, fn Callback, def ...Callback) Stringable {
	return s.When(s.Contains(needles...), fn, def...)
}

// WhenContainsAll applies fn when the value contains all of needles.
func (s Stringable) WhenContainsAll(needles []string, fn Callback, def ...Callback) Stringable {
	return s.When(s.ContainsAll(needles...), fn, def...)
}

// WhenEmpty applies fn when the value is empty.
func (s Stringable) WhenEmpty(fn Callback, def ...Callback) Stringable {
	return s.When(s.IsEmpty(), fn, def...)
}

// WhenNotEmpty applies fn when the value is not empty.
func (s Stringable) WhenNotEmpty(fn Callback, def ...Callback) Stringable {
	return s.When(s.IsNotEmpty(), fn, def...)
}

// WhenEndsWith applies fn when the value ends with any of needles.
func (s Stringable) WhenEndsWith(needles []string, fn Callback, def ...Callback) Stringable {
	return s.When(s.EndsWith(needles...), fn, def...)
}

// WhenDoesntEndWith applies fn when the value ends with none of needles.
func (s Stringable) WhenDoesntEndWith(needles []string, fn Callback, def ...Callback) Stringable {
	return s.When(s.DoesntEndWith(needles...), fn, def...)
}

// WhenExactly applies fn when the value equals other.
func (s Stringable) WhenExactly(other string, fn Callback, def ...Callback) Stringable {
	return s.When(s.Exactly(other), fn, def...)
}

// WhenNotExactly applies fn when the value differs from other.
func (s Stringable) WhenNotExactly(other string, fn Callback, def ...Callback) Stringable {
	return s.When(!s.Exactly(other), fn, def...)
}

// WhenIs applies fn when the value matches the wildcard pattern.
func (s Stringable) WhenIs(pattern string, fn Callback, def ...Callback) Stringable {
	return s.When(s.Is(pattern), fn, def...)
}

// WhenIsASCII applies fn when the value is 7-bit ASCII.
func (s Stringable) WhenIsASCII(fn Callback, def ...Callback) Stringable {
	return s.When(s.IsASCII(), fn, def...)
}

// WhenIsUUID applies fn when the value is a UUID.
func (s Stringable) WhenIsUUID(fn Callback, def ...Callback) Stringable {
	return s.When(s.IsUUID(), fn, def...)
}

// WhenIsULID applies fn when the value is a ULID.
func (s Stringable) WhenIsULID(fn Callback, def ...Callback) Stringable {
	return s.When(s.IsULID(), fn, def...)
}

// WhenStartsWith applies fn when the value starts with any of needles.
func (s Stringable) WhenStartsWith(needles []string, fn Callback, def ...Callback) Stringable {
	return s.When(s.StartsWith(needles...), fn, def...)
}

// WhenDoesntStartWith applies fn when the value starts with none of needles.
func (s Stringable) WhenDoesntStartWith(needles []string, fn Callback, def ...Callback) Stringable {
	return s.When(s.DoesntStartWith(needles...), fn, def...)
}

// WhenTest applies fn when the value matches re.
func (s Stringable) WhenTest(re *regexp.Regexp, fn Callback, def ...Callback) Stringable {
	return s.When(s.Test(re), fn, def...)
}

// ---------------------------------------------------------------------------
// Helpers

// basename is PHP basename for '/'-separated paths.
func basename(p string, suffix ...string) string {
	p = strings.TrimRight(p, "/")
	if p == "" {
		return ""
	}

	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}

	if len(suffix) > 0 && suffix[0] != "" && p != suffix[0] {
		p = strings.TrimSuffix(p, suffix[0])
	}

	return p
}

// dirname is PHP dirname for '/'-separated paths.
func dirname(p string) string {
	if p == "" {
		return ""
	}

	t := strings.TrimRight(p, "/")
	if t == "" {
		return "/"
	}

	i := strings.LastIndexByte(t, '/')
	if i < 0 {
		return "."
	}

	t = strings.TrimRight(t[:i], "/")
	if t == "" {
		return "/"
	}

	return t
}

func parseIntPrefix(s string, base int) int {
	s = strings.TrimLeft(s, " \t\n\r\v\f")

	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}

	lower := strings.ToLower(s)

	switch {
	case base == 0 && (strings.HasPrefix(lower, "0x")):
		base, s = 16, s[2:]
	case base == 0 && (strings.HasPrefix(lower, "0o")):
		base, s = 8, s[2:]
	case base == 0 && (strings.HasPrefix(lower, "0b")):
		base, s = 2, s[2:]
	case base == 0 && strings.HasPrefix(s, "0"):
		base = 8
	case base == 0:
		base = 10
	case base == 16 && strings.HasPrefix(lower, "0x"),
		base == 8 && strings.HasPrefix(lower, "0o"),
		base == 2 && strings.HasPrefix(lower, "0b"):
		s = s[2:]
	}

	if base < 2 || base > 36 {
		return 0
	}

	var n uint64

	limit := uint64(math.MaxInt64)
	if neg {
		limit++
	}

	for i := 0; i < len(s); i++ {
		d := digitValue(s[i])
		if d >= base {
			break
		}

		n = n*uint64(base) + uint64(d)
		if n > limit {
			n = limit

			break
		}
	}

	if neg {
		if n == uint64(math.MaxInt64)+1 {
			return math.MinInt64
		}

		return -int(n)
	}

	return int(n)
}

func digitValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'Z':
		return int(c-'A') + 10
	default:
		return 99
	}
}

// floatPrefixLen returns the length of the longest prefix of s that is a
// decimal floating-point number.
func floatPrefixLen(s string) int {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}

	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}

	if i < len(s) && s[i] == '.' {
		j := i + 1
		frac := 0

		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
			frac++
		}

		if digits+frac > 0 {
			i = j
			digits += frac
		}
	}

	if digits == 0 {
		return 0
	}

	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}

		k := j
		for k < len(s) && s[k] >= '0' && s[k] <= '9' {
			k++
		}

		if k > j {
			i = k
		}
	}

	return i
}
