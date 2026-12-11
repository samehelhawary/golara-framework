package testing

import (
	"bytes"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/console"
)

// PendingCommand is a console command a test is about to run, with the
// questions it should ask and the output it should print (the source
// framework's PendingCommand). Build it with App.Command, add
// expectations, then run it with Run or one of the Assert methods; a
// command that was never run runs when the test ends.
type PendingCommand struct {
	app  *App
	args []string

	questions []expectedQuestion
	choices   map[string]expectedChoice

	expected            []string
	expectedSubstrings  []string
	unexpected          []string
	unexpectedSubstring []string
	expectsOutput       *bool

	exitCode    *int
	notExitCode *int

	expectedErr           []string
	expectedErrSubstrings []string

	ran       bool
	code      int
	output    string
	errOutput string

	// reported and reportedErr are the last output failures reported, so
	// an expectation added after the run reports only a new failure.
	reported, reportedErr string
}

// late reports a question expected after the command ran: it can no
// longer be answered.
func (p *PendingCommand) late() *PendingCommand {
	if p.ran {
		p.app.t.Helper()
		last := p.questions[len(p.questions)-1].question
		p.app.t.Errorf("Question \"%s\" was expected after the command ran.", last)
	}
	return p
}

// recheck checks the output again when an output expectation is added
// after the command ran (the source framework runs the command when the
// PendingCommand is destroyed, after every expectation in the chain;
// here AssertSuccessful and the other assertions run it at once).
func (p *PendingCommand) recheck() *PendingCommand {
	if !p.ran {
		return p
	}
	p.app.t.Helper()
	p.report()
	return p
}

func (p *PendingCommand) report() {
	t := p.app.t
	t.Helper()
	if f := p.outputFailure(); f != "" && f != p.reported {
		p.reported = f
		t.Errorf("%s\n\nOutput:\n%s", f, p.output)
	}
	if f := p.errorOutputFailure(); f != "" && f != p.reportedErr {
		p.reportedErr = f
		t.Errorf("%s\n\nError output:\n%s", f, p.errOutput)
	}
}

type expectedQuestion struct {
	question string
	answer   any // string, bool or []string
}

type expectedChoice struct {
	options []string
	strict  bool
}

// Command prepares the console command line args. A single argument is
// split like a shell command line ("mail:send 1 --queue"); several are
// used as they are.
func (a *App) Command(args ...string) *PendingCommand {
	if len(args) == 1 {
		args = console.SplitCommandLine(args[0])
	}
	p := &PendingCommand{app: a, args: args, choices: map[string]expectedChoice{}}
	a.t.Cleanup(func() {
		if !p.ran {
			p.Run()
		}
	})
	return p
}

// RunCommand runs a console command line in the test's context and
// returns its output and exit code, without expectations (the source
// framework's Artisan::call in a test). It is not interactive.
func (a *App) RunCommand(args ...string) (string, int) {
	if len(args) == 1 {
		args = console.SplitCommandLine(args[0])
	}
	var out bytes.Buffer
	code := a.RunWith(a.Context(), append(args, "--no-interaction"), strings.NewReader(""), &out, &out)
	return out.String(), code
}

// ExpectsQuestion answers the question with answer. Questions must be
// asked in the order they are expected. It covers ask, secret and
// anticipate prompts.
func (p *PendingCommand) ExpectsQuestion(question, answer string) *PendingCommand {
	p.questions = append(p.questions, expectedQuestion{question, answer})
	return p.late()
}

// ExpectsConfirmation answers the confirmation question.
func (p *PendingCommand) ExpectsConfirmation(question string, yes bool) *PendingCommand {
	p.questions = append(p.questions, expectedQuestion{question, yes})
	return p.late()
}

// ExpectsChoice answers the choice question and checks it offered
// options, in any order (in the given order when strict is set with
// ExpectsChoiceStrict).
func (p *PendingCommand) ExpectsChoice(question, answer string, options ...string) *PendingCommand {
	p.questions = append(p.questions, expectedQuestion{question, answer})
	if options != nil {
		p.choices[question] = expectedChoice{options: options}
	}
	return p.late()
}

// ExpectsChoiceStrict is ExpectsChoice that also checks the order of the
// options.
func (p *PendingCommand) ExpectsChoiceStrict(question, answer string, options ...string) *PendingCommand {
	p.questions = append(p.questions, expectedQuestion{question, answer})
	p.choices[question] = expectedChoice{options: options, strict: true}
	return p.late()
}

// ExpectsMultiChoice answers a multiple-choice question with answers.
func (p *PendingCommand) ExpectsMultiChoice(question string, answers []string, options ...string) *PendingCommand {
	p.questions = append(p.questions, expectedQuestion{question, answers})
	if options != nil {
		p.choices[question] = expectedChoice{options: options}
	}
	return p.late()
}

// ExpectsSearch answers a search prompt (console.IO.Search): the query
// search is typed, the command must offer exactly options for it, and
// answer is picked (the source framework's expectsSearch).
func (p *PendingCommand) ExpectsSearch(question, answer, search string, options []string) *PendingCommand {
	return p.ExpectsQuestion(question, search).ExpectsChoice(question, answer, options...)
}

// ExpectsMultiSearch answers a multi-search prompt (console.IO.MultiSearch)
// with answers after typing search; the command must offer options.
func (p *PendingCommand) ExpectsMultiSearch(question string, answers []string, search string, options []string) *PendingCommand {
	return p.ExpectsQuestion(question, search).ExpectsMultiChoice(question, answers, options...)
}

// ExpectsErrorOutput expects the line on the command's error output. The
// source framework has no separate check for it (its assertions read one
// combined stream, as ExpectsOutput here does); this is a Go addition.
func (p *PendingCommand) ExpectsErrorOutput(line ...string) *PendingCommand {
	p.expectedErr = append(p.expectedErr, line...)
	return p.recheck()
}

// ExpectsErrorOutputToContain expects some line of the error output to
// contain s.
func (p *PendingCommand) ExpectsErrorOutputToContain(s string) *PendingCommand {
	p.expectedErrSubstrings = append(p.expectedErrSubstrings, s)
	return p.recheck()
}

// ExpectsOutput expects the line to be printed; with no line, expects
// some output.
func (p *PendingCommand) ExpectsOutput(line ...string) *PendingCommand {
	if len(line) == 0 {
		t := true
		p.expectsOutput = &t
		return p.recheck()
	}
	p.expected = append(p.expected, line...)
	return p.recheck()
}

// DoesntExpectOutput expects the line never to be printed; with no line,
// expects no output at all.
func (p *PendingCommand) DoesntExpectOutput(line ...string) *PendingCommand {
	if len(line) == 0 {
		f := false
		p.expectsOutput = &f
		return p.recheck()
	}
	p.unexpected = append(p.unexpected, line...)
	return p.recheck()
}

// ExpectsNoOutput is DoesntExpectOutput with no line.
func (p *PendingCommand) ExpectsNoOutput() *PendingCommand { return p.DoesntExpectOutput() }

// ExpectsOutputToContain expects some line to contain s.
func (p *PendingCommand) ExpectsOutputToContain(s string) *PendingCommand {
	p.expectedSubstrings = append(p.expectedSubstrings, s)
	return p.recheck()
}

// DoesntExpectOutputToContain expects no line to contain s.
func (p *PendingCommand) DoesntExpectOutputToContain(s string) *PendingCommand {
	p.unexpectedSubstring = append(p.unexpectedSubstring, s)
	return p.recheck()
}

// ExpectsTable expects the table (as console.IO.Table prints it).
func (p *PendingCommand) ExpectsTable(headers []string, rows [][]string) *PendingCommand {
	for _, l := range console.TableLines(headers, rows, false) {
		if l != "" {
			p.expected = append(p.expected, l)
		}
	}
	return p.recheck()
}

// AssertExitCode runs the command and asserts its exit code.
func (p *PendingCommand) AssertExitCode(code int) *PendingCommand {
	p.exitCode = &code
	p.run()
	return p.recheck()
}

// AssertNotExitCode runs the command and asserts its exit code is not
// code.
func (p *PendingCommand) AssertNotExitCode(code int) *PendingCommand {
	p.notExitCode = &code
	p.run()
	return p.recheck()
}

// AssertSuccessful runs the command and asserts it exited with 0.
func (p *PendingCommand) AssertSuccessful() *PendingCommand { return p.AssertExitCode(0) }

// AssertOk is AssertSuccessful.
func (p *PendingCommand) AssertOk() *PendingCommand { return p.AssertSuccessful() }

// AssertFailed runs the command and asserts it did not exit with 0.
func (p *PendingCommand) AssertFailed() *PendingCommand { return p.AssertNotExitCode(0) }

// Run runs the command, checks the expectations and returns the exit
// code. It runs the command only once.
func (p *PendingCommand) Run() int {
	p.run()
	return p.code
}

// Execute is Run.
func (p *PendingCommand) Execute() int { return p.Run() }

// Output returns what the command printed (standard and error output,
// interleaved as written), running it first if needed.
func (p *PendingCommand) Output() string {
	p.run()
	return p.output
}

// ErrorOutput returns what the command wrote to its error output,
// running it first if needed.
func (p *PendingCommand) ErrorOutput() string {
	p.run()
	return p.errOutput
}

func (p *PendingCommand) run() {
	t := p.app.t
	t.Helper()
	if p.ran {
		return
	}
	p.ran = true
	fp := &fakePrompter{questions: slices.Clone(p.questions), choices: p.choices, offered: map[string][]string{}}
	ctx := console.WithPrompter(p.app.Context(), fp)
	var out, errOut bytes.Buffer
	p.code = p.app.RunWith(ctx, p.args, strings.NewReader(""), &out, io.MultiWriter(&out, &errOut))
	p.output = out.String()
	p.errOutput = errOut.String()

	if p.exitCode != nil && p.code != *p.exitCode {
		t.Errorf("Expected status code %d but received %d.\n\nOutput:\n%s", *p.exitCode, p.code, p.output)
	} else if p.notExitCode != nil && p.code == *p.notExitCode {
		t.Errorf("Unexpected status code %d was received.\n\nOutput:\n%s", *p.notExitCode, p.output)
	}
	if f := fp.failure(); f != "" {
		t.Errorf("%s", f)
	}
	for q, want := range p.choices {
		got, asked := fp.offeredFor(q)
		if !asked {
			continue
		}
		a, b := slices.Clone(want.options), slices.Clone(got)
		if !want.strict {
			slices.Sort(a)
			slices.Sort(b)
		}
		if !slices.Equal(a, b) {
			t.Errorf("Question \"%s\" has different options.\n-%q\n+%q", q, want.options, got)
		}
	}
	p.report()
}

func (p *PendingCommand) errorOutputFailure() string {
	written := splitLines(p.errOutput)
	for _, e := range p.expectedErr {
		if !slices.Contains(written, e) {
			return fmt.Sprintf("Error output \"%s\" was not printed.", e)
		}
	}
	for _, s := range p.expectedErrSubstrings {
		if !slices.ContainsFunc(written, func(l string) bool { return strings.Contains(l, s) }) {
			return fmt.Sprintf("Error output does not contain \"%s\".", s)
		}
	}
	return ""
}

// lines splits the output into the lines the command wrote.
func (p *PendingCommand) lines() []string { return splitLines(p.output) }

func splitLines(out string) []string {
	// Only the final line break is dropped: a trailing empty line is a
	// line the command wrote, as in the source's FakeBufferedOutput.
	s := strings.TrimSuffix(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// outputFailure mirrors the source framework's FakeBufferedOutput: the
// expected lines must be printed in order, and the first unmet
// expectation is reported.
func (p *PendingCommand) outputFailure() string {
	written := p.lines()
	expected := slices.Clone(p.expected)
	latest, latestLine := -1, ""
	var outOfOrder []string
	for _, line := range written {
		i := slices.Index(expected, line)
		if i < 0 {
			continue
		}
		expected[i] = "\x00"
		if i < latest {
			if outOfOrder == nil {
				outOfOrder = []string{latestLine, line}
			}
		} else {
			latest, latestLine = i, line
		}
	}
	for _, e := range expected {
		if e != "\x00" {
			return fmt.Sprintf("Output \"%s\" was not printed.", e)
		}
	}
	if outOfOrder != nil {
		return fmt.Sprintf("Output \"%s\" was printed before \"%s\".", outOfOrder[0], outOfOrder[1])
	}
	for _, s := range p.expectedSubstrings {
		if !slices.ContainsFunc(written, func(l string) bool { return strings.Contains(l, s) }) {
			return fmt.Sprintf("Output does not contain \"%s\".", s)
		}
	}
	if p.expectsOutput != nil {
		if *p.expectsOutput && len(written) == 0 {
			return "No output was printed."
		}
		if !*p.expectsOutput && len(written) > 0 {
			return fmt.Sprintf("Output \"%s\" was printed.", written[0])
		}
	}
	for _, u := range p.unexpected {
		if slices.Contains(written, u) {
			return fmt.Sprintf("Output \"%s\" was printed.", u)
		}
	}
	for _, s := range p.unexpectedSubstring {
		if slices.ContainsFunc(written, func(l string) bool { return strings.Contains(l, s) }) {
			return fmt.Sprintf("Output \"%s\" was printed.", s)
		}
	}
	return ""
}

// fakePrompter answers prompts from the expected questions, in order, as
// the source framework's FakeOutputStyle does.
type fakePrompter struct {
	mu        sync.Mutex
	questions []expectedQuestion
	choices   map[string]expectedChoice
	offered   map[string][]string
	fail      string
}

var _ console.Prompter = (*fakePrompter)(nil)

func (f *fakePrompter) answer(question string, options []string) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if options != nil {
		f.offered[question] = options
	}
	for i, q := range f.questions {
		if q.question != question {
			continue
		}
		if i != 0 && f.fail == "" {
			f.fail = fmt.Sprintf("Question \"%s\" was asked before \"%s\".", question, f.questions[0].question)
		}
		f.questions = slices.Delete(f.questions, i, i+1)
		return q.answer, nil
	}
	if f.fail == "" {
		f.fail = fmt.Sprintf("Unexpected question \"%s\" was asked.", question)
	}
	return nil, fmt.Errorf("testing: unexpected question %q", question)
}

func (f *fakePrompter) offeredFor(q string) ([]string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.offered[q]
	return o, ok
}

func (f *fakePrompter) failure() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != "" {
		return f.fail
	}
	if len(f.questions) > 0 {
		return fmt.Sprintf("Question \"%s\" was not asked.", f.questions[0].question)
	}
	return ""
}

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "yes"
		}
		return "no"
	case []string:
		return strings.Join(x, ",")
	}
	return ""
}

// Ask implements console.Prompter.
func (f *fakePrompter) Ask(question, _ string) (string, error) {
	v, err := f.answer(question, nil)
	return asString(v), err
}

// Secret implements console.Prompter.
func (f *fakePrompter) Secret(question string) (string, error) { return f.Ask(question, "") }

// Confirm implements console.Prompter.
func (f *fakePrompter) Confirm(question string, _ bool) (bool, error) {
	v, err := f.answer(question, nil)
	switch x := v.(type) {
	case bool:
		return x, err
	case string:
		return x == "yes" || x == "y" || x == "true" || x == "1", err
	}
	return false, err
}

// Choice implements console.Prompter.
func (f *fakePrompter) Choice(question string, options []string, _ string) (string, error) {
	v, err := f.answer(question, slices.Clone(options))
	return asString(v), err
}

// MultiChoice implements console.Prompter.
func (f *fakePrompter) MultiChoice(question string, options, _ []string) ([]string, error) {
	v, err := f.answer(question, slices.Clone(options))
	switch x := v.(type) {
	case []string:
		return x, err
	case string:
		return []string{x}, err
	}
	return nil, err
}

// Anticipate implements console.Prompter.
func (f *fakePrompter) Anticipate(question string, _ []string, _ string) (string, error) {
	return f.Ask(question, "")
}
