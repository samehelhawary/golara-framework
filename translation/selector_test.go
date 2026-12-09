package translation

import "testing"

func TestChoose(t *testing.T) {
	// Source: TranslationMessageSelectorTest::testChoose (chooseTestData)
	tests := []struct {
		want   string
		id     string
		number float64
	}{
		{"first", "first", 1},
		{"first", "first", 10},
		{"first", "first|second", 1},
		{"second", "first|second", 10},
		{"second", "first|second", 0},

		{"first", "{0}  first|{1}second", 0},
		{"first", "{1}first|{2}second", 1},
		{"second", "{1}first|{2}second", 2},
		{"first", "{2}first|{1}second", 2},
		{"second", "{9}first|{10}second", 0},
		{"first", "{9}first|{10}second", 1},
		{"", "{0}|{1}second", 0},
		{"", "{0}first|{1}", 1},
		{"second", "{1.3}first|{2.3}second", .3},
		{"first", "{1.3}first|{2.3}second", 1.3},
		{"second", "{1.3}first|{2.3}second", 2.3},
		{"first\n            line", "{1}first\n            line|{2}second", 1},
		{"first \n\n            line", "{1}first \n\n            line|{2}second", 1},

		{"first", "{0}  first|[1,9]second", 0},
		{"second", "{0}first|[1,9]second", 1},
		{"second", "{0}first|[1,9]second", 10},
		{"first", "{0}first|[2,9]second", 1},
		{"second", "[4,*]first|[1,3]second", 1},
		{"first", "[4,*]first|[1,3]second", 100},
		{"second", "[1,5]first|[6,10]second", 7},
		{"first", "[*,4]first|[5,*]second", 1},
		{"second", "[5,*]first|[*,4]second", 1},
		{"second", "[5,*]first|[*,4]second", 0},

		{"first", "{0}first|[1,3]second|[4,*]third", 0},
		{"second", "{0}first|[1,3]second|[4,*]third", 1},
		{"third", "{0}first|[1,3]second|[4,*]third", 9},

		{"first", "[*,-1]first|{0}second|[1,*]third", -4},
		{"first", "[*,-1] first|{0} second|[1,*] third", -4},
		{"second", "[*,-1]first|{0}second|[1,*]third", 0},
		{"second", "[*,-1] first|{0} second|[1,*] third", 0},
		{"third", "[*,-1]first|{0}second|[1,*]third", 9},
		{"first", "[-5,-1]first|{0}second|[1,*]third", -4},

		{"first", "first|second|third", 1},
		{"second", "first|second|third", 9},
		{"second", "first|second|third", 0},

		{"first", "{0}  first | { 1 } second", 0},
		{"second", "{0}  first | { 1 } second", 1},
		{"first", "[4,*]first | [1,3]second", 100},
		{"second", "[4,*]first | [1,3]second", 1},

		{"[first](//example.com)", "[first](//example.com)|[second](//test.com)", 1},
		{"[second](//test.com)", "[first](//example.com)|[second](//test.com)", 2},
		{"[first](//example.com)", "{0}[first](//example.com)|{1}[second](//test.com)", 0},
		{"[second](//test.com)", "{0}[first](//example.com)|{1}[second](//test.com)", 1},
		{"[first](//example.com)", "{0}[first](//example.com)|[2,*][second](//test.com)", 0},
		{"[first](//example.com)", "{0}[first](//example.com)|[2,*][second](//test.com)", 1},
		{"[second](//test.com)", "{0}[first](//example.com)|[2,*][second](//test.com)", 10},
		{"[first](//example.com)", "{0}[first](//example.com)|{2.3}[second](//test.com)", 0},
		{"[first](//example.com)", "{0}[first](//example.com)|{2.3}[second](//test.com)", 1},
		{"[second](//test.com)", "{0}[first](//example.com)|{2.3}[second](//test.com)", 2.3},
	}
	var s MessageSelector
	for _, tt := range tests {
		if got := s.Choose(tt.id, tt.number, "en"); got != tt.want {
			t.Errorf("Choose(%q, %v) = %q, want %q", tt.id, tt.number, got, tt.want)
		}
	}
}

func TestChooseFloatsAndAbsoluteValues(t *testing.T) {
	var s MessageSelector
	// Source: testChooseWithFloatDoesNotTriggerDeprecation
	if got := s.Choose("{0} zero|{1} one|[2,*] many", 2.75, "pl"); got != "many" {
		t.Errorf("pl 2.75 = %q", got)
	}
	// Source: testChoosePluralizesFloats
	if got := s.Choose("singular|plural", 0.5, "en"); got != "plural" {
		t.Errorf("0.5 = %q", got)
	}
	// Source: testChooseUsesAbsoluteValueForPluralRules
	for _, tt := range []struct {
		line   string
		number float64
		locale string
		want   string
	}{
		{"item|items", -1, "en", "item"},
		{"item|items", -2, "en", "items"},
		{"файл|файла|файлов", -1, "ru", "файл"},
		{"файл|файла|файлов", -2, "ru", "файла"},
		{"файл|файла|файлов", -5, "ru", "файлов"},
		{"файл|файла|файлов", -21, "ru", "файл"},
		{"{-1} minus one|[*,*] other", -1, "en", "minus one"},
	} {
		if got := s.Choose(tt.line, tt.number, tt.locale); got != tt.want {
			t.Errorf("%q %v %s = %q, want %q", tt.line, tt.number, tt.locale, got, tt.want)
		}
	}
	// Numeric strings and null through Choice's number handling.
	if _, n := countOf("-3"); s.Choose("item|items", n, "en") != "items" {
		t.Error(`"-3" should pluralize`)
	}
	if _, n := countOf(nil); s.Choose("item|items", n, "en") != "items" {
		t.Error("nil should pluralize")
	}
}

func TestPluralIndex(t *testing.T) {
	tests := []struct {
		locale string
		number float64
		want   int
	}{
		{"ja", 5, 0}, {"en", 1, 0}, {"en", 2, 1}, {"fr", 0, 0}, {"fr", 1, 0}, {"fr", 2, 1},
		{"ru", 1, 0}, {"ru", 3, 1}, {"ru", 11, 2}, {"ru", 22, 1}, {"ru", 25, 2},
		{"cs", 1, 0}, {"cs", 3, 1}, {"cs", 5, 2},
		{"ga", 1, 0}, {"ga", 2, 1}, {"ga", 3, 2},
		{"lt", 1, 0}, {"lt", 2, 1}, {"lt", 11, 2}, {"lt", 12, 2},
		{"sl", 101, 0}, {"sl", 2, 1}, {"sl", 3, 2}, {"sl", 4, 2}, {"sl", 5, 3},
		{"mk", 21, 0}, {"mk", 2, 1},
		{"mt", 1, 0}, {"mt", 0, 1}, {"mt", 5, 1}, {"mt", 15, 2}, {"mt", 25, 3},
		{"lv", 0, 0}, {"lv", 21, 1}, {"lv", 11, 2},
		{"pl", 1, 0}, {"pl", 3, 1}, {"pl", 13, 2}, {"pl", 5, 2},
		{"cy", 1, 0}, {"cy", 2, 1}, {"cy", 8, 2}, {"cy", 11, 2}, {"cy", 3, 3},
		{"ro", 1, 0}, {"ro", 0, 1}, {"ro", 19, 1}, {"ro", 20, 2},
		{"ar", 0, 0}, {"ar", 1, 1}, {"ar", 2, 2}, {"ar", 5, 3}, {"ar", 50, 4}, {"ar", 100, 5},
		{"xx_unknown", 7, 0},
	}
	for _, tt := range tests {
		if got := PluralIndex(tt.locale, tt.number); got != tt.want {
			t.Errorf("PluralIndex(%s, %v) = %d, want %d", tt.locale, tt.number, got, tt.want)
		}
	}
	if len(pluralRules) != 280 {
		t.Errorf("pluralRules has %d locales, want the source's 280", len(pluralRules))
	}
}

func TestCompareNonNumeric(t *testing.T) {
	if compare(5, "*") == 0 || compare(1.5, "x") == 0 {
		t.Error("non-numeric conditions compare as strings")
	}
	if formatNumber(1.5) != "1.5" || formatNumber(-3) != "-3" {
		t.Error("formatNumber")
	}
}
