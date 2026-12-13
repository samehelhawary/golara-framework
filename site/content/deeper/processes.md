# Processes

The `process` package runs external commands: a builder over `os/exec` with timeouts, input, environment variables, live output, pools and pipes, and fakes for tests. It is the port of the source framework's `Process` facade.

## Running a command

`process.Command` runs a program with arguments, without a shell. `process.Shell` runs a command line through the platform shell (`sh -c`, or `cmd /C` on Windows), as the source framework does for string commands.

```go
func gitStatus(ctx context.Context, repo string) (string, error) {
	res, err := process.Command("git", "status", "--short").
		Dir(repo).
		Timeout(10 * time.Second).
		Run(ctx)
	if err != nil {
		return "", err // it could not start, or it timed out
	}
	if err := res.Throw(); err != nil {
		return "", err // non-zero exit code
	}
	return res.Output(), nil
}
```

A non-zero exit code is not an error from `Run`; the `Result` reports it:

| Method | Returns |
|---|---|
| `Successful()`, `Failed()` | whether the exit code is 0 |
| `ExitCode()` | the exit code |
| `Output()`, `ErrorOutput()` | standard output and standard error |
| `SeeInOutput(s)`, `SeeInErrorOutput(s)` | whether the output contains `s` |
| `Throw()`, `ThrowIf(cond)` | a `*process.FailedError` when the process failed |

`Run` returns an error when the process cannot start, when the context is cancelled, or when it runs longer than its timeout (a `*process.TimeoutError`, which still carries the result).

## Options

```go
func deploy(ctx context.Context) error {
	res, err := process.Shell("./deploy.sh").
		Dir("/srv/app").
		Env(map[string]string{"APP_ENV": "production"}).
		Input("yes\n").
		Timeout(5 * time.Minute).
		IdleTimeout(time.Minute).
		Run(ctx)
	if err != nil {
		return err
	}
	return res.Throw()
}
```

- `Env` adds variables to the inherited environment.
- `Input` gives standard input: a string, `[]byte` or `io.Reader`.
- `Timeout` limits the run time and `IdleTimeout` the time without output; `Forever()` removes the limit.
- `Quietly()` discards the output; `TTY()` and `InheritStdio()` attach the terminal's streams.

## Live output

`Run` and `Start` take a callback that receives output as it is written:

```go
func build(ctx context.Context) error {
	res, err := process.Command("go", "build", "./...").Run(ctx, func(typ process.OutputType, buffer string) {
		if typ == process.Stderr {
			fmt.Print("err> ", buffer)
			return
		}
		fmt.Print(buffer)
	})
	if err != nil {
		return err
	}
	return res.Throw()
}
```

## Asynchronous processes

`Start` starts the process and returns at once. The `Running` value reports on it while it runs:

```go
func watch(ctx context.Context) error {
	running, err := process.Command("go", "test", "./...").Start(ctx)
	if err != nil {
		return err
	}
	for running.Running() {
		fmt.Print(running.LatestOutput())
		time.Sleep(100 * time.Millisecond)
	}
	res, err := running.Wait()
	if err != nil {
		return err
	}
	return res.Throw()
}
```

`Stop(timeout)` sends a termination signal and kills the process after `timeout`; `Signal(sig)` sends any signal. `WaitUntil(fn)` waits until the callback, given each piece of output, returns true. On Unix the process runs in its own process group, so stopping a shell command also stops its children.

## Pools

A pool runs processes concurrently and waits for all of them. `As` names a process so its result can be looked up:

```go
func importAll(ctx context.Context) error {
	results, err := process.Concurrently(ctx, func(p *process.Pool) {
		p.As("first").Command("bash", "import.sh", "1")
		p.As("second").Command("bash", "import.sh", "2")
		p.As("third").Command("bash", "import.sh", "3")
	})
	if err != nil {
		return err
	}
	if results.Failed() {
		return results.Get("first").Throw()
	}
	return nil
}
```

`process.NewPool(build).Limit(n)` caps how many run at the same time; its `Start` returns a running pool to watch.

## Pipes

A pipe gives each process's output to the next one as input, and returns the last result:

```go
func countFiles(ctx context.Context) (string, error) {
	res, err := process.NewPipe(func(p *process.Pipe) {
		p.Command("ls", "-1")
		p.Command("wc", "-l")
	}).Run(ctx)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(res.Output()), nil
}
```

`process.PipeShell(ctx, "cat words.txt", "sort", "uniq")` does the same with shell lines.

## Testing

In application tests, `gtest.FakeProcesses(app, rules)` answers processes with fakes and records them. Only processes run with a context from the test app (its requests, commands and `app.Context()`) are faked, so tests can run in parallel:

```go
func TestDeploy(t *testing.T) {
	app := gtest.NewApp(t, bootstrapApp)
	procs := gtest.FakeProcesses(app, process.FakeMap{
		"git *":       "Already up to date.",
		"./deploy.sh": process.FakeResult{Output: "done", ExitCode: 0},
		"*":           1, // any other command exits with 1
	})

	app.Command("app:deploy").AssertSuccessful()

	procs.AssertRan(t, "git pull")
	procs.AssertRanTimes(t, "./deploy.sh", 1)
	procs.AssertNotRan(t, "rm -rf /")
}
```

A `FakeMap` maps command-line patterns (`*` matches anything) to an answer: the output as a string or `[]string`, an exit code as an `int`, an error, a `process.FakeResult`, a `process.Sequence(...)` of answers for repeated runs, or a `func(process.Spec) any`. Patterns are tried from the most specific to the least, since Go maps have no order. `PreventStrayProcesses()` makes any command without a matching fake fail.

Outside the test app, `process.Fake(t, rules)` replaces the package's default factory for one test; such tests must not run in parallel.

<!-- go:prelude
func bootstrapApp() *foundation.Builder { return foundation.Configure() }
-->

API reference: [`process`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/process).
