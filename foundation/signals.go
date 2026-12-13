package foundation

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// stopOnSignal returns a copy of ctx that is cancelled by the first
// interrupt (Ctrl+C) or SIGTERM, so that a long-running command can finish
// its work in flight and return. Signal handling goes back to the default
// after that first signal: a second one ends the process at once. Call
// stop when the command returns.
func stopOnSignal(ctx context.Context) (_ context.Context, stop func()) {
	ctx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop()
	}()
	return ctx, stop
}
