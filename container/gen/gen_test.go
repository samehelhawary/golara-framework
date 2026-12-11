package gen

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

func TestGolden(t *testing.T) {
	dirs, _ := filepath.Glob("testdata/*")
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			res, err := Generate(Options{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			golden := filepath.Join(dir, "wire_gen.go.golden")
			if *update {
				if err := os.WriteFile(golden, res.Source, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if string(want) != string(res.Source) {
				t.Errorf("output differs from %s (go test -update):\n%s", golden, res.Source)
			}
			again, _ := Generate(Options{Dir: dir})
			if string(again.Source) != string(res.Source) {
				t.Errorf("output is not deterministic")
			}
		})
	}
}

func TestGoldenContent(t *testing.T) {
	res, err := Generate(Options{Dir: "testdata/collide"})
	if err != nil {
		t.Fatal(err)
	}
	src := string(res.Source)
	for _, want := range []string{
		`stdhttp "net/http"`,
		`container.Singleton[*stdhttp.Client](c, diNewClient, container.Named("main"))`,
		`container.Alias[Doer, *stdhttp.Client](c, container.Named("main"))`,
		`container.Scoped[*Wrap](c, diNewWrap, container.Tags("wraps"))`,
		`container.MakeNamed[*stdhttp.Client](r, "main")`,
		`v.W, err = container.Make[Plain](r)`, // same-package deps go through the container too
		`config.Get[errors2](app.Config(), "app.err")`,
		"p1 := r",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q in\n%s", want, src)
		}
	}
	if strings.Contains(src, `"errors"`) {
		t.Errorf("unused std import kept:\n%s", src)
	}
	if len(res.Providers) != 4 || res.Providers[0].Kind != "constructor" {
		t.Errorf("providers = %+v", res.Providers)
	}
}

func write(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	full := "package p\n\nimport (\n\t\"context\"\n\n\t\"github.com/samehelhawary/golara-framework/container\"\n\t\"github.com/samehelhawary/golara-framework/http\"\n)\n\nvar _ context.Context\nvar _ container.Resolver\nvar _ *http.Ctx\n\n" + src
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestErrors(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"cycle": {`type A struct{}
type B struct{}
//golara:inject
func NewA(b *B) *A { return nil }
//golara:inject
func NewB(a *A) *B { return nil }`, "dependency cycle: *A -> *B -> *A"},
		"cycle through iface": {`type A struct{}
type I interface{}
//golara:singleton iface=I
func NewA(i I) *A { return nil }`, "dependency cycle: *A -> *A"},
		"variadic":       {"type A struct{}\n//golara:inject\nfunc NewA(xs ...int) *A { return nil }", "variadic"},
		"ctx in ctor":    {"type A struct{}\n//golara:inject\nfunc NewA(ctx context.Context) *A { return nil }", "context.Context cannot be injected into a constructor"},
		"route in ctor":  {"type A struct{}\n//golara:inject id=route:id\nfunc NewA(id string) *A { return nil }", "only for handler parameters"},
		"no results":     {"//golara:inject\nfunc NewA() {}", "must return T or (T, error)"},
		"bad second":     {"type A struct{}\n//golara:inject\nfunc NewA() (*A, int) { return nil, 0 }", "must return T or (T, error)"},
		"unknown option": {"type A struct{}\n//golara:singleton scope=x\nfunc NewA() *A { return nil }", `unknown option "scope"`},
		"two lifetimes":  {"type A struct{}\n//golara:singleton\n//golara:scoped\nfunc NewA() *A { return nil }", "both golara:singleton and golara:scoped"},
		"not key value":  {"type A struct{}\n//golara:inject x\nfunc NewA() *A { return nil }", "is not key=value"},
		"missing param":  {"type A struct{}\n//golara:inject y=config:a\nfunc NewA() *A { return nil }", `has no parameter "y"`},
		"unknown source": {"type A struct{}\n//golara:inject x=env:A\nfunc NewA(x string) *A { return nil }", `unknown inject source "env:A"`},
		"needs name":     {"type A struct{}\n//golara:inject x=config\nfunc NewA(x string) *A { return nil }", "needs a name"},
		"tagged slice":   {"type A struct{}\n//golara:inject x=tagged:t\nfunc NewA(x int) *A { return nil }", "needs a slice type"},
		"duplicate": {`type A struct{}
//golara:inject
func NewA() *A { return nil }
//golara:inject
func NewA2() *A { return nil }`, "*A is also provided by NewA"},
		"handler without ctx": {"type H struct{}\n//golara:inject\nfunc (h *H) Show(x int) error { return nil }", "takes a *http.Ctx parameter"},
		"handler lifetime":    {"type H struct{}\n//golara:singleton\nfunc (h *H) Show(c *http.Ctx) error { return nil }", "takes golara:inject, not golara:singleton"},
		"handler result":      {"type H struct{}\n//golara:inject\nfunc (h *H) Show(c *http.Ctx) {}", "must return error"},
		"handler clash": {`type H struct{}
//golara:inject
func (h *H) Show(c *http.Ctx) error { return nil }
func (h *H) ShowHandler() {}`, "already has a method ShowHandler"},
		"route type":          {"type H struct{}\n//golara:inject id=route:id\nfunc (h *H) Show(c *http.Ctx, id float64) error { return nil }", "must be a string, int, int64 or uint64"},
		"ctx in struct":       {"//golara:inject\ntype S struct {\n\tC *http.Ctx `inject:\"\"`\n}", "*http.Ctx can only be injected into a handler"},
		"embedded":            {"type E struct{}\n//golara:inject\ntype S struct {\n\tE `inject:\"\"`\n}", "embedded fields cannot be injected"},
		"struct sources":      {"//golara:inject a=config:x\ntype S struct{}", "a struct's sources are its fields' inject tags"},
		"not a struct":        {"//golara:inject\ntype S int", "only non-generic struct types"},
		"generic":             {"type A struct{}\n//golara:inject\nfunc NewA[T any]() *A { return nil }", "generic functions cannot be injected"},
		"resolver in handler": {"type H struct{}\n//golara:inject\nfunc (h *H) Show(c *http.Ctx, r container.Resolver) error { return nil }", "container.Resolver cannot be injected into a handler"},
		"bad iface":           {"type A struct{}\n//golara:singleton iface=[[\nfunc NewA() *A { return nil }", "is not a type"},
		"unknown package":     {"type A struct{}\n//golara:inject\nfunc NewA(x nopkg.T) *A { return nil }", "no import for nopkg"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Generate(Options{Dir: write(t, c.src)})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if !strings.Contains(err.Error(), "p.go:") {
				t.Errorf("error has no position: %v", err)
			}
		})
	}
}

func TestWriteAndCheck(t *testing.T) {
	dir := write(t, "type A struct{}\n//golara:inject\nfunc NewA() *A { return nil }")
	res, err := Generate(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(res); !errors.Is(err, ErrStale) {
		t.Fatalf("check before writing: %v", err)
	}
	if changed, err := Write(res); err != nil || !changed {
		t.Fatalf("write: %v %v", changed, err)
	}
	if changed, err := Write(res); err != nil || changed {
		t.Fatalf("rewrite: %v %v", changed, err)
	}
	if err := Check(res); err != nil {
		t.Fatal(err)
	}
	// The generated file is not read back as input.
	if again, err := Generate(Options{Dir: dir}); err != nil || string(again.Source) != string(res.Source) {
		t.Fatalf("regenerate: %v", err)
	}

	// Nothing to inject: no source, and a stale file is removed.
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte("package p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty, err := Generate(Options{Dir: dir})
	if err != nil || empty.Source != nil {
		t.Fatalf("empty: %v %v", empty, err)
	}
	if err := Check(empty); !errors.Is(err, ErrStale) {
		t.Errorf("stale leftover not reported: %v", err)
	}
	if changed, err := Write(empty); err != nil || !changed {
		t.Fatalf("remove: %v %v", changed, err)
	}
	if err := Check(empty); err != nil {
		t.Error(err)
	}
	if changed, err := Write(empty); err != nil || changed {
		t.Errorf("remove again: %v %v", changed, err)
	}
	if _, err := Generate(Options{Dir: filepath.Join(dir, "missing")}); err == nil {
		t.Error("missing dir")
	}
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte("package"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(Options{Dir: dir}); err == nil {
		t.Error("syntax error")
	}
}
