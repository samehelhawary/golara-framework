// Package process runs external commands: a fluent builder over os/exec
// with timeouts, idle timeouts, input, environment, live output, pools,
// pipes and fakes, the port of the source framework's Process component.
//
//	res, err := process.Command("git", "status").Dir(path).Timeout(10 * time.Second).Run(ctx)
//	if err != nil { ... }            // the process could not start, timed out, or a fake failed
//	if err := res.Throw(); err != nil { ... } // non-zero exit code
//
// Process.Shell runs a command line through the platform shell (sh -c,
// or cmd /C on Windows), as the source framework does for string commands;
// Process.Command runs a program with arguments and no shell.
//
// A non-zero exit code is not an error from Run: it is reported by the
// Result (Failed, Throw, ThrowIf). Run returns an error when the process
// cannot start, when it exceeds its timeout (*TimeoutError, which still
// carries the Result), or when a fake says so.
//
// # Fakes
//
// The package functions use a default Factory. Fake replaces it for one
// test and records every process, for assertions:
//
//	f := process.Fake(t, process.FakeMap{"git *": "ok", "composer *": 1})
//	...
//	f.AssertRan(t, "git fetch")
//
// Faking swaps a package-level value, so tests that fake must not run in
// parallel with tests that run processes through the package functions;
// give such tests their own Factory (NewFactory) instead.
//
// # Platform notes
//
// On Unix a process runs in its own process group, and stopping or timing
// out signals the whole group, so the children of a shell command stop
// too. On Windows only the started process is killed (its children are
// not, best effort). TTY mode attaches the process to the terminal's
// standard streams; it does not allocate a pseudo-terminal.
package process
