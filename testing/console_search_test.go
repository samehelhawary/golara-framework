package testing

import (
	"context"
	"strings"
	stdtesting "testing"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/foundation"
)

func filterNames(q string) []string {
	if q == "" {
		return nil
	}
	var out []string
	for _, n := range []string{"John", "Jane", "Sally", "Jack"} {
		if strings.Contains(n, q) {
			out = append(out, n)
		}
	}
	return out
}

func searchApp(t *stdtesting.T) *App {
	t.Helper()
	cmds := []console.Command{
		console.NewClosure("test:search", func(_ context.Context, io *console.IO) error {
			name, err := io.Search("What is your name?", filterNames)
			if err != nil {
				return err
			}
			io.Line("Your name is " + name + ".")
			return nil
		}),
		console.NewClosure("test:multisearch", func(_ context.Context, io *console.IO) error {
			names, err := io.MultiSearch("Which names do you like?", filterNames)
			if err != nil {
				return err
			}
			io.Line("You like " + strings.Join(names, ", ") + ".")
			return nil
		}),
		console.NewClosure("test:stderr", func(_ context.Context, io *console.IO) error {
			io.Line("to stdout")
			io.ErrorOutput().Writeln("disk almost full")
			return nil
		}),
	}
	return NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithCommands(cmds...)
	})
}

// Source: PromptsAssertionTest::testAssertionForSearchPrompt
func TestExpectsSearch(t *stdtesting.T) {
	app := searchApp(t)
	app.Command("test:search").
		ExpectsSearch("What is your name?", "Jane", "J", []string{"John", "Jane", "Jack"}).
		ExpectsOutput("Your name is Jane.").
		AssertSuccessful()

	f := record(t)
	app.t = f
	f.expectFail(t, `Question "What is your name?" has different options.`, func() {
		app.Command("test:search").ExpectsSearch("What is your name?", "Sally", "S", []string{"Sam"}).Run()
	})
	// A query that finds nothing returns "" without offering a choice.
	f.expectFail(t, `Question "What is your name?" was not asked.`, func() {
		app.Command("test:search").ExpectsSearch("What is your name?", "x", "zzz", []string{"x"}).Run()
	})
}

// Source: PromptsAssertionTest::testAssertionForMultisearchPrompt
func TestExpectsMultiSearch(t *stdtesting.T) {
	app := searchApp(t)
	app.Command("test:multisearch").
		ExpectsMultiSearch("Which names do you like?", []string{"John", "Jane"}, "J", []string{"John", "Jane", "Jack"}).
		ExpectsOutput("You like John, Jane.").
		AssertSuccessful()
	app.Command("test:multisearch").
		ExpectsQuestion("Which names do you like?", "zzz").
		ExpectsOutput("You like .").
		AssertSuccessful()
}

func TestErrorOutput(t *stdtesting.T) {
	app := searchApp(t)
	p := app.Command("test:stderr").
		ExpectsOutput("to stdout").
		ExpectsOutput("disk almost full"). // the combined stream, as in the source
		ExpectsErrorOutput("disk almost full").
		ExpectsErrorOutputToContain("almost")
	p.AssertSuccessful()
	if got := p.ErrorOutput(); strings.Contains(got, "to stdout") || !strings.Contains(got, "disk almost full") {
		t.Errorf("ErrorOutput = %q", got)
	}

	f := record(t)
	app.t = f
	f.expectFail(t, `Error output "to stdout" was not printed.`, func() {
		app.Command("test:stderr").ExpectsErrorOutput("to stdout").Run()
	})
	f.expectFail(t, `Error output does not contain "nope".`, func() {
		app.Command("test:stderr").ExpectsErrorOutputToContain("nope").Run()
	})
}

func TestIOSearchFallbacks(t *stdtesting.T) {
	app := searchApp(t)
	// Not interactive: the line prompter answers the default query "",
	// which finds nothing.
	out, code := app.RunCommand("test:search")
	if code != 0 || !strings.Contains(out, "Your name is .") {
		t.Errorf("non-interactive search = %d %q", code, out)
	}
	out, code = app.RunCommand("test:multisearch")
	if code != 0 || !strings.Contains(out, "You like .") {
		t.Errorf("non-interactive multisearch = %d %q", code, out)
	}
	// Prompt errors propagate: an unexpected question fails the command.
	f := record(t)
	app.t = f
	f.expectFail(t, `Unexpected question "What is your name?" was asked.`, func() { app.Command("test:search").AssertFailed() })
	f.expectFail(t, `Unexpected question "Which names do you like?" was asked.`, func() { app.Command("test:multisearch").AssertFailed() })
}

// Expectations chained after an assertion that already ran the command
// are still checked, as in the source, where the command runs only when
// the chain is done.
func TestExpectationsAfterRunAreChecked(t *stdtesting.T) {
	app := searchApp(t)
	app.Command("test:stderr").AssertSuccessful().ExpectsOutput("to stdout").ExpectsErrorOutput("disk almost full")

	f := record(t)
	app.t = f
	f.expectFail(t, `Output "nope" was not printed.`, func() {
		app.Command("test:stderr").AssertSuccessful().ExpectsOutput("to stdout").ExpectsOutput("nope")
	})
	f.expectFail(t, `Error output "nope" was not printed.`, func() {
		app.Command("test:stderr").AssertSuccessful().ExpectsErrorOutput("nope")
	})
	f.expectFail(t, `Question "Name?" was expected after the command ran.`, func() {
		app.Command("test:stderr").AssertSuccessful().ExpectsQuestion("Name?", "x")
	})
}
