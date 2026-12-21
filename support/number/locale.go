package number

import (
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/currency"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	xnumber "golang.org/x/text/number"
)

const (
	nbsp  = " " // no-break space
	nnbsp = " " // narrow no-break space
)

// localeData holds the per-locale symbols the formatters need.
type localeData struct {
	name     string
	tag      language.Tag
	base     string
	decimal  string
	group    string
	indian   bool   // secondary grouping of two digits (12,34,567)
	percent  string // separator placed before the percent sign
	curAfter bool   // currency symbol follows the amount
	curSpace string // separator between a leading symbol and the amount
	zero     rune   // the locale's own zero, such as '٠' in Arabic; 0 for '0'

	mu         sync.RWMutex
	currencies map[string]currencyData
}

type currencyData struct {
	symbol string
	scale  int
}

// Locales whose currency pattern is "#,##0.00 ¤" (symbol after the amount).
var currencyAfter = map[string]bool{
	"bg": true, "cs": true, "da": true, "de": true, "el": true, "es": true,
	"et": true, "fi": true, "fr": true, "hr": true, "hu": true, "it": true,
	"lt": true, "lv": true, "nb": true, "no": true, "pl": true, "ro": true,
	"ru": true, "sk": true, "sl": true, "sv": true, "uk": true, "vi": true,
}

// Locales whose leading currency symbol is followed by a no-break space.
var currencySpaced = map[string]bool{"nl": true, "pt": true}

// Locales that separate the percent sign from the number.
var percentSeparator = map[string]string{
	"cs": nbsp, "da": nbsp, "de": nbsp, "es": nbsp, "fi": nbsp, "fr": nnbsp,
	"nb": nbsp, "no": nbsp, "ru": nbsp, "sk": nbsp, "sv": nbsp, "uk": nbsp,
}

// Group separators where current CLDR data differs from the copy in x/text.
var groupOverride = map[string]string{"fr": nnbsp}

var (
	locales    sync.Map // string -> *localeData
	lastLocale atomic.Pointer[localeData]
)

// lookup returns the cached data for a locale name, building it on first use.
// Unknown or malformed names fall back to English symbols.
func lookup(name string) *localeData {
	if ld := lastLocale.Load(); ld != nil && ld.name == name {
		return ld
	}
	if v, ok := locales.Load(name); ok {
		ld := v.(*localeData)
		lastLocale.Store(ld)
		return ld
	}
	ld := build(name)
	actual, _ := locales.LoadOrStore(name, ld)
	ld = actual.(*localeData)
	lastLocale.Store(ld)
	return ld
}

func build(name string) *localeData {
	tag, err := language.Parse(strings.ReplaceAll(name, "_", "-"))
	if err != nil {
		tag = language.English
	}
	b, _ := tag.Base()
	ld := &localeData{
		name:       name,
		tag:        tag,
		base:       b.String(),
		decimal:    ".",
		group:      ",",
		currencies: map[string]currencyData{},
	}

	// Derive the separators from a sample rendered with CLDR data.
	sample := message.NewPrinter(tag).Sprint(xnumber.Decimal(1234567.5))
	var seps []string
	firstRun, run := -1, 0
	for i := 0; i < len(sample); {
		r, size := utf8.DecodeRuneInString(sample[i:])
		if unicode.IsDigit(r) {
			run++
			i += size
			continue
		}
		if firstRun < 0 {
			firstRun = run
		}
		run = 0
		j := i + size
		for j < len(sample) {
			r2, s2 := utf8.DecodeRuneInString(sample[j:])
			if unicode.IsDigit(r2) {
				break
			}
			j += s2
		}
		seps = append(seps, sample[i:j])
		i = j
	}
	switch {
	case len(seps) >= 2:
		ld.group = seps[0]
		ld.decimal = seps[len(seps)-1]
		ld.indian = firstRun == 2
	case len(seps) == 1:
		ld.group = ""
		ld.decimal = seps[0]
	}
	// CLDR writes some locales in their own digits (Arabic, Persian,
	// Bengali, Marathi...): their separators go with them, not with 0-9.
	if r, _ := utf8.DecodeRuneInString(message.NewPrinter(tag).Sprint(xnumber.Decimal(0))); r != '0' && unicode.IsDigit(r) {
		ld.zero = r
	}
	if g, ok := groupOverride[ld.base]; ok {
		ld.group = g
	}
	ld.percent = percentSeparator[ld.base]
	ld.curAfter = currencyAfter[ld.base]
	if currencySpaced[ld.base] {
		ld.curSpace = nbsp
	}
	return ld
}

// native writes the ASCII digits of b in the locale's own digits.
func (ld *localeData) native(b []byte) []byte {
	if ld.zero == 0 {
		return b
	}
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		if c >= '0' && c <= '9' {
			out = utf8.AppendRune(out, ld.zero+rune(c-'0'))
		} else {
			out = append(out, c)
		}
	}
	return out
}

// digit returns the value of the locale's own digit at the start of s.
func (ld *localeData) digit(s string) (byte, int, bool) {
	if ld.zero == 0 {
		return 0, 0, false
	}
	r, size := utf8.DecodeRuneInString(s)
	if r < ld.zero || r > ld.zero+9 {
		return 0, 0, false
	}
	return byte('0' + r - ld.zero), size, true
}

// currency returns the symbol and default fraction digits of an ISO 4217
// code in this locale. Unknown codes render as the code itself.
func (ld *localeData) currency(code string) currencyData {
	ld.mu.RLock()
	cd, ok := ld.currencies[code]
	ld.mu.RUnlock()
	if ok {
		return cd
	}
	cd = currencyData{symbol: code, scale: 2}
	if unit, err := currency.ParseISO(code); err == nil {
		s := message.NewPrinter(ld.tag).Sprint(currency.Symbol(unit.Amount(0)))
		if i := strings.IndexByte(s, ' '); i > 0 {
			cd.symbol = s[:i]
		}
		cd.scale, _ = currency.Standard.Rounding(unit)
	}
	ld.mu.Lock()
	ld.currencies[code] = cd
	ld.mu.Unlock()
	return cd
}
