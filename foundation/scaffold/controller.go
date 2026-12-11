package scaffold

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support/str"
)

// model is a model named by an option: Post, or Blog/Post for the model
// Post in app/models/blog.
type model struct {
	Name   string
	Dirs   []string
	Dir    string // the model's package directory
	Import string // its import path
	Var    string // a variable name for it
}

// ref is the model's name as make:model takes it.
func (m model) ref() string { return path.Join(append(append([]string{}, m.Dirs...), m.Name)...) }

// parseModel resolves a model option.
func (r *run) parseModel(raw string) (model, error) {
	raw = strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/"), "App/Models/")
	n, err := parseName(raw, true)
	if err != nil {
		return model{}, err
	}
	dir := r.t.Path(append([]string{"app", "models"}, n.Dirs...)...)
	return model{Name: n.Class, Dirs: n.Dirs, Dir: dir, Import: r.t.importPath(dir), Var: variable(n.Class)}, nil
}

// ensureModel offers to generate a model that does not exist, as the
// source framework does (yes is the default, also without interaction).
func (r *run) ensureModel(m model) error {
	if typeExists(m.Dir, m.Name) {
		return nil
	}
	yes := true
	if r.io.Interactive() {
		var err error
		yes, err = r.io.Confirm(fmt.Sprintf("A %s.%s model does not exist. Do you want to generate it?", packageName(m.Dir), m.Name), true)
		if err != nil {
			return err
		}
	}
	if !yes {
		return nil
	}
	return r.call("make:model", m.ref())
}

func controllerCommand(b base) *genAfter {
	g := &gen{
		base: b,
		signature: `make:controller
			{name : The name of the controller}
			{--api : Exclude the create and edit methods from the controller}
			{--type= : Manually specify the controller stub file to use}
			{--force : Create the class even if the controller already exists}
			{--i|invokable : Generate a single method, invokable controller class}
			{--m|model= : Generate a resource controller for the given model}
			{--p|parent= : Generate a nested resource controller class}
			{--r|resource : Generate a resource controller class}
			{--R|requests : Generate FormRequest classes for store and update}
			{--s|singleton : Generate a singleton resource controller class}
			{--creatable : Indicate that a singleton resource should be creatable}` + testOptions,
		description: "Create a new controller class",
		typ:         "Controller",
	}
	g.handle = makeController
	return &genAfter{gen: g, after: func(io *console.IO) error {
		if receivedOptions(io, "api", "type", "force", "invokable", "model", "parent", "resource", "requests", "singleton", "creatable", "test", "pest", "phpunit") {
			return nil
		}
		typ, err := io.Choice("Which type of controller would you like?", []string{"empty", "resource", "singleton", "api", "invokable"}, "empty")
		if err != nil {
			return err
		}
		if typ != "empty" {
			io.SetOption(typ, "1")
		}
		if typ == "api" || typ == "resource" || typ == "singleton" {
			m, err := io.Ask("What model is this "+typ+" controller for? (Optional)", "")
			if err != nil {
				return err
			}
			if strings.TrimSpace(m) != "" {
				io.SetOption("model", strings.TrimSpace(m))
			}
		}
		return nil
	}}
}

// controllerStub picks the stub as the source framework's
// ControllerMakeCommand::getStub does.
func controllerStub(io *console.IO) string {
	stub := ""
	switch {
	case io.Option("type") != "":
		stub = "controller." + io.Option("type")
	case io.Option("parent") != "":
		stub = "controller.nested"
		if io.OptionBool("singleton") {
			stub = "controller.nested.singleton"
		}
	case io.Option("model") != "":
		stub = "controller.model"
	case io.OptionBool("invokable"):
		stub = "controller.invokable"
	case io.OptionBool("singleton"):
		stub = "controller.singleton"
	case io.OptionBool("resource"):
		stub = "controller"
	}
	switch {
	case io.OptionBool("api") && stub == "":
		stub = "controller.api"
	case io.OptionBool("api") && !io.OptionBool("invokable"):
		stub += ".api"
	}
	if stub == "" {
		stub = "controller.plain"
	}
	return stub + ".go.stub"
}

func makeController(r *run) error {
	n, err := parseName(r.io.Argument("name"), true)
	if err != nil {
		return err
	}
	root := r.t.Path("app", "http", "controllers")
	dir := filepath.Join(append([]string{root}, n.Dirs...)...)
	file := filepath.Join(dir, fileName(n.Class))
	force := r.io.OptionBool("force")
	if !force && exists(file) {
		r.io.Components().Error("Controller already exists.")
		return errExists
	}
	stub := controllerStub(r.io)
	if _, err := stubFS.ReadFile("stubs/" + stub); err != nil && !exists(r.t.Path("stubs", stub)) {
		return console.Fail("The controller stub [%s] does not exist.", stub)
	}

	resource := str.Kebab(str.Plural(strings.TrimSuffix(n.Class, "Controller")))
	repl := map[string]string{
		"package":          packageName(dir),
		"class":            n.Class,
		"module":           r.t.ModulePath(),
		"namespace":        r.t.importPath(dir),
		"resource":         resource,
		"resourceMethod":   "Resource",
		"abort":            "errors.Abort(404)",
		"storeValidation":  "",
		"updateValidation": "",
		"base":             "",
		"baseImport":       "",
	}
	singleton := strings.Contains(stub, "singleton")
	api := strings.Contains(stub, ".api")
	switch {
	case singleton && api:
		repl["resourceMethod"] = "APISingleton"
	case singleton:
		repl["resourceMethod"] = "Singleton"
	case api:
		repl["resourceMethod"] = "APIResource"
	}
	if singleton {
		repl["resource"] = str.Kebab(strings.TrimSuffix(n.Class, "Controller"))
	}
	var imports []string
	if singleton && !r.io.OptionBool("creatable") {
		imports = append(imports, `"`+fw+`/errors"`)
	}
	if r.io.OptionBool("creatable") {
		repl["abort"] = "nil"
	}

	var parent, mdl *model
	if p := r.io.Option("parent"); p != "" {
		m, err := r.parseModel(p)
		if err != nil {
			return err
		}
		if err := r.ensureModel(m); err != nil {
			return err
		}
		parent = &m
	}
	if p := r.io.Option("model"); p != "" {
		m, err := r.parseModel(p)
		if err != nil {
			return err
		}
		if err := r.ensureModel(m); err != nil {
			return err
		}
		mdl = &m
	}
	if parent != nil && mdl == nil {
		return console.Fail("A nested controller needs the --model option.")
	}
	if parent != nil && mdl != nil && parent.Import != mdl.Import {
		return console.Fail("The parent model and the model must be in the same package.")
	}
	for _, m := range []*model{parent, mdl} {
		if m == nil {
			continue
		}
		imports = append(imports, `"`+fw+`/database/strata/routebind"`, `models "`+m.Import+`"`)
		break
	}
	if parent != nil {
		repl["parentModel"], repl["parentModelVariable"], repl["namespacedParentModel"] = parent.Name, parent.Var, parent.Import
	}
	if mdl != nil {
		v := mdl.Var
		if parent != nil && v == parent.Var {
			v = "child"
		}
		repl["model"], repl["modelVariable"], repl["namespacedModel"] = mdl.Name, v, mdl.Import
		if r.io.OptionBool("requests") {
			store, update := "Store"+mdl.Name+"Request", "Update"+mdl.Name+"Request"
			for _, req := range []string{store, update} {
				if err := r.call("make:request", req); err != nil {
					return err
				}
			}
			reqDir := r.t.Path("app", "http", "requests")
			imports = append(imports, `"`+fw+`/validation"`, `"`+r.t.importPath(reqDir)+`"`)
			validate := func(req string) string {
				return fmt.Sprintf("\tif _, err := validation.Validated[%s.%s](c); err != nil {\n\t\treturn err\n\t}\n", packageName(reqDir), req)
			}
			repl["storeValidation"], repl["updateValidation"] = validate(store), validate(update)
		}
	}

	if n.Class != "Controller" && typeExists(root, "Controller") {
		if len(n.Dirs) == 0 {
			repl["base"] = "Controller"
		} else {
			repl["base"] = packageName(root) + ".Controller"
			repl["baseImport"] = `"` + r.t.importPath(root) + `"`
		}
	}
	repl["imports"] = strings.Join(imports, "\n\t")

	if err := r.put("Controller", file, populate(r.t.stub(stub), repl), force); err != nil {
		return err
	}
	return r.makeTest(r.t.Path("app"), file, force)
}
