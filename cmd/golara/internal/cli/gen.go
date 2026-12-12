package cli

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	gen "github.com/samehelhawary/golara-framework/internal/gen/validation"
)

func newGenCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gen",
		Short: "Generate code",
	}
	cmd.AddCommand(newGenRulesCmd(), newGenModelsCmd(), newGenViewsCmd(), newGenEventsCmd(), newGenPoliciesCmd(), newGenSchemasCmd(), newGenDICmd())
	return cmd
}

func newGenRulesCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "rules [dir]",
		Short: "Generate form request Rules methods from validate struct tags",
		Long: "rules reads the Go package in dir (the current directory by default) and writes " +
			gen.DefaultOutput + " with a Rules() validation.RuleList and a DecodeValidated method " +
			"for each struct type with validate or each tags.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			types, err := gen.Generate(dir, gen.Options{Output: output})
			if err != nil {
				return err
			}
			name := output
			if name == "" {
				name = gen.DefaultOutput
			}
			if len(types) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "no tagged types in %s\n", dir)
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "wrote %s (%d types)\n", filepath.Join(dir, name), len(types))
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "output file name (default "+gen.DefaultOutput+")")
	return cmd
}
