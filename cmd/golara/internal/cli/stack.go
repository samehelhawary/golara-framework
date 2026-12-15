package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/cmd/golara/internal/starter"
	"github.com/samehelhawary/golara-framework/console"
)

// askStack is the value of --auth without a stack name: ask which one.
const askStack = "?"

// stackChoice is the stack and dark mode the user chose.
type stackChoice struct {
	Stack string
	Dark  bool
}

// errNameAStack is returned when a stack must be asked for but there is
// no terminal to ask on.
var errNameAStack = errors.New("name a stack: golara auth:install <" + strings.Join(starter.StackNames(), "|") + ">")

// chooseStack returns the stack to install, one of offered. A stack
// named on the command line is used as it is; otherwise, on a terminal,
// the user is asked for one (unless only one is offered) and then, when
// it has dark mode classes and --dark was not given, whether to keep
// them. Without a terminal, fallback is used, or errNameAStack returned
// when fallback is empty.
func chooseStack(in io.Reader, out io.Writer, interactive bool, offered []starter.Stack, stack string, dark, darkSet bool, fallback string) (stackChoice, error) {
	c := stackChoice{Stack: stack, Dark: dark}
	// One prompter for every question: it buffers its input.
	p := console.NewLinePrompter(in, console.NewOutput(out, false, console.VerbosityNormal), true)
	if c.Stack == "" || c.Stack == askStack {
		switch {
		case len(offered) == 1:
			c.Stack = offered[0].Name
		case !interactive:
			if fallback == "" {
				return c, errNameAStack
			}
			c.Stack = fallback
		default:
			fmt.Fprintln(out)
			name, err := choose(p, out, "Which stack would you like to install?", offered)
			if err != nil {
				return c, err
			}
			c.Stack = name
		}
		s, err := starter.LookupStack(c.Stack)
		if err != nil {
			return c, err
		}
		if s.Dark && !darkSet && interactive {
			fmt.Fprintln(out)
			if c.Dark, err = p.Confirm("Would you like dark mode support?", false); err != nil {
				return c, err
			}
		}
	}
	_, err := starter.LookupStack(c.Stack)
	return c, err
}

// choose lists the stacks and asks for one, by number or name; the
// first is the default. An invalid answer is asked again.
func choose(p *console.LinePrompter, out io.Writer, question string, stacks []starter.Stack) (string, error) {
	width := 0
	for _, s := range stacks {
		width = max(width, len(s.Name))
	}
	for {
		for i, s := range stacks {
			fmt.Fprintf(out, "  [%d] %-*s  %s\n", i, width, s.Name, s.Description)
		}
		answer, err := p.Ask(question, stacks[0].Name)
		if err != nil {
			return "", err
		}
		answer = strings.TrimSpace(answer)
		for i, s := range stacks {
			if answer == s.Name || answer == strconv.Itoa(i) {
				return s.Name, nil
			}
		}
		fmt.Fprintf(out, "  %q is not one of the stacks\n\n", answer)
	}
}

// isNodeStack reports whether the stack has frontend assets.
func isNodeStack(name string) bool {
	s, err := starter.LookupStack(name)
	return err == nil && s.Node
}

// lookNpm finds npm; tests replace it.
var lookNpm = func() (string, error) { return exec.LookPath("npm") }

// buildAssets runs npm install and npm run build in dir, when npm is
// installed; otherwise it says how to.
func buildAssets(out io.Writer, dir string) error {
	npm, err := lookNpm()
	if err != nil {
		if _, err := os.Stat(filepath.Join(dir, "compose.yaml")); err == nil {
			fmt.Fprintln(out, "\n  npm is not on PATH: run \"golara dock npm install\" and \"golara dock npm run build\" once the containers are up")
		} else {
			fmt.Fprintln(out, "\n  npm is not on PATH: install Node.js, then run \"npm install\" and \"npm run build\" in the application")
		}
		return nil
	}
	for _, args := range [][]string{{"install"}, {"run", "build"}} {
		fmt.Fprintf(out, "\n  npm %s\n", strings.Join(args, " "))
		cmd := exec.Command(npm, args...) //nolint:gosec // npm in the application
		cmd.Dir = dir
		cmd.Stdout, cmd.Stderr = out, out
		cmd.Env = os.Environ()
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("npm %s: %w", strings.Join(args, " "), err)
		}
	}
	return nil
}

// stacksFor returns the stacks that fit an application: the api stack
// for an API-only one, the others for one with views.
func stacksFor(api bool) []starter.Stack {
	var out []starter.Stack
	for _, s := range starter.Stacks {
		if s.API == api {
			out = append(out, s)
		}
	}
	return out
}
