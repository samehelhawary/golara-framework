package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/samehelhawary/golara-framework/cmd/golara/internal/dock"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/console"
)

// exitError carries the exit code of a command golara ran, whose output
// already says what went wrong.
type exitError struct{ code int }

func (e exitError) Error() string { return "exit status " + strconv.Itoa(e.code) }

func newDockCmds() []*cobra.Command {
	var with string
	var force bool
	install := &cobra.Command{
		Use:   "dock:install",
		Short: "Write a Docker development environment (compose.yaml) into the application",
		Long: "dock:install writes compose.yaml and docker/dev/Dockerfile into the application: a " +
			"container with Go and the golara tool that serves the application with golara serve " +
			"--watch, and the services named by --with (" + strings.Join(dock.Names(), ", ") + "). " +
			"It points .env and .env.example at the services. Then run golara dock up -d.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			wd, err := os.Getwd()
			if err != nil {
				return err
			}
			r, err := dock.Install(dock.Options{Dir: moduleRoot(wd), Services: dock.SplitList(with), Force: force})
			if err != nil {
				return err
			}
			dockReport(cmd.OutOrStdout(), r)
			fmt.Fprintln(cmd.OutOrStdout(), "\n  golara dock up -d        start it (the first start builds the image)")
			fmt.Fprintln(cmd.OutOrStdout(), "  golara dock app migrate  run the migrations in the container")
			fmt.Fprintln(cmd.OutOrStdout())
			return nil
		},
	}
	install.Flags().StringVar(&with, "with", strings.Join(dock.DefaultServices, ","),
		"the services, comma separated: "+strings.Join(dock.Names(), ", ")+" (\"\" for none: SQLite)")
	install.Flags().BoolVar(&force, "force", false, "overwrite an existing compose.yaml and Dockerfile")

	add := &cobra.Command{
		Use:   "dock:add <service>...",
		Short: "Add services to the Docker development environment",
		Long: "dock:add adds services (" + strings.Join(dock.Names(), ", ") + ") to the compose.yaml " +
			"dock:install wrote and points .env and .env.example at them. Run golara dock up -d again to start them.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			wd, err := os.Getwd()
			if err != nil {
				return err
			}
			var names []string
			for _, a := range args {
				names = append(names, dock.SplitList(a)...)
			}
			r, err := dock.Add(moduleRoot(wd), names)
			if err != nil {
				return err
			}
			dockReport(cmd.OutOrStdout(), r)
			fmt.Fprintln(cmd.OutOrStdout())
			return nil
		},
	}

	run := &cobra.Command{
		Use:   "dock <command> [arguments]",
		Short: "Run the application, its tests and console commands in the Docker development environment",
		Long:  dock.Usage,
		// Every argument goes to the command, flags included.
		DisableFlagParsing: true,
		SilenceUsage:       true,
		SilenceErrors:      true,
		RunE: func(cmd *cobra.Command, args []string) error {
			err := runDock(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr(), args)
			var ee exitError
			if err != nil && !errors.As(err, &ee) {
				fmt.Fprintln(cmd.ErrOrStderr(), "Error:", err)
			}
			return err
		},
	}
	return []*cobra.Command{install, add, run}
}

func dockReport(out io.Writer, r dock.Result) {
	for _, f := range r.Files {
		fmt.Fprintf(out, "  wrote %s\n", f)
	}
	if len(r.Env) > 0 {
		fmt.Fprintf(out, "  .env: set %s\n", strings.Join(r.Env, ", "))
	}
	if len(r.EnvExample) > 0 {
		fmt.Fprintln(out, "  .env.example: set the same values, for a clone of the repository")
	}
	for _, s := range r.Services {
		if s.Note != "" {
			fmt.Fprintf(out, "  %s\n", s.Note)
		}
	}
	for _, w := range r.Warnings {
		fmt.Fprintf(out, "  WARN  %s\n", w)
	}
}

// dockExec runs the docker tool; tests replace it.
var dockExec = func(ctx context.Context, dir string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	bin, err := exec.LookPath("docker")
	if err != nil {
		return errors.New("the docker tool is not on PATH: install Docker (with Compose v2) first")
	}
	c := exec.CommandContext(ctx, bin, args...) //nolint:gosec // the user's own docker command line
	c.Dir = dir
	c.Stdin, c.Stdout, c.Stderr = stdin, stdout, stderr
	c.Env = dockEnv(os.Environ())
	err = c.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return exitError{ee.ExitCode()}
	}
	return err
}

// dockEnv passes the user's ids to the image build, so files the
// container writes into the application are the user's on Linux.
func dockEnv(environ []string) []string {
	uid, gid := os.Getuid(), os.Getgid()
	if uid < 0 { // Windows: Docker Desktop maps ownership itself
		return environ
	}
	has := func(k string) bool {
		for _, e := range environ {
			if strings.HasPrefix(e, k+"=") {
				return true
			}
		}
		return false
	}
	if !has("DOCK_UID") {
		environ = append(environ, "DOCK_UID="+strconv.Itoa(uid))
	}
	if !has("DOCK_GID") {
		environ = append(environ, "DOCK_GID="+strconv.Itoa(gid))
	}
	return environ
}

// isTerminal reports whether r is a terminal; tests replace it.
var isTerminal = func(r io.Reader) bool { return console.IsTerminal(r) }

func runDock(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, args []string) error {
	wd, err := os.Getwd()
	if err != nil {
		return err
	}
	dir := moduleRoot(wd)
	c := dock.Route(args, isTerminal(stdin))
	switch {
	case c.Help:
		fmt.Fprint(stdout, dock.Usage)
		return nil
	case c.Open:
		return openBrowser(appURL(dir))
	}
	if _, err := os.Stat(filepath.Join(dir, dock.ComposeFile)); err != nil {
		return fmt.Errorf("no %s in %s: run golara dock:install first", dock.ComposeFile, dir)
	}
	if len(args) > 0 && args[0] == "build" {
		// The image installs the golara tool of GOLARA_VERSION: follow an
		// upgrade of the framework in go.mod.
		from, to, err := dock.SyncVersion(dir)
		if err != nil {
			return err
		}
		if from != "" {
			fmt.Fprintf(stderr, "%s: GOLARA_VERSION %s -> %s, the framework version in go.mod\n", dock.ComposeFile, from, to)
		}
	}
	if c.Exec != "" {
		var ps strings.Builder
		if err := dockExec(ctx, dir, []string{"compose", "ps", "--status", "running", "-q", c.Exec}, nil, &ps, io.Discard); err != nil || strings.TrimSpace(ps.String()) == "" {
			return fmt.Errorf("the %s service is not running: start it with golara dock up -d", c.Exec)
		}
	}
	return dockExec(ctx, dir, c.Args, stdin, stdout, stderr)
}

// appURL is the application's address on the host.
func appURL(dir string) string {
	e, err := env.Load(env.Options{Dir: dir})
	port := "8000"
	if err == nil {
		port = e.String("APP_PORT", port)
	}
	return "http://localhost:" + port
}

// openBrowser opens url; tests replace it.
var openBrowser = func(url string) error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		c = exec.Command("open", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	return c.Start()
}
