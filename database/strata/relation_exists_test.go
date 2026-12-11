package strata

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database/query"
)

// The expected SQL below is the source framework's
// (DatabaseEloquentBuilderTest), except where a comment says otherwise.

const (
	ebP = `"eloquent_builder_test_model_parent_stubs"`
	ebC = `"eloquent_builder_test_model_close_related_stubs"`
	ebF = `"eloquent_builder_test_model_far_related_stubs"`
	// ebFoo is the correlation of foo (a belongsTo relation).
	ebFoo = ebP + `."foo_id" = ` + ebC + `."id"`
)

func ebQuery(t *testing.T) *Q[*ebParent] {
	t.Helper()
	setup(t)
	return Query[*ebParent](t.Context())
}

func wantBindings[T any](t *testing.T, q *Q[T], want ...any) {
	t.Helper()
	got := q.Bindings()
	if len(got) != len(want) {
		t.Fatalf("bindings %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("bindings %v, want %v", got, want)
		}
	}
}

func TestHasSQL(t *testing.T) {
	q := ebQuery(t)
	cases := []struct {
		name string
		q    *Q[*ebParent]
		want string
	}{
		{"has", q.Clone().Has("foo"),
			`select * from ` + ebP + ` where exists (select * from ` + ebC + ` where ` + ebFoo + `)`},
		{"relation", q.Clone().Has(ebParentFoo),
			`select * from ` + ebP + ` where exists (select * from ` + ebC + ` where ` + ebFoo + `)`},
		{"doesntHave", q.Clone().DoesntHave("foo"),
			`select * from ` + ebP + ` where not exists (select * from ` + ebC + ` where ` + ebFoo + `)`},
		{"doesntHave nested", q.Clone().DoesntHave("foo.bar"),
			`select * from ` + ebP + ` where not exists (select * from ` + ebC + ` where ` + ebFoo + ` and exists (select * from ` + ebF + ` where ` + ebC + `."id" = ` + ebF + `."eloquent_builder_test_model_close_related_stub_id"))`},
		{"orDoesntHave", q.Clone().Where("bar", "baz").OrDoesntHave("foo"),
			`select * from ` + ebP + ` where "bar" = ? or not exists (select * from ` + ebC + ` where ` + ebFoo + `)`},
		{"count", q.Clone().HasCount("foo", ">=", 2),
			`select * from ` + ebP + ` where (select count(*) from ` + ebC + ` where ` + ebFoo + `) >= 2`},
		{"count less", q.Clone().HasCount("foo", "<", 3),
			`select * from ` + ebP + ` where (select count(*) from ` + ebC + ` where ` + ebFoo + `) < 3`},
		{"orHas", q.Clone().Where("bar", "baz").OrHas("foo"),
			`select * from ` + ebP + ` where "bar" = ? or exists (select * from ` + ebC + ` where ` + ebFoo + `)`},
		{"orHasCount", q.Clone().Where("bar", "baz").OrHasCount("foo", "=", 2),
			`select * from ` + ebP + ` where "bar" = ? or (select count(*) from ` + ebC + ` where ` + ebFoo + `) = 2`},
		{"belongsToMany", q.Clone().Has("roles"),
			`select * from ` + ebP + ` where exists (select * from ` + ebF + ` inner join "user_role" on ` + ebF + `."id" = "user_role"."related_id" where ` + ebP + `."id" = "user_role"."self_id")`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { wantSQL(t, c.q, c.want) })
	}
}

func TestWhereHasSQL(t *testing.T) {
	q := ebQuery(t)

	b := q.Clone().Where("bar", "baz").WhereHas("foo", func(q *Q[*ebClose]) {
		q.Having("bam", ">", "qux")
	}).Where("quux", "quuux")
	wantSQL(t, b, `select * from `+ebP+` where "bar" = ? and exists (select * from `+ebC+` where `+ebFoo+` having "bam" > ?) and "quux" = ?`)
	wantBindings(t, b, "baz", "qux", "quuux")

	// An "or" inside the constraint is grouped.
	b = q.Clone().Where("name", "larry").WhereHas("address", func(q *Q[*ebClose]) {
		q.Where("zipcode", "90210")
		q.OrWhere("zipcode", "90220")
		q.Having("street", "=", "fooside dr")
	}).Where("age", 29)
	wantSQL(t, b, `select * from `+ebP+` where "name" = ? and exists (select * from `+ebC+` where `+ebP+`."foo_id" = `+ebC+`."id" and ("zipcode" = ? or "zipcode" = ?) having "street" = ?) and "age" = ?`)
	wantBindings(t, b, "larry", "90210", "90220", "fooside dr", 29)

	b = q.Clone().Where("bar", "baz").WhereHas("foo", func(q *Q[*ebClose]) {
		q.Join("quuuux", func(j *query.JoinClause) { j.Where("quuuuux", "=", "quuuuuux") })
		q.Having("bam", ">", "qux")
	}).Where("quux", "quuux")
	wantSQL(t, b, `select * from `+ebP+` where "bar" = ? and exists (select * from `+ebC+` inner join "quuuux" on "quuuuux" = ? where `+ebFoo+` having "bam" > ?) and "quux" = ?`)
	wantBindings(t, b, "baz", "quuuuuux", "qux", "quuux")

	b = q.Clone().Where("bar", "baz").WhereHasCount("foo", func(q *Q[*ebClose]) {
		q.Having("bam", ">", "qux")
	}, ">=", 2).Where("quux", "quuux")
	wantSQL(t, b, `select * from `+ebP+` where "bar" = ? and (select count(*) from `+ebC+` where `+ebFoo+` having "bam" > ?) >= 2 and "quux" = ?`)
	wantBindings(t, b, "baz", "qux", "quuux")

	b = q.Clone().WhereDoesntHave("foo", func(q *Q[*ebClose]) { q.Where("bar", "baz") })
	wantSQL(t, b, `select * from `+ebP+` where not exists (select * from `+ebC+` where `+ebFoo+` and "bar" = ?)`)
	wantBindings(t, b, "baz")

	b = q.Clone().Where("bar", "baz").OrWhereDoesntHave("foo", func(q *Q[*ebClose]) { q.Where("qux", "quux") })
	wantSQL(t, b, `select * from `+ebP+` where "bar" = ? or not exists (select * from `+ebC+` where `+ebFoo+` and "qux" = ?)`)
	wantBindings(t, b, "baz", "quux")

	// A typed constraint through the relation's EagerLoad, and a builder
	// constraint.
	typed := q.Clone().WhereHas(ebParentFoo.Constrain(func(q *Q[*ebClose]) { q.Where("bar", "baz") }))
	untyped := q.Clone().WhereHas("foo", func(b *query.Builder) { b.Where("bar", "baz") })
	if a, b := sqlOf(t, typed), sqlOf(t, untyped); a != b {
		t.Fatalf("typed %s\nbuilder %s", a, b)
	}
	// Both constraints apply, in order.
	both := q.Clone().WhereHas(ebParentFoo.Constrain(func(q *Q[*ebClose]) { q.Where("a", 1) }), func(q *Q[*ebClose]) { q.Where("b", 2) })
	wantSQL(t, both, `select * from `+ebP+` where exists (select * from `+ebC+` where `+ebFoo+` and "a" = ? and "b" = ?)`)
	or := q.Clone().Where("x", 1).OrWhereHas("foo", func(q *Q[*ebClose]) { q.Where("a", 1) })
	wantSQL(t, or, `select * from `+ebP+` where "x" = ? or exists (select * from `+ebC+` where `+ebFoo+` and "a" = ?)`)
	orCount := q.Clone().Where("x", 1).OrWhereHasCount("foo", nil, ">", 1)
	wantSQL(t, orCount, `select * from `+ebP+` where "x" = ? or (select count(*) from `+ebC+` where `+ebFoo+`) > 1`)
}

func TestHasNestedSQL(t *testing.T) {
	q := ebQuery(t)
	nested := q.Clone().WhereHas("foo", func(q *Q[*ebClose]) {
		q.WhereHas("bar", func(q *Q[*ebFar]) { q.Where("baz", "bam") })
	})
	dotted := q.Clone().WhereHas("foo.bar", func(q *Q[*ebFar]) { q.Where("baz", "bam") })
	if a, b := sqlOf(t, nested), sqlOf(t, dotted); a != b {
		t.Fatalf("nested %s\ndotted %s", a, b)
	}

	nested = q.Clone().WhereHas("foo", func(q *Q[*ebClose]) { q.Has("bar") })
	if a, b := sqlOf(t, nested), sqlOf(t, q.Clone().Has("foo.bar")); a != b {
		t.Fatalf("nested %s\ndotted %s", a, b)
	}

	or := q.Clone().WhereHas("foo", func(q *Q[*ebClose]) { q.Has("bar") }).
		OrWhereHas("foo", func(q *Q[*ebClose]) { q.Has("bar") })
	if a, b := sqlOf(t, or), sqlOf(t, q.Clone().Has("foo.bar").OrHas("foo.bar")); a != b {
		t.Fatalf("nested %s\ndotted %s", a, b)
	}

	// The count condition applies to the last relation.
	wantSQL(t, q.Clone().HasCount("foo.bar", ">=", 2),
		`select * from `+ebP+` where exists (select * from `+ebC+` where `+ebFoo+` and (select count(*) from `+ebF+` where `+ebC+`."id" = `+ebF+`."eloquent_builder_test_model_close_related_stub_id") >= 2)`)
	// The roles of the far models of foo: three levels.
	three := sqlOf(t, q.Clone().Has("foo.bar.roles"))
	if strings.Count(three, "exists (") != 3 {
		t.Fatalf("three levels: %s", three)
	}
}

func TestHasSelfRelationSQL(t *testing.T) {
	setup(t)
	q := Query[*ebSelf](t.Context())

	nested := q.Clone().WhereHas("parentFoo", func(q *Q[*ebSelf]) { q.Has("childFoo") })
	dotted := q.Clone().Has("parentFoo.childFoo")
	if a, b := sqlOf(t, nested), sqlOf(t, dotted); a != b {
		t.Fatalf("nested %s\ndotted %s", a, b)
	}
	s := sqlOf(t, dotted)
	if !strings.Contains(s, `"self_alias_hash"."id" = "self_related_stubs"."parent_id"`) {
		t.Fatalf("alias: %s", s)
	}
	// Only the first level aliases the table.
	wantSQL(t, dotted, `select * from "self_related_stubs" where exists (select * from "self_related_stubs" as "self_alias_hash" where "self_alias_hash"."id" = "self_related_stubs"."parent_id" and exists (select * from "self_related_stubs" where "self_alias_hash"."id" = "self_related_stubs"."parent_id"))`)

	// Each subquery takes a new alias.
	before := selfJoinCount.Load()
	raw, err := q.Clone().Has("childFoos").Has("childFoos").ToSQL()
	must(t, err)
	a, b := relationCountHashOf(before), relationCountHashOf(before+1)
	if !strings.Contains(raw, a) || !strings.Contains(raw, b) {
		t.Fatalf("aliases %s, %s in %s", a, b, raw)
	}

	wantSQL(t, q.Clone().Has("childFoos"),
		`select * from "self_related_stubs" where exists (select * from "self_related_stubs" as "self_alias_hash" where "self_related_stubs"."id" = "self_alias_hash"."parent_id")`)
	wantSQL(t, q.Clone().Has("parentBars"),
		`select * from "self_related_stubs" where exists (select * from "self_related_stubs" as "self_alias_hash" inner join "self_pivot" on "self_alias_hash"."id" = "self_pivot"."parent_id" where "self_related_stubs"."id" = "self_pivot"."child_id")`)
	// A relation to another model is not aliased.
	wantSQL(t, q.Clone().Has("bazes"),
		`select * from "self_related_stubs" where exists (select * from `+ebF+` where "self_related_stubs"."id" = `+ebF+`."foreign_key")`)
}

func relationCountHashOf(n int64) string {
	return `"laravel_reserved_` + strconv.FormatInt(n, 10) + `"`
}

func TestWhereRelationSQL(t *testing.T) {
	q := ebQuery(t)
	cases := []struct {
		name string
		q    *Q[*ebParent]
		want string
	}{
		{"whereRelation", q.Clone().WhereRelation("foo", "price", ">", 5),
			`select * from ` + ebP + ` where exists (select * from ` + ebC + ` where ` + ebFoo + ` and "price" > ?)`},
		{"orWhereRelation", q.Clone().Where("a", 1).OrWhereRelation("foo", "price", 5),
			`select * from ` + ebP + ` where "a" = ? or exists (select * from ` + ebC + ` where ` + ebFoo + ` and "price" = ?)`},
		{"whereDoesntHaveRelation", q.Clone().WhereDoesntHaveRelation("foo", "price", 5),
			`select * from ` + ebP + ` where not exists (select * from ` + ebC + ` where ` + ebFoo + ` and "price" = ?)`},
		{"orWhereDoesntHaveRelation", q.Clone().Where("a", 1).OrWhereDoesntHaveRelation("foo", "price", 5),
			`select * from ` + ebP + ` where "a" = ? or not exists (select * from ` + ebC + ` where ` + ebFoo + ` and "price" = ?)`},
		{"closure column", q.Clone().WhereRelation("foo", func(q *Q[*ebClose]) { q.Where("a", 1).OrWhere("b", 2) }),
			`select * from ` + ebP + ` where exists (select * from ` + ebC + ` where ` + ebFoo + ` and ("a" = ? or "b" = ?))`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { wantSQL(t, c.q, c.want) })
	}
}

func TestWithWhereHas(t *testing.T) {
	q := ebQuery(t)
	fn := func(q *Q[*ebClose]) { q.Where("price", ">", 1) }
	b := q.Clone().WithWhereHas("foo", fn)
	wantSQL(t, b, `select * from `+ebP+` where exists (select * from `+ebC+` where `+ebFoo+` and "price" > ?)`)
	if len(b.eager) != 1 || b.eager[0].name != "foo" || b.eager[0].constrain == nil {
		t.Fatalf("eager %+v", b.eager)
	}
	b = q.Clone().WithWhereHas("foo:id,price")
	if len(b.eager) != 1 || !slices.Equal(b.eager[0].columns, []any{"id", "price"}) {
		t.Fatalf("eager %+v", b.eager[0])
	}
	wantSQL(t, b, `select * from `+ebP+` where exists (select * from `+ebC+` where `+ebFoo+`)`)
	b = q.Clone().WithWhereHas("foo:id", fn)
	if len(b.eager) != 1 || b.eager[0].constrain == nil || len(b.eager[0].columns) != 1 {
		t.Fatalf("eager %+v", b.eager[0])
	}
	b = q.Clone().WithWhereHas("foo.bar", func(q *Q[*ebFar]) { q.Where("id", 1) })
	if len(b.eager) != 1 || len(b.eager[0].nested) != 1 {
		t.Fatalf("eager %+v", b.eager[0])
	}
	b = q.Clone().WithWhereHas(ebParentFoo.Constrain(fn))
	if len(b.eager) != 1 || b.eager[0].constrain == nil {
		t.Fatalf("eager %+v", b.eager)
	}
	b = q.Clone().WithWhereHas(ebParentFoo, func(b *query.Builder) { b.Where("x", 1) })
	if _, ok := b.eager[0].constrain.(func(*Q[*ebClose])); !ok {
		t.Fatalf("constraint %T", b.eager[0].constrain)
	}
	b = q.Clone().WithWhereRelation("foo", "price", 3)
	wantSQL(t, b, `select * from `+ebP+` where exists (select * from `+ebC+` where `+ebFoo+` and "price" = ?)`)
	if len(b.eager) != 1 {
		t.Fatalf("eager %+v", b.eager)
	}
	// Bad constraints fail the query.
	if err := q.Clone().WithWhereHas("foo", func(q *Q[*ebFar]) {}).Err(); err == nil {
		t.Fatal("wrong constraint type")
	}
	if err := q.Clone().WithWhereHas("nope", fn).Err(); err == nil {
		t.Fatal("unknown relation")
	}
	if err := q.Clone().WithWhereHas(ebParentFoo, 3).Err(); err == nil {
		t.Fatal("bad constraint")
	}
}

func TestWhereAttachedToSQL(t *testing.T) {
	setup(t)
	far := &ebFar{IDModel: IDModel{ID: 49}}
	// The source binds integer keys inline (whereIntegerInRaw); Strata
	// binds them.
	b := Query[*ebParent](t.Context()).WhereAttachedTo(far, "roles")
	wantSQL(t, b, `select * from `+ebP+` where exists (select * from `+ebF+` inner join "user_role" on `+ebF+`."id" = "user_role"."related_id" where `+ebP+`."id" = "user_role"."self_id" and `+ebF+`."id" in (?))`)
	wantBindings(t, b, int64(49))

	parents := []*ebParent{{IDModel: IDModel{ID: 3}}, {IDModel: IDModel{ID: 4}}}
	c := Query[*ebFar](t.Context()).WhereAttachedTo(parents, "roles")
	wantSQL(t, c, `select * from `+ebF+` where exists (select * from `+ebP+` inner join "user_role" on `+ebP+`."id" = "user_role"."self_id" where `+ebF+`."id" = "user_role"."related_id" and `+ebP+`."id" in (?, ?))`)
	wantBindings(t, c, int64(3), int64(4))

	// The relation name defaults to the plural of the model name.
	if err := Query[*ebParent](t.Context()).WhereAttachedTo(far).Err(); err == nil {
		t.Fatal("default name of EloquentBuilderTestModelFarRelatedStub is not roles")
	} else {
		var nf *RelationNotFoundError
		if !errors.As(err, &nf) || nf.Relation != "eloquentBuilderTestModelFarRelatedStubs" {
			t.Fatalf("error %v", err)
		}
	}
	or := Query[*ebParent](t.Context()).Where("a", 1).OrWhereAttachedTo([]*ebFar{far}, "roles")
	if s := sqlOf(t, or); !strings.Contains(s, `"a" = ? or exists`) {
		t.Fatal(s)
	}
}

func TestWhereBelongsToSQL(t *testing.T) {
	setup(t)
	close1 := &ebClose{IDModel: IDModel{ID: 2}}
	b := Query[*ebParent](t.Context()).WhereBelongsTo(close1, "foo")
	wantSQL(t, b, `select * from `+ebP+` where `+ebP+`."foo_id" in (?)`)
	wantBindings(t, b, int64(2))
	b = Query[*ebParent](t.Context()).Where("a", 1).OrWhereBelongsTo([]*ebClose{close1, {IDModel: IDModel{ID: 3}}}, "address")
	wantSQL(t, b, `select * from `+ebP+` where "a" = ? or `+ebP+`."foo_id" in (?, ?)`)

	// The relation named after the model.
	setup(t)
	user := &rlUser{IDModel: IDModel{ID: 7}}
	wantSQL(t, Query[*rlPost](t.Context()).WhereBelongsTo(user, "author"), `select * from "rl_posts" where "rl_posts"."user_id" in (?)`)
	err := Query[*rlPost](t.Context()).WhereBelongsTo(user).Err()
	var nf *RelationNotFoundError
	if !errors.As(err, &nf) || nf.Relation != "user" {
		t.Fatalf("default name: %v", err)
	}
	post := &rlPost{IDModel: IDModel{ID: 4}}
	wantSQL(t, Query[*rlComment](t.Context()).WhereBelongsTo(post), `select * from "rl_comments" where "rl_comments"."post_id" in (?)`)

	for name, q := range map[string]*Q[*ebParent]{
		"no relation":    Query[*ebParent](t.Context()).WhereBelongsTo(close1, "nope"),
		"not belongsTo":  Query[*ebParent](t.Context()).WhereBelongsTo(close1, "roles"),
		"wrong model":    Query[*ebParent](t.Context()).WhereBelongsTo(user, "foo"),
		"no relation to": Query[*ebParent](t.Context()).WhereBelongsTo(user),
		"empty":          Query[*ebParent](t.Context()).WhereBelongsTo([]*ebClose{}, "foo"),
		"empty default":  Query[*ebParent](t.Context()).WhereBelongsTo([]*ebClose{}),
		"attached kind":  Query[*ebParent](t.Context()).WhereAttachedTo(close1, "foo"),
	} {
		if q.Err() == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestHasMorphSQL(t *testing.T) {
	q := ebQuery(t)
	typ := ebP + `."morph_type"`
	id := ebP + `."morph_id"`
	b := q.Clone().HasMorph("morph", []string{"post"})
	wantSQL(t, b, `select * from `+ebP+` where ((`+typ+` = ? and exists (select * from "mp_posts" where `+id+` = "mp_posts"."id")))`)
	wantBindings(t, b, "post")

	b = q.Clone().WhereHasMorph("morph", []string{"post", "video"}, func(b *query.Builder, alias string) {
		b.Where("title", alias)
	})
	wantSQL(t, b, `select * from `+ebP+` where ((`+typ+` = ? and exists (select * from "mp_posts" where `+id+` = "mp_posts"."id" and "title" = ?)) or (`+typ+` = ? and exists (select * from "mp_videos" where `+id+` = "mp_videos"."id" and "title" = ?)))`)
	wantBindings(t, b, "post", "post", "video", "video")

	b = q.Clone().Where("a", 1).OrWhereHasMorph("morph", []string{"post"}, map[string]any{
		"post": func(q *Q[*mpPost]) { q.Where("title", "x") },
	})
	wantSQL(t, b, `select * from `+ebP+` where "a" = ? or ((`+typ+` = ? and exists (select * from "mp_posts" where `+id+` = "mp_posts"."id" and "title" = ?)))`)

	b = q.Clone().HasMorphCount("morph", []string{"post"}, ">", 1)
	wantSQL(t, b, `select * from `+ebP+` where ((`+typ+` = ? and (select count(*) from "mp_posts" where `+id+` = "mp_posts"."id") > 1))`)

	b = q.Clone().DoesntHaveMorph("morph", []string{"post"})
	wantSQL(t, b, `select * from `+ebP+` where ((`+typ+` = ? and not exists (select * from "mp_posts" where `+id+` = "mp_posts"."id")))`)
	b = q.Clone().Where("a", 1).OrDoesntHaveMorph("morph", []string{"post"})
	wantSQL(t, b, `select * from `+ebP+` where "a" = ? or ((`+typ+` = ? and not exists (select * from "mp_posts" where `+id+` = "mp_posts"."id")))`)
	b = q.Clone().Where("a", 1).OrHasMorph("morph", []string{"post"})
	wantSQL(t, b, `select * from `+ebP+` where "a" = ? or ((`+typ+` = ? and exists (select * from "mp_posts" where `+id+` = "mp_posts"."id")))`)

	b = q.Clone().WhereDoesntHaveMorph("morph", []string{"video"}, MorphTypes{Constrain: map[string]any{
		"video": func(q *Q[*mpVideo]) { q.Where("title", "v") },
	}})
	wantSQL(t, b, `select * from `+ebP+` where ((`+typ+` = ? and not exists (select * from "mp_videos" where `+id+` = "mp_videos"."id" and "title" = ?)))`)
	b = q.Clone().Where("a", 1).OrWhereDoesntHaveMorph("morph", []string{"video"}, func(b *query.Builder) { b.Where("title", "v") })
	wantSQL(t, b, `select * from `+ebP+` where "a" = ? or ((`+typ+` = ? and not exists (select * from "mp_videos" where `+id+` = "mp_videos"."id" and "title" = ?)))`)

	b = q.Clone().WhereHasMorphCount("morph", []string{"post"}, func(b *query.Builder) { b.Where("x", 1) }, "=", 0)
	wantSQL(t, b, `select * from `+ebP+` where ((`+typ+` = ? and (select count(*) from "mp_posts" where `+id+` = "mp_posts"."id" and "x" = ?) = 0))`)

	b = q.Clone().WhereMorphRelation("morph", []string{"post"}, "title", "x")
	wantSQL(t, b, `select * from `+ebP+` where ((`+typ+` = ? and exists (select * from "mp_posts" where `+id+` = "mp_posts"."id" and "title" = ?)))`)
	b = q.Clone().Where("a", 1).OrWhereMorphRelation("morph", []string{"post"}, "title", "x")
	wantSQL(t, b, `select * from `+ebP+` where "a" = ? or ((`+typ+` = ? and exists (select * from "mp_posts" where `+id+` = "mp_posts"."id" and "title" = ?)))`)
	b = q.Clone().WhereMorphDoesntHaveRelation("morph", []string{"post"}, "title", "x")
	wantSQL(t, b, `select * from `+ebP+` where ((`+typ+` = ? and not exists (select * from "mp_posts" where `+id+` = "mp_posts"."id" and "title" = ?)))`)
	b = q.Clone().Where("a", 1).OrWhereMorphDoesntHaveRelation("morph", []string{"post"}, "title", "x")
	wantSQL(t, b, `select * from `+ebP+` where "a" = ? or ((`+typ+` = ? and not exists (select * from "mp_posts" where `+id+` = "mp_posts"."id" and "title" = ?)))`)

	// "*" is every registered type; a "doesn't have" check also keeps
	// the models with no type.
	all := sqlOf(t, q.Clone().DoesntHaveMorph("morph", []string{"*"}))
	if !strings.HasSuffix(all, " or "+typ+" is null)") || strings.Count(all, "not exists") != len(MorphAliases()) {
		t.Fatalf("all types: %s", all)
	}
	// Has on a morphTo relation is HasMorph on every type.
	if a, b := sqlOf(t, q.Clone().Has("morph")), sqlOf(t, q.Clone().HasMorph("morph", []string{"*"})); a != b {
		t.Fatalf("has %s\nhasMorph %s", a, b)
	}
	// Nested paths go through each type; every type must have the
	// nested relation (MpUser has no comments).
	var nf *RelationNotFoundError
	if err := q.Clone().Has("morph.comments").Err(); !errors.As(err, &nf) || nf.Relation != "comments" {
		t.Fatalf("nested on every type: %v", err)
	}
	nested := sqlOf(t, qHasMorph(q.Clone(), "morph", []string{"post", "video"}, hasSpec{op: ">=", count: 1, nested: "comments", innerOp: ">=", innerCount: 1}, "and"))
	if !strings.Contains(nested, `(`+typ+` = ? and exists (select * from "mp_posts" where `+id+` = "mp_posts"."id" and exists (select * from "mp_comments" where "mp_posts"."id" = "mp_comments"."commentable_id" and "mp_comments"."commentable_type" = ?)))`) {
		t.Fatalf("nested: %s", nested)
	}
	if err := q.Clone().Has("morph.nope").Err(); err == nil {
		t.Fatal("a type without the nested relation")
	}

	// No types.
	saved := morphByAlias
	morphMu.Lock()
	morphByAlias = map[string]morphModel{}
	morphMu.Unlock()
	b = q.Clone().HasMorph("morph", []string{"*"})
	c := q.Clone().Where("a", 1).OrHasMorph("morph", []string{"*"})
	morphMu.Lock()
	morphByAlias = saved
	morphMu.Unlock()
	wantSQL(t, b, `select * from `+ebP+` where 0 >= ?`)
	wantBindings(t, b, 1)
	wantSQL(t, c, `select * from `+ebP+` where "a" = ? or 0 >= ?`)

	var unknown *UnknownMorphTypeError
	if err := q.Clone().HasMorph("morph", []string{"nope"}).Err(); !errors.As(err, &unknown) {
		t.Fatalf("unknown type: %v", err)
	}
	if err := q.Clone().HasMorph("foo", []string{"post"}).Err(); err == nil {
		t.Fatal("not a morphTo relation")
	}
	if err := q.Clone().HasMorph("nope", []string{"post"}).Err(); err == nil {
		t.Fatal("unknown relation")
	}
	if err := q.Clone().WhereHasMorph("morph", []string{"post"}, func(q *Q[*mpVideo]) {}).Err(); err == nil {
		t.Fatal("wrong constraint type")
	}
}

func TestWhereMorphedToSQL(t *testing.T) {
	q := ebQuery(t)
	typ := ebP + `."morph_type"`
	id := ebP + `."morph_id"`
	post := &mpPost{IDModel: IDModel{ID: 1}}
	b := q.Clone().WhereMorphedTo("morph", post)
	wantSQL(t, b, `select * from `+ebP+` where ((`+typ+` = ? and `+id+` in (?)))`)
	wantBindings(t, b, "post", int64(1))

	b = q.Clone().WhereMorphedTo(ebParentMorph, []*mpPost{post, {IDModel: IDModel{ID: 2}}})
	wantSQL(t, b, `select * from `+ebP+` where ((`+typ+` = ? and `+id+` in (?, ?)))`)

	video := &mpVideo{IDModel: IDModel{ID: 5}}
	b = q.Clone().WhereMorphedTo("morph", []any{post, video, &mpPost{IDModel: IDModel{ID: 2}}})
	wantSQL(t, b, `select * from `+ebP+` where ((`+typ+` = ? and `+id+` in (?, ?)) or (`+typ+` = ? and `+id+` in (?)))`)
	wantBindings(t, b, "post", int64(1), int64(2), "video", int64(5))

	wantSQL(t, q.Clone().WhereMorphedTo("morph", nil), `select * from `+ebP+` where `+typ+` is null`)
	wantSQL(t, q.Clone().Where("bar", "baz").OrWhereMorphedTo("morph", nil), `select * from `+ebP+` where "bar" = ? or `+typ+` is null`)
	wantSQL(t, q.Clone().WhereMorphedTo("morph", "post"), `select * from `+ebP+` where `+typ+` = ?`)
	wantSQL(t, q.Clone().Where("bar", "baz").OrWhereMorphedTo("morph", "post"), `select * from `+ebP+` where "bar" = ? or `+typ+` = ?`)
	wantSQL(t, q.Clone().Where("bar", "baz").OrWhereMorphedTo("morph", post),
		`select * from `+ebP+` where "bar" = ? or ((`+typ+` = ? and `+id+` in (?)))`)

	// SQLite compiles the null-safe comparison as "is".
	wantSQL(t, q.Clone().WhereNotMorphedTo("morph", post), `select * from `+ebP+` where not ((`+typ+` is ? and `+id+` in (?)))`)
	wantSQL(t, q.Clone().WhereNotMorphedTo("morph", "post"), `select * from `+ebP+` where not (`+typ+` is ?)`)
	wantSQL(t, q.Clone().Where("bar", "baz").OrWhereNotMorphedTo("morph", post),
		`select * from `+ebP+` where "bar" = ? or not ((`+typ+` is ? and `+id+` in (?)))`)
	wantSQL(t, q.Clone().Where("bar", "baz").OrWhereNotMorphedTo("morph", "post"),
		`select * from `+ebP+` where "bar" = ? or not (`+typ+` is ?)`)

	var violation *ClassMorphViolationError
	if err := q.Clone().WhereMorphedTo("morph", ebClose{}).Err(); !errors.As(err, &violation) {
		t.Fatalf("unregistered type: %v", err)
	}
	for name, b := range map[string]*Q[*ebParent]{
		"not nil":     q.Clone().WhereNotMorphedTo("morph", nil),
		"empty":       q.Clone().WhereMorphedTo("morph", []any{}),
		"empty typed": q.Clone().WhereMorphedTo("morph", []*mpPost{}),
		"not morphTo": q.Clone().WhereMorphedTo("foo", "post"),
		"unknown":     q.Clone().WhereMorphedTo("nope", "post"),
	} {
		if b.Err() == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestExistenceKindsSQL(t *testing.T) {
	setup(t)
	ctx := t.Context()
	// hasOne/hasMany, morphOne/morphMany, morphToMany, morphedByMany.
	wantSQL(t, Query[*rlUser](ctx).Has("profile"), `select * from "rl_users" where exists (select * from "rl_profiles" where "rl_users"."id" = "rl_profiles"."user_id")`)
	wantSQL(t, Query[*mpPost](ctx).Has("comments"), `select * from "mp_posts" where exists (select * from "mp_comments" where "mp_posts"."id" = "mp_comments"."commentable_id" and "mp_comments"."commentable_type" = ?)`)
	wantSQL(t, Query[*mpPost](ctx).Has("image"), `select * from "mp_posts" where exists (select * from "mp_images" where "mp_posts"."id" = "mp_images"."imageable_id" and "mp_images"."imageable_type" = ?)`)
	wantSQL(t, Query[*mpPost](ctx).Has("tags"), `select * from "mp_posts" where exists (select * from "mp_tags" inner join "taggables" on "mp_tags"."id" = "taggables"."mp_tag_id" where "mp_posts"."id" = "taggables"."taggable_id" and "taggables"."taggable_type" = ?)`)
	b := Query[*mpTag](ctx).Has("videos")
	wantSQL(t, b, `select * from "mp_tags" where exists (select * from "mp_videos" inner join "taggables" on "mp_videos"."id" = "taggables"."taggable_id" where "mp_tags"."id" = "taggables"."mp_tag_id" and "taggables"."taggable_type" = ?)`)
	wantBindings(t, b, "video")
	// A pivot constraint in a belongsToMany existence query.
	wantSQL(t, Query[*pvUser](ctx).WhereHas("roles", func(q *Q[*pvRole]) { q.WherePivot("expires", "x") }),
		`select * from "pv_users" where exists (select * from "pv_roles" inner join "pv_role_pv_user" on "pv_roles"."id" = "pv_role_pv_user"."pv_role_id" where "pv_users"."id" = "pv_role_pv_user"."pv_user_id" and "pv_role_pv_user"."expires" = ?)`)

	// Through relations, with the intermediate model's soft deletes.
	wantSQL(t, Query[*thCountry](ctx).Has("posts"), `select * from "th_countries" where exists (select * from "th_posts" inner join "th_users" on "th_users"."id" = "th_posts"."user_id" where "th_countries"."id" = "th_users"."country_id" and "th_users"."deleted_at" is null)`)
	wantSQL(t, Query[*thCountry](ctx).WhereHas("posts", func(q *Q[*thPost]) { q.WithTrashedParents() }),
		`select * from "th_countries" where exists (select * from "th_posts" inner join "th_users" on "th_users"."id" = "th_posts"."user_id" where "th_countries"."id" = "th_users"."country_id")`)

	// One of many joins its aggregate without the parent constraint.
	wantSQL(t, Query[*thUser](ctx).Has("latestLogin"), `select * from "th_users" where exists (select * from "th_logins" inner join (select max("th_logins"."id") as "id_aggregate", "th_logins"."user_id" from "th_logins" group by "th_logins"."user_id") as "latestLogin" on "latestLogin"."id_aggregate" = "th_logins"."id" and "latestLogin"."user_id" = "th_logins"."user_id" where "th_users"."id" = "th_logins"."user_id") and "th_users"."deleted_at" is null`)
	wantSQL(t, Query[*mpPost](ctx).Has(mpLatestComment), `select * from "mp_posts" where exists (select * from "mp_comments" inner join (select max("mp_comments"."id") as "id_aggregate", "mp_comments"."commentable_id", "mp_comments"."commentable_type" from "mp_comments" group by "mp_comments"."commentable_id", "mp_comments"."commentable_type") as "latestComment" on "latestComment"."id_aggregate" = "mp_comments"."id" and "latestComment"."commentable_id" = "mp_comments"."commentable_id" and "latestComment"."commentable_type" = "mp_comments"."commentable_type" where "mp_posts"."id" = "mp_comments"."commentable_id" and "mp_comments"."commentable_type" = ?)`)
}

var mpLatestComment = &Relation[*mpPost, *mpComment]{Name: "latestComment", Kind: MorphOne, MorphName: "commentable", OfMany: "max",
	One: func(*mpPost) **mpComment { return new(*mpComment) }}

func TestExistenceErrors(t *testing.T) {
	q := ebQuery(t)
	var nf *RelationNotFoundError
	if err := q.Clone().Has("nope").Err(); !errors.As(err, &nf) || nf.Relation != "nope" {
		t.Fatalf("unknown: %v", err)
	}
	if err := q.Clone().Has("foo.nope").Err(); !errors.As(err, &nf) || nf.Relation != "nope" {
		t.Fatalf("unknown nested: %v", err)
	}
	if err := q.Clone().Has(3).Err(); err == nil {
		t.Fatal("bad relation")
	}
	if err := q.Clone().WhereHas("foo", func(q *Q[*ebFar]) {}).Err(); err == nil || !strings.Contains(err.Error(), "func(*strata.Q[EloquentBuilderTestModelCloseRelatedStub])") {
		t.Fatalf("wrong constraint: %v", err)
	}
	if err := q.Clone().WhereHas("foo", nil, 3).Err(); err == nil {
		t.Fatal("bad chained constraint")
	}
	unresolved := &Relation[*ebParent, *unregistered]{Name: "x", Kind: HasMany, Many: func(*ebParent) *[]*unregistered { return nil }}
	if err := q.Clone().Has(unresolved).Err(); err == nil {
		t.Fatal("unresolvable relation")
	}
	// A failed query stays failed.
	failed := q.Clone().Has("nope")
	first := failed.Err()
	failed.Has("foo").HasMorph("morph", []string{"post"}).WhereMorphedTo("morph", "post").WhereBelongsTo(&ebClose{}).WhereAttachedTo(&ebFar{})
	if !errors.Is(failed.Err(), first) {
		t.Fatal("error replaced")
	}
	// morphParts of a relation that is not morphTo.
	if _, _, _, err := ebParentFoo.morphParts(); err == nil {
		t.Fatal("morphParts of belongsTo")
	}
	if ebParentFoo.morphValue(&ebParent{}) != nil {
		t.Fatal("morphValue of belongsTo")
	}
	if _, err := ebParentMorph.aggregateQuery(nil, parentRef{}, "*", "count", nil); err == nil {
		t.Fatal("aggregate of morphTo")
	}
	if c, err := ebParentMorph.eagerConstraint(MorphTypes{}); err != nil || c == nil {
		t.Fatalf("eagerConstraint of morphTo: %v %v", c, err)
	}
	if c := morphConstraint((*MorphTypes)(nil), "post"); c != nil {
		t.Fatal("nil MorphTypes")
	}
	if c := morphConstraint(&MorphTypes{Constrain: map[string]any{"post": 1}}, "post"); c != 1 {
		t.Fatal("MorphTypes pointer")
	}
	if c := morphConstraint(chain{map[string]any{"post": 1}}, "post"); len(c.(chain)) != 1 || c.(chain)[0] != 1 {
		t.Fatal("chain")
	}
	if _, ok := modelsOf[*ebClose]((*ebClose)(nil)); !ok {
		t.Fatal("nil pointer")
	}
	if ms, _ := modelsOf[*ebClose]([]*ebClose{nil, {}}); len(ms) != 1 {
		t.Fatal("nil in slice")
	}
}

func TestThroughSelfRelationSQL(t *testing.T) {
	setup(t)
	ctx := t.Context()
	// Posts of the same user: the parent query is on R's table.
	siblings := &Relation[*thPost, *thPost]{Name: "siblings", Kind: HasManyThrough, Through: ThroughOf[*thUser](),
		LocalKey: "user_id", FirstKey: "id", SecondKey: "user_id", SecondLocalKey: "id",
		Many: func(*thPost) *[]*thPost { return new([]*thPost) }}
	wantSQL(t, Query[*thPost](ctx).Has(siblings),
		`select * from "th_posts" where exists (select * from "th_posts" as "self_alias_hash" inner join "th_users" on "th_users"."id" = "self_alias_hash"."user_id" where "th_users"."deleted_at" is null and "th_posts"."user_id" = "th_users"."id")`)
	// Posts of the users of the same country: the parent query is on the
	// intermediate table.
	compatriots := &Relation[*thUser, *thPost]{Name: "compatriotPosts", Kind: HasManyThrough, Through: ThroughOf[*thUser](),
		LocalKey: "country_id", FirstKey: "country_id", SecondKey: "user_id", SecondLocalKey: "id",
		Many: func(*thUser) *[]*thPost { return new([]*thPost) }}
	wantSQL(t, Query[*thUser](ctx).Has(compatriots),
		`select * from "th_users" where exists (select * from "th_posts" inner join "th_users" as "self_alias_hash" on "self_alias_hash"."id" = "th_posts"."user_id" where "self_alias_hash"."deleted_at" is null and "th_users"."country_id" = "self_alias_hash"."country_id") and "th_users"."deleted_at" is null`)
	wantSQL(t, Query[*thUser](ctx).WithCount(compatriots),
		`select "th_users".*, (select count(*) from "th_posts" inner join "th_users" as "self_alias_hash" on "self_alias_hash"."id" = "th_posts"."user_id" where "self_alias_hash"."deleted_at" is null and "th_users"."country_id" = "self_alias_hash"."country_id") as "compatriot_posts_count" from "th_users" where "th_users"."deleted_at" is null`)
	// The intermediate model without soft deletes.
	authors := &Relation[*thComment, *thComment]{Name: "x", Kind: HasManyThrough, Through: ThroughOf[*thPost](),
		LocalKey: "post_id", FirstKey: "id", SecondKey: "post_id", SecondLocalKey: "id",
		Many: func(*thComment) *[]*thComment { return new([]*thComment) }}
	wantSQL(t, Query[*thComment](ctx).Has(authors),
		`select * from "th_comments" where exists (select * from "th_comments" as "self_alias_hash" inner join "th_posts" on "th_posts"."id" = "self_alias_hash"."post_id" where "th_comments"."post_id" = "th_posts"."id")`)
	viaPosts := &Relation[*thPost, *thComment]{Name: "y", Kind: HasManyThrough, Through: ThroughOf[*thPost](),
		LocalKey: "user_id", FirstKey: "user_id", SecondKey: "post_id", SecondLocalKey: "id",
		Many: func(*thPost) *[]*thComment { return new([]*thComment) }}
	wantSQL(t, Query[*thPost](ctx).Has(viaPosts),
		`select * from "th_posts" where exists (select * from "th_comments" inner join "th_posts" as "self_alias_hash" on "self_alias_hash"."id" = "th_comments"."post_id" where "th_posts"."user_id" = "self_alias_hash"."user_id")`)
}

func TestExistenceHelpers(t *testing.T) {
	p := parentRef{from: "a", table: "a"}
	if p.qualify("b.c") != "b.c" || p.qualify("c") != "a.c" {
		t.Fatal("qualify")
	}
	q := ebQuery(t)
	sub := q.Clone().Apply(FromSub(Query[*ebParent](t.Context()), "eloquent_builder_test_model_parent_stubs"))
	if qFromName(sub) != "eloquent_builder_test_model_parent_stubs" {
		t.Fatalf("from of a subquery %q", qFromName(sub))
	}
	if s, isExpr := columnText(q.b.Grammar(), aggregateColumn{fn: "max", column: "a", alias: "b"}); !isExpr || s == "" {
		t.Fatal("grammar expression")
	}
}
