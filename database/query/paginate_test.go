package query

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/pagination"
)

// countThen answers aggregate queries with count and other selects with
// rows.
func countThen(f *fakeConn, count int64, rows ...database.Record) {
	f.selectFn = func(sql string, _ []any) []database.Record {
		if strings.Contains(sql, `as "aggregate"`) {
			return []database.Record{rec("aggregate", count)}
		}
		return rows
	}
}

func usePath(t *testing.T, path string) {
	t.Helper()
	pagination.SetCurrentPathResolver(func(context.Context) string { return path })
	t.Cleanup(func() { pagination.SetCurrentPathResolver(nil) })
}

func rawBinds(t *testing.T, b *Builder, typ BindingType, want ...any) {
	t.Helper()
	got := b.bindings[typ]
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s bindings\n got: %#v\nwant: %#v", typ, got, want)
	}
}

// --- getCountForPagination ---------------------------------------------------

func countIs(t *testing.T, b *Builder, columns []any, wantSQL string, want int64) {
	t.Helper()
	f := fake(b)
	countThen(f, want)
	n, err := b.GetCountForPagination(bg, columns...)
	if err != nil || n != want {
		t.Fatalf("GetCountForPagination = %d, %v", n, err)
	}
	eqCall(t, f.last(t), wantSQL)
}

// Source: DatabaseQueryBuilderTest::testGetCountForPaginationWithBindings
func TestGetCountForPaginationWithBindings(t *testing.T) {
	b := base().From("users").SelectSub(func(q *Builder) { q.Select("body").From("posts").Where("id", 4) }, "post")
	countIs(t, b, nil, `select count(*) as "aggregate" from "users"`, 1)
	binds(t, b, 4)
}

// Source: DatabaseQueryBuilderTest::testGetCountForPaginationWithColumnAliases
func TestGetCountForPaginationWithColumnAliases(t *testing.T) {
	columns := []any{"body as post_body", "teaser", "posts.created as published"}
	b := base().From("posts").Select(columns...)
	countIs(t, b, columns, `select count("body", "teaser", "posts"."created") as "aggregate" from "posts"`, 1)
}

// Source: DatabaseQueryBuilderTest::testGetCountForPaginationWithUnion,
// testGetCountForPaginationWithUnionOrders,
// testGetCountForPaginationWithUnionLimitAndOffset
func TestGetCountForPaginationWithUnion(t *testing.T) {
	const want = `select count(*) as "aggregate" from ((select "id" from "posts") union (select "id" from "videos")) as "temp_table"`
	videos := func() *Builder { return base().From("videos").Select("id") }
	countIs(t, base().From("posts").Select("id").Union(videos()), nil, want, 1)
	countIs(t, base().From("posts").Select("id").Union(videos()).Latest(), nil, want, 1)
	countIs(t, base().From("posts").Select("id").Union(videos()).Limit(15).Offset(1), nil, want, 1)
}

// Source: DatabaseQueryBuilderTest::testGetCountForPaginationWithGroupedUnionLimitAndOffset,
// testGetCountForPaginationWithGroupedUnionOrders
func TestGetCountForPaginationWithGroupedUnion(t *testing.T) {
	const want = `select count(*) as "aggregate" from ((select "category" from "posts" group by "category") union all (select "category" from "videos")) as "aggregate_table"`
	videos := func() *Builder { return base().From("videos").Select("category") }
	countIs(t, base().From("posts").Select("category").GroupBy("category").UnionAll(videos()).Limit(15).Offset(1), nil, want, 1)

	b := base().From("posts").Select("category").GroupBy("category").UnionAll(videos()).OrderBy("category").OrderByRaw("field(category, ?)", "news")
	countIs(t, b, nil, want, 1)
	rawBinds(t, b, BindingUnionOrder, "news")
}

func TestGetCountForPaginationWithGroupsAndJoins(t *testing.T) {
	b := base().From("users").Join("posts", "users.id", "=", "posts.user_id").GroupBy("users.id").Having("votes", ">", 2).OrderBy("name").Limit(3)
	countThen(fake(b), 4)
	if n, err := b.GetCountForPagination(bg); n != 4 || err != nil {
		t.Fatalf("count = %d %v", n, err)
	}
	eqCall(t, fake(b).last(t), `select count(*) as "aggregate" from (select "users".* from "users" inner join "posts" on "users"."id" = "posts"."user_id" group by "users"."id" having "votes" > ?) as "aggregate_table"`, 2)

	empty := base().From("users")
	fake(empty).selectFn = func(string, []any) []database.Record { return nil }
	if n, err := empty.GetCountForPagination(bg); n != 0 || err != nil {
		t.Fatalf("empty = %d %v", n, err)
	}
	bad := base().From("users").GroupBy("x").Where("a", "bogus-op", 1)
	bad.err = errors.New("broken")
	if _, err := bad.GetCountForPagination(bg); err == nil {
		t.Fatal("expected the builder error")
	}
}

// --- paginate ------------------------------------------------------------------

func twoRows() []database.Record {
	return []database.Record{rec("test", "foo"), rec("test", "bar")}
}

func checkLengthAware(t *testing.T, p *pagination.LengthAware[database.Record], total, perPage, page int, path, pageName string, n int) {
	t.Helper()
	if p.Total() != total || p.PerPage() != perPage || p.CurrentPage() != page || p.Path() != path || p.PageName() != pageName || p.Count() != n {
		t.Fatalf("paginator = total %d per %d page %d path %q name %q count %d", p.Total(), p.PerPage(), p.CurrentPage(), p.Path(), p.PageName(), p.Count())
	}
}

// Source: DatabaseQueryBuilderTest::testPaginate,
// testPaginateWithSpecificColumns
func TestPaginate(t *testing.T) {
	usePath(t, "http://foo.bar?page=3")
	b := base().From("users")
	f := fake(b)
	countThen(f, 2, twoRows()...)
	p, err := b.PaginateWith(bg, PageOptions{PerPage: 16, Columns: []any{"test"}, PageName: "page-name", Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	checkLengthAware(t, p, 2, 16, 1, "http://foo.bar?page=3", "page-name", 2)
	eqCall(t, f.calls[0], `select count(*) as "aggregate" from "users"`)
	eqCall(t, f.calls[1], `select "test" from "users" limit 16 offset 0`)
	eq(t, b, `select * from "users" limit 16 offset 0`)
	if got := p.URL(2); got != "http://foo.bar?page=3&page-name=2" {
		t.Fatalf("url = %s", got)
	}

	b = base().From("users")
	countThen(fake(b), 2, rec("id", 3, "name", "Taylor"), rec("id", 5, "name", "Mohamed"))
	p, err = b.Paginate(bg, 16, 2, "id", "name")
	if err != nil {
		t.Fatal(err)
	}
	checkLengthAware(t, p, 2, 16, 2, "http://foo.bar?page=3", "page", 2)
	eqCall(t, fake(b).last(t), `select "id", "name" from "users" limit 16 offset 16`)
}

// Source: DatabaseQueryBuilderTest::testPaginateWithDefaultArguments
func TestPaginateWithDefaultArguments(t *testing.T) {
	usePath(t, "http://foo.bar?page=3")
	pagination.SetCurrentPageResolver(func(context.Context, string) int { return 1 })
	t.Cleanup(func() { pagination.SetCurrentPageResolver(nil) })
	b := base().From("users")
	countThen(fake(b), 2, twoRows()...)
	p, err := b.Paginate(bg, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	checkLengthAware(t, p, 2, 15, 1, "http://foo.bar?page=3", "page", 2)
	eqCall(t, fake(b).last(t), `select * from "users" limit 15 offset 0`)
}

// Source: DatabaseQueryBuilderTest::testPaginateWhenNoResults
func TestPaginateWhenNoResults(t *testing.T) {
	usePath(t, "http://foo.bar?page=3")
	b := base().From("users")
	countThen(fake(b), 0)
	p, err := b.Paginate(bg, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	checkLengthAware(t, p, 0, 15, 1, "http://foo.bar?page=3", "page", 0)
	if len(fake(b).calls) != 1 {
		t.Fatalf("the rows were fetched: %v", fake(b).calls)
	}
}

// Source: DatabaseQueryBuilderTest::testPaginateWithTotalOverride
func TestPaginateWithTotalOverride(t *testing.T) {
	b := base().From("users")
	countThen(fake(b), 99, twoRows()...)
	total := 10
	p, err := b.PaginateWith(bg, PageOptions{PerPage: 16, Page: 1, Total: &total})
	if err != nil {
		t.Fatal(err)
	}
	if p.Total() != 10 || len(fake(b).calls) != 1 {
		t.Fatalf("total = %d, calls = %v", p.Total(), fake(b).calls)
	}
}

func TestPaginateOptionsAndErrors(t *testing.T) {
	b := base().From("users")
	countThen(fake(b), 40, twoRows()...)
	p, err := b.PaginateWith(bg, PageOptions{PerPageFunc: func(total int) int { return total / 4 }, Page: 2})
	if err != nil || p.PerPage() != 10 || p.LastPage() != 4 {
		t.Fatalf("PerPageFunc: %v %v", p, err)
	}

	fail := base().From("users")
	fake(fail).err = errors.New("db down")
	if _, err := fail.Paginate(bg, 5, 1); err == nil {
		t.Fatal("count error not returned")
	}
	total := 3
	if _, err := fail.PaginateWith(bg, PageOptions{Total: &total, Page: 1}); err == nil {
		t.Fatal("get error not returned")
	}
	if _, err := fail.SimplePaginate(bg, 5, 1); err == nil {
		t.Fatal("simple error not returned")
	}
	scanErr := errors.New("scan")
	ok := base().From("users")
	countThen(fake(ok), 2, twoRows()...)
	if _, err := PaginateScan(bg, ok, PageOptions{Page: 1}, func(database.Record) (int, error) { return 0, scanErr }); !errors.Is(err, scanErr) {
		t.Fatalf("scan err = %v", err)
	}
	if _, err := SimplePaginateScan(bg, ok, PageOptions{Page: 1}, func(database.Record) (int, error) { return 0, scanErr }); !errors.Is(err, scanErr) {
		t.Fatalf("scan err = %v", err)
	}
	broken := base().From("users")
	broken.err = errors.New("broken")
	if _, err := broken.Paginate(bg, 5, 1); err == nil {
		t.Fatal("builder error not returned")
	}
}

func TestSimplePaginate(t *testing.T) {
	usePath(t, "http://foo.bar")
	b := base().From("users")
	fake(b).selectFn = func(string, []any) []database.Record {
		return []database.Record{rec("id", 1), rec("id", 2), rec("id", 3)}
	}
	p, err := b.SimplePaginate(bg, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `select * from "users" limit 3 offset 4`)
	if !p.HasMorePages() || p.Count() != 2 || p.NextPageURL() != "http://foo.bar?page=4" {
		t.Fatalf("simple = %+v", p)
	}
	p, err = b.SimplePaginateWith(bg, PageOptions{PageName: "p"})
	if err != nil || p.PerPage() != 15 || p.PageName() != "p" || p.HasMorePages() {
		t.Fatalf("defaults = %+v %v", p, err)
	}
	eqCall(t, fake(b).last(t), `select * from "users" limit 16 offset 0`)
}

// --- cursorPaginate ------------------------------------------------------------

func cursorOf(kv ...any) *pagination.Cursor {
	params := make([]pagination.Param, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		params = append(params, pagination.Param{Key: kv[i].(string), Value: kv[i+1]})
	}
	return pagination.NewCursor(params, true)
}

func cursorPage(t *testing.T, b *Builder, o CursorOptions, rows ...database.Record) *pagination.CursorPaginator[database.Record] {
	t.Helper()
	fake(b).selectFn = func(string, []any) []database.Record { return rows }
	p, err := b.CursorPaginateWith(bg, o)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func params(t *testing.T, p *pagination.CursorPaginator[database.Record], want ...string) {
	t.Helper()
	if !reflect.DeepEqual(p.Parameters(), want) {
		t.Fatalf("parameters = %v, want %v", p.Parameters(), want)
	}
}

// Source: DatabaseQueryBuilderTest::testCursorPaginate
func TestCursorPaginate(t *testing.T) {
	c := cursorOf("test", "bar")
	usePath(t, "http://foo.bar?cursor="+c.Encode())
	b := base().From("foobar").OrderBy("test")
	p := cursorPage(t, b, CursorOptions{PerPage: 16, Columns: []any{"test"}, CursorName: "cursor-name", Cursor: c}, twoRows()...)
	eq(t, b, `select * from "foobar" where ("test" > ?) order by "test" asc limit 17`, "bar")
	eqCall(t, fake(b).last(t), `select "test" from "foobar" where ("test" > ?) order by "test" asc limit 17`, "bar")
	params(t, p, "test")
	if p.Cursor() != c || p.CursorName() != "cursor-name" || p.Path() != "http://foo.bar?cursor="+c.Encode() || p.Count() != 2 {
		t.Fatalf("paginator = %+v", p)
	}
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateMultipleOrderColumns
func TestCursorPaginateMultipleOrderColumns(t *testing.T) {
	b := base().From("foobar").OrderBy("test").OrderBy("another")
	p := cursorPage(t, b, CursorOptions{PerPage: 16, Cursor: cursorOf("test", "bar", "another", "foo")},
		rec("test", "foo", "another", 1), rec("test", "bar", "another", 2))
	eq(t, b, `select * from "foobar" where ("test" > ? or ("test" = ? and ("another" > ?))) order by "test" asc, "another" asc limit 17`, "bar", "bar", "foo")
	params(t, p, "test", "another")
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWrapsOrderColumnsContainingParentheses
func TestCursorPaginateWrapsOrderColumnsContainingParentheses(t *testing.T) {
	column := "id) or 1=1 or (id"
	b := base().From("foobar").OrderBy(column).OrderBy("id")
	cursorPage(t, b, CursorOptions{PerPage: 16, Cursor: cursorOf(column, "bar", "id", "foo")}, rec("id", 1), rec("id", 2))
	eq(t, b, `select * from "foobar" where ("id) or 1=1 or (id" > ? or ("id) or 1=1 or (id" = ? and ("id" > ?))) order by "id) or 1=1 or (id" asc, "id" asc limit 17`, "bar", "bar", "foo")
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithDefaultArguments
func TestCursorPaginateWithDefaultArguments(t *testing.T) {
	c := cursorOf("test", "bar")
	pagination.SetCurrentCursorResolver(func(context.Context, string) *pagination.Cursor { return c })
	t.Cleanup(func() { pagination.SetCurrentCursorResolver(nil) })
	b := base().From("foobar").OrderBy("test")
	p := cursorPage(t, b, CursorOptions{}, twoRows()...)
	eq(t, b, `select * from "foobar" where ("test" > ?) order by "test" asc limit 16`, "bar")
	if p.PerPage() != 15 || p.CursorName() != "cursor" || p.Cursor() != c {
		t.Fatalf("paginator = %+v", p)
	}
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWhenNoResults
func TestCursorPaginateWhenNoResults(t *testing.T) {
	b := base().From("foobar").OrderBy("test")
	p := cursorPage(t, b, CursorOptions{})
	eq(t, b, `select * from "foobar" order by "test" asc limit 16`)
	if p.Cursor() != nil || p.Count() != 0 || p.NextCursor() != nil {
		t.Fatalf("paginator = %+v", p)
	}
	params(t, p, "test")
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithSpecificColumns
func TestCursorPaginateWithSpecificColumns(t *testing.T) {
	b := base().From("foobar").OrderBy("id")
	p := cursorPage(t, b, CursorOptions{PerPage: 16, Columns: []any{"id", "name"}, Cursor: cursorOf("id", 2)},
		rec("id", 3, "name", "Taylor"), rec("id", 5, "name", "Mohamed"))
	eq(t, b, `select * from "foobar" where ("id" > ?) order by "id" asc limit 17`, 2)
	eqCall(t, fake(b).last(t), `select "id", "name" from "foobar" where ("id" > ?) order by "id" asc limit 17`, 2)
	params(t, p, "id")
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithMixedOrders
func TestCursorPaginateWithMixedOrders(t *testing.T) {
	b := base().From("foobar").OrderBy("foo").OrderByDesc("bar").OrderBy("baz")
	p := cursorPage(t, b, CursorOptions{PerPage: 16, Cursor: cursorOf("foo", 1, "bar", 2, "baz", 3)},
		rec("foo", 1, "bar", 2, "baz", 4), rec("foo", 1, "bar", 1, "baz", 1))
	eq(t, b, `select * from "foobar" where ("foo" > ? or ("foo" = ? and ("bar" < ? or ("bar" = ? and ("baz" > ?))))) order by "foo" asc, "bar" desc, "baz" asc limit 17`, 1, 1, 2, 2, 3)
	params(t, p, "foo", "bar", "baz")
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithDynamicColumnInSelectRaw,
// testCursorPaginateWithDynamicColumnWithCastInSelectRaw,
// testCursorPaginateWithDynamicColumnInSelectSub
func TestCursorPaginateWithDynamicColumns(t *testing.T) {
	c := cursorOf("test", "bar")
	b := base().From("foobar").Select("*").SelectRaw(`(CONCAT(firstname, ' ', lastname)) as test`).OrderBy("test")
	cursorPage(t, b, CursorOptions{Cursor: c}, twoRows()...)
	eq(t, b, `select *, (CONCAT(firstname, ' ', lastname)) as test from "foobar" where ((CONCAT(firstname, ' ', lastname)) > ?) order by "test" asc limit 16`, "bar")

	b = base().From("foobar").Select("*").SelectRaw(`(CAST(CONCAT(firstname, ' ', lastname) as VARCHAR)) as test`).OrderBy("test")
	cursorPage(t, b, CursorOptions{Cursor: c}, twoRows()...)
	eq(t, b, `select *, (CAST(CONCAT(firstname, ' ', lastname) as VARCHAR)) as test from "foobar" where ((CAST(CONCAT(firstname, ' ', lastname) as VARCHAR)) > ?) order by "test" asc limit 16`, "bar")

	b = base().From("foobar").Select("*").SelectSub(`CONCAT(firstname, ' ', lastname)`, "test").OrderBy("test")
	cursorPage(t, b, CursorOptions{Cursor: c}, twoRows()...)
	eq(t, b, `select *, (CONCAT(firstname, ' ', lastname)) as "test" from "foobar" where ((CONCAT(firstname, ' ', lastname)) > ?) order by "test" asc limit 16`, "bar")
}

const ts = "2024-01-02 03:04:05"

func videosAndNews() *Builder {
	b := base().Select("id", "start_time as created_at").SelectRaw("'video' as type").From("videos")
	return b.Union(base().Select("id", "created_at").SelectRaw("'news' as type").From("news"))
}

func unionRows() []database.Record {
	return []database.Record{rec("id", 1, "created_at", ts, "type", "video"), rec("id", 2, "created_at", ts, "type", "news")}
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithUnionWheres
func TestCursorPaginateWithUnionWheres(t *testing.T) {
	b := videosAndNews().OrderBy("created_at")
	p := cursorPage(t, b, CursorOptions{PerPage: 16, Cursor: cursorOf("created_at", ts)}, unionRows()...)
	eq(t, b, `(select "id", "start_time" as "created_at", 'video' as type from "videos" where ("start_time" > ?)) union (select "id", "created_at", 'news' as type from "news" where ("created_at" > ?)) order by "created_at" asc limit 17`)
	rawBinds(t, b, BindingWhere, ts)
	rawBinds(t, b, BindingUnion, ts)
	params(t, p, "created_at")
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithUnionSelectAndJoinBindings
func TestCursorPaginateWithUnionSelectAndJoinBindings(t *testing.T) {
	b := base().Select("id", "created_at").SelectRaw("? as type", "video").From("videos")
	b.Union(base().Select("id", "created_at").SelectRaw("? as type", "news").From("news").Join("authors", func(j *JoinClause) {
		j.On("authors.id", "=", "news.author_id").Where("authors.active", true)
	}))
	b.OrderBy("created_at")
	cursorPage(t, b, CursorOptions{PerPage: 16, Cursor: cursorOf("created_at", ts)}, unionRows()...)
	eq(t, b, `(select "id", "created_at", ? as type from "videos" where ("created_at" > ?)) union (select "id", "created_at", ? as type from "news" inner join "authors" on "authors"."id" = "news"."author_id" and "authors"."active" = ? where ("created_at" > ?)) order by "created_at" asc limit 17`,
		"video", ts, "news", true, ts)
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithMultipleUnionsAndMultipleWheres
func TestCursorPaginateWithMultipleUnionsAndMultipleWheres(t *testing.T) {
	b := base().Select("id", "start_time as created_at").SelectRaw("'video' as type").From("videos")
	b.Union(base().Select("id", "created_at").SelectRaw("'news' as type").From("news").Where("extra", "first"))
	b.Union(base().Select("id", "created_at").SelectRaw("'podcast' as type").From("podcasts").Where("extra", "second"))
	b.OrderBy("created_at")
	cursorPage(t, b, CursorOptions{PerPage: 16, Cursor: cursorOf("created_at", ts)}, unionRows()...)
	eq(t, b, `(select "id", "start_time" as "created_at", 'video' as type from "videos" where ("start_time" > ?)) union (select "id", "created_at", 'news' as type from "news" where "extra" = ? and ("created_at" > ?)) union (select "id", "created_at", 'podcast' as type from "podcasts" where "extra" = ? and ("created_at" > ?)) order by "created_at" asc limit 17`)
	rawBinds(t, b, BindingWhere, ts)
	rawBinds(t, b, BindingUnion, "first", ts, "second", ts)
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithUnionMultipleWheresMultipleOrders
func TestCursorPaginateWithUnionMultipleWheresMultipleOrders(t *testing.T) {
	b := base().Select("id", "start_time as created_at", "type").From("videos").Where("extra", "first")
	b.Union(base().Select("id", "created_at", "type").From("news").Where("extra", "second"))
	b.Union(base().Select("id", "created_at", "type").From("podcasts").Where("extra", "third"))
	b.OrderBy("id").OrderByDesc("created_at").OrderBy("type")
	p := cursorPage(t, b, CursorOptions{PerPage: 16, Cursor: cursorOf("id", 1, "created_at", ts, "type", "news")}, unionRows()...)
	eq(t, b, `(select "id", "start_time" as "created_at", "type" from "videos" where "extra" = ? and ("id" > ? or ("id" = ? and ("start_time" < ? or ("start_time" = ? and ("type" > ?)))))) union (select "id", "created_at", "type" from "news" where "extra" = ? and ("id" > ? or ("id" = ? and ("created_at" < ? or ("created_at" = ? and ("type" > ?)))))) union (select "id", "created_at", "type" from "podcasts" where "extra" = ? and ("id" > ? or ("id" = ? and ("created_at" < ? or ("created_at" = ? and ("type" > ?)))))) order by "id" asc, "created_at" desc, "type" asc limit 17`)
	rawBinds(t, b, BindingWhere, "first", 1, 1, ts, ts, "news")
	rawBinds(t, b, BindingUnion, "second", 1, 1, ts, ts, "news", "third", 1, 1, ts, ts, "news")
	params(t, p, "id", "created_at", "type")
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithUnionWheresWithRawOrderExpression
func TestCursorPaginateWithUnionWheresWithRawOrderExpression(t *testing.T) {
	b := base().Select("id", "is_published", "start_time as created_at").SelectRaw("'video' as type").Where("is_published", true).From("videos")
	b.Union(base().Select("id", "is_published", "created_at").SelectRaw("'news' as type").Where("is_published", true).From("news"))
	b.OrderByRaw(`case when (id = 3 and type="news" then 0 else 1 end)`).OrderBy("created_at")
	p := cursorPage(t, b, CursorOptions{PerPage: 16, Cursor: cursorOf("created_at", ts)}, unionRows()...)
	eq(t, b, `(select "id", "is_published", "start_time" as "created_at", 'video' as type from "videos" where "is_published" = ? and ("start_time" > ?)) union (select "id", "is_published", "created_at", 'news' as type from "news" where "is_published" = ? and ("created_at" > ?)) order by case when (id = 3 and type="news" then 0 else 1 end), "created_at" asc limit 17`)
	rawBinds(t, b, BindingWhere, true, ts)
	rawBinds(t, b, BindingUnion, true, ts)
	params(t, p, "created_at")
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithUnionWheresReverseOrder
func TestCursorPaginateWithUnionWheresReverseOrder(t *testing.T) {
	b := videosAndNews().OrderBy("created_at")
	c := pagination.NewCursor([]pagination.Param{{Key: "created_at", Value: ts}}, false)
	cursorPage(t, b, CursorOptions{PerPage: 16, Cursor: c}, unionRows()...)
	eq(t, b, `(select "id", "start_time" as "created_at", 'video' as type from "videos" where ("start_time" < ?)) union (select "id", "created_at", 'news' as type from "news" where ("created_at" < ?)) order by "created_at" desc limit 17`)
	rawBinds(t, b, BindingWhere, ts)
	rawBinds(t, b, BindingUnion, ts)
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithUnionWheresMultipleOrders
func TestCursorPaginateWithUnionWheresMultipleOrders(t *testing.T) {
	b := videosAndNews().OrderByDesc("created_at").OrderBy("id")
	p := cursorPage(t, b, CursorOptions{PerPage: 16, Cursor: cursorOf("created_at", ts, "id", 1)}, unionRows()...)
	eq(t, b, `(select "id", "start_time" as "created_at", 'video' as type from "videos" where ("start_time" < ? or ("start_time" = ? and ("id" > ?)))) union (select "id", "created_at", 'news' as type from "news" where ("created_at" < ? or ("created_at" = ? and ("id" > ?)))) order by "created_at" desc, "id" asc limit 17`)
	rawBinds(t, b, BindingWhere, ts, ts, 1)
	rawBinds(t, b, BindingUnion, ts, ts, 1)
	params(t, p, "created_at", "id")
}

// Source: DatabaseQueryBuilderTest::testCursorPaginateWithUnionWheresAndAliassedOrderColumns
func TestCursorPaginateWithUnionWheresAndAliasedOrderColumns(t *testing.T) {
	b := videosAndNews()
	b.Union(base().Select("id", "init_at as created_at").SelectRaw("'podcast' as type").From("podcasts"))
	b.OrderBy("created_at")
	cursorPage(t, b, CursorOptions{PerPage: 16, Cursor: cursorOf("created_at", ts)}, unionRows()...)
	eq(t, b, `(select "id", "start_time" as "created_at", 'video' as type from "videos" where ("start_time" > ?)) union (select "id", "created_at", 'news' as type from "news" where ("created_at" > ?)) union (select "id", "init_at" as "created_at", 'podcast' as type from "podcasts" where ("init_at" > ?)) order by "created_at" asc limit 17`)
	rawBinds(t, b, BindingWhere, ts)
	rawBinds(t, b, BindingUnion, ts, ts)
}

func TestCursorPaginateMySQLAndPostgres(t *testing.T) {
	b := my().From("posts").OrderByDesc("created_at").OrderBy("id")
	cursorPage(t, b, CursorOptions{Cursor: cursorOf("created_at", ts, "id", 9)})
	eq(t, b, "select * from `posts` where (`created_at` < ? or (`created_at` = ? and (`id` > ?))) order by `created_at` desc, `id` asc limit 16", ts, ts, 9)

	b = pg().From("posts").OrderBy("posts.id")
	cursorPage(t, b, CursorOptions{Cursor: cursorOf("posts.id", 9)})
	eq(t, b, `select * from "posts" where ("posts"."id" > ?) order by "posts"."id" asc limit 16`, 9)
}

func TestCursorPaginateErrors(t *testing.T) {
	if _, err := base().From("users").CursorPaginate(bg, 5, nil); !errors.Is(err, ErrOrderRequired) {
		t.Fatalf("err = %v", err)
	}
	b := base().From("users").OrderBy("id")
	if _, err := b.CursorPaginate(bg, 5, cursorOf("other", 1)); err == nil || !strings.Contains(err.Error(), "[id]") {
		t.Fatalf("missing parameter err = %v", err)
	}
	b = base().From("users").OrderBy("id")
	fake(b).err = errors.New("db down")
	if _, err := b.CursorPaginate(bg, 5, nil); err == nil {
		t.Fatal("get error not returned")
	}
	b = base().From("users").OrderBy("id")
	fake(b).selectFn = func(string, []any) []database.Record { return twoRows() }
	if _, err := CursorPaginateScan(bg, b, CursorOptions{}, func(database.Record) (int, error) { return 0, errors.New("scan") }, nil); err == nil {
		t.Fatal("scan error not returned")
	}
	// An encoded cursor is decoded.
	b = base().From("users").OrderBy("id")
	p := cursorPage(t, b, CursorOptions{Encoded: cursorOf("id", 4).Encode()})
	eq(t, b, `select * from "users" where ("id" > ?) order by "id" asc limit 16`, int64(4))
	if p.Cursor() == nil {
		t.Fatal("cursor not decoded")
	}
	// Orders by an expression are cursor parameters by their SQL.
	b = base().From("users").OrderBy(Raw("lower(name)"))
	params(t, cursorPage(t, b, CursorOptions{}), "lower(name)")
}

// --- typed results and JSON ----------------------------------------------------

type pageUser struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func scanUser(r database.Record) (pageUser, error) {
	id, _ := r.Get("id")
	name, _ := r.Get("name")
	return pageUser{ID: toInt64(id), Name: anyString(name)}, nil
}

func TestPaginateOnSQLite(t *testing.T) {
	c := liteConn(t)
	ctx := context.Background()
	for i, name := range []string{"Ann", "Bob", "Cy", "Di", "Ed"} {
		if err := Table(c, "users").Insert(ctx, map[string]any{"email": name + "@x", "name": name, "votes": i}); err != nil {
			t.Fatal(err)
		}
	}
	users := func() *Builder { return Table(c, "users").Select("id", "name") }

	p, err := PaginateScan(ctx, users().OrderBy("id"), PageOptions{PerPage: 2, Page: 2}, scanUser)
	if err != nil {
		t.Fatal(err)
	}
	if p.Total() != 5 || p.LastPage() != 3 || len(p.Items()) != 2 || p.Items()[0].Name != "Cy" {
		t.Fatalf("paginate = %+v", p.Items())
	}
	data, err := json.Marshal(p)
	if err != nil || !strings.Contains(string(data), `"data":[{"id":3,"name":"Cy"},{"id":4,"name":"Di"}]`) {
		t.Fatalf("json = %s %v", data, err)
	}

	grouped, err := Table(c, "users").Select("votes").Where("votes", "<", 4).GroupBy("votes").GetCountForPagination(ctx)
	if err != nil || grouped != 4 {
		t.Fatalf("grouped count = %d %v", grouped, err)
	}

	rp, err := users().OrderBy("id").Paginate(ctx, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	data, _ = json.Marshal(rp.Items())
	if string(data) != `[{"id":5,"name":"Ed"}]` {
		t.Fatalf("record json = %s", data)
	}

	sp, err := SimplePaginateScan(ctx, users().OrderBy("id"), PageOptions{PerPage: 4, Page: 1}, scanUser)
	if err != nil || !sp.HasMorePages() || len(sp.Items()) != 4 {
		t.Fatalf("simple = %+v %v", sp, err)
	}

	// Walk forwards then backwards with cursors.
	first, err := users().AddSelect("votes").OrderByDesc("votes").OrderBy("id").CursorPaginate(ctx, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := first.Items()[0].Get("name"); v != "Ed" {
		t.Fatalf("first page starts with %v", v)
	}
	next := first.NextCursor()
	second, err := CursorPaginateScan(ctx, users().AddSelect("votes").OrderByDesc("votes").OrderBy("id"), CursorOptions{PerPage: 2, Cursor: next}, scanUser,
		func(item any, name string) (any, bool) {
			u := item.(pageUser)
			if name == "id" {
				return u.ID, true
			}
			return map[string]int64{"Cy": 2, "Bob": 1}[u.Name], true
		})
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{second.Items()[0].Name, second.Items()[1].Name}; got[0] != "Cy" || got[1] != "Bob" {
		t.Fatalf("second page = %v", got)
	}
	back, err := users().AddSelect("votes").OrderByDesc("votes").OrderBy("id").CursorPaginate(ctx, 2, second.PreviousCursor())
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := back.Items()[0].Get("name"); v != "Ed" || back.Count() != 2 || !back.OnFirstPage() {
		t.Fatalf("back = %v", back.Items())
	}
}

func TestRecordMarshalJSON(t *testing.T) {
	data, err := json.Marshal(rec("b", 1, "a", "x<&>", "n", nil))
	if err != nil || string(data) != `{"b":1,"a":"x\u003c\u0026\u003e","n":null}` {
		t.Fatalf("json = %s %v", data, err)
	}
	if _, err := json.Marshal(rec("bad", func() {})); err == nil {
		t.Fatal("expected an error")
	}
	if data, _ := json.Marshal(database.Record{}); string(data) != "{}" {
		t.Fatalf("empty = %s", data)
	}
}

func BenchmarkPaginateCompile(b *testing.B) {
	for b.Loop() {
		q := base().From("posts").OrderByDesc("created_at").OrderBy("id")
		fake(q).selectFn = func(string, []any) []database.Record { return nil }
		if _, err := q.CursorPaginate(bg, 15, cursorOf("created_at", ts, "id", 9)); err != nil {
			b.Fatal(err)
		}
	}
}
