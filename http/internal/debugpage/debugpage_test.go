package debugpage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

// panicStack panics and returns the stack captured where it is recovered,
// as the HTTP kernel does.
func panicStack() (stack []byte) {
	defer func() {
		if recover() != nil {
			stack = debug.Stack()
		}
	}()
	explode()
	return nil
}

func explode() { panic("boom") } // marker: the panicking line

func thisFile(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	return file
}

func TestParseStackStartsAtThePanic(t *testing.T) {
	t.Parallel()
	frames := ParseStack(panicStack())
	if len(frames) < 2 {
		t.Fatalf("frames = %+v", frames)
	}
	if !strings.HasSuffix(frames[0].Func, ".explode") || !strings.HasSuffix(frames[0].File, "debugpage_test.go") || frames[0].Line == 0 {
		t.Errorf("first frame = %+v", frames[0])
	}
	if !strings.HasSuffix(frames[1].Func, ".panicStack") {
		t.Errorf("second frame = %+v", frames[1])
	}
}

func TestParseStackText(t *testing.T) {
	t.Parallel()
	stack := "goroutine 7 [running]:\n" +
		"main.(*T).M(0x1, {0x2, 0x3})\n\t/src/app/main.go:12 +0x1d\n" +
		"\n" +
		"main.main()\n\t/src/app/main.go:30\n" +
		"orphan\n" +
		"weird()\n\tnolinenumber\n" +
		"created by main.start in goroutine 1\n\t/src/app/main.go:40 +0x5\n"
	frames := ParseStack([]byte(stack))
	if len(frames) != 3 {
		t.Fatalf("frames = %+v", frames)
	}
	if f := frames[0]; f.Func != "main.(*T).M" || f.File != "/src/app/main.go" || f.Line != 12 {
		t.Errorf("frame 0 = %+v", f)
	}
	if f := frames[1]; f.Func != "main.main" || f.Line != 30 {
		t.Errorf("frame 1 = %+v", f)
	}
	if f := frames[2]; f.Func != "weird" || f.File != "nolinenumber" || f.Line != 0 {
		t.Errorf("frame 2 = %+v", f)
	}
	if got := splitLoc("a.go:x"); got != 0 {
		t.Errorf("bad line = %d", got)
	}

	var many strings.Builder
	for range MaxFrames + 5 {
		many.WriteString("f()\n\t/a.go:1\n")
	}
	if n := len(ParseStack([]byte(many.String()))); n != MaxFrames {
		t.Errorf("capped to %d", n)
	}
}

func splitLoc(s string) int { _, n := splitLocation(s); return n }

func TestCallerFrames(t *testing.T) {
	t.Parallel()
	if CallerFrames(nil) != nil {
		t.Error("nil pcs")
	}
	pcs := make([]uintptr, 16)
	n := runtime.Callers(1, pcs)
	frames := CallerFrames(pcs[:n])
	if len(frames) == 0 || !strings.HasSuffix(frames[0].Func, "TestCallerFrames") {
		t.Errorf("frames = %+v", frames)
	}
}

func TestClassify(t *testing.T) {
	t.Parallel()
	const fw = "example.com/fw"
	for _, tt := range []struct {
		fn, file string
		want     Kind
	}{
		{"example.com/app/handlers.Show", "/src/app/handlers/show.go", KindApp},
		{"main.main", "/src/app/main.go", KindApp},
		{"command-line-arguments.TestX", "/src/x_test.go", KindApp},
		{"example.com/fw/http.(*Ctx).JSON", "/src/fw/http/ctx.go", KindFramework},
		{"example.com/fw.Run", "/src/fw/run.go", KindFramework},
		{"net/http.HandlerFunc.ServeHTTP", "/go/src/net/http/server.go", KindStdlib},
		{"runtime.gopanic", "/go/src/runtime/panic.go", KindStdlib},
		{"github.com/x/y.Do", "/home/u/go/pkg/mod/github.com/x/y@v1/y.go", KindVendor},
		{"github.com/x/y.Do", "/src/app/vendor/github.com/x/y/y.go", KindVendor},
	} {
		if got := Classify(Frame{Func: tt.fn, File: tt.file}, fw, ""); got != tt.want {
			t.Errorf("Classify(%s) = %v, want %v", tt.fn, got, tt.want)
		}
	}
	// A module path without a dot, as "golara new blog" creates, is the
	// application's, not the standard library's; the framework's own
	// module stays framework code when it is the main module.
	for _, tt := range []struct {
		fn, app string
		want    Kind
	}{
		{"blog/app/http/controllers.(*PostController).Show", "blog", KindApp},
		{"blog.Run", "blog", KindApp},
		{"blog/app/http/controllers.(*PostController).Show", "", KindStdlib},
		{"bloggers/x.Do", "blog", KindStdlib},
		{"example.com/fw/http.(*Ctx).JSON", fw, KindFramework},
		{"net/http.HandlerFunc.ServeHTTP", "blog", KindStdlib},
	} {
		if got := Classify(Frame{Func: tt.fn, File: "/src/x.go"}, fw, tt.app); got != tt.want {
			t.Errorf("Classify(%s, app %q) = %v, want %v", tt.fn, tt.app, got, tt.want)
		}
	}
	if mainModule() == "" {
		t.Error("mainModule is empty in a test binary")
	}
	for k, s := range map[Kind]string{KindApp: "app", KindFramework: "framework", KindStdlib: "go", KindVendor: "vendor"} {
		if k.String() != s {
			t.Errorf("%d.String() = %q", k, k.String())
		}
	}
}

func TestEditorURL(t *testing.T) {
	t.Parallel()
	abs := "/src/my app/main.go"
	if runtime.GOOS == "windows" {
		abs = "C:/src/my app/main.go"
	}
	for _, tt := range []struct {
		editor, file, want string
	}{
		{"", abs, ""},
		{"vscode", "", ""},
		{"vscode", "relative/main.go", ""},
		{"unknown", abs, ""},
		{"vscode", abs, "vscode://file/" + strings.TrimPrefix(strings.ReplaceAll(abs, " ", "%20"), "/") + ":12"},
		{"GoLand", abs, "goland://open?file=" + strings.ReplaceAll(abs, " ", "%20") + "&line=12"},
		{"myeditor://{file}#{line}", abs, "myeditor://" + strings.ReplaceAll(abs, " ", "%20") + "#12"},
	} {
		got := EditorURL(tt.editor, tt.file, 12)
		if got != tt.want {
			t.Errorf("EditorURL(%q, %q) = %q, want %q", tt.editor, tt.file, got, tt.want)
		}
	}
}

func TestSnippets(t *testing.T) {
	t.Parallel()
	file := thisFile(t)
	dir := t.TempDir()
	big := filepath.Join(dir, "big.go")
	if err := os.WriteFile(big, bytes.Repeat([]byte("x\n"), MaxSourceSize), 0o600); err != nil {
		t.Fatal(err)
	}
	txt := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(txt, []byte("a\nb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	crlf := filepath.Join(dir, "crlf.go")
	if err := os.WriteFile(crlf, []byte("package a\r\n\r\nfunc A() {}\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	frames := []Frame{
		{Func: "example.com/app.F", File: file, Line: 26},
		{Func: "example.com/app.G", File: file, Line: 2},
		{Func: "example.com/app.H", File: filepath.Join(dir, "missing.go"), Line: 3},
		{Func: "example.com/app.I", File: big, Line: 1},
		{Func: "example.com/app.J", File: txt, Line: 1},
		{Func: "example.com/app.K", File: "relative.go", Line: 1},
		{Func: "example.com/app.L", File: file, Line: 1 << 20},
		{Func: "example.com/app.M", File: crlf, Line: 3},
		{Func: "example.com/app.N", File: file, Line: 0},
		{Func: "example.com/app.O", File: dir + string(filepath.Separator) + "dir.go", Line: 1},
	}
	if err := os.Mkdir(frames[9].File, 0o700); err != nil {
		t.Fatal(err)
	}
	Decorate(frames, Options{Editor: "vscode"})

	s := frames[0].Snippet
	if len(s) != 17 || s[0].N != 18 || s[16].N != 34 {
		t.Fatalf("snippet lines = %+v", s)
	}
	if cur := s[8]; !cur.Current || cur.N != 26 || !strings.Contains(cur.Text, "marker: the panicking line") {
		t.Errorf("current line = %+v", cur)
	}
	if frames[0].Link == "" {
		t.Error("editor link missing")
	}
	if s := frames[1].Snippet; len(s) != 10 || s[0].N != 1 || !s[1].Current {
		t.Errorf("snippet near the top = %+v", s)
	}
	for _, i := range []int{2, 3, 4, 5, 6, 8, 9} {
		if frames[i].Snippet != nil {
			t.Errorf("frame %s should have no snippet: %+v", frames[i].Func, frames[i].Snippet)
		}
	}
	if s := frames[7].Snippet; len(s) != 3 || s[2].Text != "func A() {}" {
		t.Errorf("crlf snippet = %+v", s)
	}
}

func TestSensitive(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"Authorization": true, "Proxy-Authorization": true, "Cookie": true, "Set-Cookie": true,
		"X-Csrf-Token": true, "X-XSRF-TOKEN": true, "X-Api-Key": true, "client_secret": true,
		"password_confirmation": true, "_token": true,
		"Accept": false, "User-Agent": false, "email": false,
	} {
		if Sensitive(name) != want {
			t.Errorf("Sensitive(%q) = %v", name, !want)
		}
	}
	if Masked("password", "x") != Redacted || Masked("email", "x") != "x" {
		t.Error("Masked")
	}
	rows := []KV{{"b", "1"}, {"a", "2"}, {"a", "1"}}
	SortKVs(rows)
	if rows[0] != (KV{"a", "1"}) || rows[2].Name != "b" {
		t.Errorf("sorted = %v", rows)
	}
}

func samplePage() *Page {
	frames := make([]Frame, 0, MarkdownFrames+2)
	frames = append(frames, Frame{Func: "example.com/app.Show", File: "/src/app/show.go", Line: 9, Kind: KindApp,
		Link: "vscode://file/src/app/show.go:9", Snippet: []SourceLine{{N: 8, Text: "x := 1"}, {N: 9, Text: "panic(<x>)", Current: true}}})
	for i := 0; i <= MarkdownFrames; i++ {
		frames = append(frames, Frame{Func: "net/http.serve", File: "/go/src/net/http/server.go", Line: i + 1, Kind: KindStdlib})
	}
	return &Page{
		Type: "*errors.PanicError", Message: "panic: <script>alert(1)</script>", Status: 500,
		Method: "POST", URL: "/posts/1?x=1", AppName: "Shop", Environment: "local", Version: "v1.1.0", GoVersion: "go1.27",
		Chain:   []ChainEntry{{Depth: 1, Type: "*fmt.wrapError", Message: "saving"}, {Depth: 2, Type: "*errors.errorString", Message: "disk full"}},
		Frames:  frames,
		Headers: []KV{{"Accept", "text/html"}}, Query: []KV{{"x", "1"}}, Form: []KV{{"title", "Hello"}},
		Route:   &Route{Name: "posts.update", URI: "/posts/{post}", Methods: []string{"PUT", "PATCH"}, Params: []KV{{"post", "1"}}},
		UserID:  "42",
		Runtime: []KV{{"Goroutines", "3"}},
		Queries: []Query{{Connection: "sqlite", SQL: "select * from posts where id = ?", Bindings: "[1]", Time: "1ms"}},
	}
}

func TestRender(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	if err := Render(&b, samplePage()); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	for _, want := range []string{
		"panic: &lt;script&gt;alert(1)&lt;/script&gt;", "*errors.PanicError", ">500<", "POST /posts/1?x=1",
		"go1.27", "Shop", "env: local", "framework v1.1.0",
		"*fmt.wrapError", "disk full", "padding-left:16px",
		`<details class="frame app" open>`, "example.com/app.Show", `href="vscode://file/src/app/show.go:9"`,
		`<span class="cur"><i>9</i>panic(&lt;x&gt;)</span>`, `<span class="kind">go</span>`,
		"1 application frame(s) of 17",
		"posts.update", "PUT|PATCH /posts/{post}", "Route parameter post", "Authenticated user", ">42<",
		"text/html", "Hello", "select * from posts where id = ?", "[1]", "sqlite · 1ms",
		"Copy as Markdown", "prefers-color-scheme:dark", `<textarea id="md" readonly>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if strings.Contains(html, "<script>alert") {
		t.Error("message not escaped")
	}
	if strings.Contains(html, "http://") || strings.Contains(html, "https://") {
		t.Error("the page must not load external assets")
	}

	empty := &Page{Type: "*errors.errorString", Message: "x", StackNote: "no stack here"}
	b.Reset()
	if err := Render(&b, empty); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "no stack here") || strings.Contains(b.String(), "Error chain") {
		t.Error("empty page")
	}
	if err := Render(failWriter{}, empty); err == nil {
		t.Error("write error not returned")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestMarkdown(t *testing.T) {
	t.Parallel()
	md := samplePage().Markdown()
	for _, want := range []string{
		"# *errors.PanicError: panic: <script>alert(1)</script>", "- Status: 500", "- Request: POST /posts/1?x=1",
		"- Route: posts.update /posts/{post}", "- Framework: v1.1.0",
		"## Error chain", "- `*fmt.wrapError`: saving", "  - `*errors.errorString`: disk full",
		"## Stack", "1. `example.com/app.Show` /src/app/show.go:9\n", "2. `net/http.serve` /go/src/net/http/server.go:1 (go)",
		"- ... 2 more",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q in\n%s", want, md)
		}
	}
	if md := (&Page{Type: "T", Message: "m"}).Markdown(); strings.Contains(md, "## ") {
		t.Errorf("minimal markdown = %q", md)
	}
}
