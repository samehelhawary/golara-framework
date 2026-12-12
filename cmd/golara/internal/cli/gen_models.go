package cli

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	gen "github.com/samehelhawary/golara-framework/internal/gen/strata"
)

func newGenModelsCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "models [dir]",
		Short: "Generate Strata model metadata for //golara:model structs",
		Long: "models reads the Go package in dir (the current directory by default) and writes " +
			gen.DefaultOutput + " with the column constants and the registered strata.Meta " +
			"(scanning, values and options) of each struct marked //golara:model.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			models, err := gen.Generate(dir, gen.Options{Output: output})
			if err != nil {
				return err
			}
			name := output
			if name == "" {
				name = gen.DefaultOutput
			}
			if len(models) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "no models in %s\n", dir)
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "wrote %s (%d models)\n", filepath.Join(dir, name), len(models))
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "output file name (default "+gen.DefaultOutput+")")
	return cmd
}
