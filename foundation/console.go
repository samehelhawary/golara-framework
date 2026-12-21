package foundation

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/console/tinker"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/foundation/maintenance"
	"github.com/samehelhawary/golara-framework/internal/scaffold"
)

// defaultShutdownTimeout is the graceful shutdown bound when
// Builder.WithShutdownTimeout is not set.
const defaultShutdownTimeout = 10 * time.Second

// WithCommands registers console commands, in addition to the framework
// commands (about, down, up, key:generate, storage:link, config:show, env).
func (b *Builder) WithCommands(cmds ...console.Command) *Builder {
	b.commands = append(b.commands, cmds...)
	return b
}

// RunConsole is the console entry point, the equivalent of the source
// framework's artisan script. It reads --env from args before booting,
// creates the application in console mode, runs the command, shuts the
// application down and returns the exit code:
//
//	func main() { os.Exit(app.Builder().RunConsole(os.Args[1:])) }
func (b *Builder) RunConsole(args []string) int {
	return b.runConsole(context.Background(), args, os.Stdin, os.Stdout, os.Stderr)
}

func (b *Builder) runConsole(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if name, ok := envOption(args); ok {
		b.WithEnvironment(name)
	}
	b.inConsole()
	app, err := b.CreateContext(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	code := app.RunWith(ctx, args, stdin, stdout, stderr)

	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), app.shutdownTimeout)
	defer cancel()
	if err := app.Shutdown(sctx); err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		if code == 0 {
			code = 1
		}
	}
	return code
}

// envOption returns the value of --env=name or --env name, the way the
// source framework reads it before the application boots. Arguments after
// "--" are not options.
func envOption(args []string) (string, bool) {
	for i, a := range args {
		switch {
		case a == "--":
			return "", false
		case a == "--env" && i+1 < len(args):
			return args[i+1], true
		case strings.HasPrefix(a, "--env="):
			return strings.TrimPrefix(a, "--env="), true
		}
	}
	return "", false
}

// Console returns the console application, built on first use. It holds the
// framework commands and the commands given to Builder.WithCommands.
func (a *App) Console() *console.Application {
	a.consoleOnce.Do(func() {
		name := config.Get[string](a.config, "app.name")
		if name == "" {
			name = "Golara"
		}
		c := console.New(name, FrameworkVersion())
		c.SetBasePath(a.BasePath())
		c.SetMutex(newIsolationMutex(a))
		if err := c.Register(frameworkCommands(a)...); err != nil {
			panic(err) // the framework signatures are constant
		}
		a.consoleErr = c.Register(a.commands...)
		if a.events != nil {
			c.SetEvents(a.events)
			if err := events.DispatchTo(context.Background(), a.events, console.ArtisanStarting{Artisan: c}); err != nil && a.consoleErr == nil {
				a.consoleErr = err
			}
		}
		a.consoleApp = c
	})
	return a.consoleApp
}

// Run runs a console command line (without the program name) against the
// process's standard streams and returns the exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	return a.RunWith(ctx, args, os.Stdin, os.Stdout, os.Stderr)
}

// RunWith is Run with explicit streams.
func (a *App) RunWith(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	c := a.Console()
	if a.consoleErr != nil {
		fmt.Fprintf(stderr, "%v\n", a.consoleErr)
		return 1
	}
	ctx, d := a.withDeferred(WithApp(ctx, a))
	code := c.Run(ctx, args, stdin, stdout, stderr)
	// Work deferred by the command (see Defer) runs now that it returned.
	a.flush(d, code != 0)
	return code
}

// MaintenanceMode returns the maintenance mode driver selected by the
// app.maintenance.driver configuration: "file" (the default), "array" or
// "cache" (with app.maintenance.store).
func (a *App) MaintenanceMode() maintenance.Mode { return a.maintenance }

// IsDownForMaintenance reports whether the application is in maintenance
// mode. Errors reading the state count as "not down".
func (a *App) IsDownForMaintenance() bool {
	if a.maintenance == nil {
		return false
	}
	ok, err := a.maintenance.Active(context.Background())
	return err == nil && ok
}

func (b *Builder) bootMaintenance(a *App) error {
	m := maintenance.NewManager(a.StoragePath(), func() string {
		return config.Get[string](a.config, "app.maintenance.driver")
	})
	a.extendMaintenance(m)
	mode, err := m.Driver()
	if err != nil {
		return fmt.Errorf("foundation: maintenance mode: %w", err)
	}
	a.maintenance = mode
	return nil
}

// scaffoldTarget is where the make:* generators write: the application's
// base, database and resources paths.
func (a *App) scaffoldTarget() scaffold.Target {
	return scaffold.Target{Base: a.BasePath(), Database: a.DatabasePath(), Resources: a.ResourcePath(), Now: a.migrationNow}
}

// migrationNow dates new migrations: the application clock, in
// app.timezone, as the source framework names them with date() in the
// application's timezone. Without a clock, UTC.
func (a *App) migrationNow() time.Time {
	if a != nil && a.clock != nil {
		return a.clock.Now()
	}
	return time.Now().UTC()
}

func frameworkCommands(a *App) []console.Command {
	cmds := []console.Command{
		&aboutCommand{app: a},
		&downCommand{app: a},
		&upCommand{app: a},
		&keyGenerateCommand{app: a},
		&storageLinkCommand{app: a},
		&configShowCommand{app: a},
		&envCommand{app: a},
		&routeListCommand{app: a},
		tinker.Command(a),
	}
	cmds = append(cmds, &makeSessionTableCommand{app: a})
	cmds = append(cmds, migrateCommands(a)...)
	cmds = append(cmds, modelCommands(a)...)
	cmds = append(cmds, scaffold.Commands(a.scaffoldTarget)...)
	cmds = append(cmds, queueCommands(a)...)
	cmds = append(cmds, queueTableCommands(a)...)
	cmds = append(cmds, queueSignalCommands(a)...)
	cmds = append(cmds, failedQueueCommands(a)...)
	cmds = append(cmds, batchQueueCommands(a)...)
	cmds = append(cmds, scheduleCommands(a)...)
	cmds = append(cmds, cacheCommands(a)...)
	cmds = append(cmds, authCommands(a)...)
	cmds = append(cmds, notificationCommands(a)...)
	cmds = append(cmds, featureCommands(a)...)
	cmds = append(cmds, bridgeCommands(a)...)
	cmds = append(cmds, workflowCommands(a)...)
	return append(cmds, seedCommands(a)...)
}
