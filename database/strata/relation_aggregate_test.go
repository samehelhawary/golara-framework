package strata

import (
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database/query"
)

// The expected SQL below is the source framework's
// (DatabaseEloquentBuilderTest), except where a comment says otherwise.

func TestWithCountSQL(t *testing.T) {
	q := ebQuery(t)
	sub := `(select count(*) from ` + ebC + ` where ` + ebFoo + `)`
	cases := []struct {
		name string
		q    *Q[*ebParent]
		want string
	}{
		{"withCount", q.Clone().WithCount("foo"),
			`select ` + ebP + `.*, ` + sub + ` as "foo_count" from ` + ebP},
		{"select", q.Clone().Select("id").WithCount("foo"),
			`select "id", ` + sub + ` as "foo_count" from ` + ebP},
		{"second with constraint", q.Clone().WithCount("address", map[string]any{"foo": func(q *Q[*ebClose]) { q.Where("active", false) }}),
			`select ` + ebP + `.*, ` + sub[:len(sub)-1] + `) as "address_count", (select count(*) from ` + ebC + ` where ` + ebFoo + ` and "active" = ?) as "foo_count" from ` + ebP},
		{"rename", q.Clone().WithCount("foo as foo_bar"),
			`select ` + ebP + `.*, ` + sub + ` as "foo_bar" from ` + ebP},
		{"rename upper AS", q.Clone().WithCount("foo AS foo_bar"),
			`select ` + ebP + `.*, ` + sub + ` as "foo_bar" from ` + ebP},
		{"partial rename", q.Clone().WithCount([]string{"foo as foo_bar", "foo"}),
			`select ` + ebP + `.*, ` + sub + ` as "foo_bar", ` + sub + ` as "foo_count" from ` + ebP},
		{"alias", q.Clone().WithCount(Alias(ebParentFoo, "foo_bar")),
			`select ` + ebP + `.*, ` + sub + ` as "foo_bar" from ` + ebP},
		{"typed constraint", q.Clone().WithCount(Alias(ebParentFoo.Constrain(func(q *Q[*ebClose]) { q.Where("bam", ">", "qux") }), "active_foo_count")),
			`select ` + ebP + `.*, (select count(*) from ` + ebC + ` where ` + ebFoo + ` and "bam" > ?) as "active_foo_count" from ` + ebP},
		{"relation", q.Clone().WithCount([]any{ebParentFoo}),
			`select ` + ebP + `.*, ` + sub + ` as "foo_count" from ` + ebP},
		{"belongsToMany", q.Clone().WithCount("roles"),
			`select ` + ebP + `.*, (select count(*) from ` + ebF + ` inner join "user_role" on ` + ebF + `."id" = "user_role"."related_id" where ` + ebP + `."id" = "user_role"."self_id") as "roles_count" from ` + ebP},
		{"min", q.Clone().WithMin("foo", "price"),
			`select ` + ebP + `.*, (select min(` + ebC + `."price") from ` + ebC + ` where ` + ebFoo + `) as "foo_min_price" from ` + ebP},
		{"min expression", q.Clone().WithMin("foo", query.Raw("price - discount")),
			`select ` + ebP + `.*, (select min(price - discount) from ` + ebC + ` where ` + ebFoo + `) as "foo_min_price_discount" from ` + ebP},
		{"min belongsToMany", q.Clone().WithMin("roles", "id"),
			`select ` + ebP + `.*, (select min(` + ebF + `."id") from ` + ebF + ` inner join "user_role" on ` + ebF + `."id" = "user_role"."related_id" where ` + ebP + `."id" = "user_role"."self_id") as "roles_min_id" from ` + ebP},
		{"max", q.Clone().WithMax("foo", "price"),
			`select ` + ebP + `.*, (select max(` + ebC + `."price") from ` + ebC + ` where ` + ebFoo + `) as "foo_max_price" from ` + ebP},
		{"max expression", q.Clone().WithMax("foo", query.Raw("price - discount")),
			`select ` + ebP + `.*, (select max(price - discount) from ` + ebC + ` where ` + ebFoo + `) as "foo_max_price_discount" from ` + ebP},
		{"avg", q.Clone().WithAvg("foo", "price"),
			`select ` + ebP + `.*, (select avg(` + ebC + `."price") from ` + ebC + ` where ` + ebFoo + `) as "foo_avg_price" from ` + ebP},
		{"avg expression", q.Clone().WithAvg("foo", &query.Expression{SQL: "price - discount"}),
			`select ` + ebP + `.*, (select avg(price - discount) from ` + ebC + ` where ` + ebFoo + `) as "foo_avg_price_discount" from ` + ebP},
		{"sum qualified", q.Clone().WithSum("foo", "x.price"),
			`select ` + ebP + `.*, (select sum("x"."price") from ` + ebC + ` where ` + ebFoo + `) as "foo_sum_xprice" from ` + ebP},
		{"aggregate expression", q.Clone().WithAggregate("foo", query.Raw("TIMESTAMPDIFF(SECOND, `created_at`, `updated_at`)"), "sum"),
			`select ` + ebP + `.*, (select sum(TIMESTAMPDIFF(SECOND, ` + "`created_at`, `updated_at`" + `)) from ` + ebC + ` where ` + ebFoo + `) as "foo_sum_timestampdiffsecond_created_at_updated_at" from ` + ebP},
		{"aggregate without function", q.Clone().WithAggregate("foo", "price", ""),
			`select ` + ebP + `.*, (select price from ` + ebC + ` where ` + ebFoo + ` limit 1) as "foo_price" from ` + ebP},
		{"exists", q.Clone().WithExists("foo"),
			`select ` + ebP + `.*, exists(select * from ` + ebC + ` where ` + ebFoo + `) as "foo_exists" from ` + ebP},
		{"exists select", q.Clone().Select("id").WithExists("foo"),
			`select "id", exists(select * from ` + ebC + ` where ` + ebFoo + `) as "foo_exists" from ` + ebP},
		{"exists belongsToMany", q.Clone().WithExists("roles"),
			`select ` + ebP + `.*, exists(select * from ` + ebF + ` inner join "user_role" on ` + ebF + `."id" = "user_role"."related_id" where ` + ebP + `."id" = "user_role"."self_id") as "roles_exists" from ` + ebP},
		{"exists rename", q.Clone().WithExists("foo as foo_bar", "foo"),
			`select ` + ebP + `.*, exists(select * from ` + ebC + ` where ` + ebFoo + `) as "foo_bar", exists(select * from ` + ebC + ` where ` + ebFoo + `) as "foo_exists" from ` + ebP},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { wantSQL(t, c.q, c.want) })
	}
}

func TestWithCountBindingsAndHaving(t *testing.T) {
	q := ebQuery(t)
	b := q.Clone().Where("bar", "baz").WithCount(map[string]any{"foo": func(q *Q[*ebClose]) {
		q.Where("bam", ">", "qux")
	}}).Having("foo_count", ">=", 1)
	wantSQL(t, b, `select `+ebP+`.*, (select count(*) from `+ebC+` where `+ebFoo+` and "bam" > ?) as "foo_count" from `+ebP+` where "bar" = ? having "foo_count" >= ?`)
	wantBindings(t, b, "qux", "baz", 1)

	// A constraint with bindings in its own select: they are dropped with
	// the extra column.
	b = q.Clone().WithExists(map[string]any{"foo": func(q *Q[*ebClose]) {
		q.Apply(SelectSub(Query[*ebParent](t.Context()).Where("bam", "=", 3).SelectRaw("count(0)"), "bam_3_count"))
	}})
	wantSQL(t, b, `select `+ebP+`.*, exists(select * from `+ebC+` where `+ebFoo+`) as "foo_exists" from `+ebP)
	wantBindings(t, b)
	b = q.Clone().WithCount(map[string]any{"foo": func(q *Q[*ebClose]) {
		q.Apply(SelectSub(Query[*ebParent](t.Context()).Where("bam", "=", 3).SelectRaw("count(0)"), "bam_3_count"))
	}})
	wantSQL(t, b, `select `+ebP+`.*, (select count(*) from `+ebC+` where `+ebFoo+`) as "foo_count" from `+ebP)
	wantBindings(t, b)

	// Orders of the related query are dropped.
	b = q.Clone().WithCount(map[string]any{"foo": func(q *Q[*ebClose]) { q.OrderBy("price") }})
	wantSQL(t, b, `select `+ebP+`.*, (select count(*) from `+ebC+` where `+ebFoo+`) as "foo_count" from `+ebP)
}

func TestWithCountGlobalScope(t *testing.T) {
	q := ebQuery(t)
	AddGlobalScope("withCount", func(q *Q[*ebClose]) { q.AddSelect("id") })
	defer FlushGlobalScopes[*ebClose]()
	wantSQL(t, q.Clone().Select("id").WithCount("foo"),
		`select "id", (select count(*) from `+ebC+` where `+ebFoo+`) as "foo_count" from `+ebP)
}

func TestWithAggregateSelfRelationSQL(t *testing.T) {
	setup(t)
	q := Query[*ebSelf](t.Context())
	wantSQL(t, q.Clone().WithMin("childFoos", "created_at"),
		`select "self_related_stubs".*, (select min("self_alias_hash"."created_at") from "self_related_stubs" as "self_alias_hash" where "self_related_stubs"."id" = "self_alias_hash"."parent_id") as "child_foos_min_created_at" from "self_related_stubs"`)
	wantSQL(t, q.Clone().WithExists("childFoos"),
		`select "self_related_stubs".*, exists(select * from "self_related_stubs" as "self_alias_hash" where "self_related_stubs"."id" = "self_alias_hash"."parent_id") as "child_foos_exists" from "self_related_stubs"`)
	// The alias of the column and of the table are the same number.
	raw, err := q.Clone().WithMin("childFoos", "created_at").ToSQL()
	must(t, err)
	if got := selfAlias.FindAllString(raw, -1); len(got) != 3 || got[0] != got[1] || got[1] != got[2] {
		t.Fatalf("aliases %v in %s", got, raw)
	}
	wantSQL(t, q.Clone().WithCount(map[string]any{"childFoos": func(q *Q[*ebSelf]) { q.Where("enum_value", 1) }}),
		`select "self_related_stubs".*, (select count(*) from "self_related_stubs" as "self_alias_hash" where "self_related_stubs"."id" = "self_alias_hash"."parent_id" and "enum_value" = ?) as "child_foos_count" from "self_related_stubs"`)
	wantSQL(t, q.Clone().WithCount("parentFoo", "childBars"),
		`select "self_related_stubs".*, (select count(*) from "self_related_stubs" as "self_alias_hash" where "self_alias_hash"."id" = "self_related_stubs"."parent_id") as "parent_foo_count", (select count(*) from "self_related_stubs" as "self_alias_hash" inner join "self_pivot" on "self_alias_hash"."id" = "self_pivot"."child_id" where "self_related_stubs"."id" = "self_pivot"."parent_id") as "child_bars_count" from "self_related_stubs"`)
	// The qualified column of a self relation uses the alias.
	if s := sqlOf(t, q.Clone().WithSum("childFoos", "QualifyColumn")); !strings.Contains(s, `sum("self_alias_hash"."QualifyColumn")`) {
		t.Fatal(s)
	}
}

func TestAggregateAlias(t *testing.T) {
	for _, c := range []struct{ name, fn, column, want string }{
		{"posts", "count", "*", "posts_count"},
		{"orders", "sum", "price", "orders_sum_price"},
		{"childFoos", "min", "created_at", "child_foos_min_created_at"},
		{"foo", "min", "price - discount", "foo_min_price_discount"},
		{"foo", "exists", "*", "foo_exists"},
		{"foo", "", "Price", "foo_price"},
		{"foo", "sum", "x.price", "foo_sum_xprice"},
	} {
		if got := aggregateAlias(c.name, c.fn, c.column); got != c.want {
			t.Errorf("%s %s %s: %q, want %q", c.name, c.fn, c.column, got, c.want)
		}
	}
	if s, isExpr := columnText(nil, 3); s != "3" || !isExpr {
		t.Fatal("columnText of a number")
	}
}

func TestWithAggregateErrors(t *testing.T) {
	q := ebQuery(t)
	var nf *RelationNotFoundError
	if err := q.Clone().WithCount("nope").Err(); !errors.As(err, &nf) {
		t.Fatalf("unknown: %v", err)
	}
	for name, b := range map[string]*Q[*ebParent]{
		"unknown in list":  q.Clone().WithCount([]string{"foo", "nope"}),
		"unknown in map":   q.Clone().WithCount(map[string]any{"nope": nil}),
		"unknown in slice": q.Clone().WithCount([]any{"nope"}),
		"unknown aliased":  q.Clone().WithCount(Alias("nope", "x")),
		"bad item":         q.Clone().WithCount(3),
		"morphTo":          q.Clone().WithCount("morph"),
		"bad constraint":   q.Clone().WithCount(map[string]any{"foo": 3}),
		"wrong constraint": q.Clone().WithCount(map[string]any{"foo": func(*Q[*ebFar]) {}}),
		"failing sub":      q.Clone().WithExists(map[string]any{"foo": func(q *Q[*ebClose]) { q.Where("a", "nope", 1, 2) }}),
		"failing scope":    q.Clone().WithCount(map[string]any{"foo": func(q *Q[*ebClose]) { qFail(q, errors.New("boom")) }}),
	} {
		if b.Err() == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// Nothing to aggregate, or a failed query: unchanged.
	wantSQL(t, q.Clone().WithCount(), `select * from `+ebP)
	failed := q.Clone().Has("nope")
	first := failed.Err()
	if !errors.Is(failed.WithCount("foo").Err(), first) {
		t.Fatal("error replaced")
	}
}
