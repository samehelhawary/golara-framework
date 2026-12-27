// Package cli implements the golara command tree.
package cli

import (
	"errors"
	"io"
	"os"

	"github.com/spf13/cobra"
)

// NewRootCmd builds the golara command tree and writes output to out.
func NewRootCmd(out io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:           "golara",
		Short:         "Golara framework tool",
		Long:          "golara scaffolds, generates and runs Golara applications.",
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	root.SetOut(out)
	root.SetErr(out)
	root.AddCommand(newVersionCmd(), newNewCmd(), newGenCmd(), newServeCmd(), newKatanaConvertCmd(), newDocsCmd(), newLspCmd())
	root.AddCommand(newMakeCmds()...)
	root.AddCommand(newDockCmds()...)
	root.AddCommand(newAuthInstallCmd())
	return root
}

// Execute runs the CLI with the process arguments and returns the exit code.
func Execute() int {
	if err := NewRootCmd(os.Stdout).Execute(); err != nil {
		var ee exitError
		if errors.As(err, &ee) && ee.code > 0 {
			return ee.code
		}
		return 1
	}
	return 0
}
