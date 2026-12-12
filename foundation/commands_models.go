package foundation

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/strata"
)

// modelCommands returns the Strata model commands (model:prune).
func modelCommands(a *App) []console.Command {
	return []console.Command{
		&modelPruneCommand{app: a},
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
		total, err := m.Prune(ctx, strata.PruneOptions{Chunk: chunk, Progress: func(total int64) {
			if !started {
				started = true
				io.NewLine()
				io.Components().Info(fmt.Sprintf("Pruning [%s] records.", m.Name))
			}
			io.Components().TwoColumnDetail(m.Name, fmt.Sprintf("%d records", total))
		}})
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
