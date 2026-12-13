package term

import (
	"os"
	"syscall"
)

var procSetConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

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
