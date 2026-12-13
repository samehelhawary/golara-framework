# Console tests

The test application runs the application's console commands in-process. A test scripts the answers to a command's prompts, and checks its output and exit code.

```go
func TestInspire(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)

	app.Command("mail:send 42").
		ExpectsQuestion("What is your name?", "Taylor").
		ExpectsConfirmation("Do you wish to continue?", true).
		ExpectsOutputToContain("Mail sent").
		AssertExitCode(0)
}
```

<!-- go:prelude
var bootstrap struct{ App func() *foundation.Builder }
-->

`app.Command(line)` prepares a command; the expectations script its prompts and check its output, and the command runs when the test ends or at `Run()`. Other expectations: `ExpectsOutput`, `DoesntExpectOutput`, `ExpectsChoice`, `ExpectsTable`, `ExpectsErrorOutput`; exit codes: `AssertOk`, `AssertSuccessful`, `AssertFailed`, `AssertExitCode`.

## Running a command

`app.Command(args...)` returns a `*gtest.PendingCommand`. A single argument is split like a shell command line, so quotes group words; several arguments are used as they are, which is the simpler form when a value has spaces:

```go
app := gtest.NewApp(t, bootstrap.App)

app.Command("mail:send 42 --queue").AssertSuccessful()
app.Command(`mail:send 42 --subject="Monthly report"`).AssertSuccessful()
app.Command("mail:send", "42", "--subject=Monthly report").AssertSuccessful()
```

Nothing runs when `Command` returns. The command runs once, at the first of:

- an exit code assertion (`AssertExitCode`, `AssertSuccessful`, `AssertOk`, `AssertFailed`, `AssertNotExitCode`);
- `Run()` or `Execute()`, which return the exit code;
- `Output()` or `ErrorOutput()`, which return what it printed;
- the end of the test, for a command that was never run.

Put the questions before whatever runs the command: a question expected after the command ran can no longer be answered, and fails the test. Output expectations may come before or after; one added after the run is checked at once.

The command runs with `app.Context()`, so it shares the test's database transaction, clock and the fakes that travel in the context.

## Questions

Each expectation answers one prompt, matched by its exact question text. The questions must be asked in the order they are expected. A question the test did not expect fails the test and makes the prompt return an error to the command; an expected question that was never asked fails the test too.

| Expectation | Answers |
|---|---|
| `ExpectsQuestion(question, answer)` | A text prompt: `io.Ask`, `io.Secret` and `io.Anticipate` |
| `ExpectsConfirmation(question, yes)` | `io.Confirm` |
| `ExpectsChoice(question, answer, options...)` | `io.Choice`; with `options`, also checks the command offered exactly those, in any order |
| `ExpectsChoiceStrict(question, answer, options...)` | The same, and the options must be in that order |
| `ExpectsMultiChoice(question, answers, options...)` | `io.MultiChoice`, with several answers |
| `ExpectsSearch(question, answer, search, options)` | `io.Search`: types `search`, checks the command offers `options` for it, and picks `answer` |
| `ExpectsMultiSearch(question, answers, search, options)` | `io.MultiSearch`, with several answers |

```go
app := gtest.NewApp(t, bootstrap.App)

app.Command("user:create").
	ExpectsQuestion("Email address?", "ann@example.com").
	ExpectsQuestion("Password?", "secret").
	ExpectsChoice("Role?", "editor", "admin", "editor", "viewer").
	ExpectsConfirmation("Create the user?", true).
	AssertSuccessful()
```

## Output

Output is compared line by line. `ExpectsOutput` matches a whole line exactly as the command printed it, and `ExpectsOutputToContain` a part of a line.

| Expectation | Passes when |
|---|---|
| `ExpectsOutput(lines...)` | Each line was printed, in the order given. With no line, the command printed something |
| `ExpectsOutputToContain(s)` | Some line contains `s` |
| `DoesntExpectOutput(lines...)` | None of the lines was printed. With no line, the command printed nothing |
| `DoesntExpectOutputToContain(s)` | No line contains `s` |
| `ExpectsNoOutput()` | The command printed nothing |
| `ExpectsTable(headers, rows)` | The table was printed, as `io.Table` prints it |
| `ExpectsErrorOutput(lines...)` | Each line was written to the command's error output |
| `ExpectsErrorOutputToContain(s)` | Some line of the error output contains `s` |

The output expectations read standard output and the error output as one stream, interleaved as written. `ExpectsErrorOutput` and `ExpectsErrorOutputToContain` look at the error output alone; the source framework has no equivalent.

```go
app := gtest.NewApp(t, bootstrap.App)

app.Command("users:list --role=admin").
	ExpectsTable(
		[]string{"Name", "Email"},
		[][]string{{"Ann", "ann@example.com"}},
	).
	ExpectsOutputToContain("1 user").
	DoesntExpectOutputToContain("password").
	AssertSuccessful()
```

## Exit codes

| Assertion | Passes when |
|---|---|
| `AssertExitCode(code)` | The command exited with `code` |
| `AssertNotExitCode(code)` | It exited with another code |
| `AssertSuccessful()`, `AssertOk()` | It exited with 0 |
| `AssertFailed()` | It exited with a code other than 0 |

Each of these runs the command if it has not run yet. A failed assertion prints the command's output.

```go
app := gtest.NewApp(t, bootstrap.App)

app.Command("mail:send 0").
	ExpectsErrorOutputToContain("No such user").
	AssertFailed()
```

## Reading the output

`Output()` returns everything the command printed and `ErrorOutput()` what it wrote to its error output, running the command first if needed. Use them for checks the expectations do not cover:

```go
app := gtest.NewApp(t, bootstrap.App)

cmd := app.Command("report:daily --format=json")
if code := cmd.Run(); code != 0 {
	t.Fatalf("exit code %d:\n%s", code, cmd.Output())
}
if !strings.Contains(cmd.Output(), `"total"`) {
	t.Errorf("no total in:\n%s", cmd.Output())
}
```

`app.RunCommand(line)` is the short form for a command with no prompts. It runs the command at once with `--no-interaction`, so questions return their defaults, and returns its combined output and exit code:

```go
app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())

out, code := app.RunCommand("cache:clear")
if code != 0 {
	t.Fatalf("cache:clear failed:\n%s", out)
}
```

## Commands and the rest of the test

A command is application code like any other, so the other helpers apply to it. Fake the services it uses before running it, and assert on the database afterwards:

```go
app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
mails := gtest.FakeMail(app)

app.Command("newsletter:send --dry-run").AssertSuccessful()

mails.AssertNothingSent(t)
app.AssertDatabaseCount("newsletter_deliveries", 0)
```

## Related

- [Console commands](../deeper/console.md): writing commands, prompts and output.
- [Getting started](getting-started.md): the test application.
- [Mocking](mocking.md): faking what a command calls, such as [processes](mocking.md#processes).
- [Database](database.md): the test transaction commands share.

Package reference: [testing](https://pkg.go.dev/github.com/samehelhawary/golara-framework/testing).
