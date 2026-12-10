package foundation

import (
	"context"
	"strings"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/queue"
)

// queueCache is the cache store of the queue: unique job locks,
// MaxExceptions counters, job middleware and the restart and pause
// signals (the source framework's default cache store).
func (a *App) queueCache() (cache.LockStore, error) {
	if a.cache == nil {
		return nil, queue.ErrNoCache
	}
	return a.cache.Store()
}

// queueSignalCommands are queue:restart, queue:pause and queue:resume.
func queueSignalCommands(a *App) []console.Command {
	return []console.Command{&queueRestartCommand{app: a}, &queuePauseCommand{app: a}, &queueResumeCommand{app: a}}
}

// queueRestartCommand is the source framework's queue:restart.
type queueRestartCommand struct{ app *App }

func (*queueRestartCommand) Signature() string { return "queue:restart" }

func (*queueRestartCommand) Description() string {
	return "Restart queue worker daemons after their current job"
}

func (c *queueRestartCommand) Handle(ctx context.Context, io *console.IO) error {
	if !queue.Restartable.Load() {
		io.Components().Error("Queue restarting is currently disabled.")
		return console.Exit(1)
	}
	if err := c.app.queue.Restart(ctx); err != nil {
		return err
	}
	io.Components().Info("Broadcasting queue restart signal.")
	return nil
}

// parseQueueArg splits "connection:queue", the source's parseQueue: a
// bare name is a queue of the default connection.
func parseQueueArg(a *App, arg string) (connection, name string) {
	connection, name, ok := strings.Cut(arg, ":")
	if !ok {
		connection, name = "", arg
	}
	if connection == "" {
		connection = config.Get[string](a.config, "queue.default")
	}
	if name == "" {
		name = "default"
	}
	return connection, name
}

// queuePauseCommand is the source framework's queue:pause.
type queuePauseCommand struct{ app *App }

func (*queuePauseCommand) Signature() string {
	return `queue:pause
		{queue? : The name of the queue to pause}
		{--all : Pause job processing for all queues on all connections}`
}

func (*queuePauseCommand) Description() string { return "Pause job processing for a specific queue" }

func (c *queuePauseCommand) Handle(ctx context.Context, io *console.IO) error {
	if !queue.Pausable.Load() {
		io.Components().Error("Queue pausing is currently disabled.")
		return console.Exit(1)
	}
	if io.OptionBool("all") {
		if err := c.app.queue.PauseAll(ctx); err != nil {
			return err
		}
		io.Components().Info("Job processing on all queues across all connections has been paused.")
		return nil
	}
	if io.Argument("queue") == "" {
		io.Components().Error("A queue name is required unless the --all option is used.")
		return console.Exit(1)
	}
	conn, q := parseQueueArg(c.app, io.Argument("queue"))
	if err := c.app.queue.Pause(ctx, conn, q); err != nil {
		return err
	}
	io.Components().Info("Job processing on queue [" + conn + ":" + q + "] has been paused.")
	return nil
}

// queueResumeCommand is the source framework's queue:resume (alias
// queue:continue).
type queueResumeCommand struct{ app *App }

func (*queueResumeCommand) Signature() string {
	return `queue:resume
		{queue? : The name of the queue that should resume processing}
		{--all : Resume job processing for all queues on all connections}`
}

func (*queueResumeCommand) Description() string { return "Resume job processing for a paused queue" }

func (*queueResumeCommand) Aliases() []string { return []string{"queue:continue"} }

func (c *queueResumeCommand) Handle(ctx context.Context, io *console.IO) error {
	if io.OptionBool("all") {
		if err := c.app.queue.ResumeAll(ctx); err != nil {
			return err
		}
		io.Components().Info("Job processing on all queues across all connections has been resumed.")
		return nil
	}
	if io.Argument("queue") == "" {
		io.Components().Error("A queue name is required unless the --all option is used.")
		return console.Exit(1)
	}
	conn, q := parseQueueArg(c.app, io.Argument("queue"))
	if err := c.app.queue.Resume(ctx, conn, q); err != nil {
		return err
	}
	io.Components().Info("Job processing on queue [" + conn + ":" + q + "] has been resumed.")
	return nil
}
