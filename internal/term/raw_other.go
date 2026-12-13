//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !windows

package term

import "os"

func makeRaw(_, _ *os.File) (func() error, error) { return nil, ErrUnsupported }

func termWidth(*os.File) int { return 0 }
