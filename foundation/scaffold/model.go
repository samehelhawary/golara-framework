package scaffold

import (
	"path"
	"path/filepath"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support/str"
)

// modelExtras are the options make:model offers after asking for a name,
// and for an existing model.
var modelExtras = []string{"seed", "factory", "requests", "migration", "policy", "resource"}

func modelCommand(b base) *genAfter {
	g := &gen{
		base: b,
		signature: `make:model
			{name : The name of the model}
			{--a|all : Generate a migration, seeder, factory, policy, resource controller, and form request classes for the model}
			{--c|controller : Create a new controller for the model}
			{--f|factory : Create a new factory for the model}
			{--force : Create the class even if the model already exists}
			{--m|migration : Create a new migration file for the model}
			{--morph-pivot : Indicates if the generated model should be a custom polymorphic intermediate table model}
			{--policy : Create a new policy for the model}
			{--s|seed : Create a new seeder for the model}
			{--p|pivot : Indicates if the generated model should be a custom intermediate table model}
			{--r|resource : Indicates if the generated controller should be a resource controller}
			{--api : Indicates if the generated controller should be an API resource controller}
			{--R|requests : Create new form request classes and use them in the resource controller}` + testOptions,
		description: "Create a new Strata model class",
		typ:         "Model",
	}
	g.handle = makeModel
	return &genAfter{gen: g, after: func(io *console.IO) error {
		if receivedOptions(io, "all", "controller", "factory", "force", "migration", "morph-pivot", "policy", "seed", "pivot", "resource", "api", "requests", "test", "pest", "phpunit") {
			return nil
		}
		return askModelExtras(io)
	}}
}

func askModelExtras(io *console.IO) error {
	picked, err := io.MultiChoice("Would you like any of the following?", modelExtras, nil)
	if err != nil {
		return err
	}
	for _, o := range picked {
		io.SetOption(o, "1")
	}
	return nil
}

func makeModel(r *run) error {
	n, err := parseName(r.io.Argument("name"), true)
	if err != nil {
		return err
	}
	io := r.io
	dir := r.t.Path(append([]string{"app", "models"}, n.Dirs...)...)
	file := filepath.Join(dir, fileName(n.Class))
	force := io.OptionBool("force")
	ref := path.Join(append(append([]string{}, n.Dirs...), n.Class)...)

	if io.OptionBool("all") {
		for _, o := range []string{"factory", "seed", "migration", "controller", "policy", "resource"} {
			io.SetOption(o, "1")
		}
	}

	write := true
	if !force && exists(file) {
		io.Components().Error("Model already exists.")
		if !io.Interactive() {
			return errExists
		}
		more, err := io.Confirm("Do you want to generate additional components for the model?", false)
		if err != nil {
			return err
		}
		if !more {
			return errExists
		}
		if err := askModelExtras(io); err != nil {
			return err
		}
		write = false
	}

	if write {
		stub := "model.go.stub"
		switch {
		case io.OptionBool("pivot"):
			stub = "model.pivot.go.stub"
		case io.OptionBool("morph-pivot"):
			stub = "model.morph-pivot.go.stub"
		}
		factory := ""
		if io.OptionBool("factory") {
			factory = "\n//\n// Its factory is " + str.Ucfirst(n.Class) + "Factory in database/factories" + pathSuffix(n.Dirs) + "."
		}
		repl := map[string]string{
			"package":   packageName(dir),
			"class":     n.Class,
			"module":    r.t.ModulePath(),
			"namespace": r.t.importPath(dir),
			"factory":   factory,
		}
		if err := r.put("Model", file, populate(r.t.stub(stub), repl), force); err != nil {
			return err
		}
		if err := r.makeTest(r.t.Path("app"), file, force); err != nil {
			return err
		}
	}

	if io.OptionBool("factory") {
		if err := r.call("make:factory", ref+"Factory", "--model="+ref); err != nil {
			return err
		}
	}
	if io.OptionBool("migration") {
		table := str.Snake(str.PluralStudly(n.Class))
		if io.OptionBool("pivot") {
			table = str.Singular(table)
		}
		if err := r.call("make:migration", "create_"+table+"_table", "--create="+table); err != nil {
			return err
		}
	}
	if io.OptionBool("seed") {
		if err := r.call("make:seeder", n.Class+"Seeder"); err != nil {
			return err
		}
	}
	switch {
	case io.OptionBool("controller") || io.OptionBool("resource") || io.OptionBool("api"):
		args := []string{n.Class + "Controller"}
		if io.OptionBool("resource") || io.OptionBool("api") {
			args = append(args, "--model="+ref)
		}
		if io.OptionBool("api") {
			args = append(args, "--api")
		}
		if io.OptionBool("requests") || io.OptionBool("all") {
			args = append(args, "--requests")
		}
		if io.OptionBool("test") || io.OptionBool("pest") {
			args = append(args, "--test")
		}
		if err := r.call("make:controller", args...); err != nil {
			return err
		}
	case io.OptionBool("requests"):
		for _, req := range []string{"Store" + n.Class + "Request", "Update" + n.Class + "Request"} {
			if err := r.call("make:request", req); err != nil {
				return err
			}
		}
	}
	if io.OptionBool("policy") {
		if err := r.call("make:policy", n.Class+"Policy", "--model="+ref); err != nil {
			return err
		}
	}
	return nil
}

func pathSuffix(dirs []string) string {
	if len(dirs) == 0 {
		return ""
	}
	return "/" + path.Join(dirs...)
}
