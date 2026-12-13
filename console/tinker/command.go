package tinker

import (
	"context"
	"os"
	"path/filepath"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/katana/expr"
	"github.com/samehelhawary/golara-framework/routing"
)

// App is what the console needs from the application. *foundation.App
// implements it.
type App interface {
	Config() *config.Repository
	Environment() string
	IsEnvironment(patterns ...string) bool
	IsProduction() bool
	Version() string
	DB() *database.Manager
	Cache() *cache.Manager
	Router() *routing.Router
	StoragePath(sub ...string) string
}

// Option configures the command.
type Option func(*options)

type options struct {
	funcs []funcDoc
}

// WithFunc adds the function name, documented by doc (one line, such as
// "greet(name): a greeting") in :help. It replaces a console or template
// function of the same name.
func WithFunc(name string, fn expr.Func, doc string) Option {
	return func(o *options) { o.funcs = append(o.funcs, funcDoc{name: name, fn: fn, doc: doc}) }
}

// WithFuncs adds the functions of m, without documentation; see WithFunc.
func WithFuncs(m map[string]expr.Func) Option {
	return func(o *options) {
		for _, name := range sortedKeys(m) {
			o.funcs = append(o.funcs, funcDoc{name: name, fn: m[name]})
		}
	}
}

// Command returns the tinker command for app.
func Command(app App, opts ...Option) console.Command {
	c := &command{app: app}
	for _, o := range opts {
		o(&c.opts)
	}
	return c
}

type command struct {
	app  App
	opts options
}

func (*command) Signature() string {
	return "tinker" +
		" {--e|execute= : Evaluate an expression and exit}" +
		" {--database= : The database connection to use}" +
		" {--force : Force the command to run in production}"
}

func (*command) Description() string { return "Interact with your application" }

func (c *command) Handle(ctx context.Context, io *console.IO) error {
	stdin := io.Stdin()
	tty := console.IsTerminal(stdin)
	execute, hasExecute := io.Option("execute"), io.OptionGiven("execute")

	if c.app.IsProduction() && !io.OptionBool("force") {
		if !tty && !hasExecute {
			// The script is on standard input: there is no one to ask.
			io.Components().Error("The application is in production: pass --force to run a script")
			return console.Exit(1)
		}
		ok, err := console.ConfirmToProceed(io, true)
		if err != nil {
			return err
		}
		if !ok {
			return console.Exit(1)
		}
	}

	s := newSession(c.app, io.Output(), io.ErrorOutput(), c.opts.funcs)
	if name := io.Option("database"); name != "" {
		if _, err := s.connection(name); err != nil {
			s.printError(err)
			return console.Exit(1)
		}
		s.conn = name
	}
	if c.app.IsProduction() {
		io.Components().Warn("This console has full access to the production database")
	}

	if hasExecute {
		if !s.eval(ctx, execute) {
			return console.Exit(1)
		}
		return nil
	}

	cfg := loopConfig{interactive: tty}
	if tty {
		s.banner()
		if f := openHistory(c.app.StoragePath("framework", "tinker_history")); f != nil {
			defer func() { _ = f.Close() }()
			cfg.history = f
		}
	}
	if failed := s.run(ctx, stdin, cfg); failed > 0 && !tty {
		return console.Exit(1)
	}
	return nil
}

// openHistory opens the history file for appending, or returns nil.
func openHistory(path string) *os.File {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil
	}
	return f
}
