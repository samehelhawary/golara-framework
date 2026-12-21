package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/internal/scaffold"
)

// newMakeCmds returns the generators (make:* and stub:publish) as golara
// commands. They are the application's own console commands, run without
// booting the application: the base path is the directory of the nearest
// go.mod above the working directory, or --base-path=DIR (not --path,
// which make:migration and make:component take). Other arguments and
// options are passed through, so "golara make:controller PostController
// --resource" works as it does in the application binary.
func newMakeCmds() []*cobra.Command {
	gens := generators(appTarget)
	cmds := make([]*cobra.Command, 0, len(gens))
	for _, g := range gens {
		name := strings.Fields(g.Signature())[0]
		short := ""
		if d, ok := g.(console.Describer); ok {
			short = d.Description()
		}
		var aliases []string
		if a, ok := g.(console.Aliaser); ok {
			aliases = a.Aliases()
		}
		cmds = append(cmds, &cobra.Command{
			Use:                name + " [arguments] [options]",
			Short:              short,
			Aliases:            aliases,
			DisableFlagParsing: true,
			SilenceUsage:       true,
			SilenceErrors:      true,
			RunE: func(cmd *cobra.Command, args []string) error {
				return runGenerator(cmd, name, args)
			},
		})
	}
	return cmds
}

// generators are the commands golara runs for an application: the make:*
// generators with stub:publish, and the make:*-table commands, which the
// application binary has too (it reads the table names from its
// configuration; here --table gives a name that is not the default).
func generators(target func() scaffold.Target) []console.Command {
	return append(scaffold.Commands(target), scaffold.TableCommands(target)...)
}

// errGenerator is returned when a generator exits with a non-zero code; its
// output already says why.
var errGenerator = errors.New("generator failed")

// runGenerator runs one generator in a console application holding all of
// them, so a generator can call the others (make:model --all).
func runGenerator(cmd *cobra.Command, name string, args []string) error {
	target := appTarget
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case strings.HasPrefix(a, "--base-path="):
			base := strings.TrimPrefix(a, "--base-path=")
			target = func() scaffold.Target { return targetAt(base) }
		case a == "--base-path" && i+1 < len(args):
			base := args[i+1]
			target = func() scaffold.Target { return targetAt(base) }
			i++
		default:
			rest = append(rest, a)
		}
	}
	app := console.New("golara", currentInfo().Version)
	if err := app.Register(generators(target)...); err != nil {
		return err
	}
	code := app.Run(context.Background(), append([]string{name}, rest...), cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
	if code != 0 {
		return fmt.Errorf("%w: exit status %d", errGenerator, code)
	}
	return nil
}

// appTarget is the application in or above the working directory.
func appTarget() scaffold.Target {
	wd, err := os.Getwd()
	if err != nil {
		return targetAt(".")
	}
	return targetAt(moduleRoot(wd))
}

// targetAt is the application at base. New migrations are dated in its
// timezone, as the application's own make:migration dates them: the
// APP_TIMEZONE of the environment or of base/.env, else UTC.
func targetAt(base string) scaffold.Target {
	loc := appLocation(base)
	return scaffold.Target{Base: base, Now: func() time.Time { return time.Now().In(loc) }}
}

// appLocation is the timezone the application at base runs in.
func appLocation(base string) *time.Location {
	tz := os.Getenv("APP_TIMEZONE")
	if tz == "" {
		if b, err := os.ReadFile(filepath.Join(base, ".env")); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if v, ok := strings.CutPrefix(strings.TrimSpace(line), "APP_TIMEZONE="); ok {
					tz = strings.Trim(strings.TrimSpace(v), `"'`)
				}
			}
		}
	}
	if loc, err := time.LoadLocation(tz); err == nil && tz != "" {
		return loc
	}
	return time.UTC
}

// moduleRoot returns the nearest directory at or above dir with a go.mod,
// or dir itself.
func moduleRoot(dir string) string {
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return dir
		}
		d = parent
	}
}
