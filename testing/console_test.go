package testing

import (
	"context"
	"strconv"
	"strings"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// consoleCommands port the commands of the source framework's
// tests/Integration/Testing/ArtisanCommandTest.
func consoleCommands() []console.Command {
	return []console.Command{
		console.NewClosure("survey", func(_ context.Context, io *console.IO) error {
			name, err := io.Ask("What is your name?", "")
			if err != nil {
				return err
			}
			lang, err := io.Choice("Which language do you prefer?", []string{"PHP", "Ruby", "Python"}, "")
			if err != nil {
				return err
			}
			io.Line("Your name is " + name + " and you prefer " + lang + ".")
			return nil
		}),
		console.NewClosure("slim", func(_ context.Context, io *console.IO) error {
			for _, q := range []string{"Who?", "What?", "Huh?"} {
				a, err := io.Ask(q, "")
				if err != nil {
					return err
				}
				io.Line(a)
			}
			return nil
		}),
		console.NewClosure("interactions", func(_ context.Context, io *console.IO) error {
			if _, err := io.Ask("What is your name?", ""); err != nil {
				return err
			}
			if _, err := io.Choice("Which language do you prefer?", []string{"PHP", "PHP", "PHP"}, ""); err != nil {
				return err
			}
			io.Table([]string{"Name", "Email"}, [][]string{{"Taylor Otwell", "taylor@laravel.com"}})
			_, err := io.Confirm("Do you want to continue?", true)
			return err
		}),
		console.NewClosure("pick", func(_ context.Context, io *console.IO) error {
			got, err := io.MultiChoice("Which?", []string{"a", "b", "c"}, nil)
			if err != nil {
				return err
			}
			secret, err := io.Secret("Password?")
			if err != nil {
				return err
			}
			io.Line(strings.Join(got, "+") + ":" + secret)
			return nil
		}),
		console.NewClosure("exit {code}", func(_ context.Context, io *console.IO) error {
			code, _ := strconv.Atoi(io.Argument("code"))
			return console.Exit(code)
		}),
		console.NewClosure("contains", func(_ context.Context, io *console.IO) error {
			io.Line("My name is Taylor Otwell")
			return nil
		}),
		console.NewClosure("zero", func(_ context.Context, io *console.IO) error {
			io.Line("0")
			return nil
		}),
		console.NewClosure("swallow", func(_ context.Context, io *console.IO) error {
			_, _ = io.Ask("Who?", "")
			return nil
		}),
		console.NewClosure("now", func(ctx context.Context, io *console.IO) error {
			io.Line(chrono.Now(ctx).UTC().Format("2006-01-02"))
			return nil
		}),
	}
}

func consoleApp(t *stdtesting.T) *App {
	t.Helper()
	return NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithCommands(consoleCommands()...)
	})
}

// Source: ArtisanCommandTest (tests/Integration/Testing).
func TestPendingCommandPasses(t *stdtesting.T) {
	app := consoleApp(t)
	f := record(t)
	app.t = f

	f.expectPass(t, func() {
		app.Command("survey").
			ExpectsQuestion("What is your name?", "Taylor Otwell").
			ExpectsQuestion("Which language do you prefer?", "PHP").
			ExpectsOutput("Your name is Taylor Otwell and you prefer PHP.").
			DoesntExpectOutput("Your name is Taylor Otwell and you prefer Ruby.").
			AssertExitCode(0)
	})
	// test_console_command_that_passes_with_repeating_output
	f.expectPass(t, func() {
		app.Command("slim").
			ExpectsQuestion("Who?", "Taylor").ExpectsQuestion("What?", "Taylor").ExpectsQuestion("Huh?", "Taylor").
			ExpectsOutput("Taylor").DoesntExpectOutput("Otwell").ExpectsOutput("Taylor").ExpectsOutput("Taylor").
			AssertSuccessful()
	})
	// test_console_command_that_passes_if_expected_output_repeats_after_later_output
	f.expectPass(t, func() {
		app.Command("slim").
			ExpectsQuestion("Who?", "Taylor").ExpectsQuestion("What?", "Otwell").ExpectsQuestion("Huh?", "Taylor").
			ExpectsOutput("Taylor").ExpectsOutput("Otwell").AssertOk()
	})
	// test_console_command_that_passes_with_expected_table, ..._if_expects_output_and_there_is_interactions
	f.expectPass(t, func() {
		app.Command("interactions").
			ExpectsOutput().
			ExpectsQuestion("What is your name?", "Taylor Otwell").
			ExpectsChoice("Which language do you prefer?", "PHP", "PHP", "PHP", "PHP").
			ExpectsTable([]string{"Name", "Email"}, [][]string{{"Taylor Otwell", "taylor@laravel.com"}}).
			ExpectsConfirmation("Do you want to continue?", true).
			AssertExitCode(0)
	})
	f.expectPass(t, func() {
		app.Command("contains").ExpectsOutputToContain("Taylor Otwell").AssertExitCode(0)
		app.Command("exit", "0").DoesntExpectOutput().ExpectsNoOutput().AssertSuccessful()
		app.Command("exit 3").AssertFailed().AssertNotExitCode(0)
		app.Command("pick").ExpectsMultiChoice("Which?", []string{"a", "c"}, "c", "b", "a").
			ExpectsQuestion("Password?", "s3cret").ExpectsOutput("a+c:s3cret").AssertOk()
		app.Command("survey").
			ExpectsQuestion("What is your name?", "T").
			ExpectsChoiceStrict("Which language do you prefer?", "Ruby", "PHP", "Ruby", "Python").
			ExpectsOutput("Your name is T and you prefer Ruby.").Run()
	})
	p := app.Command("contains")
	if p.Execute() != 0 || p.Run() != 0 || !strings.Contains(p.Output(), "Taylor") {
		t.Errorf("Run/Output = %q", p.Output())
	}
	out, code := app.RunCommand("contains")
	if code != 0 || strings.TrimSpace(out) != "My name is Taylor Otwell" {
		t.Errorf("RunCommand = %q %d", out, code)
	}
	if out, code := app.RunCommand("exit", "2"); code != 2 || out != "" {
		t.Errorf("RunCommand exit = %q %d", out, code)
	}
}

// Source: ArtisanCommandTest, the "fails" cases.
func TestPendingCommandFailures(t *stdtesting.T) {
	app := consoleApp(t)
	f := record(t)
	app.t = f

	cases := []struct {
		want string
		run  func()
	}{
		{`Output "Your name is Taylor Otwell and you prefer PHP." was printed.`, func() {
			app.Command("survey").ExpectsQuestion("What is your name?", "Taylor Otwell").
				ExpectsQuestion("Which language do you prefer?", "PHP").
				DoesntExpectOutput("Your name is Taylor Otwell and you prefer PHP.").AssertExitCode(0)
		}},
		{`Output "Taylor Otwell" was printed.`, func() {
			app.Command("contains").DoesntExpectOutputToContain("Taylor Otwell").AssertExitCode(0)
		}},
		{`Output "0" was printed.`, func() { app.Command("zero").DoesntExpectOutput("0").AssertExitCode(0) }},
		{`Output "0" was printed.`, func() { app.Command("zero").DoesntExpectOutputToContain("0").AssertExitCode(0) }},
		{`Output "Your name is Taylor Otwell and you prefer PHP." was not printed.`, func() {
			app.Command("survey").ExpectsQuestion("What is your name?", "Taylor Otwell").
				ExpectsQuestion("Which language do you prefer?", "Ruby").
				ExpectsOutput("Your name is Taylor Otwell and you prefer PHP.").AssertExitCode(0)
		}},
		{"Expected status code 1 but received 0.", func() {
			app.Command("survey").ExpectsQuestion("What is your name?", "Taylor Otwell").
				ExpectsQuestion("Which language do you prefer?", "PHP").AssertExitCode(1)
		}},
		{"Unexpected status code 0 was received.", func() { app.Command("zero").AssertFailed() }},
		{`Output "Danger" was printed before "Otwell".`, func() {
			app.Command("slim").ExpectsQuestion("Who?", "Taylor").ExpectsQuestion("What?", "Danger").
				ExpectsQuestion("Huh?", "Otwell").
				ExpectsOutput("Taylor").ExpectsOutput("Otwell").ExpectsOutput("Danger").AssertExitCode(0)
		}},
		{`Unexpected question "What?" was asked.`, func() { app.Command("slim").ExpectsQuestion("Who?", "Taylor").Run() }},
		{`Question "When?" was not asked.`, func() {
			app.Command("slim").ExpectsQuestion("Who?", "Taylor").ExpectsQuestion("What?", "Danger").
				ExpectsQuestion("Huh?", "Otwell").ExpectsQuestion("When?", "Now").Run()
		}},
		{`Question "What?" was asked before "Huh?".`, func() {
			app.Command("slim").ExpectsQuestion("Who?", "Taylor").ExpectsQuestion("Huh?", "Otwell").
				ExpectsQuestion("What?", "Danger").Run()
		}},
		{`Unexpected question "Who?" was asked.`, func() { app.Command("swallow").Run() }},
		{"No output was printed.", func() { app.Command("exit 0").ExpectsOutput().Run() }},
		{`Output "+---------------+--------------------+" was printed.`, func() {
			app.Command("interactions").DoesntExpectOutput().
				ExpectsQuestion("What is your name?", "Taylor Otwell").
				ExpectsChoice("Which language do you prefer?", "PHP", "PHP", "PHP", "PHP").
				ExpectsConfirmation("Do you want to continue?", true).AssertExitCode(0)
		}},
		{`Output does not contain "Otwell Taylor".`, func() {
			app.Command("contains").ExpectsOutputToContain("Otwell Taylor").Run()
		}},
		{`Output "| Taylor Otwell | taylor@laravel.org |" was not printed.`, func() {
			app.Command("interactions").ExpectsQuestion("What is your name?", "Taylor Otwell").
				ExpectsChoice("Which language do you prefer?", "PHP", "PHP", "PHP", "PHP").
				ExpectsTable([]string{"Name", "Email"}, [][]string{{"Taylor Otwell", "taylor@laravel.org"}}).
				ExpectsConfirmation("Do you want to continue?", true).AssertExitCode(0)
		}},
		{`Question "Which language do you prefer?" has different options.`, func() {
			app.Command("survey").ExpectsQuestion("What is your name?", "Taylor Otwell").
				ExpectsChoice("Which language do you prefer?", "PHP", "PHP", "Ruby", "Go").Run()
		}},
		{`Question "Which language do you prefer?" has different options.`, func() {
			app.Command("survey").ExpectsQuestion("What is your name?", "T").
				ExpectsChoiceStrict("Which language do you prefer?", "PHP", "Python", "Ruby", "PHP").Run()
		}},
	}
	for _, c := range cases {
		f.expectFail(t, c.want, c.run)
	}
}

// Source: test_console_command_output_expectation_does_not_carry_over_to_the_next_command;
// a command never run explicitly runs when the test ends.
func TestPendingCommandRunsAtCleanupAndUsesTestContext(t *stdtesting.T) {
	app := consoleApp(t)
	f := record(t)
	app.t = f
	app.FreezeTime()
	app.TravelTo(app.Clock().Now().AddDate(10, 0, 0))
	want := app.Clock().Now().UTC().Format("2006-01-02")
	f.expectPass(t, func() { app.Command("now").ExpectsOutput(want).AssertOk() })

	t.Run("cleanup", func(t *stdtesting.T) {
		g := record(t)
		// Registered first, so it runs after the command's cleanup.
		t.Cleanup(func() {
			if got := g.take(); len(got) != 1 || !strings.Contains(got[0], `Output "Nope" was not printed.`) {
				t.Errorf("cleanup run = %q", got)
			}
		})
		inner := consoleApp(t)
		inner.t = g
		inner.Command("contains").ExpectsOutput("Nope")
	})
}

func TestFakePrompterConversions(t *stdtesting.T) {
	fp := &fakePrompter{
		questions: []expectedQuestion{{"a", true}, {"b", "yes"}, {"c", []string{"x"}}, {"d", "one"}, {"e", 3}},
		offered:   map[string][]string{},
	}
	if s, _ := fp.Ask("a", ""); s != "yes" {
		t.Errorf("bool as string = %q", s)
	}
	if ok, _ := fp.Confirm("b", false); !ok {
		t.Errorf("string as confirmation")
	}
	if s, _ := fp.Anticipate("c", nil, ""); s != "x" {
		t.Errorf("slice as string = %q", s)
	}
	if got, _ := fp.MultiChoice("d", []string{"one"}, nil); len(got) != 1 || got[0] != "one" {
		t.Errorf("string as multi = %v", got)
	}
	if ok, _ := fp.Confirm("e", false); ok {
		t.Errorf("int as confirmation")
	}
	if got, _ := fp.MultiChoice("zz", nil, nil); got != nil {
		t.Errorf("unexpected multi = %v", got)
	}
	if asString(false) != "no" || asString(1) != "" {
		t.Errorf("asString")
	}
}
