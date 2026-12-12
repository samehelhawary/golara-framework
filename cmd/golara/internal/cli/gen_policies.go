package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	gen "github.com/samehelhawary/golara-framework/internal/gen/gate"
)

func newGenPoliciesCmd() *cobra.Command {
	var (
		output string
		check  bool
	)
	cmd := &cobra.Command{
		Use:   "policies [dir]",
		Short: "Generate the ability dispatch of authorization policies",
		Long: "policies finds the exported types named *Policy in the package in dir (" + gen.DefaultDir + " by default) " +
			"and writes " + gen.DefaultOutput + " with their gate.PolicyHandler methods, a switch from each " +
			"ability to its method, and RegisterPolicies(g *gate.Gate), which registers every policy for its " +
			"model type. Call it from a service provider. With --check it changes nothing and fails when the " +
			"generated file is out of date.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := gen.DefaultDir
			if len(args) == 1 {
				dir = args[0]
			}
			res, err := gen.Generate(gen.Options{Dir: dir, Output: output})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if check {
				if err := gen.Check(res); err != nil {
					return err
				}
				fmt.Fprintf(out, "%d policies in %s are up to date\n", len(res.Policies), dir)
				return nil
			}
			if _, err := gen.Write(res); err != nil {
				return err
			}
			if len(res.Policies) == 0 {
				fmt.Fprintf(out, "no policies in %s\n", dir)
				return nil
			}
			for _, p := range res.Policies {
				var abilities []string
				for _, m := range p.Methods {
					abilities = append(abilities, m.Abilities[0])
				}
				model := p.Model
				if model == "" {
					model = "no model"
				}
				fmt.Fprintf(out, "%s (%s): %s\n", p.Type, model, strings.Join(abilities, ", "))
			}
			fmt.Fprintf(out, "wrote %s (%d policies)\n", res.Path, len(res.Policies))
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "output file name (default "+gen.DefaultOutput+")")
	cmd.Flags().BoolVar(&check, "check", false, "fail when the generated file is out of date instead of writing it")
	return cmd
}
