package console

import (
	"context"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
)

// IO gives a running command its input, output, prompts and components.
// It is the equivalent of the source framework's InteractsWithIO methods.
type IO struct {
	input       *Input
	out         *Output
	errOut      *Output
	prompter    Prompter
	stdin       io.Reader
	interactive bool
	app         *Application
	basePath    string
	minLevel    Verbosity

	trapMu sync.Mutex
	traps  []func()
}

// Input returns the bound command line.
func (io *IO) Input() *Input { return io.input }

// Output returns the standard output.
func (io *IO) Output() *Output { return io.out }

// ErrorOutput returns the error output.
func (io *IO) ErrorOutput() *Output { return io.errOut }

// Stdin returns the standard input the command was run with (an empty
// reader for commands run through Call), for commands that read data or
// a script from it. Prompts read from the same input.
func (io *IO) Stdin() io.Reader {
	if io.stdin == nil {
		return strings.NewReader("")
	}
	return io.stdin
}

// Interactive reports whether prompts may ask questions. It is false with
// --no-interaction and for commands run through Call.
func (io *IO) Interactive() bool { return io.interactive }

// Argument returns an argument value. See Input.Argument.
func (io *IO) Argument(name string) string { return io.input.Argument(name) }

// ArgumentArray returns an array argument. See Input.ArgumentArray.
func (io *IO) ArgumentArray(name string) []string { return io.input.ArgumentArray(name) }

// Option returns an option value. See Input.Option.
func (io *IO) Option(name string) string { return io.input.Option(name) }

// SetOption sets an option as if it was given (see Input.SetOption), for
// example from an answer to a prompt.
func (io *IO) SetOption(name, value string) { io.input.SetOption(name, value) }

// OptionBool reports whether a flag was given. See Input.OptionBool.
func (io *IO) OptionBool(name string) bool { return io.input.OptionBool(name) }

// OptionGiven reports whether the option was passed (or set with
// SetOption), with or without a value.
func (io *IO) OptionGiven(name string) bool { return io.input.OptionGiven(name) }

// OptionArray returns an array option. See Input.OptionArray.
func (io *IO) OptionArray(name string) []string { return io.input.OptionArray(name) }

// Verbosity returns the output verbosity.
func (io *IO) Verbosity() Verbosity { return io.out.Verbosity() }

// IsQuiet reports whether -q was given.
func (io *IO) IsQuiet() bool { return io.Verbosity() == VerbosityQuiet }

// IsVerbose reports whether the verbosity is at least -v.
func (io *IO) IsVerbose() bool { return io.Verbosity() >= VerbosityVerbose }

// IsVeryVerbose reports whether the verbosity is at least -vv.
func (io *IO) IsVeryVerbose() bool { return io.Verbosity() >= VerbosityVeryVerbose }

// IsDebug reports whether the verbosity is -vvv.
func (io *IO) IsDebug() bool { return io.Verbosity() >= VerbosityDebug }

// Verbose runs fn when the verbosity is at least -v.
func (io *IO) Verbose(fn func()) {
	if io.IsVerbose() {
		fn()
	}
}

// At returns a view of io whose output methods only write when the
// verbosity is at least v, like the $verbosity argument of the source
// framework's output methods:
//
//	io.At(console.VerbosityVerbose).Info("Connecting to the queue")
func (io *IO) At(v Verbosity) *IO {
	return &IO{
		input: io.input, out: io.out, errOut: io.errOut, prompter: io.prompter,
		interactive: io.interactive, app: io.app, basePath: io.basePath, minLevel: v,
	}
}

func (io *IO) level() Verbosity {
	if io.minLevel == 0 {
		return VerbosityNormal
	}
	return io.minLevel
}

// Write writes s, rendering style tags, without a new line.
func (io *IO) Write(s string) { io.out.WriteAt(io.level(), s, false) }

// Writeln writes s, rendering style tags, and a new line.
func (io *IO) Writeln(s string) { io.out.WriteAt(io.level(), s, true) }

// Line writes s, optionally inside a style tag such as "info".
func (io *IO) Line(s string, style ...string) {
	if len(style) > 0 && style[0] != "" {
		s = "<" + style[0] + ">" + s + "</" + style[0] + ">"
	}
	io.Writeln(s)
}

// Info writes s in the info style (green).
func (io *IO) Info(s string) { io.Line(s, "info") }

// Comment writes s in the comment style (yellow).
func (io *IO) Comment(s string) { io.Line(s, "comment") }

// Question writes s in the question style (black on cyan).
func (io *IO) Question(s string) { io.Line(s, "question") }

// Error writes s in the error style (white on red).
func (io *IO) Error(s string) { io.Line(s, "error") }

// Warn writes s in the warning style (yellow).
func (io *IO) Warn(s string) { io.Line(s, "warning") }

// Alert writes s inside a box of asterisks, in the comment style.
func (io *IO) Alert(s string) {
	length := Width(s) + 12
	io.Comment(strings.Repeat("*", length))
	io.Comment("*     " + s + "     *")
	io.Comment(strings.Repeat("*", length))
	io.NewLine()
}

// NewLine writes n new lines (default 1).
func (io *IO) NewLine(n ...int) {
	count := 1
	if len(n) > 0 {
		count = n[0]
	}
	if count > 0 {
		io.out.WriteAt(io.level(), strings.Repeat("\n", count), false)
	}
}

// Table writes a table in the source framework's default (ASCII box) style.
func (io *IO) Table(headers []string, rows [][]string) {
	for _, l := range TableLines(headers, rows, true) {
		io.Writeln(l)
	}
}

// TableLines returns the lines Table writes for headers and rows. With
// styled, header cells carry <info> tags for the output formatter; without
// it the lines are plain text, as the table reads once printed.
func TableLines(headers []string, rows [][]string, styled bool) []string {
	cols := len(headers)
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	widths := make([]int, cols)
	measure := func(r []string) {
		for i, c := range r {
			widths[i] = max(widths[i], Width(c))
		}
	}
	measure(headers)
	for _, r := range rows {
		measure(r)
	}
	border := "+"
	for _, w := range widths {
		border += strings.Repeat("-", w+2) + "+"
	}
	row := func(r []string, style string) string {
		var b strings.Builder
		b.WriteString("|")
		for i := range widths {
			cell := ""
			if i < len(r) {
				cell = r[i]
			}
			pad := strings.Repeat(" ", widths[i]-Width(cell))
			if styled && style != "" && cell != "" {
				cell = "<" + style + ">" + cell + "</" + style + ">"
			}
			b.WriteString(" " + cell + pad + " |")
		}
		return b.String()
	}
	lines := []string{border}
	if len(headers) > 0 {
		lines = append(lines, row(headers, "info"), border)
	}
	for _, r := range rows {
		lines = append(lines, row(r, ""))
	}
	return append(lines, border)
}

// Components returns the output components: Info, Warn, Error, Success,
// Alert, Task, TwoColumnDetail and BulletList.
func (io *IO) Components() *Components { return &Components{io: io} }

// Prompter returns the prompter used by Ask, Confirm and the other prompts.
func (io *IO) Prompter() Prompter { return io.prompter }

// Ask asks a question and returns the answer, or def.
func (io *IO) Ask(question, def string) (string, error) { return io.prompter.Ask(question, def) }

// Secret asks a question whose answer should not be shown.
func (io *IO) Secret(question string) (string, error) { return io.prompter.Secret(question) }

// Confirm asks a yes/no question.
func (io *IO) Confirm(question string, def bool) (bool, error) {
	return io.prompter.Confirm(question, def)
}

// Choice asks the user to pick one of options.
func (io *IO) Choice(question string, options []string, def string) (string, error) {
	return io.prompter.Choice(question, options, def)
}

// MultiChoice asks the user to pick one or more of options.
func (io *IO) MultiChoice(question string, options, defs []string) ([]string, error) {
	return io.prompter.MultiChoice(question, options, defs)
}

// Anticipate asks a question and offers suggestions for the answer.
func (io *IO) Anticipate(question string, suggestions []string, def string) (string, error) {
	return io.prompter.Anticipate(question, suggestions, def)
}

// Search asks for a search query, then lets the user pick one of the
// options the query finds (laravel/prompts' search() through its
// line-based fallback, which the source framework also uses in tests). It
// returns "" when the query finds nothing.
func (io *IO) Search(question string, options func(query string) []string) (string, error) {
	query, err := io.prompter.Ask(question, "")
	if err != nil {
		return "", err
	}
	found := options(query)
	if len(found) == 0 {
		return "", nil
	}
	return io.prompter.Choice(question, found, "")
}

// MultiSearch is Search that lets the user pick several options.
func (io *IO) MultiSearch(question string, options func(query string) []string) ([]string, error) {
	query, err := io.prompter.Ask(question, "")
	if err != nil {
		return nil, err
	}
	found := options(query)
	if len(found) == 0 {
		return nil, nil
	}
	return io.prompter.MultiChoice(question, found, nil)
}

// Call runs another command and writes its output to this command's output.
// It returns the command's exit code.
func (io *IO) Call(ctx context.Context, name string, args ...string) (int, error) {
	if io.app == nil {
		return 1, inputErrorf("Command %q is not defined.", name)
	}
	return io.app.call(ctx, io.out, io.errOut, name, args, io.prompter, io.interactive, true)
}

// CallSilently runs another command and discards its output.
func (io *IO) CallSilently(ctx context.Context, name string, args ...string) (int, error) {
	if io.app == nil {
		return 1, inputErrorf("Command %q is not defined.", name)
	}
	quiet := NewOutput(discard{}, false, VerbosityQuiet)
	return io.app.call(ctx, quiet, quiet, name, args, io.prompter, false, true)
}

// Trap runs fn when one of signals arrives while the command runs. The trap
// is removed when the command finishes. With no signals it traps
// os.Interrupt and SIGTERM.
func (io *IO) Trap(fn func(sig os.Signal), signals ...os.Signal) {
	untrap := Trap(fn, signals...)
	io.trapMu.Lock()
	io.traps = append(io.traps, untrap)
	io.trapMu.Unlock()
}

func (io *IO) untrapAll() {
	io.trapMu.Lock()
	traps := io.traps
	io.traps = nil
	io.trapMu.Unlock()
	for i := len(traps) - 1; i >= 0; i-- {
		traps[i]()
	}
}

// ProgressBar is a simple progress bar, in the source framework's "normal"
// format: " 3/10 [=====>----------------------]  30%".
type ProgressBar struct {
	io      *IO
	max     int
	current int
	width   int
}

// Progress creates a progress bar for max steps and draws it.
func (io *IO) Progress(maxSteps int) *ProgressBar {
	p := &ProgressBar{io: io, max: maxSteps, width: 28}
	if io.out.Decorated() {
		p.draw()
	}
	return p
}

// Advance moves the bar forward by steps (default 1).
func (p *ProgressBar) Advance(steps ...int) {
	n := 1
	if len(steps) > 0 {
		n = steps[0]
	}
	p.current += n
	if p.max > 0 && p.current > p.max {
		p.max = p.current
	}
	if p.io.out.Decorated() {
		p.draw()
	}
}

// Current returns the number of steps done.
func (p *ProgressBar) Current() int { return p.current }

// Finish completes the bar and ends the line.
func (p *ProgressBar) Finish() {
	if p.max > 0 {
		p.current = p.max
	}
	p.draw()
	p.io.NewLine()
}

func (p *ProgressBar) draw() {
	line := p.render()
	if p.io.out.Decorated() {
		line = "\r" + line
	} else if p.current < p.max {
		return
	}
	p.io.Write(line)
}

func (p *ProgressBar) render() string {
	if p.max <= 0 {
		return " " + strconv.Itoa(p.current) + " [" + strings.Repeat("-", p.width) + "]"
	}
	done := p.width * p.current / p.max
	bar := strings.Repeat("=", done)
	if done < p.width {
		bar += ">" + strings.Repeat("-", p.width-done-1)
	}
	maxStr := strconv.Itoa(p.max)
	cur := strconv.Itoa(p.current)
	cur = strings.Repeat(" ", len(maxStr)-len(cur)) + cur
	pct := strconv.Itoa(p.current * 100 / p.max)
	return " " + cur + "/" + maxStr + " [" + bar + "] " + strings.Repeat(" ", 3-len(pct)) + pct + "%"
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
