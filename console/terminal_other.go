//go:build !(linux || darwin || dragonfly || freebsd || netbsd || openbsd || windows)

package console

import "os"

// isTerminalFd has no terminal attributes to ask for here; a character
// device other than the null device counts as a terminal.
func isTerminalFd(fd uintptr) bool {
	f := os.NewFile(fd, "")
	st, err := f.Stat()
	if err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(st, null)
}
