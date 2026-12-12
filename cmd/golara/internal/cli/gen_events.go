package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	gen "github.com/samehelhawary/golara-framework/internal/gen/events"
)

func newGenEventsCmd() *cobra.Command {
	var (
		output string
		check  bool
	)
	cmd := &cobra.Command{
		Use:   "events [dir]",
		Short: "Discover event listeners and generate their registration",
		Long: "events finds the exported types of the package in dir (" + gen.DefaultDir + " by default) " +
			"with a method Handle(ctx context.Context, e E) error and writes " + gen.DefaultOutput +
			" with RegisterListeners(d *events.Dispatcher), which registers each as a listener of E. " +
			"Call it from a service provider. With --check it changes nothing and fails when the " +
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
				fmt.Fprintf(out, "%d listeners in %s are up to date\n", len(res.Listeners), dir)
				return nil
			}
			if _, err := gen.Write(res); err != nil {
				return err
			}
			if len(res.Listeners) == 0 {
				fmt.Fprintf(out, "no listeners in %s\n", dir)
				return nil
			}
			for _, l := range res.Listeners {
				fmt.Fprintf(out, "%s listens for %s\n", l.Type, l.Event)
			}
			fmt.Fprintf(out, "wrote %s (%d listeners)\n", res.Path, len(res.Listeners))
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "output file name (default "+gen.DefaultOutput+")")
	cmd.Flags().BoolVar(&check, "check", false, "fail when the generated file is out of date instead of writing it")
	return cmd
}
