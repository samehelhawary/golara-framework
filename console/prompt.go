package console

import (
	"bufio"
	"context"
	stderrors "errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// ErrMissingInput is returned by a prompt when the input ends before an
// answer was given.
var ErrMissingInput = stderrors.New("console: aborted, no answer given")

// Prompter asks the user questions. The default implementation reads lines
// from the command's input; tests use FakePrompter.
type Prompter interface {
	Ask(question, def string) (string, error)
	Secret(question string) (string, error)
	Confirm(question string, def bool) (bool, error)
	Choice(question string, options []string, def string) (string, error)
	MultiChoice(question string, options, defs []string) ([]string, error)
	Anticipate(question string, suggestions []string, def string) (string, error)
}

// LinePrompter is a Prompter that reads answers line by line, rendering the
// questions like the source framework's console style. When it is not
// interactive, every prompt returns its default without asking.
//
// Secret answers are echoed: hiding them needs terminal control, which the
// standard library does not provide.
type LinePrompter struct {
	in          *bufio.Reader
	out         *Output
	interactive bool
}

// NewLinePrompter returns a LinePrompter reading from r and writing to out.
func NewLinePrompter(r io.Reader, out *Output, interactive bool) *LinePrompter {
	return &LinePrompter{in: bufio.NewReader(r), out: out, interactive: interactive}
}

func (p *LinePrompter) readLine() (string, error) {
	p.out.raw(Format(" > ", p.out.Decorated()))
	line, err := p.in.ReadString('\n')
	if err != nil && (line == "" || !stderrors.Is(err, io.EOF)) {
		if stderrors.Is(err, io.EOF) {
			return "", ErrMissingInput
		}
		return "", err
	}
	p.out.raw("\n")
	return strings.TrimRight(line, "\r\n"), nil
}

func questionLine(question, def string) string {
	if def == "" {
		return " <info>" + question + "</info>:"
	}
	return " <info>" + question + "</info> [<comment>" + Escape(def) + "</comment>]:"
}

// Ask implements Prompter.
func (p *LinePrompter) Ask(question, def string) (string, error) {
	if !p.interactive {
		return def, nil
	}
	p.out.Writeln(questionLine(question, def))
	answer, err := p.readLine()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(answer) == "" {
		return def, nil
	}
	return strings.TrimSpace(answer), nil
}

// Secret implements Prompter.
func (p *LinePrompter) Secret(question string) (string, error) {
	if !p.interactive {
		return "", nil
	}
	p.out.Writeln(questionLine(question, ""))
	return p.readLine()
}

var yesRe = regexp.MustCompile(`(?i)^y`)

// Confirm implements Prompter. Answers starting with "y" mean yes.
func (p *LinePrompter) Confirm(question string, def bool) (bool, error) {
	if !p.interactive {
		return def, nil
	}
	d := "no"
	if def {
		d = "yes"
	}
	p.out.Writeln(" <info>" + question + " (yes/no)</info> [<comment>" + d + "</comment>]:")
	answer, err := p.readLine()
	if err != nil {
		return false, err
	}
	answer = strings.TrimSpace(answer)
	isYes := yesRe.MatchString(answer)
	if !def {
		return answer != "" && isYes, nil
	}
	return answer == "" || isYes, nil
}

func (p *LinePrompter) writeChoices(question, def string, options []string) {
	p.out.Writeln(questionLine(question, def))
	for i, o := range options {
		p.out.Writeln("  [<comment>" + strconv.Itoa(i) + "</comment>] " + Escape(o))
	}
}

func pick(answer string, options []string) (string, bool) {
	if slices.Contains(options, answer) {
		return answer, true
	}
	if i, err := strconv.Atoi(answer); err == nil && i >= 0 && i < len(options) {
		return options[i], true
	}
	return "", false
}

// Choice implements Prompter. The answer can be the option or its index; an
// invalid answer is reported and the question asked again.
func (p *LinePrompter) Choice(question string, options []string, def string) (string, error) {
	if !p.interactive {
		return def, nil
	}
	for {
		p.writeChoices(question, def, options)
		answer, err := p.readLine()
		if err != nil {
			return "", err
		}
		answer = strings.TrimSpace(answer)
		if answer == "" && def != "" {
			answer = def
		}
		if v, ok := pick(answer, options); ok {
			return v, nil
		}
		p.out.Writeln(fmt.Sprintf("<error>Value %q is invalid</error>", answer))
	}
}

// MultiChoice implements Prompter. Answers are separated by commas.
func (p *LinePrompter) MultiChoice(question string, options, defs []string) ([]string, error) {
	if !p.interactive {
		return defs, nil
	}
	def := strings.Join(defs, ",")
	for {
		p.writeChoices(question, def, options)
		answer, err := p.readLine()
		if err != nil {
			return nil, err
		}
		answer = strings.TrimSpace(answer)
		if answer == "" {
			if len(defs) > 0 {
				return defs, nil
			}
		}
		var picked []string
		valid := answer != ""
		for _, a := range strings.Split(answer, ",") {
			v, ok := pick(strings.TrimSpace(a), options)
			if !ok {
				valid = false
				p.out.Writeln(fmt.Sprintf("<error>Value %q is invalid</error>", strings.TrimSpace(a)))
				break
			}
			picked = append(picked, v)
		}
		if valid {
			return picked, nil
		}
	}
}

// Anticipate implements Prompter. Line input cannot autocomplete, so the
// suggestions are not shown; it behaves like Ask.
func (p *LinePrompter) Anticipate(question string, _ []string, def string) (string, error) {
	return p.Ask(question, def)
}

type promptKind string

const (
	kindQuestion     promptKind = "question"
	kindSecret       promptKind = "secret"
	kindConfirmation promptKind = "confirmation"
	kindChoice       promptKind = "choice"
)

type expectation struct {
	kind    promptKind
	q       string
	answer  string
	answers []string
	yes     bool
	options []string
	used    bool
}

// FakePrompter answers prompts from scripted expectations, the equivalent
// of the source framework's expectsQuestion and expectsConfirmation test
// helpers. A question without a matching expectation returns an error.
//
//	f := console.NewFakePrompter().
//		ExpectQuestion("What is your name?", "Taylor").
//		ExpectConfirmation("Continue?", true)
//	app.SetPrompter(f)
//	...
//	if err := f.Verify(); err != nil { t.Fatal(err) }
type FakePrompter struct {
	mu           sync.Mutex
	expectations []*expectation
	asked        []string
}

// NewFakePrompter returns an empty FakePrompter.
func NewFakePrompter() *FakePrompter { return &FakePrompter{} }

func (f *FakePrompter) add(e *expectation) *FakePrompter {
	f.mu.Lock()
	f.expectations = append(f.expectations, e)
	f.mu.Unlock()
	return f
}

// ExpectQuestion answers Ask or Anticipate for question.
func (f *FakePrompter) ExpectQuestion(question, answer string) *FakePrompter {
	return f.add(&expectation{kind: kindQuestion, q: question, answer: answer})
}

// ExpectSecret answers Secret for question.
func (f *FakePrompter) ExpectSecret(question, answer string) *FakePrompter {
	return f.add(&expectation{kind: kindSecret, q: question, answer: answer})
}

// ExpectConfirmation answers Confirm for question.
func (f *FakePrompter) ExpectConfirmation(question string, yes bool) *FakePrompter {
	return f.add(&expectation{kind: kindConfirmation, q: question, yes: yes})
}

// ExpectChoice answers Choice for question. When options are given, the
// prompt must offer exactly those options.
func (f *FakePrompter) ExpectChoice(question, answer string, options ...string) *FakePrompter {
	return f.add(&expectation{kind: kindChoice, q: question, answer: answer, options: options})
}

// ExpectMultiChoice answers MultiChoice for question.
func (f *FakePrompter) ExpectMultiChoice(question string, answers []string, options ...string) *FakePrompter {
	return f.add(&expectation{kind: kindChoice, q: question, answers: answers, options: options})
}

func (f *FakePrompter) take(kind promptKind, q string, options []string) (*expectation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, q)
	for _, e := range f.expectations {
		if e.used || e.kind != kind || e.q != q {
			continue
		}
		if len(e.options) > 0 && !slices.Equal(e.options, options) {
			return nil, fmt.Errorf("console: %s %q offered options %q, expected %q", kind, q, options, e.options)
		}
		e.used = true
		return e, nil
	}
	return nil, fmt.Errorf("console: unexpected %s %q", kind, q)
}

// Ask implements Prompter.
func (f *FakePrompter) Ask(question, _ string) (string, error) {
	e, err := f.take(kindQuestion, question, nil)
	if err != nil {
		return "", err
	}
	return e.answer, nil
}

// Secret implements Prompter.
func (f *FakePrompter) Secret(question string) (string, error) {
	e, err := f.take(kindSecret, question, nil)
	if err != nil {
		return "", err
	}
	return e.answer, nil
}

// Confirm implements Prompter.
func (f *FakePrompter) Confirm(question string, _ bool) (bool, error) {
	e, err := f.take(kindConfirmation, question, nil)
	if err != nil {
		return false, err
	}
	return e.yes, nil
}

// Choice implements Prompter.
func (f *FakePrompter) Choice(question string, options []string, _ string) (string, error) {
	e, err := f.take(kindChoice, question, options)
	if err != nil {
		return "", err
	}
	return e.answer, nil
}

// MultiChoice implements Prompter.
func (f *FakePrompter) MultiChoice(question string, options, _ []string) ([]string, error) {
	e, err := f.take(kindChoice, question, options)
	if err != nil {
		return nil, err
	}
	if e.answers == nil && e.answer != "" {
		return []string{e.answer}, nil
	}
	return e.answers, nil
}

// Anticipate implements Prompter.
func (f *FakePrompter) Anticipate(question string, _ []string, def string) (string, error) {
	return f.Ask(question, def)
}

// Asked returns every question asked, in order.
func (f *FakePrompter) Asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

// Verify returns an error listing the expectations that were never asked.
func (f *FakePrompter) Verify() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var missing []string
	for _, e := range f.expectations {
		if !e.used {
			missing = append(missing, fmt.Sprintf("%s %q", e.kind, e.q))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("console: expected prompts were not asked: %s", strings.Join(missing, ", "))
	}
	return nil
}

type prompterKey struct{}

// WithPrompter returns a copy of ctx whose commands use p for their
// prompts, ahead of the application's prompter: per-run answers for
// tests (the testing package's expectsQuestion) without changing the
// shared Application.
func WithPrompter(ctx context.Context, p Prompter) context.Context {
	return context.WithValue(ctx, prompterKey{}, p)
}

// PrompterFrom returns the prompter WithPrompter put in ctx, or nil.
func PrompterFrom(ctx context.Context) Prompter {
	p, _ := ctx.Value(prompterKey{}).(Prompter)
	return p
}
