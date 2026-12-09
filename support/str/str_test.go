package str

import (
	"regexp"
	"strings"
	"testing"
)

func eq[T comparable](t *testing.T, want, got T) {
	t.Helper()

	if want != got {
		t.Errorf("want %#v, got %#v", want, got)
	}
}

func eqSlice(t *testing.T, want, got []string) {
	t.Helper()

	if strings.Join(want, "\x00") != strings.Join(got, "\x00") || len(want) != len(got) {
		t.Errorf("want %q, got %q", want, got)
	}
}

// Source: SupportStrTest::testStringCanBeLimitedByWords
func TestWords(t *testing.T) {
	eq(t, "Taylor...", Words("Taylor Otwell", 1))
	eq(t, "Taylor___", Words("Taylor Otwell", 1, "___"))
	eq(t, "Taylor Otwell", Words("Taylor Otwell", 3))
	eq(t, "Taylor Otwell", Words("Taylor Otwell", -1, "..."))
	eq(t, "", Words("", 3, "..."))
	// Source: SupportStrTest::testStringCanBeLimitedByWordsNonAscii
	eq(t, "这是...", Words("这是 段中文", 1))
	eq(t, "这是___", Words("这是 段中文", 1, "___"))
	eq(t, "这是-段中文", Words("这是-段中文", 3, "___"))
	eq(t, "这是___", Words("这是     段中文", 1, "___"))
	// Source: SupportStrTest::testStringTrimmedOnlyWhereNecessary
	eq(t, " Taylor Otwell ", Words(" Taylor Otwell ", 3))
	eq(t, " Taylor...", Words(" Taylor Otwell ", 1))
	// Source: SupportStrTest::testStringWithoutWordsDoesntProduceError
	eq(t, " ", Words(" ", 100))
	eq(t, "\u00a0", Words("\u00a0", 100))
	eq(t, "   ", Words("   ", 100))
	eq(t, "\t\t\t", Words("\t\t\t", 100))
}

// Source: SupportStrTest::testStringTitle
func TestTitle(t *testing.T) {
	eq(t, "Jefferson Costella", Title("jefferson costella"))
	eq(t, "Jefferson Costella", Title("jefFErson coSTella"))
	eq(t, "", Title(""))
	eq(t, "123 Laravel", Title("123 laravel"))
	eq(t, "❤Laravel", Title("❤laravel"))
	eq(t, "Laravel ❤", Title("laravel ❤"))
	eq(t, "Laravel123", Title("laravel123"))
	eq(t, "Laravel123", Title("Laravel123"))

	long := "lorem ipsum " + strings.Repeat("dolor sit amet ", 1000)
	want := "Lorem Ipsum Dolor Sit Amet " + strings.Repeat("Dolor Sit Amet ", 999)
	eq(t, want, Title(long))
	eq(t, "Don't Stop", Title("don't stop"))
}

// Source: SupportStrTest::testStringHeadline
func TestHeadline(t *testing.T) {
	cases := map[string]string{
		"jefferson costella":                     "Jefferson Costella",
		"jefFErson coSTella":                     "Jefferson Costella",
		"jefferson_costella uses-_Laravel":       "Jefferson Costella Uses Laravel",
		"jefferson_costella uses__Laravel":       "Jefferson Costella Uses Laravel",
		"laravel_p_h_p_framework":                "Laravel P H P Framework",
		"laravel _p _h _p _framework":            "Laravel P H P Framework",
		"laravel_php_framework":                  "Laravel Php Framework",
		"laravel-phP-framework":                  "Laravel Ph P Framework",
		"laravel  -_-  php   -_-   framework   ": "Laravel Php Framework",
		"fooBar":                                 "Foo Bar",
		"foo_bar":                                "Foo Bar",
		"foo-barBaz":                             "Foo Bar Baz",
		"foo-bar_baz":                            "Foo Bar Baz",
		"öffentliche-überraschungen":             "Öffentliche Überraschungen",
		"-_öffentliche_überraschungen_-":         "Öffentliche Überraschungen",
		"-öffentliche überraschungen":            "Öffentliche Überraschungen",
		"sindÖdeUndSo":                           "Sind Öde Und So",
		"❤_multiByte-☆":                          "❤ Multi Byte ☆",
		"orwell 1984":                            "Orwell 1984",
		"orwell   1984":                          "Orwell 1984",
		"-orwell-1984 -":                         "Orwell 1984",
		" orwell_- 1984 ":                        "Orwell 1984",
		"laravel rocks!":                         "Laravel Rocks!",
	}
	for in, want := range cases {
		eq(t, want, Headline(in))
	}
}

// Source: SupportStrTest::testStringInitials
func TestInitials(t *testing.T) {
	eq(t, "jb", Initials("james bond", false))
	eq(t, "jb", Initials(" james bond", false))
	eq(t, "jb", Initials("james  bond", false))
	eq(t, "JB", Initials("James Bond", false))
	eq(t, "JB", Initials("james bond", true))
	eq(t, "JBLL", Initials("james bond loves laravel", true))
	eq(t, "❤M☆", Initials("❤ MULTIByte ☆", false))
	eq(t, "lr", Initials("laravel rocks!", false))
	eq(t, "LR", Initials("laravel rocks!", true))
}

// Source: SupportStrTest::testStringApa
func TestApa(t *testing.T) {
	cases := [][2]string{
		{"Tom and Jerry", "tom and jerry"},
		{"Tom and Jerry", "TOM AND JERRY"},
		{"Tom and Jerry", "Tom And Jerry"},
		{"Back to the Future", "back to the future"},
		{"Back to the Future", "BACK TO THE FUTURE"},
		{"This, Then That", "this, then that"},
		{"Bond. James Bond.", "BOND. JAMES BOND."},
		{"Self-Report", "self-report"},
		{"Self-Report", "SELF-REPORT"},
		{"As the World Turns, So Are the Days of Our Lives", "as the world turns, so are the days of our lives"},
		{"To Kill a Mockingbird", "TO KILL A MOCKINGBIRD"},
		{"Être Écrivain Commence par Être un Lecteur.", "Être écrivain commence par être un lecteur."},
		{"Être Écrivain Commence par Être un Lecteur.", "ÊTRE ÉCRIVAIN COMMENCE PAR ÊTRE UN LECTEUR."},
		{"C'est-à-Dire.", "c'est-à-dire."},
		{"C'est-à-Dire.", "C'EsT-À-DIRE."},
		{"Устное Слово – Не Воробей. Как Только Он Вылетит, Его Не Поймаешь.", "устное слово – не воробей. как только он вылетит, его не поймаешь."},
		{"❤ Multibyte ☆", "❤ MULTIByte ☆"},
		{"Laravel Rocks!", "LARAVEL ROCKS!"},
		{"", ""},
		{"   ", "   "},
	}
	for _, c := range cases {
		eq(t, c[0], Apa(c[1]))
	}
}

// Source: SupportStrTest::testStringAscii
func TestAscii(t *testing.T) {
	eq(t, "@", Ascii("@"))
	eq(t, "u", Ascii("ü"))
	eq(t, "", Ascii(""))
	eq(t, "a!2e", Ascii("a!2ë"))
	// Source: SupportStrTest::testStringAsciiWithSpecificLocale
	eq(t, "h H sht Sht a A ia yo", Ascii("х Х щ Щ ъ Ъ иа йо", "bg"))
	eq(t, "ae oe ue Ae Oe Ue", Ascii("ä ö ü Ä Ö Ü", "de"))
	eq(t, "Strasse AEsir Lodz", Ascii("Straße Æsir Łódź"))
	eq(t, "", Ascii("🎂"))
}

// Source: SupportStrTest::testTransliterate
func TestTransliterate(t *testing.T) {
	cases := [][2]string{
		{"ⓐⓑⓒⓓⓔⓕⓖⓗⓘⓙⓚⓛⓜⓝⓞⓟⓠⓡⓢⓣⓤⓥⓦⓧⓨⓩ", "abcdefghijklmnopqrstuvwxyz"},
		{"⓪①②③④⑤⑥⑦⑧⑨⑩⑪⑫⑬⑭⑮⑯⑰⑱⑲⑳", "01234567891011121314151617181920"},
		{"⓵⓶⓷⓸⓹⓺⓻⓼⓽⓾", "12345678910"},
		{"⓿⓫⓬⓭⓮⓯⓰⓱⓲⓳⓴", "011121314151617181920"},
		{"ⓣⓔⓢⓣ@ⓛⓐⓡⓐⓥⓔⓛ.ⓒⓞⓜ", "test@laravel.com"},
		{"🎂", "?"},
		{"abcdefghijklmnopqrstuvwxyz", "abcdefghijklmnopqrstuvwxyz"},
		{"0123456789", "0123456789"},
	}
	for _, c := range cases {
		eq(t, c[1], Transliterate(c[0], "?", false))
		eq(t, c[1], Transliterate(c[0], "?", true))
	}

	// Source: SupportStrTest::testTransliterateOverrideUnknown
	eq(t, "HHH", Transliterate("🎂🚧🏆", "H", false))
	eq(t, "Hello", Transliterate("🎂", "Hello", false))
	eq(t, "", Transliterate("", "?", false))
}

// Source: SupportStrTest::testStartsWith
func TestStartsWith(t *testing.T) {
	eq(t, true, StartsWith("jason", "jas"))
	eq(t, true, StartsWith("jason", "jason"))
	eq(t, true, StartsWith("jason", "day", "jas"))
	eq(t, false, StartsWith("jason", "day"))
	eq(t, false, StartsWith("jason"))
	eq(t, false, StartsWith("jason", "J"))
	eq(t, false, StartsWith("jason", ""))
	eq(t, false, StartsWith("", ""))
	eq(t, false, StartsWith("7", " 7"))
	eq(t, true, StartsWith("7a", "7"))
	eq(t, true, StartsWith("Jönköping", "Jö"))
	eq(t, false, StartsWith("Jönköping", "Jonko"))
	eq(t, true, StartsWith("你好", "你"))
	eq(t, false, StartsWith("你好", "好"))
	// Source: SupportStrTest::testDoesntStartWith
	eq(t, false, DoesntStartWith("jason", "jas"))
	eq(t, true, DoesntStartWith("jason", "day"))
	eq(t, true, DoesntStartWith("", ""))
}

// Source: SupportStrTest::testEndsWith
func TestEndsWith(t *testing.T) {
	eq(t, true, EndsWith("jason", "on"))
	eq(t, true, EndsWith("jason", "jason"))
	eq(t, true, EndsWith("jason", "no", "on"))
	eq(t, false, EndsWith("jason", "no"))
	eq(t, false, EndsWith("jason", ""))
	eq(t, false, EndsWith("", ""))
	eq(t, false, EndsWith("jason", "N"))
	eq(t, false, EndsWith("7", " 7"))
	eq(t, true, EndsWith("a7", "7"))
	eq(t, true, EndsWith("Jönköping", "öping"))
	eq(t, false, EndsWith("Malmö", "mo"))
	eq(t, true, EndsWith("你好", "好"))
	// Source: SupportStrTest::testDoesntEndWith
	eq(t, false, DoesntEndWith("jason", "on"))
	eq(t, true, DoesntEndWith("jason", "no"))
	eq(t, true, DoesntEndWith("", ""))
}

// Source: SupportStrTest::testStrExcerpt
func TestExcerpt(t *testing.T) {
	ex := func(text, phrase string, opts ...ExcerptOption) string {
		s, ok := Excerpt(text, phrase, opts...)
		if !ok {
			return "<nil>"
		}

		return s
	}
	r := ExcerptRadius

	eq(t, "...is a beautiful morn...", ex("This is a beautiful morning", "beautiful", r(5)))
	eq(t, "This is a...", ex("This is a beautiful morning", "this", r(5)))
	eq(t, "...iful morning", ex("This is a beautiful morning", "morning", r(5)))
	eq(t, "<nil>", ex("This is a beautiful morning", "day"))
	eq(t, "...is a beautiful! mor...", ex("This is a beautiful! morning", "Beautiful", r(5)))
	eq(t, "...is a beautiful? mor...", ex("This is a beautiful? morning", "beautiful", r(5)))
	eq(t, "", ex("", "", r(0)))
	eq(t, "a", ex("a", "a", r(0)))
	eq(t, "...b...", ex("abc", "B", r(0)))
	eq(t, "abc", ex("abc", "b", r(1)))
	eq(t, "abc...", ex("abcd", "b", r(1)))
	eq(t, "...abc", ex("zabc", "b", r(1)))
	eq(t, "...abc...", ex("zabcd", "b", r(1)))
	eq(t, "zabcd", ex("zabcd", "b", r(2)))
	eq(t, "zabcd", ex("  zabcd  ", "b", r(4)))
	eq(t, "...abc...", ex("z  abc  d", "b", r(1)))
	eq(t, "[...]is a beautiful morn[...]", ex("This is a beautiful morning", "beautiful", ExcerptOmission("[...]"), r(5)))
	eq(t,
		"This is the ultimate supercalifragilisticexpialidocious very looooooooooooooooooong looooooooooooong beautiful morning with amazing sunshine and awesome tempera[...]",
		ex("This is the ultimate supercalifragilisticexpialidocious very looooooooooooooooooong looooooooooooong beautiful morning with amazing sunshine and awesome temperatures. So what are you gonna do about it?", "very", ExcerptOmission("[...]")))
	eq(t, "...y...", ex("taylor", "y", r(0)))
	eq(t, "...ayl...", ex("taylor", "Y", r(1)))
	eq(t, "<div> The article description </div>", ex("<div> The article description </div>", "article"))
	eq(t, "...The article desc...", ex("<div> The article description </div>", "article", r(5)))
	eq(t, "The article description", ex(StripTags("<div> The article description </div>"), "article"))
	eq(t, "", ex("", ""))
	eq(t, "T...", ex("The article description", "", r(1)))
	eq(t, "The arti...", ex("The article description", "", r(8)))
	eq(t, "", ex(" ", ""))
	eq(t, "The arti...", ex("The article description", " ", r(4)))
	eq(t, "...cle description", ex("The article description", "description", r(4)))
	eq(t, "T...", ex("The article description", "T", r(0)))
	eq(t, "What i?", ex("What is the article?", "What", r(2), ExcerptOmission("?")))
	eq(t, "...ö - 二 sān 大åè...", ex("åèö - 二 sān 大åèö", "二 sān", r(4)))
	eq(t, "åèö - 二...", ex("åèö - 二 sān 大åèö", "åèö", r(4)))
	eq(t, "åèö - 二 sān 大åèö", ex("åèö - 二 sān 大åèö", "åèö - 二 sān 大åèö", r(4)))
	eq(t, "...༼...", ex("㏗༼㏗", "༼", r(0)))
	eq(t, "...ocê e...", ex("Como você está", "ê", r(2)))
	eq(t, "...ocê e...", ex("Como você está", "Ê", r(2)))
	eq(t, "João...", ex("João Antônio ", "jo", r(2)))
	eq(t, "João Antô...", ex("João Antônio", "JOÃO", r(5)))
	eq(t, "<nil>", ex("", "/"))
}

// Source: SupportStrTest::testStrBefore
func TestBefore(t *testing.T) {
	eq(t, "han", Before("hannah", "nah"))
	eq(t, "ha", Before("hannah", "n"))
	eq(t, "ééé ", Before("ééé hannah", "han"))
	eq(t, "hannah", Before("hannah", "xxxx"))
	eq(t, "hannah", Before("hannah", ""))
	eq(t, "han", Before("han0nah", "0"))
	eq(t, "", Before("", ""))
	eq(t, "", Before("", "a"))
	eq(t, "", Before("a", "a"))
	eq(t, "foo", Before("foo@@bar.com", "@"))
	eq(t, "", Before("@foo@bar.com", "@"))
}

// Source: SupportStrTest::testStrBeforeLast
func TestBeforeLast(t *testing.T) {
	eq(t, "yve", BeforeLast("yvette", "tte"))
	eq(t, "yvet", BeforeLast("yvette", "t"))
	eq(t, "ééé ", BeforeLast("ééé yvette", "yve"))
	eq(t, "", BeforeLast("yvette", "yve"))
	eq(t, "yvette", BeforeLast("yvette", "xxxx"))
	eq(t, "yvette", BeforeLast("yvette", ""))
	eq(t, "yv0et", BeforeLast("yv0et0te", "0"))
	eq(t, "", BeforeLast("", "test"))
	eq(t, "laravel", BeforeLast("laravel framework", " "))
	eq(t, "yvette", BeforeLast("yvette\tyv0et0te", "\t"))
}

// Source: SupportStrTest::testStrBetween
func TestBetween(t *testing.T) {
	eq(t, "abc", Between("abc", "", "c"))
	eq(t, "abc", Between("abc", "a", ""))
	eq(t, "b", Between("dddabcddd", "a", "c"))
	eq(t, "nn", Between("hannah", "ha", "ah"))
	eq(t, "a]ab[b", Between("[a]ab[b]", "[", "]"))
	eq(t, "foo", Between("foofoobar", "foo", "bar"))
	eq(t, "bar", Between("foobarbar", "foo", "bar"))
	eq(t, "234", Between("12345", "1", "5"))
	eq(t, "45", Between("123456789", "123", "6789"))
	eq(t, "nothing", Between("nothing", "foo", "bar"))
	// Source: SupportStrTest::testStrBetweenFirst
	eq(t, "abc", BetweenFirst("abc", "", "c"))
	eq(t, "b", BetweenFirst("dddabcddd", "a", "c"))
	eq(t, "a", BetweenFirst("[a]ab[b]", "[", "]"))
	eq(t, "foo", BetweenFirst("foofoobar", "foo", "bar"))
	eq(t, "", BetweenFirst("foobarbar", "foo", "bar"))
}

// Source: SupportStrTest::testStrAfter, testStrAfterLast
func TestAfter(t *testing.T) {
	eq(t, "nah", After("hannah", "han"))
	eq(t, "nah", After("hannah", "n"))
	eq(t, "nah", After("ééé hannah", "han"))
	eq(t, "hannah", After("hannah", "xxxx"))
	eq(t, "hannah", After("hannah", ""))
	eq(t, "nah", After("han0nah", "0"))

	eq(t, "tte", AfterLast("yvette", "yve"))
	eq(t, "e", AfterLast("yvette", "t"))
	eq(t, "e", AfterLast("ééé yvette", "t"))
	eq(t, "", AfterLast("yvette", "tte"))
	eq(t, "yvette", AfterLast("yvette", "xxxx"))
	eq(t, "yvette", AfterLast("yvette", ""))
	eq(t, "te", AfterLast("yv0et0te", "0"))
	eq(t, "foo", AfterLast("----foo", "---"))
	eq(t, "", AfterLast("café au café", "café"))
	eq(t, "", AfterLast("こんにちは世界こんにちは", "こんにちは"))
}

// Source: SupportStrTest::testStrContains, testStrContainsAll, testStrDoesntContain
func TestContains(t *testing.T) {
	eq(t, true, ContainsFold("Taylor", "ylo"))
	eq(t, true, Contains("Taylor", "ylo"))
	eq(t, true, ContainsFold("Taylor", "taylor"))
	eq(t, false, Contains("Taylor", "taylor"))
	eq(t, true, Contains("Taylor", "xxx", "ylo"))
	eq(t, false, Contains("Taylor", "xxx"))
	eq(t, false, Contains("Taylor", ""))
	eq(t, false, Contains("", ""))
	eq(t, false, ContainsFold("Taylor", ""))

	eq(t, false, ContainsAll("Taylor Otwell", "taylor", "otwell"))
	eq(t, true, ContainsAllFold("Taylor Otwell", "taylor", "otwell"))
	eq(t, true, ContainsAllFold("Taylor Otwell", "taylor"))
	eq(t, false, ContainsAll("Taylor Otwell", "taylor", "xxx"))
	eq(t, false, ContainsAllFold("Taylor Otwell", "taylor", "xxx"))
	eq(t, false, ContainsAll("Taylor Otwell"))
	eq(t, false, ContainsAllFold("Taylor Otwell"))

	eq(t, true, DoesntContainFold("Tar", "ylo"))
	eq(t, true, DoesntContain("Tar", "ylo"))
}

// Source: SupportStrTest::testConvertCase
func TestConvertCase(t *testing.T) {
	eq(t, "HELLO", ConvertCase("hello", CaseUpper))
	eq(t, "hello", ConvertCase("HELLO", CaseLower))
	eq(t, "hello", ConvertCase("HeLLo", CaseFold))
	eq(t, "ÜÖÄ", ConvertCase("üöä", CaseUpper))
	eq(t, "üöä", ConvertCase("ÜÖÄ", CaseLower))
	eq(t, "STRASSE", ConvertCase("straße", CaseUpper))
	eq(t, "STRAßE", ConvertCase("straße", CaseUpperSimple))
	eq(t, "strasse", ConvertCase("STRAßE", CaseFold))
	eq(t, "straße", ConvertCase("STRAßE", CaseFoldSimple))
	eq(t, "Hello World", ConvertCase("hello world", CaseTitle))

	defer func() {
		if recover() == nil {
			t.Fatal("unknown mode must panic")
		}
	}()

	ConvertCase("Hello", CaseMode(-1))
}

// Source: SupportStrTest::testDedup
func TestDeduplicate(t *testing.T) {
	eq(t, " laravel php framework ", Deduplicate(" laravel   php  framework "))
	eq(t, "what", Deduplicate("whaaat", "a"))
	eq(t, "/some/odd/path/", Deduplicate("/some//odd//path/", "/"))
	eq(t, "ムだム", Deduplicate("ムだだム", "だ"))
	eq(t, " laravel forever ", Deduplicate(" laravell    foreverrr  ", " ", "l", "r"))
}

// Source: SupportStrTest::testParseCallback
func TestParseCallback(t *testing.T) {
	pc := func(cb, def string) [2]string {
		c, m := ParseCallback(cb, def)

		return [2]string{c, m}
	}
	anon := "Class@anonymous\x00/laravel/382.php:8$2ec"

	eq(t, [2]string{"Class", "method"}, pc("Class@method", ""))
	eq(t, [2]string{"Class", "method"}, pc("Class@method", "foo"))
	eq(t, [2]string{"Class", "foo"}, pc("Class", "foo"))
	eq(t, [2]string{anon, "method"}, pc(anon+"@method", ""))
	eq(t, [2]string{anon, "foo"}, pc(anon, "foo"))
}

// Source: SupportStrTest::testSlug
func TestSlug(t *testing.T) {
	eq(t, "hello-world", Slug("hello world"))
	eq(t, "hello-world", Slug("hello-world"))
	eq(t, "hello-world", Slug("hello_world"))
	eq(t, "hello_world", Slug("hello_world", "_"))
	eq(t, "user-at-host", Slug("user@host"))
	eq(t, "sometext", Slug("some text", ""))
	eq(t, "", Slug("", ""))
	eq(t, "", Slug(""))

	noASCII := DefaultSlugOptions()
	noASCII.Language = ""
	eq(t, "سلام-دنیا", SlugWith("سلام دنیا", noASCII))

	dict := func(k, v string) SlugOptions {
		o := DefaultSlugOptions()
		o.Dictionary = map[string]string{k: v}

		return o
	}
	eq(t, "bsm-allah", SlugWith("بسم الله", dict("allh", "allah")))
	eq(t, "500-dollar-bill", SlugWith("500$ bill", dict("$", "dollar")))
	eq(t, "500-dollar-bill", SlugWith("500--$----bill", dict("$", "dollar")))
	eq(t, "500-dollar-bill", SlugWith("500-$-bill", dict("$", "dollar")))
	eq(t, "500-dollar-bill", SlugWith("500$--bill", dict("$", "dollar")))

	arabic := dict("@", "في")
	arabic.Language = ""
	eq(t, "أحمد-في-المدرسة", SlugWith("أحمد@المدرسة", arabic))
}

// Source: SupportStrTest::testStrStart, testFinish
func TestStartFinish(t *testing.T) {
	eq(t, "/test/string", Start("test/string", "/"))
	eq(t, "/test/string", Start("/test/string", "/"))
	eq(t, "/test/string", Start("//test/string", "/"))
	eq(t, "test/string", Start("test/string", ""))
	eq(t, "", Start("", ""))

	eq(t, "abbc", Finish("ab", "bc"))
	eq(t, "abbc", Finish("abbcbc", "bc"))
	eq(t, "abcbbc", Finish("abcbbcbc", "bc"))
	eq(t, "test/string/", Finish("test/string", "/"))
	eq(t, "test/string/", Finish("test/string//", "/"))
	eq(t, "test/string", Finish("test/string", ""))
	eq(t, "", Finish("", ""))
}

// Source: SupportStrTest::testWrap, testWrapEdgeCases, testUnwrap
func TestWrap(t *testing.T) {
	eq(t, `"value"`, Wrap("value", `"`))
	eq(t, "foo-bar-baz", Wrap("-bar-", "foo", "baz"))
	eq(t, "[]mid[]", Wrap("mid", "[]"))
	eq(t, "(mid", Wrap("mid", "(", ""))
	eq(t, "[][]", Wrap("", "[]"))
	eq(t, "«値»", Wrap("値", "«", "»"))

	eq(t, "value", Unwrap(`"value"`, `"`))
	eq(t, "value", Unwrap(`"value`, `"`))
	eq(t, "value", Unwrap(`value"`, `"`))
	eq(t, "bar", Unwrap("foo-bar-baz", "foo-", "-baz"))
	eq(t, `some: "json"`, Unwrap(`{some: "json"}`, "{", "}"))
}

// Source: SupportStrTest::testIs, testIsWithMultilineStrings
func TestIs(t *testing.T) {
	eq(t, true, Is("/", "/"))
	eq(t, false, Is("/", " /"))
	eq(t, false, Is("/", "/a"))
	eq(t, true, Is("foo/*", "foo/bar/baz"))
	eq(t, true, Is("*@*", `App\Class@method`))
	eq(t, true, Is("*@*", `app\Class@`))
	eq(t, true, Is("*@*", "@method"))
	eq(t, false, Is("*BAZ*", "foo/bar/baz"))
	eq(t, false, Is("A", "a"))
	eq(t, true, IsFold("A", "a"))
	eq(t, true, IsFold("*BAZ*", "foo/bar/baz"))
	eq(t, true, IsAnyFold("a/", "A*", "B*"))
	eq(t, false, IsAnyFold("f/", "A*", "B*"))
	eq(t, true, IsFold("foo/*", "FOO/bar"))
	eq(t, true, IsAny("a/", "a*", "b*"))
	eq(t, true, IsAny("b/", "a*", "b*"))
	eq(t, false, IsAny("f/", "a*", "b*"))
	eq(t, false, IsAny("123", "a*", "b*"))
	eq(t, true, IsAny("11211", "*2*", "b*"))
	eq(t, true, Is("*/foo", "blah/baz/foo"))
	eq(t, false, IsAny("test"))
	eq(t, false, Is("", "0"))
	eq(t, true, Is("", ""))

	eq(t, false, Is("/", "/\n"))
	eq(t, true, Is("/*", "/\n"))
	eq(t, true, Is("*/*", "\n/\n"))
	eq(t, true, Is("*", "\n\n"))
	eq(t, false, Is("", "\n"))

	ml := "<?php\n\nnamespace Illuminate\\Tests\\Support;\n\nuse Exception;"
	eq(t, true, Is(ml, ml))
	eq(t, true, Is(`*namespace Illuminate\Tests\*`, ml))
	eq(t, false, Is(`namespace Illuminate\Tests\*`, ml))
	eq(t, false, Is(`*namespace Illuminate\Tests`, ml))
	eq(t, true, Is("<?php*", ml))
	eq(t, false, Is("use Exception;*", ml))
	eq(t, true, Is("*use Exception;", ml))
	eq(t, true, Is("<?php\n\nnamespace Illuminate\\Tests\\*", ml))
	eq(t, true, Is("a**b", "axxb"))
	eq(t, true, IsFold("*ÖDE*", "sindödeundso"))
}

// Source: SupportStrTest::testIsUrl
func TestIsURL(t *testing.T) {
	for _, u := range []string{
		"https://laravel.com", "http://localhost", "http://l", "http://l:8000",
		"http://l:8000/path", "http://a.b", "http://sub.domain.com", "http://my-site.com",
		"https://example.com:8080/path?q=1#frag", "https://xn--e1afmkfd.xn--p1ai",
		"https://xn--e1afmkfd.xn--e1afmkfd.xn--p1ai", "https://1.xn--e1afmkfd.xn--p1ai",
		"http://127.0.0.1/", "http://[::1]:80/", "http://user:pass@host.com",
	} {
		if !IsURL(u) {
			t.Errorf("%q should be a URL", u)
		}
	}

	for _, u := range []string{"invalid url", "http://.", "http://...", "http:///path", "http://[zz::1]/", "http://[1.2.3.4]/"} {
		if IsURL(u) {
			t.Errorf("%q should not be a URL", u)
		}
	}

	eq(t, true, IsURL("myapp://host", "myapp"))
	eq(t, false, IsURL("https://host", "myapp"))
	eq(t, false, IsURL("x://host", "("))
}

// Source: SupportStrTest::testIsUuidWithValidUuid, testIsUuidWithInvalidUuid
func TestIsUUID(t *testing.T) {
	for _, u := range []string{
		"a0a2a2d2-0b87-4a18-83f2-2529882be2de", "145a1e72-d11d-11e8-a8d5-f2801f1b9fd1",
		"00000000-0000-0000-0000-000000000000", "ff6f8cb0-c57d-51e1-9b21-0800200c9a66",
		"FF6F8CB0-C57D-11E1-9B21-0800200C9A66",
	} {
		eq(t, true, IsUUID(u))
	}

	for _, u := range []string{
		"not a valid uuid so we can test this", "zf6f8cb0-c57d-11e1-9b21-0800200c9a66",
		"145a1e72-d11d-11e8-a8d5-f2801f1b9fd1\n", "145a1e72-d11d-11e8-a8d5-f2801f1b9fd1 ",
		" 145a1e72-d11d-11e8-a8d5-f2801f1b9fd1", "145a1e72-d11d-11e8-a8d5-f2z01f1b9fd1",
		"3f6f8cb0-c57d-11e1-9b21-0800200c9a6", "af6f8cb-c57d-11e1-9b21-0800200c9a66",
		"af6f8cb0c57d11e19b210800200c9a66", "ff6f8cb0-c57da-51e1-9b21-0800200c9a66",
	} {
		eq(t, false, IsUUID(u))
	}
}

// Source: SupportStrTest::testIsUuidWithVersion
func TestIsUUIDVersion(t *testing.T) {
	type c struct {
		uuid    string
		version int
		want    bool
	}
	for _, tc := range []c{
		{"00000000-0000-0000-0000-000000000000", 0, true},
		{"00000000-0000-0000-0000-000000000000", 1, false},
		{"145a1e72-d11d-11e8-a8d5-f2801f1b9fd1", 1, true},
		{"145a1e72-d11d-11e8-a8d5-f2801f1b9fd1", 4, false},
		{"ff6f8cb0-c57d-21e1-9b21-0800200c9a66", 2, true},
		{"76a4ba72-cc4e-3e1d-b52d-856382f408c3", 3, true},
		{"a0a2a2d2-0b87-4a18-83f2-2529882be2de", 4, true},
		{"d3b2b5a9-d433-5c58-b038-4fa13696e357", 5, true},
		{"1ef97d97-b5ab-67d8-9f12-5600051f1387", 6, true},
		{"0192e4b9-92eb-7aec-8707-1becfb1e3eb7", 7, true},
		{"07e80a1f-1629-831f-811f-c595103c91b5", 8, true},
		{"07e80a1f-1629-831f-811f-c595103c91b5", 42, false},
		{"FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF", 1, false},
		{"FFFFFFFF-FFFF-FFFF-FFFF-FFFFFFFFFFFF", UUIDMax, true},
		{"zf6f8cb0-c57d-11e1-9b21-0800200c9a66", 1, false},
		{"a0a2a2d2-0b87-4a18-03f2-2529882be2de", 4, false},
	} {
		if got := IsUUIDVersion(tc.uuid, tc.version); got != tc.want {
			t.Errorf("IsUUIDVersion(%q, %d) = %v", tc.uuid, tc.version, got)
		}
	}
}

// Source: SupportStrTest::testIsUlid
func TestIsULID(t *testing.T) {
	eq(t, true, IsULID(ULID().String()))
	eq(t, true, IsULID("01ARZ3NDEKTSV4RRFFQ69G5FAV"))
	eq(t, false, IsULID("not-a-ulid"))
	eq(t, false, IsULID("01ARZ3NDEKTSV4RRFFQ69G5FA"))
	eq(t, false, IsULID("01ARZ3NDEKTSV4RRFFQ69G5FA!"))
}

// Source: SupportStrTest::testIsJson
func TestIsJSON(t *testing.T) {
	for _, s := range []string{"1", "[1,2,3]", "[1,   2,   3]", `{"first": "John", "last": "Doe"}`} {
		eq(t, true, IsJSON(s))
	}

	for _, s := range []string{"1,", "[1,2,3", "[1,   2   3]", `{first: "John"}`, ""} {
		eq(t, false, IsJSON(s))
	}
}

// Source: SupportStrTest::testIsMatch
func TestIsMatch(t *testing.T) {
	re := regexp.MustCompile
	subject := "Hello, Laravel!"

	eq(t, true, IsMatch(subject, re(`.*,.*!`)))
	eq(t, true, IsMatch(subject, re(`(?i)laravel`)))
	eq(t, false, IsMatch(subject, re(`H.o`)))
	eq(t, false, IsMatch(subject, re(`(?i)^laravel!`)))
	eq(t, true, IsMatch(subject, re(`(?i)^laravel!`), re(`^.*$(.*)`)))
	eq(t, false, IsMatch(subject))
}

// Source: SupportStrTest::testKebab, testLower, testUpper
func TestKebabLowerUpper(t *testing.T) {
	eq(t, "laravel-php-framework", Kebab("LaravelPhpFramework"))
	eq(t, "laravel-php-framework", Kebab("Laravel Php Framework"))
	eq(t, "laravel❤-php-framework", Kebab("Laravel ❤ Php Framework"))
	eq(t, "", Kebab(""))
	eq(t, "foo bar baz", Lower("FOO BAR BAZ"))
	eq(t, "FOO BAR BAZ", Upper("foO bAr BaZ"))
	eq(t, "GROSSE", Upper("große"))
}

// Source: SupportStrTest::testLimit
func TestLimit(t *testing.T) {
	eq(t, "Laravel is...", Limit("Laravel is a free, open source PHP web application framework.", 10))
	eq(t, "这是一...", Limit("这是一段中文", 6))
	eq(t, "Laravel is a...", LimitPreserveWords("Laravel is a free, open source PHP web application framework.", 15))

	s := "The PHP framework for web artisans."
	eq(t, "The PHP...", Limit(s, 7))
	eq(t, "The PHP...", LimitPreserveWords(s, 10))
	eq(t, "The PHP", Limit(s, 7, ""))
	eq(t, "The PHP", LimitPreserveWords(s, 10, ""))
	eq(t, s, Limit(s, 100))
	eq(t, s, LimitPreserveWords(s, 100))
	eq(t, "The PHP framework...", LimitPreserveWords(s, 20))
	eq(t, "The PHP...", LimitPreserveWords(s, 7))

	cn := "这是一段中文"
	eq(t, "这是一...", LimitPreserveWords(cn, 6))
	eq(t, "这是一", Limit(cn, 6, ""))
	eq(t, "这是一", LimitPreserveWords(cn, 6, ""))
}

// Source: SupportStrTest::testLength
func TestLength(t *testing.T) {
	eq(t, 11, Length("foo bar baz"))
	eq(t, 3, Length("ééé"))
}

// Source: SupportStrTest::testNumbers
func TestNumbers(t *testing.T) {
	eq(t, "5551234567", Numbers("(555) 123-4567"))
	eq(t, "443", Numbers("L4r4v3l!"))
	eq(t, "", Numbers("Laravel!"))
}

// Source: SupportStrTest::testReplace
func TestReplace(t *testing.T) {
	eq(t, "foo bar laravel", Replace("baz", "laravel", "foo bar baz"))
	eq(t, "foo bar laravel", ReplaceFold("baz", "laravel", "foo bar Baz"))
	eq(t, "foo bar baz 8.x", Replace("?", "8.x", "foo bar baz ?"))
	eq(t, "foo bar baz 8.x", ReplaceFold("x", "8.x", "foo bar baz X"))
	eq(t, "foo/bar/baz", Replace(" ", "/", "foo bar baz"))
	eq(t, "foo bar baz", ReplaceMany([]string{"?1", "?2", "?3"}, []string{"foo", "bar", "baz"}, "?1 ?2 ?3"))
	eq(t, "Xltý kôň", ReplaceFold("ž", "X", "Žltý kôň"))
	eq(t, "žltý pes", ReplaceFold("KÔŇ", "pes", "žltý kôň"))
	eq(t, "Xltý pes", ReplaceManyFold([]string{"ž", "KÔŇ"}, []string{"X", "pes"}, "Žltý kôň"))
	eq(t, "ſ Yito X", ReplaceManyFold([]string{"s", "ž"}, []string{"X", "Y"}, "ſ žito s"))
	eq(t, "caf\xC3 X", ReplaceFold("ž", "X", "caf\xC3 ž"))
	eq(t, "abc", Replace("", "x", "abc"))
	eq(t, "abc", ReplaceFold("", "x", "abc"))
	eq(t, "a", ReplaceFold("abc", "x", "a"))
}

// Source: SupportStrTest::testReplaceArray
func TestReplaceArray(t *testing.T) {
	r := []string{"foo", "bar", "baz"}

	eq(t, "foo/bar/baz", ReplaceArray("?", r, "?/?/?"))
	eq(t, "foo/bar/baz/?", ReplaceArray("?", r, "?/?/?/?"))
	eq(t, "foo/bar", ReplaceArray("?", r, "?/?"))
	eq(t, "?/?/?", ReplaceArray("x", r, "?/?/?"))
	eq(t, "foo?/bar/baz", ReplaceArray("?", []string{"foo?", "bar", "baz"}, "?/?/?"))
	eq(t, "?", ReplaceArray("", r, "?"))
}

// Source: SupportStrTest::testReplaceFirst, testReplaceStart, testReplaceLast, testReplaceEnd
func TestReplacePositional(t *testing.T) {
	eq(t, "fooqux foobar", ReplaceFirst("bar", "qux", "foobar foobar"))
	eq(t, "foo/qux? foo/bar?", ReplaceFirst("bar?", "qux?", "foo/bar? foo/bar?"))
	eq(t, "foo foobar", ReplaceFirst("bar", "", "foobar foobar"))
	eq(t, "foobar foobar", ReplaceFirst("xxx", "yyy", "foobar foobar"))
	eq(t, "foobar foobar", ReplaceFirst("", "yyy", "foobar foobar"))
	eq(t, "1", ReplaceFirst("0", "1", "0"))
	eq(t, "Jxxxnköping Malmö", ReplaceFirst("ö", "xxx", "Jönköping Malmö"))

	eq(t, "foobar foobar", ReplaceStart("bar", "qux", "foobar foobar"))
	eq(t, "quxbar foobar", ReplaceStart("foo", "qux", "foobar foobar"))
	eq(t, "qux? foo/bar?", ReplaceStart("foo/bar?", "qux?", "foo/bar? foo/bar?"))
	eq(t, "bar foobar", ReplaceStart("foo", "", "foobar foobar"))
	eq(t, "xxxnköping Malmö", ReplaceStart("Jö", "xxx", "Jönköping Malmö"))
	eq(t, "Jönköping Malmö", ReplaceStart("", "yyy", "Jönköping Malmö"))

	eq(t, "foobar fooqux", ReplaceLast("bar", "qux", "foobar foobar"))
	eq(t, "foo/bar? foo/qux?", ReplaceLast("bar?", "qux?", "foo/bar? foo/bar?"))
	eq(t, "foobar foo", ReplaceLast("bar", "", "foobar foobar"))
	eq(t, "foobar foobar", ReplaceLast("xxx", "yyy", "foobar foobar"))
	eq(t, "foobar foobar", ReplaceLast("", "yyy", "foobar foobar"))
	eq(t, "Malmö Jönkxxxping", ReplaceLast("ö", "xxx", "Malmö Jönköping"))

	eq(t, "foobar fooqux", ReplaceEnd("bar", "qux", "foobar foobar"))
	eq(t, "foobar foo", ReplaceEnd("bar", "", "foobar foobar"))
	eq(t, "fooxxx foobar", ReplaceEnd("xxx", "yyy", "fooxxx foobar"))
	eq(t, "Malmö Jönköping", ReplaceEnd("ö", "xxx", "Malmö Jönköping"))
	eq(t, "Malmö Jönkyyy", ReplaceEnd("öping", "yyy", "Malmö Jönköping"))
	eq(t, "foobar foobar", ReplaceEnd("", "yyy", "foobar foobar"))
}

// Source: SupportStrTest::testRemove
func TestRemove(t *testing.T) {
	eq(t, "Fbar", Remove("Foobar", "o"))
	eq(t, "Foo", Remove("Foobar", "bar"))
	eq(t, "oobar", Remove("Foobar", "F"))
	eq(t, "Foobar", Remove("Foobar", "f"))
	eq(t, "oobar", RemoveFold("Foobar", "f"))
	eq(t, "Fbr", Remove("Foobar", "o", "a"))
	eq(t, "Fooar", Remove("Foobar", "f", "b"))
	eq(t, "ooar", RemoveFold("Foobar", "f", "b"))
	eq(t, "Foobar", Remove("Foo|bar", "f", "|"))
	eq(t, "ltý", RemoveFold("Žltý", "ž"))
	eq(t, "žltý ", RemoveFold("žltý kôň", "KÔŇ"))
}

// Source: SupportStrTest::testReverse
func TestReverse(t *testing.T) {
	eq(t, "FooBar", Reverse("raBooF"))
	eq(t, "Teniszütő", Reverse("őtüzsineT"))
	eq(t, "❤MultiByte☆", Reverse("☆etyBitluM❤"))
}

// Source: SupportStrTest::testSnake
func TestSnake(t *testing.T) {
	eq(t, "laravel_p_h_p_framework", Snake("LaravelPHPFramework"))
	eq(t, "laravel_php_framework", Snake("LaravelPhpFramework"))
	eq(t, "laravel php framework", Snake("LaravelPhpFramework", " "))
	eq(t, "laravel_php_framework", Snake("Laravel Php Framework"))
	eq(t, "laravel_php_framework", Snake("Laravel    Php      Framework   "))
	eq(t, "laravel__php__framework", Snake("LaravelPhpFramework", "__"))
	eq(t, "laravel_php_framework_", Snake("LaravelPhpFramework_", "_"))
	eq(t, "laravel_php_framework", Snake("laravel php Framework"))
	eq(t, "laravel_php_frame_work", Snake("laravel php FrameWork"))
	eq(t, "foo-bar", Snake("foo-bar"))
	eq(t, "foo-_bar", Snake("Foo-Bar"))
	eq(t, "foo__bar", Snake("Foo_Bar"))
	eq(t, "żółtałódka", Snake("ŻółtaŁódka"))
	eq(t, "foo", Snake("foo"))
	eq(t, "", Snake(""))
	eq(t, "foo.x.bar", Snake("FooBar", ".X."))
}

// Source: SupportStrTest::testTrim, testLtrim, testRtrim
func TestTrim(t *testing.T) {
	eq(t, "foo bar", Trim("   foo bar   "))
	eq(t, "foo bar", Trim("foo bar   "))
	eq(t, "foo bar", Trim("   foo bar"))
	eq(t, " foo bar ", Trim(" foo bar ", ""))
	eq(t, "foo bar", Trim(" foo bar ", " "))
	eq(t, "foo  bar", Trim("-foo  bar_", "-_"))
	eq(t, "foo    bar", Trim(" foo    bar "))
	eq(t, "だ", Trim("   だ    "))
	eq(t, "foo bar", Trim("\n                foo bar\n            "))
	eq(t, "\xE9", Trim(" \xE9 "))
	eq(t, "bcxy", Trim("abcxyz", "a..az..z"))
	eq(t, "", Trim("abcxyz", "a..z"))

	for _, c := range []string{" ", "\n", "\r", "\t", "\v", "\x00"} {
		eq(t, "", Trim(" "+c+" "))
		eq(t, "foo bar", Trim(c+" foo bar "+c))
		eq(t, "foo bar "+c, Ltrim(c+" foo bar "+c))
		eq(t, c+" foo bar", Rtrim(c+" foo bar "+c))
	}

	eq(t, "foo    bar ", Ltrim(" foo    bar "))
	eq(t, "\xE9 ", Ltrim(" \xE9 "))
	eq(t, "x-", Ltrim("--x-", "-"))
	eq(t, " foo    bar", Rtrim(" foo    bar "))
	eq(t, " \xE9", Rtrim(" \xE9 "))
	eq(t, "-x", Rtrim("-x--", "-"))

	// Source: SupportStrTest::testTrimAndRtrimHandleLongInteriorWhitespaceRuns
	run := strings.Repeat(" \u200B\t", 20000)
	eq(t, "["+run+"x", Trim(run+"["+run+"x"+run))
	eq(t, run+"["+run+"x", Rtrim(run+"["+run+"x"+run))
	eq(t, "", Trim(run))
	eq(t, "a b c", Trim(" a b c\u00A0\uFEFF\n"))
	eq(t, " a  b", Rtrim(" a  b \u3000\r\n"))
}

// Source: SupportStrTest::testSquish
func TestSquish(t *testing.T) {
	eq(t, "laravel php framework", Squish(" laravel   php  framework "))
	eq(t, "laravel php framework", Squish("laravel\t\tphp\n\nframework"))
	eq(t, "laravel php framework", Squish("\n            laravel\n            php\n            framework\n        "))
	eq(t, "123", Squish("   123    "))
	eq(t, "だ", Squish("   だ    "))
	eq(t, "laravel php framework", Squish("laravelㅤㅤㅤphpㅤframework"))
	eq(t, "laravel php framework", Squish("laravelᅠᅠᅠᅠᅠᅠᅠᅠᅠᅠphpᅠᅠframework"))
}

// Source: SupportStrTest::testStudly, testPascal, testCamel
func TestStudlyCamel(t *testing.T) {
	eq(t, "LaravelPHPFramework", Studly("laravel_p_h_p_framework"))
	eq(t, "LaravelPhpFramework", Studly("laravel_php_framework"))
	eq(t, "LaravelPhPFramework", Studly("laravel-phP-framework"))
	eq(t, "LaravelPhpFramework", Studly("laravel  -_-  php   -_-   framework   "))
	eq(t, "FooBar", Studly("fooBar"))
	eq(t, "FooBarBaz", Studly("foo-barBaz"))
	eq(t, "ÖffentlicheÜberraschungen", Studly("öffentliche-überraschungen"))
	eq(t, "❤MultiByte☆", Studly("❤ multi-byte☆"))
	eq(t, "LaravelRocks!", Studly("laravel rocks!"))

	eq(t, "Cbor", StudlyNormalize("CBOR"))
	eq(t, "Fmls", StudlyNormalize("FMLS"))
	eq(t, "AllCaps", StudlyNormalize("ALL_CAPS"))
	eq(t, "AllJersey", StudlyNormalize("AllJersey"))
	eq(t, "AllJersey", StudlyNormalize("all_jersey"))
	eq(t, "FooBar", StudlyNormalize("foo_bar"))
	eq(t, "XmlHttp", StudlyNormalize("XML http"))

	eq(t, "LaravelPhpFramework", Pascal("laravel-php-framework"))

	eq(t, "laravelPHPFramework", Camel("Laravel_p_h_p_framework"))
	eq(t, "laravelPhPFramework", Camel("Laravel-phP-framework"))
	eq(t, "fooBar", Camel("FooBar"))
	eq(t, "fooBarBaz", Camel("Foo-barBaz"))
	eq(t, "", Camel(""))
	eq(t, "lARAVELPHPFRAMEWORK", Camel("LARAVEL_PHP_FRAMEWORK"))
	eq(t, "laravelPhpFramework", Camel("   laravel   php   framework   "))
	eq(t, "foo1Bar", Camel("foo1_bar"))
	eq(t, "1FooBar", Camel("1 foo bar"))
	eq(t, "überUns", Camel("Über uns"))
	eq(t, "émileZola", Camel("émile_zola"))
	eq(t, "élanVital", Camel("Élan-vital"))
}

// Source: SupportStrTest::testMask
func TestMask(t *testing.T) {
	e := "taylor@email.com"

	eq(t, "tay*************", Mask(e, "*", 3))
	eq(t, "******@email.com", Mask(e, "*", 0, 6))
	eq(t, "tay*************", Mask(e, "*", -13))
	eq(t, "tay***@email.com", Mask(e, "*", -13, 3))
	eq(t, "****************", Mask(e, "*", -17))
	eq(t, "*****r@email.com", Mask(e, "*", -99, 5))
	eq(t, e, Mask(e, "*", 16))
	eq(t, e, Mask(e, "*", 16, 99))
	eq(t, e, Mask(e, "", 3))
	eq(t, "taysssssssssssss", Mask(e, "something", 3))
	eq(t, "这是一***", Mask("这是一段中文", "*", 3))
	eq(t, "**一段中文", Mask("这是一段中文", "*", 0, 2))
	eq(t, "ma*n@email.com", Mask("maan@email.com", "*", 2, 1))
	eq(t, "maria@email.co*", Mask("maria@email.com", "*", -1, 1))
	eq(t, "***************", Mask("maria@email.com", "*", -15))
	eq(t, "***************", Mask("maria@email.com", "*", 0))
}

// Source: SupportStrTest::testMatch
func TestMatch(t *testing.T) {
	re := regexp.MustCompile

	eq(t, "bar", Match(re(`bar`), "foo bar"))
	eq(t, "bar", Match(re(`foo (.*)`), "foo bar"))
	eq(t, "", Match(re(`nothing`), "foo bar"))
	eqSlice(t, []string{"bar", "bar"}, MatchAll(re(`bar`), "bar foo bar"))
	eqSlice(t, []string{"un", "ly"}, MatchAll(re(`f(\w*)`), "bar fun bar fly"))
	eqSlice(t, []string{}, MatchAll(re(`nothing`), "bar fun bar fly"))
	eq(t, "", Match(re(`pattern`), ""))
}

// Source: SupportStrTest::testCharAt
func TestCharAt(t *testing.T) {
	ca := func(s string, i int) string {
		c, ok := CharAt(s, i)
		if !ok {
			return "<false>"
		}

		return c
	}

	eq(t, "р", ca("Привет, мир!", 1))
	eq(t, "ち", ca("「こんにちは世界」", 4))
	eq(t, "w", ca("Привет, world!", 8))
	eq(t, "界", ca("「こんにちは世界」", -2))
	eq(t, "<false>", ca("「こんにちは世界」", -200))
	eq(t, "<false>", ca("Привет, мир!", 100))
}

// Source: SupportStrTest::testSubstr
func TestSubstr(t *testing.T) {
	s := "БГДЖИЛЁ"

	eq(t, "Ё", Substr(s, -1))
	eq(t, "ЛЁ", Substr(s, -2))
	eq(t, "И", Substr(s, -3, 1))
	eq(t, "ДЖИЛ", Substr(s, 2, -1))
	eq(t, "", Substr(s, 4, -4))
	eq(t, "ИЛ", Substr(s, -3, -1))
	eq(t, "ГДЖИЛЁ", Substr(s, 1))
	eq(t, "ГДЖ", Substr(s, 1, 3))
	eq(t, "БГДЖ", Substr(s, 0, 4))
	eq(t, "Ё", Substr(s, -1, 1))
	eq(t, "", Substr("Б", 2))
	eq(t, "bcd", Substr("abcde", 1, 3))
	eq(t, "de", Substr("abcde", -2))
}

// Source: SupportStrTest::testSubstrCount
func TestSubstrCount(t *testing.T) {
	s := "laravelPHPFramework"

	eq(t, 3, SubstrCount(s, "a", 0))
	eq(t, 0, SubstrCount(s, "z", 0))
	eq(t, 1, SubstrCount(s, "l", 2))
	eq(t, 1, SubstrCount(s, "k", -1))
	eq(t, 1, SubstrCount(s, "a", 1, 2))
	eq(t, 3, SubstrCount(s, "a", 1, -2))
	eq(t, 1, SubstrCount(s, "a", -10, -3))
	eq(t, 3, SubstrCount("سلام سلام سلام", "سلام", 0))
	eq(t, 2, SubstrCount("سلام سلام سلام", "سلام", 5))
	eq(t, 1, SubstrCount("سلام سلام سلام", "سلام", 5, 4))
	eq(t, 1, SubstrCount("سلام سلام سلام", "سلام", -4))
	eq(t, 2, SubstrCount("ab🙂cd🙂ef", "🙂", 0, 6))
	eq(t, 2, SubstrCount("ab🙂cd🙂ef", "🙂", 1, -1))
	eq(t, 0, SubstrCount("abc", "", 0))
}

// Source: SupportStrTest::testPosition
func TestPosition(t *testing.T) {
	pos := func(h, n string, off int) int {
		p, ok := Position(h, n, off)
		if !ok {
			return -1
		}

		return p
	}

	eq(t, 7, pos("Hello, World!", "W", 0))
	eq(t, 10, pos("This is a test string.", "test", 0))
	eq(t, 23, pos("This is a test string, test again.", "test", 15))
	eq(t, 0, pos("Hello, World!", "Hello", 0))
	eq(t, 7, pos("Hello, World!", "W", -6))
	eq(t, 18, pos("Äpfel, Birnen und Kirschen", "Kirschen", -10))
	eq(t, 9, pos(`@%€/=!"][$`, "$", 0))
	eq(t, -1, pos("Hello, World!", "w", 0))
	eq(t, -1, pos("", "test", 0))
	eq(t, -1, pos("abc", "a", 10))
}

// Source: SupportStrTest::testSubstrReplace, testSubstrReplaceWithMultibyte
func TestSubstrReplace(t *testing.T) {
	eq(t, "12:00", SubstrReplace("1200", ":", 2, 0))
	eq(t, "The Laravel Framework", SubstrReplace("The Framework", "Laravel ", 4, 0))
	eq(t, "Laravel – The PHP Framework for Web Artisans", SubstrReplace("Laravel Framework", "– The PHP Framework for Web Artisans", 8))
	eq(t, "1567", SubstrReplace("1234", "567", -3, 3))
	eq(t, "125674", SubstrReplace("1234", "567", 2, -1))
	eq(t, "125674", SubstrReplace("1234", "567", -2, -1))
	eq(t, "kengä", SubstrReplace("kenkä", "ng", -3, 2))
	eq(t, "keX", SubstrReplace("kenkä", "X", 2))
}

// Source: SupportStrTest::testTake
func TestTake(t *testing.T) {
	eq(t, "ab", Take("abcdef", 2))
	eq(t, "ef", Take("abcdef", -2))
	eq(t, "", Take("abcdef", 0))
	eq(t, "", Take("", 2))
	eq(t, "abcdef", Take("abcdef", 10))
	eq(t, "ü", Take("üöä", 1))
}

// Source: SupportStrTest::testLcfirst, testUcfirst, testUcwords, testUcsplit
func TestCaseHelpers(t *testing.T) {
	eq(t, "laravel framework", Lcfirst("Laravel framework"))
	eq(t, "мама мыла раму", Lcfirst("Мама мыла раму"))
	eq(t, "", Lcfirst(""))
	eq(t, "Laravel framework", Ucfirst("laravel framework"))
	eq(t, "Мама мыла раму", Ucfirst("мама мыла раму"))
	eq(t, "", Ucfirst(""))

	eq(t, "Laravel Framework", Ucwords("laravel framework"))
	eq(t, "Laravel-Framework", Ucwords("laravel-framework", "-"))
	eq(t, "Мама Мыла Раму", Ucwords("мама мыла раму"))
	eq(t, "JJ Watt", Ucwords("JJ watt"))

	eqSlice(t, []string{"Laravel_p_h_p_framework"}, Ucsplit("Laravel_p_h_p_framework"))
	eqSlice(t, []string{"Laravel_", "P_h_p_framework"}, Ucsplit("Laravel_P_h_p_framework"))
	eqSlice(t, []string{"laravel", "P", "H", "P", "Framework"}, Ucsplit("laravelPHPFramework"))
	eqSlice(t, []string{"Żółta", "Łódka"}, Ucsplit("ŻółtaŁódka"))
	eqSlice(t, []string{"sind", "Öde", "Und", "So"}, Ucsplit("sindÖdeUndSo"))
	eqSlice(t, []string{}, Ucsplit(""))
}

// Source: SupportStrTest::testPadBoth, testPadLeft, testPadRight
func TestPad(t *testing.T) {
	eq(t, "__Alien___", PadBoth("Alien", 10, "_"))
	eq(t, "  Alien   ", PadBoth("Alien", 10))
	eq(t, "  ❤MultiByte☆   ", PadBoth("❤MultiByte☆", 16))
	eq(t, "❤☆❤MultiByte☆❤☆❤", PadBoth("❤MultiByte☆", 16, "❤☆"))
	eq(t, "-=-=-Alien", PadLeft("Alien", 10, "-="))
	eq(t, "     Alien", PadLeft("Alien", 10))
	eq(t, "❤☆❤☆❤❤MultiByte☆", PadLeft("❤MultiByte☆", 16, "❤☆"))
	eq(t, "Alien-=-=-", PadRight("Alien", 10, "-="))
	eq(t, "❤MultiByte☆❤☆❤☆❤", PadRight("❤MultiByte☆", 16, "❤☆"))
	eq(t, "Alien", PadRight("Alien", 3))
	eq(t, "Alien", PadRight("Alien", 10, ""))
}

// Source: SupportStrTest::testSwapKeywords
func TestSwap(t *testing.T) {
	eq(t, "PHP 8 is fantastic", Swap(map[string]string{"PHP": "PHP 8", "awesome": "fantastic"}, "PHP is awesome"))
	eq(t, "foo bar baz", Swap(map[string]string{"ⓐⓑ": "baz"}, "foo bar ⓐⓑ"))
	eq(t, "abc", Swap(map[string]string{}, "abc"))
	eq(t, "XY", Swap(map[string]string{"a": "X", "ab": "XY", "": "z"}, "ab"))
}

// Source: SupportStrTest::testWordCount
func TestWordCount(t *testing.T) {
	cyr := "абвгдеёжзийклмнопрстуфхцчшщъыьэюяАБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ"

	eq(t, 2, WordCount("Hello, world!"))
	eq(t, 10, WordCount("Hi, this is my first contribution to the Laravel framework."))
	eq(t, 0, WordCount("мама"))
	eq(t, 1, WordCount("мама", cyr))
	eq(t, 3, WordCount("мама мыла раму", cyr))
	eq(t, 3, WordCount("МАМА МЫЛА РАМУ", cyr))
	eq(t, 2, WordCount("'it's fine-"))
	eq(t, 0, WordCount(""))
}

// Source: SupportStrTest::testWordWrap
func TestWordWrap(t *testing.T) {
	eq(t, "Hello<br />World", WordWrap("Hello World", 3, "<br />", false))
	eq(t, "Hel<br />lo<br />Wor<br />ld", WordWrap("Hello World", 3, "<br />", true))
	eq(t, "❤Multi<br />Byte☆❤☆❤☆❤", WordWrap("❤Multi Byte☆❤☆❤☆❤", 3, "<br />", false))
	eq(t, "žltý kôň", WordWrap("žltý kôň", 8, "\n", false))
	eq(t, "žltý\nkôň", WordWrap("žltý kôň", 4, "\n", true))
	eq(t, "žl\ntý", WordWrap("žltý", 2, "\n", true))
	eq(t, "😀😀\n😀😀", WordWrap("😀😀😀😀", 2, "\n", true))
	eq(t, "éA\x1ABé", WordWrap("é é", 1, "A\x1AB", false))
	eq(t, "❤Mu<br />lti<br />Byt<br />e☆❤<br />☆❤☆<br />❤", WordWrap("❤Multi Byte☆❤☆❤☆❤", 3, "<br />", true))
	eq(t, "The quick\nbrown fox", WordWrap("The quick brown fox", 10, "\n", false))
	eq(t, "A very\nlong\nwoooooooooooord.", WordWrap("A very long woooooooooooord.", 8, "\n", false))
	eq(t, "A very\nlong\nwooooooo\nooooord.", WordWrap("A very long woooooooooooord.", 8, "\n", true))
	eq(t, "ab\ncd\nef", WordWrap("ab\ncd ef", 3, "\n", false))
	eq(t, "ab<b>cd<b>ef", WordWrap("ab<b>cd ef", 3, "<b>", false))
	eq(t, "", WordWrap("", 3, "\n", false))

	for _, f := range []func(){
		func() { WordWrap("abc", 3, "", false) },
		func() { WordWrap("abc", 0, "\n", true) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("expected panic")
				}
			}()
			f()
		}()
	}
}

// Source: SupportStrTest::testMarkdown, testInlineMarkdown
func TestMarkdown(t *testing.T) {
	md := func(s string) string {
		out, err := Markdown(s)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}
	inline := func(s string) string {
		out, err := InlineMarkdown(s)
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	eq(t, "<p><em>hello world</em></p>\n", md("*hello world*"))
	eq(t, "<h1>hello world</h1>\n", md("# hello world"))
	eq(t, "", md(""))
	eq(t, "<em>hello world</em>\n", inline("*hello world*"))
	eq(t, `<a href="https://laravel.com"><strong>Laravel</strong></a>`+"\n", inline("[**Laravel**](https://laravel.com)"))
	eq(t, "", inline(""))
	eq(t, "# not a heading\n", inline("# not a heading"))
	eq(t, "<del>gone</del>\n", inline("~~gone~~"))
}

// Source: SupportStrTest::testRepeat, testRepeatWhenTimesIsNegative
func TestRepeat(t *testing.T) {
	eq(t, "", Repeat("Hello", 0))
	eq(t, "Hello", Repeat("Hello", 1))
	eq(t, "aaaaa", Repeat("a", 5))
	eq(t, "", Repeat("", 5))

	defer func() {
		if recover() == nil {
			t.Fatal("negative count must panic")
		}
	}()

	_ = Repeat("Hello", -2)
}

// Source: SupportStrTest::testToBase64, testFromBase64
func TestBase64(t *testing.T) {
	eq(t, "Zm9v", ToBase64("foo"))
	eq(t, "Zm9vYmFy", ToBase64("foobar"))

	for _, in := range []string{"Zm9v", "Zm9vYg==", "Zm9vYg"} {
		out, err := FromBase64(in)
		if err != nil {
			t.Fatal(err)
		}

		eq(t, true, strings.HasPrefix(out, "foo"))
	}

	if _, err := FromBase64("%%%"); err == nil {
		t.Fatal("expected error")
	}
}

// Source: SupportStrTest::testChopStart, testChopEnd
func TestChop(t *testing.T) {
	eq(t, "", ChopStart("", ""))
	eq(t, "Laravel", ChopStart("Laravel", ""))
	eq(t, "it", ChopStart("Ship it", "", "Ship "))
	eq(t, "laravel.com", ChopStart("http://laravel.com", "http://"))
	eq(t, "-http://", ChopStart("http://-http://", "http://"))
	eq(t, "http://laravel.com", ChopStart("http://laravel.com", "htp:/"))
	eq(t, "laravel.com", ChopStart("http://laravel.com", "https://", "http://"))
	eq(t, "www.laravel.com", ChopStart("http://www.laravel.com", "http://", "www."))
	eq(t, "✋", ChopStart("🌊✋", "🌊"))
	eq(t, "🌊✋", ChopStart("🌊✋", "✋"))
	eq(t, "世界", ChopStart("こんにちは世界", "Hello", "こんにちは"))

	eq(t, "", ChopEnd("", ""))
	eq(t, "Ship", ChopEnd("Ship it", "", " it"))
	eq(t, "path/to/file", ChopEnd("path/to/file.php", ".php"))
	eq(t, ".php-", ChopEnd(".php-.php", ".php"))
	eq(t, "path/to/file.php", ChopEnd("path/to/file.php", ".ph"))
	eq(t, "path/to/file", ChopEnd("path/to/file.php", ".html", ".php"))
	eq(t, "path/to/file", ChopEnd("path/to/file.php", ".php", "file"))
	eq(t, "✋", ChopEnd("✋🌊", "🌊"))
	eq(t, "Hello🌍", ChopEnd("Hello🌍World", "World"))
}

// Source: SupportStrTest::testReplaceMatches
func TestReplaceMatches(t *testing.T) {
	re := regexp.MustCompile
	upper := func(m []string) string { return "ba" + strings.ToUpper(m[1]) }

	eq(t, "foo bar bar", ReplaceMatches(re(`baz`), "bar", "foo baz bar", -1))
	eq(t, "foo baz baz", ReplaceMatches(re(`404`), "found", "foo baz baz", -1))
	eq(t, "foo baZ baR", ReplaceMatchesFunc(re(`ba(.)`), upper, "foo baz bar", -1))
	eq(t, "foo baz baz", ReplaceMatches(re(`ba(.)`), "ba$1", "foo baz baz", 1))
	eq(t, "foo bxz baz", ReplaceMatches(re(`ba(.)`), "bx$1", "foo baz baz", 1))
	eq(t, "foo baZ baz bar", ReplaceMatchesFunc(re(`ba(.)`), upper, "foo baz baz bar", 1))
	eq(t, "foo", ReplaceMatchesFunc(re(`x(y)?`), upper, "foo", -1))
	eq(t, "baZ", ReplaceMatchesFunc(re(`x(y)?|ba(.)`), func(m []string) string { return "ba" + strings.ToUpper(m[2]) }, "baz", -1))
}

// Source: SupportStrTest::testCounted, testPlural, testPluralPascal, testPluralStudly, testSingular
func TestPluralization(t *testing.T) {
	eq(t, "1 order", Counted("order", 1))
	eq(t, "2 orders", Counted("order", 2))
	eq(t, "0 orders", Counted("order", 0))
	eq(t, "3 children", Counted("child", 3))
	eq(t, "1,000 orders", Counted("order", 1000))
	eq(t, "1,234,567 orders", Counted("order", 1234567))
	eq(t, "-1,000 orders", Counted("order", -1000))

	eq(t, "Laracon", Plural("Laracon", 1))
	eq(t, "Laracons", Plural("Laracon", 3))
	eq(t, "Laracons", Plural("Laracon"))

	eq(t, "UserGroups", PluralPascal("UserGroup"))
	eq(t, "ProductCategories", PluralPascal("ProductCategory"))
	eq(t, "UserGroups", PluralPascal("UserGroup", 0))
	eq(t, "UserGroup", PluralPascal("UserGroup", 1))

	eq(t, "VerifiedHumans", PluralStudly("VerifiedHuman"))
	eq(t, "UserFeedback", PluralStudly("UserFeedback"))
	eq(t, "VerifiedHuman", PluralStudly("VerifiedHuman", 1))
	eq(t, "RealHuman", PluralStudly("RealHuman", -1))
	eq(t, "users", PluralStudly("user"))

	eq(t, "child", Singular("children"))
	eq(t, "mouse", Singular("mice"))
	eq(t, "Laracon", Singular("Laracons"))
}
