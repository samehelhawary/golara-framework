//go:build darwin || dragonfly || freebsd || netbsd || openbsd

package console

import "syscall"

const ioctlReadTermios = syscall.TIOCGETA
