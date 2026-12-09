package inflector

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// ErrUnsupportedLanguage is returned by UseLanguage for any language other
// than English, the only rule set the port ships.
var ErrUnsupportedLanguage = errors.New("inflector: unsupported language")

var (
	englishOnce     sync.Once
	pluralRuleset   *ruleset
	singularRuleset *ruleset
)

func rules() (plural, singular *ruleset) {
	englishOnce.Do(func() {
		pluralRuleset, singularRuleset = newEnglish()
	})

	return pluralRuleset, singularRuleset
}

// uncountable holds the extra words the pluralizer never changes, in lower
// case. It is copied on write so readers never lock.
var uncountable atomic.Pointer[map[string]struct{}]

func init() {
	m := map[string]struct{}{"recommended": {}, "related": {}}
	uncountable.Store(&m)
}

// AddUncountable registers words the pluralizer must leave unchanged. It is
// meant for boot time; it is safe to call concurrently with Plural.
func AddUncountable(words ...string) {
	for {
		old := uncountable.Load()
		next := make(map[string]struct{}, len(*old)+len(words))
		for w := range *old {
			next[w] = struct{}{}
		}

		for _, w := range words {
			next[strings.ToLower(w)] = struct{}{}
		}

		if uncountable.CompareAndSwap(old, &next) {
			return
		}
	}
}

// Uncountable reports whether value is one of the registered uncountable
// words (compared case-insensitively).
func Uncountable(value string) bool {
	_, ok := (*uncountable.Load())[strings.ToLower(value)]

	return ok
}

// UseLanguage selects the inflector language. Only "english" is supported.
func UseLanguage(language string) error {
	if strings.EqualFold(language, "english") {
		return nil
	}

	return ErrUnsupportedLanguage
}

// Pluralize returns the plural of word using the English rules only, with no
// count handling and no case matching.
func Pluralize(word string) string {
	if v, ok := pluralCache.get(word); ok {
		return v
	}

	p, _ := rules()
	v := p.inflect(word)
	pluralCache.put(word, v)

	return v
}

// Singularize returns the singular of word using the English rules only,
// with no case matching.
func Singularize(word string) string {
	if v, ok := singularCache.get(word); ok {
		return v
	}

	_, s := rules()
	v := s.inflect(word)
	singularCache.put(word, v)

	return v
}

// maxCached bounds each word cache. Once full, new words are computed but
// not stored, so memory stays bounded whatever the input.
const maxCached = 1024

var pluralCache, singularCache boundedCache

// boundedCache is a concurrent map that stops growing at maxCached entries.
type boundedCache struct {
	m sync.Map
	n atomic.Int64
}

func (c *boundedCache) get(k string) (string, bool) {
	v, ok := c.m.Load(k)
	if !ok {
		return "", false
	}

	return v.(string), true // only strings are stored
}

func (c *boundedCache) put(k, v string) {
	if c.n.Load() >= maxCached {
		return
	}

	if _, loaded := c.m.LoadOrStore(k, v); !loaded {
		c.n.Add(1)
	}
}

// Plural returns the plural form of an English word for count. A count of 1
// or -1, an uncountable word, or a word that does not end in a letter or
// digit is returned unchanged. The result follows the case of value.
func Plural(value string, count int) string {
	if count == 1 || count == -1 || Uncountable(value) || !endsInWordChar(value) {
		return value
	}

	return matchCase(Pluralize(value), value)
}

// Singular returns the singular form of an English word, following the case
// of value.
func Singular(value string) string {
	return matchCase(Singularize(value), value)
}

// endsInWordChar mirrors the source check /^(.*)[A-Za-z0-9\x{0080}-\x{FFFF}]$/u.
func endsInWordChar(value string) bool {
	r, size := utf8.DecodeLastRuneInString(value)
	if size == 0 || (r == utf8.RuneError && size == 1) {
		return false
	}

	switch {
	case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		return true
	default:
		return r >= 0x80 && r <= 0xFFFF
	}
}

// matchCase gives value the case of comparison when comparison is entirely
// lower case, entirely upper case, first-letter capitalised or word
// capitalised, in that order.
func matchCase(value, comparison string) string {
	if strings.ToLower(comparison) == comparison {
		return strings.ToLower(value)
	}

	if strings.ToUpper(comparison) == comparison {
		return strings.ToUpper(value)
	}

	if asciiUcfirst(comparison) == comparison {
		return asciiUcfirst(value)
	}

	if asciiUcwords(comparison) == comparison {
		return asciiUcwords(value)
	}

	return value
}

func asciiUcfirst(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}

	return string(s[0]-'a'+'A') + s[1:]
}

func asciiUcwords(s string) string {
	b := []byte(s)
	prevSep := true

	for i, c := range b {
		if prevSep && c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}

		prevSep = c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v'
	}

	return string(b)
}
