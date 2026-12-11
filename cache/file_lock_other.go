//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly || windows)

package cache

import "os"

// lockFile does nothing where the platform has no file locks: writes are
// then only as atomic as the file system makes them.
func lockFile(*os.File, bool) error { return nil }

func unlockFile(*os.File) error { return nil }
