# Interactive console

<!-- go:prelude
func bootstrapApp() *foundation.Builder { return foundation.Configure() }
-->

`tinker` opens an interactive console on the booted application: you type an expression, it prints the value. It is the place to look at configuration, query the database, read the cache or list the routes without writing a throwaway command.

Go cannot evaluate Go code at run time, so the console does not run Go. Every line is an expression of the [template expression language](../basics/katana-runtime.md#expressions), the one runtime Katana templates use, with functions that reach into the application.

## Starting the console

```sh
go run ./cmd/app tinker
```

```text
Demo interactive console (Golara 1.4.0, local)
Expressions use the template expression language. Type :help for help, exit to quit.
> 1 + 2
3
> config("app.name")
Demo
> users = sql("select id, name, email from users where active = ?", true)
+----+-------+-------------------+
| id | name  | email             |
+----+-------+-------------------+
| 1  | Ada   | ada@example.com   |
| 2  | Grace | grace@example.com |
+----+-------+-------------------+
> count(users)
2
> users[0].email
ada@example.com
> find("users", 2)
{
  "id": 2,
  "name": "Grace",
  "email": "grace@example.com",
  "active": 1
}
> cache_put("greeting", "hello", 60)
true
> exit
```

Strings, numbers and booleans print as they are and `null` is printed for nil. A list of rows (maps whose values are all plain values) prints as a table; other lists and maps print as indented JSON.

An input continues on the next line while a bracket or a quote is open, or when the line ends with `\`. Errors are printed and the console keeps running. `exit`, `quit`, `:q` or Ctrl+D leave it.

## Editing and history

When both the standard input and the standard output are terminals, the console reads lines with its own line editor, in raw terminal mode (Linux, macOS, the BSDs and Windows; elsewhere the terminal's own line editing is used):

| Key | Action |
|---|---|
| Left, Right (Ctrl+B, Ctrl+F) | Move by a character |
| Ctrl+Left, Ctrl+Right (Alt+B, Alt+F) | Move by a word |
| Home, End (Ctrl+A, Ctrl+E) | Go to the start or the end of the line |
| Backspace, Delete | Delete the character before or under the cursor |
| Ctrl+U, Ctrl+K | Delete to the start or to the end of the line |
| Ctrl+W | Delete the word before the cursor |
| Up, Down (Ctrl+P, Ctrl+N) | Browse the history |
| Tab | Complete a function, variable or command name; a second Tab lists the choices |
| Ctrl+L | Clear the screen |
| Ctrl+C | Drop the current input, including the lines of an open bracket; the console keeps running |
| Ctrl+D | Leave, on an empty line; otherwise delete the character under the cursor |
| Enter | Submit the line |

Every line entered goes into the history, which is kept in `storage/framework/tinker_history`, one line per line of the file, and read again by the next session: the last 1000 distinct lines, a repeated line moving to the end. The editor edits one terminal row, so a line wider than the terminal is not redrawn correctly.

Options:

| Option | Meaning |
|---|---|
| `-e`, `--execute=EXPR` | Evaluate one expression, print it and exit (exit code 1 when it fails) |
| `--database=NAME` | The database connection the database functions use (default: the default connection) |
| `--force` | Run in production without asking |

## Variables

`name = expr` evaluates the expression and stores its value in a session variable (`$name = expr` works too). `_` is the last result. A variable cannot be named `_`, `true`, `false`, `nil`, `null`, `and`, `or`, `not`, `exit` or `quit`; `a == 1` is a comparison, not an assignment.

```text
> total = count("users")
3
> _ * 2
6
> :vars
total = 3
_ = 6
```

| Command | What it does |
|---|---|
| `:help` | Input forms, commands and every function with a one-line description |
| `:funcs` | The names of the console functions and of the template functions |
| `:vars` | The session variables and `_` |
| `:clear` | Forget the session variables and `_` |

## Functions

Besides the [template functions](../basics/katana-runtime.md#functions) (`upper`, `json`, `date`, `join`…), the console has these:

| Function | Result |
|---|---|
| `config(key, default?)` | A configuration value. Typed configuration structs come back as maps of their JSON fields |
| `app_name()`, `version()`, `environment()` | The application name, the framework version, the environment name |
| `env_is(patterns…)` | Whether the environment matches one of the patterns (`*` wildcards) |
| `sql(db?, query, args…)` | Runs a select; a list of rows |
| `sql_one(db?, query, args…)` | The first row of a select, or `null` |
| `exec(db?, statement, args…)` | Runs a statement; the number of affected rows |
| `rows(db?, table, where?, limit?)` | The rows of `table` matching `where`, a map of column to value; at most `limit` rows (100 by default, 0 for all) |
| `first(db?, table, where?)` | The first matching row, or `null` |
| `find(db?, table, id)` | The row whose `id` column is `id`, or `null` |
| `count(db?, table, where?)` | The number of matching rows. `count(list)` is still the length of a list |
| `tables(db?)` | The table names |
| `columns(db?, table)` | The columns of `table`: name, type, nullable, default, auto_increment |
| `db(name)` | A database connection, to pass as the first argument of the database functions |
| `use(name?)` | Makes `name` the connection of the rest of the session; `use()` returns the current one |
| `routes()` | The registered routes: method, URI, name, action |
| `cache_get(key)` | The value in the default cache store, or `null` |
| `cache_put(key, value, seconds?)` | Stores a value (forever without `seconds`) |
| `cache_forget(key)` | Removes a value; whether it existed |
| `models()` | The names of the registered Strata models |
| `model_find(model, id)` | The model whose primary key is `id`, serialized, or `null` |
| `model_rows(model, where?, limit?)` | The models matching `where`, serialized; at most `limit` (100 by default, 0 for all) |
| `model_count(model, where?)` | The number of models matching `where` |

Bindings (`?`) take the remaining arguments, so values are never pasted into SQL. A row reads its columns as fields: `find("users", 1).email`. Another connection is selected per call or for the session:

```text
> count(db("analytics"), "events", {"kind": "signup"})
120
> use("analytics")
analytics
> tables()
```

The console does not read environment variables: `env_is` only compares the environment name.

## Models

The `model_` functions read [Strata models](../strata/models.md) by name: the model's Go type name (`"User"`) or its [morph alias](../strata/relationships.md#polymorphic-relations), compared exactly, else ignoring case. Two model types registered with the same name are an error that names them both, rather than a guess.

They return the models as the application [serializes](../strata/serialization.md) them, the JSON of `MarshalJSON`: hidden fields stay hidden, and casts, date formats and appended values apply. The queries are the model's normal queries, so global scopes apply and soft-deleted rows are left out. They run on the model's connection, or on the session's (`use`) when the model has none.

```text
> models()
[
  "Post",
  "User"
]
> model_rows("User", {"active": true}, 2)
+----+-------+--------+
| id | name  | active |
+----+-------+--------+
| 1  | Ada   | true   |
| 2  | Grace | true   |
+----+-------+--------+
> model_find("User", 1).name
Ada
> model_count("Post")
12
```

Relations are not loaded, and models are only read: to change data, use `exec`.

## Scripts and one-off expressions

`-e` evaluates one expression and exits, which suits shell scripts and CI jobs:

```sh
go run ./cmd/app tinker -e 'count("users", {"active": true})'
```

When the standard input is not a terminal, the console reads it as a script: one expression per line (with the same continuation rules), no prompts, lines starting with `#` or `//` skipped. Every line runs, and the exit code is 1 when any of them failed:

```sh
go run ./cmd/app tinker < checks.txt
```

Scripts do not go into the history.

## Adding your own functions

An application adds functions by registering the command again with its options, which replaces the framework's one. Do it in a provider's `Boot`. A function is an [`expr.Func`](../basics/katana-runtime.md#functions); `expr.FuncOf` adapts plain Go functions:

```go
type ConsoleProvider struct{}

func (ConsoleProvider) Register(ctx context.Context, app *foundation.App) error { return nil }

func (ConsoleProvider) Boot(ctx context.Context, app *foundation.App) error {
	slug, err := expr.FuncOf(func(s string) string { return str.Slug(s) })
	if err != nil {
		return err
	}
	return app.Console().Register(tinker.Command(app,
		tinker.WithFunc("slug", slug, "slug(text): the URL slug of text"),
		tinker.WithFuncs(map[string]expr.Func{
			"now_utc": func(ctx context.Context, args []any) (any, error) {
				return time.Now().UTC(), nil
			},
		}),
	))
}
```

`WithFunc` documents the function in `:help`. A function with the name of a console or template function replaces it.

## Production

In the `production` environment the console asks for confirmation before it starts, as `migrate` does, unless `--force` is given; without interaction the answer is no. A script on standard input cannot be confirmed, so it needs `--force`. Once started, the console prints a warning: it has full access to the production database, and `exec` runs whatever it is given.

## Testing

Run the command with `-e` from an [application test](../testing/getting-started.md):

```go
func TestUserCount(t *testing.T) {
	app := gtest.NewApp(t, bootstrapApp)
	app.Command("tinker", "-e", `1 + 2`).ExpectsOutput("3").AssertSuccessful()
}
```

## Limitations

- It evaluates expressions, not Go: there are no statements, loops or function definitions, and methods of Go values cannot be called.
- Strata models are read, not written, and without their relations. `rows`, `find` and `sql` read their tables directly, hidden fields included.
- The line editor edits one terminal row: long lines wrap and are not redrawn correctly.
- Values read from the cache come back as JSON values (numbers are floats).
