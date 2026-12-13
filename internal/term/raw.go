package term

import (
	"errors"
	"os"
)

// ErrUnsupported is returned by MakeRaw on platforms without raw mode
// support.
var ErrUnsupported = errors.New("term: raw mode is not supported on this platform")

// MakeRaw puts the terminal of in into raw mode: input is not echoed or
// line buffered, and Ctrl+C and Ctrl+D arrive as keys rather than as a
// signal and an end of file. On Windows it also enables ANSI escape
// sequences on out, which may be nil. It returns the function that
// restores the previous state; call it in a defer, so the terminal is
// restored when the caller panics too.
func MakeRaw(in, out *os.File) (restore func() error, err error) {
	return makeRaw(in, out)
}

// Width returns the number of columns of the terminal f writes to, or 0
// when it is not a terminal or the platform cannot tell.
func Width(f *os.File) int {
	if f == nil {
		return 0
	}
	return termWidth(f)
}
