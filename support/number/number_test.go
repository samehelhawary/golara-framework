package number

import (
	"errors"
	"math"
	"slices"
	"testing"
)

var (
	inf = math.Inf(1)
	nan = math.NaN()
)

type strCase struct {
	name string
	got  func() string
	want string
}

func runStr(t *testing.T, cases []strCase) {
	t.Helper()
	for _, tc := range cases {
		if got := tc.got(); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Source: SupportNumberTest::testDefaultLocale, SupportNumberTest::testDefaultCurrency
func TestDefaults(t *testing.T) {
	if got := DefaultLocale(); got != "en" {
		t.Errorf("DefaultLocale() = %q", got)
	}
	if got := DefaultCurrency(); got != "USD" {
		t.Errorf("DefaultCurrency() = %q", got)
	}
}

// Source: SupportNumberTest::testFormat
func TestFormat(t *testing.T) {
	runStr(t, []strCase{
		{"0", func() string { return Format(0) }, "0"},
		{"0.0", func() string { return Format(0.0) }, "0"},
		{"1", func() string { return Format(1) }, "1"},
		{"10", func() string { return Format(10) }, "10"},
		{"25", func() string { return Format(25) }, "25"},
		{"100", func() string { return Format(100) }, "100"},
		{"100000", func() string { return Format(100000) }, "100,000"},
		{"100000 p2", func() string { return Format(100000, Precision(2)) }, "100,000.00"},
		{"100000.123 p2", func() string { return Format(100000.123, Precision(2)) }, "100,000.12"},
		{"100000.1234 m3", func() string { return Format(100000.1234, MaxPrecision(3)) }, "100,000.123"},
		{"100000.1236 m3", func() string { return Format(100000.1236, MaxPrecision(3)) }, "100,000.124"},
		{"123456789", func() string { return Format(123456789) }, "123,456,789"},
		{"-1", func() string { return Format(-1) }, "-1"},
		{"-10", func() string { return Format(-10) }, "-10"},
		{"-25", func() string { return Format(-25) }, "-25"},
		{"0.2", func() string { return Format(0.2) }, "0.2"},
		{"0.2 p2", func() string { return Format(0.2, Precision(2)) }, "0.20"},
		{"0.1234 m3", func() string { return Format(0.1234, MaxPrecision(3)) }, "0.123"},
		{"1.23", func() string { return Format(1.23) }, "1.23"},
		{"-1.23", func() string { return Format(-1.23) }, "-1.23"},
		{"123.456", func() string { return Format(123.456) }, "123.456"},
		{"INF", func() string { return Format(inf) }, "∞"},
		{"NAN", func() string { return Format(nan) }, "NaN"},
		{"-0.0", func() string { return Format(math.Copysign(0, -1)) }, "0"},
		{"-0.4 p0", func() string { return Format(-0.4, Precision(0)) }, "0"},
		{"-0.04 p1", func() string { return Format(-0.04, Precision(1)) }, "0.0"},
		{"-0.06 p1", func() string { return Format(-0.06, Precision(1)) }, "-0.1"},
		{"int p2", func() string { return Format(7, Precision(2)) }, "7.00"},
		{"uint64 max", func() string { return Format(uint64(math.MaxUint64)) }, "18,446,744,073,709,551,615"},
		{"int64 min", func() string { return Format(int64(math.MinInt64)) }, "-9,223,372,036,854,775,808"},
		{"float32", func() string { return Format(float32(1.5)) }, "1.5"},
	})
}

// Source: SupportNumberTest::testFormatWithDifferentLocale
func TestFormatWithDifferentLocale(t *testing.T) {
	runStr(t, []strCase{
		{"en", func() string { return Format(123456789, Locale("en")) }, "123,456,789"},
		{"de", func() string { return Format(123456789, Locale("de")) }, "123.456.789"},
		{"fr", func() string { return Format(123456789, Locale("fr")) }, "123 456 789"},
		{"ru", func() string { return Format(123456789, Locale("ru")) }, "123 456 789"},
		{"sv", func() string { return Format(123456789, Locale("sv")) }, "123 456 789"},
		{"hi", func() string { return Format(1234567.5, Locale("hi")) }, "12,34,567.5"},
		{"de_DE", func() string { return Format(1234.5, Locale("de_DE")) }, "1.234,5"},
		{"bogus", func() string { return Format(1234.5, Locale("!!")) }, "1,234.5"},
	})
}

// Locales that CLDR writes in their own digits get them with their
// separators, never 0-9 with Arabic separators.
func TestFormatWithNativeDigits(t *testing.T) {
	runStr(t, []strCase{
		{"ar", func() string { return Format(1234567.5, Locale("ar")) }, "١٬٢٣٤٬٥٦٧٫٥"},
		{"ar int", func() string { return Format(12, Locale("ar")) }, "١٢"},
		{"ar negative", func() string { return Format(-3.25, Locale("ar")) }, "-٣٫٢٥"},
		{"fa", func() string { return Format(1234, Locale("fa")) }, "۱٬۲۳۴"},
		{"bn", func() string { return Format(1234567, Locale("bn")) }, "১২,৩৪,৫৬৭"},
		{"ar percentage", func() string { return Percentage(25, Locale("ar")) }, "٢٥%"},
		{"ar currency", func() string { return Currency(49.9, In("EUR"), Locale("ar")) }, "€٤٩٫٩٠"},
		{"ar file size", func() string { return FileSize(2048, Locale("ar")) }, "٢ KB"},
		{"ar abbreviate", func() string { return Abbreviate(1500000, Precision(1), Locale("ar")) }, "١٫٥M"},
		{"ar zero", func() string { return Abbreviate(0, Locale("ar")) }, "٠"},
		{"ar ordinal", func() string { return Ordinal(3, Locale("ar")) }, "٣rd"},
		{"ar-EG, Latin in CLDR", func() string { return Format(1234.5, Locale("ar_EG")) }, "1,234.5"},
	})
	for in, want := range map[string]float64{"١٬٢٣٤٫٥": 1234.5, "1٬234٫5": 1234.5, "-٣": -3} {
		if got, err := Parse(in, Locale("ar")); err != nil || got != want {
			t.Errorf("Parse(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if got, err := ParseInt("۱٬۲۳۴", Locale("fa")); err != nil || got != 1234 {
		t.Errorf("ParseInt = %v, %v", got, err)
	}
	if _, err := Parse("١٢", Locale("en")); err == nil {
		t.Error("en parsed Arabic digits")
	}
}

// Source: SupportNumberTest::testFormatWithAppLocale
func TestFormatWithAppLocale(t *testing.T) {
	if got := Format(123456789); got != "123,456,789" {
		t.Fatalf("got %q", got)
	}
	UseLocale("de")
	t.Cleanup(func() { UseLocale("en") })
	if got := Format(123456789); got != "123.456.789" {
		t.Fatalf("got %q", got)
	}
	UseLocale("en")
	if got := Format(123456789); got != "123,456,789" {
		t.Fatalf("got %q", got)
	}
}

// Source: SupportNumberTest::testSpellout, SupportNumberTest::testSpelloutWithThreshold
func TestSpell(t *testing.T) {
	runStr(t, []strCase{
		{"10", func() string { return Spell(10) }, "ten"},
		{"1.2", func() string { return Spell(1.2) }, "one point two"},
		{"9 after 10", func() string { return Spell(9, After(10)) }, "9"},
		{"10 after 10", func() string { return Spell(10, After(10)) }, "10"},
		{"11 after 10", func() string { return Spell(11, After(10)) }, "eleven"},
		{"9 until 10", func() string { return Spell(9, Until(10)) }, "nine"},
		{"10 until 10", func() string { return Spell(10, Until(10)) }, "10"},
		{"11 until 10", func() string { return Spell(11, Until(10)) }, "11"},
		{"10000 until 50000", func() string { return Spell(10000, Until(50000)) }, "ten thousand"},
		{"100000 until 50000", func() string { return Spell(100000, Until(50000)) }, "100,000"},
		{"0", func() string { return Spell(0) }, "zero"},
		{"-21", func() string { return Spell(-21) }, "minus twenty-one"},
		{"uint", func() string { return Spell(uint(115)) }, "one hundred fifteen"},
		{"big", func() string { return Spell(1000001234) }, "one billion one thousand two hundred thirty-four"},
		{"-1.25", func() string { return Spell(-1.25) }, "minus one point two five"},
		{"200", func() string { return Spell(200.0) }, "two hundred"},
		{"nan", func() string { return Spell(nan) }, "NaN"},
		{"inf", func() string { return Spell(inf) }, "infinity"},
		{"-inf", func() string { return Spell(-inf) }, "minus infinity"},
		{"huge", func() string { return Spell(1e20) }, "100000000000000000000"},
	})
}

// Source: SupportNumberTest::testOrdinal, SupportNumberTest::testSpellOrdinal
func TestOrdinal(t *testing.T) {
	runStr(t, []strCase{
		{"1", func() string { return Ordinal(1) }, "1st"},
		{"2", func() string { return Ordinal(2) }, "2nd"},
		{"3", func() string { return Ordinal(3) }, "3rd"},
		{"4", func() string { return Ordinal(4) }, "4th"},
		{"11", func() string { return Ordinal(11) }, "11th"},
		{"112", func() string { return Ordinal(112) }, "112th"},
		{"1002", func() string { return Ordinal(1002) }, "1,002nd"},
		{"2.6", func() string { return Ordinal(2.6) }, "3rd"},
		{"-1", func() string { return Ordinal(-1) }, "-1st"},
		{"first", func() string { return SpellOrdinal(1) }, "first"},
		{"second", func() string { return SpellOrdinal(2) }, "second"},
		{"third", func() string { return SpellOrdinal(3) }, "third"},
		{"twelfth", func() string { return SpellOrdinal(12) }, "twelfth"},
		{"twentieth", func() string { return SpellOrdinal(20) }, "twentieth"},
		{"twenty-first", func() string { return SpellOrdinal(21) }, "twenty-first"},
		{"hundredth", func() string { return SpellOrdinal(100) }, "one hundredth"},
		{"fourth", func() string { return SpellOrdinal(4.0) }, "fourth"},
	})
}

// Source: SupportNumberTest::testToPercent
func TestPercentage(t *testing.T) {
	runStr(t, []strCase{
		{"0 p0", func() string { return Percentage(0, Precision(0)) }, "0%"},
		{"0", func() string { return Percentage(0) }, "0%"},
		{"1", func() string { return Percentage(1) }, "1%"},
		{"10 p2", func() string { return Percentage(10, Precision(2)) }, "10.00%"},
		{"100", func() string { return Percentage(100) }, "100%"},
		{"100 p2", func() string { return Percentage(100, Precision(2)) }, "100.00%"},
		{"100.1234 m3", func() string { return Percentage(100.1234, MaxPrecision(3)) }, "100.123%"},
		{"300", func() string { return Percentage(300) }, "300%"},
		{"1000", func() string { return Percentage(1000) }, "1,000%"},
		{"1.75", func() string { return Percentage(1.75) }, "2%"},
		{"1.75 p2", func() string { return Percentage(1.75, Precision(2)) }, "1.75%"},
		{"1.75 p3", func() string { return Percentage(1.75, Precision(3)) }, "1.750%"},
		{"0.12345", func() string { return Percentage(0.12345) }, "0%"},
		{"0 p2", func() string { return Percentage(0, Precision(2)) }, "0.00%"},
		{"0.12345 p2", func() string { return Percentage(0.12345, Precision(2)) }, "0.12%"},
		{"0.12345 p4", func() string { return Percentage(0.12345, Precision(4)) }, "0.1235%"},
		{"-0.4", func() string { return Percentage(-0.4) }, "0%"},
		{"-0.04 p1", func() string { return Percentage(-0.04, Precision(1)) }, "0.0%"},
		{"-0.4 p1", func() string { return Percentage(-0.4, Precision(1)) }, "-0.4%"},
		{"-5", func() string { return Percentage(-5) }, "-5%"},
		{"de", func() string { return Percentage(1000, Locale("de")) }, "1.000 %"},
	})
}

// Source: SupportNumberTest::testToCurrency, SupportNumberTest::testToCurrencyWithDifferentLocale
func TestCurrency(t *testing.T) {
	runStr(t, []strCase{
		{"0", func() string { return Currency(0) }, "$0.00"},
		{"1", func() string { return Currency(1) }, "$1.00"},
		{"10", func() string { return Currency(10) }, "$10.00"},
		{"0 EUR", func() string { return Currency(0, In("EUR")) }, "€0.00"},
		{"1 EUR", func() string { return Currency(1, In("EUR")) }, "€1.00"},
		{"10 EUR", func() string { return Currency(10, In("EUR")) }, "€10.00"},
		{"-5", func() string { return Currency(-5) }, "-$5.00"},
		{"5.00", func() string { return Currency(5.00) }, "$5.00"},
		{"5.325", func() string { return Currency(5.325) }, "$5.32"},
		{"0 p0", func() string { return Currency(0, Precision(0)) }, "$0"},
		{"5 p0", func() string { return Currency(5.00, Precision(0)) }, "$5"},
		{"10.252 p0", func() string { return Currency(10.252, Precision(0)) }, "$10"},
		{"-0.001", func() string { return Currency(-0.001) }, "$0.00"},
		{"float noise", func() string { return Currency(0.1 + 0.2 - 0.3 - 0.0000000001) }, "$0.00"},
		{"-0.4 p0", func() string { return Currency(-0.4, Precision(0)) }, "$0"},
		{"-0.006", func() string { return Currency(-0.006) }, "-$0.01"},
		{"de EUR", func() string { return Currency(1, In("EUR"), Locale("de")) }, "1,00 €"},
		{"de USD", func() string { return Currency(1, In("USD"), Locale("de")) }, "1,00 $"},
		{"de GBP", func() string { return Currency(1, In("GBP"), Locale("de")) }, "1,00 £"},
		{"de big USD", func() string { return Currency(123456789.12345, In("USD"), Locale("de")) }, "123.456.789,12 $"},
		{"de big EUR", func() string { return Currency(123456789.12345, In("EUR"), Locale("de")) }, "123.456.789,12 €"},
		{"fr USD", func() string { return Currency(1234.56, In("USD"), Locale("fr")) }, "1 234,56 $US"},
		{"JPY", func() string { return Currency(1234, In("JPY")) }, "¥1,234"},
		{"unknown", func() string { return Currency(1, In("XYZ")) }, "XYZ1.00"},
		{"nl", func() string { return Currency(1, In("EUR"), Locale("nl")) }, "€ 1,00"},
	})
}

// Source: SupportNumberTest::testBytesToHuman
func TestFileSize(t *testing.T) {
	runStr(t, []strCase{
		{"0", func() string { return FileSize(0) }, "0 B"},
		{"0 p2", func() string { return FileSize(0, Precision(2)) }, "0.00 B"},
		{"1", func() string { return FileSize(1) }, "1 B"},
		{"1024", func() string { return FileSize(1024) }, "1 KB"},
		{"2048", func() string { return FileSize(2048) }, "2 KB"},
		{"2048 p2", func() string { return FileSize(2048, Precision(2)) }, "2.00 KB"},
		{"1264 p2", func() string { return FileSize(1264, Precision(2)) }, "1.23 KB"},
		{"1264.12345 m3", func() string { return FileSize(1264.12345, MaxPrecision(3)) }, "1.234 KB"},
		{"1264 p3", func() string { return FileSize(1264, Precision(3)) }, "1.234 KB"},
		{"5 GB", func() string { return FileSize(1024 * 1024 * 1024 * 5) }, "5 GB"},
		{"10 TB", func() string { return FileSize(math.Pow(1024, 4) * 10) }, "10 TB"},
		{"10 PB", func() string { return FileSize(math.Pow(1024, 5) * 10) }, "10 PB"},
		{"1 ZB", func() string { return FileSize(math.Pow(1024, 7)) }, "1 ZB"},
		{"1 YB", func() string { return FileSize(math.Pow(1024, 8)) }, "1 YB"},
		{"1024 YB", func() string { return FileSize(math.Pow(1024, 9)) }, "1,024 YB"},
		{"-1", func() string { return FileSize(-1) }, "-1 B"},
		{"-2048", func() string { return FileSize(-2048) }, "-2 KB"},
		{"-2048 p2", func() string { return FileSize(-2048, Precision(2)) }, "-2.00 KB"},
		{"-1264 p2", func() string { return FileSize(-1264, Precision(2)) }, "-1.23 KB"},
		{"-5 GB", func() string { return FileSize(-1024 * 1024 * 1024 * 5) }, "-5 GB"},
		{"INF", func() string { return FileSize(inf) }, "∞ B"},
		{"-INF", func() string { return FileSize(-inf) }, "-∞ B"},
		{"NAN", func() string { return FileSize(nan) }, "NaN B"},
	})
}

// Source: SupportNumberTest::testClamp
func TestClamp(t *testing.T) {
	cases := []struct{ n, lo, hi, want float64 }{
		{1, 2, 3, 2}, {5, 2, 3, 3}, {5, 1, 10, 5}, {4.5, 1, 10, 4.5}, {-10, 1, 5, 1},
	}
	for _, c := range cases {
		if got := Clamp(c.n, c.lo, c.hi); got != c.want {
			t.Errorf("Clamp(%v, %v, %v) = %v, want %v", c.n, c.lo, c.hi, got, c.want)
		}
	}
	if got := Clamp(5, 1, 3); got != 3 {
		t.Errorf("int Clamp = %d", got)
	}
}

// Source: SupportNumberTest::testToHuman
func TestForHumans(t *testing.T) {
	runStr(t, []strCase{
		{"1", func() string { return ForHumans(1) }, "1"},
		{"1 p2", func() string { return ForHumans(1, Precision(2)) }, "1.00"},
		{"10", func() string { return ForHumans(10) }, "10"},
		{"100", func() string { return ForHumans(100) }, "100"},
		{"1000", func() string { return ForHumans(1000) }, "1 thousand"},
		{"1000 p2", func() string { return ForHumans(1000, Precision(2)) }, "1.00 thousand"},
		{"1000 m2", func() string { return ForHumans(1000, MaxPrecision(2)) }, "1 thousand"},
		{"1230", func() string { return ForHumans(1230) }, "1 thousand"},
		{"1230 m1", func() string { return ForHumans(1230, MaxPrecision(1)) }, "1.2 thousand"},
		{"1e6", func() string { return ForHumans(1000000) }, "1 million"},
		{"1e9", func() string { return ForHumans(1000000000) }, "1 billion"},
		{"1e12", func() string { return ForHumans(1000000000000) }, "1 trillion"},
		{"1e15", func() string { return ForHumans(1000000000000000) }, "1 quadrillion"},
		{"1e18", func() string { return ForHumans(1000000000000000000) }, "1 thousand quadrillion"},
		{"123", func() string { return ForHumans(123) }, "123"},
		{"1234", func() string { return ForHumans(1234) }, "1 thousand"},
		{"1234 p2", func() string { return ForHumans(1234, Precision(2)) }, "1.23 thousand"},
		{"12345", func() string { return ForHumans(12345) }, "12 thousand"},
		{"1234567", func() string { return ForHumans(1234567) }, "1 million"},
		{"1234567890", func() string { return ForHumans(1234567890) }, "1 billion"},
		{"1234567890123", func() string { return ForHumans(1234567890123) }, "1 trillion"},
		{"1234567890123 p2", func() string { return ForHumans(1234567890123, Precision(2)) }, "1.23 trillion"},
		{"1234567890123456", func() string { return ForHumans(1234567890123456) }, "1 quadrillion"},
		{"1234567890123456789 p2", func() string { return ForHumans(1234567890123456789, Precision(2)) }, "1.23 thousand quadrillion"},
		{"489939", func() string { return ForHumans(489939) }, "490 thousand"},
		{"489939 p4", func() string { return ForHumans(489939, Precision(4)) }, "489.9390 thousand"},
		{"500000000 p5", func() string { return ForHumans(500000000, Precision(5)) }, "500.00000 million"},
		{"1e21", func() string { return ForHumans(1e21) }, "1 million quadrillion"},
		{"1e24", func() string { return ForHumans(1e24) }, "1 billion quadrillion"},
		{"1e27", func() string { return ForHumans(1e27) }, "1 trillion quadrillion"},
		{"1e30", func() string { return ForHumans(1e30) }, "1 quadrillion quadrillion"},
		{"1e33", func() string { return ForHumans(1e33) }, "1 thousand quadrillion quadrillion"},
		{"0", func() string { return ForHumans(0) }, "0"},
		{"0.0", func() string { return ForHumans(0.0) }, "0"},
		{"0 p2", func() string { return ForHumans(0, Precision(2)) }, "0.00"},
		{"-1", func() string { return ForHumans(-1) }, "-1"},
		{"-1 p2", func() string { return ForHumans(-1, Precision(2)) }, "-1.00"},
		{"-10", func() string { return ForHumans(-10) }, "-10"},
		{"-100", func() string { return ForHumans(-100) }, "-100"},
		{"-1000", func() string { return ForHumans(-1000) }, "-1 thousand"},
		{"-1234 p2", func() string { return ForHumans(-1234, Precision(2)) }, "-1.23 thousand"},
		{"-1234 m1", func() string { return ForHumans(-1234, MaxPrecision(1)) }, "-1.2 thousand"},
		{"-1e6", func() string { return ForHumans(-1000000) }, "-1 million"},
		{"-1e9", func() string { return ForHumans(-1000000000) }, "-1 billion"},
		{"-1e12", func() string { return ForHumans(-1000000000000) }, "-1 trillion"},
		{"-1.1e12 m1", func() string { return ForHumans(-1100000000000, MaxPrecision(1)) }, "-1.1 trillion"},
		{"-1e15", func() string { return ForHumans(-1000000000000000) }, "-1 quadrillion"},
		{"-1e18", func() string { return ForHumans(-1000000000000000000) }, "-1 thousand quadrillion"},
		{"-0.4", func() string { return ForHumans(-0.4) }, "0"},
		{"-0.05", func() string { return ForHumans(-0.05) }, "0"},
		{"-0.4999", func() string { return ForHumans(-0.4999) }, "0"},
		{"-0.4 p2", func() string { return ForHumans(-0.4, Precision(2)) }, "-0.40"},
		{"0.005", func() string { return ForHumans(0.005) }, "0"},
		{"0.001", func() string { return ForHumans(0.001) }, "0"},
		{"0.009", func() string { return ForHumans(0.009) }, "0"},
		{"-0.005", func() string { return ForHumans(-0.005) }, "0"},
		{"0.005 p3", func() string { return ForHumans(0.005, Precision(3)) }, "0.005"},
		{"-0.005 p3", func() string { return ForHumans(-0.005, Precision(3)) }, "-0.005"},
		{"999499", func() string { return ForHumans(999499) }, "999 thousand"},
		{"999500", func() string { return ForHumans(999500) }, "1 million"},
		{"999999", func() string { return ForHumans(999999) }, "1 million"},
		{"INF", func() string { return ForHumans(inf) }, "∞"},
		{"-INF", func() string { return ForHumans(-inf) }, "-∞"},
		{"NAN", func() string { return ForHumans(nan) }, "NaN"},
	})
}

// Source: SupportNumberTest::testSummarize
func TestAbbreviate(t *testing.T) {
	runStr(t, []strCase{
		{"1", func() string { return Abbreviate(1) }, "1"},
		{"1 p2", func() string { return Abbreviate(1, Precision(2)) }, "1.00"},
		{"10", func() string { return Abbreviate(10) }, "10"},
		{"100", func() string { return Abbreviate(100) }, "100"},
		{"1000", func() string { return Abbreviate(1000) }, "1K"},
		{"1000 p2", func() string { return Abbreviate(1000, Precision(2)) }, "1.00K"},
		{"1000 m2", func() string { return Abbreviate(1000, MaxPrecision(2)) }, "1K"},
		{"1230", func() string { return Abbreviate(1230) }, "1K"},
		{"1230 m1", func() string { return Abbreviate(1230, MaxPrecision(1)) }, "1.2K"},
		{"1e6", func() string { return Abbreviate(1000000) }, "1M"},
		{"1e9", func() string { return Abbreviate(1000000000) }, "1B"},
		{"1e12", func() string { return Abbreviate(1000000000000) }, "1T"},
		{"1e15", func() string { return Abbreviate(1000000000000000) }, "1Q"},
		{"1e18", func() string { return Abbreviate(1000000000000000000) }, "1KQ"},
		{"123", func() string { return Abbreviate(123) }, "123"},
		{"1234", func() string { return Abbreviate(1234) }, "1K"},
		{"1234 p2", func() string { return Abbreviate(1234, Precision(2)) }, "1.23K"},
		{"12345", func() string { return Abbreviate(12345) }, "12K"},
		{"1234567", func() string { return Abbreviate(1234567) }, "1M"},
		{"1234567890", func() string { return Abbreviate(1234567890) }, "1B"},
		{"1234567890123", func() string { return Abbreviate(1234567890123) }, "1T"},
		{"1234567890123 p2", func() string { return Abbreviate(1234567890123, Precision(2)) }, "1.23T"},
		{"1234567890123456", func() string { return Abbreviate(1234567890123456) }, "1Q"},
		{"1234567890123456789 p2", func() string { return Abbreviate(1234567890123456789, Precision(2)) }, "1.23KQ"},
		{"489939", func() string { return Abbreviate(489939) }, "490K"},
		{"489939 p4", func() string { return Abbreviate(489939, Precision(4)) }, "489.9390K"},
		{"500000000 p5", func() string { return Abbreviate(500000000, Precision(5)) }, "500.00000M"},
		{"1e21", func() string { return Abbreviate(1e21) }, "1MQ"},
		{"1e24", func() string { return Abbreviate(1e24) }, "1BQ"},
		{"1e27", func() string { return Abbreviate(1e27) }, "1TQ"},
		{"1e30", func() string { return Abbreviate(1e30) }, "1QQ"},
		{"1e33", func() string { return Abbreviate(1e33) }, "1KQQ"},
		{"0", func() string { return Abbreviate(0) }, "0"},
		{"0 p2", func() string { return Abbreviate(0.0, Precision(2)) }, "0.00"},
		{"-1", func() string { return Abbreviate(-1) }, "-1"},
		{"-1 p2", func() string { return Abbreviate(-1, Precision(2)) }, "-1.00"},
		{"-1000", func() string { return Abbreviate(-1000) }, "-1K"},
		{"-1234 p2", func() string { return Abbreviate(-1234, Precision(2)) }, "-1.23K"},
		{"-1234 m1", func() string { return Abbreviate(-1234, MaxPrecision(1)) }, "-1.2K"},
		{"-1.1e12 m1", func() string { return Abbreviate(-1100000000000, MaxPrecision(1)) }, "-1.1T"},
		{"-1e18", func() string { return Abbreviate(-1000000000000000000) }, "-1KQ"},
		{"-0.4", func() string { return Abbreviate(-0.4) }, "0"},
		{"-0.05", func() string { return Abbreviate(-0.05) }, "0"},
		{"0.005", func() string { return Abbreviate(0.005) }, "0"},
		{"0.001", func() string { return Abbreviate(0.001) }, "0"},
		{"-0.005", func() string { return Abbreviate(-0.005) }, "0"},
		{"0.005 p3", func() string { return Abbreviate(0.005, Precision(3)) }, "0.005"},
		{"999499", func() string { return Abbreviate(999499) }, "999K"},
		{"999500", func() string { return Abbreviate(999500) }, "1M"},
		{"999999", func() string { return Abbreviate(999999) }, "1M"},
		{"999500000", func() string { return Abbreviate(999500000) }, "1B"},
		{"999999999", func() string { return Abbreviate(999999999) }, "1B"},
		{"INF", func() string { return Abbreviate(inf) }, "∞"},
		{"-INF", func() string { return Abbreviate(-inf) }, "-∞"},
		{"NAN", func() string { return Abbreviate(nan) }, "NaN"},
	})
	for _, loc := range []string{"de", "fr"} {
		if got := Abbreviate(999500, Locale(loc)); got != "1M" {
			t.Errorf("%s: Abbreviate(999500) = %q", loc, got)
		}
	}
}

// Source: SupportNumberTest::testPairs, SupportNumberTest::testPairsIncludesUpperBoundWhenItStartsANewPair,
// SupportNumberTest::testPairsThrowsWhenByIsZero, SupportNumberTest::testPairsWithNegativeByWorksLikePositive
func TestPairs(t *testing.T) {
	ints := []struct {
		to, by, start, offset int
		want                  [][2]int
	}{
		{25, 10, 0, 0, [][2]int{{0, 10}, {10, 20}, {20, 25}}},
		{25, 10, 0, 1, [][2]int{{0, 9}, {10, 19}, {20, 25}}},
		{25, 10, 1, 0, [][2]int{{1, 11}, {11, 21}, {21, 25}}},
		{25, 10, 1, 1, [][2]int{{1, 10}, {11, 20}, {21, 25}}},
		{2500, 1000, 0, 0, [][2]int{{0, 1000}, {1000, 2000}, {2000, 2500}}},
		{2500, 1000, 0, 1, [][2]int{{0, 999}, {1000, 1999}, {2000, 2500}}},
		{2500, 1000, 1, 0, [][2]int{{1, 1001}, {1001, 2001}, {2001, 2500}}},
		{2500, 1000, 1, 1, [][2]int{{1, 1000}, {1001, 2000}, {2001, 2500}}},
		{20, 10, 0, 1, [][2]int{{0, 9}, {10, 19}, {20, 20}}},
		{21, 10, 0, 1, [][2]int{{0, 9}, {10, 19}, {20, 21}}},
		{10, 3, 1, 1, [][2]int{{1, 3}, {4, 6}, {7, 9}, {10, 10}}},
		{20, 10, 0, 0, [][2]int{{0, 10}, {10, 20}}},
		{0, 10, 0, 1, nil},
		{5, 10, 10, 1, nil},
	}
	for _, c := range ints {
		got, err := Pairs(c.to, c.by, c.start, c.offset)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("Pairs(%d, %d, %d, %d) = %v, %v; want %v", c.to, c.by, c.start, c.offset, got, err, c.want)
		}
	}
	floats := []struct {
		to, by, start, offset float64
		want                  [][2]float64
	}{
		{10, 2.5, 0, 0, [][2]float64{{0, 2.5}, {2.5, 5}, {5, 7.5}, {7.5, 10}}},
		{10, 2.5, 0, 0.5, [][2]float64{{0, 2}, {2.5, 4.5}, {5, 7}, {7.5, 9.5}, {10, 10}}},
		{10, 2.5, 0.5, 0, [][2]float64{{0.5, 3}, {3, 5.5}, {5.5, 8}, {8, 10}}},
		{10, 2.5, 0.5, 0.5, [][2]float64{{0.5, 2.5}, {3, 5}, {5.5, 7.5}, {8, 10}}},
	}
	for _, c := range floats {
		got, err := Pairs(c.to, c.by, c.start, c.offset)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("Pairs(%v, %v, %v, %v) = %v, %v; want %v", c.to, c.by, c.start, c.offset, got, err, c.want)
		}
	}
	if _, err := Pairs(100, 0, 0, 1); !errors.Is(err, ErrZeroStep) {
		t.Errorf("zero step: err = %v", err)
	}
	pos, _ := Pairs(100, 10, 0, 1)
	neg, _ := Pairs(100, -10, 0, 1)
	if !slices.Equal(pos, neg) {
		t.Errorf("negative step: %v != %v", neg, pos)
	}
	if got, _ := Pairs[uint](20, 10, 0, 0); !slices.Equal(got, [][2]uint{{0, 10}, {10, 20}}) {
		t.Errorf("uint pairs = %v", got)
	}
}

// Source: SupportNumberTest::testParse, SupportNumberTest::testParseFloat
func TestParse(t *testing.T) {
	cases := []struct {
		in   string
		opts []Option
		want float64
	}{
		{"1,234", nil, 1234},
		{"1,234.5", nil, 1234.5},
		{"1,234.56", nil, 1234.56},
		{"-1,234.56", nil, -1234.56},
		{"1.234,56", []Option{Locale("de")}, 1234.56},
		{"1 234,56", []Option{Locale("fr")}, 1234.56},
		{"1 234,56", []Option{Locale("fr")}, 1234.56},
		{"1 234,56", []Option{Locale("ru")}, 1234.56},
	}
	for _, c := range cases {
		for _, fn := range []func(string, ...Option) (float64, error){Parse, ParseFloat} {
			got, err := fn(c.in, c.opts...)
			if err != nil || got != c.want {
				t.Errorf("Parse(%q) = %v, %v; want %v", c.in, got, err, c.want)
			}
		}
	}
	for _, bad := range []string{"", "abc", "1,2x", "--1"} {
		if _, err := Parse(bad); !errors.Is(err, ErrSyntax) {
			t.Errorf("Parse(%q) err = %v", bad, err)
		}
	}
}

// Source: SupportNumberTest::testParseInt
func TestParseInt(t *testing.T) {
	cases := []struct {
		in   string
		opts []Option
		want int64
	}{
		{"1,234", nil, 1234},
		{"1,234.5", nil, 1234},
		{"-1,234.56", nil, -1234},
		{"1.234", []Option{Locale("de")}, 1234},
		{"1 234", []Option{Locale("fr")}, 1234},
		{"3,000,000,000", nil, 3000000000},
		{"-3,000,000,000", nil, -3000000000},
		{"9223372036854775807", nil, math.MaxInt64},
	}
	for _, c := range cases {
		got, err := ParseInt(c.in, c.opts...)
		if err != nil || got != c.want {
			t.Errorf("ParseInt(%q) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "x1", "99999999999999999999"} {
		if _, err := ParseInt(bad); !errors.Is(err, ErrSyntax) {
			t.Errorf("ParseInt(%q) err = %v", bad, err)
		}
	}
}

func TestConcurrentLocales(t *testing.T) {
	done := make(chan struct{})
	for _, loc := range []string{"de", "fr", "en", "sv"} {
		go func() {
			defer func() { done <- struct{}{} }()
			for range 200 {
				_ = Currency(1234.5, Locale(loc), In("EUR"))
			}
		}()
	}
	for range 4 {
		<-done
	}
}

func BenchmarkFormat(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = Format(1234567.891, Precision(2))
	}
}

func BenchmarkFormatInt(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = Format(123456789)
	}
}

func BenchmarkCurrencyLocale(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = Currency(1234.5, In("EUR"), Locale("de"))
	}
}
