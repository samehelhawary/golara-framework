package strata

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/database/query"
)

// Source: DatabaseEloquentBuilderTest::testFindMethod, testFindManyMethod,
// testFirstMethod, testGetMethodLoadsModelsAndHydratesEagerRelations (SQL)
func TestQuerySQL(t *testing.T) {
	setup(t)
	ctx := context.Background()
	cases := []struct {
		q    *Q[*testUser]
		want string
	}{
		{Query[*testUser](ctx).WhereKey(1), `select * from "users" where "users"."id" = ?`},
		{Query[*testUser](ctx).WhereKey([]int64{1, 2}), `select * from "users" where "users"."id" in (?, ?)`},
		{Query[*testUser](ctx).WhereKeyNot([]any{1}), `select * from "users" where "users"."id" not in (?)`},
		{Query[*testUser](ctx).WhereKeyNot(3), `select * from "users" where "users"."id" != ?`},
		{Query[*testUser](ctx).Where(func(q *Q[*testUser]) { q.Where("a", 1).OrWhere("b", 2) }).Where("c", ">", 3),
			`select * from "users" where ("a" = ? or "b" = ?) and "c" > ?`},
		{Query[*testUser](ctx).Latest(), `select * from "users" order by "created_at" desc`},
		{Query[*testUser](ctx).Oldest("id"), `select * from "users" order by "id" asc`},
		{Query[*testUser](ctx).Select("id").AddSelect("name").Distinct(), `select distinct "id", "name" from "users"`},
		{Query[*testUser](ctx).WhereIn("id", []any{1}).OrWhereIn("id", []any{2}).WhereNotIn("id", []any{3}).Apply(OrWhereNotIn("id", []any{4})),
			`select * from "users" where "id" in (?) or "id" in (?) and "id" not in (?) or "id" not in (?)`},
		{Query[*testUser](ctx).WhereNull("bio").OrWhereNull("born").WhereNotNull("name").Apply(OrWhereNotNull("email")),
			`select * from "users" where "bio" is null or "born" is null and "name" is not null or "email" is not null`},
		{Query[*testUser](ctx).WhereNot("a", 1).Apply(OrWhereNot("b", 2)), `select * from "users" where not "a" = ? or not "b" = ?`},
		{Query[*testUser](ctx).WhereColumn("a", "b").Apply(OrWhereColumn("c", "d")), `select * from "users" where "a" = "b" or "c" = "d"`},
		{Query[*testUser](ctx).WhereRaw("x = ?", 1).Apply(OrWhereRaw("y = ?", 2)), `select * from "users" where x = ? or y = ?`},
		{Query[*testUser](ctx).WhereBetween("votes", []any{1, 2}).Apply(WhereNotBetween("votes", []any{3, 4})),
			`select * from "users" where "votes" between ? and ? and "votes" not between ? and ?`},
		{Query[*testUser](ctx).Join("posts", "users.id", "=", "posts.user_id").LeftJoin("teams", "users.id", "=", "teams.user_id").GroupBy("users.id").Having("votes", ">", 1),
			`select * from "users" inner join "posts" on "users"."id" = "posts"."user_id" left join "teams" on "users"."id" = "teams"."user_id" group by "users"."id" having "votes" > ?`},
		{Query[*testUser](ctx).OrderBy("name").OrderByDesc("id").Apply(Reorder("email")).Limit(5).Offset(10),
			`select * from "users" order by "email" asc limit 5 offset 10`},
		{Query[*testUser](ctx).Limit(2).Offset(4), `select * from "users" limit 2 offset 4`},
		{Query[*testUser](ctx).ForPage(3, 10), `select * from "users" limit 10 offset 20`},
		{Query[*testUser](ctx).When(true, func(q *Q[*testUser]) { q.Where("a", 1) }).When(false, func(q *Q[*testUser]) { q.Where("b", 1) }, func(q *Q[*testUser]) { q.Where("c", 1) }).Unless(true, func(q *Q[*testUser]) { q.Where("d", 1) }).Tap(func(q *Q[*testUser]) { q.Where("e", 1) }),
			`select * from "users" where "a" = ? and "c" = ? and "e" = ?`},
		{Query[*testUser](ctx).WhereExists(func(q *Q[*testUser]) { q.Builder().From("posts").WhereColumn("posts.user_id", "users.id") }).Apply(WhereNotExists(func(q *Q[*testUser]) { q.Builder().From("bans") })),
			`select * from "users" where exists (select * from "posts" where "posts"."user_id" = "users"."id") and not exists (select * from "bans")`},
		{Query[*testUser](ctx).Apply(WhereAny([]any{"name", "email"}, "like", "a%")).Apply(WhereAll([]any{"a", "b"}, 1)).Apply(WhereNone([]any{"c"}, 2)),
			`select * from "users" where ("name" like ? or "email" like ?) and ("a" = ? and "b" = ?) and not ("c" = ?)`},
		{Query[*testUser](ctx).SelectRaw("count(*) as c").InRandomOrder(), `select count(*) as c from "users" order by RANDOM()`},
	}
	for i, c := range cases {
		got, err := c.q.ToSQL()
		if err != nil || got != c.want {
			t.Errorf("case %d:\n got %s (%v)\nwant %s", i, got, err, c.want)
		}
	}
	q := Query[*testUser](ctx).Where("name", "a")
	if b := q.Bindings(); len(b) != 1 || b[0] != "a" {
		t.Errorf("Bindings = %v", b)
	}
	if q.QualifyColumn("x") != "users.x" || q.QualifyColumn("t.x") != "t.x" || q.Connection() == nil || q.Builder() == nil {
		t.Error("accessors")
	}
	for _, q := range []*Q[*testUser]{
		Query[*testUser](ctx).WhereLike("name", "a%"),
		Query[*testUser](ctx).WhereDate("born", "2020-01-01").Apply(WhereTime("born", "10:00")).Apply(WhereDay("born", 1)).Apply(WhereMonth("born", 2)).Apply(WhereYear("born", 2020)),
		Query[*testUser](ctx).Apply(WhereJSONContains("bio", "x")),
		Query[*testUser](ctx).LockForUpdate().Apply(SharedLock()),
	} {
		if _, err := q.ToSQL(); err != nil {
			t.Errorf("ToSQL: %v", err)
		}
	}
	var unreg Q[*unregistered]
	if unreg.QualifyColumn("x") != "x" || unreg.WhereKey(1) != &unreg || unreg.WhereKeyNot(1) != &unreg {
		t.Error("nil-meta helpers")
	}
	if _, err := Query[*unregistered](ctx).ToSQL(); err == nil {
		t.Error("ToSQL on an unregistered model")
	}
}

// Source: DatabaseEloquentIntegrationTest::testBasicModelCollectionRetrieval, testPluck,
// testAggregatedValuesOfDatetimeField
func TestReadsAndAggregates(t *testing.T) {
	setup(t)
	ctx := context.Background()
	seedUsers(t, "a", "b", "c")
	all, err := All[*testUser](ctx)
	must(t, err)
	if !slices.Equal(names(all), []string{"a", "b", "c"}) {
		t.Errorf("All = %v", names(all))
	}
	// Joined and extra columns are discarded.
	got, err := Query[*testUser](ctx).Select("users.*").SelectRaw("1 as extra").OrderBy("id").Get(ctx)
	must(t, err)
	if len(got) != 3 || got[0].Name != "a" {
		t.Errorf("extra column = %+v", got)
	}
	none, err := Query[*testUser](ctx).Where("id", 0).Get(ctx)
	if err != nil || none != nil {
		t.Errorf("empty Get = %v %v", none, err)
	}
	v, err := Query[*testUser](ctx).Where("name", "b").Value(ctx, "email")
	if err != nil || v != "b@example.com" {
		t.Errorf("Value = %v %v", v, err)
	}
	p, err := Query[*testUser](ctx).OrderBy("id").Pluck(ctx, "name")
	if err != nil || fmt.Sprint(p) != "[a b c]" {
		t.Errorf("Pluck = %v %v", p, err)
	}
	if n, _ := Query[*testUser](ctx).Count(ctx); n != 3 {
		t.Errorf("Count = %d", n)
	}
	if ok, _ := Query[*testUser](ctx).Where("name", "c").Exists(ctx); !ok {
		t.Error("Exists")
	}
	if ok, _ := Query[*testUser](ctx).Where("name", "z").DoesntExist(ctx); !ok {
		t.Error("DoesntExist")
	}
	check := func(name string, v any, err error, want string) {
		t.Helper()
		if err != nil || fmt.Sprint(v) != want {
			t.Errorf("%s = %v %v, want %s", name, v, err, want)
		}
	}
	mn, err := Query[*testUser](ctx).Min(ctx, "votes")
	check("Min", mn, err, "1")
	mx, err := Query[*testUser](ctx).Max(ctx, "votes")
	check("Max", mx, err, "3")
	sm, err := Query[*testUser](ctx).Sum(ctx, "votes")
	check("Sum", sm, err, "6")
	av, err := Query[*testUser](ctx).Avg(ctx, "votes")
	check("Avg", av, err, "2")

	// Reads from the write connection.
	w, ok, err := Query[*testUser](ctx).UseWriteConnection().Where("name", "a").First(ctx)
	if err != nil || !ok || w.Name != "a" {
		t.Errorf("UseWritePDO = %v %v %v", w, ok, err)
	}
	c := Query[*testUser](ctx).Where("name", "a")
	cl := c.Clone().Where("votes", 9)
	if s1, _ := c.ToSQL(); s1 != `select * from "users" where "name" = ?` {
		t.Errorf("Clone shared state: %s", s1)
	}
	if _, ok, _ := cl.First(ctx); ok {
		t.Error("clone where ignored")
	}

	// Errors propagate from every terminal method.
	bad := func() *Q[*unregistered] { return Query[*unregistered](ctx) }
	errs := []error{}
	_, e := bad().Value(ctx, "x")
	errs = append(errs, e)
	_, e = bad().Pluck(ctx, "x")
	errs = append(errs, e)
	_, e = bad().Count(ctx)
	errs = append(errs, e)
	_, e = bad().Exists(ctx)
	errs = append(errs, e)
	_, e = bad().Min(ctx, "x")
	errs = append(errs, e)
	_, e = bad().Create(ctx, nil)
	errs = append(errs, e)
	_, e = bad().FirstOrNew(ctx, nil, nil)
	errs = append(errs, e)
	_, e = bad().FirstOrCreate(ctx, nil, nil)
	errs = append(errs, e)
	_, e = bad().CreateOrFirst(ctx, nil, nil)
	errs = append(errs, e)
	e = bad().Insert(ctx, nil)
	errs = append(errs, e)
	_, e = bad().Upsert(ctx, nil, nil, nil)
	errs = append(errs, e)
	_, e = bad().Update(ctx, nil)
	errs = append(errs, e)
	_, e = bad().Increment(ctx, "x", 1)
	errs = append(errs, e)
	_, e = bad().Delete(ctx)
	errs = append(errs, e)
	_, e = bad().Paginate(ctx, 1, 1)
	errs = append(errs, e)
	_, e = bad().SimplePaginate(ctx, 1, 1)
	errs = append(errs, e)
	_, e = bad().CursorPaginate(ctx, 1, nil)
	errs = append(errs, e)
	_, e = bad().ChunkByID(ctx, 1, nil)
	errs = append(errs, e)
	_, e = bad().FindMany(ctx, []any{1})
	errs = append(errs, e)
	for _, x := range bad().Cursor(ctx) {
		_ = x
	}
	for i, e := range errs {
		if e == nil {
			t.Errorf("error %d is nil", i)
		}
	}
}

// Source: DatabaseEloquentIntegrationTest::testChunk, testChunksWithLimitsWhereLimitIsLessThanTotal,
// testChunkByIdWithNonIncrementingKey, testLazyByIdWithLimits, testCursorDoesNotCreateExtraModelInstancesForEachRecord
func TestChunkingAndCursors(t *testing.T) {
	setup(t)
	ctx := context.Background()
	seedUsers(t, "a", "b", "c", "d", "e")

	var pages [][]string
	ok, err := Query[*testUser](ctx).Chunk(ctx, 2, func(us []*testUser, page int) error {
		pages = append(pages, names(us))
		return nil
	})
	if err != nil || !ok || fmt.Sprint(pages) != "[[a b] [c d] [e]]" {
		t.Errorf("Chunk = %v %v %v", pages, ok, err)
	}
	pages = nil
	ok, err = Query[*testUser](ctx).ChunkByID(ctx, 2, func(us []*testUser, page int) error {
		pages = append(pages, names(us))
		if page == 2 {
			return ErrStop
		}
		return nil
	})
	if err != nil || ok || fmt.Sprint(pages) != "[[a b] [c d]]" {
		t.Errorf("ChunkByID stop = %v %v %v", pages, ok, err)
	}
	pages = nil
	_, err = Query[*testUser](ctx).ChunkByIDDesc(ctx, 3, func(us []*testUser, _ int) error {
		pages = append(pages, names(us))
		return nil
	})
	if err != nil || fmt.Sprint(pages) != "[[e d c] [b a]]" {
		t.Errorf("ChunkByIDDesc = %v %v", pages, err)
	}
	boom := errors.New("boom")
	if _, err := Query[*testUser](ctx).Chunk(ctx, 2, func([]*testUser, int) error { return boom }); !errors.Is(err, boom) {
		t.Errorf("Chunk error = %v", err)
	}
	if _, err := Query[*testUser](ctx).ChunkByID(ctx, 2, func([]*testUser, int) error { return boom }); !errors.Is(err, boom) {
		t.Errorf("ChunkByID error = %v", err)
	}
	if ok, _ := Query[*testUser](ctx).Chunk(ctx, 2, func([]*testUser, int) error { return ErrStop }); ok {
		t.Error("Chunk stop returned true")
	}
	if _, err := Query[*testUser](ctx).Chunk(ctx, 0, nil); err == nil {
		t.Error("Chunk(0)")
	}
	if _, err := Query[*testUser](ctx).ChunkByID(ctx, 0, nil); err == nil {
		t.Error("ChunkByID(0)")
	}
	if _, err := Query[*testUser](ctx).ChunkByID(ctx, 1, nil, "nope"); err == nil {
		t.Error("ChunkByID unknown column")
	}
	if _, err := Query[*testUser](ctx).Chunk(ctx, 10, func([]*testUser, int) error { return nil }); err != nil {
		t.Error(err)
	}

	// String keys page by their own column.
	for _, s := range []string{"c", "a", "b"} {
		tag := testTag{Slug: s, Label: s}
		must(t, Create(ctx, &tag))
	}
	pages = nil
	_, err = Query[*testTag](ctx).ChunkByID(ctx, 2, func(tags []*testTag, _ int) error {
		var s []string
		for _, tg := range tags {
			s = append(s, tg.Slug)
		}
		pages = append(pages, s)
		return nil
	})
	if err != nil || fmt.Sprint(pages) != "[[a b] [c]]" {
		t.Errorf("string-key ChunkByID = %v %v", pages, err)
	}

	collect := func(seq func(func(*testUser, error) bool)) []string {
		var out []string
		for u, err := range seq {
			must(t, err)
			out = append(out, u.Name)
		}
		return out
	}
	if got := collect(Query[*testUser](ctx).Lazy(ctx, 2)); !slices.Equal(got, []string{"a", "b", "c", "d", "e"}) {
		t.Errorf("Lazy = %v", got)
	}
	if got := collect(Query[*testUser](ctx).Where("votes", ">", 1).LazyByID(ctx, 2)); !slices.Equal(got, []string{"b", "c", "d", "e"}) {
		t.Errorf("LazyByID = %v", got)
	}
	if got := collect(Query[*testUser](ctx).LazyByIDDesc(ctx, 2)); !slices.Equal(got, []string{"e", "d", "c", "b", "a"}) {
		t.Errorf("LazyByIDDesc = %v", got)
	}
	if got := collect(Query[*testUser](ctx).OrderBy("id").Cursor(ctx)); !slices.Equal(got, []string{"a", "b", "c", "d", "e"}) {
		t.Errorf("Cursor = %v", got)
	}
	// Breaking out of the iterators stops them.
	n := 0
	for _, err := range Query[*testUser](ctx).Lazy(ctx, 2) {
		must(t, err)
		n++
		break
	}
	for u, err := range Query[*testUser](ctx).Cursor(ctx) {
		must(t, err)
		n++
		if !Exists(u) || IsDirty(u) {
			t.Error("cursor model state")
		}
		break
	}
	if n != 2 {
		t.Errorf("breaks = %d", n)
	}
	for _, err := range Query[*testUser](ctx).Lazy(ctx, 0) {
		if err == nil {
			t.Error("Lazy(0) without error")
		}
	}
	for _, err := range Query[*testUser](ctx).WhereRaw("nope(").Cursor(ctx) {
		if err == nil {
			t.Error("Cursor with bad SQL")
		}
	}
}

// Source: DatabaseEloquentIntegrationTest::testPaginatedModelCollectionRetrieval,
// testPaginatedModelCollectionRetrievalUsingCallablePerPage, testPaginatedModelCollectionRetrievalWhenNoElements,
// testCursorPaginatedModelCollectionRetrieval, testPreviousCursorPaginatedModelCollectionRetrieval
func TestPagination(t *testing.T) {
	setup(t)
	ctx := context.Background()
	seedUsers(t, "a", "b", "c", "d", "e")

	p, err := Query[*testUser](ctx).OrderBy("id").Paginate(ctx, 2, 2)
	must(t, err)
	if p.Total() != 5 || p.CurrentPage() != 2 || p.LastPage() != 3 || !slices.Equal(names(p.Items()), []string{"c", "d"}) {
		t.Errorf("Paginate = total %d page %d last %d items %v", p.Total(), p.CurrentPage(), p.LastPage(), names(p.Items()))
	}
	p, err = Query[*testUser](ctx).PaginateWith(ctx, query.PageOptions{Page: 1, PerPageFunc: func(total int) int { return total }})
	must(t, err)
	if p.PerPage() != 5 || len(p.Items()) != 5 {
		t.Errorf("PerPageFunc = %d %d", p.PerPage(), len(p.Items()))
	}
	total := 1
	p, err = Query[*testUser](ctx).PaginateWith(ctx, query.PageOptions{Page: 1, Total: &total, PageName: "p", Columns: []any{"id", "name"}})
	must(t, err)
	if p.Total() != 1 || len(p.Items()) != 15 && len(p.Items()) != 5 {
		t.Errorf("Total option = %d %d", p.Total(), len(p.Items()))
	}
	empty, err := Query[*testUser](ctx).Where("id", 0).Paginate(ctx, 0, 1)
	must(t, err)
	if empty.Total() != 0 || len(empty.Items()) != 0 || empty.PerPage() != 15 {
		t.Errorf("empty page = %d %d %d", empty.Total(), len(empty.Items()), empty.PerPage())
	}

	s, err := Query[*testUser](ctx).OrderBy("id").SimplePaginate(ctx, 2, 3)
	must(t, err)
	if s.HasMorePages() || !slices.Equal(names(s.Items()), []string{"e"}) {
		t.Errorf("SimplePaginate = %v %v", names(s.Items()), s.HasMorePages())
	}
	s, err = Query[*testUser](ctx).SimplePaginateWith(ctx, query.PageOptions{PageName: "p", Page: 1, Columns: []any{"*"}})
	must(t, err)
	if len(s.Items()) != 5 || s.PerPage() != 15 {
		t.Errorf("SimplePaginateWith = %d", len(s.Items()))
	}

	c, err := Query[*testUser](ctx).CursorPaginate(ctx, 2, nil)
	must(t, err)
	if !slices.Equal(names(c.Items()), []string{"a", "b"}) || c.NextCursor() == nil {
		t.Fatalf("CursorPaginate = %v", names(c.Items()))
	}
	next, err := Query[*testUser](ctx).CursorPaginate(ctx, 2, c.NextCursor())
	must(t, err)
	if !slices.Equal(names(next.Items()), []string{"c", "d"}) {
		t.Errorf("next page = %v", names(next.Items()))
	}
	if !Exists(next.Items()[0]) {
		t.Error("cursor-paginated models exist")
	}
	prev, err := Query[*testUser](ctx).CursorPaginate(ctx, 2, next.PreviousCursor())
	must(t, err)
	if !slices.Equal(names(prev.Items()), []string{"a", "b"}) {
		t.Errorf("previous page = %v", names(prev.Items()))
	}
}
