package query

import "testing"

// BenchmarkCompileSimpleSelect compiles select * from "users" where "id" = ?
// (target: under 1µs).
func BenchmarkCompileSimpleSelect(b *testing.B) {
	q := pg().From("users").Where("id", 1)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := q.ToSQL(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkBuildAndCompileSimpleSelect includes building the query.
func BenchmarkBuildAndCompileSimpleSelect(b *testing.B) {
	conn := newFake("")
	b.ReportAllocs()
	for b.Loop() {
		q := NewBuilder(conn, PostgresGrammar{}, BaseProcessor{}).From("users").Where("id", 1)
		if _, err := q.ToSQL(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkCompileComplex compiles a query with joins, nested and
// subquery wheres, grouping, a union, ordering and paging.
func BenchmarkCompileComplex(b *testing.B) {
	q := pg().Select("users.id", "users.email", "count(posts.id) as posts_count").
		From("users").
		LeftJoin("posts", func(j *JoinClause) {
			j.On("posts.user_id", "=", "users.id").Where("posts.published", true)
		}).
		Where("users.active", true).
		Where(func(q *Builder) {
			q.Where("users.votes", ">", 100).OrWhere("users.name", "like", "%admin%")
		}).
		WhereIn("users.role", []string{"editor", "author", "admin"}).
		WhereExists(func(q *Builder) {
			q.SelectRaw("1").From("logins").WhereColumn("logins.user_id", "users.id").WhereDate("logins.at", ">", "2024-01-01")
		}).
		WhereNotNull("users.email_verified_at").
		WhereJSONContains("users.options->tags", []string{"go"}).
		GroupBy("users.id", "users.email").
		Having("posts_count", ">", 3).
		OrderByDesc("posts_count").
		Limit(20).Offset(40)
	q.Union(pg().Select("id", "email", Raw("0")).From("archived_users").Where("restored", true))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := q.ToSQL(); err != nil {
			b.Fatal(err)
		}
	}
}
