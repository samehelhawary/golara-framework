package number

import (
	"math"
	"strconv"
	"strings"
)

var (
	smallWords = [...]string{
		"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine",
		"ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen",
		"seventeen", "eighteen", "nineteen",
	}
	tensWords  = [...]string{"", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}
	scaleWords = [...]string{"", "thousand", "million", "billion", "trillion", "quadrillion", "quintillion"}
)

// Spell writes n out in English words, for example "one point two". With
// [After] or [Until], numbers outside the range are formatted as digits
// instead. Other locales are not supported: the words are always English,
// while the digit fallback honors [Locale].
func Spell[T Real](n T, opts ...Option) string {
	s := collect(opts)
	x := float64(n)
	if s.hasAfter && x <= s.after || s.hasUntil && x >= s.until {
		return Format(n, Locale(s.locale))
	}
	if isInteger[T]() {
		if isUnsigned[T]() {
			return cardinal(uint64(n))
		}
		v := int64(n)
		if v < 0 {
			return "minus " + cardinal(uint64(-(v+1))+1)
		}
		return cardinal(uint64(v))
	}
	return spellFloat(x)
}

func spellFloat(x float64) string {
	switch {
	case math.IsNaN(x):
		return "NaN"
	case math.IsInf(x, 1):
		return "infinity"
	case math.IsInf(x, -1):
		return "minus infinity"
	}
	prefix := ""
	if x < 0 {
		prefix, x = "minus ", -x
	}
	if x >= 1<<63 {
		return prefix + strconv.FormatFloat(x, 'f', -1, 64)
	}
	digits := strconv.FormatFloat(x, 'f', -1, 64)
	intPart, frac, _ := strings.Cut(digits, ".")
	whole, _ := strconv.ParseUint(intPart, 10, 64)
	var b strings.Builder
	b.WriteString(prefix)
	b.WriteString(cardinal(whole))
	if frac != "" {
		b.WriteString(" point")
		for i := range len(frac) {
			b.WriteByte(' ')
			b.WriteString(smallWords[frac[i]-'0'])
		}
	}
	return b.String()
}

// cardinal spells a non-negative integer in English.
func cardinal(n uint64) string {
	if n == 0 {
		return smallWords[0]
	}
	var groups [7]uint64
	count := 0
	for v := n; v > 0; v /= 1000 {
		groups[count] = v % 1000
		count++
	}
	var b strings.Builder
	for i := count - 1; i >= 0; i-- {
		g := groups[i]
		if g == 0 {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		spellHundreds(&b, g)
		if i > 0 {
			b.WriteByte(' ')
			b.WriteString(scaleWords[i])
		}
	}
	return b.String()
}

func spellHundreds(b *strings.Builder, n uint64) {
	if n >= 100 {
		b.WriteString(smallWords[n/100])
		b.WriteString(" hundred")
		n %= 100
		if n == 0 {
			return
		}
		b.WriteByte(' ')
	}
	if n < 20 {
		b.WriteString(smallWords[n])
		return
	}
	b.WriteString(tensWords[n/10])
	if n%10 != 0 {
		b.WriteByte('-')
		b.WriteString(smallWords[n%10])
	}
}

// Ordinal formats n with an English ordinal suffix, for example "1st" or
// "1,002nd". Fractions are rounded to the nearest integer.
func Ordinal[T Real](n T, opts ...Option) string {
	v := int64(math.Round(float64(n)))
	if isInteger[T]() {
		v = int64(n)
	}
	mag := v
	if mag < 0 {
		mag = -mag
	}
	suffix := "th"
	if r := mag % 100; r < 11 || r > 13 {
		switch mag % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return Format(v, opts...) + suffix
}

var irregularOrdinals = map[string]string{
	"one": "first", "two": "second", "three": "third", "five": "fifth",
	"eight": "eighth", "nine": "ninth", "twelve": "twelfth",
}

// SpellOrdinal writes n out as an English ordinal word, for example "first"
// or "twenty-second". Fractions are rounded to the nearest integer.
func SpellOrdinal[T Real](n T, _ ...Option) string {
	v := int64(math.Round(float64(n)))
	if isInteger[T]() {
		v = int64(n)
	}
	words := Spell(v)
	cut := max(strings.LastIndexByte(words, ' '), strings.LastIndexByte(words, '-')) + 1
	head, last := words[:cut], words[cut:]
	if irr, ok := irregularOrdinals[last]; ok {
		return head + irr
	}
	if strings.HasSuffix(last, "y") {
		return head + last[:len(last)-1] + "ieth"
	}
	return head + last + "th"
}
