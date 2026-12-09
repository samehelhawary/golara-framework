package messagebag

import (
	"encoding/json"
	"slices"
	"testing"
)

func eq(t *testing.T, name string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}

func TestUniquenessAndAdd(t *testing.T) {
	// Source: SupportMessageBagTest::testUniqueness, testMessagesAreAdded
	b := New()
	b.Add("foo", "bar").Add("foo", "bar").Add("boom", "bust")
	eq(t, "foo", b.Get("foo"), []string{"bar"})
	eq(t, "boom", b.Get("boom"), []string{"bust"})
	eq(t, "keys", b.Keys(), []string{"foo", "boom"})
}

func TestMerge(t *testing.T) {
	// Source: testMessagesMayBeMerged, testMessageBagsCanBeMerged
	b := New(map[string][]string{"username": {"foo"}})
	b.MergeMap(map[string][]string{"username": {"bar"}})
	eq(t, "username", b.Get("username"), []string{"foo", "bar"})

	b2 := New(map[string][]string{"foo": {"bar"}})
	b2.Merge(New(map[string][]string{"foo": {"baz"}, "bar": {"foo"}}))
	eq(t, "foo", b2.Get("foo"), []string{"bar", "baz"})
	eq(t, "bar", b2.Get("bar"), []string{"foo"})
	b2.Merge(nil)
}

func TestGetAndFirst(t *testing.T) {
	// Source: testGetReturnsArrayOfMessagesByKey, testGetReturnsArrayOfMessagesByImplicitKey,
	// testFirstReturnsSingleMessage, testFirstReturnsEmptyStringIfNoMessagesFound,
	// testFirstReturnsSingleMessageFromDotKeys, testFirstFindsMessageForWildcardKey
	b := New()
	b.Add("foo", "bar").Add("foo", "baz")
	b.Add("foo.1", "bar").Add("foo.2", "baz")
	eq(t, "foo", b.Get("foo"), []string{"bar", "baz"})
	eq(t, "foo.*", b.Get("foo.*"), []string{"bar", "baz"})
	groups := b.GetMatching("foo.*")
	if len(groups) != 2 || groups[0].Key != "foo.1" || groups[1].Messages[0] != "baz" {
		t.Errorf("GetMatching = %v", groups)
	}
	if b.First("foo") != "bar" || b.First("") != "bar" || b.First("missing") != "" {
		t.Error("First")
	}
	if b.Get("missing") != nil {
		t.Error("Get missing should be nil")
	}
	d := New()
	d.Add("name.first", "jon")
	if d.First("name.first") != "jon" || d.First("name.*") != "jon" {
		t.Error("dot keys")
	}
	if New().First("") != "" {
		t.Error("empty First")
	}
}

func TestHas(t *testing.T) {
	// Source: testHasIndicatesExistence, testMissingIndicatesNonExistence,
	// testHasWithKeyNull, testHasAnyIndicatesExistence, testHasAnyWithKeyNull,
	// testHasIndicatesExistenceOfAllKeys, testHasIndicatesNoneExistence
	b := New()
	if b.Has() || b.Has("foo") || b.HasAny("foo") {
		t.Error("empty bag has nothing")
	}
	b.Add("foo", "bar").Add("bar", "foo").Add("boom", "baz")
	if !b.Has("foo") || !b.Has() || !b.Has("foo", "bar", "boom") || b.Has("foo", "bar", "boom", "baz") {
		t.Error("Has")
	}
	if !b.HasAny("foo", "baz") || b.HasAny("baz", "biz") {
		t.Error("HasAny")
	}
	if b.Missing("foo") || !b.Missing("baz", "biz") {
		t.Error("Missing")
	}
	b.Add("empty", "")
	if b.Has("empty") {
		t.Error("an empty message is not a message")
	}
}

func TestAddIfForgetUnique(t *testing.T) {
	// Source: testAddIf, testForget, testUnique
	b := New()
	b.AddIf(true, "foo", "bar").AddIf(false, "bar", "foo")
	if !b.Has("foo") || b.Has("bar") {
		t.Error("AddIf")
	}
	b.Add("bar", "bar").Forget("foo").Forget("nope")
	eq(t, "keys", b.Keys(), []string{"bar"})
	eq(t, "unique", b.Unique(), []string{"bar"})
	eq(t, "unique formatted", b.Unique(":key"), []string{"bar"})
}

func TestAllAndFormat(t *testing.T) {
	// Source: testAllReturnsAllMessages, testFormatIsRespected, testGetFormat
	b := New()
	b.Add("foo", "bar").Add("boom", "baz")
	eq(t, "all", b.All(), []string{"bar", "baz"})
	eq(t, "all formatted", b.All("<p>:message</p>"), []string{"<p>bar</p>", "<p>baz</p>"})
	b.SetFormat("<p>:message</p>")
	if b.First("foo") != "<p>bar</p>" || b.First("foo", ":message") != "bar" || b.Format() != "<p>:message</p>" {
		t.Error("format")
	}
	eq(t, "key", b.Get("foo", ":key :message"), []string{"foo bar"})
	if New().Format() != ":message" {
		t.Error("default format")
	}
}

func TestJSONAndCount(t *testing.T) {
	// Source: testMessageBagReturnsCorrectArray, testMessageBagReturnsExpectedJson,
	// testCountReturnsCorrectValue, testCountable, testToString, testConstructor,
	// testIsEmpty*, testIsNotEmpty*, testConstructorUniquenessConsistency
	b := New()
	b.Add("foo", "bar").Add("boom", "baz")
	if got := b.String(); got != `{"foo":["bar"],"boom":["baz"]}` {
		t.Errorf("JSON = %s", got)
	}
	out, err := json.Marshal(map[string]any{"errors": b})
	if err != nil || string(out) != `{"errors":{"foo":["bar"],"boom":["baz"]}}` {
		t.Errorf("nested JSON = %s %v", out, err)
	}
	b.Add("boom", "bust")
	if b.Count() != 3 || !b.Any() || b.IsEmpty() || !b.IsNotEmpty() {
		t.Error("count")
	}
	m := b.Messages()
	m["foo"][0] = "changed"
	if b.First("foo") != "bar" {
		t.Error("Messages should copy")
	}
	c := New(map[string][]string{"country": {"Azerbaijan", "Azerbaijan"}, "capital": {"Baku"}, "empty": nil})
	eq(t, "country", c.Get("country"), []string{"Azerbaijan"})
	eq(t, "keys", c.Keys(), []string{"capital", "country", "empty"})
	if c.Count() != 2 {
		t.Errorf("count = %d", c.Count())
	}
	var nilBag *Bag
	if !nilBag.IsEmpty() || nilBag.Count() != 0 || nilBag.String() != "{}" {
		t.Error("nil bag")
	}
	e := New()
	e.Add("x", "y")
	e.Forget("x")
	if e.String() != "{}" || !New().IsEmpty() {
		t.Error("empty")
	}
	z := New(map[string][]string{"k": {}})
	if z.String() != `{"k":[]}` {
		t.Errorf("empty key JSON = %s", z.String())
	}
}

func TestViewErrorBag(t *testing.T) {
	// Source: SupportViewErrorBagTest
	v := NewViewErrorBag()
	if v.HasBag() || v.Any() || v.Count() != 0 || v.Bag("login").IsNotEmpty() {
		t.Error("empty view bag")
	}
	b := New()
	b.Add("email", "bad")
	v.Put("default", b).Put("login", New(map[string][]string{"password": {"wrong"}}))
	v.Put("default", b)
	if !v.HasBag() || !v.HasBag("login") || v.HasBag("x") {
		t.Error("HasBag")
	}
	eq(t, "bags", v.Bags(), []string{"default", "login"})
	if v.Count() != 1 || !v.Any() || !v.Has("email") || v.First("email") != "bad" || v.Bag("login").First("password") != "wrong" {
		t.Error("forwarding")
	}
	eq(t, "get", v.Get("email"), []string{"bad"})
	eq(t, "all", v.All(), []string{"bad"})
	if v.String() != `{"email":["bad"]}` {
		t.Errorf("String = %s", v.String())
	}
	var nv *ViewErrorBag
	if nv.HasBag() || nv.Bags() != nil || nv.Bag("x") == nil {
		t.Error("nil view bag")
	}
}

func BenchmarkMessageBagFirst(b *testing.B) {
	bag := New()
	for _, k := range []string{"name", "email", "password", "items.0.name", "items.1.name"} {
		bag.Add(k, "The "+k+" field is required.")
	}
	b.ReportAllocs()
	for b.Loop() {
		if bag.First("email") == "" {
			b.Fatal("missing")
		}
	}
}
