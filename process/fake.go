package process

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/str"
)

// FakeMap maps command-line patterns ("git *", "*" for every command) to
// fake answers. An answer is a string or []string (the output), an int
// (the exit code), an error (returned by Run and Start), a FakeResult, a
// *Description, a *FakeSequence, or a func(Spec) any returning one of
// those. Go maps have no order, so patterns are tried from the most
// specific (most literal characters) to the least, as the HTTP client's
// FakeMap is; the source framework tries them in array order.
type FakeMap map[string]any

// FakeResult describes the result of a faked process. Output and
// ErrorOutput are a string or a []string of lines; a final newline is
// added as the source framework does.
type FakeResult struct {
	Output      any
	ErrorOutput any
	ExitCode    int
}

type fakeState struct {
	mu           sync.Mutex
	faking       bool
	stubs        []stub
	preventStray bool
	recorded     []Record
}

type stub struct {
	pattern string
	answer  any
}

// Record is a process run while faking, with its result (nil for a
// started real process, which is recorded when it starts).
type Record struct {
	Spec   Spec
	Result *Result
}

// Fake answers processes with fakes and records them. Rules are FakeMaps,
// func(Spec) any, or one answer for every command; with no rules every
// process succeeds with no output. Calling Fake again adds rules before
// the existing ones and clears the recorded processes.
func (f *Factory) Fake(rules ...any) *Factory {
	s := &f.fake
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faking = true
	s.recorded = nil
	if len(rules) == 0 {
		rules = []any{FakeResult{}}
	}
	var stubs []stub
	for _, r := range rules {
		switch v := r.(type) {
		case FakeMap:
			keys := make([]string, 0, len(v))
			for k := range v {
				keys = append(keys, k)
			}
			slices.SortFunc(keys, func(a, b string) int {
				la, lb := len(strings.ReplaceAll(a, "*", "")), len(strings.ReplaceAll(b, "*", ""))
				if la != lb {
					return lb - la
				}
				return strings.Compare(a, b)
			})
			for _, k := range keys {
				stubs = append(stubs, stub{k, v[k]})
			}
		default:
			stubs = append(stubs, stub{"*", v})
		}
	}
	s.stubs = append(stubs, s.stubs...)
	return f
}

// PreventStrayProcesses makes processes that match no fake fail with a
// *StrayProcessError instead of running; false allows them again.
func (f *Factory) PreventStrayProcesses(prevent ...bool) *Factory {
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	f.fake.preventStray = len(prevent) == 0 || prevent[0]
	f.fake.faking = true
	return f
}

// PreventingStrayProcesses reports whether stray processes are prevented.
func (f *Factory) PreventingStrayProcesses() bool {
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	return f.fake.preventStray
}

// Recorded returns the processes run while faking.
func (f *Factory) Recorded() []Record {
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	return slices.Clone(f.fake.recorded)
}

func (f *Factory) record(spec Spec, r *Result) {
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	if f.fake.faking {
		f.fake.recorded = append(f.fake.recorded, Record{spec, r})
	}
}

// fakeFor returns the fake answering spec, or an error for a stray
// process.
func (f *Factory) fakeFor(spec Spec) (fakeAnswer, bool, error) {
	s := &f.fake
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.faking {
		return fakeAnswer{}, false, nil
	}
	for _, st := range s.stubs {
		if st.pattern == "*" || str.Is(st.pattern, spec.Line) {
			return fakeAnswer{st.answer}, true, nil
		}
	}
	if s.preventStray {
		return fakeAnswer{}, false, &StrayProcessError{Command: spec.Line}
	}
	return fakeAnswer{}, false, nil
}

type fakeAnswer struct{ v any }

// resolve turns an answer into a description, following funcs and
// sequences.
func (a fakeAnswer) resolve(spec Spec) (*Description, error) {
	v := a.v
	for {
		switch x := v.(type) {
		case func(Spec) any:
			v = x(spec)
			continue
		case func() any:
			v = x()
			continue
		case *FakeSequence:
			next, err := x.next()
			if err != nil {
				return nil, err
			}
			v = next
			continue
		}
		break
	}
	switch x := v.(type) {
	case nil:
		return Describe(), nil
	case *Description:
		return x, nil
	case FakeResult:
		return x.describe(), nil
	case *FakeResult:
		return x.describe(), nil
	case *Result:
		d := Describe().ExitCode(x.exitCode)
		d.out = append(d.out, splitChunks(Stdout, x.output)...)
		d.out = append(d.out, splitChunks(Stderr, x.errorOutput)...)
		return d, nil
	case string, []string:
		return FakeResult{Output: x}.describe(), nil
	case int:
		return FakeResult{ExitCode: x}.describe(), nil
	case error:
		return nil, x
	}
	return nil, fmt.Errorf("process: unsupported fake answer %T", v)
}

func (a fakeAnswer) result(spec Spec) (*Result, error) {
	d, err := a.resolve(spec)
	if err != nil {
		return nil, err
	}
	return d.result(spec), nil
}

func (a fakeAnswer) running(spec Spec, output OutputFunc) (*fakeRunning, error) {
	d, err := a.resolve(spec)
	if err != nil {
		return nil, err
	}
	return &fakeRunning{spec: spec, d: d, handler: output, remaining: -1}, nil
}

func (r FakeResult) describe() *Description {
	d := Describe().ExitCode(r.ExitCode)
	for _, line := range lines(r.Output) {
		d.Output(line)
	}
	for _, line := range lines(r.ErrorOutput) {
		d.ErrorOutput(line)
	}
	return d
}

func lines(v any) []string {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		if x == "" {
			return nil
		}
		return []string{x}
	case []string:
		return x
	}
	return []string{fmt.Sprint(v)}
}

func splitChunks(typ OutputType, s string) []chunk {
	var out []chunk
	for _, l := range splitLines(s) {
		out = append(out, chunk{typ, l})
	}
	return out
}

// Description describes a faked process over time: its output lines, exit
// code, ID and how many Running checks it runs for. Create one with
// Describe.
type Description struct {
	out        []chunk
	exitCode   int
	pid        int
	iterations int
}

// Describe returns an empty description: no output, exit code 0, done at
// the first Running check.
func Describe() *Description { return &Description{pid: 1000} }

// Output adds a line of standard output.
func (d *Description) Output(line string) *Description {
	d.out = append(d.out, chunk{Stdout, strings.TrimRight(line, "\n") + "\n"})
	return d
}

// ErrorOutput adds a line of error output.
func (d *Description) ErrorOutput(line string) *Description {
	d.out = append(d.out, chunk{Stderr, strings.TrimRight(line, "\n") + "\n"})
	return d
}

// ReplaceOutput replaces the standard output with the lines of s.
func (d *Description) ReplaceOutput(s string) *Description {
	d.out = slices.DeleteFunc(d.out, func(c chunk) bool { return c.typ == Stdout })
	for _, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		d.Output(l)
	}
	return d
}

// ReplaceErrorOutput replaces the error output with the lines of s.
func (d *Description) ReplaceErrorOutput(s string) *Description {
	d.out = slices.DeleteFunc(d.out, func(c chunk) bool { return c.typ == Stderr })
	for _, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		d.ErrorOutput(l)
	}
	return d
}

// ExitCode sets the exit code.
func (d *Description) ExitCode(code int) *Description { d.exitCode = code; return d }

// ID sets the process ID.
func (d *Description) ID(pid int) *Description { d.pid = pid; return d }

// RunsFor makes the process report running for n Running checks.
func (d *Description) RunsFor(iterations int) *Description { d.iterations = iterations; return d }

func (d *Description) result(spec Spec) *Result {
	// As in the source framework, a fake answers with its output even
	// for a quiet, TTY or inherited-stdio process.
	r := &Result{command: spec.Line, exitCode: d.exitCode}
	var out, errOut strings.Builder
	for _, c := range d.out {
		if c.typ == Stdout {
			out.WriteString(c.buf)
		} else {
			errOut.WriteString(c.buf)
		}
	}
	r.output, r.errorOutput = out.String(), errOut.String()
	return r
}

// FakeSequence answers successive runs of a fake with successive answers.
type FakeSequence struct {
	mu            sync.Mutex
	answers       []any
	failWhenEmpty bool
	emptyAnswer   any
}

// Sequence returns a sequence of fake answers.
func Sequence(answers ...any) *FakeSequence {
	return &FakeSequence{answers: answers, failWhenEmpty: true}
}

// Push adds an answer.
func (s *FakeSequence) Push(answer any) *FakeSequence {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers = append(s.answers, answer)
	return s
}

// WhenEmpty sets the answer once the sequence is used up.
func (s *FakeSequence) WhenEmpty(answer any) *FakeSequence {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failWhenEmpty, s.emptyAnswer = false, answer
	return s
}

// DontFailWhenEmpty answers an empty success once the sequence is used up.
func (s *FakeSequence) DontFailWhenEmpty() *FakeSequence { return s.WhenEmpty(FakeResult{}) }

// IsEmpty reports whether every answer was used.
func (s *FakeSequence) IsEmpty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.answers) == 0
}

func (s *FakeSequence) next() (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.answers) == 0 {
		if s.failWhenEmpty {
			return nil, ErrSequenceEmpty
		}
		return s.emptyAnswer, nil
	}
	a := s.answers[0]
	s.answers = s.answers[1:]
	return a, nil
}

// TB is the subset of testing.TB the assertions and Fake use.
type TB = support.TB

// Fake replaces the default factory with a faking one until the test ends
// and returns it, for assertions.
func Fake(t TB, rules ...any) *Factory {
	t.Helper()
	f := NewFactory().Fake(rules...)
	prev := SetDefault(f)
	t.Cleanup(func() { SetDefault(prev) })
	return f
}

// matcher turns an assertion argument into a predicate: a command line, a
// []string program and arguments, a func(Spec) bool or a
// func(Spec, *Result) bool.
func matcher(m any) func(Record) bool {
	switch x := m.(type) {
	case string:
		return func(r Record) bool { return r.Spec.Line == x }
	case []string:
		return func(r Record) bool {
			if r.Spec.Args != nil {
				return slices.Equal(r.Spec.Args, x)
			}
			return r.Spec.Line == quoteArgs(x)
		}
	case func(Spec) bool:
		return func(r Record) bool { return x(r.Spec) }
	case func(Spec, *Result) bool:
		return func(r Record) bool { return x(r.Spec, r.Result) }
	}
	panic(fmt.Sprintf("process: unsupported assertion matcher %T", m))
}

func (f *Factory) count(m any) int {
	match := matcher(m)
	n := 0
	for _, r := range f.Recorded() {
		if match(r) {
			n++
		}
	}
	return n
}

// AssertRan fails t unless a recorded process matches m: a command line,
// a []string program and arguments, a func(Spec) bool or a func(Spec,
// *Result) bool.
func (f *Factory) AssertRan(t TB, m any) {
	t.Helper()
	if f.count(m) == 0 {
		t.Errorf("An expected process was not invoked.")
	}
}

// AssertRanTimes fails t unless exactly times recorded processes match m.
func (f *Factory) AssertRanTimes(t TB, m any, times int) {
	t.Helper()
	if n := f.count(m); n != times {
		t.Errorf("An expected process ran %d times instead of %d times.", n, times)
	}
}

// AssertNotRan fails t when a recorded process matches m.
func (f *Factory) AssertNotRan(t TB, m any) {
	t.Helper()
	if f.count(m) != 0 {
		t.Errorf("An unexpected process was invoked.")
	}
}

// AssertDidntRun is AssertNotRan.
func (f *Factory) AssertDidntRun(t TB, m any) {
	t.Helper()
	f.AssertNotRan(t, m)
}

// AssertNothingRan fails t when any process was recorded.
func (f *Factory) AssertNothingRan(t TB) {
	t.Helper()
	if n := len(f.Recorded()); n != 0 {
		t.Errorf("An unexpected process was invoked (%d processes ran).", n)
	}
}

// AssertRanInOrder fails t unless the recorded processes match ms, one by
// one and in order.
func (f *Factory) AssertRanInOrder(t TB, ms ...any) {
	t.Helper()
	rec := f.Recorded()
	if len(rec) != len(ms) {
		t.Errorf("Expected %d processes to run, but %d ran.", len(ms), len(rec))
		return
	}
	for i, m := range ms {
		if !matcher(m)(rec[i]) {
			t.Errorf("Process #%d [%s] did not match the expected process.", i+1, rec[i].Spec.Line)
			return
		}
	}
}
