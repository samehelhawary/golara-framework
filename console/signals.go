package console

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// notify and stopNotify are os/signal.Notify and Stop; tests replace them to
// deliver signals without sending real ones.
var (
	notify     = signal.Notify
	stopNotify = signal.Stop
)

// Trap runs fn for each of signals received until the returned untrap
// function is called. With no signals it traps os.Interrupt (Ctrl+C) and
// SIGTERM. Nested traps all run. It is the equivalent of the source
// framework's $this->trap().
//
// On Windows only os.Interrupt and SIGTERM (sent for console close, logoff
// and shutdown events) are delivered.
func Trap(fn func(sig os.Signal), signals ...os.Signal) (untrap func()) {
	if len(signals) == 0 {
		signals = []os.Signal{os.Interrupt, syscall.SIGTERM}
	}
	ch := make(chan os.Signal, 1)
	done := make(chan struct{})
	notify(ch, signals...)
	go func() {
		for {
			select {
			case sig := <-ch:
				fn(sig)
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			stopNotify(ch)
			close(done)
		})
	}
}
