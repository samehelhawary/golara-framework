package process

import (
	"os"
	"strings"
	"sync"
	"time"
)

// fakeRunning is a started fake process. It runs for the description's
// iterations: each Running check uses one, and gives the output callback
// the next line of output.
type fakeRunning struct {
	mu        sync.Mutex
	spec      Spec
	d         *Description
	handler   OutputFunc
	remaining int // -1 until the first Running check
	nextOut   int
	nextErr   int
	stopped   bool
	signals   []os.Signal
}

func (p *fakeRunning) predict() *Result { return p.d.result(p.spec) }

func (p *fakeRunning) ID() int {
	p.step()
	return p.d.pid
}

func (p *fakeRunning) Command() string { return p.spec.Line }

func (p *fakeRunning) Signal(sig os.Signal) error {
	p.step()
	p.mu.Lock()
	p.signals = append(p.signals, sig)
	p.mu.Unlock()
	return nil
}

// HasReceivedSignal reports whether Signal was called with sig.
func (p *fakeRunning) HasReceivedSignal(sig os.Signal) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.signals {
		if s == sig {
			return true
		}
	}
	return false
}

func (p *fakeRunning) Running() bool {
	p.mu.Lock()
	stopped := p.stopped
	p.mu.Unlock()
	if stopped {
		return false
	}
	p.step()
	p.mu.Lock()
	if p.remaining < 0 {
		p.remaining = p.d.iterations
	}
	if p.remaining == 0 {
		p.mu.Unlock()
		for {
			p.mu.Lock()
			s := p.stopped
			p.mu.Unlock()
			if s || !p.step() {
				break
			}
		}
		return false
	}
	p.remaining--
	p.mu.Unlock()
	return true
}

// step gives the output callback the next line of output; it reports
// whether there was one.
func (p *fakeRunning) step() bool {
	p.mu.Lock()
	if p.handler == nil {
		p.mu.Unlock()
		return false
	}
	for i := min(p.nextOut, p.nextErr); i < len(p.d.out); i++ {
		c := p.d.out[i]
		if c.typ == Stdout && i >= p.nextOut {
			p.nextOut = i + 1
		} else if c.typ == Stderr && i >= p.nextErr {
			p.nextErr = i + 1
		} else {
			continue
		}
		h := p.handler
		p.mu.Unlock()
		h(c.typ, c.buf)
		return true
	}
	p.mu.Unlock()
	return false
}

func (p *fakeRunning) Output() string {
	p.LatestOutput()
	return p.upTo(Stdout)
}

func (p *fakeRunning) ErrorOutput() string {
	p.LatestErrorOutput()
	return p.upTo(Stderr)
}

func (p *fakeRunning) upTo(typ OutputType) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := p.nextOut
	if typ == Stderr {
		n = p.nextErr
	}
	var b strings.Builder
	for i := 0; i < n && i < len(p.d.out); i++ {
		if p.d.out[i].typ == typ {
			b.WriteString(p.d.out[i].buf)
		}
	}
	return b.String()
}

func (p *fakeRunning) LatestOutput() string { return p.latest(Stdout) }

func (p *fakeRunning) LatestErrorOutput() string { return p.latest(Stderr) }

func (p *fakeRunning) latest(typ OutputType) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := &p.nextOut
	if typ == Stderr {
		next = &p.nextErr
	}
	for i := *next; i < len(p.d.out); i++ {
		*next = i + 1
		if p.d.out[i].typ == typ {
			return p.d.out[i].buf
		}
	}
	return ""
}

func (p *fakeRunning) EnsureNotTimedOut() error { return nil }

func (p *fakeRunning) Wait(output ...OutputFunc) (*Result, error) {
	p.mu.Lock()
	if h := firstOutput(output); h != nil {
		p.handler = h
	}
	p.remaining = 0
	p.mu.Unlock()
	for {
		p.mu.Lock()
		s := p.stopped
		p.mu.Unlock()
		if s || !p.step() {
			break
		}
	}
	return p.predict(), nil
}

func (p *fakeRunning) WaitUntil(until func(typ OutputType, buffer string) bool) (*Result, error) {
	if until == nil {
		return p.Wait()
	}
	done := false
	p.mu.Lock()
	p.handler = func(typ OutputType, buf string) {
		if until(typ, buf) {
			done = true
		}
	}
	p.mu.Unlock()
	for !done && p.Running() {
	}
	p.mu.Lock()
	p.remaining = 0
	p.mu.Unlock()
	return p.predict(), nil
}

func (p *fakeRunning) Stop(time.Duration, ...os.Signal) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopped = true
	p.remaining = 0
	return p.d.exitCode
}
