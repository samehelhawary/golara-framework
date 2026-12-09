package str

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Ascii transliterates value to ASCII. Characters are mapped through a
// language table (language defaults to "en"), then a general table, then
// Unicode compatibility decomposition with accents removed. Characters with
// no ASCII form are dropped.
func Ascii(value string, language ...string) string {
	if isASCII(value) {
		return value
	}

	lang := "en"
	if len(language) > 0 {
		lang = language[0]
	}

	return transliterate(value, languageTable(lang), "", true)
}

// Transliterate converts s to its closest ASCII representation, replacing
// characters with no ASCII form by unknown (default "?"). strict is accepted
// for parity with the source; both modes use the same tables.
func Transliterate(s string, unknown string, strict bool) string {
	_ = strict

	if isASCII(s) {
		return s
	}

	return transliterate(s, nil, unknown, false)
}

func transliterate(s string, lang map[rune]string, unknown string, drop bool) string {
	var (
		b   strings.Builder
		buf []byte
	)

	b.Grow(len(s))

	for _, r := range s {
		if r < utf8.RuneSelf {
			b.WriteRune(r)

			continue
		}

		if out, ok := lookupASCII(r, lang); ok {
			b.WriteString(out)

			continue
		}

		buf = norm.NFKD.AppendString(buf[:0], string(r))
		if out, ok := asciiOnly(buf); ok {
			b.Write(out)

			continue
		}

		if !drop {
			b.WriteString(unknown)
		}
	}

	return b.String()
}

// lookupASCII maps r through the language table, then the general table.
// Upper-case letters are looked up by their lower-case form and the result
// is capitalised.
func lookupASCII(r rune, lang map[rune]string) (string, bool) {
	if out, ok := lang[r]; ok {
		return out, true
	}

	if out, ok := asciiTable[r]; ok {
		return out, true
	}

	lower := unicode.ToLower(r)
	if lower == r {
		return "", false
	}

	out, ok := lang[lower]
	if !ok {
		out, ok = asciiTable[lower]
	}

	if !ok || out == "" {
		return out, ok
	}

	return strings.ToUpper(out[:1]) + out[1:], true
}

// asciiOnly drops combining marks from a decomposed character and reports
// whether what is left is non-empty ASCII.
func asciiOnly(decomposed []byte) ([]byte, bool) {
	out := decomposed[:0]

	for i := 0; i < len(decomposed); {
		r, size := utf8.DecodeRune(decomposed[i:])

		switch {
		case r < utf8.RuneSelf:
			out = append(out, byte(r))
		case unicode.Is(unicode.Mn, r):
		default:
			return nil, false
		}

		i += size
	}

	return out, len(out) > 0
}

func languageTable(lang string) map[rune]string {
	lang = strings.ToLower(lang)
	if i := strings.IndexAny(lang, "_-"); i > 0 {
		lang = lang[:i]
	}

	return languageTables[lang]
}

var languageTables = map[string]map[rune]string{
	"de": {'ä': "ae", 'ö': "oe", 'ü': "ue", 'ß': "ss"},
	"bg": {
		'щ': "sht", 'ъ': "a", 'ь': "y", 'ю': "yu", 'я': "ya", 'й': "y",
		'х': "h", 'ц': "ts", 'ж': "zh", 'ч': "ch", 'ш': "sh",
	},
	"uk": {'г': "h", 'ґ': "g", 'и': "y", 'і': "i", 'ї': "yi", 'є': "ye", 'щ': "shch"},
	"da": {'æ': "ae", 'ø': "oe", 'å': "aa"},
	"nb": {'æ': "ae", 'ø': "oe", 'å': "aa"},
	"sv": {'ä': "a", 'ö': "o", 'å': "a"},
	"fi": {'ä': "a", 'ö': "o"},
	"tr": {'ı': "i", 'ğ': "g", 'ş': "s", 'ç': "c", 'ö': "o", 'ü': "u"},
}

// asciiTable maps characters that have no useful compatibility
// decomposition. Keys are lower case where a case pair exists.
var asciiTable = map[rune]string{
	// Latin
	'æ': "ae", 'ø': "o", 'đ': "d", 'ð': "d", 'ł': "l", 'ß': "ss", 'þ': "th",
	'œ': "oe", 'ı': "i", 'ħ': "h", 'ŀ': "l", 'ĸ': "k", 'ŋ': "n", 'ƒ': "f",
	'ə': "e", 'ŧ': "t", 'ɐ': "a", 'ɑ': "a", 'Æ': "AE", 'Œ': "OE", 'Þ': "TH",

	// Punctuation and symbols
	'‘': "'", '’': "'", '‚': "'", '‛': "'", '“': `"`, '”': `"`, '„': `"`,
	'‟': `"`, '–': "-", '—': "-", '―': "-", '‐': "-", '‑': "-", '«': "<<",
	'»': ">>", '‹': "<", '›': ">", '•': "*", '·': ".", '×': "x", '÷': "/",
	'©': "(c)", '®': "(r)", '°': "0", '€': "EUR", '£': "GBP", '¥': "JPY",
	'¢': "c", '¡': "!", '¿': "?",

	// Enclosed alphanumerics without a compatibility decomposition
	'⓫': "11", '⓬': "12", '⓭': "13", '⓮': "14", '⓯': "15", '⓰': "16",
	'⓱': "17", '⓲': "18", '⓳': "19", '⓴': "20", '⓵': "1", '⓶': "2",
	'⓷': "3", '⓸': "4", '⓹': "5", '⓺': "6", '⓻': "7", '⓼': "8", '⓽': "9",
	'⓾': "10", '⓿': "0", '❶': "1", '❷': "2", '❸': "3", '❹': "4", '❺': "5",
	'❻': "6", '❼': "7", '❽': "8", '❾': "9", '❿': "10",

	// Cyrillic
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "yo",
	'ж': "zh", 'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m",
	'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u",
	'ф': "f", 'х': "h", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch", 'ъ': "",
	'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya", 'є': "ye", 'і': "i",
	'ї': "yi", 'ґ': "g", 'ў': "u", 'ђ': "dj", 'ј': "j", 'љ': "lj", 'њ': "nj",
	'ћ': "c", 'џ': "dz", 'ѓ': "gj", 'ќ': "kj", 'ѕ': "dz",

	// Greek
	'α': "a", 'β': "b", 'γ': "g", 'δ': "d", 'ε': "e", 'ζ': "z", 'η': "i",
	'θ': "th", 'ι': "i", 'κ': "k", 'λ': "l", 'μ': "m", 'ν': "n", 'ξ': "x",
	'ο': "o", 'π': "p", 'ρ': "r", 'σ': "s", 'ς': "s", 'τ': "t", 'υ': "y",
	'φ': "f", 'χ': "ch", 'ψ': "ps", 'ω': "o",

	// Arabic and Persian
	'ا': "a", 'أ': "a", 'إ': "i", 'آ': "aa", 'ب': "b", 'ت': "t", 'ث': "th",
	'ج': "j", 'ح': "h", 'خ': "kh", 'د': "d", 'ذ': "th", 'ر': "r", 'ز': "z",
	'س': "s", 'ش': "sh", 'ص': "s", 'ض': "d", 'ط': "t", 'ظ': "th", 'ع': "aa",
	'غ': "gh", 'ف': "f", 'ق': "k", 'ك': "k", 'ل': "l", 'م': "m", 'ن': "n",
	'ه': "h", 'و': "o", 'ي': "y", 'ى': "a", 'ة': "h", 'ء': "", 'ؤ': "o",
	'ئ': "e", 'پ': "p", 'چ': "ch", 'ژ': "zh", 'گ': "g", 'ک': "k", 'ی': "y",
	'٠': "0", '١': "1", '٢': "2", '٣': "3", '٤': "4", '٥': "5", '٦': "6",
	'٧': "7", '٨': "8", '٩': "9", '۰': "0", '۱': "1", '۲': "2", '۳': "3",
	'۴': "4", '۵': "5", '۶': "6", '۷': "7", '۸': "8", '۹': "9",

	// Hebrew
	'א': "a", 'ב': "b", 'ג': "g", 'ד': "d", 'ה': "h", 'ו': "v", 'ז': "z",
	'ח': "h", 'ט': "t", 'י': "y", 'כ': "k", 'ך': "k", 'ל': "l", 'מ': "m",
	'ם': "m", 'נ': "n", 'ן': "n", 'ס': "s", 'ע': "e", 'פ': "p", 'ף': "p",
	'צ': "ts", 'ץ': "ts", 'ק': "k", 'ר': "r", 'ש': "sh", 'ת': "t",
}

// SlugOptions configures SlugWith. It is used as given: start from
// DefaultSlugOptions to keep the defaults.
type SlugOptions struct {
	// Separator joins words; "" joins them directly.
	Separator string
	// Language selects the transliteration table; "" skips transliteration
	// and keeps non-ASCII letters.
	Language string
	// Dictionary replaces each key with the value surrounded by separators.
	Dictionary map[string]string
}

// DefaultSlugOptions returns the defaults Slug uses: "-", "en" and
// {"@": "at"}.
func DefaultSlugOptions() SlugOptions {
	return SlugOptions{Separator: "-", Language: "en", Dictionary: map[string]string{"@": "at"}}
}

// Slug generates a URL-friendly slug from title. separator defaults to "-".
func Slug(title string, separator ...string) string {
	o := DefaultSlugOptions()
	if len(separator) > 0 {
		o.Separator = separator[0]
	}

	return SlugWith(title, o)
}

// SlugWith generates a slug with explicit options.
func SlugWith(title string, o SlugOptions) string {
	sep := o.Separator

	if o.Language != "" {
		title = Ascii(title, o.Language)
	}

	flip := "_"
	if sep != "-" {
		flip = "-"
	}

	title = collapseRuns(title, flip, sep)

	if len(o.Dictionary) > 0 {
		keys := make([]string, 0, len(o.Dictionary))
		for k := range o.Dictionary {
			keys = append(keys, k)
		}

		sort.Slice(keys, func(i, j int) bool {
			if len(keys[i]) != len(keys[j]) {
				return len(keys[i]) > len(keys[j])
			}

			return keys[i] < keys[j]
		})

		for _, k := range keys {
			title = Replace(k, sep+o.Dictionary[k]+sep, title)
		}
	}

	var b strings.Builder
	b.Grow(len(title))

	pending := false

	for _, r := range strings.ToLower(title) {
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			if pending && b.Len() > 0 {
				b.WriteString(sep)
			}

			pending = false

			b.WriteRune(r)
		case isSpace(r) || (sep != "" && strings.ContainsRune(sep, r)):
			pending = true
		}
	}

	return b.String()
}

// collapseRuns replaces every run of the characters in set with repl.
func collapseRuns(s, set, repl string) string {
	if !strings.ContainsAny(s, set) {
		return s
	}

	var b strings.Builder
	b.Grow(len(s))

	in := false

	for _, r := range s {
		if strings.ContainsRune(set, r) {
			if !in {
				b.WriteString(repl)
			}

			in = true

			continue
		}

		in = false

		b.WriteRune(r)
	}

	return b.String()
}
