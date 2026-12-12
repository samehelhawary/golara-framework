package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	gen "github.com/samehelhawary/golara-framework/internal/gen/jsonschema"
)

func newGenSchemasCmd() *cobra.Command {
	var (
		output string
		check  bool
	)
	cmd := &cobra.Command{
		Use:   "schemas [dir]",
		Short: "Generate the JSON Schemas of structs marked //golara:schema",
		Long: "schemas finds the structs marked //golara:schema in the package in dir (the current directory " +
			"by default) and writes " + gen.DefaultOutput + " with their JSON Schemas, registered for " +
			"jsonschema.FromStruct[T](). Fields map by type and json tag; the jsonschema tag adds keywords " +
			"(required, optional, nullable, unique, min=, max=, multipleOf=, pattern=, format=, enum=a|b, " +
			"title=, description=). With --check it changes nothing and fails when the generated file is out " +
			"of date.",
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
				fmt.Fprintf(out, "%d schemas in %s are up to date\n", len(res.Types), dir)
				return nil
			}
			if _, err := gen.Write(res); err != nil {
				return err
			}
			if len(res.Types) == 0 {
				fmt.Fprintf(out, "no //golara:schema structs in %s\n", dir)
				return nil
			}
			fmt.Fprintf(out, "wrote %s (%s)\n", res.Path, strings.Join(res.Types, ", "))
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "output file name (default "+gen.DefaultOutput+")")
	cmd.Flags().BoolVar(&check, "check", false, "fail when the generated file is out of date instead of writing it")
	return cmd
}
