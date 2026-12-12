//go:build linux || darwin

package main

import (
	"os"
	"runtime"
	"syscall"
)

// peakChildMemory returns the peak resident memory, in bytes, of the
// finished process and the children it waited for (the compiler).
func peakChildMemory(ps *os.ProcessState) (int64, bool) {
	ru, ok := ps.SysUsage().(*syscall.Rusage)
	if !ok {
		return 0, false
	}
	if runtime.GOOS == "darwin" {
		return int64(ru.Maxrss), true // bytes
	}
	return int64(ru.Maxrss) * 1024, true // KiB
}
