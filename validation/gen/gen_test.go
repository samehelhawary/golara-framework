package gen

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), got) {
		t.Errorf("%s mismatch (run go test -update):\n%s", name, got)
	}
}

func TestRenderGolden(t *testing.T) {
	src, types, err := Render(filepath.Join("testdata", "forms"), DefaultOutput)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "forms", src)
	if got := strings.Join(types, ","); got != "StorePost,Author,Item,Timestamps,OwnDecode,Tree" {
		t.Errorf("types = %s", got)
	}
	// Deterministic.
	again, _, _ := Render(filepath.Join("testdata", "forms"), DefaultOutput)
	if !bytes.Equal(src, again) {
		t.Error("output is not deterministic")
	}
}

func TestRenderSkips(t *testing.T) {
	src, _, _ := Render(filepath.Join("testdata", "forms"), DefaultOutput)
	s := string(src)
	for _, bad := range []string{"func (r *Custom) Rules", "func (r *OwnDecode) DecodeValidated", "func (r *Meta) Rules", `"Ignored"`, "secret", "Ignored struct"} {
		if strings.Contains(s, bad) {
			t.Errorf("output contains %q", bad)
		}
	}
	for _, want := range []string{`{Attribute: "tags.*", Rules: "string|distinct"}`, `{Attribute: "items.*.sku", Rules: "required"}`,
		`{Attribute: "author.email", Rules: "email"}`, `{Attribute: "Count", Rules: "integer"}`, `{Attribute: "created", Rules: "date"}`,
		"func (r *OwnDecode) Rules", "func (r *Meta) DecodeValidated"} {
		if want == "func (r *Meta) DecodeValidated" {
			if strings.Contains(s, want) {
				t.Errorf("Meta has no rules and should get no DecodeValidated")
			}
			continue
		}
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q", want)
		}
	}
}

func TestGenerateWritesAndRemoves(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.go", "package a\n\ntype F struct {\n\tA string `json:\"a\" validate:\"required\"`\n}\n")
	types, err := Generate(dir, Options{})
	if err != nil || len(types) != 1 || types[0] != "F" {
		t.Fatalf("Generate = %v, %v", types, err)
	}
	out := filepath.Join(dir, DefaultOutput)
	b, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(b), "DO NOT EDIT") {
		t.Fatalf("output: %s %v", b, err)
	}
	// Regenerating ignores the generated file itself.
	if _, err := Generate(dir, Options{}); err != nil {
		t.Fatal(err)
	}
	// Without tagged types the stale file is removed.
	write("a.go", "package a\n\ntype F struct{ A string }\n")
	types, err = Generate(dir, Options{})
	if err != nil || types != nil {
		t.Fatalf("Generate = %v, %v", types, err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("stale output kept: %v", err)
	}
	// Removing a missing file is fine; a custom name is honored.
	write("a.go", "package a\n\ntype F struct {\n\tA string `validate:\"required\"`\n}\n")
	if _, err := Generate(dir, Options{Output: "rules_gen.go"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "rules_gen.go")); err != nil {
		t.Error(err)
	}
}

func TestGenerateErrors(t *testing.T) {
	for _, dir := range []string{"bad", "mixed", "missing"} {
		if _, err := Generate(filepath.Join("testdata", dir), Options{}); err == nil {
			t.Errorf("%s: no error", dir)
		}
	}
	if _, err := Generate(t.TempDir(), Options{}); err == nil {
		t.Error("empty dir: no error")
	}
	src, types, err := Render(filepath.Join("testdata", "none"), DefaultOutput)
	if src != nil || types != nil || err != nil {
		t.Errorf("none = %s %v %v", src, types, err)
	}
	// Write failure: the output path is a directory.
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n\ntype F struct {\n\tA string `validate:\"required\"`\n}\n"), 0o600)
	_ = os.Mkdir(filepath.Join(dir, DefaultOutput), 0o700)
	_ = os.WriteFile(filepath.Join(dir, DefaultOutput, "x"), nil, 0o600)
	if _, err := Generate(dir, Options{}); err == nil {
		t.Error("write into a directory: no error")
	}
	_ = os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o600)
	if _, err := Generate(dir, Options{}); err == nil {
		t.Error("remove a non-empty directory: no error")
	}
}

func TestLookupTag(t *testing.T) {
	cases := []struct{ tag, key, want string }{
		{`json:"a" validate:"required|in:\"x\""`, "validate", `required|in:"x"`},
		{`json:"a"`, "validate", ""},
		{`  json:"a"   each:"b"`, "each", "b"},
		{`bad`, "json", ""},
		{`json:"unterminated`, "json", ""},
		{`json:"\q"`, "json", ""},
		{"", "json", ""},
		{"   ", "json", ""},
	}
	for _, c := range cases {
		if got := lookupTag(c.tag, c.key); got != c.want {
			t.Errorf("lookupTag(%q, %q) = %q, want %q", c.tag, c.key, got, c.want)
		}
	}
}
