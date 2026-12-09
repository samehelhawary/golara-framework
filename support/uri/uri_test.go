package uri

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
)

// plain converts a Query into maps for comparison; lists become []any.
func plain(q Query) any {
	if q.IsList() && q.Len() > 0 {
		out := make([]any, 0, q.Len())
		for _, v := range q.All() {
			out = append(out, plainValue(v))
		}
		return out
	}
	out := map[string]any{}
	for k, v := range q.All() {
		out[k] = plainValue(v)
	}
	return out
}

func plainValue(v any) any {
	if q, ok := v.(Query); ok {
		return plain(q)
	}
	return v
}

func eq(t *testing.T, name string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got  %#v\n want %#v", name, got, want)
	}
}

// Source: SupportUriTest::test_basic_uri_interactions
func TestBasicInteractions(t *testing.T) {
	const original = "https://laravel.com/docs/installation"
	u := Of(original)
	eq(t, "origin", u.Origin(), "https://laravel.com")
	eq(t, "scheme", u.Scheme(), "https")
	eq(t, "user", u.User(), "")
	eq(t, "password", u.Password(), "")
	eq(t, "host", u.Host(), "laravel.com")
	eq(t, "port", u.Port(), 0)
	eq(t, "path", u.Path(), "docs/installation")
	eq(t, "query all", u.Query().All().Len(), 0)
	eq(t, "query string", u.Query().String(), "")
	eq(t, "query decode", u.Query().Decode(), "")
	eq(t, "fragment", u.Fragment(), "")
	eq(t, "string", u.String(), original)

	u = Of("https://taylor:password@laravel.com/docs/installation?version=1#hello")
	eq(t, "origin", u.Origin(), "https://laravel.com")
	eq(t, "user", u.User(), "taylor")
	eq(t, "userinfo", u.UserInfo(), "taylor:password")
	eq(t, "password", u.Password(), "password")
	eq(t, "fragment", u.Fragment(), "hello")
	eq(t, "query", plain(u.Query().All()), map[string]any{"version": "1"})
	eq(t, "integer", u.Query().GetInt("version"), 1)
	eq(t, "authority", u.Authority(), "taylor:password@laravel.com")
}

// Source: SupportUriTest::test_is_empty_and_is_not_empty
func TestIsEmpty(t *testing.T) {
	eq(t, "empty", Of("").IsEmpty(), true)
	eq(t, "empty not", Of("").IsNotEmpty(), false)
	eq(t, "full", Of("https://laravel.com").IsEmpty(), false)
	eq(t, "full not", Of("https://laravel.com").IsNotEmpty(), true)
	eq(t, "zero value", URI{}.String(), "")
}

// Source: SupportUriTest::test_origin
func TestOrigin(t *testing.T) {
	cases := map[string]string{
		"https://github.com:80/a/b#x": "https://github.com:80",
		"https://A.com:443/x":         "https://a.com",
		"http://a.com:80":             "http://a.com",
		"wss://a.com:8080/socket":     "wss://a.com:8080",
		"/rel":                        "",
		"mailto:x@y.z":                "",
		"file:///etc/hosts":           "",
		"":                            "",
	}
	for in, want := range cases {
		eq(t, in, Of(in).Origin(), want)
	}
}

// Source: SupportUriTest::test_without_fragment, SupportUriTest::test_without_fragment_on_uri_without_fragment
func TestWithoutFragment(t *testing.T) {
	u := Of("https://laravel.com/docs/installation#introduction")
	eq(t, "fragment", u.Fragment(), "introduction")
	w := u.WithoutFragment()
	eq(t, "removed", w.Fragment(), "")
	eq(t, "removed has", w.HasFragment(), false)
	eq(t, "value", w.String(), "https://laravel.com/docs/installation")
	eq(t, "immutable", u.Fragment(), "introduction")

	u = Of("https://laravel.com/docs")
	eq(t, "no fragment", u.WithoutFragment().String(), "https://laravel.com/docs")
}

// Source: SupportUriTest::test_complicated_query_string_parsing
func TestComplicatedQueryParsing(t *testing.T) {
	u := Of("https://example.com/users?key_1=value&key_2[sub_field]=value&key_3[]=value&key_4[9]=value&key_5[][][foo][9]=bar&key.6=value&flag_value")
	eq(t, "all", plain(u.Query().All()), map[string]any{
		"key_1":      "value",
		"key_2":      map[string]any{"sub_field": "value"},
		"key_3":      []any{"value"},
		"key_4":      map[string]any{"9": "value"},
		"key_5":      []any{[]any{map[string]any{"foo": map[string]any{"9": "bar"}}}},
		"key.6":      "value",
		"flag_value": "",
	})
	eq(t, "decode", u.Query().Decode(), "key_1=value&key_2[sub_field]=value&key_3[]=value&key_4[9]=value&key_5[][][foo][9]=bar&key.6=value&flag_value")
}

// Source: SupportUriTest::test_uri_building
func TestBuilding(t *testing.T) {
	u := URI{}.WithHost("laravel.com").
		WithScheme("https").
		WithUser("taylor", "password").
		WithPath("/docs/installation").
		WithPort(80).
		WithQuery(Q("version", 1)).
		WithFragment("hello")
	const want = "https://taylor:password@laravel.com:80/docs/installation?version=1#hello"
	eq(t, "string", u.String(), want)
	eq(t, "value", u.Value(), want)
	eq(t, "no user", u.WithUser("", "x").String(), "https://laravel.com:80/docs/installation?version=1#hello")
	eq(t, "no port", u.WithPort(0).Port(), 0)
	eq(t, "relative path", URI{}.WithHost("h").WithPath("a b").String(), "//h/a%20b")
}

// Source: SupportUriTest::test_complicated_query_string_manipulation
func TestComplicatedQueryManipulation(t *testing.T) {
	u := Of("https://laravel.com").WithQuery(Q(
		"name", "Taylor",
		"age", 38,
		"role", Q("title", "Developer", "focus", "PHP"),
		"tags", []string{"person", "employee"},
		"flag", "",
	)).WithoutQuery("name")
	eq(t, "decode", u.Query().Decode(), "age=38&role[title]=Developer&role[focus]=PHP&tags[0]=person&tags[1]=employee&flag=")
	eq(t, "replace", u.ReplaceQuery(Q("name", "Taylor")).Query().Decode(), "name=Taylor")

	u = Of("https://laravel.com?tags[]=foo")
	eq(t, "push one", plain(u.PushOntoQuery("tags", "bar").Query().All()), map[string]any{"tags": []any{"foo", "bar"}})
	eq(t, "push many", plain(u.PushOntoQuery("tags", "bar", "baz").Query().All()), map[string]any{"tags": []any{"foo", "bar", "baz"}})
	eq(t, "push unique", plain(u.PushOntoQuery("tags", "foo").Query().All()), map[string]any{"tags": []any{"foo"}})
	eq(t, "push missing", plain(u.PushOntoQuery("names", "Taylor").Query().All()), map[string]any{"tags": []any{"foo"}, "names": []any{"Taylor"}})

	u = Of("https://laravel.com?tag=foo")
	eq(t, "push scalar", plain(u.PushOntoQuery("tag", "bar").Query().All()), map[string]any{"tag": []any{"foo", "bar"}})

	u = Of("https://laravel.com?f[a]=1&f[0]=2")
	eq(t, "push map", u.PushOntoQuery("f", "3").Query().Decode(), "f[a]=1&f[0]=2&f[1]=3")
}

// Source: SupportUriTest::test_query_strings_with_dots_can_be_replaced_or_merged_consistently
func TestQueryDots(t *testing.T) {
	u := Of("https://dot.test/?foo.bar=baz")
	eq(t, "merge", u.WithQuery(Q("foo.bar", "zab")).Query().Decode(), "foo.bar=baz&foo[bar]=zab")
	eq(t, "replace", u.ReplaceQuery(Q("foo.bar", "zab")).Query().Decode(), "foo[bar]=zab")
	eq(t, "without literal", u.WithoutQuery("foo.bar").String(), "https://dot.test/")
}

// Source: SupportUriTest::test_query_strings_with_asterisks_are_treated_as_literal_keys,
// SupportUriTest::test_with_query_if_missing_treats_asterisks_as_literal_keys
func TestQueryAsterisks(t *testing.T) {
	u := Of("https://laravel.com/?role=user&tenant=10")
	eq(t, "merge", plain(u.WithQuery(Q("*", "admin")).Query().All()), map[string]any{"role": "user", "tenant": "10", "*": "admin"})
	eq(t, "if missing", plain(u.WithQueryIfMissing(Q("*", "admin")).Query().All()), map[string]any{"role": "user", "tenant": "10", "*": "admin"})
	u = Of("https://laravel.com/")
	eq(t, "empty", plain(u.WithQuery(Q("*", "admin")).Query().All()), map[string]any{"*": "admin"})
	u = Of("https://laravel.com/?filter[name]=taylor&filter[role]=user")
	eq(t, "nested", plain(u.WithQuery(Q("filter.*", "masked")).Query().All()),
		map[string]any{"filter": map[string]any{"name": "taylor", "role": "user", "*": "masked"}})
	u = Of("https://laravel.com/?role=user")
	eq(t, "replace", plain(u.ReplaceQuery(Q("*", "admin")).Query().All()), map[string]any{"*": "admin"})
}

// Source: SupportUriTest::test_decoding_the_entire_uri, SupportUriTest::test_decoding_the_entire_uri_preserves_the_fragment
func TestDecode(t *testing.T) {
	u := Of("https://laravel.com/docs/11.x/installation").WithQuery(Q("tags", []string{"first", "second"}))
	eq(t, "decode", u.Decode(), "https://laravel.com/docs/11.x/installation?tags[0]=first&tags[1]=second")
	u = Of("https://laravel.com/docs/11.x/routing?q=laravel%20docs#route-model-binding")
	eq(t, "fragment", u.Decode(), "https://laravel.com/docs/11.x/routing?q=laravel docs#route-model-binding")
	eq(t, "no query", Of("https://a.test/x").Decode(), "https://a.test/x")
}

// Source: SupportUriTest::test_with_query_if_missing
func TestWithQueryIfMissing(t *testing.T) {
	u := Of("https://laravel.com?existing=value").WithQueryIfMissing(Q("new", "parameter", "existing", "new_value"))
	eq(t, "preserve", u.Query().Decode(), "existing=value&new=parameter")

	u = Of("https://laravel.com").WithQueryIfMissing(Q(
		"name", "Taylor",
		"role", Q("title", "Developer", "focus", "PHP"),
		"tags", []any{"person", "employee"},
	))
	eq(t, "nested", u.Query().Decode(), "name=Taylor&role[title]=Developer&role[focus]=PHP&tags[0]=person&tags[1]=employee")

	u = Of("https://laravel.com?name=Taylor&tags[0]=person").WithQueryIfMissing(Q(
		"name", "Changed",
		"age", 38,
		"tags", []string{"should", "not", "change"},
	))
	eq(t, "partial", u.Query().Decode(), "name=Taylor&tags[0]=person&age=38")
	eq(t, "partial all", plain(u.Query().All()), map[string]any{"name": "Taylor", "tags": []any{"person"}, "age": "38"})

	u = Of("https://laravel.com?user[name]=Taylor").WithQueryIfMissing(Q(
		"user", Q("name", "Should Not Change", "age", 38),
		"settings", Q("theme", "dark"),
	))
	eq(t, "deep", plain(u.Query().All()), map[string]any{
		"user":     map[string]any{"name": "Taylor"},
		"settings": map[string]any{"theme": "dark"},
	})
}

// Source: SupportUriTest::test_with_query_prevents_empty_query_string
func TestEmptyQuery(t *testing.T) {
	u := Of("https://laravel.com")
	eq(t, "plain", u.String(), "https://laravel.com")
	eq(t, "empty with", u.WithQuery(Query{}).String(), "https://laravel.com")
	eq(t, "nil skipped", u.WithQuery(Q("a", nil)).String(), "https://laravel.com")
}

// Source: SupportUriTest::test_path_segments
func TestPathSegments(t *testing.T) {
	eq(t, "root", Of("https://laravel.com").PathSegments(), []string{})
	segs := Of("https://laravel.com/one/two/three").PathSegments()
	eq(t, "three", segs, []string{"one", "two", "three"})
	for _, s := range []string{
		"https://laravel.com/one/two/three?foo=bar",
		"https://laravel.com/one/two/three/?foo=bar",
		"https://laravel.com/one/two/three/#foo=bar",
	} {
		eq(t, s, len(Of(s).PathSegments()), 3)
	}
}

// Source: SupportUriTest::test_backslashes_delimiting_the_authority_are_parsed_like_browsers
func TestBackslashAuthority(t *testing.T) {
	cases := []struct{ in, host, value string }{
		{`https://evil.com\@laravel.com`, "evil.com", "https://evil.com/@laravel.com"},
		{`HTTPS://evil.com\@laravel.com`, "evil.com", "https://evil.com/@laravel.com"},
		{`https://laravel.com\docs`, "laravel.com", "https://laravel.com/docs"},
		{`https://laravel.com:8080\@evil.com`, "laravel.com", "https://laravel.com:8080/@evil.com"},
		{`https:\\evil.com`, "evil.com", "https://evil.com"},
		{`https:\evil.com`, "evil.com", "https://evil.com"},
		{`http:/\evil.com/docs`, "evil.com", "http://evil.com/docs"},
		{`wss://evil.com\@laravel.com`, "evil.com", "wss://evil.com/@laravel.com"},
		{`ftp://evil.com\@laravel.com`, "evil.com", "ftp://evil.com/@laravel.com"},
	}
	for _, c := range cases {
		u := Of(c.in)
		eq(t, c.in+" host", u.Host(), c.host)
		eq(t, c.in+" value", u.String(), c.value)
	}
}

// Source: SupportUriTest::test_backslashes_outside_the_authority_are_not_normalized,
// SupportUriTest::test_backslashes_in_non_special_scheme_authority_are_not_normalized
func TestBackslashElsewhere(t *testing.T) {
	eq(t, "encoded", Of(`https://laravel.com/a\b?x=\#\`).String(), "https://laravel.com/a%5Cb?x=%5C#%5C")
	eq(t, "query", Of(`https://laravel.com?x=\@evil.com`).Host(), "laravel.com")
	eq(t, "fragment", Of(`https://laravel.com#\@evil.com`).Host(), "laravel.com")
	u := Of(`foo://evil.com\@laravel.com`)
	eq(t, "foo host", u.Host(), "laravel.com")
	eq(t, "foo value", u.String(), "foo://evil.com%5C@laravel.com")
	eq(t, "no slashes", Of(`mailto:a\b`).String(), "mailto:a%5Cb")
}

// Source: SupportUriTest::test_has_method, test_missing_method, test_filled_method,
// test_integer_method, test_float_method, test_boolean_method, test_string_method,
// test_only_method, test_except_method
func TestQueryStringData(t *testing.T) {
	qs := Of("https://laravel.com").WithQuery(Q(
		"name", "Taylor", "age", 38, "price", 9.5, "on", "yes", "blank", " ",
		"user", Q("email", "t@x.test", "roles", []string{"a"}), "empty", Query{},
	)).Query()
	eq(t, "has", qs.Has("name", "user.email"), true)
	eq(t, "has missing", qs.Has("name", "nope"), false)
	eq(t, "has any", qs.HasAny("nope", "age"), true)
	eq(t, "has any none", qs.HasAny("nope"), false)
	eq(t, "missing", qs.Missing("nope"), true)
	eq(t, "filled", qs.Filled("name", "user"), true)
	eq(t, "filled blank", qs.Filled("blank"), false)
	eq(t, "filled absent", qs.Filled("nope"), false)
	eq(t, "string", qs.GetString("user.email"), "t@x.test")
	eq(t, "string def", qs.GetString("nope", "d"), "d")
	eq(t, "string nested", qs.GetString("user"), "")
	eq(t, "int", qs.GetInt("age"), 38)
	eq(t, "int def", qs.GetInt("name", 7), 7)
	eq(t, "int zero", qs.GetInt("name"), 0)
	eq(t, "float", qs.GetFloat("price"), 9.5)
	eq(t, "float def", qs.GetFloat("name", 1.5), 1.5)
	eq(t, "float zero", qs.GetFloat("name"), 0.0)
	eq(t, "bool", qs.GetBool("on"), true)
	eq(t, "bool false", qs.GetBool("name"), false)
	eq(t, "only", qs.Only("name", "user.email", "nope").Encode(), "name=Taylor&user%5Bemail%5D=t%40x.test")
	eq(t, "except", qs.Except("user", "age", "price", "on", "blank").Encode(), "name=Taylor")
	eq(t, "value", qs.Value(), qs.String())
	eq(t, "is empty", qs.IsEmpty(), false)
	v, ok := qs.Get("user.roles")
	eq(t, "get list", ok && v.(Query).IsList(), true)
}

func TestQueryValues(t *testing.T) {
	type stringer struct{ fmtStringer }
	q := Q(
		"b", true, "f", false, "i8", int8(1), "i16", int16(2), "i32", int32(3), "i64", int64(4),
		"u", uint(5), "u8", uint8(6), "u16", uint16(7), "u32", uint32(8), "u64", uint64(9),
		"f32", float32(1.5), "f64", 2.25, "s", stringer{}, "ints", []int{1}, "i64s", []int64{2},
		"fs", []float64{0.5}, "bs", []bool{true}, "qs", []Query{Q("a", "b")},
		"m", map[string]any{"z": 1, "a": 2}, "ms", map[string]string{"k": "v"}, "other", struct{}{},
	)
	eq(t, "encode", rawURLDecode(q.Encode()),
		"b=1&f=0&i8=1&i16=2&i32=3&i64=4&u=5&u8=6&u16=7&u32=8&u64=9&f32=1.5&f64=2.25&s=str&ints[0]=1&i64s[0]=2&fs[0]=0.5&bs[0]=1&qs[0][a]=b&m[a]=2&m[z]=1&ms[k]=v&other={}")
	eq(t, "keys", q.Keys()[:2], []string{"b", "f"})
	q.Delete("m.a")
	q.Delete("nope.x")
	q.Delete("b.x")
	q.Delete("m.nope")
	_, ok := q.Get("m.a")
	eq(t, "deleted", ok, false)
	_, ok = q.Get("b.x")
	eq(t, "get through scalar", ok, false)
	q.Set("b", "2")
	eq(t, "set replaces", rawURLDecode(q.Encode())[:3], "b=2")
	q.setPath([]string{"b", "x"}, "1")
	v, _ := q.Get("b.x")
	eq(t, "set through scalar", v, "1")
	eq(t, "literal dotted key", Q("a.b", "1").Keys(), []string{"a.b"})
	for range q.All() {
		break
	}

	defer func() { eq(t, "odd panics", recover() != nil, true) }()
	odd := []any{"a", "b"}
	Q(odd[:len(odd)-1]...)
}

func TestQNonStringKeyPanics(t *testing.T) {
	defer func() { eq(t, "panics", recover() != nil, true) }()
	Q(1, 2)
}

type fmtStringer struct{}

func (fmtStringer) String() string { return "str" }

func TestParseEdgeCases(t *testing.T) {
	eq(t, "brackets", plain(parseQuery("a[=1&[b]=2&c]=3&&d[x]y=4&e=%zz&e2=%41")),
		map[string]any{"a[": "1", "[b]": "2", "c]": "3", "d": map[string]any{"x": "4"}, "e": "%zz", "e2": "A"})
	eq(t, "overwrite", plain(parseQuery("a=1&a[b]=2")), map[string]any{"a": map[string]any{"b": "2"}})
	eq(t, "list index", plain(parseQuery("a[5]=x&a[]=y")), map[string]any{"a": map[string]any{"5": "x", "6": "y"}})

	for _, bad := range []string{"http://h:99999/", "http://h:x/", "http://[::1/", "http://[::1]x/", "http://a b/"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) succeeded", bad)
		}
	}
	if _, err := Parse("http://h:-1/"); !errors.Is(err, ErrInvalidPort) {
		t.Errorf("negative port err = %v", err)
	}
	u := Of("http://[::1]:8080/p")
	eq(t, "ipv6 host", u.Host(), "[::1]")
	eq(t, "ipv6 port", u.Port(), 8080)
	eq(t, "relative", Of("a/b?c#d").String(), "a/b?c#d")
	eq(t, "scheme only", Of("x:").Scheme(), "x")
	eq(t, "digit start", Of("1x:y").Scheme(), "")
	eq(t, "user no pass", Of("http://u@h").UserInfo(), "u")
	eq(t, "auth none", Of("/x").Authority(), "")
	eq(t, "auth port", Of("http://h:1").Authority(), "h:1")
	eq(t, "no backslash change", normalizeAuthorityBackslashes(`https:evil\x`), `https:evil\x`)
	eq(t, "no colon", normalizeAuthorityBackslashes(`a\b`), `a\b`)
	eq(t, "unicode path", Of("http://h/é").String(), "http://h/%C3%A9")

	defer func() { eq(t, "Of panics", recover() != nil, true) }()
	Of("http://h:bad")
}

func TestJSON(t *testing.T) {
	u := Of("https://a.test/x?q=1&r=<>")
	b, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "marshal", string(b), `"https://a.test/x?q=1\u0026r=%3C%3E"`)
	var back URI
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	eq(t, "roundtrip", back.String(), u.String())
	if err := json.Unmarshal([]byte(`"http://h:x"`), &back); err == nil {
		t.Error("invalid URI unmarshalled")
	}
	if err := json.Unmarshal([]byte(`1`), &back); err == nil {
		t.Error("number unmarshalled")
	}
	txt, _ := u.MarshalText()
	eq(t, "text", string(txt), u.String())
}

func TestImmutability(t *testing.T) {
	base := Of("https://a.test/?x=1")
	q := Q("y", Q("z", "1"))
	_ = base.WithQuery(q)
	_ = base.ReplaceQuery(q)
	eq(t, "base unchanged", base.String(), "https://a.test/?x=1")
	eq(t, "input unchanged", q.Encode(), "y%5Bz%5D=1")
	keys := q.Keys()
	keys[0] = "mutated"
	eq(t, "keys copy", slices.Equal(q.Keys(), []string{"y"}), true)
}

func BenchmarkParse(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_, _ = Parse("https://user:pass@example.com:8080/docs/installation?version=1&tags[]=a#intro")
	}
}

func BenchmarkString(b *testing.B) {
	u := Of("https://user:pass@example.com:8080/docs/installation?version=1&tags[]=a#intro")
	b.ReportAllocs()
	for b.Loop() {
		_ = u.String()
	}
}

func BenchmarkWithQuery(b *testing.B) {
	u := Of("https://example.com/docs?version=1")
	q := Q("page", 2, "tags", []string{"a", "b"})
	b.ReportAllocs()
	for b.Loop() {
		_ = u.WithQuery(q)
	}
}
