package console

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/events"
)

type eventsTestCommand struct {
	calls func(ctx context.Context, io *IO) error
}

func (*eventsTestCommand) Signature() string {
	return "command-events-test-command {firstname} {lastname} {--occupation=}"
}
func (*eventsTestCommand) Description() string { return "" }
func (c *eventsTestCommand) Handle(ctx context.Context, io *IO) error {
	if c.calls != nil {
		return c.calls(ctx, io)
	}
	return nil
}

func TestCommandEventsReceiveParsedInput(t *testing.T) {
	// Source: CommandEventsTest::testCommandEventsReceiveParsedInput
	// (foreground with array, foreground with string)
	for _, call := range []func(a *Application){
		func(a *Application) {
			_, _, _ = a.Call(context.Background(), "command-events-test-command", "taylor", "otwell", "--occupation=coding")
		},
		func(a *Application) {
			_, _, _ = a.Call(context.Background(), "command-events-test-command taylor otwell --occupation=coding")
		},
		func(a *Application) {
			a.Run(context.Background(), []string{"command-events-test-command", "taylor", "otwell", "--occupation", "coding"}, strings.NewReader(""), &strings.Builder{}, &strings.Builder{})
		},
	} {
		a := New("test", "1")
		if err := a.Register(&eventsTestCommand{}); err != nil {
			t.Fatal(err)
		}
		d := events.New()
		a.SetEvents(d)
		var log []string
		events.Listen(d, func(_ context.Context, e CommandStarting) error {
			log = append(log, "CommandStarting", e.Input.Argument("firstname"), e.Input.Argument("lastname"), e.Input.Option("occupation"))
			return nil
		})
		events.Listen(d, func(_ context.Context, e CommandFinished) error {
			log = append(log, "CommandFinished", e.Input.Argument("firstname"), e.Input.Argument("lastname"), e.Input.Option("occupation"))
			return nil
		})
		call(a)
		want := "CommandStarting taylor otwell coding CommandFinished taylor otwell coding"
		if got := strings.Join(log, " "); got != want {
			t.Errorf("log = %q", got)
		}
	}
}

func TestCommandFinishedExitCode(t *testing.T) {
	a := New("test", "1")
	fail := &eventsTestCommand{calls: func(context.Context, *IO) error { return Exit(3) }}
	if err := a.Register(fail); err != nil {
		t.Fatal(err)
	}
	// No SetEvents: the dispatcher in ctx.
	d := events.New()
	f := events.Fake(t, d)
	ctx := events.WithDispatcher(context.Background(), d)
	if _, code, _ := a.Call(ctx, "command-events-test-command a b"); code != 3 {
		t.Fatalf("code = %d", code)
	}
	events.AssertDispatched(t, f, func(e CommandStarting) bool { return e.Command == "command-events-test-command" && e.Output != nil })
	events.AssertDispatched(t, f, func(e CommandFinished) bool { return e.ExitCode == 3 })
	// Invalid input never starts the command: no events.
	_, _, _ = a.Call(ctx, "command-events-test-command")
	events.AssertDispatchedOnce[CommandStarting](t, f)
}

// Commands a command calls itself do not dispatch events, as with the
// source's Command::call.
func TestNestedCallsDispatchNoEvents(t *testing.T) {
	a := New("test", "1")
	a.Closure("inner", func(context.Context, *IO) error { return nil })
	outer := &eventsTestCommand{calls: func(ctx context.Context, io *IO) error {
		if _, err := io.Call(ctx, "inner"); err != nil {
			return err
		}
		_, err := io.CallSilently(ctx, "inner")
		return err
	}}
	if err := a.Register(outer); err != nil {
		t.Fatal(err)
	}
	d := events.New()
	a.SetEvents(d)
	f := events.Fake(t, d)
	if _, code, err := a.Call(context.Background(), "command-events-test-command x y"); code != 0 {
		t.Fatalf("code %d: %v", code, err)
	}
	events.AssertDispatchedOnce[CommandStarting](t, f)
	events.AssertDispatchedOnce[CommandFinished](t, f)
	events.AssertNotDispatched(t, f, func(e CommandStarting) bool { return e.Command == "inner" })
}

func TestCommandEventListenerErrors(t *testing.T) {
	ran := false
	a := New("test", "1")
	if err := a.Register(&eventsTestCommand{calls: func(context.Context, *IO) error { ran = true; return nil }}); err != nil {
		t.Fatal(err)
	}
	d := events.New()
	a.SetEvents(d)
	events.Listen(d, func(context.Context, CommandStarting) error { return errors.New("not now") })
	var finished []int
	events.Listen(d, func(_ context.Context, e CommandFinished) error { finished = append(finished, e.ExitCode); return nil })
	out, code, err := a.Call(context.Background(), "command-events-test-command a b")
	if ran || code != 1 || err == nil || !strings.Contains(out, "not now") || len(finished) != 1 || finished[0] != 1 {
		t.Fatalf("ran %v code %d err %v out %q finished %v", ran, code, err, out, finished)
	}

	d = events.New()
	a.SetEvents(d)
	events.Listen(d, func(context.Context, CommandFinished) error { return errors.New("after") })
	out, code, err = a.Call(context.Background(), "command-events-test-command a b")
	if code != 1 || err == nil || !strings.Contains(out, "after") {
		t.Fatalf("finished error: code %d err %v out %q", code, err, out)
	}
}
