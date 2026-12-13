package tinker_test

import (
	"bytes"
	"context"

	"strings"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/console/tinker"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/katana/expr"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/testing"
)

func lookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

// newApp boots an application with an in-memory SQLite database holding
// a users table, the array cache store and one route.
func newApp(t *stdtesting.T, opts ...testing.Option) *testing.App {
	t.Helper()
	app := testing.NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).
			WithEnvLookup(lookup(map[string]string{
				"APP_NAME": "Demo", "DB_DATABASE": ":memory:", "CACHE_STORE": "array",
			})).
			WithRouting(func(r *routing.Router) {
				r.Get("/users", func(c *http.Ctx) error { return c.String(200, "ok") }).As("users.index")
			})
	}, opts...)
	conn, err := app.DB().Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, q := range []string{
		"create table users (id integer primary key autoincrement, name varchar(50) not null, email varchar(100), active boolean not null default 1)",
		"insert into users (name, email, active) values ('Ada', 'ada@example.com', 1), ('Grace', 'grace@example.com', 1), ('Linus', null, 0)",
	} {
		if err := conn.Statement(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return app
}

// script runs tinker with stdin as its input and returns the output and
// the exit code.
func script(t *stdtesting.T, app *testing.App, stdin string, args ...string) (string, int) {
	t.Helper()
	var out bytes.Buffer
	code := app.RunWith(app.Context(), append([]string{"tinker", "--no-ansi"}, args...), strings.NewReader(stdin), &out, &out)
	return out.String(), code
}

func TestExecute(t *stdtesting.T) {
	app := newApp(t)
	tests := []struct {
		expr string
		want []string
	}{
		{"1 + 2", []string{"3"}},
		{`upper("ok")`, []string{"OK"}},
		{`config("app.name")`, []string{"Demo"}},
		{`config("missing.key", "fallback")`, []string{"fallback"}},
		{`config("missing.key")`, []string{"null"}},
		{`app_name()`, []string{"Demo"}},
		{`environment()`, []string{"testing"}},
		{`env_is("testing")`, []string{"true"}},
		{`env_is("local", "prod*")`, []string{"false"}},
		{`version() == "" ? "none" : "set"`, []string{"set"}},
		{`count("users")`, []string{"3"}},
		{`count("users", {"active": true})`, []string{"2"}},
		{`count([1, 2])`, []string{"2"}},
		{`find("users", 2).name`, []string{"Grace"}},
		{`find("users", 99)`, []string{"null"}},
		{`first("users", {"name": "Linus"}).email ?? "none"`, []string{"none"}},
		{`first("users").name`, []string{"Ada"}},
		{`sql_one("select name from users where id = ?", 3).name`, []string{"Linus"}},
		{`sql_one("select name from users where id = ?", 30)`, []string{"null"}},
		{`exec("update users set active = ? where id = ?", 1, 3)`, []string{"1"}},
		{`tables()`, []string{"[", `  "users"`, "]"}},
		{`db("sqlite") ? count(db("sqlite"), "users") : 0`, []string{"3"}},
		{`use()`, []string{"sqlite"}},
		{`use(db("sqlite"))`, []string{"sqlite"}},
		{`{"a": 1, "b": [true, nil]}`, []string{"{", `  "a": 1,`, `  "b": [`, "    true,", "    null", "  ]", "}"}},
		{`find("users", 1)`, []string{"{", `  "id": 1,`, `  "name": "Ada",`, `  "email": "ada@example.com",`, `  "active": 1`, "}"}},
	}
	for _, tt := range tests {
		t.Run(tt.expr, func(t *stdtesting.T) {
			app.Command("tinker", "-e", tt.expr).ExpectsOutput(tt.want...).AssertSuccessful()
		})
	}
}

func TestExecuteTable(t *stdtesting.T) {
	app := newApp(t)
	app.Command("tinker", "--execute", `sql("select id, name from users order by id")`).
		ExpectsTable([]string{"id", "name"}, [][]string{{"1", "Ada"}, {"2", "Grace"}, {"3", "Linus"}}).
		AssertSuccessful()
	app.Command("tinker", "-e", `rows("users", {"active": false})`).
		ExpectsTable([]string{"id", "name", "email", "active"}, [][]string{{"3", "Linus", "null", "0"}})
	app.Command("tinker", "-e", `rows("users", {}, 1)`).
		ExpectsTable([]string{"id", "name", "email", "active"}, [][]string{{"1", "Ada", "ada@example.com", "1"}})
	app.Command("tinker", "-e", `rows("users", nil, 0)`).ExpectsOutputToContain("Linus")
	app.Command("tinker", "-e", `routes()`).ExpectsOutputToContain("| GET|HEAD | /users          | users.index ")
	app.Command("tinker", "-e", `columns("users")`).ExpectsOutputToContain("auto_increment").ExpectsOutputToContain("email")
	app.Command("tinker", "-e", `[{"b": 1, "a": "x"}]`).ExpectsTable([]string{"a", "b"}, [][]string{{"x", "1"}})
}

func TestExecuteErrors(t *stdtesting.T) {
	app := newApp(t)
	for _, src := range []string{
		"1 +", "missing", "nope()", `sql("select * from missing_table")`, `find("users")`,
		`rows("users", 5)`, `rows("users", {}, -1)`, `db("nope")`, `sql(1)`, `count("missing_table")`,
		`config()`, `app_name(1)`, `env_is()`, `version(1)`, `environment(1)`, `use(1, 2)`, `use("nope")`,
		`sql()`, `rows()`, `rows(5)`, `rows("users", {}, 1, 2)`, `first("users", {}, 1)`, `first("users", 5)`,
		`count("users", {}, 1)`, `count("users", 5)`, `tables(1)`, `columns()`, `routes(1)`,
		`cache_get()`, `cache_put("k")`, `cache_put("k", 1, 0)`, `cache_forget()`, `db()`,
	} {
		t.Run(src, func(t *stdtesting.T) {
			app.Command("tinker", "-e", src).ExpectsOutputToContain("Error:").AssertExitCode(1)
		})
	}
}

func TestCache(t *stdtesting.T) {
	app := newApp(t)
	out, code := script(t, app, `cache_put("greeting", {"text": "hi"})
cache_get("greeting").text
cache_put("n", 5, 60)
cache_get("n") + 1
cache_forget("n")
cache_get("n")
`)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	for _, want := range []string{"true\nhi\ntrue\n6\ntrue\nnull\n"} {
		if out != want {
			t.Fatalf("output %q, want %q", out, want)
		}
	}
}

func TestScript(t *stdtesting.T) {
	app := newApp(t)
	out, code := script(t, app, `# a comment
total = count("users")
total * 2
_ + 1
names = [
  "a",
  "b"
]
join(names, \
  "-")
$x = 'it\'s'
`)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	want := "3\n6\n7\n[\n  \"a\",\n  \"b\"\n]\na-b\nit's\n"
	if out != want {
		t.Fatalf("output %q, want %q", out, want)
	}
}

func TestScriptFailureExitCode(t *stdtesting.T) {
	app := newApp(t)
	out, code := script(t, app, "1 +\n2 + 2\nexit\n3 + 3\n")
	if code != 1 {
		t.Fatalf("exit %d, want 1:\n%s", code, out)
	}
	if !strings.Contains(out, "Error:") || !strings.Contains(out, "4") || strings.Contains(out, "6") {
		t.Fatalf("output:\n%s", out)
	}
}

func TestDatabaseOption(t *stdtesting.T) {
	app := newApp(t)
	app.Command("tinker", "--database=sqlite", "-e", "use()").ExpectsOutput("sqlite").AssertSuccessful()
	app.Command("tinker", "--database=nope", "-e", "1").ExpectsOutputToContain("Error:").AssertExitCode(1)
}

func TestProductionGuard(t *stdtesting.T) {
	app := newApp(t, testing.Environment("production"))
	app.Command("tinker", "-e", "1 + 1").
		ExpectsConfirmation("Are you sure you want to run this command?", false).
		DoesntExpectOutput("2").
		AssertExitCode(1)
	app.Command("tinker", "-e", "1 + 1").
		ExpectsConfirmation("Are you sure you want to run this command?", true).
		ExpectsOutput("2").
		ExpectsOutputToContain("full access to the production database").
		AssertSuccessful()
	app.Command("tinker", "--force", "-e", "1 + 1").ExpectsOutput("2").AssertSuccessful()

	out, code := script(t, app, "1 + 1\n")
	if code != 1 || !strings.Contains(out, "--force") {
		t.Fatalf("script without --force: exit %d:\n%s", code, out)
	}
	out, code = script(t, app, "1 + 1\n", "--force")
	if code != 0 || !strings.Contains(out, "2") {
		t.Fatalf("script with --force: exit %d:\n%s", code, out)
	}
}

func TestCustomFunctions(t *stdtesting.T) {
	app := newApp(t)
	greet, err := expr.FuncOf(func(name string) string { return "Hello, " + name })
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Console().Register(tinker.Command(app.App,
		tinker.WithFunc("greet", greet, "greet(name): a greeting"),
		tinker.WithFuncs(map[string]expr.Func{
			"answer": func(context.Context, []any) (any, error) { return 42, nil },
		}),
		tinker.WithFunc("version", func(context.Context, []any) (any, error) { return "custom", nil }, "version(): replaced"),
	)); err != nil {
		t.Fatal(err)
	}
	app.Command("tinker", "-e", `greet("Ada") ~ ""`).ExpectsOutputToContain("Error:")
	app.Command("tinker", "-e", `greet("Ada") + "!"`).ExpectsOutput("Hello, Ada!").AssertSuccessful()
	app.Command("tinker", "-e", `answer()`).ExpectsOutput("42")
	app.Command("tinker", "-e", `version()`).ExpectsOutput("custom")
	app.Command("tinker", "-e", ":help").
		ExpectsOutputToContain("greet(name): a greeting").
		ExpectsOutputToContain("answer(…)").
		ExpectsOutputToContain("version(): replaced").
		DoesntExpectOutputToContain("the framework version")
	app.Command("tinker", "-e", ":funcs").ExpectsOutputToContain("answer, app_name")
}
