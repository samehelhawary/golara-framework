//go:build !linux && !darwin

package main

import "os"

// peakChildMemory is not measured on this OS.
func peakChildMemory(*os.ProcessState) (int64, bool) { return 0, false }
