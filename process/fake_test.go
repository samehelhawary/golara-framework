package process

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

var ctx = context.Background()

func mustRun(t *testing.T, p *Pending) *Result {
	t.Helper()
	r, err := p.Run(ctx)
	if err != nil {
		t.Fatalf("Run(%q): %v", p.Spec().Line, err)
	}
	return r
}

// Source: ProcessTest::testBasicProcessFake
func TestBasicProcessFake(t *testing.T) {
	f := NewFactory().Fake()
	r := mustRun(t, f.Shell("ls -la"))
	if r.Output() != "" || r.ErrorOutput() != "" || r.ExitCode() != 0 || !r.Successful() || r.Failed() {
		t.Errorf("result = %+v", r)
	}
	if r.Command() != "ls -la" {
		t.Errorf("command = %q", r.Command())
	}
}

// Source: ProcessTest::testBasicProcessFakeWithMultiLineCommand,
// testProcessFakeWithMultiLineCommand
func TestFakeMultiLineCommand(t *testing.T) {
	cmd := "git clone --depth 1 \\\n      --single-branch \\\n      --branch develop \\\n      git://some-url ."
	f := NewFactory().PreventStrayProcesses().Fake(FakeMap{"*": "The output"})
	if r := mustRun(t, f.Shell(cmd)); r.Output() != "The output\n" {
		t.Errorf("output = %q", r.Output())
	}
	f = NewFactory().PreventStrayProcesses().Fake(FakeMap{
		"*--branch main*":    "not this one",
		"*--branch develop*": "yes thank you",
	})
	if r := mustRun(t, f.Shell(cmd)); r.Output() != "yes thank you\n" || r.ExitCode() != 0 {
		t.Errorf("output = %q", r.Output())
	}
}

// Source: ProcessTest::testProcessFakeExitCodes,
// testProcessFakeExitCodeShorthand,
// testProcessFakeExitCodeShorthandWhenStartingProcesses
func TestFakeExitCodes(t *testing.T) {
	f := NewFactory().Fake(func(Spec) any { return FakeResult{Output: "test output", ExitCode: 1} })
	if r := mustRun(t, f.Shell("ls -la")); r.Successful() {
		t.Error("exit code 1 succeeded")
	}
	f = NewFactory().Fake(FakeMap{"ls -la": 1})
	if r := mustRun(t, f.Shell("ls -la")); r.ExitCode() != 1 || r.Successful() {
		t.Errorf("exit = %d", r.ExitCode())
	}
	p, err := f.Shell("ls -la").Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := p.Wait(); r.ExitCode() != 1 || r.Successful() {
		t.Errorf("started exit = %d", r.ExitCode())
	}
}

// Source: ProcessTest::testBasicProcessFakeWithCustomOutput
func TestFakeCustomOutput(t *testing.T) {
	for _, c := range []struct {
		answer any
		want   string
	}{
		{FakeResult{Output: "test output"}, "test output\n"},
		{FakeResult{Output: []string{"line 1", "line 2"}}, "line 1\nline 2\n"},
		{FakeResult{Output: []string{"line 1", "", "line 2"}}, "line 1\n\nline 2\n"},
		{"test output", "test output\n"},
		{[]string{"line 1", "line 2"}, "line 1\nline 2\n"},
		{[]string{"line 1", "", "line 2"}, "line 1\n\nline 2\n"},
		{Describe().Output("line 1").Output("line 2"), "line 1\nline 2\n"},
		{Describe().Output("line 1").Output("").Output("line 2"), "line 1\n\nline 2\n"},
		{NewResult("x", 0, "raw\nlines\n", ""), "raw\nlines\n"},
	} {
		answer := c.answer
		f := NewFactory().Fake(func(Spec) any { return answer })
		if r := mustRun(t, f.Shell("ls -la")); r.Output() != c.want {
			t.Errorf("%#v: output = %q, want %q", c.answer, r.Output(), c.want)
		}
	}
}

// Source: ProcessTest::testProcessFakeWithErrorOutput
func TestFakeErrorOutput(t *testing.T) {
	for _, answer := range []any{
		FakeResult{Output: "standard output", ErrorOutput: "error output"},
		Describe().Output("standard output").ErrorOutput("error output"),
	} {
		r := mustRun(t, NewFactory().Fake(answer).Shell("ls -la"))
		if r.Output() != "standard output\n" || r.ErrorOutput() != "error output\n" {
			t.Errorf("%q %q", r.Output(), r.ErrorOutput())
		}
	}
	r := mustRun(t, NewFactory().Fake(FakeResult{Output: "standard output", ErrorOutput: []string{"line 1", "line 2"}}).Shell("ls"))
	if r.ErrorOutput() != "line 1\nline 2\n" {
		t.Errorf("error output = %q", r.ErrorOutput())
	}
	d := Describe().Output("a").Output("b").ErrorOutput("x").ReplaceOutput("c\nd").ReplaceErrorOutput("y")
	r = mustRun(t, NewFactory().Fake(d).Shell("ls"))
	if r.Output() != "c\nd\n" || r.ErrorOutput() != "y\n" {
		t.Errorf("replaced: %q %q", r.Output(), r.ErrorOutput())
	}
}

// Source: ProcessTest::testCustomizedFakesPerCommand
func TestFakesPerCommand(t *testing.T) {
	f := NewFactory().Fake(FakeMap{"ls *": "ls command", "cat *": "cat command"})
	if r := mustRun(t, f.Shell("ls -la")); r.Output() != "ls command\n" {
		t.Error(r.Output())
	}
	if r := mustRun(t, f.Shell("cat composer.json")); r.Output() != "cat command\n" {
		t.Error(r.Output())
	}
	// The most specific pattern wins.
	f = NewFactory().Fake(FakeMap{"*": "any", "git *": "git", "git push *": "push"})
	for cmd, want := range map[string]string{"git push origin": "push\n", "git pull": "git\n", "ls": "any\n"} {
		if r := mustRun(t, f.Shell(cmd)); r.Output() != want {
			t.Errorf("%s: %q", cmd, r.Output())
		}
	}
	f = NewFactory().Fake(FakeMap{"ls *": "ls command", "cat *": "cat command"})
	// Program-and-arguments commands match their quoted command line.
	if r := mustRun(t, f.Command("cat", "a file")); r.Output() != "cat command\n" {
		t.Error(r.Output())
	}
}

// Source: ProcessTest::testProcessFakeSequences,
// testProcessFakeSequencesCanReturnEmptyResultsWhenSequenceIsEmpty,
// testProcessFakeSequencesCanThrowWhenSequenceIsEmpty
func TestFakeSequences(t *testing.T) {
	seq := Sequence().Push("ls command 1").Push("ls command 2")
	f := NewFactory().Fake(FakeMap{"ls *": seq, "cat *": "cat command"})
	for _, want := range []string{"ls command 1\n", "ls command 2\n"} {
		if r := mustRun(t, f.Shell("ls -la")); r.Output() != want {
			t.Errorf("output = %q, want %q", r.Output(), want)
		}
	}
	if r := mustRun(t, f.Shell("cat composer.json")); r.Output() != "cat command\n" {
		t.Error(r.Output())
	}
	if !seq.IsEmpty() {
		t.Error("sequence not empty")
	}
	if _, err := f.Shell("ls -la").Run(ctx); !errors.Is(err, ErrSequenceEmpty) {
		t.Errorf("err = %v, want ErrSequenceEmpty", err)
	}
	f = NewFactory().Fake(FakeMap{"ls *": Sequence("one").DontFailWhenEmpty()})
	mustRun(t, f.Shell("ls -la"))
	if r := mustRun(t, f.Shell("ls -la")); r.Output() != "" || !r.Successful() {
		t.Errorf("empty sequence answer = %q", r.Output())
	}
	f = NewFactory().Fake(FakeMap{"ls *": Sequence().WhenEmpty(3)})
	if r := mustRun(t, f.Shell("ls -la")); r.ExitCode() != 3 {
		t.Errorf("WhenEmpty exit = %d", r.ExitCode())
	}
}

// Source: ProcessTest::testStrayProcessesCanBePreventedWithStringCommand,
// testStrayProcessesCanBePreventedWithArrayCommand,
// testStrayProcessesActuallyRunByDefault
func TestStrayProcesses(t *testing.T) {
	f := NewFactory().PreventStrayProcesses().Fake(FakeMap{"ls *": "ls command"})
	if !f.PreventingStrayProcesses() {
		t.Error("not preventing")
	}
	for _, p := range []*Pending{f.Shell("cat composer.json"), f.Command("cat", "composer.json")} {
		_, err := p.Run(ctx)
		var se *StrayProcessError
		if !errors.As(err, &se) || err.Error() != "Attempted process [cat composer.json] without a matching fake." {
			t.Errorf("err = %v", err)
		}
		if _, err := p.Start(ctx); !errors.As(err, &se) {
			t.Errorf("Start err = %v", err)
		}
	}
	// Without prevention, unmatched processes run.
	f = NewFactory().Fake(FakeMap{"cat *": "cat command"})
	if r := mustRun(t, helper(f, "out:real")); r.Output() != "real\n" {
		t.Errorf("stray output = %q", r.Output())
	}
	f.PreventStrayProcesses(false)
	if f.PreventingStrayProcesses() {
		t.Error("still preventing")
	}
}

// Source: ProcessTest::testProcessFakeThrowShorthand,
// testProcessFakeThrowShorthandWhenStartingProcesses
func TestFakeThrowShorthand(t *testing.T) {
	boom := errors.New("fake exception message")
	f := NewFactory().Fake(FakeMap{"cat me": boom})
	if _, err := f.Shell("cat me").Run(ctx); !errors.Is(err, boom) {
		t.Errorf("Run err = %v", err)
	}
	if _, err := f.Shell("cat me").Start(ctx); !errors.Is(err, boom) {
		t.Errorf("Start err = %v", err)
	}
	if _, err := NewFactory().Fake(struct{}{}).Shell("x").Run(ctx); err == nil || !strings.Contains(err.Error(), "unsupported fake answer") {
		t.Errorf("bad answer err = %v", err)
	}
}

// Source: ProcessTest::testFakeProcessesCanThrow, testFakeProcessesThrowIfTrue,
// testFakeProcessesDontThrowIfFalse, testFakeProcessesCanThrowWithoutOutput,
// testFakeProcessesCanThrowWithErrorOutput, testFakeProcessesCanThrowWithOutput
func TestFakeThrow(t *testing.T) {
	for _, c := range []struct {
		cmd  string
		res  FakeResult
		want string
	}{
		{"exit 1;", FakeResult{ExitCode: 1}, "The command \"exit 1;\" failed.\n\nExit Code: 1"},
		{`echo "Hello World" >&2; exit 1;`, FakeResult{ErrorOutput: "Hello World", ExitCode: 1},
			"The command \"echo \"Hello World\" >&2; exit 1;\" failed.\n\nExit Code: 1\n\nError Output:\n================\nHello World\n"},
		{`echo "Hello World" >&1; exit 1;`, FakeResult{Output: "Hello World", ExitCode: 1},
			"The command \"echo \"Hello World\" >&1; exit 1;\" failed.\n\nExit Code: 1\n\nOutput:\n================\nHello World\n"},
	} {
		r := mustRun(t, NewFactory().Fake(c.res).Shell(c.cmd))
		err := r.Throw()
		var fe *FailedError
		if !errors.As(err, &fe) || fe.Result != r || fe.ExitCode() != 1 {
			t.Fatalf("Throw = %v", err)
		}
		if err.Error() != c.want {
			t.Errorf("message = %q, want %q", err.Error(), c.want)
		}
		if r.ThrowIf(true) == nil || r.ThrowIf(false) != nil {
			t.Error("ThrowIf")
		}
	}
	r := mustRun(t, NewFactory().Fake().Shell("ok"))
	if r.Throw() != nil || r.ThrowIf(true) != nil {
		t.Error("successful process threw")
	}
}

// Source: ProcessTest::testProcessesInheritingStandardStreamsCanBeFaked,
// testAsynchronousProcessesInheritingStandardStreamsCanBeFaked
func TestFakeInheritStdio(t *testing.T) {
	f := NewFactory().Fake(FakeMap{"ls *": "ls command"})
	// As in the source framework, the fake keeps its output.
	if r := mustRun(t, f.InheritStdio().Shell("ls -la")); r.Output() != "ls command\n" {
		t.Errorf("output = %q", r.Output())
	}
	f.AssertRan(t, func(s Spec) bool { return s.InheritStdio })
	p, err := f.InheritStdio().Shell("ls -la").Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := p.Wait(); r.Output() != "ls command\n" {
		t.Errorf("started output = %q", r.Output())
	}
	f.AssertRanTimes(t, func(s Spec) bool { return s.InheritStdio }, 2)
}

// Source: ProcessTest::testFakeInvokedProcessOutputWithLatestOutput
func TestFakeRunningLatestOutput(t *testing.T) {
	f := NewFactory().Fake(func(Spec) any {
		return Describe().Output("ONE").Output("TWO").Output("THREE").RunsFor(3)
	})
	p, err := f.Shell(`echo "ONE"; sleep 1; echo "TWO"; sleep 1; echo "THREE"; sleep 1;`).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var latest, output []string
	for p.Running() {
		latest = append(latest, p.LatestOutput())
		output = append(output, p.Output())
	}
	want := []string{"ONE\n", "THREE\n", ""}
	wantOut := []string{"ONE\nTWO\n", "ONE\nTWO\nTHREE\n", "ONE\nTWO\nTHREE\n"}
	if fmt.Sprint(latest) != fmt.Sprint(want) || fmt.Sprint(output) != fmt.Sprint(wantOut) {
		t.Errorf("latest %q output %q", latest, output)
	}
	if p.ID() != 1000 || p.Command() == "" || p.EnsureNotTimedOut() != nil {
		t.Error("ID, Command or EnsureNotTimedOut")
	}
}

func startFake(t *testing.T, d *Description, output ...OutputFunc) Running {
	t.Helper()
	p, err := NewFactory().Fake(d).Shell("fake").Start(ctx, output...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func describe(iter int, lines ...string) *Description {
	d := Describe().RunsFor(iter)
	for _, l := range lines {
		d.Output(l)
	}
	return d
}

// Source: ProcessTest::testFakeInvokedProcessWaitUntil,
// testFakeInvokedProcessWaitUntilWithNoCallback,
// testFakeInvokedProcessWaitUntilThatNeverMatches
func TestFakeWaitUntil(t *testing.T) {
	p := startFake(t, describe(3, "WAITING", "READY", "DONE"))
	var seen []string
	r, _ := p.WaitUntil(func(_ OutputType, buf string) bool {
		seen = append(seen, buf)
		return strings.Contains(buf, "READY")
	})
	if !r.Successful() || fmt.Sprint(seen) != fmt.Sprint([]string{"WAITING\n", "READY\n"}) {
		t.Errorf("seen %q", seen)
	}

	p = startFake(t, Describe().Output("OUTPUT"))
	if r, _ := p.WaitUntil(nil); !r.Successful() || r.Output() != "OUTPUT\n" {
		t.Errorf("no callback: %q", r.Output())
	}

	p = startFake(t, describe(3, "LINE1", "LINE2", "LINE3"))
	seen = nil
	r, _ = p.WaitUntil(func(_ OutputType, buf string) bool {
		seen = append(seen, buf)
		return strings.Contains(buf, "NEVER_MATCHES")
	})
	if !r.Successful() || len(seen) != 3 {
		t.Errorf("never matches: %q", seen)
	}
}

// Source: ProcessTest::testFakeInvokedProcessWaitUntilWithErrorOutput
func TestFakeWaitUntilErrorOutput(t *testing.T) {
	d := Describe().Output("STDOUT").ErrorOutput("ERROR1").ErrorOutput("TARGET_ERROR").Output("MORE_STDOUT").RunsFor(4)
	p := startFake(t, d)
	var seen []string
	r, _ := p.WaitUntil(func(typ OutputType, buf string) bool {
		seen = append(seen, string(typ)+":"+buf)
		return strings.Contains(buf, "TARGET_ERROR")
	})
	want := []string{"out:STDOUT\n", "err:ERROR1\n", "err:TARGET_ERROR\n"}
	if !r.Successful() || fmt.Sprint(seen) != fmt.Sprint(want) {
		t.Errorf("seen %q", seen)
	}
	if p.ErrorOutput() == "" || p.LatestErrorOutput() != "" {
		t.Errorf("error output %q", p.ErrorOutput())
	}
}

// Source: ProcessTest::testFakeInvokedProcessWaitUntilCalledTwice,
// testFakeInvokedProcessWaitUntilFollowedByWait,
// testFakeInvokedProcessWaitCalledTwice,
// testFakeInvokedProcessWaitFollowedByWaitUntil
func TestFakeWaitSequences(t *testing.T) {
	collect := func(dst *[]string, stop string) func(OutputType, string) bool {
		return func(_ OutputType, buf string) bool {
			*dst = append(*dst, buf)
			return stop != "" && strings.Contains(buf, stop)
		}
	}
	p := startFake(t, describe(4, "FIRST", "SECOND", "THIRD", "FOURTH"))
	var a, b []string
	_, _ = p.WaitUntil(collect(&a, "SECOND"))
	_, _ = p.WaitUntil(collect(&b, "FOURTH"))
	if fmt.Sprint(a) != "[FIRST\n SECOND\n]" || fmt.Sprint(b) != "[THIRD\n FOURTH\n]" {
		t.Errorf("until twice: %q %q", a, b)
	}

	p = startFake(t, describe(3, "FIRST", "SECOND", "THIRD"))
	a, b = nil, nil
	_, _ = p.WaitUntil(collect(&a, "FIRST"))
	r, _ := p.Wait(func(_ OutputType, buf string) { b = append(b, buf) })
	if !r.Successful() || len(a) != 1 || fmt.Sprint(b) != "[SECOND\n THIRD\n]" {
		t.Errorf("until then wait: %q %q", a, b)
	}

	p = startFake(t, describe(3, "FIRST", "SECOND", "THIRD"))
	a, b = nil, nil
	_, _ = p.Wait(func(_ OutputType, buf string) { a = append(a, buf) })
	_, _ = p.Wait(func(_ OutputType, buf string) { b = append(b, buf) })
	if len(a) != 3 || len(b) != 0 {
		t.Errorf("wait twice: %q %q", a, b)
	}

	p = startFake(t, describe(3, "FIRST", "SECOND", "THIRD"))
	a, b = nil, nil
	_, _ = p.Wait(func(_ OutputType, buf string) { a = append(a, buf) })
	_, _ = p.WaitUntil(collect(&b, "THIRD"))
	if len(a) != 3 || len(b) != 0 {
		t.Errorf("wait then until: %q %q", a, b)
	}
}

// Source: ProcessTest::testFakeInvokedProcessCanBeStopped,
// testFakeInvokedProcessStopsInvokingOutputHandlerOnceStopped,
// testFakeInvokedProcessStopsInvokingOutputHandlerWhenStoppedFromWithinIt,
// testFakeInvokedProcessNeverTimesOut
func TestFakeStop(t *testing.T) {
	p := startFake(t, Describe().Output("STARTED").ExitCode(143).RunsFor(10))
	if !p.Running() || p.Stop(0) != 143 || p.Running() {
		t.Error("stop")
	}

	var out []string
	p = startFake(t, describe(10, "FIRST", "SECOND", "THIRD"), func(_ OutputType, buf string) { out = append(out, buf) })
	for p.Running() {
		p.Stop(0)
	}
	if fmt.Sprint(out) != "[FIRST\n]" {
		t.Errorf("output after stop: %q", out)
	}

	out = nil
	p = startFake(t, describe(10, "FIRST", "SECOND", "THIRD"))
	_, _ = p.WaitUntil(func(_ OutputType, buf string) bool {
		out = append(out, buf)
		p.Stop(0)
		return false
	})
	if fmt.Sprint(out) != "[FIRST\n]" {
		t.Errorf("stopped from the handler: %q", out)
	}

	p, _ = NewFactory().Fake(describe(10)).Timeout(1).Shell("sleep 100").Start(ctx)
	if p.EnsureNotTimedOut() != nil {
		t.Error("fake timed out")
	}
	fr := p.(*fakeRunning)
	_ = p.Signal(nil)
	if !fr.HasReceivedSignal(nil) {
		t.Error("signal not recorded")
	}
}

// Source: ProcessTest::testBasicFakeAssertions,
// testAssertRanWithFalsyCommandString, testAssertRanWithFalsyStartedCommandString
func TestFakeAssertions(t *testing.T) {
	f := NewFactory().Fake()
	mustRun(t, f.Shell("ls -la"))
	f.AssertRan(t, func(s Spec, r *Result) bool { return s.Line == "ls -la" && r.Successful() })
	f.AssertRanTimes(t, func(s Spec, _ *Result) bool { return s.Line == "ls -la" }, 1)
	f.AssertNotRan(t, func(s Spec) bool { return s.Line == "cat foo" })

	f = NewFactory().Fake()
	mustRun(t, f.Shell("0"))
	p, _ := f.Shell("0").Start(ctx)
	_, _ = p.Wait()
	f.AssertRan(t, "0")
	f.AssertRanTimes(t, "0", 2)
	f.AssertNotRan(t, "ls -la")
}

type recordingTB struct {
	failed []string
	TB
}

func (r *recordingTB) Helper() {}
func (r *recordingTB) Errorf(format string, args ...any) {
	r.failed = append(r.failed, fmt.Sprintf(format, args...))
}

// Source: ProcessTest::testAssertingProcessesRanInOrder,
// testAssertingProcessesRanInOrderFailsWhenOutOfOrder,
// testAssertingProcessesRanInOrderFailsWhenCountDiffers,
// testAssertingThatNothingRan
func TestAssertRanInOrder(t *testing.T) {
	f := NewFactory().Fake()
	f.AssertNothingRan(t)
	for _, c := range []string{"git fetch", "git reset --hard origin/main", "composer install --no-dev"} {
		mustRun(t, f.Shell(c))
	}
	f.AssertRanInOrder(t, "git fetch", "git reset --hard origin/main",
		func(s Spec) bool { return strings.HasPrefix(s.Line, "composer install") })

	rec := &recordingTB{}
	f = NewFactory().Fake()
	mustRun(t, f.Shell("composer install"))
	mustRun(t, f.Shell("git fetch"))
	f.AssertRanInOrder(rec, "git fetch", "composer install")
	f.AssertRanInOrder(rec, "git fetch")
	f.AssertNothingRan(rec)
	f.AssertRan(rec, "nope")
	f.AssertRanTimes(rec, "git fetch", 2)
	f.AssertNotRan(rec, "git fetch")
	f.AssertDidntRun(rec, "git fetch")
	if len(rec.failed) != 7 {
		t.Errorf("failures: %q", rec.failed)
	}
}

// Source: ProcessTest::testFakeAssertionsWithArrayCommands
func TestFakeAssertionsWithArgs(t *testing.T) {
	f := NewFactory().Fake()
	mustRun(t, f.Command("php", "artisan", "migrate"))
	mustRun(t, f.Shell("php artisan cache:clear"))
	f.AssertRan(t, []string{"php", "artisan", "migrate"})
	f.AssertRan(t, []string{"php", "artisan", "cache:clear"})
	f.AssertRanTimes(t, []string{"php", "artisan", "migrate"}, 1)
	f.AssertNotRan(t, []string{"php", "artisan", "migrate:rollback"})
	f.AssertDidntRun(t, []string{"php", "artisan", "migrate:rollback"})
	f.AssertRanInOrder(t, []string{"php", "artisan", "migrate"}, "php artisan cache:clear")
	defer func() {
		if recover() == nil {
			t.Error("bad matcher did not panic")
		}
	}()
	f.AssertRan(t, 42)
}

// Source: ProcessTest::testProcessWithMultipleEnvironmentVariablesAndSequences
func TestFakeEnvAndSequences(t *testing.T) {
	f := NewFactory().Fake(FakeMap{
		"printenv TEST_VAR OTHER_VAR": Sequence("test_value\nother_value", "new_test_value\nnew_other_value"),
	})
	r := mustRun(t, f.Env(map[string]string{"TEST_VAR": "test_value", "OTHER_VAR": "other_value"}).Shell("printenv TEST_VAR OTHER_VAR"))
	if r.Output() != "test_value\nother_value\n" {
		t.Error(r.Output())
	}
	r = mustRun(t, f.Env(map[string]string{"TEST_VAR": "new_test_value"}).Shell("printenv TEST_VAR OTHER_VAR"))
	if r.Output() != "new_test_value\nnew_other_value\n" {
		t.Error(r.Output())
	}
	f.AssertRanTimes(t, func(s Spec) bool { return strings.Contains(s.Line, "printenv") }, 2)
	f.AssertRan(t, func(s Spec) bool { return s.Env["TEST_VAR"] == "new_test_value" })
}

// Source: ProcessTest::testPendingProcessIsMacroable (macros are ➖; the
// options a macro would set are recorded)
func TestFakeRecordsOptions(t *testing.T) {
	f := NewFactory().Fake()
	mustRun(t, f.Timeout(10).IdleTimeout(5).Dir("/tmp").Input("in").Quietly().Env(map[string]string{"A": "1"}).Shell("printenv A"))
	f.AssertRan(t, func(s Spec) bool {
		return s.Env["A"] == "1" && s.Timeout == 10 && s.IdleTimeout == 5 && s.Dir == "/tmp" && s.Input == "in" && s.Quiet
	})
	if r := f.Recorded(); len(r) != 1 || r[0].Result == nil {
		t.Errorf("recorded %+v", r)
	}
}

// Fake replaces the default factory for one test.
func TestPackageFake(t *testing.T) {
	prev := Default()
	t.Run("faked", func(t *testing.T) {
		f := Fake(t, FakeMap{"git *": "ok"})
		if Default() != f {
			t.Fatal("default not replaced")
		}
		r, err := Shell("git status").Run(ctx)
		if err != nil || r.Output() != "ok\n" {
			t.Fatalf("%v %v", r, err)
		}
		_, _ = Command("git", "fetch").Run(ctx)
		_, _ = Dir(".").Shell("git a").Run(ctx)
		_, _ = Env(nil).Shell("git b").Run(ctx)
		_, _ = Timeout(0).Shell("git c").Run(ctx)
		_, _ = Input("x").Shell("git d").Run(ctx)
		_, _ = Quietly().Shell("git e").Run(ctx)
		f.AssertRanTimes(t, func(Spec) bool { return true }, 7)
	})
	if Default() != prev {
		t.Error("default not restored")
	}
	if SetDefault(nil) != prev || Default() == nil {
		t.Error("SetDefault(nil)")
	}
	SetDefault(prev)
}

// Output callbacks receive faked output line by line, and quiet fakes
// have none.
func TestFakeRunOutputCallback(t *testing.T) {
	f := NewFactory().Fake(FakeResult{Output: []string{"a", "b"}, ErrorOutput: "e"})
	var got []string
	mustRun(t, f.Shell("x")).Output()
	_, _ = f.Shell("x").Run(ctx, func(typ OutputType, buf string) { got = append(got, string(typ)+buf) })
	if fmt.Sprint(got) != fmt.Sprint([]string{"outa\n", "outb\n", "erre\n"}) {
		t.Errorf("got %q", got)
	}
	if _, err := f.New().Run(ctx); err == nil {
		t.Error("no command accepted")
	}
	if _, err := f.New().Start(ctx); err == nil {
		t.Error("no command started")
	}
}
