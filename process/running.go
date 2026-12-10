package process

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Running is a started process.
type Running interface {
	// ID returns the process ID.
	ID() int
	// Command returns the command line.
	Command() string
	// Running reports whether the process is still running.
	Running() bool
	// Output and ErrorOutput return everything written so far.
	Output() string
	ErrorOutput() string
	// LatestOutput and LatestErrorOutput return what was written since
	// their last call.
	LatestOutput() string
	LatestErrorOutput() string
	// Signal sends a signal to the process (its process group on Unix).
	Signal(sig os.Signal) error
	// Stop stops the process: a termination signal (sig when given), then
	// a kill after timeout. It returns the exit code.
	Stop(timeout time.Duration, sig ...os.Signal) int
	// Wait waits for the process to finish. Output, when given, replaces
	// the output callback and first receives the output not yet given to
	// a callback.
	Wait(output ...OutputFunc) (*Result, error)
	// WaitUntil gives the output to until until it returns true or the
	// process finishes. The process keeps running after a true answer:
	// the returned Result then has the output so far and exit code -1.
	WaitUntil(until func(typ OutputType, buffer string) bool) (*Result, error)
	// EnsureNotTimedOut returns a *TimeoutError when the process was
	// stopped by a timeout.
	EnsureNotTimedOut() error
}

type chunk struct {
	typ OutputType
	buf string
}

// realProcess is a started operating-system process.
type realProcess struct {
	spec Spec
	cmd  *exec.Cmd
	ctx  context.Context

	mu        sync.Mutex
	cond      *sync.Cond
	events    []chunk
	delivered int
	handler   OutputFunc
	out, err  strings.Builder
	latestOut int
	latestErr int
	exited    bool
	exitCode  int
	timedOut  *TimeoutError
	stopped   bool

	exitedCh  chan struct{}
	deliverCh chan struct{}
	idle      *time.Timer
	cancel    context.CancelFunc
}

type streamWriter struct {
	p   *realProcess
	typ OutputType
}

func (w streamWriter) Write(b []byte) (int, error) {
	p := w.p
	p.mu.Lock()
	s := string(b)
	if w.typ == Stdout {
		p.out.WriteString(s)
	} else {
		p.err.WriteString(s)
	}
	p.events = append(p.events, chunk{w.typ, s})
	if p.idle != nil {
		p.idle.Reset(p.spec.IdleTimeout)
	}
	p.cond.Broadcast()
	p.mu.Unlock()
	return len(b), nil
}

func startReal(ctx context.Context, spec Spec, output OutputFunc) (*realProcess, error) {
	var cmd *exec.Cmd
	runCtx, cancel := context.WithCancel(ctx)
	if spec.Args != nil {
		cmd = exec.CommandContext(runCtx, spec.Args[0], spec.Args[1:]...) //nolint:gosec // running commands is the package's job
	} else {
		cmd = shellCommand(runCtx, spec.Line)
	}
	cmd.Dir = spec.Dir
	if len(spec.Env) > 0 {
		env := os.Environ()
		for k, v := range spec.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}
	p := &realProcess{spec: spec, cmd: cmd, ctx: ctx, handler: output, exitCode: -1,
		exitedCh: make(chan struct{}), deliverCh: make(chan struct{}), cancel: cancel}
	p.cond = sync.NewCond(&p.mu)
	switch {
	case spec.TTY || spec.InheritStdio:
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	case spec.Quiet:
		cmd.Stdin = spec.stdin()
	default:
		cmd.Stdin = spec.stdin()
		cmd.Stdout = streamWriter{p, Stdout}
		cmd.Stderr = streamWriter{p, Stderr}
	}
	if spec.TTY || spec.InheritStdio {
		if in := spec.stdin(); in != nil {
			cmd.Stdin = in
		}
	}
	prepare(cmd)
	// A shell's children may keep the output pipes open after the shell
	// is killed; stop waiting for them shortly after.
	cmd.WaitDelay = 250 * time.Millisecond
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	if spec.Timeout > 0 {
		t := time.AfterFunc(spec.Timeout, func() { p.timeout(spec.Timeout, false) })
		go func() { <-p.exitedCh; t.Stop() }()
	}
	if spec.IdleTimeout > 0 {
		p.mu.Lock()
		p.idle = time.AfterFunc(spec.IdleTimeout, func() { p.timeout(spec.IdleTimeout, true) })
		p.mu.Unlock()
	}
	go p.waitExit()
	go p.deliver()
	return p, nil
}

func (p *realProcess) timeout(d time.Duration, idle bool) {
	p.mu.Lock()
	if p.exited || p.timedOut != nil {
		p.mu.Unlock()
		return
	}
	p.timedOut = &TimeoutError{Timeout: d, Idle: idle}
	p.mu.Unlock()
	kill(p.cmd)
}

func (p *realProcess) waitExit() {
	err := p.cmd.Wait()
	code := exitCode(p.cmd, err)
	p.mu.Lock()
	p.exited = true
	p.exitCode = code
	if p.idle != nil {
		p.idle.Stop()
	}
	p.cond.Broadcast()
	p.mu.Unlock()
	p.cancel()
	close(p.exitedCh)
}

// deliver gives the output to the handler, in order, outside the writers
// so a handler may stop the process.
func (p *realProcess) deliver() {
	defer close(p.deliverCh)
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		for !p.exited && (p.handler == nil || p.delivered == len(p.events)) {
			p.cond.Wait()
		}
		if p.handler == nil || p.delivered == len(p.events) {
			return // exited, and nothing to give
		}
		c, h := p.events[p.delivered], p.handler
		p.delivered++
		if p.stopped {
			continue
		}
		p.mu.Unlock()
		h(c.typ, c.buf)
		p.mu.Lock()
	}
}

func (p *realProcess) ID() int {
	if p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

func (p *realProcess) Command() string { return p.spec.Line }

func (p *realProcess) Running() bool {
	select {
	case <-p.exitedCh:
		return false
	default:
		return true
	}
}

func (p *realProcess) Output() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.String()
}

func (p *realProcess) ErrorOutput() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err.String()
}

func (p *realProcess) LatestOutput() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.out.String()[p.latestOut:]
	p.latestOut = p.out.Len()
	return s
}

func (p *realProcess) LatestErrorOutput() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.err.String()[p.latestErr:]
	p.latestErr = p.err.Len()
	return s
}

func (p *realProcess) Signal(sig os.Signal) error {
	if !p.Running() {
		return errors.New("process: not running")
	}
	return signal(p.cmd, sig)
}

func (p *realProcess) Stop(timeout time.Duration, sig ...os.Signal) int {
	if p.Running() {
		p.mu.Lock()
		p.stopped = true
		p.mu.Unlock()
		terminate(p.cmd, sig...)
		select {
		case <-p.exitedCh:
		case <-time.After(timeout):
			kill(p.cmd)
			<-p.exitedCh
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exitCode
}

func (p *realProcess) Wait(output ...OutputFunc) (*Result, error) {
	if h := firstOutput(output); h != nil {
		p.mu.Lock()
		p.handler = h
		p.cond.Broadcast()
		p.mu.Unlock()
	}
	<-p.exitedCh
	<-p.deliverCh
	// The delivery goroutine ends when the process exits without a
	// handler; output that arrived before a handler was set goes now.
	p.mu.Lock()
	for p.handler != nil && p.delivered < len(p.events) && !p.stopped {
		c, h := p.events[p.delivered], p.handler
		p.delivered++
		p.mu.Unlock()
		h(c.typ, c.buf)
		p.mu.Lock()
	}
	p.mu.Unlock()
	res := p.result(false)
	if err := p.EnsureNotTimedOut(); err != nil {
		return res, err
	}
	if err := p.ctx.Err(); err != nil {
		return res, err
	}
	return res, nil
}

func (p *realProcess) WaitUntil(until func(typ OutputType, buffer string) bool) (*Result, error) {
	if until == nil {
		return p.Wait()
	}
	matched := make(chan struct{})
	var once sync.Once
	p.mu.Lock()
	p.handler = func(typ OutputType, buf string) {
		if until(typ, buf) {
			once.Do(func() { close(matched) })
		}
	}
	p.cond.Broadcast()
	p.mu.Unlock()
	select {
	case <-matched:
		return p.result(true), nil
	case <-p.deliverCh:
		select {
		case <-matched:
			return p.result(!isClosed(p.exitedCh)), nil
		default:
		}
		return p.Wait()
	}
}

func isClosed(ch chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func (p *realProcess) EnsureNotTimedOut() error {
	p.mu.Lock()
	t := p.timedOut
	p.mu.Unlock()
	if t == nil || !isClosed(p.exitedCh) {
		return nil
	}
	return &TimeoutError{Result: p.result(false), Timeout: t.Timeout, Idle: t.Idle}
}

func (p *realProcess) result(running bool) *Result {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := &Result{command: p.spec.Line, exitCode: p.exitCode, output: p.out.String(), errorOutput: p.err.String()}
	if running {
		r.running, r.exitCode = true, -1
	}
	return r
}
