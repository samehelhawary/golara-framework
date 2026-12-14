# Console commands

A Golara application is its own command-line tool: `go run ./cmd/app <command>` (or the built binary, `./app <command>`) runs the application's commands, the equivalent of the source framework's `artisan`.

```sh
go run ./cmd/app list              # every command
go run ./cmd/app help migrate      # a command's arguments and options
go run ./cmd/app route:list
```

The `golara` CLI is a separate tool for work outside a running application: creating projects, generating code (`make:*`, `gen`), and serving with reload. See [Generators](../generators.md).

## Writing commands

`golara make:command SendEmails --command=mail:send` creates a command:

```go group=cmd
type SendEmails struct {
	Mailer *mail.Manager
}

func (*SendEmails) Signature() string {
	return "mail:send {user : The ID of the user} {--queue : Queue the mail}"
}

func (*SendEmails) Description() string { return "Send a marketing email to a user" }

func (s *SendEmails) Handle(ctx context.Context, io *console.IO) error {
	user := io.Argument("user")
	if io.OptionBool("queue") {
		io.Info("Queued the mail for user " + user)
		return nil
	}
	io.Components().Info("Mail sent to [" + user + "]")
	return nil
}
```

Register it in the builder. Dependencies are passed when the command is built, since commands are values:

```go group=cmd
func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithCommands(&SendEmails{})
}
```

Commands are registered before the application is created. A command that needs the booted application (its mailer, database, cache) gets it from the context passed to `Handle`:

```go
type PruneReports struct{}

func (PruneReports) Signature() string { return "reports:prune {--days=30}" }

func (PruneReports) Handle(ctx context.Context, io *console.IO) error {
	app := foundation.FromContext(ctx)
	io.Info("Pruning in the " + app.Environment() + " environment")
	return nil
}
```

`Handle` returns `nil` for success, `console.Exit(code)` for a specific exit code, `console.Fail("message")` to print an error and exit with 1, or any error.

### Closure commands

```go
var inspire = console.NewClosure("inspire", func(ctx context.Context, io *console.IO) error {
	io.Comment("Simplicity is the ultimate sophistication.")
	return nil
}).Describe("Display an inspiring quote")
```

## Signatures

The signature uses the source framework's syntax:

| Signature | Meaning |
|---|---|
| `{user}` | A required argument |
| `{user?}` | An optional argument |
| `{user=foo}` | An optional argument with a default |
| `{user*}` | An array argument (`io.ArgumentArray`) |
| `{--queue}` | A boolean option |
| `{--queue=}` | An option with a value |
| `{--queue=default}` | An option with a default |
| `{--Q\|queue}` | An option with a shortcut |
| `{--id=*}` | An array option (`io.OptionArray`) |
| `{user : The ID of the user}` | A description, shown by `help` |

## Input and output

```go group=cmd
func (s *SendEmails) report(io *console.IO) error {
	name, err := io.Ask("What is your name?", "Taylor")
	if err != nil {
		return err
	}
	if ok, _ := io.Confirm("Do you wish to continue?", true); !ok {
		return console.Exit(1)
	}
	color, _ := io.Choice("Favorite color?", []string{"red", "blue"}, "red")

	io.Info("Hello " + name)
	io.Comment("You chose " + color)
	io.Warn("Careful")
	io.Error("Something went wrong")
	io.Table([]string{"Name", "Email"}, [][]string{{"Taylor", "taylor@example.com"}})

	bar := io.Progress(3)
	for range 3 {
		bar.Advance()
	}
	bar.Finish()
	return nil
}
```

`io.Secret` reads a value without showing it in prompts' history (input is echoed: the standard library has no terminal control). When input is not interactive (`--no-interaction`), questions return their default.

### Reading standard input

`io.Stdin()` is the input the command was run with, for a command that reads data piped into it (`cat emails.txt | go run ./cmd/app mail:import`). Prompts read from the same input. A command run with `io.Call` gets an empty input.

```go
func importEmails(io *console.IO) (int, error) {
	n := 0
	lines := bufio.NewScanner(io.Stdin())
	for lines.Scan() {
		io.Line("importing " + lines.Text())
		n++
	}
	return n, lines.Err()
}
```

### Confirming in production

`console.ConfirmToProceed` asks before a destructive command runs in production, as `migrate` and `db:seed` do. It returns true at once outside production, or when the command was given `--force`, so declare that option in the signature. Otherwise it shows an alert and asks; without interaction the answer is no, and a cancelled command prints a warning.

```go
type PurgeUsers struct {
	App *foundation.App
}

func (*PurgeUsers) Signature() string {
	return "users:purge {--force : Force the operation to run when in production}"
}

func (p *PurgeUsers) Handle(ctx context.Context, io *console.IO) error {
	ok, err := console.ConfirmToProceed(io, p.App.IsProduction())
	if err != nil || !ok {
		return err
	}
	io.Info("Purged.")
	return nil
}
```

## Calling commands

From another command:

```go
func migrateFirst(ctx context.Context, io *console.IO) error {
	_, err := io.Call(ctx, "migrate", "--force")
	return err
}
```

From tests, use the application's console test helpers; see [Console tests](../testing/console.md).

## Signals

```go
func handleSignals(io *console.IO) {
	io.Trap(func(sig os.Signal) {
		io.Warn("Stopping after the current item...")
	}, syscall.SIGINT, syscall.SIGTERM)
}
```

API reference: [`console`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/console).
