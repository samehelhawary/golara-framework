package validation

import (
	"context"
	"errors"
	"net"
	"testing"
)

// Cases ported from tests/Validation/ValidationValidatorTest.php; each block
// names the source test.

func TestStringRules(t *testing.T) {
	runCases(t, []ruleCase{
		// testValidateString
		{"string", X("aslsdlks"), true},
		{"string", X(map[string]any{"blah": "test"}), false},
		{"string", X(1.0), false},
		// testValidateAlpha
		{"alpha", X("aslsdlks"), true},
		{"alpha", X("aslsdlks\n1"), false},
		{"alpha", X("http://google.com"), false},
		{"alpha", X("ユニコードを基盤技術と"), true},
		{"alpha", X("ユニコード を基盤技術と"), false},
		{"alpha", X("नमस्कार"), true},
		{"alpha", X("आपका स्वागत है"), false},
		{"alpha", X("Continuación"), true},
		{"alpha", X("ofreció su dimisión"), false},
		{"alpha", X("❤"), false},
		{"alpha", X("123"), false},
		{"alpha", X(123.0), false},
		{"alpha", X("abc123"), false},
		{"alpha:ascii", X("Continuación"), false},
		{"alpha:ascii", X("abc"), true},
		// testValidateAlphaNum
		{"alpha_num", X("asls13dlks"), true},
		{"alpha_num", X("http://g232oogle.com"), false},
		{"alpha_num", X("१२३"), true},
		{"alpha_num", X("٧٨٩"), true},
		{"alpha_num", X("नमस्कार"), true},
		{"alpha_num:ascii", X("१२३"), false},
		{"alpha_num:ascii", X("abc123"), true},
		// testValidateAlphaDash
		{"alpha_dash", X("asls1-_3dlks"), true},
		{"alpha_dash", X("http://-g232oogle.com"), false},
		{"alpha_dash", X("नमस्कार-_"), true},
		{"alpha_dash", X("٧٨٩"), true},
		{"alpha_dash", X(12.0), true},
		{"alpha_dash:ascii", X("नमस्कार-_"), false},
		{"alpha_dash:ascii", X("a-b_c1"), true},
		// testValidateAscii
		{"ascii", X("Dusseldorf"), true},
		{"ascii", X("Düsseldorf"), false},
		// testValidateLowercase / testValidateUppercase
		{"lowercase", X("lowercase"), true},
		{"lowercase", X("Lowercase"), false},
		{"lowercase", X("lowercase123"), true},
		{"lowercase", X("aaaÀ"), false},
		{"uppercase", X("UPPERCASE"), true},
		{"uppercase", X("UPPERcase"), false},
		{"uppercase", X("UPPERCASE123"), true},
		// testValidateHexColor
		{"hex_color", X("#FFF"), true},
		{"hex_color", X("#FFFF"), true},
		{"hex_color", X("#FFFFFF"), true},
		{"hex_color", X("#FF000080"), true},
		{"hex_color", X("#ff000080"), true},
		{"hex_color", X("#FF"), false},
		{"hex_color", X("#FFFFF"), false},
		{"hex_color", X("#GGG"), false},
		{"hex_color", X("FFF"), false},
		{"hex_color", X([]any{"#FFF"}), false}, // testValidateHexColorDoesNotThrowOnNonStringValue
		// testValidateJson
		{"json", X("aslksd"), false},
		{"json", X("[]"), true},
		{"json", X(`{"name":"John","age":"34"}`), true},
		{"json", X("1"), true},
		{"json", X(1.0), true},
		{"json", X(`{"a":`), false},
		{"json", X([]any{"a"}), false},
		// testValidateBase64 (source: validateBase64 is not in the test suite; strict decode round trip)
		{"base64", X("aGVsbG8="), true},
		{"base64", X("aGVsbG8"), false},
		{"base64", X("@@@"), false},
		// testValidateStartsWith / testValidateEndsWith / doesnt_*
		{"starts_with:hello", X("hello world"), true},
		{"starts_with:hello", X("world hello"), false},
		{"starts_with:world,hello", X("hello world"), true},
		{"starts_with:hello", X([]any{"hello"}), false},
		{"ends_with:hello", X("world hello"), true},
		{"ends_with:hello", X("hello world"), false},
		{"ends_with:world,hello", X("hello world"), true},
		{"doesnt_start_with:hello", X("world hello"), true},
		{"doesnt_start_with:hello,world", X("world hello"), false},
		{"doesnt_end_with:hello", X("hello world"), true},
		{"doesnt_end_with:hello", X("world hello"), false},
		{"starts_with:1", X(12.0), true},
		// testValidateRegex
		{"regex:/^[a-z]+$/i", X("asdasdf"), true},
		{"regex:/^[a-z]+$/i", X("aasd234fsd1"), false},
		{"regex:/^a,b$/i", X("a,b"), true},
		{"regex:/^12$/i", X("12"), true},
		{"regex:/^12$/i", X(12.0), true},
		{"regex:/^[a-z]+$/", X("abc\n"), true}, // PCRE $ matches before a final newline
		{"regex:/^[a-z]+$/D", X("abc\n"), false},
		{"regex:/^[a-z]+\\z/", X("abc\n"), false},
		{"regex:#^a/b$#", X("a/b"), true},
		{"regex:/^a\\/b$/", X("a/b"), true},
		{"regex:{^ab$}", X("ab"), true},
		{"regex:/a b # comment\n/x", X("ab"), true},
		{"regex:/foo/A", X("xfoo"), false},
		{"regex:/^[a-z]+$/", X([]any{"a"}), false},
		{"not_regex:/[xyz]/i", X("foo bar"), true},
		{"not_regex:/[xyz]/i", X("foo xxx bar"), false},
		{"not_regex:/x{3,}/i", X("foo bar"), true},
		{"not_regex:/foo/u", X("foo\xFF"), false},
		{"regex:/foo/u", X("foo\xFF"), false},
		{"not_regex:/foo/", X(map[string]any{}), false},
		// testValidateEncoding (source: Rule::encoding)
		{"encoding:utf-8", X("héllo"), true},
		{"encoding:utf-8", X("h\xE9llo"), false},
		{"encoding:ascii", X("héllo"), false},
		{"encoding:ascii", X("hello"), true},
		{"encoding:latin1", X("h\xE9llo"), true},
	})
}

func TestRegexArrayRule(t *testing.T) {
	// testValidateRegex: ['x.*.z' => ['Regex:/^(jane|james)$/i']]
	set, err := Rules{"x.*.z": []string{"Regex:/^(jane|james)$/i"}}.Compile()
	if err != nil {
		t.Fatal(err)
	}
	if !set.Validate(testCtx(), map[string]any{"x": map[string]any{"y": map[string]any{"z": "james"}}}).Passes() {
		t.Error("wildcard regex failed")
	}
}

func TestCompilePCREErrors(t *testing.T) {
	for _, p := range []string{"", "a", "abc", "/abc", "/abc/q", `\abc\`, "/(?<=a)b/"} {
		if _, _, err := compilePCRE(p); err == nil {
			t.Errorf("compilePCRE(%q) succeeded", p)
		}
	}
	re, _, err := compilePCRE("  /a\\Z/")
	if err != nil || !re.MatchString("a\n") {
		t.Errorf("\\Z: %v", err)
	}
	if _, err := (Rules{"x": "encoding:ebcdic"}).Compile(); err == nil {
		t.Error("unknown encoding accepted")
	}
}

func TestEmailRule(t *testing.T) {
	runCases(t, []ruleCase{
		// testValidateEmail
		{"email", X("aslsdlks"), false},
		{"email", X([]any{"not a string"}), false},
		{"email", X("foo@gmail.com"), true},
		{"email", X("\"foo\r\nBcc: victim@example.com\"@example.com"), false},
		{"email", X("a@@s"), false},
		{"email", X("foo@bar"), true}, // RFC allows dotless domains
		{"email", X(`"foo bar"@example.com`), true},
		{"email", X(`"foo"bar"@example.com`), false},
		{"email", X("foo@[127.0.0.1]"), true},
		{"email", X("foo@[IPv6:::1]"), true},
		{"email", X("foo@[300.0.0.1]"), false},
		{"email", X("a..b@example.com"), false},
		{"email", X(".a@example.com"), false},
		{"email", X("foo@-bar.com"), false},
		{"email", X("foo@bar_baz.com"), false},
		{"email", X("@example.com"), false},
		{"email", X("foo@"), false},
		{"email", X("a\xFF@example.com"), false},
		{"email", X("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@example.com"), false},
		// testValidateEmailWithInternationalCharacters
		{"email", X("foo@gmäil.com"), true},
		// testValidateEmailWithStrictCheck
		{"email:strict", X("foo@bar "), false},
		{"email:strict", X("foo@bar.com"), true},
		{"email:strict", X(`"foo"@bar.com`), false},
		{"email:strict", X("foo@[127.0.0.1]"), false},
		{"email:rfc", X("foo@bar "), true},
		// testValidateEmailWithFilterCheck (probed with PHP 8 filter_var)
		{"email:filter", X("foo@bar"), false},
		{"email:filter", X("example@example.com"), true},
		{"email:filter", X("exämple@example.com"), false},
		{"email:filter", X("exämple@exämple.com"), false},
		{"email:filter", X("a@b.c1"), true},
		{"email:filter", X("a@1.com"), true},
		{"email:filter", X("a@[127.0.0.1]"), true},
		{"email:filter", X(`"a b"@x.com`), false},
		{"email:filter", X(`"ab"@x.com`), true},
		{"email:filter", X("a..b@x.com"), false},
		{"email:filter", X("a@b_c.com"), false},
		{"email:filter", X("a@-b.com"), false},
		// testValidateEmailWithFilterUnicodeCheck
		{"email:filter_unicode", X("foo@bar"), false},
		{"email:filter_unicode", X("example@example.com"), true},
		{"email:filter_unicode", X("exämple@example.com"), true},
		{"email:filter_unicode", X("exämple@exämple.com"), false},
		// combinations
		{"email:rfc,filter", X("foo@bar"), false},
		{"email:spoof", X("paypal@example.com"), true},
		{"email:spoof", X("pаypal@example.com"), false}, // Cyrillic а
		{"email:spoof", X("用户@例子.广告"), true},
		{"email:spoof", X("a\u200b@example.com"), false},
	})
	if _, err := (Rules{"x": "email:bogus"}).Compile(); err == nil {
		t.Error("unknown email mode accepted")
	}
}

// fakeResolver answers DNS lookups from maps, like the source's
// Validator::$fakeDnsLookups.
type fakeResolver struct {
	hosts map[string][]string
	mx    map[string][]*net.MX
}

var errNoHost = errors.New("no such host")

func (f fakeResolver) LookupHost(_ context.Context, host string) ([]string, error) {
	if h, ok := f.hosts[host]; ok {
		return h, nil
	}
	return nil, errNoHost
}

func (f fakeResolver) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if m, ok := f.mx[name]; ok {
		return m, nil
	}
	return nil, errNoHost
}

// testValidateActiveUrl and testValidateEmailWithDnsCheck, with faked DNS.
func TestDNSRules(t *testing.T) {
	prev := SetDNSResolver(fakeResolver{
		hosts: map[string][]string{"google.com": {"1.2.3.4"}, "a-only.test": {"1.2.3.4"}},
		mx: map[string][]*net.MX{
			"example.com":  {{Host: "mx.example.com.", Pref: 10}},
			"null-mx.test": {{Host: ".", Pref: 0}},
		},
	})
	defer SetDNSResolver(prev)
	runCases(t, []ruleCase{
		{"active_url", X("aslsdlks"), false},
		{"active_url", X([]any{"fdsfs", "fdsfds"}), false},
		{"active_url", X("http://google.com"), true},
		{"active_url", X("http://www.google.com.invalid"), false},
		{"active_url", X("http://%zz"), false},
		{"email:dns", X("foo@example.com"), true},
		{"email:dns", X("foo@a-only.test"), true},
		{"email:dns", X("foo@null-mx.test"), false},
		{"email:dns", X("foo@nowhere.test"), false},
	})
	if !validDNSEmail(context.Background(), "a@example.com") || validDNSEmail(context.Background(), "nodomain") ||
		validDNSEmail(context.Background(), "a@[]") {
		t.Error("validDNSEmail")
	}
}

func TestFormatRules(t *testing.T) {
	runCases(t, []ruleCase{
		// testValidateUrlWithProtocols, testValidateUrlWithValidUrls/InvalidUrls (samples)
		{"url:https,foo", X("foo://bar"), true},
		{"url:https", X("http://example.com"), false},
		{"url", X("http://localhost"), true},
		{"url", X("https://example.com/docs?a=1#b"), true},
		{"url", X("example.com"), false},
		{"url", X("http://"), false},
		{"url", X(1.0), false},
		// testValidateUuid
		{"uuid", X("00000000-0000-0000-0000-000000000000"), true},
		{"uuid", X("a0a2a2d2-0b87-4a18-83f2-2529882be2de"), true},
		{"uuid", X("A0A2A2D2-0B87-4A18-83F2-2529882BE2DE"), true},
		{"uuid", X("a0a2a2d2-0b87-4a18-83f2-2529882be2d"), false},
		{"uuid", X("not-a-uuid"), false},
		{"uuid", X(12.0), false},
		{"uuid:4", X("a0a2a2d2-0b87-4a18-83f2-2529882be2de"), true},
		{"uuid:1", X("a0a2a2d2-0b87-4a18-83f2-2529882be2de"), false},
		{"uuid:0", X("00000000-0000-0000-0000-000000000000"), true},
		{"uuid:max", X("ffffffff-ffff-ffff-ffff-ffffffffffff"), true},
		{"uuid:max", X("a0a2a2d2-0b87-4a18-83f2-2529882be2de"), false},
		// testValidateUlid
		{"ulid", X("01gd6r360bp37zj17nxb55yv40"), true},
		{"ulid", X("01GD6R360BP37ZJ17NXB55YV40"), true},
		{"ulid", X("01GD6R360BP37ZJ17NXB55YV4"), false},
		{"ulid", X("81GD6R360BP37ZJ17NXB55YV40"), false},
		{"ulid", X(1.0), false},
		// testValidateIp
		{"ip", X("aslsdlks"), false},
		{"ip", X("127.0.0.1"), true},
		{"ip", X("::1"), true},
		{"ip", X("127.0.0.01"), false},
		{"ip", X("fe80::1%eth0"), false},
		{"ip", X(1.0), false},
		{"ipv4", X("127.0.0.1"), true},
		{"ipv4", X("::1"), false},
		{"ipv6", X("::1"), true},
		{"ipv6", X("127.0.0.1"), false},
		{"ipv6", X("::ffff:127.0.0.1"), true},
		// testValidateMacAddress
		{"mac_address", X("foo"), false},
		{"mac_address", X("01-23-45-67-89-ab"), true},
		{"mac_address", X("01-23-45-67-89-AB"), true},
		{"mac_address", X("01-23-45-67-89-aB"), true},
		{"mac_address", X("01:23:45:67:89:ab"), true},
		{"mac_address", X("01:23:45:67:89:AB"), true},
		{"mac_address", X("0123.4567.89ab"), true},
		{"mac_address", X("01-23-45-67-89-ab-cd"), false},
		{"mac_address", X("01:23-45:67-89:ab"), false},
		{"mac_address", X("0123.4567.89abc"), false},
		{"mac_address", X("01-23-45-67-89-ag"), false},
		{"mac_address", X(12.0), false},
		// testValidateTimezone and the group options
		{"timezone", X("India"), false},
		{"timezone", X("Cairo"), false},
		{"timezone", X("Africa/Windhoek"), true},
		{"timezone", X("africa/windhoek"), false},
		{"timezone", X("GMT"), false},
		{"timezone", X("GMT+2"), false},
		{"timezone", X("UTC"), true},
		{"timezone", X([]any{"this_is_not_a_timezone"}), false},
		{"timezone:Africa", X("Africa/Cairo"), true},
		{"timezone:Africa", X("Europe/Paris"), false},
		{"timezone:America", X("America/New_York"), true},
		{"timezone:Antarctica", X("Antarctica/Troll"), true},
		{"timezone:Arctic", X("Arctic/Longyearbyen"), true},
		{"timezone:Asia", X("Asia/Tokyo"), true},
		{"timezone:Atlantic", X("Atlantic/Azores"), true},
		{"timezone:Australia", X("Australia/Sydney"), true},
		{"timezone:Europe", X("Europe/Paris"), true},
		{"timezone:Indian", X("Indian/Maldives"), true},
		{"timezone:Pacific", X("Pacific/Fiji"), true},
		{"timezone:UTC", X("UTC"), true},
		{"timezone:UTC", X("Europe/Paris"), false},
		{"timezone:All", X("Europe/Paris"), true},
		{"timezone:All", X("America/Buenos_Aires"), false},
		{"timezone:All_with_BC", X("America/Buenos_Aires"), true},
		{"timezone:All_with_BC", X("Europe/Paris"), true},
		{"timezone:Per_country,US", X("America/New_York"), true},
		{"timezone:Per_country,US", X("Europe/Paris"), false},
		{"timezone:per_country,eg", X("Africa/Cairo"), true},
	})
	for _, bad := range []string{"timezone:Per_country", "timezone:Mars", "uuid:9", "uuid:x"} {
		if _, err := (Rules{"x": bad}).Compile(); err == nil {
			t.Errorf("%s compiled", bad)
		}
	}
	if len(TimezoneIdentifiers()) != len(timezonesAll) {
		t.Error("TimezoneIdentifiers")
	}
}

func TestStringRuleEdges(t *testing.T) {
	runCases(t, []ruleCase{
		{"json", X(true), true},
		{"json", X(nil), false},
		{"encoding:utf-8", X(1.0), true},
		{"encoding:utf-8", X([]any{"a"}), false},
		{"encoding:windows-1252", X("\x80"), true},
		{"regex:/a [b] \\# c # comment/x", X("a]b#c"), false},
		{"regex:/a[ ]b/x", X("a b"), true},
		{"regex:/a\\ b/x", X("a b"), true},
		{"regex:/a\\$/", X("a$"), true},
		{"regex:/[$]/", X("$"), true},
		{"email", X(`"a\"b"@example.com`), true},
		{"email", X(`"a\"@example.com`), false},
		{"email", X("\"a\x01\"@example.com"), false},
		{"email", X(`"a"b@example.com`), false},
	})
	if formatDate(testNow, "Y-m-d") != "2024-06-15" {
		t.Error("formatDate")
	}
}
