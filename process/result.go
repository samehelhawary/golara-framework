package process

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var errNoCommand = errors.New("process: no command given")

// Result is the outcome of a finished (or, for a WaitUntil, still
// running) process.
type Result struct {
	command     string
	exitCode    int
	output      string
	errorOutput string
	running     bool
}

// NewResult builds a Result, for fakes and tests of code that takes one.
func NewResult(command string, exitCode int, output, errorOutput string) *Result {
	return &Result{command: command, exitCode: exitCode, output: output, errorOutput: errorOutput}
}

// Command returns the command line.
func (r *Result) Command() string { return r.command }

// ExitCode returns the exit code: -1 when the process was still running
// (a WaitUntil result) or ended in a way that has none; 128+N when it
// was killed by signal N on Unix.
func (r *Result) ExitCode() int { return r.exitCode }

// Successful reports whether the exit code is 0.
func (r *Result) Successful() bool { return !r.running && r.exitCode == 0 }

// Failed reports whether the exit code is not 0.
func (r *Result) Failed() bool { return !r.Successful() }

// Output returns the standard output.
func (r *Result) Output() string { return r.output }

// ErrorOutput returns the standard error output.
func (r *Result) ErrorOutput() string { return r.errorOutput }

// SeeInOutput reports whether the output contains s.
func (r *Result) SeeInOutput(s string) bool { return strings.Contains(r.output, s) }

// SeeInErrorOutput reports whether the error output contains s.
func (r *Result) SeeInErrorOutput(s string) bool { return strings.Contains(r.errorOutput, s) }

// Throw returns a *FailedError when the process failed, else nil.
func (r *Result) Throw() error {
	if r.Successful() {
		return nil
	}
	return &FailedError{Result: r}
}

// ThrowIf returns Throw's error when cond is true, else nil.
func (r *Result) ThrowIf(cond bool) error {
	if !cond {
		return nil
	}
	return r.Throw()
}

// FailedError reports a process that exited with a non-zero code, the
// equivalent of the source framework's ProcessFailedException.
type FailedError struct {
	Result *Result
}

// Error describes the command, its exit code and its output.
func (e *FailedError) Error() string {
	r := e.Result
	msg := fmt.Sprintf("The command \"%s\" failed.\n\nExit Code: %d", r.command, r.exitCode)
	if r.output != "" {
		msg += "\n\nOutput:\n================\n" + r.output
	}
	if r.errorOutput != "" {
		msg += "\n\nError Output:\n================\n" + r.errorOutput
	}
	return msg
}

// ExitCode returns the process's exit code.
func (e *FailedError) ExitCode() int { return e.Result.exitCode }

// TimeoutError reports a process stopped because it exceeded its timeout
// or, when Idle is set, its idle timeout. Result holds what it produced.
type TimeoutError struct {
	Result  *Result
	Timeout time.Duration
	Idle    bool
}

// Error says which timeout the process exceeded.
func (e *TimeoutError) Error() string {
	kind := "timeout"
	if e.Idle {
		kind = "idle timeout"
	}
	return fmt.Sprintf("The process \"%s\" exceeded the %s of %s seconds.", e.Result.command, kind,
		strconv.FormatFloat(e.Timeout.Seconds(), 'f', -1, 64))
}

// ExceededTimeout returns the timeout in seconds.
func (e *TimeoutError) ExceededTimeout() float64 { return e.Timeout.Seconds() }

// StrayProcessError reports a process that matched no fake while stray
// processes are prevented.
type StrayProcessError struct {
	Command string
}

func (e *StrayProcessError) Error() string {
	return "Attempted process [" + e.Command + "] without a matching fake."
}

// ErrSequenceEmpty is returned when a fake sequence has no results left
// (and DontFailWhenEmpty was not called).
var ErrSequenceEmpty = errors.New("process: the fake process sequence is empty")

// quoteArgs renders a program and its arguments as one command line,
// quoting the arguments that need it.
func quoteArgs(args []string) string {
	var b strings.Builder
	for i, a := range args {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(quoteArg(a))
	}
	return b.String()
}

func quoteArg(a string) string {
	if a == "" {
		return "''"
	}
	if !strings.ContainsAny(a, " \t\n\"'\\$`;&|<>()*?[]{}!#~") {
		return a
	}
	return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
}

// deliverAll gives a finished result's output to fn, line by line.
func deliverAll(r *Result, fn OutputFunc) {
	for _, line := range splitLines(r.output) {
		fn(Stdout, line)
	}
	for _, line := range splitLines(r.errorOutput) {
		fn(Stderr, line)
	}
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.SplitAfter(s, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}
