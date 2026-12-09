package console

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type greetCommand struct{ hidden bool }

func (*greetCommand) Signature() string {
	return "greet {name : Who to greet} {--y|yell : Shout the greeting}"
}
func (*greetCommand) Description() string { return "Greet someone" }
func (*greetCommand) Help() string        { return "Prints a greeting.\nTry --yell." }
func (c *greetCommand) Hidden() bool      { return c.hidden }
func (*greetCommand) Aliases() []string   { return []string{"hello"} }
func (*greetCommand) Handle(_ context.Context, io *IO) error {
	msg := "Hello " + io.Argument("name")
	if io.OptionBool("yell") {
		msg = strings.ToUpper(msg)
	}
	io.Info(msg)
	return nil
}

type isolatedCommand struct {
	cfg  Isolation
	runs atomic.Int32
	hold chan struct{}
}

func (*isolatedCommand) Signature() string      { return "jobs:prune" }
func (c *isolatedCommand) Isolation() Isolation { return c.cfg }
func (c *isolatedCommand) Handle(context.Context, *IO) error {
	c.runs.Add(1)
	if c.hold != nil {
		<-c.hold
	}
	return nil
}

type askingCommand struct{}

func (*askingCommand) Signature() string { return "make:thing {name : The name of the thing} {kind}" }
func (*askingCommand) MissingArgumentQuestions() map[string]string {
	return map[string]string{"kind": "Which kind?"}
}
func (*askingCommand) Handle(_ context.Context, io *IO) error {
	io.Line(io.Argument("name") + "/" + io.Argument("kind"))
	return nil
}

func newTestApp(t *testing.T) *Application {
	t.Helper()
	t.Setenv("COLUMNS", "80")
	a := New("Golara", "1.2.3")
	a.SetMutex(&FileMutex{Dir: t.TempDir()})
	if err := a.Register(&greetCommand{}); err != nil {
		t.Fatal(err)
	}
	return a
}

func run(a *Application, args ...string) (string, string, int) {
	var out, errOut bytes.Buffer
	code := a.Run(context.Background(), args, strings.NewReader(""), &out, &errOut)
	return out.String(), errOut.String(), code
}

func TestRunCommand(t *testing.T) {
	a := newTestApp(t)
	out, _, code := run(a, "greet", "Taylor", "--yell")
	if code != 0 || out != "HELLO TAYLOR\n" {
		t.Errorf("code=%d out=%q", code, out)
	}
	// Global options may come before the command name.
	out, _, _ = run(a, "--no-ansi", "-n", "hello", "Abigail")
	if out != "Hello Abigail\n" {
		t.Errorf("alias run = %q", out)
	}
	out, _, _ = run(a, "--ansi", "greet", "x")
	if !strings.Contains(out, "\x1b[32m") {
		t.Errorf("--ansi ignored: %q", out)
	}
	out, _, _ = run(a, "greet", "x", "-q")
	if out != "" {
		t.Errorf("quiet output = %q", out)
	}
}

func TestRunErrors(t *testing.T) {
	a := newTestApp(t)
	_, errOut, code := run(a, "nope")
	if code != 1 || !strings.Contains(errOut, `ERROR  Command "nope" is not defined.`) {
		t.Errorf("code=%d err=%q", code, errOut)
	}
	_, errOut, code = run(a, "greet")
	if code != 1 || !strings.Contains(errOut, `Not enough arguments (missing: "name").`) || !strings.Contains(errOut, "greet [options] [--] <name>") {
		t.Errorf("code=%d err=%q", code, errOut)
	}
}

func TestListAndHelp(t *testing.T) {
	a := newTestApp(t)
	a.Closure("cache:clear", func(context.Context, *IO) error { return nil }).Describe("Flush the cache")
	a.Closure("cache:forget {key}", func(context.Context, *IO) error { return nil })
	a.Closure("secret", func(context.Context, *IO) error { return nil }).Hide()

	out, _, code := run(a)
	for _, want := range []string{
		"Golara 1.2.3\n", "Usage:\n  command [options] [arguments]",
		"  -h, --help", "  -v|vv|vvv, --verbose", "      --ansi|--no-ansi", "      --env[=ENV]",
		"Available commands:\n", "  greet ", "Greet someone", "  help ", "  list ",
		" cache\n  cache:clear ", "Flush the cache",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("list missing %q:\n%s", want, out)
		}
	}
	if code != 0 || strings.Contains(out, "secret") {
		t.Errorf("code=%d, hidden command listed", code)
	}
	if strings.Index(out, "  greet") > strings.Index(out, " cache\n") {
		t.Error("commands without a namespace should come first")
	}

	out, _, _ = run(a, "list", "cache")
	if !strings.Contains(out, `Available commands for the "cache" namespace:`) || strings.Contains(out, "greet") {
		t.Errorf("namespace list:\n%s", out)
	}
	out, _, _ = run(a, "list", "--raw")
	if !strings.Contains(out, "cache:clear  Flush the cache\n") || strings.Contains(out, "Usage") {
		t.Errorf("raw list:\n%s", out)
	}
	_, errOut, code := run(a, "list", "nope")
	if code != 1 || !strings.Contains(errOut, `There are no commands defined in the "nope" namespace.`) {
		t.Errorf("unknown namespace: %d %q", code, errOut)
	}

	for _, args := range [][]string{{"help", "greet"}, {"greet", "--help"}, {"gr", "-h"}} {
		out, _, code = run(a, args...)
		for _, want := range []string{
			"Description:\n  Greet someone", "Usage:\n  greet [options] [--] <name>\n  hello\n",
			"Arguments:\n  name ", "Who to greet", "  -y, --yell ", "Shout the greeting",
			"Help:\n  Prints a greeting.\n  Try --yell.",
		} {
			if code != 0 || !strings.Contains(out, want) {
				t.Errorf("%v: help missing %q:\n%s", args, want, out)
			}
		}
	}
	out, _, _ = run(a, "help")
	if !strings.Contains(out, "Display help for a command") || !strings.Contains(out, `[default: "help"]`) {
		t.Errorf("help help:\n%s", out)
	}
	_, errOut, code = run(a, "help", "nope")
	if code != 1 || !strings.Contains(errOut, "not defined") {
		t.Errorf("help nope: %d %q", code, errOut)
	}

	out, _, _ = run(a, "--version")
	if out != "Golara 1.2.3\n" {
		t.Errorf("version = %q", out)
	}
	if New("Bare", "").longVersion() != "Bare" {
		t.Error("longVersion without version")
	}
	if a.Name() != "Golara" || a.Version() != "1.2.3" {
		t.Error("Name/Version")
	}
}

func TestHelpShowsDefaultsAndArrays(t *testing.T) {
	a := newTestApp(t)
	a.Closure("queue:work {connection=redis} {--queue=*default,high}", func(context.Context, *IO) error { return nil })
	out, _, _ := run(a, "queue:work", "--help")
	if !strings.Contains(out, `[default: "redis"]`) || !strings.Contains(out, `[default: ["default","high"]]`) ||
		!strings.Contains(out, "(multiple values allowed)") {
		t.Errorf("help:\n%s", out)
	}
}

func TestFindAbbreviationsAndAliases(t *testing.T) {
	// Source: ConsoleApplicationTest::testResolvingCommandsWithAliasViaProperty
	a := newTestApp(t)
	for _, n := range []string{"migrate:status", "migrate:fresh", "make:model"} {
		a.Closure(n, func(context.Context, *IO) error { return nil })
	}
	tests := []struct {
		name string
		want string
		err  string
	}{
		{"greet", "greet", ""},
		{"hello", "greet", ""},
		{"mi:st", "migrate:status", ""},
		{"ma:m", "make:model", ""},
		{"m:f", "migrate:fresh", ""},
		{"mi", "", `Command "mi" is not defined.`},
		{"m:", "", `Command "m:" is ambiguous (make:model, migrate:fresh, migrate:status).`},
	}
	for _, tt := range tests {
		c, err := a.Find(tt.name)
		if tt.err != "" {
			var nf *CommandNotFoundError
			if !errors.As(err, &nf) || err.Error() != tt.err {
				t.Errorf("Find(%q) err = %v", tt.name, err)
			}
			continue
		}
		d, _ := Parse(c.Signature())
		if err != nil || d.Name != tt.want {
			t.Errorf("Find(%q) = %v, %v", tt.name, d.Name, err)
		}
	}
	if !a.Has("hello") || a.Has("mi:st") {
		t.Error("Has should match names and aliases exactly")
	}
	if d, err := a.Definition("greet"); err != nil || d.Name != "greet" {
		t.Error("Definition")
	}
	if _, err := a.Definition("nope"); err == nil {
		t.Error("Definition of unknown command")
	}
	names := []string{}
	for _, c := range a.Commands() {
		names = append(names, MustParse(c.Signature()).Name)
	}
	if !slices.IsSorted(names) || len(names) != 6 {
		t.Errorf("Commands() = %v", names)
	}
}

func TestRegisterErrors(t *testing.T) {
	a := New("x", "")
	if err := a.Register(NewClosure("", nil)); !errors.Is(err, ErrEmptySignature) {
		t.Errorf("err = %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("Closure with an empty signature should panic")
		}
	}()
	a.Closure(" ", nil)
}

func TestCall(t *testing.T) {
	// Source: ConsoleApplicationTest::testCallFullyStringCommandLine
	a := newTestApp(t)
	out, code, err := a.Call(context.Background(), "greet", "Taylor")
	if err != nil || code != 0 || out != "Hello Taylor\n" {
		t.Errorf("Call = %q, %d, %v", out, code, err)
	}
	out, _, _ = a.Call(context.Background(), `greet "Taylor Otwell" --yell`)
	if out != "HELLO TAYLOR OTWELL\n" {
		t.Errorf("full command line = %q", out)
	}
	if code, err := a.CallSilently(context.Background(), "greet", "x"); code != 0 || err != nil {
		t.Errorf("CallSilently = %d, %v", code, err)
	}
	var nf *CommandNotFoundError
	if _, code, err := a.Call(context.Background(), "nope"); code != 1 || !errors.As(err, &nf) {
		t.Errorf("unknown command = %d, %v", code, err)
	}
	var ie *InputError
	if _, _, err := a.Call(context.Background(), "greet", "--bogus"); !errors.As(err, &ie) {
		t.Errorf("bad option err = %v", err)
	}
}

func TestExitCodesAndErrors(t *testing.T) {
	a := newTestApp(t)
	boom := errors.New("database is down")
	a.Closure("ok", func(context.Context, *IO) error { return Exit(0) })
	a.Closure("exit3", func(context.Context, *IO) error { return Exit(3) })
	a.Closure("fail", func(context.Context, *IO) error { return Fail("Could not [sync] %d users", 5) })
	a.Closure("boom", func(context.Context, *IO) error { return boom })

	tests := []struct {
		name string
		code int
		out  string
		err  error
	}{
		{"ok", 0, "", nil},
		{"exit3", 3, "", nil},
		{"fail", 1, "   ERROR  Could not [sync] 5 users.", nil},
		{"boom", 1, "   ERROR  database is down.", boom},
	}
	for _, tt := range tests {
		out, code, err := a.Call(context.Background(), tt.name)
		if code != tt.code || !strings.Contains(out, tt.out) {
			t.Errorf("%s: code=%d out=%q", tt.name, code, out)
		}
		if tt.err != nil && !errors.Is(err, tt.err) {
			t.Errorf("%s: err = %v", tt.name, err)
		}
	}
	if ExitCode(nil) != 0 || ExitCode(Exit(7)) != 7 || ExitCode(boom) != 1 || Exit(7).Error() != "exit status 7" {
		t.Error("ExitCode")
	}
	var fe *FailError
	if err := Fail("x"); !errors.As(err, &fe) || err.Error() != "x" {
		t.Error("Fail")
	}
}

func TestNestedCall(t *testing.T) {
	a := newTestApp(t)
	a.Closure("outer", func(ctx context.Context, io *IO) error {
		io.Line("before")
		if code, err := io.Call(ctx, "greet", "inner"); code != 0 || err != nil {
			return err
		}
		if code, _ := io.CallSilently(ctx, "greet", "silent"); code != 0 {
			return Exit(code)
		}
		io.Line("after")
		return nil
	})
	out, code, err := a.Call(context.Background(), "outer")
	if code != 0 || err != nil || out != "before\nHello inner\nafter\n" {
		t.Errorf("nested = %q, %d, %v", out, code, err)
	}
}

func TestPrompterIntegration(t *testing.T) {
	a := newTestApp(t)
	a.Closure("deploy", func(_ context.Context, io *IO) error {
		ok, err := io.Confirm("Deploy to production?", false)
		if err != nil {
			return err
		}
		if !ok {
			return Fail("Cancelled")
		}
		env, err := io.Choice("Which region?", []string{"eu", "us"}, "eu")
		if err != nil {
			return err
		}
		io.Line("deployed to " + env)
		return nil
	})

	// Without a prompter, Call is not interactive and defaults apply.
	out, code, _ := a.Call(context.Background(), "deploy")
	if code != 1 || !strings.Contains(out, "Cancelled") {
		t.Errorf("non-interactive = %q, %d", out, code)
	}

	f := NewFakePrompter().ExpectConfirmation("Deploy to production?", true).ExpectChoice("Which region?", "us")
	a.SetPrompter(f)
	out, code, _ = a.Call(context.Background(), "deploy")
	if code != 0 || out != "deployed to us\n" || f.Verify() != nil {
		t.Errorf("faked = %q, %d, %v", out, code, f.Verify())
	}

	// Run reads answers from stdin.
	b := newTestApp(t)
	b.Closure("ask", func(_ context.Context, io *IO) error {
		name, err := io.Ask("Name?", "")
		io.Line("got " + name)
		return err
	})
	var stdout bytes.Buffer
	code = b.Run(context.Background(), []string{"ask"}, strings.NewReader("Nuno\n"), &stdout, &stdout)
	if code != 0 || !strings.Contains(stdout.String(), "got Nuno") {
		t.Errorf("stdin answer = %q", stdout.String())
	}
	stdout.Reset()
	code = b.Run(context.Background(), []string{"ask", "-n"}, strings.NewReader("Nuno\n"), &stdout, &stdout)
	if code != 0 || stdout.String() != "got \n" {
		t.Errorf("-n answer = %q", stdout.String())
	}
}

func TestPromptsForMissingInput(t *testing.T) {
	// Source: ConsoleApplicationTest::testCommandInputPromptsWhenRequiredArgumentIsMissing,
	// testCommandInputDoesntPromptWhenRequiredArgumentIsPassed
	a := newTestApp(t)
	if err := a.Register(&askingCommand{}); err != nil {
		t.Fatal(err)
	}
	f := NewFakePrompter().ExpectQuestion("What is the name of the thing?", "Widget").ExpectQuestion("Which kind?", "gadget")
	a.SetPrompter(f)
	out, code, err := a.Call(context.Background(), "make:thing")
	if code != 0 || err != nil || out != "Widget/gadget\n" || f.Verify() != nil {
		t.Errorf("prompted = %q, %d, %v, %v", out, code, err, f.Verify())
	}

	out, _, _ = a.Call(context.Background(), "make:thing", "A", "B")
	if out != "A/B\n" {
		t.Errorf("not prompted = %q", out)
	}

	// An empty answer is still missing.
	a.SetPrompter(NewFakePrompter().ExpectQuestion("What is the name of the thing?", ""))
	if _, code, _ := a.Call(context.Background(), "make:thing"); code != 1 {
		t.Error("empty answer accepted")
	}
	// A prompt error is reported.
	a.SetPrompter(NewFakePrompter())
	if _, code, _ := a.Call(context.Background(), "make:thing"); code != 1 {
		t.Error("prompt error not reported")
	}
	// Non-interactive runs fail as usual.
	a.SetPrompter(nil)
	if _, code, _ := a.Call(context.Background(), "make:thing"); code != 1 {
		t.Error("non-interactive run prompted")
	}
}

func TestPromptForMissingArrayArgument(t *testing.T) {
	a := newTestApp(t)
	a.Closure("tag {names*}", func(_ context.Context, io *IO) error {
		io.Line(strings.Join(io.ArgumentArray("names"), "|"))
		return nil
	})
	// Closures do not prompt; wrap one that does.
	if err := a.Register(&promptingTag{}); err != nil {
		t.Fatal(err)
	}
	a.SetPrompter(NewFakePrompter().ExpectQuestion("What is the tags?", "a b"))
	out, _, _ := a.Call(context.Background(), "tags")
	if out != "a|b\n" {
		t.Errorf("array prompt = %q", out)
	}
}

type promptingTag struct{}

func (*promptingTag) Signature() string                           { return "tags {tags*}" }
func (*promptingTag) MissingArgumentQuestions() map[string]string { return nil }
func (*promptingTag) Handle(_ context.Context, io *IO) error {
	io.Line(strings.Join(io.ArgumentArray("tags"), "|"))
	return nil
}

func TestIsolatedCommands(t *testing.T) {
	// Source: CommandMutexTest::testCanRunIsolatedCommandIfNotBlocked,
	// testCannotRunIsolatedCommandIfBlocked, testCanRunCommandAgainAfterOtherCommandFinished,
	// testCanRunCommandAgainNonAutomated
	a := newTestApp(t)
	cmd := &isolatedCommand{hold: make(chan struct{})}
	if err := a.Register(cmd); err != nil {
		t.Fatal(err)
	}

	// Without --isolated, runs are not guarded.
	close(cmd.hold)
	if _, code, _ := a.Call(context.Background(), "jobs:prune"); code != 0 || cmd.runs.Load() != 1 {
		t.Fatal("plain run failed")
	}

	cmd.hold = make(chan struct{})
	done := make(chan int)
	go func() {
		_, code, _ := a.Call(context.Background(), "jobs:prune", "--isolated")
		done <- code
	}()
	waitFor(t, func() bool { return cmd.runs.Load() == 2 })

	out, code, _ := a.Call(context.Background(), "jobs:prune", "--isolated")
	if code != 0 || !strings.Contains(out, "The [jobs:prune] command is already running.") || cmd.runs.Load() != 2 {
		t.Errorf("blocked run = %q, %d", out, code)
	}
	if _, code, _ := a.Call(context.Background(), "jobs:prune", "--isolated=12"); code != 12 {
		t.Errorf("--isolated=12 exit code = %d", code)
	}

	close(cmd.hold)
	if code := <-done; code != 0 {
		t.Errorf("holder exit = %d", code)
	}
	if _, code, _ := a.Call(context.Background(), "jobs:prune", "--isolated"); code != 0 || cmd.runs.Load() != 3 {
		t.Error("could not run again after the lock was released")
	}
}

func TestIsolationConfig(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t)
	m := &FileMutex{Dir: dir}
	a.SetMutex(m)
	cmd := &isolatedCommand{cfg: Isolation{Always: true, ExitCode: 9, ID: "tenant-1", TTL: time.Minute}}
	if err := a.Register(cmd); err != nil {
		t.Fatal(err)
	}
	release, ok, err := m.Acquire(context.Background(), "framework/command-jobs:prune-tenant-1", time.Minute)
	if err != nil || !ok {
		t.Fatal("pre-acquire failed")
	}
	if _, code, _ := a.Call(context.Background(), "jobs:prune"); code != 9 || cmd.runs.Load() != 0 {
		t.Errorf("Always isolation: code=%d runs=%d", code, cmd.runs.Load())
	}
	release()
	if _, code, _ := a.Call(context.Background(), "jobs:prune"); code != 0 || cmd.runs.Load() != 1 {
		t.Error("run after release failed")
	}

	// A mutex error is reported.
	a.SetMutex(errMutex{})
	if _, code, err := a.Call(context.Background(), "jobs:prune"); code != 1 || err == nil {
		t.Errorf("mutex error: %d %v", code, err)
	}
}

type errMutex struct{}

func (errMutex) Acquire(context.Context, string, time.Duration) (func(), bool, error) {
	return nil, false, errors.New("lock store down")
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestFileMutex(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	m := &FileMutex{Dir: filepath.Join(t.TempDir(), "locks"), Now: func() time.Time { return now }}
	ctx := context.Background()

	release, ok, err := m.Acquire(ctx, "framework/command-x", time.Minute)
	if err != nil || !ok || !m.Held("framework/command-x") {
		t.Fatalf("first acquire: %v %v", ok, err)
	}
	if _, ok, _ := m.Acquire(ctx, "framework/command-x", time.Minute); ok {
		t.Error("second acquire succeeded")
	}
	// After the TTL the stale lock is taken over.
	now = now.Add(2 * time.Minute)
	if m.Held("framework/command-x") {
		t.Error("expired lock reported as held")
	}
	release2, ok, err := m.Acquire(ctx, "framework/command-x", 0)
	if err != nil || !ok {
		t.Fatalf("takeover: %v %v", ok, err)
	}
	release2()
	release() // releasing twice is harmless
	if m.Held("framework/command-x") {
		t.Error("lock still held after release")
	}

	// An unreadable lock file is kept.
	path := m.path("garbled")
	if err := os.WriteFile(path, []byte("not a number"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := m.Acquire(ctx, "garbled", time.Minute); ok {
		t.Error("garbled lock taken over")
	}

	// A directory that cannot be created is an error.
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := (&FileMutex{Dir: filepath.Join(file, "sub")}).Acquire(ctx, "x", time.Minute); err == nil {
		t.Error("expected an error for a bad directory")
	}
	if (&FileMutex{}).now().IsZero() {
		t.Error("default clock")
	}
}

func TestTrap(t *testing.T) {
	// Source: CommandTrapTest::testTrapWhenAvailable, testUntrap, testNestedTraps; SignalsTest::testRegister
	var mu chanSet
	restore := fakeSignals(&mu)
	defer restore()

	var first, second atomic.Int32
	untrap1 := Trap(func(os.Signal) { first.Add(1) })
	untrap2 := Trap(func(os.Signal) { second.Add(1) }, syscall.SIGTERM)
	mu.send(syscall.SIGTERM)
	waitFor(t, func() bool { return first.Load() == 1 && second.Load() == 1 })
	mu.send(os.Interrupt)
	waitFor(t, func() bool { return first.Load() == 2 })
	if second.Load() != 1 {
		t.Error("second trap got os.Interrupt")
	}

	untrap1()
	untrap1()
	mu.send(syscall.SIGTERM)
	waitFor(t, func() bool { return second.Load() == 2 })
	if first.Load() != 2 {
		t.Error("untrapped handler still runs")
	}
	untrap2()
	if mu.count() != 0 {
		t.Errorf("%d channels still registered", mu.count())
	}
}

func TestIOTrapIsRemovedAfterCommand(t *testing.T) {
	var set chanSet
	restore := fakeSignals(&set)
	defer restore()
	a := newTestApp(t)
	a.Closure("long", func(_ context.Context, io *IO) error {
		io.Trap(func(os.Signal) {})
		io.Trap(func(os.Signal) {}, os.Interrupt)
		if set.count() != 2 {
			return Fail("traps not registered")
		}
		return nil
	})
	if out, code, _ := a.Call(context.Background(), "long"); code != 0 {
		t.Fatal(out)
	}
	if set.count() != 0 {
		t.Errorf("%d traps left after the command", set.count())
	}
}

func TestSplitCommandLine(t *testing.T) {
	tests := map[string][]string{
		`migrate --force`:             {"migrate", "--force"},
		`greet "Taylor Otwell" 'x y'`: {"greet", "Taylor Otwell", "x y"},
		`a\ b  c`:                     {"a b", "c"},
		`say ""`:                      {"say", ""},
		"tab\tsep\nnl":                {"tab", "sep", "nl"},
		`'single \ keeps' "dbl \" q"`: {`single \ keeps`, `dbl " q`},
	}
	for in, want := range tests {
		if got := SplitCommandLine(in); !slices.Equal(got, want) {
			t.Errorf("SplitCommandLine(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitCommand(t *testing.T) {
	tests := []struct {
		args []string
		name string
		rest []string
	}{
		{[]string{"-n", "greet", "x"}, "greet", []string{"-n", "x"}},
		{[]string{"--env", "testing", "greet"}, "greet", []string{"--env", "testing"}},
		{[]string{"--", "greet"}, "", []string{"--", "greet"}},
		{[]string{"-v"}, "", []string{"-v"}},
	}
	for _, tt := range tests {
		name, rest := splitCommand(tt.args)
		if name != tt.name || !slices.Equal(rest, tt.rest) {
			t.Errorf("splitCommand(%q) = %q %q", tt.args, name, rest)
		}
	}
}

func TestClosureCommand(t *testing.T) {
	c := NewClosure("x", func(context.Context, *IO) error { return nil }).
		Describe("desc").WithHelp("help").Hide().Alias("y", "z")
	if c.Description() != "desc" || c.Help() != "help" || !c.Hidden() || !slices.Equal(c.Aliases(), []string{"y", "z"}) || c.Signature() != "x" {
		t.Errorf("closure = %+v", c)
	}
}

func TestVerbosityFromRun(t *testing.T) {
	a := newTestApp(t)
	a.Closure("v", func(_ context.Context, io *IO) error {
		io.Line(map[Verbosity]string{
			VerbosityQuiet: "quiet", VerbosityNormal: "normal", VerbosityVerbose: "verbose",
			VerbosityVeryVerbose: "very", VerbosityDebug: "debug",
		}[io.Verbosity()])
		return nil
	})
	for args, want := range map[string]string{"v": "normal\n", "v -v": "verbose\n", "v -vv": "very\n", "v -vvv": "debug\n", "v -vvv -vv": "debug\n"} {
		out, _, _ := run(a, strings.Fields(args)...)
		if out != want {
			t.Errorf("%s: %q", args, out)
		}
	}
}
