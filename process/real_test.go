package process

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func unixOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell")
	}
}

// Source: ProcessTest::testSuccessfulProcess
func TestSuccessfulProcess(t *testing.T) {
	f := NewFactory()
	dir := t.TempDir()
	r := mustRun(t, helper(f, "pwd").Dir(dir))
	if !r.Successful() || r.Failed() || r.ExitCode() != 0 || r.ErrorOutput() != "" {
		t.Errorf("result %+v", r)
	}
	if got, _ := filepath.EvalSymlinks(strings.TrimSpace(r.Output())); !strings.EqualFold(filepath.Clean(got), filepath.Clean(evalDir(dir))) {
		t.Errorf("pwd = %q, want %q", got, dir)
	}
	if !r.SeeInOutput(filepath.Base(dir)) || r.SeeInErrorOutput("x") {
		t.Error("SeeInOutput")
	}
	if r.Throw() != nil || r.ThrowIf(true) != nil {
		t.Error("successful process threw")
	}
}

func evalDir(d string) string {
	e, err := filepath.EvalSymlinks(d)
	if err != nil {
		return d
	}
	return e
}

// Source: ProcessTest::testRealProcessesCanHaveErrorOutput,
// testRealProcessesCanThrowWithErrorOutput, testRealProcessesCanThrowIfTrue,
// testRealProcessesDoesntThrowIfFalse
func TestRealErrorOutput(t *testing.T) {
	r := mustRun(t, helper(NewFactory(), "err:Hello World", "exit:1"))
	if r.Successful() || r.Output() != "" || r.ErrorOutput() != "Hello World\n" || r.ExitCode() != 1 {
		t.Errorf("result %+v", r)
	}
	err := r.Throw()
	if err == nil || !strings.HasSuffix(err.Error(), "Exit Code: 1\n\nError Output:\n================\nHello World\n") {
		t.Errorf("Throw = %v", err)
	}
	if r.ThrowIf(true) == nil || r.ThrowIf(false) != nil {
		t.Error("ThrowIf")
	}
}

// Source: ProcessTest::testRealProcessesCanThrowWithoutOutput,
// testRealProcessesCanThrowWithOutput, testQuietProcessesReturnEmptyOutput,
// testQuietProcessesCanThrow (through the POSIX shell, as in the source)
func TestRealShellThrow(t *testing.T) {
	unixOnly(t)
	f := NewFactory()
	r := mustRun(t, f.Shell("exit 1;"))
	if err := r.Throw(); err == nil || err.Error() != "The command \"exit 1;\" failed.\n\nExit Code: 1" {
		t.Errorf("Throw = %v", err)
	}
	r = mustRun(t, f.Shell(`echo "Hello World" >&1; exit 1;`))
	if err := r.Throw(); err == nil || !strings.Contains(err.Error(), "Output:\n================\nHello World") {
		t.Errorf("Throw = %v", err)
	}
	r = mustRun(t, f.Quietly().Shell(`echo "Hello World"; echo "Hello World" >&2; exit 1;`))
	if r.Successful() || r.ExitCode() != 1 || r.Output() != "" || r.ErrorOutput() != "" || r.SeeInOutput("Hello") || r.SeeInErrorOutput("Hello") {
		t.Errorf("quiet result %+v", r)
	}
	err := r.Throw()
	var fe *FailedError
	if !errors.As(err, &fe) || fe.Result != r || err.Error() != "The command \"echo \"Hello World\"; echo \"Hello World\" >&2; exit 1;\" failed.\n\nExit Code: 1" {
		t.Errorf("quiet Throw = %v", err)
	}
}

// Quiet processes produce no output on every platform.
func TestRealQuiet(t *testing.T) {
	r := mustRun(t, helper(NewFactory(), "out:Hello World", "err:Hello World", "exit:1").Quietly())
	if r.Successful() || r.ExitCode() != 1 || r.Output() != "" || r.ErrorOutput() != "" {
		t.Errorf("quiet result %+v", r)
	}
}

// Source: ProcessTest::testRealProcessesCanTimeout,
// testATimeoutCanBeSetWithACarbonInterval,
// testASubSecondTimeoutCanBeSetWithACarbonInterval,
// testGeneralTimeoutsThrowTheBaseException,
// testTimedOutProcessesStillExposeTheirResult
func TestRealTimeout(t *testing.T) {
	start := time.Now()
	_, err := helper(NewFactory(), "out:Hello World", "sleep:5s", "exit:1").Timeout(500 * time.Millisecond).Run(ctx)
	var te *TimeoutError
	if !errors.As(err, &te) || te.Idle || te.ExceededTimeout() != 0.5 {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "exceeded the timeout of 0.5 seconds.") {
		t.Errorf("message = %q", err.Error())
	}
	if !strings.Contains(te.Result.Output(), "Hello World") {
		t.Errorf("timed out output = %q", te.Result.Output())
	}
	if el := time.Since(start); el > 4*time.Second {
		t.Errorf("timeout took %v", el)
	}
}

// Source: ProcessTest::testRealProcessesCanTimeout (the message, with a
// shell command)
func TestRealShellTimeoutMessage(t *testing.T) {
	unixOnly(t)
	_, err := NewFactory().Timeout(time.Second).Shell("sleep 2; exit 1;").Run(ctx)
	if err == nil || err.Error() != `The process "sleep 2; exit 1;" exceeded the timeout of 1 seconds.` {
		t.Errorf("err = %v", err)
	}
}

// Source: ProcessTest::testASubSecondIdleTimeoutCanBeSetWithACarbonInterval,
// testIdleTimeoutsThrowTheIdleException,
// testIdleTimeoutsAreStillCaughtByTheBaseException
func TestRealIdleTimeout(t *testing.T) {
	_, err := helper(NewFactory(), "sleep:5s").Timeout(10 * time.Second).IdleTimeout(500 * time.Millisecond).Run(ctx)
	var te *TimeoutError
	if !errors.As(err, &te) || !te.Idle || te.ExceededTimeout() != 0.5 || !strings.Contains(err.Error(), "idle timeout of 0.5 seconds") {
		t.Fatalf("err = %v", err)
	}
	// Output resets the idle timer.
	r, err := helper(NewFactory(), "out:a", "sleep:200ms", "out:b", "sleep:200ms", "out:c").IdleTimeout(time.Second).Run(ctx)
	if err != nil || r.Output() != "a\nb\nc\n" {
		t.Errorf("%v %q", err, r.Output())
	}
}

// A cancelled context stops the process and is returned.
func TestRealContextCancel(t *testing.T) {
	c, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	r, err := helper(NewFactory(), "sleep:5s").Run(c)
	if !errors.Is(err, context.DeadlineExceeded) || r == nil || r.Successful() {
		t.Errorf("%v %v", r, err)
	}
}

// Source: ProcessTest::testRealProcessesCanUseStandardInput
func TestRealInput(t *testing.T) {
	f := NewFactory()
	for _, in := range []any{"foobar", []byte("foobar"), strings.NewReader("foobar")} {
		if r := mustRun(t, helper(f, "cat").Input(in)); r.Output() != "foobar" {
			t.Errorf("%T: output = %q", in, r.Output())
		}
	}
	if r := mustRun(t, f.Input(nil).Command(os.Args[0], "cat").Env(helperEnv)); r.Output() != "" {
		t.Errorf("no input: %q", r.Output())
	}
}

// Source: ProcessTest::testRealProcessesCanInheritStandardStreams
func TestRealInheritStdio(t *testing.T) {
	r := mustRun(t, helper(NewFactory(), "exit:3").InheritStdio())
	if r.ExitCode() != 3 || r.Output() != "" || r.ErrorOutput() != "" {
		t.Errorf("result %+v", r)
	}
	if r := mustRun(t, helper(NewFactory(), "exit:0").TTY().Input("x")); r.Output() != "" {
		t.Errorf("tty output %q", r.Output())
	}
}

// Environment variables are added to the inherited environment.
func TestRealEnv(t *testing.T) {
	t.Setenv("PROCESS_PARENT_VAR", "parent")
	r := mustRun(t, helper(NewFactory(), "env:TEST_VAR", "env:PROCESS_PARENT_VAR").Env(map[string]string{"TEST_VAR": "test_value"}))
	if r.Output() != "test_value\nparent\n" {
		t.Errorf("output = %q", r.Output())
	}
}

// Source: ProcessTest::testOutputCanBeRetrievedViaStartCallback,
// testOutputCanBeRetrievedViaWaitCallback
func TestRealOutputCallbacks(t *testing.T) {
	f := NewFactory()
	var mu sync.Mutex
	var out []string
	p, err := helper(f, "out:one", "err:two").Start(ctx, func(typ OutputType, buf string) {
		mu.Lock()
		out = append(out, string(typ)+":"+buf)
		mu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Wait(); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(out, "")
	if !strings.Contains(joined, "out:one") || !strings.Contains(joined, "err:two") {
		t.Errorf("start callback got %q", out)
	}

	p, _ = helper(f, "out:later").Start(ctx)
	out = nil
	r, _ := p.Wait(func(_ OutputType, buf string) { out = append(out, buf) })
	if strings.Join(out, "") != "later\n" || r.Output() != "later\n" {
		t.Errorf("wait callback got %q", out)
	}

	out = nil
	r, _ = helper(f, "out:run").Run(ctx, func(_ OutputType, buf string) { out = append(out, buf) })
	if strings.Join(out, "") != "run\n" || r.Output() != "run\n" {
		t.Errorf("run callback got %q", out)
	}
}

// A started process reports its state and output as it runs.
func TestRealRunning(t *testing.T) {
	p, err := helper(NewFactory(), "out:ready", "err:warn", "sleep:300ms", "out:done").Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID() <= 0 || !strings.Contains(p.Command(), "out:ready") {
		t.Errorf("ID %d, command %q", p.ID(), p.Command())
	}
	r, err := p.WaitUntil(func(_ OutputType, buf string) bool { return strings.Contains(buf, "ready") })
	if err != nil || r.ExitCode() != -1 || r.Successful() {
		t.Errorf("until result %+v %v", r, err)
	}
	if !p.Running() {
		t.Error("not running after WaitUntil")
	}
	if l := p.LatestOutput(); l != "ready\n" {
		t.Errorf("latest = %q", l)
	}
	r, err = p.Wait()
	if err != nil || r.Output() != "ready\ndone\n" || p.Running() {
		t.Errorf("wait result %q %v", r.Output(), err)
	}
	if p.LatestOutput() != "done\n" || p.LatestOutput() != "" || p.Output() != "ready\ndone\n" {
		t.Error("latest output after wait")
	}
	if p.ErrorOutput() != "warn\n" || p.LatestErrorOutput() != "warn\n" || p.LatestErrorOutput() != "" {
		t.Error("error output")
	}
	if p.Signal(os.Interrupt) == nil {
		t.Error("signal to a finished process")
	}
	if p.EnsureNotTimedOut() != nil {
		t.Error("timed out")
	}
	// WaitUntil that never matches waits for the end.
	p, _ = helper(NewFactory(), "out:a").Start(ctx)
	if r, err := p.WaitUntil(func(OutputType, string) bool { return false }); err != nil || r.Output() != "a\n" || !r.Successful() {
		t.Errorf("never matches: %+v %v", r, err)
	}
	p, _ = helper(NewFactory(), "out:a").Start(ctx)
	if r, _ := p.WaitUntil(nil); r.Output() != "a\n" {
		t.Errorf("nil until: %q", r.Output())
	}
}

// Source: ProcessTest::testFakeInvokedProcessCanBeStopped (with a real
// process)
func TestRealStop(t *testing.T) {
	p, err := helper(NewFactory(), "out:started", "sleep:10s").Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = p.WaitUntil(func(_ OutputType, buf string) bool { return strings.Contains(buf, "started") })
	start := time.Now()
	code := p.Stop(2 * time.Second)
	if p.Running() || time.Since(start) > 5*time.Second {
		t.Errorf("still running after Stop")
	}
	want := 143 // 128 + SIGTERM
	if runtime.GOOS == "windows" {
		want = 1
	}
	if code != want {
		t.Errorf("exit code = %d, want %d", code, want)
	}
	if p.Stop(time.Second) != code {
		t.Error("second Stop")
	}
	// Stopping from the output callback does not deadlock.
	var q Running
	ready := make(chan struct{})
	q, _ = helper(NewFactory(), "out:x", "sleep:10s").Start(ctx, func(OutputType, string) {
		<-ready
		q.Stop(time.Second)
	})
	close(ready)
	done := make(chan struct{})
	go func() { _, _ = q.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("stop from the callback hung")
	}
}

// A shell's children stop with it on Unix.
func TestRealShellStopStopsChildren(t *testing.T) {
	unixOnly(t)
	start := time.Now()
	_, err := NewFactory().Timeout(300 * time.Millisecond).Shell("sleep 5; echo done").Run(ctx)
	var te *TimeoutError
	if !errors.As(err, &te) || time.Since(start) > 3*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
	p, _ := NewFactory().Shell("sleep 5").Start(ctx)
	if err := p.Signal(os.Interrupt); err != nil {
		t.Error(err)
	}
	r, _ := p.Wait()
	if r.ExitCode() != 130 {
		t.Errorf("exit after SIGINT = %d", r.ExitCode())
	}
}

// Shell runs a line through the platform shell.
func TestRealShell(t *testing.T) {
	r := mustRun(t, NewFactory().Shell("echo hi"))
	if !r.Successful() || strings.TrimSpace(r.Output()) != "hi" {
		t.Errorf("result %+v", r)
	}
}

// A program that cannot start is an error.
func TestRealStartError(t *testing.T) {
	if _, err := NewFactory().Command("golara-no-such-program").Run(ctx); err == nil {
		t.Error("missing program ran")
	}
	if _, err := NewFactory().Command("golara-no-such-program").Start(ctx); err == nil {
		t.Error("missing program started")
	}
}

// Command lines quote the arguments that need it.
func TestQuoteArgs(t *testing.T) {
	got := quoteArgs([]string{"php", "artisan", "a b", "", "it's", "x;y"})
	want := `php artisan 'a b' '' 'it'\''s' 'x;y'`
	if got != want {
		t.Errorf("quoteArgs = %s, want %s", got, want)
	}
}
