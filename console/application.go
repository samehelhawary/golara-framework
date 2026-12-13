package console

import (
	"bytes"
	"context"
	stderrors "errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/events"
)

// Application is a console application: a registry of commands plus the
// dispatcher that binds the command line, runs the command and maps its
// result to an exit code. It is the equivalent of the source framework's
// console Application (artisan).
type Application struct {
	name    string
	version string

	mu       sync.RWMutex
	commands map[string]*registered
	mutex    Mutex
	prompter Prompter
	basePath string
	events   *events.Dispatcher
}

type registered struct {
	cmd Command
	def Definition
}

// New returns an Application with the built-in list and help commands.
func New(name, version string) *Application {
	a := &Application{
		name:     name,
		version:  version,
		commands: map[string]*registered{},
		mutex:    &FileMutex{Dir: filepath.Join(os.TempDir(), "golara-console-locks")},
	}
	_ = a.Register(&listCommand{app: a}, &helpCommand{app: a})
	return a
}

// Name returns the application name.
func (a *Application) Name() string { return a.name }

// Version returns the application version.
func (a *Application) Version() string { return a.version }

// SetMutex sets the Mutex used by isolatable commands.
func (a *Application) SetMutex(m Mutex) { a.mutex = m }

// SetPrompter makes every command use p for prompts, for example a
// FakePrompter in tests. Commands run through Call are then interactive.
func (a *Application) SetPrompter(p Prompter) { a.prompter = p }

// SetBasePath sets the path that components strip from displayed paths,
// like the source's EnsureRelativePaths mutator.
func (a *Application) SetBasePath(p string) { a.basePath = p }

// Register adds commands. A command with the same name as an existing one
// replaces it. It returns an error when a signature cannot be parsed.
func (a *Application) Register(cmds ...Command) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range cmds {
		def, err := Parse(c.Signature())
		if err != nil {
			return fmt.Errorf("console: register %T: %w", c, err)
		}
		if _, ok := c.(Isolatable); ok {
			def.AddOption(Option{
				Name: "isolated", AcceptValue: true,
				Description: "Do not run the command if another instance of the command is already running",
			})
		}
		a.commands[def.Name] = &registered{cmd: c, def: def}
	}
	return nil
}

// Closure registers a command defined by a function and returns it, so it
// can be described: app.Closure("inspire", fn).Describe("Display a quote").
// It panics when the signature has no name.
func (a *Application) Closure(signature string, fn func(ctx context.Context, io *IO) error) *ClosureCommand {
	c := NewClosure(signature, fn)
	if err := a.Register(c); err != nil {
		panic(err)
	}
	return c
}

// Has reports whether a command (or alias) with the exact name exists.
func (a *Application) Has(name string) bool {
	_, err := a.find(name, false)
	return err == nil
}

// Find returns the command with the given name or alias. Like the source
// framework it also accepts unambiguous abbreviations such as "mi:st" for
// "migrate:status".
func (a *Application) Find(name string) (Command, error) {
	r, err := a.find(name, true)
	if err != nil {
		return nil, err
	}
	return r.cmd, nil
}

// CommandNotFoundError is returned when no command matches a name.
type CommandNotFoundError struct {
	Name         string
	Alternatives []string
}

func (e *CommandNotFoundError) Error() string {
	if len(e.Alternatives) > 1 {
		return fmt.Sprintf("Command %q is ambiguous (%s).", e.Name, strings.Join(e.Alternatives, ", "))
	}
	return fmt.Sprintf("Command %q is not defined.", e.Name)
}

func (a *Application) find(name string, abbreviations bool) (*registered, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if r, ok := a.commands[name]; ok {
		return r, nil
	}
	for _, r := range a.commands {
		if al, ok := r.cmd.(Aliaser); ok && slices.Contains(al.Aliases(), name) {
			return r, nil
		}
	}
	if !abbreviations || name == "" {
		return nil, &CommandNotFoundError{Name: name}
	}
	var matches []string
	parts := strings.Split(name, ":")
	for n := range a.commands {
		np := strings.Split(n, ":")
		if len(np) != len(parts) {
			continue
		}
		ok := true
		for i := range parts {
			if !strings.HasPrefix(np[i], parts[i]) {
				ok = false
				break
			}
		}
		if ok {
			matches = append(matches, n)
		}
	}
	slices.Sort(matches)
	if len(matches) == 1 {
		return a.commands[matches[0]], nil
	}
	return nil, &CommandNotFoundError{Name: name, Alternatives: matches}
}

// Commands returns the registered commands sorted by name.
func (a *Application) Commands() []Command {
	regs := a.sorted()
	out := make([]Command, len(regs))
	for i, r := range regs {
		out[i] = r.cmd
	}
	return out
}

func (a *Application) sorted() []*registered {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]*registered, 0, len(a.commands))
	for _, r := range a.commands {
		out = append(out, r)
	}
	slices.SortFunc(out, func(x, y *registered) int { return strings.Compare(x.def.Name, y.def.Name) })
	return out
}

// Definition returns the parsed definition of the named command.
func (a *Application) Definition(name string) (Definition, error) {
	r, err := a.find(name, true)
	if err != nil {
		return Definition{}, err
	}
	return r.def, nil
}

// Run runs the command line args (without the program name) and returns
// the exit code. Without a command it runs list. Global options (-q, -v,
// -n, --ansi, --no-ansi, -h, -V) are honoured everywhere.
func (a *Application) Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	out := NewOutput(stdout, detectDecoration(stdout), VerbosityNormal)
	errOut := NewOutput(stderr, detectDecoration(stderr), VerbosityNormal)
	if slices.Contains(args, "--ansi") {
		out.SetDecorated(true)
		errOut.SetDecorated(true)
	}
	if slices.Contains(args, "--no-ansi") {
		out.SetDecorated(false)
		errOut.SetDecorated(false)
	}

	name, rest := splitCommand(args)
	if name == "" {
		if slices.Contains(args, "-V") || slices.Contains(args, "--version") {
			out.Writeln(a.longVersion())
			return 0
		}
		name = "list"
		rest = args
	}
	r, err := a.find(name, true)
	if err != nil {
		renderError(errOut, err)
		return 1
	}
	code, _ := a.execute(ctx, r, rest, runEnv{
		out: out, errOut: errOut, stdin: stdin, prompter: a.prompter, interactive: true,
	})
	return code
}

// splitCommand returns the first argument that is not an option, and the
// other arguments. The value of a separate --env value is skipped.
func splitCommand(args []string) (string, []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return "", args
		}
		if a == "--env" {
			i++
			continue
		}
		if !strings.HasPrefix(a, "-") {
			rest := make([]string, 0, len(args)-1)
			rest = append(rest, args[:i]...)
			return a, append(rest, args[i+1:]...)
		}
	}
	return "", args
}

// Call runs a command and returns its captured output (standard and error
// output together) and exit code, the equivalent of Artisan::call(). The
// name may be a full command line such as "migrate --force" when no args
// are given. err is set when the command is not found, the arguments are
// invalid, or Handle returned an error other than Exit.
//
// Commands run through Call are not interactive unless a prompter was set
// with SetPrompter.
func (a *Application) Call(ctx context.Context, name string, args ...string) (string, int, error) {
	var buf bytes.Buffer
	out := NewOutput(&buf, false, VerbosityNormal)
	code, err := a.call(ctx, out, out, name, args, a.prompter, a.prompter != nil, false)
	return buf.String(), code, err
}

// CallSilently runs a command and discards its output.
func (a *Application) CallSilently(ctx context.Context, name string, args ...string) (int, error) {
	out := NewOutput(discard{}, false, VerbosityQuiet)
	return a.call(ctx, out, out, name, args, a.prompter, a.prompter != nil, false)
}

func (a *Application) call(ctx context.Context, out, errOut *Output, name string, args []string, p Prompter, interactive, nested bool) (int, error) {
	if len(args) == 0 && strings.ContainsAny(name, " \t") {
		fields := SplitCommandLine(name)
		name, args = fields[0], fields[1:]
	}
	r, err := a.find(name, true)
	if err != nil {
		renderError(errOut, err)
		return 1, err
	}
	return a.execute(ctx, r, args, runEnv{out: out, errOut: errOut, stdin: strings.NewReader(""), prompter: p, interactive: interactive, nested: nested})
}

type runEnv struct {
	out, errOut *Output
	stdin       io.Reader
	prompter    Prompter
	interactive bool
	nested      bool // run by another command: no command events
}

func (a *Application) execute(ctx context.Context, r *registered, argv []string, env runEnv) (int, error) {
	in, missing, err := r.def.bind(argv)
	if err != nil {
		renderUsageError(env.errOut, err, r.def)
		return 1, err
	}
	applyGlobals(in, env.out, env.errOut)
	interactive := env.interactive && !in.OptionBool("no-interaction")

	if in.OptionBool("help") {
		a.describeCommand(env.out, r)
		return 0, nil
	}

	p := env.prompter
	if cp := PrompterFrom(ctx); cp != nil {
		p = cp
	}
	if p == nil {
		p = NewLinePrompter(env.stdin, env.out, interactive)
	}
	cio := &IO{input: in, out: env.out, errOut: env.errOut, prompter: p, stdin: env.stdin, interactive: interactive, app: a, basePath: a.basePath}

	if len(missing) > 0 {
		pm, ok := r.cmd.(PromptsForMissingInput)
		if !ok || !interactive {
			err := missingError(missing)
			renderUsageError(env.errOut, err, r.def)
			return 1, err
		}
		if err := promptForMissing(cio, pm, r.def, missing); err != nil {
			renderError(env.errOut, err)
			return 1, err
		}
		if after, ok := pm.(PromptsAfterMissingInput); ok {
			if err := after.AfterPromptingForMissingArguments(cio); err != nil {
				renderError(env.errOut, err)
				return 1, err
			}
		}
	}

	if env.nested {
		return a.run(ctx, r, in, cio)
	}
	d := a.dispatcher(ctx)
	var code int
	if err = events.DispatchTo(ctx, d, CommandStarting{Command: r.def.Name, Input: in, Output: env.out}); err != nil {
		renderError(env.errOut, err)
		code = 1
	} else {
		code, err = a.run(ctx, r, in, cio)
	}
	if ferr := events.DispatchTo(ctx, d, CommandFinished{Command: r.def.Name, Input: in, Output: env.out, ExitCode: code}); ferr != nil {
		renderError(env.errOut, ferr)
		if code == 0 {
			code = 1
		}
		if err == nil {
			err = ferr
		}
	}
	return code, err
}

// run runs the command, with its isolation lock when it has one.
func (a *Application) run(ctx context.Context, r *registered, in *Input, cio *IO) (int, error) {
	if iso, ok := r.cmd.(Isolatable); ok {
		cfg := iso.Isolation()
		if cfg.Always || in.OptionGiven("isolated") {
			key := "framework/command-" + r.def.Name
			if cfg.ID != "" {
				key += "-" + cfg.ID
			}
			ttl := cfg.TTL
			if ttl <= 0 {
				ttl = time.Hour
			}
			release, ok, err := a.mutex.Acquire(ctx, key, ttl)
			if err != nil {
				renderError(cio.errOut, err)
				return 1, err
			}
			if !ok {
				cio.Comment(fmt.Sprintf("The [%s] command is already running.", r.def.Name))
				if v := in.Option("isolated"); v != "" {
					if code, err := strconv.Atoi(v); err == nil {
						return code, nil
					}
				}
				return cfg.ExitCode, nil
			}
			defer release()
		}
	}

	err := r.cmd.Handle(ctx, cio)
	cio.untrapAll()
	return a.result(cio, err)
}

func (a *Application) result(cio *IO, err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var exit *ExitError
	if stderrors.As(err, &exit) {
		return exit.Code, nil
	}
	var fail *FailError
	if stderrors.As(err, &fail) {
		cio.Components().Error(fail.Message)
		return 1, err
	}
	renderError(cio.errOut, err)
	return 1, err
}

func applyGlobals(in *Input, outs ...*Output) {
	v := VerbosityNormal
	if in.OptionBool("quiet") {
		v = VerbosityQuiet
	} else if n := in.OptionCount("verbose"); n > 0 {
		v = min(VerbosityNormal+Verbosity(n), VerbosityDebug)
	}
	for _, o := range outs {
		if in.OptionGiven("quiet") || in.OptionGiven("verbose") {
			o.SetVerbosity(v)
		}
		if in.OptionGiven("ansi") {
			o.SetDecorated(!in.OptionNegated("ansi"))
		}
	}
}

func promptForMissing(cio *IO, pm PromptsForMissingInput, def Definition, missing []string) error {
	questions := pm.MissingArgumentQuestions()
	for _, name := range missing {
		arg, _ := def.Argument(name)
		q := questions[name]
		if q == "" {
			label := "the " + name
			if arg.Description != "" {
				label = strings.ToLower(arg.Description[:1]) + arg.Description[1:]
			}
			q = "What is " + label + "?"
		}
		answer, err := cio.Ask(q, "")
		if err != nil {
			return err
		}
		if strings.TrimSpace(answer) == "" {
			return missingError([]string{name})
		}
		if arg.Array {
			cio.input.SetArgument(name, strings.Fields(answer)...)
		} else {
			cio.input.SetArgument(name, answer)
		}
	}
	return nil
}

// renderError writes err as an error component to out.
func renderError(out *Output, err error) {
	msg := strings.TrimSpace(err.Error())
	top := max(0, 2-out.NewLinesWritten())
	out.Write(strings.Repeat("\n", top) + "  <bg=red;fg=white> ERROR </> " + Escape(ensurePunctuation(msg)) + "\n\n")
}

// renderUsageError writes an input error followed by the command's usage.
func renderUsageError(out *Output, err error, def Definition) {
	renderError(out, err)
	out.Writeln("  <info>" + Escape(def.Synopsis(true)) + "</info>")
}

// SplitCommandLine splits a command line into arguments, honouring single
// and double quotes and backslash escapes.
func SplitCommandLine(s string) []string {
	var (
		out     []string
		cur     strings.Builder
		quote   rune
		escaped bool
		inToken bool
	)
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, inToken = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, inToken = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if inToken {
				out = append(out, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if inToken {
		out = append(out, cur.String())
	}
	return out
}
