package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/samehelhawary/golara-framework/cmd/golara/internal/dock"
	"github.com/samehelhawary/golara-framework/cmd/golara/internal/starter"
)

// newOptions are the flags of golara new.
type newOptions struct {
	starter.Options
	noTidy  bool
	noBuild bool
	dock    string
}

func newNewCmd() *cobra.Command {
	var o newOptions
	cmd := &cobra.Command{
		Use:   "new <name>",
		Short: "Create a new Golara application",
		Long: "new writes a new application into the directory <name>: the source framework's " +
			"application skeleton, with a welcome page, the User model, migrations for the users, " +
			"sessions, cache and jobs tables, a factory, a seeder and example tests. --api makes an " +
			"API-only application; --auth adds registration, login, password reset, email " +
			"verification, password confirmation and profile pages with their tests, built with " +
			"a stack (" + strings.Join(starter.StackNames(), ", ") + "): --auth alone asks which, " +
			"or uses " + starter.DefaultStack + " without a terminal. The api stack makes an " +
			"API-only application with token authentication, and is what --api --auth means. " +
			"--social adds sign-in with GitHub, Google, Microsoft or OpenID Connect to a stack with pages. " +
			"new then generates the model " +
			"and view code, runs go mod tidy and, for a stack with frontend assets, npm install " +
			"and npm run build.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.Dir = args[0]
			o.Version = currentInfo().Version
			if o.AuthStack != "" {
				offered, fallback := starter.Stacks, starter.DefaultStack
				if o.API {
					offered, fallback = stacksFor(true), starter.APIStack
				}
				in := cmd.InOrStdin()
				c, err := chooseStack(in, cmd.OutOrStdout(), isTerminal(in), offered, o.AuthStack, o.Dark,
					cmd.Flags().Changed("dark"), fallback)
				if err != nil {
					return err
				}
				o.AuthStack, o.Dark = c.Stack, c.Dark
			}
			if s, err := starter.LookupStack(o.AuthStack); err == nil && s.API {
				o.API = true
			}
			return runNew(cmd.OutOrStdout(), o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.Module, "module", "", "the module path (default: the name in kebab case)")
	f.StringVar(&o.Name, "app-name", "", "the application name, APP_NAME (default: the directory name)")
	f.BoolVar(&o.API, "api", false, "create an API-only application (no views, sessions or CSRF)")
	f.StringVar(&o.AuthStack, "auth", "", "add the authentication scaffolding built with a stack: "+
		strings.Join(starter.StackNames(), ", ")+" (--auth alone asks)")
	f.Lookup("auth").NoOptDefVal = askStack
	f.BoolVar(&o.Dark, "dark", false, "keep the dark mode classes of the auth stack")
	f.BoolVar(&o.noBuild, "no-build", false, "do not run npm install and npm run build for the auth stack")
	f.StringVar(&o.Framework, "framework", "", "a local framework checkout to use instead of the published module (a go.mod replace)")
	f.BoolVar(&o.Force, "force", false, "write into the directory even if it is not empty")
	f.BoolVar(&o.noTidy, "no-tidy", false, "do not run go mod tidy")
	f.BoolVar(&o.NoAgents, "no-agents", false, "leave out AGENTS.md, CLAUDE.md and the skills for coding agents")
	f.BoolVar(&o.Social, "social", false, "with --auth: add sign-in with GitHub, Google and other services (contrib/social)")
	f.StringVar(&o.dock, "dock", "", "add the Docker development environment with these services (golara dock:install --with); "+
		"--dock alone installs "+strings.Join(dock.DefaultServices, ","))
	f.Lookup("dock").NoOptDefVal = strings.Join(dock.DefaultServices, ",")
	return cmd
}

func runNew(out io.Writer, o newOptions) error {
	files, err := starter.New(o.Options)
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(o.Dir)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "\n   INFO  Creating a \"%s\" application in [%s].\n\n", kind(o.Options), dir)
	fmt.Fprintf(out, "  %d files written\n", len(files))
	if !o.noTidy {
		if err := tidy(out, dir); err != nil {
			return err
		}
	}
	if o.dock != "" {
		r, err := dock.Install(dock.Options{Dir: dir, Services: dock.SplitList(o.dock), Force: o.Force})
		if err != nil {
			return err
		}
		dockReport(out, r)
		o.Dock = true
	}
	if isNodeStack(o.AuthStack) && !o.noBuild {
		if err := buildAssets(out, dir); err != nil {
			return err
		}
	}
	starter.Summary(out, dir, o.Options)
	return nil
}

func kind(o starter.Options) string {
	switch {
	case o.API:
		return "api"
	case o.AuthStack != "":
		return "web + auth (" + o.AuthStack + ")"
	}
	return "web"
}

// lookGo finds the go tool; tests replace it.
var lookGo = func() (string, error) { return exec.LookPath("go") }

// tidy runs go mod tidy in dir when the go tool is installed.
func tidy(out io.Writer, dir string) error {
	goBin, err := lookGo()
	if err != nil {
		fmt.Fprintln(out, "  go is not on PATH: run \"go mod tidy\" in the application before building it")
		return nil
	}
	fmt.Fprintln(out, "  go mod tidy")
	cmd := exec.Command(goBin, "mod", "tidy") //nolint:gosec // the go tool in the new application
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go mod tidy: %w\n%s", err, b)
	}
	return nil
}
