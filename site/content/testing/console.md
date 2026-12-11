# Console tests

```go ignore
func TestInspire(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App)

	app.Command("mail:send 42").
		ExpectsQuestion("What is your name?", "Taylor").
		ExpectsConfirmation("Do you wish to continue?", true).
		ExpectsOutputToContain("Mail sent").
		AssertExitCode(0)
}
```

`app.Command(line)` prepares a command; the expectations script its prompts and check its output, and the command runs when the test ends or at `Run()`. Other expectations: `ExpectsOutput`, `DoesntExpectOutput`, `ExpectsChoice`, `ExpectsTable`, `ExpectsErrorOutput`; exit codes: `AssertOk`, `AssertSuccessful`, `AssertFailed`, `AssertExitCode`.
