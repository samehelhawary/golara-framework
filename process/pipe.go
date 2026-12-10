package process

import (
	"context"
	"strconv"
)

// Pipe runs processes one after another, giving each the previous one's
// output as standard input, the equivalent of a shell pipeline built from
// separate processes. Build one with NewPipe (or Factory.Pipe): each
// pending process the builder creates through the Pipe joins it in order.
type Pipe struct {
	factory *Factory
	build   func(p *Pipe)
	steps   []*Pending
}

// NewPipe returns a pipe built by build on the default factory.
func NewPipe(build func(p *Pipe)) *Pipe { return Default().Pipe(build) }

// Pipe returns a pipe built by build.
func (f *Factory) Pipe(build func(p *Pipe)) *Pipe { return &Pipe{factory: f, build: build} }

// PipeShell runs the shell lines as a pipe on the default factory.
func PipeShell(ctx context.Context, lines ...string) (*Result, error) {
	return Default().PipeShell(ctx, lines...)
}

// PipeShell runs the shell lines as a pipe.
func (f *Factory) PipeShell(ctx context.Context, lines ...string) (*Result, error) {
	return f.Pipe(func(p *Pipe) {
		for _, l := range lines {
			p.Shell(l)
		}
	}).Run(ctx)
}

func (p *Pipe) add() *Pending {
	pe := p.factory.New()
	p.steps = append(p.steps, pe)
	return pe
}

// As returns a pending process that joins the pipe; the name is given to
// the output callback.
func (p *Pipe) As(name string) *Pending {
	pe := p.add()
	pe.name = name
	return pe
}

// Command returns a pending process, running name with args, that joins
// the pipe.
func (p *Pipe) Command(name string, args ...string) *Pending { return p.add().Command(name, args...) }

// Shell returns a pending process, running line, that joins the pipe.
func (p *Pipe) Shell(line string) *Pending { return p.add().Shell(line) }

// Dir returns a pending process, running in dir, that joins the pipe.
func (p *Pipe) Dir(dir string) *Pending { return p.add().Dir(dir) }

// Run runs the processes in order and returns the last result, or the
// first failed one: the processes after a failure do not run.
func (p *Pipe) Run(ctx context.Context, output ...PoolOutputFunc) (*Result, error) {
	if p.build != nil && p.steps == nil {
		p.build(p)
	}
	out := firstPoolOutput(output)
	var prev *Result
	for i, pe := range p.steps {
		if prev != nil {
			if prev.Failed() {
				return prev, nil
			}
			pe.Input(prev.Output())
		}
		key := pe.name
		if key == "" {
			key = strconv.Itoa(i)
		}
		r, err := pe.Run(ctx, keyed(out, key))
		if err != nil {
			return r, err
		}
		prev = r
	}
	if prev == nil {
		return nil, errNoCommand
	}
	return prev, nil
}
