package foundation

import (
	"bytes"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/foundation/scaffold"
)

// modelsImporter type-checks a generated factory against the real factory
// package, with a stand-in for the application's models package.
type modelsImporter struct {
	fset   *token.FileSet
	path   string
	real   types.Importer
	models *types.Package
}

func (m *modelsImporter) Import(path string) (*types.Package, error) {
	if path != m.path {
		return m.real.Import(path)
	}
	if m.models == nil {
		f, err := parser.ParseFile(m.fset, "models.go", "package models\n\ntype Post struct{ Title string }\ntype Model struct{}\n", 0)
		if err != nil {
			return nil, err
		}
		m.models, err = (&types.Config{}).Check(path, m.fset, []*ast.File{f}, nil)
		if err != nil {
			return nil, err
		}
	}
	return m.models, nil
}

// exportData finds a package's compiled export data with go list, which
// builds it (from the build cache when warm).
func exportData(path string) (io.ReadCloser, error) {
	out, err := exec.Command("go", "list", "-export", "-f", "{{.Export}}", path).Output()
	if err != nil {
		return nil, err
	}
	return os.Open(string(bytes.TrimSpace(out)))
}

// typeCheck type-checks the generated factory source.
func typeCheck(t *testing.T, src, modelsPath string) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "factory.go", src, 0)
	if err != nil {
		t.Fatalf("stub does not parse: %v\n%s", err, src)
	}
	imp := &modelsImporter{fset: fset, path: modelsPath, real: importer.ForCompiler(fset, "gc", exportData)}
	if _, err := (&types.Config{Importer: imp}).Check("factories", fset, []*ast.File{f}, nil); err != nil {
		t.Fatalf("stub does not compile: %v\n%s", err, src)
	}
}

// Source: FactoryMakeCommand (make:factory, --model, the guessed model,
// the "Factory" suffix, custom stubs).
func TestMakeFactory(t *testing.T) {
	app, base := seedApp(t)
	dir := filepath.Join(base, "database", "factories")
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	out, code := call(t, app, "make:factory PostFactory")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	wantContains(t, out, "Factory ["+filepath.Join("database", "factories", "post_factory.go")+"] created successfully.")
	got := read("post_factory.go")
	if !strings.HasPrefix(got, "package factories\n") || !strings.Contains(got, `"app/app/models"`) ||
		!strings.Contains(got, "var PostFactory = factory.New(func(f *factory.F) *models.Post {") {
		t.Errorf("factory = %s", got)
	}
	typeCheck(t, got, "app/app/models")

	// As in the source framework, an existing file is an error message
	// with exit code 0.
	out, code = call(t, app, "make:factory PostFactory")
	if code != 0 {
		t.Errorf("existing: exit %d", code)
	}
	wantContains(t, out, "Factory already exists.")

	writeFile(t, filepath.Join(base, "go.mod"), "module example.com/shop\n\ngo 1.27\n")
	if out, code := call(t, app, "make:factory Comment --model=Post"); code != 0 {
		t.Fatalf("--model: exit %d: %s", code, out)
	}
	got = read("comment_factory.go")
	if !strings.Contains(got, `"example.com/shop/app/models"`) || !strings.Contains(got, "var CommentFactory = factory.New(func(f *factory.F) *models.Post {") {
		t.Errorf("--model factory = %s", got)
	}
	if out, code := call(t, app, "make:factory Factory"); code != 0 {
		t.Fatalf("bare Factory: exit %d: %s", code, out)
	}
	if got := read("factory.go"); !strings.Contains(got, "models.Model") {
		t.Errorf("default model = %s", got)
	}

	writeFile(t, filepath.Join(base, "stubs", "factory.go.stub"), "package {{ package }} // {{ factory }} {{ model }} {{ namespacedModel }}\n")
	if out, code := call(t, app, "make:factory UserFactory.go"); code != 0 {
		t.Fatalf("custom stub: exit %d: %s", code, out)
	}
	if got := read("user_factory.go"); got != "package factories // User User example.com/shop/app/models\n" {
		t.Errorf("custom stub = %q", got)
	}

	for line, want := range map[string]string{
		"make:factory func":                 `The name "func" is reserved by Go.`,
		"make:factory 9Bad":                 `The name "9Bad" is not a valid Go type name.`,
		"make:factory Post2 --model=x-y":    `The name "x-y" is not a valid Go type name.`,
		"make:factory Post3 --model=struct": `The name "struct" is reserved by Go.`,
	} {
		out, code := call(t, app, line)
		if code == 0 {
			t.Errorf("%s: exit 0", line)
		}
		wantContains(t, out, want)
	}
}

func TestMakeFactoryModulePath(t *testing.T) {
	app, base := seedApp(t)
	c := scaffold.Target{Base: app.BasePath()}
	writeFile(t, filepath.Join(base, "go.mod"), "// comment\nmodule \"quoted.dev/x\"\n")
	if got := c.ModulePath(); got != "quoted.dev/x" {
		t.Errorf("modulePath = %q", got)
	}
	writeFile(t, filepath.Join(base, "go.mod"), "go 1.27\n")
	if got := c.ModulePath(); got != "app" {
		t.Errorf("modulePath without module = %q", got)
	}
}
