package console

import (
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
)

// Verbosity is the output verbosity level, set with -q, -v, -vv and -vvv.
type Verbosity int

// Verbosity levels, from least to most output.
const (
	VerbosityQuiet Verbosity = iota
	VerbosityNormal
	VerbosityVerbose
	VerbosityVeryVerbose
	VerbosityDebug
)

// Output writes formatted text to a writer, honouring verbosity and
// decoration (ANSI colors). It counts the trailing new lines written, so
// components can control their top margin like the source framework's
// NewLineAware output.
type Output struct {
	mu        sync.Mutex
	w         io.Writer
	decorated bool
	verbosity Verbosity
	newLines  int
}

// NewOutput returns an Output writing to w.
func NewOutput(w io.Writer, decorated bool, v Verbosity) *Output {
	return &Output{w: w, decorated: decorated, verbosity: v, newLines: 1}
}

// Decorated reports whether ANSI codes are written.
func (o *Output) Decorated() bool { return o.decorated }

// SetDecorated turns ANSI codes on or off.
func (o *Output) SetDecorated(d bool) { o.decorated = d }

// Verbosity returns the verbosity level.
func (o *Output) Verbosity() Verbosity { return o.verbosity }

// SetVerbosity sets the verbosity level.
func (o *Output) SetVerbosity(v Verbosity) { o.verbosity = v }

// Writer returns the underlying writer.
func (o *Output) Writer() io.Writer { return o.w }

// NewLinesWritten returns how many new lines end the output so far.
func (o *Output) NewLinesWritten() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.newLines
}

// WriteAt formats s and writes it when the output verbosity is at least v.
func (o *Output) WriteAt(v Verbosity, s string, newline bool) {
	if v > o.verbosity {
		return
	}
	if newline {
		s += "\n"
	}
	o.raw(Format(s, o.decorated))
}

// Write formats and writes s at normal verbosity.
func (o *Output) Write(s string) { o.WriteAt(VerbosityNormal, s, false) }

// Writeln formats and writes s and a new line at normal verbosity.
func (o *Output) Writeln(s string) { o.WriteAt(VerbosityNormal, s, true) }

func (o *Output) raw(s string) {
	if s == "" {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	_, _ = io.WriteString(o.w, s)
	trimmed := strings.TrimRight(s, "\n")
	if trimmed == "" {
		o.newLines += len(s)
	} else {
		o.newLines = len(s) - len(trimmed)
	}
}

// IsTerminal reports whether w is a terminal. It asks the operating system
// (terminal_*.go), so the null device (/dev/null, NUL), a character device
// too, is not one.
func IsTerminal(w any) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	return isTerminalFd(f.Fd())
}

// detectDecoration reports whether w should get ANSI colors: it must be a
// terminal and NO_COLOR must not be set.
func detectDecoration(w io.Writer) bool {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	return IsTerminal(w)
}

// TerminalWidth returns the terminal width from the COLUMNS environment
// variable, or 80.
func TerminalWidth() int {
	if c, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && c > 0 {
		return c
	}
	return 80
}
