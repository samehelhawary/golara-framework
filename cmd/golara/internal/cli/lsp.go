package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
	"github.com/samehelhawary/golara-framework/internal/lsp"
)

func newLspCmd() *cobra.Command {
	var listDirectives, stdio bool
	cmd := &cobra.Command{
		Use:   "lsp",
		Short: "Run the language server for Katana templates",
		Long: "lsp is the language server editors start for Katana templates. It speaks the " +
			"Language Server Protocol on stdin and stdout: the compiler's errors while you type, " +
			"completion of directives, components, their props and view names, and hover " +
			"documentation. With --directives it prints the directive table as JSON instead: each " +
			"directive's name, kind (inline, block, branch or end), arguments (none, optional or " +
			"required), and for a block the directives that close it and its branches.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if listDirectives {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(compiler.Directives())
			}
			return lsp.NewServer(cmd.InOrStdin(), cmd.OutOrStdout()).Run(cmd.Context())
		},
	}
	cmd.Flags().BoolVar(&listDirectives, "directives", false, "print the Katana directive table as JSON")
	// Editors' language clients pass --stdio; stdio is the only transport.
	cmd.Flags().BoolVar(&stdio, "stdio", false, "talk on stdin and stdout (the default)")
	return cmd
}
