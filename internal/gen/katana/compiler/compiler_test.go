package compiler

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func compileBody(t *testing.T, src string, opts CompileOptions) string {
	t.Helper()
	if opts.View == "" {
		opts.View = "t"
	}
	out, err := CompileSource("t"+Suffix, []byte(src), opts)
	if err != nil {
		t.Fatalf("compile %q: %v", src, err)
	}
	return renderBody(out, false)
}

// Source: BladeEchoTest::testEchosAreCompiled (the \r\n case), BladeIfStatementsTest
// (the newline after a directive is dropped, \r\n included)
func TestNewlines(t *testing.T) {
	got := compileBody(t, "{{ name }}\r\nx\r\n@if(a)\r\ny\r\n@endif\r\nz", CompileOptions{})
	want := "katana.Escape(w, name)\nw.Raw(\"\\r\\nx\\r\\n\")\nif a {\n\tw.Raw(\"y\\r\\n\")\n}\nw.Raw(\"z\")\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// A byte-order mark is dropped.
	if got := compileBody(t, "\uFEFFhi", CompileOptions{}); got != "w.Raw(\"hi\")\n" {
		t.Errorf("bom: %q", got)
	}
}

func TestParsePositions(t *testing.T) {
	tpl, err := Parse("p.katana.html", []byte("ab\n  @if(x)\n{{ y }}\n@else z @endif"))
	if err != nil {
		t.Fatal(err)
	}
	if len(tpl.Nodes) != 2 {
		t.Fatalf("nodes = %d", len(tpl.Nodes))
	}
	text := tpl.Nodes[0].(*Text)
	d := tpl.Nodes[1].(*Directive)
	if text.Position().String() != "p.katana.html:1:1" || d.Position().String() != "p.katana.html:2:3" {
		t.Errorf("positions %v %v", text.Position(), d.Position())
	}
	if d.ArgsPos.Col != 7 || d.Spec().Name != "if" || d.EndPos.Line != 4 || len(d.Branches) != 1 {
		t.Errorf("directive = %+v", d)
	}
	echo := d.Body[0].(*Echo)
	if echo.Position().Line != 3 || echo.ExprPos.Col != 4 || echo.Expr != "y" {
		t.Errorf("echo = %+v", echo)
	}
	if tpl.posAt(Pos{Offset: 0}, 3).Line != 2 {
		t.Error("posAt")
	}
	if (&Template{}).posAt(Pos{Line: 9}, 3).Line != 9 {
		t.Error("posAt without index")
	}
	var te *Error
	if _, err := Parse("e.katana.html", []byte("\n\n  @endif")); !errors.As(err, &te) || te.Pos.Line != 3 || te.Pos.Col != 3 {
		t.Errorf("error = %v", err)
	}
}

func TestLineDirectives(t *testing.T) {
	got := compileBody(t, "a\n{{ b }}@if(c)d @endif", CompileOptions{LineDirectives: true})
	for _, want := range []string{"/*line t.katana.html:1*/ w.Raw(\"a\\n\")", "/*line t.katana.html:2*/ katana.Escape(w /*line t.katana.html:2:2*/, b)", "/*line t.katana.html:2:7*/ if /*line t.katana.html:2:11*/ c {"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestCompileDefaults(t *testing.T) {
	tpl, err := Parse(`dir\posts-list.katana.html`, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Compile(tpl, CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "package views") || !strings.Contains(string(out), "func PostsList(w *katana.Writer, d PostsListData) error") {
		t.Errorf("defaults:\n%s", out)
	}
	if _, err := Compile(tpl, CompileOptions{View: "-"}); err == nil {
		t.Error("view without a name compiled")
	}
	if _, err := CompileSource("x", []byte("@if("), CompileOptions{}); err == nil {
		t.Error("parse error not returned")
	}
}

func TestNames(t *testing.T) {
	cases := map[string]string{
		"posts.show": "PostsShow", "admin.user-list": "AdminUserList", "errors.404": "Errors404",
		"404": "View404", "snake_case.x": "SnakeCaseX", "école": "École",
	}
	for view, want := range cases {
		if got, err := FuncName(view); err != nil || got != want {
			t.Errorf("FuncName(%q) = %q, %v; want %q", view, got, err, want)
		}
	}
	for _, bad := range []string{"", "..", "a+b"} {
		if _, err := FuncName(bad); err == nil {
			t.Errorf("FuncName(%q) succeeded", bad)
		}
	}
	if ViewName(`posts\show.katana.html`) != "posts.show" || ViewName("a/b/c.katana.html") != "a.b.c" {
		t.Error("ViewName")
	}
	if fileName("page.windows") != "zz_page_windows.katana.go" || fileName("Admin.User-List") != "zz_admin_user_list.katana.go" {
		t.Error("fileName")
	}
}

func TestRegisterTwicePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	register(&Spec{Name: "if"})
}

func TestBranchParents(t *testing.T) {
	if got := branchParents("nothing"); got != "its block" {
		t.Errorf("got %q", got)
	}
}

func write(t *testing.T, path, src string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateWriteStale(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "home.katana.html"), "home")
	write(t, filepath.Join(dir, "posts", "show.katana.html"), "@props(id int){{ id }}")
	write(t, filepath.Join(dir, ".hidden", "x.katana.html"), "@if(") // skipped
	write(t, filepath.Join(dir, "helpers.go"), "package pages\n")
	write(t, filepath.Join(dir, "zz_other.go"), "package pages\n") // not ours: kept
	files, err := Generate(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[1].View != "posts.show" || files[1].Func != "PostsShow" || files[1].Template != "posts/show.katana.html" {
		t.Fatalf("files = %+v", files)
	}
	if !strings.Contains(string(files[0].Source), "package pages") {
		t.Errorf("package not taken from helpers.go:\n%s", files[0].Source)
	}
	if stale, err := Stale(dir, files); !errors.Is(err, ErrStale) || len(stale) != 2 {
		t.Errorf("stale before write = %v, %v", stale, err)
	}
	written, removed, err := WriteFiles(dir, files)
	if err != nil || len(written) != 2 || len(removed) != 0 {
		t.Fatalf("write = %v %v %v", written, removed, err)
	}
	if written, _, _ := WriteFiles(dir, files); len(written) != 0 {
		t.Errorf("unchanged files rewritten: %v", written)
	}
	if stale, err := Stale(dir, files); err != nil || stale != nil {
		t.Errorf("stale after write = %v, %v", stale, err)
	}
	// The removed template's file goes; files we did not write stay.
	if stale, err := Stale(dir, files[1:]); !errors.Is(err, ErrStale) || len(stale) != 1 || stale[0] != "zz_home.katana.go" {
		t.Errorf("stale extra = %v, %v", stale, err)
	}
	_, removed, err = WriteFiles(dir, files[1:])
	if err != nil || len(removed) != 1 || removed[0] != "zz_home.katana.go" {
		t.Fatalf("removed = %v, %v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "zz_other.go")); err != nil {
		t.Error("foreign file removed")
	}
	// The package defaults to the directory's name without a Go file.
	if pkg, err := packageName(filepath.Join(dir, "posts")); err != nil || pkg != "posts" {
		t.Errorf("package = %q, %v", pkg, err)
	}
	if files, err := Generate(Options{Dir: dir, Package: "custom"}); err != nil || !strings.Contains(string(files[0].Source), "package custom") {
		t.Errorf("explicit package: %v", err)
	}
}

func TestGenerateErrors(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "posts", "show.katana.html"), "a")
	write(t, filepath.Join(dir, "posts_show.katana.html"), "b")
	if _, err := Generate(Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), "both generate PostsShow") {
		t.Errorf("clash: %v", err)
	}
	dir = t.TempDir()
	write(t, filepath.Join(dir, "a.katana.html"), "@endif")
	if _, err := Generate(Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), "a.katana.html:1:1") {
		t.Errorf("template error: %v", err)
	}
	dir = t.TempDir()
	write(t, filepath.Join(dir, "a+b.katana.html"), "x")
	if _, err := Generate(Options{Dir: dir}); err == nil {
		t.Error("bad name accepted")
	}
	if _, err := Generate(Options{Dir: filepath.Join(dir, "missing")}); err == nil {
		t.Error("missing dir accepted")
	}
	if _, err := packageName(filepath.Join(dir, "missing")); err == nil {
		t.Error("packageName of missing dir")
	}
	// Directories named like keywords or digits fall back to views.
	kw := filepath.Join(t.TempDir(), "func")
	write(t, filepath.Join(kw, "x.katana.html"), "x")
	if pkg, _ := packageName(kw); pkg != "views" {
		t.Errorf("keyword dir package = %q", pkg)
	}
	// Generated files are recognised by their header.
	if isGenerated(filepath.Join(dir, "missing.katana.go")) || isGenerated(filepath.Join(dir, "zz_missing.katana.go")) {
		t.Error("isGenerated of missing file")
	}
}

func TestGenerateDefaultDir(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.katana.html"), "x")
	t.Chdir(dir)
	files, err := Generate(Options{})
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v", files, err)
	}
}

func TestMentions(t *testing.T) {
	if !mentions("loop.Index + 1", "loop") || mentions(`"loop"`, "loop") || mentions("loops", "loop") || mentions("x", "loop") {
		t.Error("mentions")
	}
}

func TestExprHelpers(t *testing.T) {
	e := &emitter{t: &Template{}}
	if _, err := e.exprList("a...", Pos{}, "x"); err == nil {
		t.Error("ellipsis accepted")
	}
	if _, err := e.exprList("", Pos{}, "x"); err == nil {
		t.Error("empty list accepted")
	}
	if _, err := e.exprList("a,", Pos{}, "x"); err != nil {
		t.Errorf("trailing comma: %v", err)
	}
	for _, bad := range []string{"", "int; var y", "func(", "x = 1"} {
		if _, err := typeExpr(bad); err == nil {
			t.Errorf("typeExpr(%q) accepted", bad)
		}
	}
	if typ, err := typeExpr("map[string][]*x.Y"); err != nil || typ != "map[string][]*x.Y" {
		t.Errorf("typeExpr = %q, %v", typ, err)
	}
	if _, err := e.stmts("}\n{", Pos{}, "x"); err == nil {
		t.Error("brace escape accepted")
	}
	if _, err := e.forClause("i := 0; i < 1; i++ {}; for {", Pos{}); err == nil {
		t.Error("for escape accepted")
	}
	if _, err := e.forClause("x := range y", Pos{}); err != nil {
		t.Errorf("range clause: %v", err)
	}
	if err := e.goError(errors.New("plain"), Pos{}, 0, 0, "x"); !strings.Contains(err.Error(), "plain") {
		t.Errorf("plain error = %v", err)
	}
	if got := splitTop(`a, f(b, c), "d,e", 'x'`); len(got) != 4 {
		t.Errorf("splitTop = %q", got)
	}
	if from, _ := lastTopAs("f(a as b)"); from >= 0 {
		t.Error("as inside parens")
	}
	if topAssign("a == b") >= 0 || topAssign(`f("=")`) >= 0 || topAssign("a := b") >= 0 || topAssign("x int = 1") != 6 {
		t.Error("topAssign")
	}
	if unquote(`'ab'`) != "ab" || unquote(`"a\"b"`) != `a"b` || unquote(`'a\'`) != `a\` || unquote("x") != "x" {
		t.Error("unquote")
	}
}

func TestLiteralScanning(t *testing.T) {
	if skipLiteral(`"abc`, 0) != -1 || skipLiteral("'a\nb'", 0) != -1 || skipLiteral("`a\nb`", 0) != 5 || skipLiteral(`"a\"b"`, 0) != 6 {
		t.Error("skipLiteral")
	}
	if matchParen(`(a, ")")`, 0) != 7 || matchParen(`(a`, 0) != -1 || matchParen(`("a`, 0) != -1 {
		t.Error("matchParen")
	}
	if findClose(`{{ "a`, 2, "}}") != -1 || findClose(`x }}`, 0, "}}") != 2 {
		t.Error("findClose")
	}
	if directiveName("ns::name(", 0) != "ns::name" || directiveName("a::", 0) != "a" {
		t.Error("directiveName")
	}
	if findDirective("@endverbatimx @endverbatim", 0, "endverbatim") != 14 || findDirective("x@endverbatim", 0, "endverbatim") != -1 {
		t.Error("findDirective")
	}
}

func TestUnclosedEchoAtEnd(t *testing.T) {
	if got := compileBody(t, "@{{ x", CompileOptions{}); got != "w.Raw(\"@{{ x\")\n" {
		t.Errorf("got %q", got)
	}
	if got := compileBody(t, "a {", CompileOptions{}); got != "w.Raw(\"a {\")\n" {
		t.Errorf("got %q", got)
	}
}

// A closer or branch of the open block glued to a word is text, as in the
// source framework; the compiler refuses it instead of emitting it
// silently, unless it reads as an e-mail address.
func TestGluedBlockDirective(t *testing.T) {
	for src, want := range map[string]string{
		"@if(ok)yes@else no@endif":                       "t.katana.html:1:11: @else follows a word character, so it is text",
		"@if(ok)yes@endif":                               "t.katana.html:1:11: @endif follows a word character, so it is text",
		"@if(ok)a@elseif(b)c @endif":                     "@elseif follows a word character",
		"@foreach(xs as x)\n{{ x }}_@endforeach":         "t.katana.html:2:9: @endforeach follows a word character",
		"@forelse(xs as x)a @empty none@endforelse":      "@endforelse follows a word character",
		"@if(a)@foreach(xs as x)x@endforeach y @endif":   "@endforeach follows a word character",
		"@if(ok)yes@ELSE no @endif":                      "@else follows a word character",
		"@if(ok)yes@else":                                "@else follows a word character",
		"@section('a')x@endsection":                      "@endsection follows a word character",
		"@if(ok)mail joe@else or ann@example.com @endif": "@else follows a word character",
	} {
		_, err := Parse("t.katana.html", []byte(src))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", src, err, want)
		}
	}
	for src, want := range map[string]string{
		// E-mail addresses stay text, in a block too.
		"@if(ok)mail joe@else.com @endif":                  `w.Raw("mail joe@else.com ")`,
		"@if(ok)joe@endif.example.org @endif":              `w.Raw("joe@endif.example.org ")`,
		"@if(ok)joe@else-where.org @endif":                 `w.Raw("joe@else-where.org ")`,
		"@forelse(xs as x)a@empty.io @empty b @endforelse": `w.Raw("a@empty.io ")`,
		// Directives that do not belong to the open block are text as before.
		"joe@else there":               `w.Raw("joe@else there")`,
		"@if(ok)a@endforeach b @endif": `w.Raw("a@endforeach b ")`,
		"@if(ok)a@if b @endif":         `w.Raw("a@if b ")`,
		"@if(ok)a@elsewhere @endif":    `w.Raw("a@elsewhere ")`,
		// The echo form writes the text on purpose.
		`@if(ok)a{{ "@else" }} b @endif`: `"@else"`,
	} {
		if got := compileBody(t, src, CompileOptions{}); !strings.Contains(got, want) {
			t.Errorf("%q: got %q, want %q in it", src, got, want)
		}
	}
}
