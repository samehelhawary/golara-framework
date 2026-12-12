package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
	"github.com/samehelhawary/golara-framework/internal/gen/katana/convert"
)

const bladeSuffix = ".blade.php"

func newKatanaConvertCmd() *cobra.Command {
	var force, dryRun bool
	cmd := &cobra.Command{
		Use:   "katana:convert [dir]",
		Short: "Convert Blade templates (*.blade.php) to Katana (*.katana.html)",
		Long: "katana:convert writes a .katana.html next to every .blade.php under dir (" + defaultViewsDir +
			" by default), rewriting PHP expressions as Go ($user->name becomes user.Name, 'x' becomes \"x\", " +
			". becomes +, @php becomes @go…), and lists what needs review: static calls, closures, " +
			"PHP arrays, helpers such as __() or route(). Existing .katana.html files are kept unless " +
			"--force; --dry-run writes nothing. Check the result with golara gen views and go build.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := defaultViewsDir
			if len(args) == 1 {
				dir = args[0]
			}
			out := cmd.OutOrStdout()
			var files, written, skipped, notes int
			err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() || !strings.HasSuffix(d.Name(), bladeSuffix) {
					return nil
				}
				files++
				src, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				res, ns := convert.Convert(string(src))
				for _, n := range ns {
					fmt.Fprintf(out, "%s:%d: %s\n", filepath.ToSlash(path), n.Line, n.Msg)
				}
				notes += len(ns)
				target := strings.TrimSuffix(path, bladeSuffix) + compiler.Suffix
				if dryRun {
					return nil
				}
				if _, err := os.Stat(target); err == nil && !force {
					fmt.Fprintf(out, "%s exists; kept (use --force to overwrite)\n", filepath.ToSlash(target))
					skipped++
					return nil
				} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
					return err
				}
				if err := os.WriteFile(target, []byte(res), 0o600); err != nil {
					return err
				}
				written++
				return nil
			})
			if err != nil {
				return err
			}
			if files == 0 {
				fmt.Fprintf(out, "no Blade templates in %s\n", dir)
				return nil
			}
			fmt.Fprintf(out, "converted %d templates (%d written, %d kept); %d places to review\n", files, written, skipped, notes)
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "overwrite existing .katana.html files")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "list what needs review without writing files")
	return cmd
}
