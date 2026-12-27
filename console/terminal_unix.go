//go:build linux || darwin || dragonfly || freebsd || netbsd || openbsd

package console

import (
	"syscall"
	"unsafe"
)

// isTerminalFd reports whether fd is a terminal: whether it has terminal
// attributes to read, as golang.org/x/term asks.
func isTerminalFd(fd uintptr) bool {
	var t syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, ioctlReadTermios, uintptr(unsafe.Pointer(&t)))
	return errno == 0
}
