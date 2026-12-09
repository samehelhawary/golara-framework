package env

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support/omap"
)

func noEnv(string) (string, bool) { return "", false }

func mapLookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func parse(t *testing.T, src string, lookup func(string) (string, bool)) map[string]string {
	t.Helper()
	m, err := ParseWithLookup(strings.NewReader(src), lookup)
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	return m.ToMap()
}

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want map[string]string
	}{
		{"plain", "FOO=bar\nBAZ=qux\n", map[string]string{"FOO": "bar", "BAZ": "qux"}},
		{"empty value", "FOO=\nBAR=", map[string]string{"FOO": "", "BAR": ""}},
		{"spaces around equals", "FOO = bar", map[string]string{"FOO": "bar"}},
		{"export prefix", "export FOO=bar\nexport\tBAR=baz", map[string]string{"FOO": "bar", "BAR": "baz"}},
		{"comments and blank lines", "# top\n\n  # indented\nFOO=bar # trailing\nBAR=baz#glued", map[string]string{"FOO": "bar", "BAR": "baz"}},
		{"hash value", "FOO=#comment only", map[string]string{"FOO": ""}},
		{"single quotes are literal", `FOO='a ${X} \n "b"'`, map[string]string{"FOO": `a ${X} \n "b"`}},
		{"double quotes with escapes", `FOO="a\tb\nc \"q\" \\ \$X"`, map[string]string{"FOO": "a\tb\nc \"q\" \\ $X"}},
		{"control escapes", `FOO="\r\f\v"`, map[string]string{"FOO": "\r\f\v"}},
		{"quoted with comment", `FOO="a b" # note`, map[string]string{"FOO": "a b"}},
		{"multi-line double", "FOO=\"line1\nline2\"\nBAR=x", map[string]string{"FOO": "line1\nline2", "BAR": "x"}},
		{"multi-line single", "FOO='a\nb'", map[string]string{"FOO": "a\nb"}},
		{"crlf", "FOO=bar\r\nBAR=\"x\r\ny\"\r\n", map[string]string{"FOO": "bar", "BAR": "x\ny"}},
		{"bom", "\uFEFFFOO=bar", map[string]string{"FOO": "bar"}},
		{"interpolation from file", "A=one\nB=${A}-two\nC=\"${B}!\"", map[string]string{"A": "one", "B": "one-two", "C": "one-two!"}},
		{"unresolved kept literally", "A=${NOPE}", map[string]string{"A": "${NOPE}"}},
		{"no interpolation in single", "A=x\nB='${A}'", map[string]string{"A": "x", "B": "${A}"}},
		{"plain dollar", "A=$HOME\nB=\"cost $5\"\nC=\"${bad name}\"\nD=${}", map[string]string{"A": "$HOME", "B": "cost $5", "C": "${bad name}", "D": "${}"}},
		{"last value wins", "A=1\nA=2", map[string]string{"A": "2"}},
		{"dotted names", "app.name=x", map[string]string{"app.name": "x"}},
		{"value with equals", "URL=a=b", map[string]string{"URL": "a=b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parse(t, tt.src, noEnv)
			if len(got) != len(tt.want) {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
			for k, v := range tt.want {
				if got[k] != v {
					t.Errorf("%s = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestParseKeepsOrder(t *testing.T) {
	m, err := ParseWithLookup(strings.NewReader("Z=1\nA=2\nM=3\nA=4"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(m.Keys(), ","); got != "Z,A,M" {
		t.Errorf("keys = %s", got)
	}
}

func TestParseInterpolationPrefersProcessEnv(t *testing.T) {
	got := parse(t, "HOST=file\nURL=http://${HOST}/", mapLookup(map[string]string{"HOST": "proc"}))
	if got["URL"] != "http://proc/" {
		t.Errorf("URL = %q", got["URL"])
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		src  string
		line int
		msg  string
	}{
		{"missing equals", "FOO=1\nBAR\n", 2, "missing '='"},
		{"missing equals at eof", "BAR", 1, "missing '='"},
		{"invalid name", "FO-O=1", 1, "invalid variable name"},
		{"empty name", "=1", 1, "invalid variable name"},
		{"unquoted whitespace", "FOO=bar baz", 1, "quote values"},
		{"text after quote", `FOO="a"b`, 1, "unexpected characters"},
		{"unclosed double", "A=1\nFOO=\"abc\nmore", 2, "missing closing double quote"},
		{"unclosed single", "FOO='abc", 1, "missing closing single quote"},
		{"trailing backslash", `FOO="abc\`, 1, "missing closing double quote"},
		{"bad escape", `FOO="\q"`, 1, "unexpected escape sequence"},
		{"line after multi-line", "A=\"x\ny\"\nB C=1", 3, "invalid variable name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseWithLookup(strings.NewReader(tt.src), nil)
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("err = %v, want *ParseError", err)
			}
			if pe.Line != tt.line || !strings.Contains(pe.Msg, tt.msg) {
				t.Errorf("err = %v, want line %d containing %q", err, tt.line, tt.msg)
			}
		})
	}
}

func TestParseDefaultLookupAndReadError(t *testing.T) {
	t.Setenv("GOLARA_ENV_TEST_HOST", "from-os")
	m, err := Parse(strings.NewReader("X=${GOLARA_ENV_TEST_HOST}"))
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Get("X"); v != "from-os" {
		t.Errorf("X = %q", v)
	}
	if _, err := Parse(errReader{}); err == nil {
		t.Error("read error not returned")
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoad(t *testing.T) {
	// Source: LoadEnvironmentVariablesTest::testCanLoad
	dir := t.TempDir()
	writeFile(t, dir, ".env", "FOO=BAR\nSHARED=file\nDEBUG=(true)\n")
	e, err := Load(Options{Dir: dir, Lookup: mapLookup(map[string]string{"SHARED": "process", "ONLY_PROC": "p"})})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := e.Get("FOO"); v != "BAR" {
		t.Errorf("FOO = %q", v)
	}
	if v, _ := e.Get("SHARED"); v != "process" {
		t.Errorf("SHARED = %q, process env must win", v)
	}
	if v, _ := e.Get("ONLY_PROC"); v != "p" {
		t.Errorf("ONLY_PROC = %q", v)
	}
	if !e.Bool("DEBUG", false) {
		t.Error("DEBUG should be true")
	}
	if e.Path() != filepath.Join(dir, ".env") {
		t.Errorf("Path = %q", e.Path())
	}
	if got := strings.Join(e.Keys(), ","); got != "FOO,SHARED,DEBUG" {
		t.Errorf("Keys = %s", got)
	}
	if all := e.All(); all["SHARED"] != "process" || len(all) != 3 {
		t.Errorf("All = %v", all)
	}
}

func TestLoadMissingFileIsSilent(t *testing.T) {
	// Source: LoadEnvironmentVariablesTest::testCanFailSilent
	e, err := Load(Options{Dir: t.TempDir(), File: "BAD_FILE", Lookup: noEnv})
	if err != nil {
		t.Fatal(err)
	}
	if e.Path() != "" || len(e.All()) != 0 {
		t.Errorf("expected an empty Env, got %v", e.All())
	}
}

func TestLoadSelectsEnvironmentFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".env", "WHICH=base")
	writeFile(t, dir, ".env.testing", "WHICH=testing")
	writeFile(t, dir, ".env.staging", "WHICH=staging")

	tests := []struct {
		name     string
		explicit string
		appEnv   string
		want     string
	}{
		{"no environment", "", "", "base"},
		{"APP_ENV file exists", "", "testing", "testing"},
		{"APP_ENV file missing", "", "production", "base"},
		{"explicit option wins", "staging", "testing", "staging"},
		{"explicit missing falls back to APP_ENV", "nope", "testing", "testing"},
		{"quoted APP_ENV is unquoted", "", `"testing"`, "testing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			proc := map[string]string{}
			if tt.appEnv != "" {
				proc["APP_ENV"] = tt.appEnv
			}
			e, err := Load(Options{Dir: dir, Environment: tt.explicit, Lookup: mapLookup(proc)})
			if err != nil {
				t.Fatal(err)
			}
			if got := e.String("WHICH", ""); got != tt.want {
				t.Errorf("WHICH = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadErrors(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".env", "BROKEN LINE")
	if _, err := Load(Options{Dir: dir, Lookup: noEnv}); err == nil || !strings.Contains(err.Error(), ".env") {
		t.Errorf("err = %v, want a parse error naming the file", err)
	}
	// A directory where the file should be is not a missing file.
	sub := t.TempDir()
	if err := os.Mkdir(filepath.Join(sub, ".env"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(Options{Dir: sub, Lookup: noEnv}); err == nil {
		t.Error("expected an error reading a directory")
	}
}

func TestLoadDefaultsToOSLookup(t *testing.T) {
	t.Setenv("GOLARA_ENV_TEST_VAR", "os")
	e, err := Load(Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if e.String("GOLARA_ENV_TEST_VAR", "") != "os" {
		t.Error("process env not read")
	}
}

func TestSpecialValues(t *testing.T) {
	tests := []struct {
		name   string
		value  string
		want   string
		wantOK bool
	}{
		// Source: SupportHelpersTest::testEnv
		{"plain", "bar", "bar", true},
		// Source: SupportHelpersTest::testEnvTrue
		{"true", "true", "true", true},
		{"(true)", "(true)", "true", true},
		{"TRUE", "TRUE", "true", true},
		// Source: SupportHelpersTest::testEnvFalse
		{"false", "false", "false", true},
		{"(false)", "(false)", "false", true},
		// Source: SupportHelpersTest::testEnvEmpty
		{"empty string", "", "", true},
		{"empty", "empty", "", true},
		{"(empty)", "(empty)", "", true},
		// Source: SupportHelpersTest::testEnvNull
		{"null", "null", "", false},
		{"(null)", "(null)", "", false},
		// Source: SupportHelpersTest::testEnvEscapedString
		{"double quoted", `"null"`, "null", true},
		{"single quoted", `'null'`, "null", true},
		{"not wrapped", `x"null"x`, `x"null"x`, true},
		{"mismatched quotes", `"null'`, `"null'`, true},
		{"lone quote", `"`, `"`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := FromLookup(mapLookup(map[string]string{"foo": tt.value}))
			got, ok := e.Get("foo")
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("Get = %q, %v; want %q, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestDefaults(t *testing.T) {
	// Source: SupportHelpersTest::testEnvDefault
	tests := []struct {
		name  string
		vars  map[string]string
		want  string
		known bool
	}{
		{"set", map[string]string{"foo": "bar"}, "bar", true},
		{"empty is a value", map[string]string{"foo": ""}, "", true},
		{"unset", map[string]string{}, "default", false},
		{"null", map[string]string{"foo": "null"}, "default", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := FromMap(tt.vars)
			if got := e.String("foo", "default"); got != tt.want {
				t.Errorf("String = %q, want %q", got, tt.want)
			}
			_, err := e.Must("foo")
			if (err == nil) != tt.known {
				t.Errorf("Must err = %v", err)
			}
		})
	}
}

func TestMust(t *testing.T) {
	// Source: SupportHelpersTest::testRequiredEnvReturnsValue,
	// testRequiredEnvVariableThrowsAnExceptionWhenNotFound
	e := FromMap(map[string]string{"required-exists": "some-value"})
	if v, err := e.Must("required-exists"); err != nil || v != "some-value" {
		t.Errorf("Must = %q, %v", v, err)
	}
	_, err := e.Must("required-missing")
	if !errors.Is(err, ErrMissing) || !strings.Contains(err.Error(), "[required-missing] has no value") {
		t.Errorf("err = %v", err)
	}
}

func TestTypedGetters(t *testing.T) {
	e := FromMap(map[string]string{
		"INT": " 42 ", "BADINT": "4x", "FLOAT": "1.5", "BADFLOAT": "x",
		"YES": "yes", "ON": "On", "ONE": "1", "OFF": "off", "ZERO": "0", "EMPTY": "", "MAYBE": "maybe", "FALSE": "(false)",
		"SECS": "30", "DUR": "1h30m", "BADDUR": "soon",
		"LIST": " a, b ,,c ", "EMPTYLIST": "",
	})
	if e.Int("INT", 0) != 42 || e.Int("BADINT", 7) != 7 || e.Int("MISSING", 9) != 9 {
		t.Error("Int")
	}
	if e.Float("FLOAT", 0) != 1.5 || e.Float("BADFLOAT", 2) != 2 || e.Float("MISSING", 3) != 3 {
		t.Error("Float")
	}
	for _, k := range []string{"YES", "ON", "ONE"} {
		if !e.Bool(k, false) {
			t.Errorf("Bool(%s) should be true", k)
		}
	}
	for _, k := range []string{"OFF", "ZERO", "EMPTY", "FALSE"} {
		if e.Bool(k, true) {
			t.Errorf("Bool(%s) should be false", k)
		}
	}
	if !e.Bool("MAYBE", true) || !e.Bool("MISSING", true) {
		t.Error("Bool should fall back to the default")
	}
	if e.Duration("SECS", 0) != 30*time.Second || e.Duration("DUR", 0) != 90*time.Minute ||
		e.Duration("BADDUR", time.Second) != time.Second || e.Duration("MISSING", time.Minute) != time.Minute {
		t.Error("Duration")
	}
	if got := e.List("LIST", nil); strings.Join(got, "|") != "a|b|c" {
		t.Errorf("List = %q", got)
	}
	if got := e.List("EMPTYLIST", []string{"x"}); len(got) != 0 {
		t.Errorf("List(empty) = %q", got)
	}
	if got := e.List("MISSING", []string{"x"}); len(got) != 1 {
		t.Errorf("List(missing) = %q", got)
	}
}

func TestFromMap(t *testing.T) {
	src := map[string]string{"B": "2", "A": "1"}
	e := FromMap(src)
	src["A"] = "changed"
	if v, _ := e.Get("A"); v != "1" {
		t.Error("FromMap must copy its input")
	}
	if got := strings.Join(e.Keys(), ","); got != "A,B" {
		t.Errorf("Keys = %s", got)
	}
	if FromMap(nil).String("X", "d") != "d" {
		t.Error("nil map")
	}
}

func TestDefaultEnv(t *testing.T) {
	t.Setenv("GOLARA_ENV_DEFAULT_TEST", "process")
	if v, _ := Get("GOLARA_ENV_DEFAULT_TEST"); v != "process" {
		t.Errorf("Default should read the process env, got %q", v)
	}
	prev := SetDefault(FromMap(map[string]string{
		"S": "s", "I": "1", "F": "2.5", "B": "true", "D": "2s", "L": "a,b",
	}))
	t.Cleanup(func() { SetDefault(prev) })

	if String("S", "") != "s" || Int("I", 0) != 1 || Float("F", 0) != 2.5 || !Bool("B", false) ||
		Duration("D", 0) != 2*time.Second || len(List("L", nil)) != 2 {
		t.Error("package helpers do not read the default Env")
	}
	if _, err := Must("S"); err != nil {
		t.Error(err)
	}
	if _, ok := Get("GOLARA_ENV_DEFAULT_TEST"); ok {
		t.Error("a FromMap default must not fall back to the process env")
	}
}

func TestConcurrentReads(t *testing.T) {
	e := FromMap(map[string]string{"A": "1"})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 1000 {
				_ = e.Int("A", 0)
			}
		})
	}
	wg.Wait()
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var baseLines = []string{
	"APP_NAME=Laravel",
	"APP_ENV=local",
	"APP_KEY=base64:randomkey",
	"APP_DEBUG=true",
	"APP_URL=http://localhost",
	"",
	"DB_CONNECTION=mysql",
	"DB_HOST=",
}

func withVibe(lines []string, vibe string) []string {
	out := append([]string(nil), lines[:5]...)
	out = append(out, "APP_VIBE="+vibe)
	return append(out, lines[5:]...)
}

func TestWriteVariables(t *testing.T) {
	tests := []struct {
		name      string
		start     []string
		vars      *omap.Map[string, string]
		overwrite bool
		want      []string
	}{
		{
			// Source: SupportHelpersTest::testWriteArrayOfEnvVariablesToFile
			name:  "array",
			start: baseLines,
			vars: omap.Of(omap.P("APP_VIBE", "chill"), omap.P("DB_HOST", "127:0:0:1"),
				omap.P("DB_PORT", "3306"), omap.P("BRAND_NEW_PREFIX", "fresh value")),
			want: []string{
				"APP_NAME=Laravel", "APP_ENV=local", "APP_KEY=base64:randomkey", "APP_DEBUG=true",
				"APP_URL=http://localhost", "APP_VIBE=chill", "", "DB_CONNECTION=mysql",
				`DB_HOST="127:0:0:1"`, "DB_PORT=3306", "", `BRAND_NEW_PREFIX="fresh value"`,
			},
		},
		{
			// Source: SupportHelpersTest::testWriteArrayOfEnvVariablesToFileAndOverwrite
			name:      "array overwrite",
			start:     baseLines,
			vars:      omap.Of(omap.P("APP_VIBE", "chill"), omap.P("DB_HOST", "127:0:0:1"), omap.P("DB_CONNECTION", "sqlite")),
			overwrite: true,
			want: []string{
				"APP_NAME=Laravel", "APP_ENV=local", "APP_KEY=base64:randomkey", "APP_DEBUG=true",
				"APP_URL=http://localhost", "APP_VIBE=chill", "", "DB_CONNECTION=sqlite", `DB_HOST="127:0:0:1"`,
			},
		},
		{
			// Source: SupportHelpersTest::testWillNotOverwriteArrayOfVariables
			name:  "array no overwrite",
			start: withVibe(baseLines, "odd"),
			vars:  omap.Of(omap.P("APP_VIBE", "chill"), omap.P("DB_HOST", "127:0:0:1")),
			want: []string{
				"APP_NAME=Laravel", "APP_ENV=local", "APP_KEY=base64:randomkey", "APP_DEBUG=true",
				"APP_URL=http://localhost", "APP_VIBE=odd", "", "DB_CONNECTION=mysql", `DB_HOST="127:0:0:1"`,
			},
		},
		{
			// Source: SupportHelpersTest::testWriteVariableToFile
			name:  "single",
			start: baseLines,
			vars:  omap.Of(omap.P("APP_VIBE", "chill")),
			want:  withVibe(baseLines, "chill"),
		},
		{
			// Source: SupportHelpersTest::testWillNotOverwriteVariable
			name:  "single no overwrite",
			start: withVibe(baseLines, "odd"),
			vars:  omap.Of(omap.P("APP_VIBE", "chill")),
			want:  withVibe(baseLines, "odd"),
		},
		{
			// Source: SupportHelpersTest::testWriteVariableToFileAndOverwrite
			name:      "single overwrite",
			start:     withVibe(baseLines, "odd"),
			vars:      omap.Of(omap.P("APP_VIBE", "chill")),
			overwrite: true,
			want:      withVibe(baseLines, "chill"),
		},
		{
			name:  "existing identical line is kept",
			start: []string{"A=1"},
			vars:  omap.Of(omap.P("A", "1")),
			want:  []string{"A=1"},
		},
		{
			name:  "empty value",
			start: []string{"A_X=1"},
			vars:  omap.Of(omap.P("A_Y", "")),
			want:  []string{"A_X=1", "A_Y="},
		},
		{
			name:  "append to file ending with blank line",
			start: []string{"A=1", ""},
			vars:  omap.Of(omap.P("B", "2")),
			want:  []string{"A=1", "", "B=2"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "env-test-file")
			if err := os.WriteFile(path, []byte(strings.Join(tt.start, "\n")), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := WriteVariables(path, tt.vars, tt.overwrite); err != nil {
				t.Fatal(err)
			}
			if got, want := readFile(t, path), strings.Join(tt.want, "\n"); got != want {
				t.Errorf("file =\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestWriteVariableQuoting(t *testing.T) {
	// Source: SupportHelpersTest::testWriteVariableQuotesValuesWithSpecialCharacters
	path := filepath.Join(t.TempDir(), "env-test-file")
	writeFile(t, filepath.Dir(path), "env-test-file", "APP_NAME=Laravel\n")
	for k, v := range map[string]string{
		"APP_BRACKET": "pass[word", "APP_CARET": "foo^bar", "APP_BACKTICK": "foo`bar",
		"APP_DQ": `say "hi"`, "APP_SQ": "it's", "APP_BS": `a\b`, "APP_NUL": "a\x00b",
	} {
		if err := WriteVariable(path, k, v, false); err != nil {
			t.Fatal(err)
		}
	}
	contents := readFile(t, path)
	for _, want := range []string{
		`APP_BRACKET="pass[word"`, `APP_CARET="foo^bar"`, "APP_BACKTICK=\"foo`bar\"",
		`APP_DQ='say "hi"'`, `APP_SQ="it's"`, `APP_BS="a\\b"`, `APP_NUL="a\0b"`,
	} {
		if !strings.Contains(contents, want) {
			t.Errorf("missing %s in\n%s", want, contents)
		}
	}
}

func TestWriteVariableCRLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	writeFile(t, filepath.Dir(path), "f", "A_X=1\r\nB=2")
	if err := WriteVariable(path, "A_Y", "3", false); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != "A_X=1\r\nA_Y=3\r\nB=2" {
		t.Errorf("got %q", got)
	}
}

func TestWriteVariableMissingFile(t *testing.T) {
	// Source: SupportHelpersTest::testWillThrowAnExceptionIfFileIsMissingWhenTryingToWriteVariables
	err := WriteVariable(filepath.Join(t.TempDir(), "nope"), "A", "1", false)
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("err = %v", err)
	}
	// A path through a regular file fails with a stat error that is not "missing".
	file := filepath.Join(t.TempDir(), "file")
	writeFile(t, filepath.Dir(file), "file", "")
	if err := WriteVariable(filepath.Join(file, "child"), "A", "1", false); err == nil {
		t.Error("expected an error")
	}
}

func BenchmarkEnvParse(b *testing.B) {
	src := strings.Repeat("APP_NAME=Golara\nAPP_URL=\"http://${APP_NAME}.test\" # url\nDB_PASSWORD='s3cr3t'\n# comment\n", 10)
	b.ReportAllocs()
	b.SetBytes(int64(len(src)))
	for b.Loop() {
		if _, err := ParseWithLookup(strings.NewReader(src), noEnv); err != nil {
			b.Fatal(err)
		}
	}
}
