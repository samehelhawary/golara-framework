package console

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type afterCmd struct {
	got   string
	err   error
	flags string
}

func (*afterCmd) Signature() string { return "after {name} {--flag} {--val=} {--arr=*}" }

func (*afterCmd) MissingArgumentQuestions() map[string]string {
	return map[string]string{"name": "Name?"}
}

func (c *afterCmd) AfterPromptingForMissingArguments(io *IO) error {
	if c.err != nil {
		return c.err
	}
	io.SetOption("flag", "1")
	io.SetOption("val", "x")
	io.SetOption("arr", "a")
	io.SetOption("missing", "1")
	return nil
}

func (c *afterCmd) Handle(_ context.Context, io *IO) error {
	c.got = io.Argument("name")
	c.flags = strings.Join([]string{
		boolStr(io.OptionBool("flag")), io.Option("val"), strings.Join(io.OptionArray("arr"), ","), boolStr(io.OptionGiven("val")),
	}, "|")
	return nil
}

func boolStr(b bool) string {
	if b {
		return "y"
	}
	return "n"
}

func TestAfterPromptingForMissingArguments(t *testing.T) {
	c := &afterCmd{}
	app := New("t", "1")
	if err := app.Register(c); err != nil {
		t.Fatal(err)
	}
	app.SetPrompter(NewFakePrompter().ExpectQuestion("Name?", "Foo"))
	if _, code, err := app.Call(context.Background(), "after"); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	if c.got != "Foo" || c.flags != "y|x|a|y" {
		t.Errorf("got %q %q", c.got, c.flags)
	}

	// Not asked when the argument is given.
	c2 := &afterCmd{}
	_ = app.Register(c2)
	if _, code, _ := app.Call(context.Background(), "after", "Bar"); code != 0 || c2.flags != "n|||n" {
		t.Errorf("code %d flags %q", code, c2.flags)
	}

	// An error fails the command.
	c3 := &afterCmd{err: errors.New("boom")}
	_ = app.Register(c3)
	app.SetPrompter(NewFakePrompter().ExpectQuestion("Name?", "Foo"))
	if _, code, _ := app.Call(context.Background(), "after"); code == 0 || c3.got != "" {
		t.Errorf("code %d", code)
	}
}

func TestSetOptionClearsFlag(t *testing.T) {
	in := bind(t, "x {--flag}", "--flag")
	in.SetOption("flag", "0")
	if in.OptionBool("flag") || in.OptionGiven("flag") {
		t.Error("flag still set")
	}
}
