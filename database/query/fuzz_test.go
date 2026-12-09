package query

import (
	"strings"
	"testing"
)

// placeholders counts the "?" parameters outside quoted identifiers and
// string literals; a "??" pair is an escaped operator, not a parameter.
func placeholders(sql string) int {
	n := 0
	var quote byte
	for i := 0; i < len(sql); i++ {
		ch := sql[i]
		switch {
		case quote != 0:
			if ch == quote {
				if i+1 < len(sql) && sql[i+1] == quote {
					i++
					continue
				}
				quote = 0
			}
		case ch == '"' || ch == '\'':
			quote = ch
		case ch == '?':
			if i+1 < len(sql) && sql[i+1] == '?' {
				i++
				continue
			}
			n++
		}
	}
	return n
}

// FuzzCompile builds queries from arbitrary identifiers, operators and
// values. Compiling must never panic or change the query, and a query
// that compiles must have one placeholder per binding, so no input can
// smuggle in or swallow a parameter.
func FuzzCompile(f *testing.F) {
	f.Add("users", "email", "=", "foo", "name")
	f.Add("public.users as u", "u.id", ">", "1", "u.created_at")
	f.Add(`we"ird`, `col"umn`, "like", "%x%", `a"b`)
	f.Add("t", "data->a->b", "=", "x'y", "data->c[0]")
	f.Add("t", "a?b", "?|", "?", "c??d")
	f.Add("", "", "", "", "")
	f.Fuzz(func(t *testing.T, table, column, op, value, other string) {
		for _, b := range []*Builder{base(), pg(), base("p_")} {
			q := b.Select(column, other+" as x").From(table).
				Where(column, op, value).
				OrWhere(func(q *Builder) { q.WhereIn(other, []any{value, op}).WhereNull(column) }).
				WhereColumn(column, other).
				WhereBetween(other, []any{value, op}).
				Join(other, column, "=", other).
				GroupBy(column).
				Having(other, ">", value).
				OrderBy(column, "desc").
				Limit(len(value))
			sql, err := q.ToSQL()
			if err != nil {
				continue
			}
			if again, _ := q.ToSQL(); again != sql {
				t.Fatalf("compiling twice differs:\n%s\n%s", sql, again)
			}
			if got, want := placeholders(sql), len(q.Bindings()); got != want {
				t.Fatalf("%d placeholders for %d bindings in %s", got, want, sql)
			}
			if _, err := q.ToRawSQL(); err != nil && !strings.Contains(err.Error(), "escape") && !strings.Contains(err.Error(), "UTF-8") {
				t.Fatalf("ToRawSQL: %v", err)
			}
			_, _ = q.Clone().Where(other, value).ToSQL()
		}
	})
}
