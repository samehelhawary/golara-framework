package term

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleMode             = kernel32.NewProc("SetConsoleMode")
	procGetConsoleScreenBufferInfo = kernel32.NewProc("GetConsoleScreenBufferInfo")
)

// consoleScreenBufferInfo is CONSOLE_SCREEN_BUFFER_INFO.
type consoleScreenBufferInfo struct {
	size, cursor             [2]int16
	attributes               uint16
	left, top, right, bottom int16
	maxWindow                [2]int16
}

func termWidth(f *os.File) int {
	var info consoleScreenBufferInfo
	if r, _, _ := procGetConsoleScreenBufferInfo.Call(f.Fd(), uintptr(unsafe.Pointer(&info))); r == 0 {
		return 0
	}
	return int(info.right-info.left) + 1
}

// Console mode flags.
const (
	enableProcessedInput            = 0x0001
	enableLineInput                 = 0x0002
	enableEchoInput                 = 0x0004
	enableVirtualTerminalInput      = 0x0200
	enableVirtualTerminalProcessing = 0x0004
)

func setConsoleMode(h syscall.Handle, mode uint32) error {
	if r, _, err := procSetConsoleMode.Call(uintptr(h), uintptr(mode)); r == 0 {
		return err
	}
	return nil
}

func makeRaw(in, out *os.File) (func() error, error) {
	hin := syscall.Handle(in.Fd())
	var inMode uint32
	if err := syscall.GetConsoleMode(hin, &inMode); err != nil {
		return nil, err
	}
	raw := inMode&^(enableProcessedInput|enableLineInput|enableEchoInput) | enableVirtualTerminalInput
	if err := setConsoleMode(hin, raw); err != nil {
		return nil, err
	}
	restoreOut := func() error { return nil }
	if out != nil {
		hout := syscall.Handle(out.Fd())
		var outMode uint32
		if syscall.GetConsoleMode(hout, &outMode) == nil && outMode&enableVirtualTerminalProcessing == 0 &&
			setConsoleMode(hout, outMode|enableVirtualTerminalProcessing) == nil {
			restoreOut = func() error { return setConsoleMode(hout, outMode) }
		}
	}
	return func() error {
		err := setConsoleMode(hin, inMode)
		if e := restoreOut(); err == nil {
			err = e
		}
		return err
	}, nil
}
