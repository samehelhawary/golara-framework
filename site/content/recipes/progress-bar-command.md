# Write a console command with prompts and a progress bar

Use this for maintenance work that someone runs by hand, over more rows than fit in memory, but that a cron entry or a deploy script must also be able to run without anyone answering questions. The example removes accounts that never verified their email address. [Console commands](../deeper/console.md) covers the pieces one by one; this page puts them together.

## The command

The signature takes the age as an optional argument with a default, an option that says what to do, and a flag that skips the confirmation.

```go group=cmd
// PruneUnverified removes accounts that never verified their email address.
type PruneUnverified struct{}

func (*PruneUnverified) Signature() string {
	return "users:prune-unverified" +
		" {days=30 : Remove accounts older than this many days}" +
		" {--action= : list or delete; asked when not given}" +
		" {--force : Delete without asking}"
}

func (*PruneUnverified) Description() string {
	return "Remove accounts that never verified their email address"
}
```

`Handle` checks its input first. `console.Fail` prints the message as an error and exits with 1. The query is built by a function because the command runs it more than once:

```go group=cmd
func (*PruneUnverified) Handle(ctx context.Context, io *console.IO) error {
	days, err := strconv.Atoi(io.Argument("days"))
	if err != nil || days < 1 {
		return console.Fail("days must be a positive number, got %q", io.Argument("days"))
	}

	cutoff := chrono.Now(ctx).AddDate(0, 0, -days)
	stale := func() *strata.Q[*User] {
		return strata.Query[*User](ctx).WhereNull("email_verified_at").Where("created_at", "<", cutoff)
	}

	total, err := stale().Count(ctx)
	if err != nil {
		return err
	}
	if total == 0 {
		io.Info("No unverified accounts older than " + strconv.Itoa(days) + " days.")
		return nil
	}

	action := io.Option("action")
	if action == "" {
		action, err = io.Choice("What should happen to the "+strconv.FormatInt(total, 10)+" accounts?",
			[]string{"list", "delete"}, "list")
		if err != nil {
			return err
		}
	}
	if action == "list" {
		emails, err := stale().Pluck(ctx, "email")
		for _, e := range emails {
			io.Line(fmt.Sprint(e))
		}
		return err
	}

	if !io.OptionBool("force") {
		ok, err := io.Confirm("Delete them for good?", false)
		if err != nil {
			return err
		}
		if !ok {
			io.Warn("Nothing was deleted.")
			return console.Exit(2)
		}
	}

	bar := io.Progress(int(total))
	_, err = stale().ChunkByID(ctx, 100, func(users []*User, _ int) error {
		for _, u := range users {
			if err := strata.Delete(ctx, u); err != nil {
				return err
			}
		}
		bar.Advance(len(users))
		return nil
	})
	if err != nil {
		return err
	}
	bar.Finish()
	io.Components().Info("Deleted " + strconv.FormatInt(total, 10) + " accounts.")
	return nil
}
```

`ChunkByID` pages by the last id it saw instead of by offset, so deleting the rows of one chunk does not make the next chunk skip any. `Chunk` would skip rows here. The bar advances once per chunk by the chunk's size. In a terminal it is redrawn in place; when the output is a file or a pipe it is written once, by `Finish`.

Add `&commands.PruneUnverified{}` to the list that `Commands` returns in `routes/console.go`, then run it:

```sh
$ ./app users:prune-unverified --action=delete --force
 250/250 [============================] 100%

   INFO  Deleted 250 accounts.
```

## Without a terminal

With `--no-interaction` (`-n`), every prompt returns its default without asking: the choice returns `list` and the confirmation `no`. So the command cannot delete anything by accident in a script; there it needs both `--action=delete` and `--force`. A refused confirmation exits with 2 (`console.Exit(2)`), which lets a script tell "nothing to do" (0) from "declined" (2) and "bad input" (1). `go run` reports the code as `exit status 2` and exits with 1 itself; the built binary exits with the command's code.

## Testing it

The test answers the prompts in order and checks the output and exit code. The fake clock places three accounts 40 days in the past and one today:

```go group=cmd
func TestPruneUnverified(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	ctx := app.Context()

	now := app.FreezeTime()
	app.TravelTo(now.AddDate(0, 0, -40), func() {
		if _, err := factories.UserFactory.Count(3).Create(ctx, "unverified"); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := factories.UserFactory.Create(ctx, "unverified"); err != nil {
		t.Fatal(err)
	}

	app.Command("users:prune-unverified").
		ExpectsChoice("What should happen to the 3 accounts?", "delete", "list", "delete").
		ExpectsConfirmation("Delete them for good?", false).
		ExpectsOutputToContain("Nothing was deleted.").
		AssertExitCode(2)

	app.Command("users:prune-unverified").
		ExpectsChoice("What should happen to the 3 accounts?", "delete").
		ExpectsConfirmation("Delete them for good?", true).
		ExpectsOutputToContain("3/3 [============================] 100%").
		ExpectsOutputToContain("Deleted 3 accounts.").
		AssertSuccessful()
	app.AssertDatabaseCount("users", 1)

	out, code := app.RunCommand("users:prune-unverified 0")
	if code != 1 || !strings.Contains(out, "days must be a positive number") {
		t.Errorf("exit code %d:\n%s", code, out)
	}
}
```

`app.RunCommand` runs with `--no-interaction`, the way a script would.

## Related

- [Console commands](../deeper/console.md): signatures, prompts and output.
- [Console tests](../testing/console.md): every expectation and exit code assertion.
- [Models](../strata/models.md): `Chunk`, `ChunkByID` and `Lazy`.
- [Time](../testing/time.md): the fake clock.

<!-- go:prelude
type User struct {
	strata.IDModel
	Email string `db:"email"`
}

var bootstrap struct{ App func() *foundation.Builder }

var factories struct{ UserFactory *factory.Factory[*User] }
-->
