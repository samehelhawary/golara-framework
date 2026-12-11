package scaffold

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support/str"
)

// --- make:component -----------------------------------------------------------

func componentCommand(b base) *gen {
	return &gen{
		base: b,
		signature: `make:component
			{name : The name of the component}
			{--f|force : Create the class even if the component already exists}
			{--inline : Create a component without a data type (an anonymous component)}
			{--view : Create an anonymous component with only a view}
			{--path= : The location where the component view should be created}` + testOptions,
		description: "Create a new view component",
		typ:         "Component",
		handle:      makeComponent,
	}
}

// makeComponent writes a class-based component: its data type in the
// views package (resources/views/component_<name>.go) and its template
// (resources/views/components/<name>.katana.html, starting with @data).
// --inline and --view write only an anonymous component template, Katana
// having no template strings in Go code.
func makeComponent(r *run) error {
	n, err := parseName(r.io.Argument("name"), true)
	if err != nil {
		return err
	}
	segs := make([]string, 0, len(n.Dirs)+1)
	studly := ""
	for _, d := range n.Dirs {
		segs = append(segs, str.Kebab(d))
		studly += str.Studly(d)
	}
	segs = append(segs, str.Kebab(n.Class))
	viewPath := "components"
	if p := strings.Trim(strings.ReplaceAll(r.io.Option("path"), `\`, "/"), "/"); p != "" {
		viewPath = p
		segs = segs[len(segs)-1:]
	}
	view := strings.ReplaceAll(path.Join(viewPath, path.Join(segs...)), "/", ".")
	tmpl := r.t.viewFile(view)
	force := r.io.OptionBool("force")
	viewsDir := r.t.ResourcePath("views")
	repl := map[string]string{
		"package": packageName(viewsDir),
		"class":   studly + n.Class,
		"view":    view,
	}

	if r.io.OptionBool("inline") || r.io.OptionBool("view") {
		return r.put("Component", tmpl, populate(r.t.stub("view-component.inline.katana.stub"), repl), force)
	}
	file := filepath.Join(viewsDir, "component_"+str.Snake(studly+n.Class)+".go")
	if !force && exists(file) {
		r.io.Components().Error("Component already exists.")
		return errExists
	}
	if err := r.put("Component", file, populate(r.t.stub("view-component.go.stub"), repl), true); err != nil {
		return err
	}
	if err := r.writeTemplate("View", tmpl, populate(r.t.stub("view-component.katana.stub"), repl)); err != nil {
		return err
	}
	if !r.io.OptionBool("test") && !r.io.OptionBool("pest") && !r.io.OptionBool("phpunit") {
		return nil
	}
	args := []string{path.Join(append([]string{"View", "Components"}, n.Dirs...)...) + "/" + n.Class + "Test"}
	if force {
		args = append(args, "--force")
	}
	return r.call("make:test", args...)
}

// --- make:view ----------------------------------------------------------------

func viewCommand(b base) *gen {
	return &gen{
		base: b,
		signature: `make:view
			{name : The name of the view}
			{--extension=katana.html : The extension of the generated view}
			{--f|force : Create the view even if the view already exists}` + testOptions,
		description: "Create a new Katana template",
		typ:         "View",
		handle:      makeView,
	}
}

func makeView(r *run) error {
	raw := strings.TrimSpace(r.io.Argument("name"))
	ext := strings.TrimPrefix(r.io.Option("extension"), ".")
	if ext == "" {
		ext = "katana.html"
	}
	raw = strings.TrimSuffix(raw, "."+ext)
	name := strings.Trim(strings.NewReplacer(`\`, "/", ".", "/").Replace(raw), "/")
	if name == "" {
		return console.Fail(`The name "%s" is not a valid view name.`, raw)
	}
	file := r.t.ResourcePath(append([]string{"views"}, strings.Split(name+"."+ext, "/")...)...)
	force := r.io.OptionBool("force")
	if err := r.put("View", file, r.t.stub("view.katana.stub"), force); err != nil {
		return err
	}
	if !r.io.OptionBool("test") && !r.io.OptionBool("pest") && !r.io.OptionBool("phpunit") {
		return nil
	}
	// tests/feature/view/<dirs>/<name>_test.go, as the source framework's
	// Tests\Feature\View\...Test.
	parts := strings.Split(strings.ToLower(name), "/")
	dirs := []string{"view"}
	for _, p := range parts[:len(parts)-1] {
		dirs = append(dirs, packageDir(p))
	}
	class := str.Studly(strings.NewReplacer("-", " ", "_", " ").Replace(parts[len(parts)-1])) + "Test"
	dir := r.t.Path(append([]string{"tests", "feature"}, dirs...)...)
	test := filepath.Join(dir, str.Snake(class)+".go")
	content := populate(r.t.stub("view.test.go.stub"), map[string]string{
		"package": packageName(dir),
		"name":    "Test" + strings.TrimSuffix(class, "Test"),
		"module":  r.t.ModulePath(),
		"view":    strings.ReplaceAll(name, "/", "."),
	})
	return r.put("Test", test, content, force)
}

// --- make:test ----------------------------------------------------------------

func testCommand(b base) *gen {
	return &gen{
		base: b,
		signature: `make:test
			{name : The name of the test}
			{--f|force : Create the test even if the test already exists}
			{--u|unit : Create a unit test}
			{--pest : Create a test (Go has one test runner)}
			{--phpunit : Create a test (Go has one test runner)}`,
		description: "Create a new test file",
		typ:         "Test",
		handle:      makeTest,
	}
}

// makeTest writes tests/feature/<name>_test.go (tests/unit with --unit):
// a Test function using the testing package's application for a feature
// test, a plain one for a unit test.
func makeTest(r *run) error {
	n, err := parseName(r.io.Argument("name"), true)
	if err != nil {
		return err
	}
	kind, stub := "feature", "test.go.stub"
	if r.io.OptionBool("unit") {
		kind, stub = "unit", "test.unit.go.stub"
	}
	dir := r.t.Path(append([]string{"tests", kind}, n.Dirs...)...)
	file := str.Snake(n.Class)
	if !strings.HasSuffix(file, "_test") {
		file += "_test"
	}
	fn := strings.TrimSuffix(n.Class, "Test")
	if fn == "" {
		fn = "Example"
	}
	content := populate(r.t.stub(stub), map[string]string{
		"package": packageName(dir),
		"class":   n.Class,
		"name":    "Test" + str.Ucfirst(fn),
		"module":  r.t.ModulePath(),
	})
	return r.put("Test", filepath.Join(dir, file+".go"), content, r.io.OptionBool("force"))
}

// --- make:config --------------------------------------------------------------

func configCommand(b base) *gen {
	return &gen{
		base: b,
		signature: `make:config
			{name : The name of the config}
			{--f|force : Create the configuration file even if it already exists}`,
		description: "Create a new configuration file",
		typ:         "Config",
		aliases:     []string{"config:make"},
		questions:   map[string]string{"name": "What should the configuration file be named?"},
		handle:      makeConfig,
	}
}

// makeConfig writes config/<name>.go with a function that sets the
// section, for Builder.WithConfig.
func makeConfig(r *run) error {
	raw := trimName(r.io.Argument("name"))
	fn := str.Studly(raw)
	if !goIdentRe.MatchString(fn) || goKeywords[raw] {
		return console.Fail(`The name "%s" is not a valid configuration name.`, raw)
	}
	key := str.Snake(fn)
	dir := r.t.Path("config")
	content := populate(r.t.stub("config.go.stub"), map[string]string{
		"package": packageName(dir), "function": fn, "name": key,
	})
	return r.put("Config", filepath.Join(dir, key+".go"), content, r.io.OptionBool("force"))
}
