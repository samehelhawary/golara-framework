package pagination

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func idItems(ids ...int) []map[string]any {
	out := make([]map[string]any, len(ids))
	for i, id := range ids {
		out[i] = map[string]any{"id": id}
	}
	return out
}

func idCursor(id int, next bool) string {
	return NewCursor([]Param{{"id", id}}, next).Encode()
}

// --- CursorTest -------------------------------------------------------------

func TestCursorEncodeMatchesSource(t *testing.T) {
	cases := []struct {
		c    *Cursor
		want string
	}{
		{NewCursor([]Param{{"id", 2}}, true), "eyJpZCI6MiwiX3BvaW50c1RvTmV4dEl0ZW1zIjp0cnVlfQ"},
		{NewCursor([]Param{{"id", int64(1)}}, false), "eyJpZCI6MSwiX3BvaW50c1RvTmV4dEl0ZW1zIjpmYWxzZX0"},
		{NewCursor([]Param{{"created_at", "2024-01-02 03:04:05"}, {"id", 422}}, true), "eyJjcmVhdGVkX2F0IjoiMjAyNC0wMS0wMiAwMzowNDowNSIsImlkIjo0MjIsIl9wb2ludHNUb05leHRJdGVtcyI6dHJ1ZX0"},
		{NewCursor([]Param{{"name", "a/b é"}}, true), "eyJuYW1lIjoiYVwvYiBcdTAwZTkiLCJfcG9pbnRzVG9OZXh0SXRlbXMiOnRydWV9"},
		{NewCursor([]Param{{"f", 1.0}}, false), "eyJmIjoxLjAsIl9wb2ludHNUb05leHRJdGVtcyI6ZmFsc2V9"},
	}
	for _, tc := range cases {
		eq(t, "encode", tc.c.Encode(), tc.want)
		eq(t, "string", tc.c.String(), tc.want)
	}
}

// Source: CursorTest::testCanEncodeAndDecodeSuccessfully
func TestCursorRoundTrip(t *testing.T) {
	c := NewCursor([]Param{{"id", 422}, {"created_at", "2024-01-02 03:04:05"}, {"score", 1.5}, {"ok", true}, {"none", nil}, {"tags", []any{"a", 1}}}, true)
	d := DecodeCursor(c.Encode())
	if d == nil || d.Encode() != c.Encode() || !d.PointsToNextItems() {
		t.Fatalf("decoded = %+v", d)
	}
	if v, _ := d.Parameter("id"); v != int64(422) {
		t.Errorf("id = %#v", v)
	}
	if v, _ := d.Parameter("score"); v != 1.5 {
		t.Errorf("score = %#v", v)
	}
	prev := DecodeCursor(NewCursor(nil, false).Encode())
	if prev == nil || !prev.PointsToPreviousItems() || len(prev.Params()) != 0 {
		t.Errorf("prev = %+v", prev)
	}
}

// Source: CursorTest::testFromEncodedReturnsNullForNonStringInput,
// testFromEncodedReturnsNullForInvalidJson,
// testFromEncodedReturnsNullWhenDecodedPayloadIsNotAnArray,
// testFromEncodedReturnsNullWhenPointsToNextItemsKeyIsMissing
func TestDecodeCursorInvalid(t *testing.T) {
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for _, s := range []string{"", b64("not-json"), b64(`"scalar"`), b64("null"), b64(`{"id":422}`), b64(`[1,2]`), b64(`{"a":1} x`), "%%%", b64(`{"a":`)} {
		if c := DecodeCursor(s); c != nil {
			t.Errorf("DecodeCursor(%q) = %+v", s, c)
		}
	}
	// Padded standard base64 decodes too.
	if c := DecodeCursor(b64(`{"id":1,"_pointsToNextItems":0}`)); c == nil || c.PointsToNextItems() {
		t.Errorf("padded = %+v", c)
	}
	if c := DecodeCursor(b64(`{"id":1,"_pointsToNextItems":"1"}`)); c == nil || !c.PointsToNextItems() {
		t.Errorf("string flag = %+v", c)
	}
}

// Source: CursorTest::testCanGetParams, testCanGetParam
func TestCursorParameters(t *testing.T) {
	now := time.Now().Format(time.DateTime)
	c := CursorFromMap(map[string]any{"id": 422, "created_at": now}, true)
	vals, err := c.Parameters([]string{"created_at", "id"})
	if err != nil || vals[0] != now || vals[1] != 422 {
		t.Errorf("parameters = %v, %v", vals, err)
	}
	if v, _ := c.Parameter("created_at"); v != now {
		t.Errorf("parameter = %v", v)
	}
	if _, err := c.Parameter("missing"); err == nil || err.Error() != "pagination: unable to find parameter [missing] in pagination item" {
		t.Errorf("missing = %v", err)
	}
	if _, err := c.Parameters([]string{"id", "nope"}); err == nil {
		t.Error("expected an error")
	}
}

// --- CursorPaginatorTest ----------------------------------------------------

// Source: CursorPaginatorTest::testReturnsRelevantContextInformation
func TestCursorPaginatorContextInformation(t *testing.T) {
	p := NewCursorPaginator(context.Background(), idItems(1, 2, 3), 2, nil, Options{Parameters: []string{"id"}})
	eq(t, "has pages", p.HasPages(), true)
	eq(t, "has more", p.HasMorePages(), true)
	eq(t, "items", jsonOf(t, p.Items()), `[{"id":1},{"id":2}]`)
	eq(t, "json", jsonOf(t, p), `{"data":[{"id":1},{"id":2}],"path":"/","per_page":2,"next_cursor":"`+idCursor(2, true)+
		`","next_page_url":"/?cursor=`+idCursor(2, true)+`","prev_cursor":null,"prev_page_url":null}`)
}

// Source: CursorPaginatorTest::testPaginatorRemovesTrailingSlashes,
// testPaginatorGeneratesUrlsWithoutTrailingSlash, testPaginatorReturnsPath,
// testItRetrievesThePaginatorOptions
func TestCursorPaginatorPaths(t *testing.T) {
	for _, path := range []string{"http://website.com/test/", "http://website.com/test"} {
		p := NewCursorPaginator(context.Background(), idItems(4, 5, 6), 2, nil, Options{Path: path, Parameters: []string{"id"}})
		eq(t, "next", p.NextPageURL(), "http://website.com/test?cursor="+idCursor(5, true))
		eq(t, "path", p.Path(), "http://website.com/test")
		eq(t, "options", p.Options().Path, path)
	}
}

// Source: CursorPaginatorTest::testCanTransformPaginatorItems
func TestCursorPaginatorThrough(t *testing.T) {
	p := NewCursorPaginator(context.Background(), idItems(4, 5, 6), 2, nil, Options{Parameters: []string{"id"}})
	p.Through(func(m map[string]any) map[string]any { return map[string]any{"id": m["id"].(int) + 2} })
	eq(t, "items", jsonOf(t, p.Items()), `[{"id":6},{"id":7}]`)
}

// Source: CursorPaginatorTest::testCursorPaginatorOnFirstAndLastPage
func TestCursorPaginatorFirstAndLast(t *testing.T) {
	p := NewCursorPaginator(context.Background(), idItems(1, 2, 3, 4), 2, nil, Options{Parameters: []string{"id"}})
	eq(t, "first", p.OnFirstPage(), true)
	eq(t, "last", p.OnLastPage(), false)
	p = NewCursorPaginator(context.Background(), idItems(3, 4), 2, CursorFromMap(map[string]any{"id": 3}, true), Options{Parameters: []string{"id"}})
	eq(t, "first", p.OnFirstPage(), false)
	eq(t, "last", p.OnLastPage(), true)
}

// Source: CursorPaginatorTest::testItemsAreConsistentlyReindexedForNextAndPreviousPages
func TestCursorPaginatorPreviousReverses(t *testing.T) {
	src := idItems(4, 3, 2)
	prev := NewCursorPaginator(context.Background(), src, 2, NewCursor([]Param{{"id", 5}}, false), Options{Parameters: []string{"id"}})
	eq(t, "items", jsonOf(t, prev.Items()), `[{"id":3},{"id":4}]`)
	eq(t, "source untouched", jsonOf(t, src), `[{"id":4},{"id":3},{"id":2}]`)
	eq(t, "has more", prev.HasMorePages(), true)
	eq(t, "prev", prev.PreviousCursor().Encode(), idCursor(3, false))
	eq(t, "next", prev.NextCursor().Encode(), idCursor(4, true))
}

// Source: CursorPaginatorTest::testReturnEmptyCursorWhenItemsAreEmpty
func TestCursorPaginatorEmpty(t *testing.T) {
	p := NewCursorPaginator(context.Background(), []map[string]any{}, 25, NewCursor([]Param{{"id", 25}}, true), Options{Path: "http://website.com/test", CursorName: "cursor", Parameters: []string{"id"}})
	eq(t, "json", jsonOf(t, p), `{"data":[],"path":"http://website.com/test","per_page":25,"next_cursor":null,"next_page_url":null,"prev_cursor":null,"prev_page_url":null}`)
}

func TestCursorPaginatorParameters(t *testing.T) {
	type rec struct{ m map[string]any }
	at := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	p := NewCursorPaginator(context.Background(), []rec{{map[string]any{"created_at": at}}, {map[string]any{"created_at": at}}}, 1, nil, Options{
		Parameters: []string{"users.created_at", ""},
		CursorParameter: func(item any, name string) (any, bool) {
			v, ok := item.(rec).m[name]
			return v, ok
		},
	})
	c := p.NextCursor()
	if v, _ := c.Parameter("users.created_at"); v != "2024-01-02 03:04:05+00:00" {
		t.Errorf("parameter = %#v", v)
	}
	eq(t, "params", len(c.Params()), 1)
	eq(t, "names", slices.Equal(p.Parameters(), []string{"users.created_at", ""}), true)

	g := NewCursorPaginator(context.Background(), []getter{{"a"}, {"b"}}, 1, nil, Options{Parameters: []string{"name"}})
	if v, _ := g.NextCursor().Parameter("name"); v != "a" {
		t.Errorf("getter = %v", v)
	}
	cp := NewCursorPaginator(context.Background(), []cursorParam{{7}, {8}}, 1, nil, Options{Parameters: []string{"id"}})
	if v, _ := cp.NextCursor().Parameter("id"); v != 7 {
		t.Errorf("cursor parameter = %v", v)
	}
	defer func() {
		if recover() == nil {
			t.Error("expected a panic for an unsupported item")
		}
	}()
	NewCursorPaginator(context.Background(), []int{1, 2}, 1, nil, Options{Parameters: []string{"id"}}).NextCursor()
}

type getter struct{ name string }

func (g getter) Get(k string) (any, bool) {
	if k == "name" {
		return []byte(g.name), true
	}
	return nil, false
}

type cursorParam struct{ id int }

func (c cursorParam) CursorParameter(string) any { return c.id }

func TestCursorPaginatorFluent(t *testing.T) {
	cur := NewCursor([]Param{{"id", 1}}, true)
	p := NewCursorPaginator(context.Background(), idItems(2, 3, 4), 2, cur, Options{Parameters: []string{"id"}})
	p.SetCursorName("c").WithPath("/posts").Appends("q", "x").Appends("c", "ignored").AppendsAll([]Param{{"n", 1}}).WithFragment("top")
	eq(t, "cursor name", p.CursorName(), "c")
	eq(t, "url", p.URL(nil), "/posts?q=x&n=1#top")
	eq(t, "next", p.NextPageURL(), "/posts?q=x&n=1&c="+idCursor(3, true)+"#top")
	eq(t, "prev", p.PreviousPageURL(), "/posts?q=x&n=1&c="+idCursor(2, false)+"#top")
	eq(t, "cursor", p.Cursor(), cur)
	eq(t, "has pages", p.HasPages(), true)
	p.WithQueryString()
	m := MapCursor(p, func(m map[string]any) map[string]any { return m })
	eq(t, "mapped next", m.NextPageURL(), p.NextPageURL())
	if _, err := MapCursorErr(p, func(map[string]any) (int, error) { return 0, errTest }); err == nil {
		t.Error("expected error")
	}
	last := NewCursorPaginator(context.Background(), idItems(9), 2, nil, Options{Parameters: []string{"id"}})
	eq(t, "no next", last.NextPageURL(), "")
	eq(t, "no prev", last.PreviousPageURL(), "")
}

var errTest = errorString("boom")

type errorString string

func (e errorString) Error() string { return string(e) }

// Source: CursorPaginatorTest::testCursorPaginatorToJson,
// testCursorPaginatorToPrettyJson; PaginatorTest::testPaginatorToPrettyJson
// (Go does not escape "/" as "\/", so the item/1 check is inverted).
func TestPaginatorPrettyJSON(t *testing.T) {
	c := NewCursorPaginator(context.Background(), idItems(1, 2, 3, 4), 2, nil, Options{Parameters: []string{"id"}})
	raw, err := c.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "to json", jsonOf(t, c), string(raw))
	for _, v := range []any{c, NewSimple(context.Background(), []string{"item/1", "item/2", "item/3"}, 3, 1)} {
		pretty, err := json.MarshalIndent(v, "", "    ")
		if err != nil {
			t.Fatal(err)
		}
		s := string(pretty)
		if !strings.Contains(s, "\n") || !strings.Contains(s, "    ") || strings.Contains(s, `\/`) {
			t.Errorf("pretty = %s", s)
		}
	}
}
