package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
)

// defaultViewsDir is where gen views looks without an argument.
const defaultViewsDir = "resources/views"

func newGenViewsCmd() *cobra.Command {
	var (
		pkg       string
		check     bool
		lines     bool
		namespace string
	)
	cmd := &cobra.Command{
		Use:   "views [dir]",
		Short: "Compile Katana templates (*.katana.html) into Go",
		Long: "views compiles every *.katana.html under dir (" + defaultViewsDir + " by default) into " +
			"one zz_<view>.katana.go file per template in dir, and removes generated files " +
			"whose template is gone. With --check it changes nothing and fails when the " +
			"generated files are out of date.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := defaultViewsDir
			if len(args) == 1 {
				dir = args[0]
			}
			files, err := compiler.Generate(compiler.Options{Dir: dir, Package: pkg, LineDirectives: lines, Namespace: namespace})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if check {
				if _, err := compiler.Stale(dir, files); err != nil {
					return err
				}
				fmt.Fprintf(out, "%d views in %s are up to date\n", len(files), dir)
				return nil
			}
			written, removed, err := compiler.WriteFiles(dir, files)
			if err != nil {
				return err
			}
			if len(files) == 0 && len(removed) == 0 {
				fmt.Fprintf(out, "no templates in %s\n", dir)
				return nil
			}
			fmt.Fprintf(out, "compiled %d views in %s (%d written", len(files), dir, len(written))
			if len(removed) > 0 {
				fmt.Fprintf(out, ", removed %s", strings.Join(removed, ", "))
			}
			fmt.Fprintln(out, ")")
			return nil
		},
	}
	cmd.Flags().StringVar(&pkg, "pkg", "", "package name of the generated code (default: the directory's package)")
	cmd.Flags().BoolVar(&check, "check", false, "fail when the generated files are out of date instead of writing them")
	cmd.Flags().BoolVar(&lines, "lines", true, "add /*line*/ directives so build errors and panics point at the templates (--lines=false to omit)")
	cmd.Flags().StringVar(&namespace, "namespace", "", "register the views as namespace::name (as pagination::tailwind)")
	return cmd
}
