package cli

import (
	"encoding/json"
	"errors"

	"github.com/spf13/cobra"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
)

func newLspCmd() *cobra.Command {
	var listDirectives bool
	cmd := &cobra.Command{
		Use:   "lsp",
		Short: "Editor support for Katana templates",
		Long: "lsp serves editors. With --directives it prints the Katana directive table as JSON: " +
			"each directive's name, kind (inline, block, branch or end), arguments (none, optional " +
			"or required), and for a block the directives that close it and its branches. The " +
			"Golara editor extension builds its grammar and completion from it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !listDirectives {
				return errors.New("lsp: the language server is not available yet; use --directives")
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(compiler.Directives())
		},
	}
	cmd.Flags().BoolVar(&listDirectives, "directives", false, "print the Katana directive table as JSON")
	return cmd
}
