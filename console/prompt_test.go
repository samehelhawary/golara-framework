package console

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

func linePrompter(input string, interactive bool) (*LinePrompter, *bytes.Buffer) {
	var buf bytes.Buffer
	return NewLinePrompter(strings.NewReader(input), NewOutput(&buf, false, VerbosityNormal), interactive), &buf
}

func TestLinePrompterAsk(t *testing.T) {
	p, out := linePrompter("Taylor\n\n", true)
	got, err := p.Ask("What is your name?", "")
	if err != nil || got != "Taylor" {
		t.Fatalf("Ask = %q, %v", got, err)
	}
	if out.String() != " What is your name?:\n > \n" {
		t.Errorf("rendered %q", out.String())
	}
	out.Reset()
	got, _ = p.Ask("Name?", "Otwell")
	if got != "Otwell" || out.String() != " Name? [Otwell]:\n > \n" {
		t.Errorf("default answer = %q, rendered %q", got, out.String())
	}
	if _, err := p.Ask("More?", ""); !errors.Is(err, ErrMissingInput) {
		t.Errorf("EOF err = %v", err)
	}

	p, _ = linePrompter("last line without newline", true)
	if got, err := p.Ask("q", ""); err != nil || got != "last line without newline" {
		t.Errorf("unterminated line = %q, %v", got, err)
	}
}

func TestLinePrompterConfirm(t *testing.T) {
	// Source: ComponentsTest::testConfirm
	tests := []struct {
		input string
		def   bool
		want  bool
	}{
		{"\n", false, false},
		{"\n", true, true},
		{"yes\n", false, true},
		{"Y\n", false, true},
		{"no\n", true, false},
		{"maybe\n", true, false},
	}
	for _, tt := range tests {
		p, _ := linePrompter(tt.input, true)
		if got, err := p.Confirm("Question?", tt.def); err != nil || got != tt.want {
			t.Errorf("Confirm(%q, %v) = %v, %v", tt.input, tt.def, got, err)
		}
	}
	p, out := linePrompter("y\n", true)
	_, _ = p.Confirm("Sure?", false)
	if !strings.HasPrefix(out.String(), " Sure? (yes/no) [no]:\n") {
		t.Errorf("rendered %q", out.String())
	}
	p, _ = linePrompter("", true)
	if _, err := p.Confirm("Sure?", true); !errors.Is(err, ErrMissingInput) {
		t.Errorf("EOF err = %v", err)
	}
}

func TestLinePrompterChoice(t *testing.T) {
	// Source: ComponentsTest::testChoice, CommandTest::testChoiceIsSingleSelectByDefault
	p, out := linePrompter("a\n", true)
	if got, err := p.Choice("Question?", []string{"a", "b"}, ""); err != nil || got != "a" {
		t.Errorf("Choice = %q, %v", got, err)
	}
	if out.String() != " Question?:\n  [0] a\n  [1] b\n > \n" {
		t.Errorf("rendered %q", out.String())
	}

	p, out = linePrompter("x\n1\n", true)
	if got, _ := p.Choice("Q", []string{"a", "b"}, ""); got != "b" || !strings.Contains(out.String(), `Value "x" is invalid`) {
		t.Errorf("retry Choice = %q, %q", got, out.String())
	}
	p, _ = linePrompter("\n", true)
	if got, _ := p.Choice("Q", []string{"a", "b"}, "b"); got != "b" {
		t.Errorf("default Choice = %q", got)
	}
	p, _ = linePrompter("", true)
	if _, err := p.Choice("Q", []string{"a"}, ""); !errors.Is(err, ErrMissingInput) {
		t.Errorf("EOF err = %v", err)
	}
}

func TestLinePrompterMultiChoice(t *testing.T) {
	// Source: CommandTest::testChoiceWithMultiselect
	p, out := linePrompter("0, b\n", true)
	if got, err := p.MultiChoice("Pick", []string{"a", "b", "c"}, nil); err != nil || !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("MultiChoice = %v, %v", got, err)
	}
	if !strings.Contains(out.String(), "[2] c") {
		t.Errorf("rendered %q", out.String())
	}
	p, out = linePrompter("z\n\nc\n", true)
	got, _ := p.MultiChoice("Pick", []string{"a", "c"}, nil)
	if !slices.Equal(got, []string{"c"}) || !strings.Contains(out.String(), `Value "z" is invalid`) {
		t.Errorf("retry MultiChoice = %v, %q", got, out.String())
	}
	p, _ = linePrompter("\n", true)
	if got, _ := p.MultiChoice("Pick", []string{"a", "c"}, []string{"c"}); !slices.Equal(got, []string{"c"}) {
		t.Errorf("default MultiChoice = %v", got)
	}
	p, _ = linePrompter("", true)
	if _, err := p.MultiChoice("Pick", []string{"a"}, nil); !errors.Is(err, ErrMissingInput) {
		t.Errorf("EOF err = %v", err)
	}
}

func TestLinePrompterSecretAndAnticipate(t *testing.T) {
	p, _ := linePrompter("hunter2\nred\n", true)
	if got, err := p.Secret("Password?"); err != nil || got != "hunter2" {
		t.Errorf("Secret = %q, %v", got, err)
	}
	if got, _ := p.Anticipate("Color?", []string{"red", "blue"}, ""); got != "red" {
		t.Errorf("Anticipate = %q", got)
	}
}

func TestLinePrompterNonInteractive(t *testing.T) {
	p, out := linePrompter("ignored\n", false)
	a, _ := p.Ask("q", "def")
	s, _ := p.Secret("q")
	c, _ := p.Confirm("q", true)
	ch, _ := p.Choice("q", []string{"x", "y"}, "y")
	m, _ := p.MultiChoice("q", []string{"x"}, []string{"x"})
	if a != "def" || s != "" || !c || ch != "y" || !slices.Equal(m, []string{"x"}) || out.Len() != 0 {
		t.Errorf("non-interactive answers: %q %q %v %q %v (output %q)", a, s, c, ch, m, out.String())
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestLinePrompterReadError(t *testing.T) {
	var buf bytes.Buffer
	p := NewLinePrompter(failingReader{}, NewOutput(&buf, false, VerbosityNormal), true)
	if _, err := p.Ask("q", ""); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("err = %v", err)
	}
}

func TestFakePrompter(t *testing.T) {
	f := NewFakePrompter().
		ExpectQuestion("Name?", "Taylor").
		ExpectSecret("Password?", "secret").
		ExpectConfirmation("Continue?", true).
		ExpectChoice("Color?", "red", "red", "blue").
		ExpectMultiChoice("Tags?", []string{"a", "b"}).
		ExpectChoice("Single as multi?", "x").
		ExpectQuestion("Guess?", "42")

	if err := f.Verify(); err == nil || !strings.Contains(err.Error(), `question "Name?"`) {
		t.Errorf("Verify before asking = %v", err)
	}
	// Questions may be asked in any order.
	if ok, _ := f.Confirm("Continue?", false); !ok {
		t.Error("Confirm")
	}
	if v, _ := f.Ask("Name?", ""); v != "Taylor" {
		t.Error("Ask")
	}
	if v, _ := f.Secret("Password?"); v != "secret" {
		t.Error("Secret")
	}
	if v, err := f.Choice("Color?", []string{"red", "blue"}, ""); v != "red" || err != nil {
		t.Errorf("Choice = %q, %v", v, err)
	}
	if v, _ := f.MultiChoice("Tags?", []string{"a", "b"}, nil); !slices.Equal(v, []string{"a", "b"}) {
		t.Error("MultiChoice")
	}
	if v, _ := f.MultiChoice("Single as multi?", []string{"x"}, nil); !slices.Equal(v, []string{"x"}) {
		t.Error("MultiChoice with a single answer")
	}
	if v, _ := f.Anticipate("Guess?", nil, ""); v != "42" {
		t.Error("Anticipate")
	}
	if err := f.Verify(); err != nil {
		t.Error(err)
	}
	if len(f.Asked()) != 7 {
		t.Errorf("Asked = %v", f.Asked())
	}

	// Unexpected and repeated questions fail.
	for _, call := range []func() error{
		func() error { _, err := f.Ask("Name?", ""); return err },
		func() error { _, err := f.Secret("Other?"); return err },
		func() error { _, err := f.Confirm("Other?", true); return err },
		func() error { _, err := f.Choice("Other?", nil, ""); return err },
		func() error { _, err := f.MultiChoice("Other?", nil, nil); return err },
	} {
		if err := call(); err == nil {
			t.Error("unexpected question accepted")
		}
	}

	g := NewFakePrompter().ExpectChoice("Color?", "red", "red", "blue")
	if _, err := g.Choice("Color?", []string{"red"}, ""); err == nil || !strings.Contains(err.Error(), "offered options") {
		t.Errorf("option mismatch err = %v", err)
	}
}

func TestWithPrompterOverridesTheApplicationPrompter(t *testing.T) {
	app := New("test", "1")
	app.SetPrompter(NewFakePrompter().ExpectQuestion("Name?", "app"))
	_ = app.Register(NewClosure("greet", func(_ context.Context, io *IO) error {
		name, err := io.Ask("Name?", "")
		io.Line("hi " + name)
		return err
	}))
	ctx := WithPrompter(context.Background(), NewFakePrompter().ExpectQuestion("Name?", "ctx"))
	var out bytes.Buffer
	if code := app.Run(ctx, []string{"greet"}, strings.NewReader(""), &out, &out); code != 0 || out.String() != "hi ctx\n" {
		t.Errorf("Run = %d %q", code, out.String())
	}
	if PrompterFrom(context.Background()) != nil {
		t.Errorf("PrompterFrom on an empty context")
	}
}

func TestTableLines(t *testing.T) {
	plain := TableLines([]string{"A"}, [][]string{{"x", "yy"}}, false)
	want := []string{"+---+----+", "| A |    |", "+---+----+", "| x | yy |", "+---+----+"}
	if strings.Join(plain, "\n") != strings.Join(want, "\n") {
		t.Errorf("TableLines = %q", plain)
	}
	if styled := TableLines([]string{"A"}, nil, true); styled[1] != "| <info>A</info> |" {
		t.Errorf("styled = %q", styled)
	}
}
