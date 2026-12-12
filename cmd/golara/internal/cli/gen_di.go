package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	gen "github.com/samehelhawary/golara-framework/internal/gen/container"
)

func newGenDICmd() *cobra.Command {
	var (
		output string
		check  bool
	)
	cmd := &cobra.Command{
		Use:   "di [dir]",
		Short: "Generate container wiring for annotated constructors, structs and handlers",
		Long: "di reads the Go package in dir (the current directory by default) and writes " + gen.DefaultOutput +
			" with RegisterDI(c *container.Container) error, which registers every constructor and struct " +
			"marked //golara:inject, //golara:bind, //golara:singleton or //golara:scoped, and an MHandler() " +
			"method for each handler method M marked //golara:inject. Call RegisterDI from " +
			"Builder.WithBindings or a provider. With --check it changes nothing and fails when the " +
			"generated file is out of date.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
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
				fmt.Fprintf(out, "%d injectors in %s are up to date\n", len(res.Providers), dir)
				return nil
			}
			if _, err := gen.Write(res); err != nil {
				return err
			}
			if len(res.Providers) == 0 {
				fmt.Fprintf(out, "nothing to inject in %s\n", dir)
				return nil
			}
			for _, p := range res.Providers {
				if p.Kind == "handler" {
					fmt.Fprintf(out, "handler %sHandler\n", p.Name)
					continue
				}
				fmt.Fprintf(out, "%s %s → %s\n", p.Lifetime, p.Name, p.Type)
			}
			fmt.Fprintf(out, "wrote %s (%d injectors)\n", res.Path, len(res.Providers))
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "output file name (default "+gen.DefaultOutput+")")
	cmd.Flags().BoolVar(&check, "check", false, "fail when the generated file is out of date instead of writing it")
	return cmd
}
