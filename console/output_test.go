package console

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// newTestIO returns an IO writing to a buffer, not decorated.
func newTestIO(t *testing.T, sig string, argv ...string) (*IO, *bytes.Buffer) {
	t.Helper()
	t.Setenv("COLUMNS", "80")
	var buf bytes.Buffer
	out := NewOutput(&buf, false, VerbosityNormal)
	in := bind(t, sig, argv...)
	return &IO{input: in, out: out, errOut: out, prompter: NewLinePrompter(strings.NewReader(""), out, false)}, &buf
}

func TestFormat(t *testing.T) {
	tests := []struct {
		in        string
		plain     string
		decorated string
	}{
		{"plain", "plain", "plain"},
		{"<info>ok</info>", "ok", "\x1b[32mok\x1b[39m"},
		{"<comment>c</>", "c", "\x1b[33mc\x1b[39m"},
		{"<error>e</error>", "e", "\x1b[37;41me\x1b[39;49m"},
		{"<question>q</question>", "q", "\x1b[30;46mq\x1b[39;49m"},
		{"<fg=red;options=bold>x</>", "x", "\x1b[31;1mx\x1b[39;22m"},
		{"<fg=gray>.</>", ".", "\x1b[90m.\x1b[39m"},
		{"<bg=bright-blue>b</>", "b", "\x1b[104mb\x1b[49m"},
		{"a <info>b <comment>c</comment> d</info> e", "a b c d e", "a \x1b[32mb \x1b[39m\x1b[33mc\x1b[39m\x1b[32m d\x1b[39m e"},
		{"<unknown>x</unknown>", "<unknown>x</unknown>", "<unknown>x</unknown>"},
		{"<fg=nocolor>x</>", "<fg=nocolor>x</>", "<fg=nocolor>x</>"},
		{"<bg=nocolor>x</>", "<bg=nocolor>x</>", "<bg=nocolor>x</>"},
		{"<options=nope>x</>", "<options=nope>x</>", "<options=nope>x</>"},
		{"<foo=bar>x</>", "<foo=bar>x</>", "<foo=bar>x</>"},
		{`\<info>literal`, "<info>literal", "<info>literal"},
		{"</>", "</>", "</>"},
	}
	for _, tt := range tests {
		if got := Format(tt.in, false); got != tt.plain {
			t.Errorf("Format(%q, false) = %q, want %q", tt.in, got, tt.plain)
		}
		if got := Format(tt.in, true); got != tt.decorated {
			t.Errorf("Format(%q, true) = %q, want %q", tt.in, got, tt.decorated)
		}
	}
	if Escape("<info>x</info>") != `\<info>x\</info>` || Format(Escape("<info>x</info>"), true) != "<info>x</info>" {
		t.Error("Escape round trip failed")
	}
}

func TestWidth(t *testing.T) {
	tests := map[string]int{
		"abc": 3, "<info>abc</info>": 3, "ユーザー": 8, "\x1b[32mok\x1b[39m": 2, "é": 1,
	}
	for in, want := range tests {
		if got := Width(in); got != want {
			t.Errorf("Width(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestOutputVerbosityAndNewLines(t *testing.T) {
	// Source: OutputStyleTest::testDetectsNewLine, testDetectsNewLineOnWrite, testDetectsNewLineOnWriteln
	var buf bytes.Buffer
	o := NewOutput(&buf, false, VerbosityNormal)
	if o.NewLinesWritten() != 1 {
		t.Errorf("initial new lines = %d", o.NewLinesWritten())
	}
	o.Write("text")
	if o.NewLinesWritten() != 0 {
		t.Error("after text")
	}
	o.Writeln("")
	o.Write("\n")
	if o.NewLinesWritten() != 2 {
		t.Errorf("after two new lines = %d", o.NewLinesWritten())
	}
	o.Writeln("x")
	if o.NewLinesWritten() != 1 {
		t.Error("after writeln")
	}
	o.WriteAt(VerbosityVerbose, "hidden", true)
	if strings.Contains(buf.String(), "hidden") {
		t.Error("verbose text written at normal verbosity")
	}
	o.SetVerbosity(VerbosityDebug)
	o.WriteAt(VerbosityVerbose, "shown", false)
	if !strings.Contains(buf.String(), "shown") || o.Verbosity() != VerbosityDebug || o.Writer() != &buf {
		t.Error("verbose text missing")
	}
	o.SetDecorated(true)
	if !o.Decorated() {
		t.Error("SetDecorated")
	}
}

func TestDecorationDetection(t *testing.T) {
	var buf bytes.Buffer
	if detectDecoration(&buf) || IsTerminal(&buf) {
		t.Error("buffer is not a terminal")
	}
	t.Setenv("NO_COLOR", "1")
	if detectDecoration(os.Stdout) {
		t.Error("NO_COLOR ignored")
	}
	os.Unsetenv("NO_COLOR")
	t.Setenv("TERM", "dumb")
	if detectDecoration(os.Stdout) {
		t.Error("TERM=dumb ignored")
	}
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if IsTerminal(f) {
		t.Error("regular file reported as terminal")
	}
	// The null device is a character device, but not a terminal: input
	// from </dev/null (NUL on Windows) must not be asked questions.
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if IsTerminal(null) {
		t.Error(os.DevNull + " reported as terminal")
	}
	t.Setenv("COLUMNS", "120")
	if TerminalWidth() != 120 {
		t.Error("COLUMNS ignored")
	}
	t.Setenv("COLUMNS", "x")
	if TerminalWidth() != 80 {
		t.Error("default width")
	}
}

func TestIOLines(t *testing.T) {
	io, buf := newTestIO(t, "cmd")
	io.Line("plain")
	io.Info("info")
	io.Comment("comment")
	io.Question("question")
	io.Error("error")
	io.Warn("warn")
	io.Line("styled", "info")
	io.NewLine(2)
	io.Write("w")
	io.Writeln("")
	want := "plain\ninfo\ncomment\nquestion\nerror\nwarn\nstyled\n\n\nw\n"
	if buf.String() != want {
		t.Errorf("got %q", buf.String())
	}
}

func TestIOAlert(t *testing.T) {
	io, buf := newTestIO(t, "cmd")
	io.Alert("Danger")
	want := "******************\n*     Danger     *\n******************\n\n"
	if buf.String() != want {
		t.Errorf("got %q", buf.String())
	}
}

func TestIOTable(t *testing.T) {
	io, buf := newTestIO(t, "cmd")
	io.Table([]string{"Name", "Email"}, [][]string{{"Taylor", "taylor@example.com"}, {"Ünal"}})
	want := "" +
		"+--------+--------------------+\n" +
		"| Name   | Email              |\n" +
		"+--------+--------------------+\n" +
		"| Taylor | taylor@example.com |\n" +
		"| Ünal   |                    |\n" +
		"+--------+--------------------+\n"
	if buf.String() != want {
		t.Errorf("got\n%s", buf.String())
	}

	io, buf = newTestIO(t, "cmd")
	io.Table(nil, [][]string{{"a"}})
	if buf.String() != "+---+\n| a |\n+---+\n" {
		t.Errorf("headless table:\n%s", buf.String())
	}
}

func TestIOVerbosity(t *testing.T) {
	io, buf := newTestIO(t, "cmd")
	io.At(VerbosityVerbose).Info("hidden")
	ran := false
	io.Verbose(func() { ran = true })
	if buf.Len() != 0 || ran {
		t.Error("verbose output at normal verbosity")
	}
	io.out.SetVerbosity(VerbosityDebug)
	io.At(VerbosityVerbose).Info("shown")
	io.Verbose(func() { ran = true })
	if !strings.Contains(buf.String(), "shown") || !ran || !io.IsVerbose() || !io.IsVeryVerbose() || !io.IsDebug() || io.IsQuiet() {
		t.Error("verbose output missing")
	}
	io.out.SetVerbosity(VerbosityQuiet)
	io.Info("quiet")
	if strings.Contains(buf.String(), "quiet") || !io.IsQuiet() {
		t.Error("output written while quiet")
	}
}

func TestIOAccessors(t *testing.T) {
	io, _ := newTestIO(t, "cmd {name} {list*} {--o=} {--f} {--m=*}", "a", "b", "c", "--o=x", "--f", "--m=1")
	if io.Argument("name") != "a" || len(io.ArgumentArray("list")) != 2 || io.Option("o") != "x" ||
		!io.OptionBool("f") || len(io.OptionArray("m")) != 1 || io.Input() == nil ||
		io.Output() == nil || io.ErrorOutput() == nil || io.Interactive() || io.Prompter() == nil {
		t.Error("accessors broken")
	}
	if _, err := io.Call(t.Context(), "x"); err == nil {
		t.Error("Call without application should fail")
	}
	if _, err := io.CallSilently(t.Context(), "x"); err == nil {
		t.Error("CallSilently without application should fail")
	}
}

func TestProgressBar(t *testing.T) {
	io, buf := newTestIO(t, "cmd")
	p := io.Progress(10)
	p.Advance()
	p.Advance(2)
	if p.Current() != 3 || buf.Len() != 0 {
		t.Errorf("undecorated progress drew early: %q", buf.String())
	}
	p.Finish()
	if buf.String() != " 10/10 [============================] 100%\n" {
		t.Errorf("finish = %q", buf.String())
	}

	io, buf = newTestIO(t, "cmd")
	io.out.SetDecorated(true)
	p = io.Progress(4)
	p.Advance()
	if !strings.Contains(buf.String(), "\r 1/4 [=======>--------------------]  25%") {
		t.Errorf("decorated progress = %q", buf.String())
	}
	p.Advance(10)
	if p.max != 11 {
		t.Errorf("max did not grow: %d", p.max)
	}

	io, buf = newTestIO(t, "cmd")
	p = io.Progress(0)
	p.Advance()
	p.Finish()
	if buf.String() != " 1 [----------------------------]\n" {
		t.Errorf("unbounded progress = %q", buf.String())
	}
}

func TestComponentsLines(t *testing.T) {
	// Source: ComponentsTest::testInfo, testSuccess, testWarn, testError
	tests := []struct {
		render func(c *Components, s string)
		want   string
	}{
		{(*Components).Info, "   INFO  The application is in the [production] environment."},
		{(*Components).Success, "   SUCCESS  The application is in the [production] environment."},
		{(*Components).Warn, "   WARN  The application is in the [production] environment."},
		{(*Components).Error, "   ERROR  The application is in the [production] environment."},
	}
	for _, tt := range tests {
		io, buf := newTestIO(t, "cmd")
		tt.render(io.Components(), "The application is in the [production] environment")
		if got := buf.String(); got != "\n"+tt.want+"\n\n" {
			t.Errorf("got %q, want %q", got, "\n"+tt.want+"\n\n")
		}
	}

	// The top margin depends on the new lines already written.
	io, buf := newTestIO(t, "cmd")
	io.Components().Info("one")
	io.Components().Line("bogus", "two?")
	if buf.String() != "\n   INFO  one.\n\n   INFO  two?\n\n" {
		t.Errorf("stacked lines = %q", buf.String())
	}

	io, buf = newTestIO(t, "cmd")
	io.out.SetDecorated(true)
	io.Components().Error("Bad [thing]")
	if !strings.Contains(buf.String(), "\x1b[37;41m ERROR \x1b[39;49m") || !strings.Contains(buf.String(), "\x1b[1m[thing]\x1b[22m") {
		t.Errorf("decorated = %q", buf.String())
	}
}

func TestComponentsAlert(t *testing.T) {
	// Source: ComponentsTest::testAlert
	io, buf := newTestIO(t, "cmd")
	io.Components().Alert("The application is in the [production] environment")
	if !strings.Contains(buf.String(), "THE APPLICATION IS IN THE [PRODUCTION] ENVIRONMENT.") {
		t.Errorf("got %q", buf.String())
	}
	lines := strings.Split(buf.String(), "\n")
	if len(lines) != 6 || len(lines[1]) != 78 || len(lines[2]) != 78 {
		t.Errorf("alert layout = %q", lines)
	}
}

func TestComponentsBulletList(t *testing.T) {
	// Source: ComponentsTest::testBulletList
	io, buf := newTestIO(t, "cmd")
	io.Components().BulletList("ls -la", "php artisan inspire.")
	if buf.String() != "  ⇂ ls -la\n  ⇂ php artisan inspire\n" {
		t.Errorf("got %q", buf.String())
	}
}

func TestComponentsTwoColumnDetail(t *testing.T) {
	// Source: ComponentsTest::testTwoColumnDetail, testTwoColumnDetailPreservesTrailingPunctuationInValue
	io, buf := newTestIO(t, "cmd")
	io.Components().TwoColumnDetail("First", "Second")
	io.Components().TwoColumnDetail("Key.", "value!")
	io.Components().TwoColumnDetail("Only", "")
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	// Two columns of margin on each side, as the source's mx-2.
	want0 := "  First " + strings.Repeat(".", 76-6-7) + " Second  "
	if lines[0] != want0 || len(lines[0]) != 80 {
		t.Errorf("line 0 = %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "  Key ") || !strings.HasSuffix(lines[1], " value!  ") {
		t.Errorf("line 1 = %q", lines[1])
	}
	if lines[2] != "  Only "+strings.Repeat(".", 76-5)+"  " {
		t.Errorf("line 2 = %q", lines[2])
	}
}

func TestComponentsTask(t *testing.T) {
	// Source: ComponentsTest::testTask
	boom := errors.New("boom")
	tests := []struct {
		fn      func() error
		status  string
		wantErr error
	}{
		{func() error { return nil }, "DONE", nil},
		{func() error { return boom }, "FAIL", boom},
		{func() error { return ErrSkipped }, "SKIPPED", nil},
		{nil, "DONE", nil},
	}
	for _, tt := range tests {
		io, buf := newTestIO(t, "cmd")
		err := io.Components().Task("My task", tt.fn)
		if !errors.Is(err, tt.wantErr) || !strings.HasPrefix(buf.String(), "  My task ") || !strings.HasSuffix(buf.String(), " "+tt.status+"\n") {
			t.Errorf("got %q err=%v", buf.String(), err)
		}
		if tt.fn != nil && !strings.Contains(buf.String(), "ms ") {
			t.Errorf("runtime missing: %q", buf.String())
		}
	}
}

func TestComponentsTaskAlignsMultibyte(t *testing.T) {
	// Source: ComponentsTest::testTaskAlignsMultibyteDescriptions
	io, buf := newTestIO(t, "cmd")
	_ = io.Components().Task("Synchronizing users", nil)
	_ = io.Components().Task("ユーザーを同期", nil)
	lines := strings.Split(buf.String(), "\n")
	if Width(lines[0]) != Width(lines[1]) {
		t.Errorf("widths differ: %d vs %d", Width(lines[0]), Width(lines[1]))
	}
}

func TestComponentsRelativePaths(t *testing.T) {
	io, buf := newTestIO(t, "cmd")
	io.basePath = "/app/"
	io.Components().Info("Created /app/config/cache.go")
	if !strings.Contains(buf.String(), "Created config/cache.go.") {
		t.Errorf("got %q", buf.String())
	}
}

func TestDurationForHumans(t *testing.T) {
	tests := map[time.Duration]string{
		1234 * time.Microsecond:                  "1.23ms",
		time.Second:                              "1000.00ms",
		time.Second + 520*time.Millisecond:       "1s 520ms",
		61*time.Minute + 2*time.Second:           "1h 1m 2s",
		2*time.Minute + 5*time.Millisecond + 999: "2m 5ms",
	}
	for d, want := range tests {
		if got := durationForHumans(d); got != want {
			t.Errorf("durationForHumans(%v) = %q, want %q", d, got, want)
		}
	}
}
