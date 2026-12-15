package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/samehelhawary/golara-framework/cmd/golara/internal/starter"
)

func newAuthInstallCmd() *cobra.Command {
	var force, dark, noBuild, noAgents, social bool
	cmd := &cobra.Command{
		Use:   "auth:install [stack]",
		Short: "Add the authentication scaffolding of golara new --auth to the application",
		Long: "auth:install adds what golara new --auth writes to an existing application: " +
			"registration, login, password reset, email verification, password confirmation and " +
			"profile pages, with their controllers, form requests, views, routes and tests; in an " +
			"API-only application the api stack's JSON endpoints and API tokens instead. The " +
			"User model, migrations and configuration of every application already support them. " +
			"Files that already have the right contents are left alone, and routes/web.go is " +
			"replaced while it is still the starter's own; any other file that exists with other " +
			"contents stops the command before it writes anything, unless --force overwrites it. " +
			"Then the views are compiled and, for a stack with frontend assets, npm install and " +
			"npm run build run.\n\nStacks: " + stackList() + ".\n\nWithout a stack it asks which " +
			"one to install, and whether to keep dark mode; on a terminal only.",
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: starter.StackNames(),
		RunE: func(cmd *cobra.Command, args []string) error {
			wd, err := os.Getwd()
			if err != nil {
				return err
			}
			dir := moduleRoot(wd)
			out := cmd.OutOrStdout()
			api := starter.IsAPIApp(dir)
			stack := ""
			if len(args) == 1 {
				stack = args[0]
			}
			in := cmd.InOrStdin()
			c, err := chooseStack(in, out, isTerminal(in), stacksFor(api), stack, dark, cmd.Flags().Changed("dark"), "")
			if err != nil {
				return err
			}
			r, err := starter.InstallAuth(starter.AuthOptions{Dir: dir, Stack: c.Stack, Dark: c.Dark, Force: force, NoAgents: noAgents, Social: social})
			if errors.Is(err, starter.ErrAuthConflict) {
				fmt.Fprintln(out, "\n   ERROR  These files exist with other contents:")
				for _, f := range r.Conflicts {
					fmt.Fprintf(out, "  %s\n", f)
				}
				fmt.Fprintln(out, "\n  Merge them by hand, or run golara auth:install --force to overwrite them.")
				if slices.ContainsFunc(r.Conflicts, isAgentFile) {
					fmt.Fprintln(out, "  --no-agents leaves AGENTS.md, CLAUDE.md and .agents/ as they are.")
				}
				fmt.Fprintln(out)
				return errors.New("auth:install: nothing was written")
			}
			if err != nil {
				return err
			}
			verbs := map[string]string{}
			for _, f := range r.Replaced {
				verbs[f] = "replaced"
			}
			for _, f := range r.Updated {
				verbs[f] = "updated"
			}
			fmt.Fprintf(out, "\n   INFO  Authentication scaffolding (%s) installed in [%s].\n\n", r.Stack.Name, dir)
			for _, f := range r.Written {
				verb := "created"
				if v, ok := verbs[f]; ok {
					verb = v
				}
				fmt.Fprintf(out, "  %-8s %s\n", verb, f)
			}
			for _, f := range r.Removed {
				fmt.Fprintf(out, "  %-8s %s\n", "removed", f)
			}
			if n := len(r.Unchanged); n > 0 {
				fmt.Fprintf(out, "  %d files were already up to date\n", n)
			}
			if r.Stack.API || social {
				// go.mod requires the API tokens or social module now.
				if err := tidy(out, dir); err != nil {
					return err
				}
			}
			if r.Stack.Node && !noBuild {
				if err := buildAssets(out, dir); err != nil {
					return err
				}
			}
			fmt.Fprintln(out)
			if _, err := os.Stat(filepath.Join(dir, "compose.yaml")); err == nil {
				fmt.Fprintln(out, "  golara dock test       run the new tests")
			} else {
				fmt.Fprintln(out, "  go test ./...          run the new tests")
			}
			fmt.Fprintln(out, "  go run ./cmd/app migrate (or: golara dock app migrate)")
			if r.Stack.API {
				fmt.Fprintln(out, "  POST /api/register or /api/login for a token; mail links lead to FRONTEND_URL.")
			} else {
				fmt.Fprintln(out, "  Register at /register; in development, mail goes to MAIL_MAILER (log by default).")
			}
			if social {
				fmt.Fprintln(out, "  Social sign-in: set GITHUB_CLIENT_ID and GITHUB_CLIENT_SECRET (or GOOGLE_...) in .env;")
				fmt.Fprintln(out, "  the callback URL to register is APP_URL/auth/github/callback.")
			}
			fmt.Fprintln(out)
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "overwrite files that exist with other contents")
	cmd.Flags().BoolVar(&dark, "dark", false, "keep the dark mode classes of the stack")
	cmd.Flags().BoolVar(&noBuild, "no-build", false, "do not run npm install and npm run build")
	cmd.Flags().BoolVar(&noAgents, "no-agents", false, "leave AGENTS.md, CLAUDE.md and the agent skills as they are")
	cmd.Flags().BoolVar(&social, "social", false, "add sign-in with GitHub, Google and other services (contrib/social)")
	return cmd
}

// stackList describes the stacks for help texts.
func stackList() string {
	parts := make([]string, len(starter.Stacks))
	for i, s := range starter.Stacks {
		parts[i] = s.Name + " (" + s.Description + ")"
	}
	return strings.Join(parts, ", ")
}

// isAgentFile reports whether name is one of the files for coding agents.
func isAgentFile(name string) bool {
	return name == "AGENTS.md" || name == "CLAUDE.md" || strings.HasPrefix(name, ".agents/")
}
