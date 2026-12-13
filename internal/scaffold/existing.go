package scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/seed"
	"github.com/samehelhawary/golara-framework/support/str"
)

// --- make:factory -------------------------------------------------------------

func factoryCommand(b base) *gen {
	return &gen{
		base: b,
		signature: `make:factory
			{name : The name of the factory}
			{--m|model= : The name of the model}`,
		description: "Create a new model factory",
		typ:         "Factory",
		handle:      makeFactory,
	}
}

// makeFactory writes database/factories/<name>.go. The stub's
// {{ package }}, {{ factory }} (the name without "Factory"), {{ model }}
// and {{ namespacedModel }} (the model's package import path) are
// substituted. Foo/BarFactory goes to database/factories/foo, for the
// model Foo/Bar.
func makeFactory(r *run) error {
	n, err := parseName(r.io.Argument("name"), true)
	if err != nil {
		return err
	}
	base := strings.TrimSuffix(n.Class, "Factory")
	modelName := strings.TrimSpace(r.io.Option("model"))
	if modelName == "" {
		modelName = strings.Join(append(append([]string{}, n.Dirs...), base), "/")
	}
	if base == "" && r.io.Option("model") == "" {
		modelName = "Model"
	}
	m, err := r.parseModel(modelName)
	if err != nil {
		return err
	}
	factoryName := str.Ucfirst(base)
	dir := r.t.DatabasePath(append([]string{"factories"}, n.Dirs...)...)
	file := filepath.Join(dir, str.Snake(factoryName+"Factory")+".go")
	if exists(file) {
		r.io.Components().Error("Factory already exists.")
		return errExists
	}
	content := populate(r.t.stub("factory.go.stub"), map[string]string{
		"package":         packageName(dir),
		"factory":         factoryName,
		"model":           m.Name,
		"namespacedModel": m.Import,
	})
	return r.put("Factory", file, content, false)
}

// --- make:seeder --------------------------------------------------------------

func seederCommand(b base) *gen {
	return &gen{
		base:        b,
		signature:   `make:seeder {name : The name of the seeder}`,
		description: "Create a new seeder class",
		typ:         "Seeder",
		handle:      makeSeeder,
	}
}

// makeSeeder writes database/seeders/<name>.go (database/seeds when that
// directory exists). Seeders register themselves by name, so they stay in
// one package.
func makeSeeder(r *run) error {
	name := strings.TrimPrefix(trimName(r.io.Argument("name")), seed.Namespace)
	n, err := parseName(name, false)
	if err != nil {
		return err
	}
	dir := r.t.DatabasePath("seeders")
	if info, err := os.Stat(r.t.DatabasePath("seeds")); err == nil && info.IsDir() {
		dir = r.t.DatabasePath("seeds")
	}
	file := filepath.Join(dir, fileName(n.Class))
	if exists(file) {
		r.io.Components().Error("Seeder already exists.")
		return errExists
	}
	content := populate(r.t.stub("seeder.go.stub"), map[string]string{
		"package": filepath.Base(dir), "class": n.Class, "name": n.Class,
	})
	return r.put("Seeder", file, content, false)
}

// --- make:observer ------------------------------------------------------------

func observerCommand(b base) *gen {
	return &gen{
		base: b,
		signature: `make:observer
			{name : The name of the observer}
			{--m|model= : The model that the observer applies to}
			{--f|force : Create the class even if the observer already exists}`,
		description: "Create a new observer class",
		typ:         "Observer",
		handle:      makeObserver,
	}
}

// makeObserver writes the observer next to the models, which its methods
// name without a package qualifier.
func makeObserver(r *run) error {
	n, err := parseName(r.io.Argument("name"), false)
	if err != nil {
		return err
	}
	mdl := strings.TrimSpace(r.io.Option("model"))
	if mdl != "" && !goIdentRe.MatchString(mdl) {
		return console.Fail(`The model "%s" is not a valid Go type name.`, mdl)
	}
	dir := r.t.Path("app", "models")
	file := filepath.Join(dir, fileName(n.Class))
	stub := "observer.plain.go.stub"
	if mdl != "" {
		stub = "observer.go.stub"
	}
	content := populate(r.t.stub(stub), map[string]string{
		"package": filepath.Base(dir), "class": n.Class,
		"model": mdl, "modelVariable": variable(mdl),
	})
	return r.put("Observer", file, content, r.io.OptionBool("force"))
}

// --- make:resource ------------------------------------------------------------

func resourceCommand(b base) *gen {
	return &gen{
		base: b,
		signature: `make:resource
			{name : The name of the resource}
			{--f|force : Create the class even if the resource already exists}
			{--j|json-api : Create a JSON:API resource}
			{--c|collection : Create a resource collection}`,
		description: "Create a new resource",
		typ:         "Resource",
		handle:      makeResource,
	}
}

func makeResource(r *run) error {
	n, err := parseName(r.io.Argument("name"), true)
	if err != nil {
		return err
	}
	collection := r.io.OptionBool("collection") || strings.HasSuffix(n.Class, "Collection")
	typ, stub := "Resource", "resource.go.stub"
	switch {
	case collection:
		typ, stub = "Resource collection", "resource-collection.go.stub"
	case r.io.OptionBool("json-api"):
		stub = "resource-json-api.go.stub"
	}
	dir := r.t.Path(append([]string{"app", "http", "resources"}, n.Dirs...)...)
	file := filepath.Join(dir, fileName(n.Class))
	content := populate(r.t.stub(stub), map[string]string{"package": packageName(dir), "class": n.Class})
	return r.put(typ, file, content, r.io.OptionBool("force"))
}

// --- make:policy --------------------------------------------------------------

func policyCommand(b base) *gen {
	return &gen{
		base: b,
		signature: `make:policy
			{name : The name of the policy}
			{--f|force : Create the class even if the policy already exists}
			{--m|model= : The model that the policy applies to}
			{--g|guard= : The guard that the policy relies on}`,
		description: "Create a new policy class",
		typ:         "Policy",
		handle:      makePolicy,
	}
}

func makePolicy(r *run) error {
	n, err := parseName(r.io.Argument("name"), true)
	if err != nil {
		return err
	}
	dir := r.t.Path(append([]string{"app", "policies"}, n.Dirs...)...)
	file := filepath.Join(dir, fileName(n.Class))
	repl := map[string]string{"package": packageName(dir), "class": n.Class, "user": "any"}
	stub := "policy.plain.go.stub"
	if raw := r.io.Option("model"); raw != "" {
		m, err := r.parseModel(raw)
		if err != nil {
			return err
		}
		stub = "policy.go.stub"
		user, err := r.policyUser(m.Dir)
		if err != nil {
			return err
		}
		repl["user"] = user
		v := m.Var
		if v == "user" {
			v = "model"
		}
		repl["model"], repl["modelVariable"], repl["namespacedModel"] = m.Name, v, m.Import
	}
	return r.put("Policy", file, populate(r.t.stub(stub), repl), r.io.OptionBool("force"))
}

// policyUser is the type of a policy's user argument: the user model of
// --guard (of the default guard without it), as the source framework
// reads it from the "auth" configuration, when the model's package
// declares that type; else the User model of that package, else any.
func (r *run) policyUser(modelsDir string) (string, error) {
	guard := strings.TrimSpace(r.io.Option("guard"))
	model, defined := r.t.guardModel(guard)
	if guard != "" {
		if !defined {
			// The source framework's message.
			return "", console.Fail(`The [%s] guard is not defined in your "auth" configuration file.`, guard)
		}
		if model != "" && goIdentRe.MatchString(model) && !typeExists(modelsDir, model) {
			r.io.Components().Warn(fmt.Sprintf("The user model [%s] of the [%s] guard is not a type of the models package: the policy takes any user.", model, guard))
			return "any", nil
		}
	}
	if model != "" && goIdentRe.MatchString(model) && typeExists(modelsDir, model) {
		return "*models." + model, nil
	}
	if typeExists(modelsDir, "User") {
		return "*models.User", nil
	}
	return "any", nil
}

// --- make:migration -----------------------------------------------------------

func migrationCommand(b base) *gen {
	return &gen{
		base: b,
		signature: `make:migration
			{name : The name of the migration}
			{--create= : The table to be created}
			{--table= : The table to migrate}
			{--path= : The location where the migration file should be created}
			{--realpath : Indicate any provided migration file paths are pre-resolved absolute paths}`,
		description: "Create a new migration file",
		typ:         "Migration",
		questions:   map[string]string{"name": "What should the migration be named?"},
		handle:      makeMigration,
	}
}

func makeMigration(r *run) error {
	io := r.io
	name := migrate.SnakeName(io.Argument("name"))
	table := io.Option("table")
	create := io.Option("create") != ""
	// --create=table is a shortcut for --table=table with the create stub.
	if table == "" && create {
		table = io.Option("create")
	}
	// Otherwise guess the table from names like create_users_table.
	if table == "" {
		table, create, _ = migrate.GuessTable(name)
	}
	dir := r.t.DatabasePath("migrations")
	if p := io.Option("path"); p != "" {
		dir = p
		if !io.OptionBool("realpath") && !filepath.IsAbs(p) {
			dir = r.t.Path(p)
		}
	}
	creator := &migrate.Creator{CustomStubPath: r.t.Path("stubs"), Now: r.t.Now}
	file, err := creator.Create(name, dir, migrate.CreateOptions{Table: table, Create: create})
	if err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info(fmt.Sprintf("Migration [%s] created successfully.", file))
	return nil
}
