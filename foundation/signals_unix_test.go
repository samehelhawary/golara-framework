//go:build !windows

package foundation

import (
	"context"
	"syscall"
	"testing"
	"time"
)

// The first SIGTERM cancels the context instead of ending the process.
func TestStopOnSignal(t *testing.T) {
	ctx, stop := stopOnSignal(context.Background())
	defer stop()
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the context was not cancelled by SIGTERM")
	}
}
