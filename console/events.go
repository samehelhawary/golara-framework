package console

import (
	"context"

	"github.com/samehelhawary/golara-framework/events"
)

// ArtisanStarting is dispatched when the application's console is built,
// before any command runs, the source framework's ArtisanStarting event.
// Listeners may register more commands.
type ArtisanStarting struct {
	Artisan *Application
}

// CommandStarting is dispatched before a command runs, after its input is
// parsed (and missing arguments prompted for), the source framework's
// CommandStarting event. A listener error fails the command: it does not
// run and exits with 1.
type CommandStarting struct {
	Command string
	Input   *Input
	Output  *Output
}

// CommandFinished is dispatched after a command ran, with its exit code,
// the source framework's CommandFinished event. It follows every
// CommandStarting, even when the command failed.
//
// Commands a command runs itself with IO.Call or IO.CallSilently do not
// dispatch these events, as in the source framework; commands run with
// Application.Run, Call and CallSilently do.
type CommandFinished struct {
	Command  string
	Input    *Input
	Output   *Output
	ExitCode int
}

// SetEvents makes the application dispatch its command events to d. Without
// it they go to the dispatcher in the command's ctx, else the default one.
func (a *Application) SetEvents(d *events.Dispatcher) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = d
}

func (a *Application) dispatcher(ctx context.Context) *events.Dispatcher {
	a.mu.RLock()
	d := a.events
	a.mu.RUnlock()
	if d == nil {
		d = events.From(ctx)
	}
	return d
}
