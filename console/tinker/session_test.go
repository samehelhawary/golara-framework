package tinker

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/internal/term"
	"github.com/samehelhawary/golara-framework/routing"
)

// bareApp is an App without database, cache or routes.
type bareApp struct {
	cfg     *config.Repository
	storage string
}

func (a bareApp) Config() *config.Repository   { return a.cfg }
func (bareApp) Environment() string            { return "local" }
func (bareApp) IsEnvironment(p ...string) bool { return len(p) > 0 && p[0] == "local" }
func (bareApp) IsProduction() bool             { return false }
func (bareApp) Version() string                { return "1.2.3" }
func (bareApp) DB() *database.Manager          { return nil }
func (bareApp) Cache() *cache.Manager          { return nil }
func (bareApp) Router() *routing.Router        { return nil }
func (a bareApp) StoragePath(sub ...string) string {
	return filepath.Join(append([]string{a.storage}, sub...)...)
}

type typedConfig struct {
	Driver string `json:"driver"`
	Port   int    `json:"port"`
}

func newTestSession(t *testing.T) (*session, *bytes.Buffer) {
	t.Helper()
	cfg := config.New(map[string]any{"app": map[string]any{"name": ""}})
	if err := cfg.Set("mail", typedConfig{Driver: "smtp", Port: 25}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	out := console.NewOutput(&buf, false, console.VerbosityNormal)
	return newSession(bareApp{cfg: cfg, storage: t.TempDir()}, out, out, nil), &buf
}

func TestInteractiveLoop(t *testing.T) {
	s, buf := newTestSession(t)
	history := term.NewHistory(0)
	in := strings.Join([]string{
		"a = 2",
		"a * (",
		"  3)",
		"_",
		"",
		"bad +",
		"",
		":vars",
		"s = \"text with <tag>\"",
		":vars",
		":clear",
		":vars",
		":nope",
		"true = 1",
		"a == 2",
		"$b = 1",
		"exit",
		"never = 1",
	}, "\n")
	failed := s.run(context.Background(), strings.NewReader(in), loopConfig{interactive: true, history: history})
	if failed != 4 { // bad +, :nope, true = 1, a == 2 (a is cleared)
		t.Errorf("failed = %d, want 4\n%s", failed, buf.String())
	}
	out := buf.String()
	for _, want := range []string{
		"> 2\n", "> … 6\n", "> 6\n",
		"a = 2\n_ = 6\n",
		"s = \"text with <tag>\"\n_ = \"text with <tag>\"\n",
		"Variables cleared.", "No variables.",
		"unknown command :nope", "cannot assign to true",
		"undefined variable a",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not contain %q:\n%s", want, out)
		}
	}
	if s.vars["never"] != nil {
		t.Error("evaluated after exit")
	}
	if got := strings.Join(history.Entries(), "|"); !strings.HasPrefix(got, "a = 2|a * (|  3)|_|bad +|s = ") {
		t.Errorf("history: %s", got)
	}
}

func TestLoopEOF(t *testing.T) {
	s, buf := newTestSession(t)
	if failed := s.run(context.Background(), strings.NewReader("1 + 1"), loopConfig{interactive: true}); failed != 0 {
		t.Fatalf("failed = %d", failed)
	}
	if got := buf.String(); got != "> 2\n" {
		t.Fatalf("output %q", got)
	}
	buf.Reset()
	if failed := s.run(context.Background(), strings.NewReader("(1 +"), loopConfig{}); failed != 1 {
		t.Fatalf("an open bracket at the end: failed = %d", failed)
	}
	buf.Reset()
	if failed := s.run(context.Background(), strings.NewReader("# only a comment"), loopConfig{interactive: true}); failed != 0 {
		t.Fatalf("failed = %d", failed)
	}
	buf.Reset()
	s.run(context.Background(), strings.NewReader(""), loopConfig{interactive: true})
	if got := buf.String(); got != "> \n" {
		t.Fatalf("output at Ctrl+D %q", got)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, context.Canceled }

func TestLoopReadError(t *testing.T) {
	s, buf := newTestSession(t)
	if failed := s.run(context.Background(), failingReader{}, loopConfig{}); failed != 1 {
		t.Fatalf("failed = %d", failed)
	}
	if !strings.Contains(buf.String(), "Error:") {
		t.Fatal(buf.String())
	}
}

func TestBareApp(t *testing.T) {
	s, buf := newTestSession(t)
	for _, tt := range []struct{ in, want string }{
		{"app_name()", "Golara"},
		{`config("mail").port`, "25"},
		{`config("app.name")`, ""},
		{`db("x")`, "the application has no database"},
		{`use()`, "the application has no database"},
		{`cache_get("x")`, "the application has no cache"},
		{`routes()`, "[]"},
		{`env_is("local")`, "true"},
		{`version()`, "1.2.3"},
		{`:funcs`, "Console: app_name, cache_forget"},
		{`:h`, "name = expr"},
	} {
		buf.Reset()
		s.eval(context.Background(), tt.in)
		if !strings.Contains(buf.String(), tt.want) {
			t.Errorf("%s: output %q, want %q", tt.in, buf.String(), tt.want)
		}
	}
	buf.Reset()
	s.banner()
	if !strings.Contains(buf.String(), "Golara interactive console (Golara 1.2.3, local)") {
		t.Errorf("banner %q", buf.String())
	}
}

func TestDisplay(t *testing.T) {
	for _, tt := range []struct {
		v    any
		want string
	}{
		{nil, "null"},
		{connRef{name: "pg"}, "db(pg)"},
		{[]any{connRef{name: "pg"}}, `["db(pg)"]`},
		{[]any{}, "[]"},
		{row{cols: []string{"b", "a"}, vals: map[string]any{"a": 1, "b": "x"}}, `{"b":"x","a":1}`},
		{[]any{map[string]any{"a": []any{1}}}, `[{"a":[1]}]`},
		{func() {}, ""},
	} {
		if got := display(tt.v, ""); got != tt.want && tt.want != "" {
			t.Errorf("display(%v) = %q, want %q", tt.v, got, tt.want)
		}
	}
	if got := summary(strings.Repeat("x", 100)); len([]rune(got)) != 80 {
		t.Errorf("summary length %d", len([]rune(got)))
	}
	if _, _, ok := table([]any{1}); ok {
		t.Error("a list of numbers is a table")
	}
	if _, _, ok := table([]map[string]any{{"a": 1}}); !ok {
		t.Error("a list of maps is not a table")
	}
	h, cells, _ := table([]any{map[string]any{"a": 1}, map[string]any{"b": "x\ny", "a": nil}})
	if strings.Join(h, ",") != "a,b" || cells[0][1] != "" || cells[1][0] != "null" || cells[1][1] != "x y" {
		t.Errorf("table %v %v", h, cells)
	}
}

func TestSplitAssignment(t *testing.T) {
	for _, tt := range []struct {
		in, name, src string
		ok            bool
	}{
		{"a = 1", "a", "1", true},
		{"$total=a+b", "total", "a+b", true},
		{"a1_b = [1]", "a1_b", "[1]", true},
		{"a == 1", "", "a == 1", false},
		{"a => 1", "", "a => 1", false},
		{"1 = 2", "", "1 = 2", false},
		{"a", "", "a", false},
		{"f(a = 1)", "", "f(a = 1)", false},
	} {
		name, src, ok := splitAssignment(tt.in)
		if name != tt.name || src != tt.src || ok != tt.ok {
			t.Errorf("splitAssignment(%q) = %q, %q, %v", tt.in, name, src, ok)
		}
	}
}

func TestIncomplete(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want bool
	}{
		{"f(1", true}, {"[1, {", true}, {`"abc`, true}, {`'it\'s`, true}, {"`raw\\", true},
		{"f(1)", false}, {`"a(b"`, false}, {`"\""`, false}, {")", false}, {"`a\\`", false},
	} {
		if got := incomplete(tt.in); got != tt.want {
			t.Errorf("incomplete(%q) = %v", tt.in, got)
		}
	}
}

func TestLoadHistory(t *testing.T) {
	dir := t.TempDir()
	h := loadHistory(filepath.Join(dir, "framework", "tinker_history"))
	if err := h.Add("1 + 1"); err != nil {
		t.Fatal(err)
	}
	if got := loadHistory(filepath.Join(dir, "framework", "tinker_history")).Entries(); len(got) != 1 || got[0] != "1 + 1" {
		t.Fatalf("reloaded %v", got)
	}
	// A directory is not a history file: the history is in memory.
	if h := loadHistory(dir); h == nil || len(h.Entries()) != 0 {
		t.Fatal("no history in memory")
	}
}

func TestEditorLinesNeedsTerminals(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "notatty")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if editorLines(f, f, term.NewHistory(0), nil) != nil {
		t.Error("the editor is used on a file")
	}
	if editorLines(strings.NewReader(""), &bytes.Buffer{}, term.NewHistory(0), nil) != nil {
		t.Error("the editor is used on a reader")
	}
}

// TestEditorLoop runs the loop on the line editor, without a terminal.
func TestEditorLoop(t *testing.T) {
	s, buf := newTestSession(t)
	var screen bytes.Buffer
	history := term.NewHistory(0)
	ed := term.NewEditor(strings.NewReader(strings.Join([]string{
		"total = 40",                   // a variable
		"tot\t + 1",                    // completed to total
		"(1 +",                         // continues...
		"\x03",                         // ...until Ctrl+C drops it
		"\x1b[A\x1b[A\x1b[A\x1b[A * 2", // the history: total = 40, then edited
		"",
	}, "\r")+"\x04"), &screen, term.WithHistory(history), term.WithCompleter(s.completions))
	failed := s.run(context.Background(), nil, loopConfig{interactive: true, history: history, readLine: ed.ReadLine})
	if failed != 0 {
		t.Fatalf("failed = %d\n%s", failed, buf)
	}
	if got := buf.String(); got != "40\n41\n80\n" {
		t.Fatalf("output %q", got)
	}
	if !strings.Contains(screen.String(), "\r… ") || !strings.Contains(screen.String(), "^C") {
		t.Fatalf("screen %q", screen.String())
	}
	if got := strings.Join(history.Entries(), "|"); got != "total = 40|total + 1|(1 +|total = 40 * 2" {
		t.Fatalf("history %s", got)
	}
}

func TestEditorLoopReadError(t *testing.T) {
	s, buf := newTestSession(t)
	readLine := func(string) (string, error) { return "", context.Canceled }
	if failed := s.run(context.Background(), nil, loopConfig{interactive: true, readLine: readLine}); failed != 1 {
		t.Fatalf("failed = %d", failed)
	}
	if !strings.Contains(buf.String(), "Error:") {
		t.Fatal(buf.String())
	}
}

func TestCommandDescription(t *testing.T) {
	c := Command(bareApp{}).(interface {
		Signature() string
		Description() string
	})
	if c.Description() == "" || !strings.HasPrefix(c.Signature(), "tinker") {
		t.Fatal("no description")
	}
}

func TestModelFunctionsWithoutDatabase(t *testing.T) {
	s, buf := newTestSession(t)
	if s.eval(context.Background(), `model_count("TinkerUser")`) {
		t.Fatal("model_count succeeded without a database")
	}
	if !strings.Contains(buf.String(), "no database") {
		t.Fatalf("output: %s", buf)
	}
}
