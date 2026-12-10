package process

import (
	"context"
	"io"
	"strings"
	"sync/atomic"
	"time"
)

// Factory creates pending processes and holds the fake state: the rules,
// the recorded processes and the stray-process guard. The zero value is
// not usable; create one with NewFactory.
type Factory struct {
	fake fakeState
}

// NewFactory returns a factory that runs real processes until faked.
func NewFactory() *Factory { return &Factory{} }

var defaultFactory atomic.Pointer[Factory]

func init() { defaultFactory.Store(NewFactory()) }

// Default returns the factory used by the package functions.
func Default() *Factory { return defaultFactory.Load() }

// SetDefault replaces the factory used by the package functions and
// returns the previous one.
func SetDefault(f *Factory) *Factory {
	if f == nil {
		f = NewFactory()
	}
	return defaultFactory.Swap(f)
}

// New returns an empty pending process: give it a command with Command
// or Shell.
func (f *Factory) New() *Pending { return &Pending{factory: f} }

// Command returns a pending process that runs name with args, without a
// shell.
func (f *Factory) Command(name string, args ...string) *Pending {
	return f.New().Command(name, args...)
}

// Shell returns a pending process that runs line through the platform
// shell.
func (f *Factory) Shell(line string) *Pending { return f.New().Shell(line) }

// Dir returns a pending process that runs in dir.
func (f *Factory) Dir(dir string) *Pending { return f.New().Dir(dir) }

// Env returns a pending process with extra environment variables.
func (f *Factory) Env(env map[string]string) *Pending { return f.New().Env(env) }

// Timeout returns a pending process with a timeout.
func (f *Factory) Timeout(d time.Duration) *Pending { return f.New().Timeout(d) }

// IdleTimeout returns a pending process with an idle timeout.
func (f *Factory) IdleTimeout(d time.Duration) *Pending { return f.New().IdleTimeout(d) }

// Input returns a pending process that reads input on standard input.
func (f *Factory) Input(input any) *Pending { return f.New().Input(input) }

// Quietly returns a pending process whose output is discarded.
func (f *Factory) Quietly() *Pending { return f.New().Quietly() }

// TTY returns a pending process attached to the terminal.
func (f *Factory) TTY() *Pending { return f.New().TTY() }

// InheritStdio returns a pending process that inherits the standard
// streams.
func (f *Factory) InheritStdio() *Pending { return f.New().InheritStdio() }

// Command runs name with args, without a shell, on the default factory.
func Command(name string, args ...string) *Pending { return Default().Command(name, args...) }

// Shell runs line through the platform shell, on the default factory.
func Shell(line string) *Pending { return Default().Shell(line) }

// Dir returns a pending process that runs in dir, on the default factory.
func Dir(dir string) *Pending { return Default().Dir(dir) }

// Env returns a pending process with extra environment variables, on the
// default factory.
func Env(env map[string]string) *Pending { return Default().Env(env) }

// Timeout returns a pending process with a timeout, on the default
// factory.
func Timeout(d time.Duration) *Pending { return Default().Timeout(d) }

// Input returns a pending process that reads input, on the default
// factory.
func Input(input any) *Pending { return Default().Input(input) }

// Quietly returns a pending process whose output is discarded, on the
// default factory.
func Quietly() *Pending { return Default().Quietly() }

// Pending is a process being configured. Its methods change it and return
// it, so they chain; Run and Start run it, and it can be run more than once.
type Pending struct {
	factory *Factory
	spec    Spec
	name    string // the key in a pipe
}

// Spec describes a process: what fakes match and assertions inspect.
type Spec struct {
	// Line is the command line: the shell line for Shell, the quoted
	// program and arguments for Command. Fakes match it.
	Line string
	// Args holds the program and arguments of a Command; nil for Shell.
	Args []string
	// Dir is the working directory ("" for the current one).
	Dir string
	// Env holds the variables added to the inherited environment.
	Env map[string]string
	// Timeout and IdleTimeout limit the run time and the time without
	// output; zero means no limit.
	Timeout     time.Duration
	IdleTimeout time.Duration
	// Input is the standard input given as a string or []byte.
	Input string
	// Quiet discards the output; TTY and InheritStdio attach the standard
	// streams.
	Quiet        bool
	TTY          bool
	InheritStdio bool

	input io.Reader
}

// Spec returns a copy of the process's configuration.
func (p *Pending) Spec() Spec { return p.spec.clone() }

// Command sets the program and arguments, run without a shell.
func (p *Pending) Command(name string, args ...string) *Pending {
	p.spec.Args = append([]string{name}, args...)
	p.spec.Line = quoteArgs(p.spec.Args)
	return p
}

// Shell sets a command line run through the platform shell.
func (p *Pending) Shell(line string) *Pending {
	p.spec.Args = nil
	p.spec.Line = line
	return p
}

// Dir sets the working directory.
func (p *Pending) Dir(dir string) *Pending { p.spec.Dir = dir; return p }

// Env adds environment variables to the inherited environment.
func (p *Pending) Env(env map[string]string) *Pending {
	if p.spec.Env == nil {
		p.spec.Env = map[string]string{}
	}
	for k, v := range env {
		p.spec.Env[k] = v
	}
	return p
}

// Timeout limits how long the process may run; zero removes the limit.
func (p *Pending) Timeout(d time.Duration) *Pending { p.spec.Timeout = d; return p }

// Forever removes the timeout.
func (p *Pending) Forever() *Pending { p.spec.Timeout = 0; return p }

// IdleTimeout limits how long the process may run without output.
func (p *Pending) IdleTimeout(d time.Duration) *Pending { p.spec.IdleTimeout = d; return p }

// Input sets standard input: a string, a []byte or an io.Reader (which is
// read once).
func (p *Pending) Input(input any) *Pending {
	p.spec.Input, p.spec.input = "", nil
	switch v := input.(type) {
	case string:
		p.spec.Input = v
	case []byte:
		p.spec.Input = string(v)
	case io.Reader:
		p.spec.input = v
	}
	return p
}

// Quietly discards the output: the Result's output is empty.
func (p *Pending) Quietly() *Pending { p.spec.Quiet = true; return p }

// TTY attaches the process to the terminal's standard streams (no
// pseudo-terminal is allocated). The Result's output is empty.
func (p *Pending) TTY() *Pending { p.spec.TTY = true; return p }

// InheritStdio gives the process this process's standard streams. The
// Result's output is empty.
func (p *Pending) InheritStdio() *Pending { p.spec.InheritStdio = true; return p }

func (s Spec) clone() Spec {
	c := s
	if s.Env != nil {
		c.Env = make(map[string]string, len(s.Env))
		for k, v := range s.Env {
			c.Env[k] = v
		}
	}
	if s.Args != nil {
		c.Args = append([]string(nil), s.Args...)
	}
	return c
}

func (s Spec) stdin() io.Reader {
	if s.input != nil {
		return s.input
	}
	if s.Input != "" {
		return strings.NewReader(s.Input)
	}
	return nil
}

// Run runs the process and waits for it. Output, when given, receives the
// output as it is produced. Run returns an error when the process cannot
// start, exceeds its timeout (*TimeoutError) or a fake fails; a non-zero
// exit code is reported by the Result.
func (p *Pending) Run(ctx context.Context, output ...OutputFunc) (*Result, error) {
	if p.spec.Line == "" {
		return nil, errNoCommand
	}
	f := p.factory
	if f == nil {
		f = Default()
	}
	spec := p.spec.clone()
	if fake, ok, err := f.fakeFor(spec); err != nil {
		return nil, err
	} else if ok {
		res, ferr := fake.result(spec)
		if ferr != nil {
			return nil, ferr
		}
		if h := firstOutput(output); h != nil {
			deliverAll(res, h)
		}
		f.record(spec, res)
		return res, nil
	}
	r, err := startReal(ctx, spec, firstOutput(output))
	if err != nil {
		return nil, err
	}
	res, werr := r.Wait()
	f.record(spec, res)
	return res, werr
}

// Start starts the process and returns at once. Output, when given,
// receives the output as it is produced.
func (p *Pending) Start(ctx context.Context, output ...OutputFunc) (Running, error) {
	if p.spec.Line == "" {
		return nil, errNoCommand
	}
	f := p.factory
	if f == nil {
		f = Default()
	}
	spec := p.spec.clone()
	if fake, ok, err := f.fakeFor(spec); err != nil {
		return nil, err
	} else if ok {
		fr, ferr := fake.running(spec, firstOutput(output))
		if ferr != nil {
			return nil, ferr
		}
		f.record(spec, fr.predict())
		return fr, nil
	}
	r, err := startReal(ctx, spec, firstOutput(output))
	if err != nil {
		return nil, err
	}
	f.record(spec, nil)
	return r, nil
}

func firstOutput(fns []OutputFunc) OutputFunc {
	for _, fn := range fns {
		if fn != nil {
			return fn
		}
	}
	return nil
}

// OutputType says which stream a piece of output came from.
type OutputType string

// The output streams.
const (
	Stdout OutputType = "out"
	Stderr OutputType = "err"
)

// OutputFunc receives output as the process produces it.
type OutputFunc func(typ OutputType, buffer string)
