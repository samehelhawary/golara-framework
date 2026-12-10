package foundation

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support/str"
)

// factoryCommands returns the model factory commands (make:factory).
func factoryCommands(a *App) []console.Command {
	return []console.Command{&makeFactoryCommand{app: a}}
}

type makeFactoryCommand struct{ app *App }

func (*makeFactoryCommand) Signature() string {
	return `make:factory
		{name : The name of the factory}
		{--m|model= : The name of the model}`
}

func (*makeFactoryCommand) Description() string { return "Create a new model factory" }

// factoryStub is the file make:factory writes. stubs/factory.go.stub in
// the base path replaces it; {{ package }}, {{ factory }} (the name
// without "Factory"), {{ model }} and {{ namespacedModel }} (the models
// package import path) are substituted.
const factoryStub = `package {{ package }}

import (
	"github.com/samehelhawary/golara-framework/database/strata/factory"

	"{{ namespacedModel }}"
)

// {{ factory }}Factory makes models.{{ model }} models.
var {{ factory }}Factory = factory.New(func(f *factory.F) models.{{ model }} {
	return models.{{ model }}{
		//
	}
})
`

func (c *makeFactoryCommand) Handle(_ context.Context, io *console.IO) error {
	name := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(io.Argument("name")), ".go"), ".php")
	base := strings.TrimSuffix(name, "Factory")
	model := strings.TrimSpace(io.Option("model"))
	if model == "" {
		model = base
	}
	if model == "" {
		model = "Model"
	}
	for _, n := range []string{name, model} {
		if goKeywords[n] {
			return console.Fail(`The name "%s" is reserved by Go.`, n)
		}
		if !goIdentRe.MatchString(n) {
			return console.Fail(`The name "%s" is not a valid Go type name.`, n)
		}
	}
	factoryName := str.Ucfirst(base)
	dir := c.app.DatabasePath("factories")
	file := filepath.Join(dir, str.Snake(factoryName+"Factory")+".go")
	if _, err := os.Stat(file); err == nil {
		return console.Fail("Factory already exists.")
	}
	stub := factoryStub
	if b, err := os.ReadFile(c.app.BasePath("stubs", "factory.go.stub")); err == nil {
		stub = string(b)
	}
	content := strings.NewReplacer(
		"{{ package }}", filepath.Base(dir),
		"{{ factory }}", factoryName,
		"{{ model }}", model,
		"{{ namespacedModel }}", path.Join(c.modulePath(), "app", "models"),
	).Replace(stub)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil { //nolint:gosec // generated source is meant to be readable
		return err
	}
	io.Components().Info("Factory [" + file + "] created successfully.")
	return nil
}

// modulePath returns the module path in the application's go.mod, or
// "app" when there is none.
func (c *makeFactoryCommand) modulePath() string {
	b, err := os.ReadFile(c.app.BasePath("go.mod"))
	if err != nil {
		return "app"
	}
	for line := range strings.Lines(string(b)) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}
	return "app"
}
