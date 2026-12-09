package str

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/width"
)

// Words limits value to the given number of words, appending end (default
// "...") when it was cut. A limit below 1 returns value unchanged.
func Words(value string, words int, end ...string) string {
	e := endOr(end)
	if words < 1 {
		return value
	}

	i := skipSpace(value, 0)
	if i == len(value) {
		return value
	}

	for n := 0; n < words && i < len(value); n++ {
		for i < len(value) {
			r, size := utf8.DecodeRuneInString(value[i:])
			if isSpace(r) {
				break
			}

			i += size
		}

		i = skipSpace(value, i)
	}

	if i == len(value) {
		return value
	}

	return strings.TrimRight(value[:i], phpWhitespace) + e
}

func skipSpace(s string, i int) int {
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !isSpace(r) {
			break
		}

		i += size
	}

	return i
}

func endOr(end []string) string {
	if len(end) == 0 {
		return "..."
	}

	return end[0]
}

// runeWidth is the display width used by mb_strwidth: 2 for East Asian wide
// and fullwidth characters, 1 otherwise.
func runeWidth(r rune) int {
	if r < 0x1100 {
		return 1
	}

	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	default:
		return 1
	}
}

func strWidth(s string) int {
	if isASCII(s) {
		return len(s)
	}

	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}

	return w
}

// strimWidth returns the longest prefix of s whose display width is at most
// limit.
func strimWidth(s string, limit int) string {
	w := 0
	for i, r := range s {
		w += runeWidth(r)
		if w > limit {
			return s[:i]
		}
	}

	return s
}

// Limit cuts value to limit display columns (wide characters count twice)
// and appends end (default "...") when it was cut.
func Limit(value string, limit int, end ...string) string {
	if strWidth(value) <= limit {
		return value
	}

	return strings.TrimRight(strimWidth(value, limit), phpWhitespace) + endOr(end)
}

var newlines = regexp.MustCompile(`[\n\r]+`)

// LimitPreserveWords is Limit without cutting through a word: tags are
// stripped, newlines become spaces, and the cut falls back to the last
// whitespace before limit.
func LimitPreserveWords(value string, limit int, end ...string) string {
	if strWidth(value) <= limit {
		return value
	}

	e := endOr(end)
	value = strings.Trim(newlines.ReplaceAllString(StripTags(value), " "), phpWhitespace)
	trimmed := strings.TrimRight(strimWidth(value, limit), phpWhitespace)

	if mbSubstr(value, limit, intPtr(1)) == " " {
		return trimmed + e
	}

	if i := strings.LastIndexAny(trimmed, " \t\n\v\f\r"); i >= 0 {
		trimmed = trimmed[:i]
	}

	return trimmed + e
}

// WordCount counts words the way PHP str_word_count does: runs of ASCII
// letters, apostrophes and hyphens, plus any bytes listed in characters.
func WordCount(s string, characters ...string) int {
	var mask [256]bool
	if len(characters) > 0 {
		chars := expandCharlist(characters[0])
		for i := 0; i < len(chars); i++ {
			mask[chars[i]] = true
		}
	}

	isAlpha := func(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

	p, e := 0, len(s)
	if e == 0 {
		return 0
	}

	if (s[0] == '\'' && !mask['\'']) || (s[0] == '-' && !mask['-']) {
		p++
	}

	if s[e-1] == '-' && !mask['-'] {
		e--
	}

	count := 0

	for p < e {
		start := p
		for p < e && (isAlpha(s[p]) || mask[s[p]] || s[p] == '\'' || s[p] == '-') {
			p++
		}

		if p > start {
			count++
		}

		p++
	}

	return count
}

// breakToken stands for the break string while wrapping non-ASCII text, so
// that the text itself can never contain it.
const breakToken rune = -1

// WordWrap wraps s to width characters using brk as the line break. When cut
// is true, words longer than width are split. It panics when brk is empty,
// or when width is 0 and cut is true, like PHP wordwrap.
func WordWrap(s string, width int, brk string, cut bool) string {
	if brk == "" {
		panic("str: WordWrap break must not be empty")
	}

	if width == 0 && cut {
		panic("str: WordWrap cannot force a cut when width is 0")
	}

	if s == "" {
		return s
	}

	if isASCII(s) {
		return string(wrapRunes([]rune(s), []rune(brk), width, cut))
	}

	out := wrapRunes([]rune(s), []rune{breakToken}, width, cut)

	var b strings.Builder
	b.Grow(len(s) + len(brk)*4)

	for _, r := range out {
		if r == breakToken {
			b.WriteString(brk)
		} else {
			b.WriteRune(r)
		}
	}

	return b.String()
}

// wrapRunes is the PHP wordwrap algorithm working on characters.
func wrapRunes(text, brk []rune, width int, cut bool) []rune {
	if len(brk) == 1 && !cut {
		out := append([]rune(nil), text...)
		lastStart, lastSpace := 0, 0

		for cur, r := range text {
			switch {
			case r == brk[0]:
				lastStart, lastSpace = cur+1, cur+1
			case r == ' ':
				if cur-lastStart >= width {
					out[cur] = brk[0]
					lastStart = cur + 1
				}

				lastSpace = cur
			case cur-lastStart >= width && lastStart != lastSpace:
				out[lastSpace] = brk[0]
				lastStart = lastSpace + 1
			}
		}

		return out
	}

	out := make([]rune, 0, len(text)+len(text)/max(width, 1)*len(brk))
	lastStart, lastSpace := 0, 0
	cur := 0

	for ; cur < len(text); cur++ {
		switch {
		case text[cur] == brk[0] && cur+len(brk) < len(text) && runesHavePrefix(text[cur:], brk):
			out = append(out, text[lastStart:cur+len(brk)]...)
			cur += len(brk) - 1
			lastStart, lastSpace = cur+1, cur+1
		case text[cur] == ' ':
			if cur-lastStart >= width {
				out = append(out, text[lastStart:cur]...)
				out = append(out, brk...)
				lastStart = cur + 1
			}

			lastSpace = cur
		case cur-lastStart >= width && cut && lastStart >= lastSpace:
			out = append(out, text[lastStart:cur]...)
			out = append(out, brk...)
			lastStart, lastSpace = cur, cur
		case cur-lastStart >= width && lastStart < lastSpace:
			out = append(out, text[lastStart:lastSpace]...)
			out = append(out, brk...)
			lastStart, lastSpace = lastSpace+1, lastSpace+1
		}
	}

	if lastStart != cur {
		out = append(out, text[lastStart:cur]...)
	}

	return out
}

func runesHavePrefix(s, prefix []rune) bool {
	if len(s) < len(prefix) {
		return false
	}

	for i, r := range prefix {
		if s[i] != r {
			return false
		}
	}

	return true
}

var allowedTagName = regexp.MustCompile(`<?/?([A-Za-z0-9-]+)>?`)

// StripTags removes HTML and PHP tags and HTML comments from s. allowed
// lists tags to keep, either as "<br><strong>" strings or bare names.
func StripTags(s string, allowed ...string) string {
	keep := map[string]struct{}{}

	for _, a := range allowed {
		for _, m := range allowedTagName.FindAllStringSubmatch(a, -1) {
			keep[strings.ToLower(m[1])] = struct{}{}
		}
	}

	var b strings.Builder
	b.Grow(len(s))

	for i := 0; i < len(s); {
		c := s[i]
		if c != '<' {
			b.WriteByte(c)
			i++

			continue
		}

		if i+1 < len(s) && isSpace(rune(s[i+1])) && len(keep) == 0 {
			b.WriteByte(c)
			i++

			continue
		}

		end := tagEnd(s, i)
		tag := s[i:end]
		i = end

		if len(keep) > 0 && strings.HasSuffix(tag, ">") {
			if _, ok := keep[tagName(tag)]; ok {
				b.WriteString(tag)
			}
		}
	}

	return b.String()
}

// tagEnd returns the index just past the tag, comment or PHP block that
// starts at s[i] == '<'. An unterminated tag runs to the end of s.
func tagEnd(s string, i int) int {
	rest := s[i:]

	var closing string

	switch {
	case strings.HasPrefix(rest, "<!--"):
		closing = "-->"
	case strings.HasPrefix(rest, "<?"):
		closing = "?>"
	}

	if closing != "" {
		if j := strings.Index(rest[2:], closing); j >= 0 {
			return i + 2 + j + len(closing)
		}

		return len(s)
	}

	var quote byte

	for j := 1; j < len(rest); j++ {
		c := rest[j]

		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i + j + 1
		}
	}

	return len(s)
}

func tagName(tag string) string {
	tag = strings.TrimPrefix(tag[1:], "/")

	end := strings.IndexFunc(tag, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-'
	})
	if end >= 0 {
		tag = tag[:end]
	}

	return strings.ToLower(tag)
}

// ExcerptOption configures Excerpt.
type ExcerptOption func(*excerptOptions)

type excerptOptions struct {
	radius   int
	omission string
}

// ExcerptRadius sets how many characters to keep on each side of the
// phrase (default 100).
func ExcerptRadius(n int) ExcerptOption {
	return func(o *excerptOptions) { o.radius = n }
}

// ExcerptOmission sets the marker added where text was cut (default "...").
func ExcerptOmission(s string) ExcerptOption {
	return func(o *excerptOptions) { o.omission = s }
}

// Excerpt extracts the text around the first case-insensitive occurrence of
// phrase. ok is false when the phrase does not occur.
func Excerpt(text, phrase string, opts ...ExcerptOption) (excerpt string, ok bool) {
	o := excerptOptions{radius: 100, omission: "..."}
	for _, opt := range opts {
		opt(&o)
	}

	re, err := regexp.Compile(`(?i)^(.*?)(` + regexp.QuoteMeta(phrase) + `)(.*)$`)
	if err != nil {
		return "", false
	}

	m := re.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}

	radius := max(o.radius, 0)

	start := strings.TrimLeft(m[1], phpWhitespace)
	n := runeCount(start)
	startPart := Ltrim(mbSubstr(start, max(n-radius, 0), &radius))

	if startPart != start {
		startPart = o.omission + startPart
	}

	end := strings.TrimRight(m[3], phpWhitespace)
	endPart := Rtrim(mbSubstr(end, 0, &radius))

	if endPart != end {
		endPart += o.omission
	}

	return startPart + m[2] + endPart, true
}
