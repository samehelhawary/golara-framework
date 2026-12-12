package gen

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pkgDir(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package p\n\n"+src), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func generate(t *testing.T, src string) string {
	t.Helper()
	res, err := Generate(Options{Dir: pkgDir(t, src)})
	if err != nil {
		t.Fatal(err)
	}
	return string(res.Source)
}

func TestGenerateFields(t *testing.T) {
	got := generate(t, `import tm "time"

type Code int

type Inner struct{ X int `+"`json:\"x\"`"+` }

type Embedded struct{ E string }

// Doc line one.
// Doc line two.
//
//golara:schema
type T struct {
	*Embedded
	A, B   string
	hidden string
	Skip   string `+"`json:\"-\"`"+`
	Dash   string `+"`json:\"-,\"`"+`
	When   tm.Time `+"`json:\"when,omitempty\"`"+`
	Codes  [3]Code
	Ptrs   []*float32 `+"`jsonschema:\"min=1\"`"+`
	Ratio  float64 `+"`jsonschema:\"min=0.5,enum=0.5|1\"`"+`
	On     bool `+"`jsonschema:\"enum=true\"`"+`
	N      uint8 `+"`jsonschema:\"enum=1|2,multipleOf=2\"`"+`
	Bytes  []byte
	M      map[string]Inner
	S      *string // trailing comment
}
`)
	for _, want := range []string{
		`jsonschema.Register[T](jsonSchemaT)`,
		`jsonschema.P("E", jsonschema.String().Required())`,
		`jsonschema.P("A", jsonschema.String().Required())`,
		`jsonschema.P("B", jsonschema.String().Required())`,
		`jsonschema.P("-", jsonschema.String().Required())`,
		`jsonschema.P("when", jsonschema.String().Format("date-time"))`,
		`jsonschema.P("Codes", jsonschema.Array().Items(jsonschema.Integer()).Required())`,
		`jsonschema.P("Ptrs", jsonschema.Array().Items(jsonschema.Number().Nullable()).Min(1).Required())`,
		`jsonschema.P("Ratio", jsonschema.Number().Min(0.5).Enum(0.5, 1).Required())`,
		`jsonschema.P("On", jsonschema.Boolean().Enum(true).Required())`,
		`jsonschema.P("N", jsonschema.Integer().MultipleOf(2).Enum(1, 2).Required())`,
		`jsonschema.P("Bytes", jsonschema.String().Required())`,
		`jsonschema.P("M", jsonschema.Object().Required())`,
		`jsonschema.P("S", jsonschema.String().Description("trailing comment").Nullable())`,
		`.Description("Doc line one. Doc line two.")`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"hidden", `"Skip"`, "Inner"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected %s in\n%s", unwanted, got)
		}
	}
}

func TestGenerateErrors(t *testing.T) {
	marked := "//golara:schema\ntype T struct {\n"
	for src, want := range map[string]string{
		marked + "\tF any\n}":                                  "interface fields",
		marked + "\tF interface{ M() }\n}":                     "interface fields",
		marked + "\tF chan int\n}":                             "unsupported type chan int",
		marked + "\tF Unknown\n}":                              "unsupported type Unknown",
		marked + "\tF map[int]string\n}":                       "unsupported type map[int]string",
		marked + "\tF U\n}\ntype U struct{}":                   "struct U is not marked",
		marked + "\tF *T\n}":                                   "T refers to itself",
		marked + "\tF L\n}\ntype L []L":                        "type L refers to itself",
		marked + "\tE `json:\"e\"`\n}\ntype E struct{}":        "named embedded fields",
		marked + "\tfmtStringer\n}\ntype fmtStringer = string": "is not a struct of the package",
		marked + "\tF string `jsonschema:\"multipleOf=2\"`\n}": "multipleOf needs a numeric field",
		marked + "\tF int `jsonschema:\"pattern=x\"`\n}":       "pattern needs a string field",
		marked + "\tF int `jsonschema:\"min=x\"`\n}":           `"x" is not an integer`,
		marked + "\tF float64 `jsonschema:\"max=x\"`\n}":       `"x" is not a number`,
		marked + "\tF bool `jsonschema:\"min=1\"`\n}":          "min and max need",
		marked + "\tF int `jsonschema:\"enum=a\"`\n}":          `"a" is not an integer`,
		marked + "\tF float64 `jsonschema:\"enum=a\"`\n}":      `"a" is not a number`,
		marked + "\tF bool `jsonschema:\"enum=a\"`\n}":         `"a" is not a boolean`,
		marked + "\tF []int `jsonschema:\"enum=a\"`\n}":        "enum needs a string",
		marked + "\tF int `jsonschema:\"unique\"`\n}":          "unique needs a slice field",
		marked + "\tF int `jsonschema:\"wat\"`\n}":             `unknown jsonschema option "wat"`,
		marked + "\tF int `jsonschema:\"wat=1\"`\n}":           `unknown jsonschema option "wat"`,
		marked + "\tA\n}\n//golara:schema\ntype A struct{ T }": "embeds itself",
	} {
		_, err := Generate(Options{Dir: pkgDir(t, src)})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s:\nerr = %v, want %q", src, err, want)
		}
	}
	if _, err := Generate(Options{Dir: pkgDir(t, "func {")}); err == nil {
		t.Error("a parse error should fail")
	}
	if _, err := Generate(Options{Dir: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Error("a missing dir should fail")
	}
}

func TestWriteAndCheck(t *testing.T) {
	dir := pkgDir(t, "//golara:schema\ntype T struct{ A string }\n")
	res, err := Generate(Options{Dir: dir, Output: "out.go"})
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(res); !errors.Is(err, ErrStale) {
		t.Errorf("check before write: %v", err)
	}
	if changed, err := Write(res); !changed || err != nil {
		t.Fatalf("write: %v %v", changed, err)
	}
	if changed, err := Write(res); changed || err != nil {
		t.Fatalf("rewrite: %v %v", changed, err)
	}
	if err := Check(res); err != nil {
		t.Error(err)
	}
	// The generated file itself is not read back.
	if again, err := Generate(Options{Dir: dir, Output: "out.go"}); err != nil || string(again.Source) != string(res.Source) {
		t.Errorf("regenerate: %v", err)
	}
	empty := &Result{Path: res.Path}
	if err := Check(empty); !errors.Is(err, ErrStale) {
		t.Errorf("stale file with no structs: %v", err)
	}
	if changed, err := Write(empty); !changed || err != nil {
		t.Fatalf("remove: %v %v", changed, err)
	}
	if changed, err := Write(empty); changed || err != nil {
		t.Fatalf("remove again: %v %v", changed, err)
	}
	if err := Check(empty); err != nil {
		t.Error(err)
	}
	none, err := Generate(Options{Dir: pkgDir(t, "type T struct{}\n")})
	if err != nil || none.Source != nil || filepath.Base(none.Path) != DefaultOutput {
		t.Errorf("no marked structs: %v %v", none, err)
	}
}

func TestLookupTag(t *testing.T) {
	for tag, want := range map[string]string{
		`json:"a" jsonschema:"min=1"`: "min=1",
		`jsonschema:"x\"y"`:           `x"y`,
		`jsonschema`:                  "",
		`jsonschema:x`:                "",
		`jsonschema:"open`:            "",
		`other:"z"`:                   "",
	} {
		if got, _ := lookupTag(tag, "jsonschema"); got != want {
			t.Errorf("lookupTag(%s) = %q, want %q", tag, got, want)
		}
	}
}
