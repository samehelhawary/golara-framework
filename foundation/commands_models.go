package foundation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/support/str"
)

// modelCommands returns the Strata model commands (model:prune,
// make:observer).
func modelCommands(a *App) []console.Command {
	return []console.Command{
		&modelPruneCommand{app: a},
		&makeObserverCommand{app: a},
	}
}

// prunableModels lists the prunable models; tests replace it.
var prunableModels = strata.PrunableModels

type modelPruneCommand struct{ app *App }

func (*modelPruneCommand) Signature() string {
	return `model:prune
		{--model=* : Names of the models to be pruned}
		{--except=* : Names of the models to be excluded from pruning}
		{--chunk=1000 : The number of models to retrieve per chunk of models to be deleted}
		{--pretend : Display the number of prunable records found instead of deleting them}`
}

func (*modelPruneCommand) Description() string { return "Prune models that are no longer needed" }

func (c *modelPruneCommand) Handle(ctx context.Context, io *console.IO) error {
	only, except := io.OptionArray("model"), io.OptionArray("except")
	if len(only) > 0 && len(except) > 0 {
		return console.Fail("The --model and --except options cannot be combined.")
	}
	var models []strata.PrunableModel
	for _, m := range prunableModels() {
		if (len(only) == 0 || slices.Contains(only, m.Name)) && !slices.Contains(except, m.Name) {
			models = append(models, m)
		}
	}
	if len(models) == 0 {
		io.Components().Info("No prunable models found.")
		return nil
	}
	if io.OptionBool("pretend") {
		for _, m := range models {
			n, err := m.Count(ctx)
			if err != nil {
				return err
			}
			if n == 0 {
				io.Components().Info(fmt.Sprintf("No prunable [%s] records found.", m.Name))
			} else {
				io.Components().Info(fmt.Sprintf("%d [%s] records will be pruned.", n, m.Name))
			}
		}
		return nil
	}
	chunk, err := strconv.Atoi(io.Option("chunk"))
	if err != nil || chunk < 1 {
		return console.Fail("The chunk size must be a positive integer.")
	}
	var errs []string
	for _, m := range models {
		started := false
		total, err := m.Prune(ctx, chunk, func(total int64) {
			if !started {
				started = true
				io.NewLine()
				io.Components().Info(fmt.Sprintf("Pruning [%s] records.", m.Name))
			}
			io.Components().TwoColumnDetail(m.Name, fmt.Sprintf("%d records", total))
		})
		if err != nil {
			errs = append(errs, err.Error())
		}
		if total == 0 && err == nil {
			io.Components().Info(fmt.Sprintf("No prunable [%s] records found.", m.Name))
		}
	}
	if len(errs) > 0 {
		for _, e := range errs {
			io.Components().Error(e)
		}
		return console.Exit(1)
	}
	return nil
}

type makeObserverCommand struct{ app *App }

func (*makeObserverCommand) Signature() string {
	return `make:observer
		{name : The name of the observer}
		{--m|model= : The model that the observer applies to}
		{--f|force : Create the class even if the observer already exists}`
}

func (*makeObserverCommand) Description() string { return "Create a new observer class" }

// observerStub is the file make:observer --model writes; observerPlainStub
// the one without a model. stubs/observer.go.stub and
// stubs/observer.plain.go.stub in the base path replace them; {{ package }},
// {{ class }}, {{ model }} and {{ modelVariable }} are substituted.
const observerStub = `package {{ package }}

import (
	"context"
)

// {{ class }} observes {{ model }} models. Register it at boot with
// strata.Observe[{{ model }}]({{ class }}{}).
type {{ class }} struct{}

// Created handles the {{ model }} "created" event.
func ({{ class }}) Created(ctx context.Context, {{ modelVariable }} *{{ model }}) error {
	return nil
}

// Updated handles the {{ model }} "updated" event.
func ({{ class }}) Updated(ctx context.Context, {{ modelVariable }} *{{ model }}) error {
	return nil
}

// Deleted handles the {{ model }} "deleted" event.
func ({{ class }}) Deleted(ctx context.Context, {{ modelVariable }} *{{ model }}) error {
	return nil
}

// Restored handles the {{ model }} "restored" event.
func ({{ class }}) Restored(ctx context.Context, {{ modelVariable }} *{{ model }}) error {
	return nil
}

// ForceDeleted handles the {{ model }} "force deleted" event.
func ({{ class }}) ForceDeleted(ctx context.Context, {{ modelVariable }} *{{ model }}) error {
	return nil
}
`

const observerPlainStub = `package {{ package }}

// {{ class }} observes models. Add event methods such as
// Created(ctx context.Context, m *Model) error and register it at boot
// with strata.Observe.
type {{ class }} struct{}
`

func (c *makeObserverCommand) Handle(_ context.Context, io *console.IO) error {
	name := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(io.Argument("name")), ".go"), ".php")
	if goKeywords[name] {
		return console.Fail(`The name "%s" is reserved by Go.`, name)
	}
	if !goIdentRe.MatchString(name) {
		return console.Fail(`The name "%s" is not a valid Go type name.`, name)
	}
	model := strings.TrimSpace(io.Option("model"))
	if model != "" && !goIdentRe.MatchString(model) {
		return console.Fail(`The model "%s" is not a valid Go type name.`, model)
	}
	// Observers live next to the models, which the observer methods name
	// without a package qualifier.
	dir := c.app.BasePath("app", "models")
	path := filepath.Join(dir, str.Snake(name)+".go")
	if _, err := os.Stat(path); err == nil && !io.OptionBool("force") {
		io.Components().Error("Observer already exists.")
		return console.Exit(1)
	}
	stub, custom := observerPlainStub, "observer.plain.go.stub"
	if model != "" {
		stub, custom = observerStub, "observer.go.stub"
	}
	if b, err := os.ReadFile(c.app.BasePath("stubs", custom)); err == nil {
		stub = string(b)
	}
	variable := str.Camel(model)
	if goKeywords[variable] {
		variable = "m"
	}
	content := strings.NewReplacer(
		"{{ package }}", filepath.Base(dir), "{{ class }}", name,
		"{{ model }}", model, "{{ modelVariable }}", variable,
	).Replace(stub)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil { //nolint:gosec // generated source is meant to be readable
		return err
	}
	io.Components().Info("Observer [" + path + "] created successfully.")
	return nil
}
