package database

import (
	"context"
	"testing"
)

func TestPlaceholders(t *testing.T) {
	cases := map[string]string{
		"select 1":                              "select 1",
		"select * from t where a = ? and b = ?": "select * from t where a = $1 and b = $2",
		"select '?', \"a?\" from t where x = ?": "select '?', \"a?\" from t where x = $1",
		"select 'it''s ?' , ?":                  "select 'it''s ?' , $1",
		"select E'\\'?' , ?":                    "select E'\\'?' , $1",
		"select data ?? 'key', ?":               "select data ? 'key', $1",
		"select ? -- what?\n, ?":                "select $1 -- what?\n, $2",
		"select ? /* ? */ , ?":                  "select $1 /* ? */ , $2",
		"select $$ ? $$, $tag$ ? $tag$, ?":      "select $$ ? $$, $tag$ ? $tag$, $1",
		"select a$1 ?":                          "select a$1 $1",
		"select $1x ?":                          "select $1x $1",
		"select 'open ?":                        "select 'open ?",
		"select ? -- eof?":                      "select $1 -- eof?",
		"select ? /* open ?":                    "select $1 /* open ?",
		"select $q$ open ?":                     "select $q$ open ?",
		"select $ ?":                            "select $ $1",
	}
	for in, want := range cases {
		if got := Placeholders(in); got != want {
			t.Errorf("Placeholders(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

func BenchmarkSQLiteSelectOne(b *testing.B) {
	c := memoryConn(b)
	ctx := context.Background()
	if err := c.Insert(ctx, "insert into users (name, votes) values (?, ?)", "ada", 3); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := c.SelectOne(ctx, "select id, name, votes from users where id = ?", 1); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTransactionNoop(b *testing.B) {
	c := memoryConn(b)
	ctx := context.Background()
	noop := func(context.Context) error { return nil }
	b.ReportAllocs()
	for b.Loop() {
		if err := c.Transaction(ctx, noop); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPlaceholders(b *testing.B) {
	q := "select * from users where email = ? and active = ? and created_at > ? limit 10"
	b.ReportAllocs()
	for b.Loop() {
		_ = Placeholders(q)
	}
}

func TestRegisterPlaceholders(t *testing.T) {
	RegisterPlaceholders("custom", func(q string) string { return q + "!" })
	t.Cleanup(func() { RegisterPlaceholders("custom", nil) })
	if fn := placeholderRewriter("custom"); fn == nil || fn("a") != "a!" {
		t.Fatal("custom rewriter not registered")
	}
	if placeholderRewriter("pgsql") == nil || placeholderRewriter("mysql") != nil {
		t.Fatal("default rewriters wrong")
	}
	RegisterPlaceholders("custom", nil)
	if placeholderRewriter("custom") != nil {
		t.Fatal("nil did not unregister")
	}
}
