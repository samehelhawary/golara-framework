package query

import (
	"testing"
)

// Source: DatabaseQueryBuilderTest::testOrWhereBetweenColumns, testOrWhereNotBetweenColumns
func TestOrWhereBetweenColumns(t *testing.T) {
	for _, not := range []bool{false, true} {
		fn, word := (*Builder).OrWhereBetweenColumns, "between"
		if not {
			fn, word = (*Builder).OrWhereNotBetweenColumns, "not between"
		}
		eq(t, fn(base().Select("*").From("users").Where("id", 2), "id", []any{"users.created_at", "users.updated_at"}),
			`select * from "users" where "id" = ? or "id" `+word+` "users"."created_at" and "users"."updated_at"`, 2)
		eq(t, fn(base().Select("*").From("users").Where("id", 2), "id", []any{"created_at", "updated_at"}),
			`select * from "users" where "id" = ? or "id" `+word+` "created_at" and "updated_at"`, 2)
		eq(t, fn(base().Select("*").From("users").Where("id", 2), "id", []any{Raw("1"), Raw("2")}),
			`select * from "users" where "id" = ? or "id" `+word+` 1 and 2`, 2)
	}
}

// Source: DatabaseQueryBuilderTest::testWhereValueBetween, testOrWhereValueBetween,
// testWhereValueNotBetween, testOrWhereValueNotBetween
func TestWhereValueBetween(t *testing.T) {
	const v = "2020-01-01 19:30:00"
	for _, not := range []bool{false, true} {
		and, or, word := (*Builder).WhereValueBetween, (*Builder).OrWhereValueBetween, "between"
		if not {
			and, or, word = (*Builder).WhereValueNotBetween, (*Builder).OrWhereValueNotBetween, "not between"
		}
		eq(t, and(base().Select("*").From("users"), v, []any{"created_at", "updated_at"}),
			`select * from "users" where ? `+word+` "created_at" and "updated_at"`, v)
		eq(t, and(base().Select("*").From("users"), v, []any{Raw("1"), Raw("2")}),
			`select * from "users" where ? `+word+` 1 and 2`, v)
		eqNoBind(t, and(base().Select("*").From("users"), Raw("1"), []any{"created_at", "updated_at"}),
			`select * from "users" where 1 `+word+` "created_at" and "updated_at"`)
		eq(t, or(base().Select("*").From("users").Where("id", 2), v, []any{"created_at", "updated_at"}),
			`select * from "users" where "id" = ? or ? `+word+` "created_at" and "updated_at"`, 2, v)
		eq(t, or(base().Select("*").From("users").Where("id", 2), v, []any{Raw("1"), Raw("2")}),
			`select * from "users" where "id" = ? or ? `+word+` 1 and 2`, 2, v)
		eq(t, or(base().Select("*").From("users").Where("id", 2), Raw("1"), []any{"created_at", "updated_at"}),
			`select * from "users" where "id" = ? or 1 `+word+` "created_at" and "updated_at"`, 2)
	}
}

// Source: DatabaseQueryBuilderTest::testBasicOrWheres
func TestBasicOrWheres(t *testing.T) {
	eq(t, base().Select("*").From("users").Where("id", "=", 1).OrWhere("email", "=", "foo"), `select * from "users" where "id" = ? or "email" = ?`, 1, "foo")
}

// Source: DatabaseQueryBuilderTest::testBasicOrWhereNot
func TestBasicOrWhereNot(t *testing.T) {
	eq(t, base().Select("*").From("users").OrWhereNot("name", "foo").OrWhereNot("name", "<>", "bar"),
		`select * from "users" where not "name" = ? or not "name" <> ?`, "foo", "bar")
}

// Source: DatabaseQueryBuilderTest::testRawWheres, testRawOrWheres
func TestRawWheres(t *testing.T) {
	eq(t, base().Select("*").From("users").WhereRaw("id = ? or email = ?", 1, "foo"), `select * from "users" where id = ? or email = ?`, 1, "foo")
	eq(t, base().Select("*").From("users").Where("id", "=", 1).OrWhereRaw("email = ?", "foo"), `select * from "users" where "id" = ? or email = ?`, 1, "foo")
}

// Source: DatabaseQueryBuilderTest::testBasicWhereIns
func TestBasicWhereIns(t *testing.T) {
	eq(t, base().Select("*").From("users").WhereIn("id", []int{1, 2, 3}), `select * from "users" where "id" in (?, ?, ?)`, 1, 2, 3)
	eq(t, base().Select("*").From("users").WhereIn("id", []any{[]int{45582}, []int{2}, []any{3}}), `select * from "users" where "id" in (?, ?, ?)`, 45582, 2, 3)
	eq(t, base().Select("*").From("users").Where("id", "=", 1).OrWhereIn("id", []int{1, 2, 3}), `select * from "users" where "id" = ? or "id" in (?, ?, ?)`, 1, 1, 2, 3)
}

// Source: DatabaseQueryBuilderTest::testBasicWhereInsException
func TestBasicWhereInsException(t *testing.T) {
	b := base().Select("*").From("users").WhereIn("id", []any{[]int{1, 1}, []int{2}, []int{3}})
	if b.Err() == nil {
		t.Fatal("nested arrays were accepted")
	}
}

// Source: DatabaseQueryBuilderTest::testBasicWhereNotIns
func TestBasicWhereNotIns(t *testing.T) {
	eq(t, base().Select("*").From("users").WhereNotIn("id", []int{1, 2, 3}), `select * from "users" where "id" not in (?, ?, ?)`, 1, 2, 3)
	eq(t, base().Select("*").From("users").Where("id", "=", 1).OrWhereNotIn("id", []int{1, 2, 3}), `select * from "users" where "id" = ? or "id" not in (?, ?, ?)`, 1, 1, 2, 3)
}

// Source: DatabaseQueryBuilderTest::testRawWhereIns
func TestRawWhereIns(t *testing.T) {
	eq(t, base().Select("*").From("users").WhereIn("id", []any{Raw("1")}), `select * from "users" where "id" in (1)`)
	eq(t, base().Select("*").From("users").Where("id", "=", 1).OrWhereIn("id", []any{Raw("1")}), `select * from "users" where "id" = ? or "id" in (1)`, 1)
}

// Source: DatabaseQueryBuilderTest::testEmptyWhereIns, testEmptyWhereNotIns
func TestEmptyWhereIns(t *testing.T) {
	eqNoBind(t, base().Select("*").From("users").WhereIn("id", []int{}), `select * from "users" where 0 = 1`)
	eq(t, base().Select("*").From("users").Where("id", "=", 1).OrWhereIn("id", []int{}), `select * from "users" where "id" = ? or 0 = 1`, 1)
	eqNoBind(t, base().Select("*").From("users").WhereNotIn("id", []int{}), `select * from "users" where 1 = 1`)
	eq(t, base().Select("*").From("users").Where("id", "=", 1).OrWhereNotIn("id", []int{}), `select * from "users" where "id" = ? or 1 = 1`, 1)
}

// Source: DatabaseQueryBuilderTest::testWhereIntegerInRaw, testOrWhereIntegerInRaw,
// testWhereIntegerNotInRaw, testOrWhereIntegerNotInRaw, testEmptyWhereIntegerInRaw,
// testEmptyWhereIntegerNotInRaw
func TestWhereIntegerInRaw(t *testing.T) {
	eqNoBind(t, base().Select("*").From("users").WhereIntegerInRaw("id", []any{"1a", 2, int64(5)}), `select * from "users" where "id" in (1, 2, 5)`)
	eqNoBind(t, base().Select("*").From("users").WhereIntegerInRaw("id", []any{[]any{"1a"}, []any{2}, []any{"3"}, []any{5}}), `select * from "users" where "id" in (1, 2, 3, 5)`)
	eq(t, base().Select("*").From("users").Where("id", "=", 1).OrWhereIntegerInRaw("id", []any{"1a", 2}), `select * from "users" where "id" = ? or "id" in (1, 2)`, 1)
	eqNoBind(t, base().Select("*").From("users").WhereIntegerNotInRaw("id", []any{"1a", 2}), `select * from "users" where "id" not in (1, 2)`)
	eq(t, base().Select("*").From("users").Where("id", "=", 1).OrWhereIntegerNotInRaw("id", []any{"1a", 2}), `select * from "users" where "id" = ? or "id" not in (1, 2)`, 1)
	eqNoBind(t, base().Select("*").From("users").WhereIntegerInRaw("id", []int{}), `select * from "users" where 0 = 1`)
	eqNoBind(t, base().Select("*").From("users").WhereIntegerNotInRaw("id", []int{}), `select * from "users" where 1 = 1`)
}

// Source: DatabaseQueryBuilderTest::testBasicWhereColumn, testArrayWhereColumn
func TestWhereColumn(t *testing.T) {
	eqNoBind(t, base().Select("*").From("users").WhereColumn("first_name", "last_name").OrWhereColumn("first_name", "middle_name"),
		`select * from "users" where "first_name" = "last_name" or "first_name" = "middle_name"`)
	eqNoBind(t, base().Select("*").From("users").WhereColumn("updated_at", ">", "created_at"), `select * from "users" where "updated_at" > "created_at"`)
	conds := [][]any{{"first_name", "last_name"}, {"updated_at", ">", "created_at"}}
	eqNoBind(t, base().Select("*").From("users").WhereColumn(conds), `select * from "users" where ("first_name" = "last_name" and "updated_at" > "created_at")`)
}

// Source: DatabaseQueryBuilderTest::testWhereFulltextPostgres
func TestWhereFulltextPostgres(t *testing.T) {
	q := func() *Builder { return pgProc().Select("*").From("users") }
	eq(t, q().WhereFullText("body", "Hello World"), `select * from "users" where (to_tsvector('english', "body")) @@ plainto_tsquery('english', ?)`, "Hello World")
	for _, lang := range []string{"simple", "greek", "esperanto", "estonian", "polish"} {
		eq(t, q().WhereFullText("body", "Hello World", FullTextOptions{Language: lang}),
			`select * from "users" where (to_tsvector('`+lang+`', "body")) @@ plainto_tsquery('`+lang+`', ?)`, "Hello World")
	}
	eq(t, q().WhereFullText("body", "Hello World", FullTextOptions{Language: "klingon"}), `select * from "users" where (to_tsvector('english', "body")) @@ plainto_tsquery('english', ?)`, "Hello World")
	eq(t, q().WhereFullText("body", "Hello World", FullTextOptions{Mode: "plain"}), `select * from "users" where (to_tsvector('english', "body")) @@ plainto_tsquery('english', ?)`, "Hello World")
	eq(t, q().WhereFullText("body", "Hello World", FullTextOptions{Mode: "phrase"}), `select * from "users" where (to_tsvector('english', "body")) @@ phraseto_tsquery('english', ?)`, "Hello World")
	eq(t, q().WhereFullText("body", "+Hello -World", FullTextOptions{Mode: "websearch"}), `select * from "users" where (to_tsvector('english', "body")) @@ websearch_to_tsquery('english', ?)`, "+Hello -World")
	eq(t, q().WhereFullText("body", "Hello World", FullTextOptions{Language: "simple", Mode: "plain"}), `select * from "users" where (to_tsvector('simple', "body")) @@ plainto_tsquery('simple', ?)`, "Hello World")
	eq(t, q().WhereFullText([]string{"body", "title"}, "Car Plane"),
		`select * from "users" where (to_tsvector('english', "body") || to_tsvector('english', "title")) @@ plainto_tsquery('english', ?)`, "Car Plane")
	eq(t, q().WhereFullText([]string{"body", "title"}, "Air | Plan:* -Car", FullTextOptions{Mode: "raw"}),
		`select * from "users" where (to_tsvector('english', "body") || to_tsvector('english', "title")) @@ to_tsquery('english', ?)`, "Air | Plan:* -Car")
	eq(t, q().WhereFullText("search_vector", "Hello World", FullTextOptions{Vector: true}), `select * from "users" where ("search_vector") @@ plainto_tsquery('english', ?)`, "Hello World")
	eq(t, q().WhereFullText("search_vector_nl", "Hello World", FullTextOptions{Vector: true, Language: "dutch"}), `select * from "users" where ("search_vector_nl") @@ plainto_tsquery('dutch', ?)`, "Hello World")
	eq(t, q().WhereFullText("search_vector", "+Hello -World", FullTextOptions{Vector: true, Mode: "websearch"}), `select * from "users" where ("search_vector") @@ websearch_to_tsquery('english', ?)`, "+Hello -World")
	eq(t, q().WhereFullText([]string{"tsv_title", "tsv_body"}, "Car Plane", FullTextOptions{Vector: true}), `select * from "users" where ("tsv_title" || "tsv_body") @@ plainto_tsquery('english', ?)`, "Car Plane")
}

func likeOtwell(col string) func(*Builder) {
	return func(q *Builder) { q.Where(col, "like", "%Otwell%") }
}

// Source: DatabaseQueryBuilderTest::testWhereAll, testOrWhereAll
func TestWhereAll(t *testing.T) {
	cols := []any{"last_name", "email"}
	eq(t, base().Select("*").From("users").WhereAll(cols, "%Otwell%"), `select * from "users" where ("last_name" = ? and "email" = ?)`, "%Otwell%", "%Otwell%")
	eq(t, base().Select("*").From("users").WhereAll(cols, "not like", "%Otwell%"), `select * from "users" where ("last_name" not like ? and "email" not like ?)`, "%Otwell%", "%Otwell%")
	eq(t, base().Select("*").From("users").WhereAll([]any{likeOtwell("last_name"), likeOtwell("email")}),
		`select * from "users" where (("last_name" like ?) and ("email" like ?))`, "%Otwell%", "%Otwell%")
	tay := func() *Builder { return base().Select("*").From("users").Where("first_name", "like", "%Taylor%") }
	eq(t, tay().OrWhereAll(cols, "like", "%Otwell%"), `select * from "users" where "first_name" like ? or ("last_name" like ? and "email" like ?)`, "%Taylor%", "%Otwell%", "%Otwell%")
	eq(t, tay().OrWhereAll(cols, "%Otwell%"), `select * from "users" where "first_name" like ? or ("last_name" = ? and "email" = ?)`, "%Taylor%", "%Otwell%", "%Otwell%")
	eq(t, tay().OrWhereAll([]any{likeOtwell("last_name"), likeOtwell("email")}),
		`select * from "users" where "first_name" like ? or (("last_name" like ?) and ("email" like ?))`, "%Taylor%", "%Otwell%", "%Otwell%")
}

// Source: DatabaseQueryBuilderTest::testWhereAny, testOrWhereAny
func TestWhereAny(t *testing.T) {
	cols := []any{"last_name", "email"}
	eq(t, base().Select("*").From("users").WhereAny(cols, "like", "%Otwell%"), `select * from "users" where ("last_name" like ? or "email" like ?)`, "%Otwell%", "%Otwell%")
	eq(t, base().Select("*").From("users").WhereAny(cols, "%Otwell%"), `select * from "users" where ("last_name" = ? or "email" = ?)`, "%Otwell%", "%Otwell%")
	eq(t, base().Select("*").From("users").WhereAny([]any{likeOtwell("last_name"), likeOtwell("email")}),
		`select * from "users" where (("last_name" like ?) or ("email" like ?))`, "%Otwell%", "%Otwell%")
	tay := func() *Builder { return base().Select("*").From("users").Where("first_name", "like", "%Taylor%") }
	eq(t, tay().OrWhereAny(cols, "like", "%Otwell%"), `select * from "users" where "first_name" like ? or ("last_name" like ? or "email" like ?)`, "%Taylor%", "%Otwell%", "%Otwell%")
	eq(t, tay().OrWhereAny(cols, "%Otwell%"), `select * from "users" where "first_name" like ? or ("last_name" = ? or "email" = ?)`, "%Taylor%", "%Otwell%", "%Otwell%")
	eq(t, tay().OrWhereAny([]any{likeOtwell("last_name"), likeOtwell("email")}),
		`select * from "users" where "first_name" like ? or (("last_name" like ?) or ("email" like ?))`, "%Taylor%", "%Otwell%", "%Otwell%")
}

// Source: DatabaseQueryBuilderTest::testWhereNone, testOrWhereNone
func TestWhereNone(t *testing.T) {
	cols := []any{"last_name", "email"}
	eq(t, base().Select("*").From("users").WhereNone(cols, "like", "%Otwell%"), `select * from "users" where not ("last_name" like ? or "email" like ?)`, "%Otwell%", "%Otwell%")
	eq(t, base().Select("*").From("users").WhereNone(cols, "Otwell"), `select * from "users" where not ("last_name" = ? or "email" = ?)`, "Otwell", "Otwell")
	tay := func() *Builder { return base().Select("*").From("users").Where("first_name", "like", "%Taylor%") }
	eq(t, tay().WhereNone(cols, "like", "%Otwell%"), `select * from "users" where "first_name" like ? and not ("last_name" like ? or "email" like ?)`, "%Taylor%", "%Otwell%", "%Otwell%")
	eq(t, base().Select("*").From("users").WhereNone([]any{likeOtwell("last_name"), likeOtwell("email")}),
		`select * from "users" where not (("last_name" like ?) or ("email" like ?))`, "%Otwell%", "%Otwell%")
	eq(t, tay().OrWhereNone(cols, "like", "%Otwell%"), `select * from "users" where "first_name" like ? or not ("last_name" like ? or "email" like ?)`, "%Taylor%", "%Otwell%", "%Otwell%")
	eq(t, tay().OrWhereNone(cols, "%Otwell%"), `select * from "users" where "first_name" like ? or not ("last_name" = ? or "email" = ?)`, "%Taylor%", "%Otwell%", "%Otwell%")
	eq(t, tay().OrWhereNone([]any{likeOtwell("last_name"), likeOtwell("email")}),
		`select * from "users" where "first_name" like ? or not (("last_name" like ?) or ("email" like ?))`, "%Taylor%", "%Otwell%", "%Otwell%")
}

// Source: DatabaseQueryBuilderTest::testUnions (base and Postgres parts)
func TestUnions(t *testing.T) {
	b := base().Select("*").From("users").Where("id", "=", 1)
	b.Union(base().Select("*").From("users").Where("id", "=", 2))
	eq(t, b, `(select * from "users" where "id" = ?) union (select * from "users" where "id" = ?)`, 1, 2)

	b = pg().Select("name").From("users").Where("id", "=", 1)
	b.Union(pg().Select("name").From("users").Where("id", "=", 2))
	eq(t, b, `(select "name" from "users" where "id" = ?) union (select "name" from "users" where "id" = ?)`, 1, 2)

	b = base().Select("*").From("users").Where("id", "=", 1)
	b.Union(func(q *Builder) { q.Select("*").From("users").Where("id", "=", 2) })
	eq(t, b, `(select * from "users" where "id" = ?) union (select * from "users" where "id" = ?)`, 1, 2)
}

// Source: DatabaseQueryBuilderTest::testUnionAlls, testMultipleUnions, testMultipleUnionAlls
func TestUnionAlls(t *testing.T) {
	b := base().Select("*").From("users").Where("id", "=", 1)
	b.UnionAll(base().Select("*").From("users").Where("id", "=", 2))
	eq(t, b, `(select * from "users" where "id" = ?) union all (select * from "users" where "id" = ?)`, 1, 2)

	b = pg().Select("*").From("users").Where("id", "=", 1)
	b.UnionAll(base().Select("*").From("users").Where("id", "=", 2))
	eq(t, b, `(select * from "users" where "id" = ?) union all (select * from "users" where "id" = ?)`, 1, 2)

	b = base().Select("*").From("users").Where("id", "=", 1)
	b.Union(base().Select("*").From("users").Where("id", "=", 2))
	b.Union(base().Select("*").From("users").Where("id", "=", 3))
	eq(t, b, `(select * from "users" where "id" = ?) union (select * from "users" where "id" = ?) union (select * from "users" where "id" = ?)`, 1, 2, 3)

	b = base().Select("*").From("users").Where("id", "=", 1)
	b.UnionAll(base().Select("*").From("users").Where("id", "=", 2))
	b.UnionAll(base().Select("*").From("users").Where("id", "=", 3))
	eq(t, b, `(select * from "users" where "id" = ?) union all (select * from "users" where "id" = ?) union all (select * from "users" where "id" = ?)`, 1, 2, 3)
}

// Source: DatabaseQueryBuilderTest::testUnionOrderBys
func TestUnionOrderBys(t *testing.T) {
	b := base().Select("*").From("users").Where("id", "=", 1)
	b.Union(base().Select("*").From("users").Where("id", "=", 2))
	b.OrderBy("id", "desc")
	eq(t, b, `(select * from "users" where "id" = ?) union (select * from "users" where "id" = ?) order by "id" desc`, 1, 2)
}

// Source: DatabaseQueryBuilderTest::testUnionLimitsAndOffsets
func TestUnionLimitsAndOffsets(t *testing.T) {
	b := base().Select("*").From("users")
	b.Union(base().Select("*").From("dogs"))
	b.Offset(5).Limit(10)
	eq(t, b, `(select * from "users") union (select * from "dogs") limit 10 offset 5`)

	b = pg().Select("*").From("users")
	b.Union(base().Select("*").From("dogs"))
	b.Offset(5).Limit(10)
	eq(t, b, `(select * from "users") union (select * from "dogs") limit 10 offset 5`)

	b = pg().Select("*").From("users").Limit(11)
	b.Union(base().Select("*").From("dogs").Limit(22))
	b.Offset(5).Limit(10)
	eq(t, b, `(select * from "users" limit 11) union (select * from "dogs" limit 22) limit 10 offset 5`)
}

// Source: DatabaseQueryBuilderTest::testUnionWithJoin
func TestUnionWithJoin(t *testing.T) {
	b := base().Select("*").From("users")
	b.Union(base().Select("*").From("dogs").Join("breeds", func(j *JoinClause) {
		j.On("dogs.breed_id", "=", "breeds.id").Where("breeds.is_native", "=", 1)
	}))
	eq(t, b, `(select * from "users") union (select * from "dogs" inner join "breeds" on "dogs"."breed_id" = "breeds"."id" and "breeds"."is_native" = ?)`, 1)
}

// Source: DatabaseQueryBuilderTest::testUnionAggregate (Postgres part)
func TestUnionAggregate(t *testing.T) {
	b := pg().From("posts")
	b.Union(pg().From("videos"))
	if _, err := b.Count(bg); err != nil {
		t.Fatal(err)
	}
	eqCall(t, fake(b).last(t), `select count(*) as "aggregate" from ((select * from "posts") union (select * from "videos")) as "temp_table"`)
}

// Source: DatabaseQueryBuilderTest::testHavingAggregate (base part)
func TestHavingBetweenIterable(t *testing.T) {
	eq(t, base().Select("*").From("users").HavingBetween("id", []int{1, 2}), `select * from "users" having "id" between ? and ?`, 1, 2)
}
