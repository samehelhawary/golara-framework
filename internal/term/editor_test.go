package term

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	up    = "\x1b[A"
	down  = "\x1b[B"
	right = "\x1b[C"
	left  = "\x1b[D"
)

func TestReadLineKeys(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, keys, want string
	}{
		{"plain", "hello\r", "hello"},
		{"newline submits", "hello\n", "hello"},
		{"left and insert", "helo" + left + "l\r", "hello"},
		{"right at end does nothing", "ab" + right + right + "c\r", "abc"},
		{"left at start does nothing", "b" + left + left + "a\r", "ab"},
		{"home and end", "bc\x1b[Ha\x1b[Fd\r", "abcd"},
		{"ss3 home and end", "bc\x1bOHa\x1bOFd\r", "abcd"},
		{"tilde home and end", "bc\x1b[1~a\x1b[4~d\x1b[7~>\x1b[8~<\r", ">abcd<"},
		{"ss3 arrows", "ac\x1bODb\x1bOC!\r", "abc!"},
		{"ctrl a and e", "bc\x01a\x05d\r", "abcd"},
		{"ctrl b and f", "ac\x02b\x06d\r", "abcd"},
		{"backspace", "abcd\x7f\x7f\r", "ab"},
		{"ctrl h", "abc\x08\r", "ab"},
		{"backspace at start", "\x7fab\r", "ab"},
		{"delete", "abcd" + left + left + "\x1b[3~\r", "abd"},
		{"delete at end", "ab\x1b[3~\r", "ab"},
		{"ctrl d deletes", "abc\x01\x04\r", "bc"},
		{"ctrl u", "hello world" + left + left + "\x15\r", "ld"},
		{"ctrl k", "hello world\x01" + right + right + "\x0b\r", "he"},
		{"ctrl w", "foo bar  \x17\r", "foo "},
		{"ctrl w at start", "\x17x\r", "x"},
		{"word moves", "foo bar baz\x1b[1;5D\x1b[1;5D_\x1b[1;5C!\r", "foo _bar! baz"},
		{"alt word moves", "foo bar\x1bb_\x1bf!\x1b[1;3D-\r", "foo -_bar!"},
		{"utf-8", "héllo" + left + left + left + "\x7fe\r", "hello"},
		{"wide characters", "日本" + left + "x\r", "日x本"},
		{"control characters ignored", "a\x00\x1cb\r", "ab"},
		{"unknown escapes ignored", "a\x1bx\x1b[5~\x1b[Zb\r", "ab"},
		{"ctrl l keeps the line", "ab\x0cc\r", "abc"},
		{"crlf is one enter", "a\r\n", "a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			e := NewEditor(strings.NewReader(tt.keys), &out)
			got, err := e.ReadLine("> ")
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("line %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReadLineCRLFAcrossLines(t *testing.T) {
	t.Parallel()
	e := NewEditor(strings.NewReader("a\r\nb\r\n"), io.Discard)
	for _, want := range []string{"a", "b"} {
		got, err := e.ReadLine("> ")
		if err != nil || got != want {
			t.Fatalf("%q %v, want %q", got, err, want)
		}
	}
	if _, err := e.ReadLine("> "); !errors.Is(err, io.EOF) {
		t.Fatalf("end: %v", err)
	}
}

func TestReadLineEnds(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	e := NewEditor(strings.NewReader("abc\x03\x04"), &out)
	if _, err := e.ReadLine("> "); !errors.Is(err, ErrInterrupted) {
		t.Fatalf("Ctrl+C: %v", err)
	}
	if !strings.Contains(out.String(), "^C\r\n") {
		t.Fatalf("output %q", out.String())
	}
	if _, err := e.ReadLine("> "); !errors.Is(err, io.EOF) {
		t.Fatalf("Ctrl+D: %v", err)
	}
	// The end of the input submits a pending line, then ends.
	e = NewEditor(strings.NewReader("tail"), io.Discard)
	if got, err := e.ReadLine("> "); err != nil || got != "tail" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := e.ReadLine("> "); !errors.Is(err, io.EOF) {
		t.Fatalf("end: %v", err)
	}
	// An escape cut off by the end of the input.
	for _, keys := range []string{"\x1b", "\x1b[", "\x1bO"} {
		if _, err := NewEditor(strings.NewReader(keys), io.Discard).ReadLine("> "); !errors.Is(err, io.EOF) {
			t.Fatalf("%q: %v", keys, err)
		}
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("broken") }

type failReader struct{}

func (failReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

func TestReadLineIOErrors(t *testing.T) {
	t.Parallel()
	if _, err := NewEditor(strings.NewReader("a\r"), failWriter{}).ReadLine("> "); err == nil {
		t.Fatal("write error not returned")
	}
	if _, err := NewEditor(failReader{}, io.Discard).ReadLine("> "); err == nil || errors.Is(err, io.EOF) {
		t.Fatalf("read error: %v", err)
	}
}

func TestReadLineRedraw(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	e := NewEditor(strings.NewReader("ab"+left+"\r"), &out)
	if _, err := e.ReadLine("> "); err != nil {
		t.Fatal(err)
	}
	want := "\r> \x1b[K" + // the prompt
		"\r> a\x1b[K" + "\r> ab\x1b[K" + // typing
		"\r> ab\x1b[K\x1b[1D" + // left
		"\r> ab\x1b[K\r\n" // enter: the cursor goes to the end first
	if out.String() != want {
		t.Fatalf("output\n%q, want\n%q", out.String(), want)
	}
	out.Reset()
	e = NewEditor(strings.NewReader("日本"+left+"\r"), &out)
	if _, err := e.ReadLine(""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "\r日本\x1b[K\x1b[2D") {
		t.Fatalf("a wide character is two columns: %q", out.String())
	}
}

func TestHistoryBrowsing(t *testing.T) {
	t.Parallel()
	h := NewHistory(0)
	for _, l := range []string{"one", "two", "three"} {
		_ = h.Add(l)
	}
	tests := []struct{ keys, want string }{
		{up + "\r", "three"},
		{up + up + "\r", "two"},
		{up + up + up + up + "\r", "one"},
		{"\x10\x10\r", "two"},
		{"draft" + up + down + "\r", "draft"},
		{"draft" + up + up + down + "\r", "three"},
		{"draft" + up + "\x0e\r", "draft"},
		{down + "x\r", "x"},
		{up + "!\r", "three!"},
	}
	for _, tt := range tests {
		e := NewEditor(strings.NewReader(tt.keys), io.Discard, WithHistory(NewHistory(0)))
		for _, l := range h.Entries() {
			_ = e.History().Add(l)
		}
		got, err := e.ReadLine("> ")
		if err != nil || got != tt.want {
			t.Errorf("%q: %q %v, want %q", tt.keys, got, err, tt.want)
		}
	}
}

func TestEditorAddsToHistory(t *testing.T) {
	t.Parallel()
	e := NewEditor(strings.NewReader("a\rb\r   \ra\r"+up+up+"\r"), io.Discard)
	for range 4 {
		if _, err := e.ReadLine("> "); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(e.History().Entries(), ","); got != "b,a" {
		t.Fatalf("history %s", got)
	}
	if got, _ := e.ReadLine("> "); got != "b" {
		t.Fatalf("up up = %q", got)
	}
}

func TestCompletion(t *testing.T) {
	t.Parallel()
	words := []string{"count", "config", "columns", "cache_get", "cache_put", ":help", "upper"}
	complete := func(string) []string { return words }
	tests := []struct{ keys, want, out string }{
		{"up\t\r", "upper", ""},
		{"x = cou\t(1)\r", "x = count(1)", ""},
		{"ca\t\r", "cache_", ""},
		{"co\t\r", "co", "\r\ncolumns  config  count\r\n"},
		{"zz\t\r", "zz", "\a"},
		{"\t\r", "", "\a"},
		{":he\t\r", ":help", ""},
		{"upper(co" + "\t" + "n\t\r", "upper(config", ""},
	}
	for _, tt := range tests {
		var out bytes.Buffer
		e := NewEditor(strings.NewReader(tt.keys), &out, WithCompleter(complete))
		got, err := e.ReadLine("> ")
		if err != nil || got != tt.want {
			t.Errorf("%q: %q %v, want %q", tt.keys, got, err, tt.want)
		}
		if tt.out != "" && !strings.Contains(out.String(), tt.out) {
			t.Errorf("%q: output %q does not contain %q", tt.keys, out.String(), tt.out)
		}
	}
	// Without a completer Tab only rings.
	var out bytes.Buffer
	if got, _ := NewEditor(strings.NewReader("co\t\r"), &out).ReadLine(""); got != "co" || !strings.Contains(out.String(), "\a") {
		t.Fatalf("%q %q", got, out.String())
	}
}

func TestRuneWidth(t *testing.T) {
	t.Parallel()
	for r, want := range map[rune]int{'a': 1, 'é': 1, '́': 0, '日': 2, '한': 2, '😀': 2, '​': 0} {
		if got := runeWidth(r); got != want {
			t.Errorf("runeWidth(%q) = %d, want %d", r, got, want)
		}
	}
}

func TestLoadHistory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "history")

	h, err := LoadHistory(path, 3)
	if err != nil || len(h.Entries()) != 0 {
		t.Fatalf("missing file: %v %v", h.Entries(), err)
	}
	for _, l := range []string{"a", "b", " ", "a", "c", "d", "multi\nline"} {
		if err := h.Add(l); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(h.Entries(), ","); got != "c,d,multi line" {
		t.Fatalf("entries %q", got)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "a\nb\na\nc\nd\nmulti line\n" {
		t.Fatalf("file %q", data)
	}

	// Loading collapses repeats, keeps the last max lines and rewrites
	// the file.
	h, err = LoadHistory(path, 3)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.Entries(), ","); got != "c,d,multi line" {
		t.Fatalf("loaded %q", got)
	}
	data, _ = os.ReadFile(path)
	if string(data) != "c\nd\nmulti line\n" {
		t.Fatalf("rewritten file %q", data)
	}
	// A file that needs no rewrite, with CRLF line endings.
	crlf := filepath.Join(dir, "crlf")
	if err := os.WriteFile(crlf, []byte("x\r\ny\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if h, err = LoadHistory(crlf, 0); err != nil || strings.Join(h.Entries(), ",") != "x,y" {
		t.Fatalf("crlf: %v %v", h.Entries(), err)
	}
	// Blank lines only: rewritten empty.
	blank := filepath.Join(dir, "blank")
	if err := os.WriteFile(blank, []byte("\n \n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if h, err = LoadHistory(blank, 0); err != nil || len(h.Entries()) != 0 {
		t.Fatalf("blank: %v %v", h.Entries(), err)
	}
	if data, _ = os.ReadFile(blank); len(data) != 0 {
		t.Fatalf("blank file %q", data)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if h, err = LoadHistory(empty, 0); err != nil || len(h.Entries()) != 0 {
		t.Fatalf("empty: %v %v", h.Entries(), err)
	}
}

func TestHistoryFileErrors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// A directory is not a readable history file.
	if _, err := LoadHistory(dir, 0); err == nil {
		t.Fatal("LoadHistory of a directory: no error")
	}
	// A file where the directory should be.
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &History{path: filepath.Join(file, "history")}
	if err := h.Add("line"); err == nil {
		t.Fatal("Add under a file: no error")
	}
	if got := h.Entries(); len(got) != 1 {
		t.Fatalf("the line is kept in memory: %v", got)
	}
	// A directory where the file should be.
	h = &History{path: dir}
	if err := h.Add("line"); err == nil {
		t.Fatal("Add to a directory: no error")
	}
}

func TestMakeRawNotATerminal(t *testing.T) {
	t.Parallel()
	f, err := os.CreateTemp(t.TempDir(), "notatty")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if restore, err := MakeRaw(f, f); err == nil {
		_ = restore()
		t.Fatal("MakeRaw of a regular file: no error")
	}
}
