package str

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strings"
	"testing"
	"time"
)

func sb(s string) Stringable { return Of(s) }

// Source: SupportStringableTest::testClassBasename
func TestStringableClassBasename(t *testing.T) {
	eq(t, "SupportStringableTest", sb(`Illuminate\Tests\Support\SupportStringableTest`).ClassBasename().String())
	eq(t, "Str", sb("support/str/Str").ClassBasename().String())
}

// Source: SupportStringableTest::testIsAscii, testIsUrl, testIsUuid, testIsUlid, testIsJson
func TestStringablePredicates(t *testing.T) {
	eq(t, true, sb("A").IsASCII())
	eq(t, false, sb("ù").IsASCII())
	eq(t, true, sb("https://laravel.com").IsURL())
	eq(t, false, sb("invalid url").IsURL())
	eq(t, true, sb("2cdc7039-65a6-4ac7-8e5d-d554a98e7b15").IsUUID())
	eq(t, true, sb("2cdc7039-65a6-4ac7-8e5d-d554a98e7b15").IsUUIDVersion(4))
	eq(t, false, sb("2cdc7039-65a6-4ac7-8e5d-d554a98").IsUUID())
	eq(t, true, sb("01GJSNW9MAF792C0XYY8RX6QFT").IsULID())
	eq(t, false, sb("01GJSNW9MAF-792C0XYY8RX6ssssss-QFT").IsULID())
	eq(t, true, sb(`{"first": "John"}`).IsJSON())
	eq(t, false, sb("{first: }").IsJSON())
	eq(t, true, sb("").IsEmpty())
	eq(t, false, sb("A").IsEmpty())
	eq(t, true, sb("A").IsNotEmpty())
	eq(t, true, sb("foo/bar").Is("foo/*"))
	eq(t, true, sb("FOO/bar").IsFold("foo/*"))
	eq(t, true, sb("foo").Exactly("foo"))
	eq(t, false, sb("Foo").Exactly("foo"))
	eq(t, true, sb("foo bar").Test(regexp.MustCompile(`bar`)))
	eq(t, true, sb("foo bar").IsMatch(regexp.MustCompile(`x`), regexp.MustCompile(`bar`)))
}

// Source: SupportStringableTest::testIsBlank, testIsNotBlank
func TestStringableIsBlank(t *testing.T) {
	eq(t, true, sb("").IsBlank())
	eq(t, true, sb("   ").IsBlank())
	eq(t, true, sb("\t\n\r\x00\x0B").IsBlank())
	eq(t, true, sb("<p>   </p>").StripTags().IsBlank())
	eq(t, false, sb("A").IsBlank())
	eq(t, false, sb("0").IsBlank())
	eq(t, false, sb("\u00a0").IsBlank())
	eq(t, false, sb("\u200b").IsBlank())
	eq(t, true, sb("A").IsNotBlank())
}

// Source: SupportStringableTest::testWhen, testUnless, testWhenContains and the other When* tests
func TestStringableConditionals(t *testing.T) {
	appendFn := func(s string) Callback {
		return func(x Stringable) Stringable { return x.Append(s) }
	}

	eq(t, "when true", sb("when").When(true, appendFn(" true")).String())
	eq(t, "when", sb("when").When(false, appendFn(" true")).String())
	eq(t, "when false fallback", sb("when").When(false, appendFn(" true"), appendFn(" false fallback")).String())
	eq(t, "unless false", sb("unless").Unless(false, appendFn(" false")).String())
	eq(t, "unless true fallbacks to default", sb("unless").Unless(true, appendFn("x"), appendFn(" true fallbacks to default")).String())

	tony := func(x Stringable) Stringable { return x.Prepend("Tony ").Title() }
	arno := func(x Stringable) Stringable { return x.Prepend("Arno ").Title() }

	eq(t, "Tony Stark", sb("stark").WhenContains([]string{"tar"}, tony, arno).String())
	eq(t, "stark", sb("stark").WhenContains([]string{"xxx"}, tony).String())
	eq(t, "Arno Stark", sb("stark").WhenContains([]string{"xxx"}, tony, arno).String())
	eq(t, "Tony Stark", sb("tony stark").WhenContainsAll([]string{"tony", "stark"}, func(x Stringable) Stringable { return x.Title() }).String())
	eq(t, "tony stark", sb("tony stark").WhenContainsAll([]string{"xxx"}, func(x Stringable) Stringable { return x.Title() }).String())

	eq(t, "empty", sb("").WhenEmpty(appendFn("empty")).String())
	eq(t, "full", sb("full").WhenEmpty(appendFn("empty")).String())
	eq(t, "full!", sb("full").WhenNotEmpty(appendFn("!")).String())

	eq(t, "Tony Stark", sb("tony stark").WhenEndsWith([]string{"ark"}, func(x Stringable) Stringable { return x.Title() }).String())
	eq(t, "tony stark", sb("tony stark").WhenEndsWith([]string{"xxx"}, func(x Stringable) Stringable { return x.Title() }).String())
	eq(t, "Tony Stark", sb("tony stark").WhenDoesntEndWith([]string{"xxx"}, func(x Stringable) Stringable { return x.Title() }).String())
	eq(t, "Nailed it...!", sb("Tony Stark").WhenExactly("Tony Stark", func(Stringable) Stringable { return Of("Nailed it...!") }).String())
	eq(t, "Iron Man", sb("Tony Stark").WhenNotExactly("Tony", func(Stringable) Stringable { return Of("Iron Man") }).String())
	eq(t, "Winner: /", sb("/").WhenIs("/", func(x Stringable) Stringable { return x.Prepend("Winner: ") }).String())
	eq(t, "Ascii: A", sb("A").WhenIsASCII(func(x Stringable) Stringable { return x.Prepend("Ascii: ") }).String())
	eq(t, "ù", sb("ù").WhenIsASCII(func(x Stringable) Stringable { return x.Prepend("Ascii: ") }).String())
	eq(t, "Uuid: 2cdc7039-65a6-4ac7-8e5d-d554a98e7b15",
		sb("2cdc7039-65a6-4ac7-8e5d-d554a98e7b15").WhenIsUUID(func(x Stringable) Stringable { return x.Prepend("Uuid: ") }).String())
	eq(t, "Ulid: 01GJSNW9MAF792C0XYY8RX6QFT",
		sb("01GJSNW9MAF792C0XYY8RX6QFT").WhenIsULID(func(x Stringable) Stringable { return x.Prepend("Ulid: ") }).String())
	eq(t, "Tony Stark", sb("tony stark").WhenStartsWith([]string{"ton"}, func(x Stringable) Stringable { return x.Title() }).String())
	eq(t, "Tony Stark", sb("tony stark").WhenDoesntStartWith([]string{"xxx"}, func(x Stringable) Stringable { return x.Title() }).String())

	// Source: SupportStringableTest::testWhenTest
	winner := func(x Stringable) Stringable { return x.Prepend("Winner: ") }
	again := func(Stringable) Stringable { return Of("Try again") }

	eq(t, "Winner: foo bar", sb("foo bar").WhenTest(regexp.MustCompile(`bar`), winner, again).String())
	eq(t, "Try again", sb("foo bar").WhenTest(regexp.MustCompile(`link`), winner, again).String())
	eq(t, "foo bar", sb("foo bar").WhenTest(regexp.MustCompile(`link`), winner).String())
}

// Source: SupportStringableTest::testDirname, testBasename
func TestStringablePaths(t *testing.T) {
	eq(t, "/framework/tests", sb("/framework/tests/Support").Dirname().String())
	eq(t, "/framework", sb("/framework/tests/Support").Dirname(2).String())
	eq(t, ".", sb("framework").Dirname().String())
	eq(t, ".", sb(".").Dirname().String())
	eq(t, "/", sb("/framework/").Dirname().String())
	eq(t, "/", sb("/").Dirname().String())
	eq(t, "", sb("").Dirname().String())
	eq(t, "/a", sb("/a//b").Dirname().String())

	eq(t, "Support", sb("/framework/tests/Support").Basename().String())
	eq(t, "Str.php", sb("/framework/src/Str.php").Basename().String())
	eq(t, "Str", sb("/framework/src/Str.php").Basename(".php").String())
	eq(t, ".php", sb(".php").Basename(".php").String())
	eq(t, "", sb("/").Basename().String())
}

// Source: SupportStringableTest::testNewLine, testAppend, testPrepend
func TestStringableAppend(t *testing.T) {
	eq(t, "Laravel\n", sb("Laravel").NewLine().String())
	eq(t, "foo\n\nbar", sb("foo").NewLine(2).Append("bar").String())
	eq(t, "foobar", sb("foo").Append("bar").String())
	eq(t, "foobarbaz", sb("baz").Prepend("foo", "bar").String())
}

// Source: SupportStringableTest::testExplode
func TestStringableExplode(t *testing.T) {
	eqSlice(t, []string{"Foo", "Bar", "Baz"}, sb("Foo Bar Baz").Explode(" "))
	eqSlice(t, []string{"Foo", "Bar Baz"}, sb("Foo Bar Baz").Explode(" ", 2))
	eqSlice(t, []string{"Foo", "Bar"}, sb("Foo Bar Baz").Explode(" ", -1))
	eqSlice(t, []string{}, sb("Foo Bar Baz").Explode(" ", -3))
	eqSlice(t, []string{"Foo Bar Baz"}, sb("Foo Bar Baz").Explode(" ", 0))
	eqSlice(t, []string{"Foo Bar Baz"}, sb("Foo Bar Baz").Explode(""))
}

// Source: SupportStringableTest::testChunk, testSplit
func TestStringableSplit(t *testing.T) {
	eqSlice(t, []string{"foo", "bar", "baz"}, sb("foobarbaz").SplitLength(3))
	eqSlice(t, []string{"ab", "c"}, sb("abc").SplitLength(2))
	eqSlice(t, []string{"日本", "語"}, sb("日本語").SplitLength(2))
	eqSlice(t, []string{}, sb("abc").SplitLength(0))
	eqSlice(t, []string{"one", "two", "three"}, sb("one, two,three").Split(regexp.MustCompile(`[\s,]+`)))
	eqSlice(t, []string{"one", "two,three"}, sb("one, two,three").Split(regexp.MustCompile(`[\s,]+`), 2))
}

// Source: SupportStringableTest::testStripTags
func TestStripTags(t *testing.T) {
	eq(t, "beforeafter", sb("before<br>after").StripTags().String())
	eq(t, "before<br>after", sb("before<br>after").StripTags("<br>").String())
	eq(t, "before<br>after", sb("<strong>before</strong><br>after").StripTags("<br>").String())
	eq(t, "<strong>before</strong><br>after", sb("<strong>before</strong><br>after").StripTags("<br><strong>").String())
	eq(t, "<strong>before</strong>after", StripTags("<strong>before</strong><br>after", "strong"))
	eq(t, "a link b", StripTags(`a <a href="x>y">link</a> b`))
	eq(t, "a < b", StripTags("a < b"))
	eq(t, "ab", StripTags("a<!-- x > y -->b"))
	eq(t, "ab", StripTags("a<?php echo 1 ?>b"))
	eq(t, "a", StripTags("a<b"))
	eq(t, "a", StripTags("a<!-- never closed"))
	eq(t, `link`, StripTags(`<a href="x>y">link</a>`))
}

// Source: SupportStringableTest::testScan
func TestScan(t *testing.T) {
	eqSlice(t, []string{"123456"}, sb("SN/123456").Scan("SN/%d"))
	eqSlice(t, []string{"Otwell", "Taylor"}, sb("Otwell, Taylor").Scan("%[^,],%s"))
	eqSlice(t, []string{"filename", "jpg"}, sb("filename.jpg").Scan("%[^.].%s"))
	eqSlice(t, []string{"age", "25", "1.5"}, Scan("age: 25 1.5", "%[a-z]: %d %f"))
	eqSlice(t, []string{"ff", "17", "a"}, Scan("ff 17 abc", "%x %o %c"))
	eqSlice(t, []string{"12", "5"}, Scan("12345", "%2d%*2d%d"))
	eqSlice(t, []string{"x", ""}, Scan("x-1", "%c+%d"))
	eqSlice(t, []string{"5"}, Scan("100% 5", "100%% %d"))
	eqSlice(t, []string{""}, Scan("abc", "%d"))
	eqSlice(t, []string{""}, Scan("abc", "%q"))
	eqSlice(t, []string{"]a"}, Scan("]a!", "%[]a]"))
	eqSlice(t, nil, Scan("abc", "abc%"))
	eqSlice(t, []string{""}, Scan("", "%s"))
	eqSlice(t, []string{"-12"}, Scan("-12", "%d"))
	eqSlice(t, nil, Scan("abc", "abc%5"))
	eqSlice(t, []string{""}, Scan("x", "y%s"))
	eqSlice(t, []string{""}, Scan("1 x", "1 %%%d"))
}

// Source: SupportStringableTest::testToInteger
func TestToInteger(t *testing.T) {
	eq(t, 123, sb("123").ToInteger())
	eq(t, 78, sb("078").ToInteger())
	eq(t, 901, sb(" 901").ToInteger())
	eq(t, 0, sb("nan").ToInteger())
	eq(t, 1, sb("1ab").ToInteger())
	eq(t, 2, sb("2_000").ToInteger())
	eq(t, -42, sb("-42x").ToInteger())
	eq(t, 255, sb("ff").ToInteger(16))
	eq(t, 255, sb("0xff").ToInteger(16))
	eq(t, 255, sb("0xff").ToInteger(0))
	eq(t, 8, sb("010").ToInteger(0))
	eq(t, 5, sb("0b101").ToInteger(0))
	eq(t, 9, sb("0o11").ToInteger(0))
	eq(t, 12, sb("12").ToInteger(0))
	eq(t, 0, sb("12").ToInteger(99))
	eq(t, math.MaxInt64, sb("99999999999999999999").ToInteger())
	eq(t, math.MinInt64, sb("-9223372036854775808").ToInteger())
	eq(t, math.MinInt64, sb("-99999999999999999999").ToInteger())
}

// Source: SupportStringableTest::testToFloat
func TestToFloat(t *testing.T) {
	eq(t, 1.23, sb("1.23").ToFloat())
	eq(t, 0.6, sb(".6").ToFloat())
	eq(t, 0.78, sb("0.78").ToFloat())
	eq(t, 90.1, sb(" 90.1").ToFloat())
	eq(t, 0.0, sb("nan").ToFloat())
	eq(t, 1.0, sb("1.ab").ToFloat())
	eq(t, 1e3, sb("1e3").ToFloat())
	eq(t, 2.0, sb("2e").ToFloat())
	eq(t, -1.5, sb("-1.5e+0x").ToFloat())
	eq(t, 0.0, sb(".").ToFloat())
	eq(t, math.Inf(1), sb("1e999").ToFloat())
}

// Source: SupportStringableTest::testBooleanMethod
func TestToBoolean(t *testing.T) {
	for _, s := range []string{"1", "true", "TRUE", "on", "yes", " yes "} {
		eq(t, true, sb(s).ToBoolean())
	}

	for _, s := range []string{"0", "false", "off", "no", "", "foo"} {
		eq(t, false, sb(s).ToBoolean())
	}
}

func TestToDate(t *testing.T) {
	d, err := sb("2024-01-02T03:04:05Z").ToDate()
	if err != nil {
		t.Fatal(err)
	}

	eq(t, 2024, d.Year())

	d, err = sb("02/01/2024").ToDate("02/01/2006")
	if err != nil {
		t.Fatal(err)
	}

	eq(t, time.January, d.Month())
}

// Source: SupportStringableTest::testHash
func TestHash(t *testing.T) {
	h := func(alg, s string) string {
		out, err := sb(s).Hash(alg)
		if err != nil {
			t.Fatal(err)
		}

		return out.String()
	}

	eq(t, "acbd18db4cc2f85cedef654fccc4a4d8", h("md5", "foo"))
	eq(t, "0beec7b5ea3f0fdbc95d0dd47f3c5bc275da8a33", h("sha1", "foo"))
	eq(t, "97df3588b5a3f24babc3851b372f0ba71a9dcdded43b14b9d06961bfc1707d9d", h("sha256", "foobarbaz"))
	eq(t, "8c736521", h("crc32b", "foo"))

	for _, alg := range []string{"sha224", "sha384", "sha512", "fnv132", "fnv1a32", "fnv164", "fnv1a64"} {
		eq(t, true, h(alg, "foo") != "")
	}

	if _, err := sb("foo").Hash("xxh3"); !errors.Is(err, ErrUnsupportedHash) {
		t.Fatalf("want ErrUnsupportedHash, got %v", err)
	}
}

// Source: SupportStringableTest::testJsonSerialize, testGet, testToString
func TestStringableValue(t *testing.T) {
	b, err := json.Marshal(map[string]Stringable{"a": sb(`foo "bar"`)})
	if err != nil {
		t.Fatal(err)
	}

	eq(t, `{"a":"foo \"bar\""}`, string(b))
	eq(t, "foo", sb("foo").Value())
	eq(t, "foo", sb("foo").ToString())
	eq(t, "", Stringable{}.String())
}

// Source: SupportStringableTest::testPipe, testTap
func TestStringablePipeTap(t *testing.T) {
	eq(t, "FOO", sb("foo").Pipe(strings.ToUpper).String())

	var seen string

	eq(t, "foo", sb("foo").Tap(func(s Stringable) { seen = s.String() }).String())
	eq(t, "foo", seen)
}

// Source: SupportStringableTest wrappers: every method delegating to a Str
// function is exercised here against the free function.
func TestStringableWrappers(t *testing.T) {
	s := sb("  Hello World, hello golara  ")
	re := regexp.MustCompile(`(?i)h(ello)`)

	checks := []struct {
		got, want string
	}{
		{s.After("World").String(), After(s.String(), "World")},
		{s.AfterLast("l").String(), AfterLast(s.String(), "l")},
		{s.Before("World").String(), Before(s.String(), "World")},
		{s.BeforeLast("l").String(), BeforeLast(s.String(), "l")},
		{s.Between("H", "o").String(), Between(s.String(), "H", "o")},
		{s.BetweenFirst("H", "o").String(), BetweenFirst(s.String(), "H", "o")},
		{s.Ascii().String(), Ascii(s.String())},
		{sb("ⓐ🎂").Transliterate("?", false).String(), "a?"},
		{s.Camel().String(), Camel(s.String())},
		{s.ChopStart("  He").String(), ChopStart(s.String(), "  He")},
		{s.ChopEnd("a  ").String(), ChopEnd(s.String(), "a  ")},
		{s.ConvertCase(CaseUpper).String(), Upper(s.String())},
		{sb("order").Counted(2).String(), "2 orders"},
		{s.Deduplicate().String(), Deduplicate(s.String())},
		{s.Finish("!").String(), Finish(s.String(), "!")},
		{s.Kebab().String(), Kebab(s.String())},
		{s.Limit(5).String(), Limit(s.String(), 5)},
		{s.LimitPreserveWords(9).String(), LimitPreserveWords(s.String(), 9)},
		{s.Lower().String(), Lower(s.String())},
		{s.Mask("*", 3).String(), Mask(s.String(), "*", 3)},
		{s.Match(re).String(), "ello"},
		{sb("a1b2").Numbers().String(), "12"},
		{sb("x").PadBoth(3).String(), " x "},
		{sb("x").PadLeft(3, "-").String(), "--x"},
		{sb("x").PadRight(3, "-").String(), "x--"},
		{sb("child").Plural().String(), "children"},
		{sb("UserGroup").PluralStudly().String(), "UserGroups"},
		{sb("UserGroup").PluralPascal(1).String(), "UserGroup"},
		{s.Remove("l").String(), Remove(s.String(), "l")},
		{s.RemoveFold("H").String(), RemoveFold(s.String(), "H")},
		{sb("abc").Reverse().String(), "cba"},
		{sb("ab").Repeat(2).String(), "abab"},
		{s.Replace("l", "L").String(), Replace("l", "L", s.String())},
		{s.ReplaceFold("HELLO", "bye").String(), ReplaceFold("HELLO", "bye", s.String())},
		{s.ReplaceMany([]string{"l"}, []string{"L"}).String(), Replace("l", "L", s.String())},
		{sb("?/?").ReplaceArray("?", []string{"a", "b"}).String(), "a/b"},
		{s.ReplaceFirst("l", "L").String(), ReplaceFirst("l", "L", s.String())},
		{s.ReplaceStart("  ", "").String(), ReplaceStart("  ", "", s.String())},
		{s.ReplaceLast("l", "L").String(), ReplaceLast("l", "L", s.String())},
		{s.ReplaceEnd("  ", "").String(), ReplaceEnd("  ", "", s.String())},
		{s.ReplaceMatches(re, "j$1").String(), ReplaceMatches(re, "j$1", s.String(), -1)},
		{s.ReplaceMatchesFunc(re, func(m []string) string { return m[1] }, 1).String(), ReplaceMatchesFunc(re, func(m []string) string { return m[1] }, s.String(), 1)},
		{s.Squish().String(), Squish(s.String())},
		{s.Start("/").String(), Start(s.String(), "/")},
		{s.Upper().String(), Upper(s.String())},
		{s.Title().String(), Title(s.String())},
		{s.Headline().String(), Headline(s.String())},
		{s.Initials(true).String(), Initials(s.String(), true)},
		{s.Apa().String(), Apa(s.String())},
		{sb("children").Singular().String(), "child"},
		{s.Slug().String(), Slug(s.String())},
		{s.SlugWith(DefaultSlugOptions()).String(), Slug(s.String())},
		{s.Snake().String(), Snake(s.String())},
		{s.Studly().String(), Studly(s.String())},
		{sb("CBOR").StudlyNormalize().String(), "Cbor"},
		{s.Pascal().String(), Pascal(s.String())},
		{s.Substr(2, 5).String(), Substr(s.String(), 2, 5)},
		{s.SubstrReplace("X", 2, 1).String(), SubstrReplace(s.String(), "X", 2, 1)},
		{s.Swap(map[string]string{"Hello": "Bye"}).String(), Swap(map[string]string{"Hello": "Bye"}, s.String())},
		{s.Take(4).String(), Take(s.String(), 4)},
		{s.Trim().String(), Trim(s.String())},
		{s.Ltrim().String(), Ltrim(s.String())},
		{s.Rtrim().String(), Rtrim(s.String())},
		{sb("Abc").Lcfirst().String(), "abc"},
		{sb("abc").Ucfirst().String(), "Abc"},
		{sb("a b").Ucwords().String(), "A B"},
		{s.Words(2).String(), Words(s.String(), 2)},
		{s.WordWrap(10, "\n", false).String(), WordWrap(s.String(), 10, "\n", false)},
		{sb("x").Wrap("[", "]").String(), "[x]"},
		{sb("[x]").Unwrap("[", "]").String(), "x"},
		{sb("foo").ToBase64().String(), "Zm9v"},
	}

	for i, c := range checks {
		if c.got != c.want {
			t.Errorf("check %d: got %q, want %q", i, c.got, c.want)
		}
	}

	ch, ok := s.CharAt(2)
	eq(t, "H", ch)
	eq(t, true, ok)
	eq(t, true, s.Contains("World"))
	eq(t, true, s.ContainsFold("WORLD"))
	eq(t, true, s.ContainsAll("Hello", "World"))
	eq(t, true, s.ContainsAllFold("HELLO", "WORLD"))
	eq(t, true, s.DoesntContain("xyz"))
	eq(t, false, s.DoesntContainFold("WORLD"))
	eq(t, true, s.StartsWith("  H"))
	eq(t, true, s.DoesntStartWith("x"))
	eq(t, true, s.EndsWith("a  "))
	eq(t, true, s.DoesntEndWith("x"))
	eq(t, Length(s.String()), s.Length())
	eq(t, 1, s.SubstrCount("World", 0))
	eq(t, WordCount(s.String()), s.WordCount())

	p, ok := s.Position("World", 0)
	eq(t, 8, p)
	eq(t, true, ok)

	cls, method := sb("A@b").ParseCallback("")
	eq(t, "A", cls)
	eq(t, "b", method)

	eqSlice(t, []string{"ello", "ello"}, s.MatchAll(re))
	eqSlice(t, []string{"Hello", "World"}, sb("HelloWorld").Ucsplit())

	ex, ok := s.Excerpt("World", ExcerptRadius(1))
	eq(t, "...World,...", ex)
	eq(t, true, ok)

	dec, err := sb("Zm9v").FromBase64()
	eq(t, "foo", dec.String())
	eq(t, nil, err)

	md, err := sb("*a*").Markdown()
	eq(t, "<p><em>a</em></p>\n", md.String())
	eq(t, nil, err)

	md, err = sb("*a*").InlineMarkdown()
	eq(t, "<em>a</em>\n", md.String())
	eq(t, nil, err)
}
