package redis

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/samehelhawary/golara-framework/events"
)

// CommandExecuted is dispatched after a command ran on a connection whose
// manager has events enabled (Manager.EnableEvents).
type CommandExecuted struct {
	// Command is the command's name in lower case, such as "get".
	Command string
	// Parameters are the command's arguments after its name.
	Parameters []any
	// Time is how long the command took; for a pipelined command, how
	// long the whole pipeline took.
	Time time.Duration
	// ConnectionName is the connection's name.
	ConnectionName string
}

// CommandFailed is dispatched instead of CommandExecuted when a command
// returned an error. A missing key (redis.Nil) is not a failure.
type CommandFailed struct {
	Command        string
	Parameters     []any
	Err            error
	ConnectionName string
}

// eventsHook holds the dispatcher of a manager; nil disables events.
type eventsHook struct {
	d atomic.Pointer[events.Dispatcher]
}

// EnableEvents dispatches CommandExecuted and CommandFailed to d (the
// default dispatcher when nil) for every connection of m, opened or not.
// Commands cost nothing extra while no listener is registered.
func (m *Manager) EnableEvents(d *events.Dispatcher) {
	if d == nil {
		d = events.Default()
	}
	m.events.d.Store(d)
}

// DisableEvents stops dispatching command events.
func (m *Manager) DisableEvents() { m.events.d.Store(nil) }

func (m *Manager) dispatcher() *events.Dispatcher {
	d := m.events.d.Load()
	if d == nil {
		m.EnableEvents(nil)
		d = m.events.d.Load()
	}
	return d
}

// Listen enables events and registers fn for CommandExecuted, the source
// framework's RedisManager::listen.
func (m *Manager) Listen(fn func(ctx context.Context, e CommandExecuted) error) {
	events.Listen(m.dispatcher(), fn)
}

// ListenForFailures enables events and registers fn for CommandFailed.
func (m *Manager) ListenForFailures(fn func(ctx context.Context, e CommandFailed) error) {
	events.Listen(m.dispatcher(), fn)
}

// commandHook is the go-redis hook that dispatches the command events.
type commandHook struct {
	name   string
	events *eventsHook
}

func (h *commandHook) DialHook(next goredis.DialHook) goredis.DialHook { return next }

// inCommandKey marks the ctx of a command being processed. go-redis runs
// the handshake of a new connection (HELLO, SELECT, CLIENT SETINFO) with
// the ctx of the command that needed the connection, through the same
// hooks; the marker keeps those out of the events, as phpredis does not
// report them.
type inCommandKey struct{}

// listening returns the dispatcher when anything listens for a command
// event, else nil: the common path is two atomic loads.
func (h *commandHook) listening(ctx context.Context) *events.Dispatcher {
	d := h.events.d.Load()
	if d == nil || (!events.Listening[CommandExecuted](d) && !events.Listening[CommandFailed](d)) {
		return nil
	}
	if ctx.Value(inCommandKey{}) != nil {
		return nil
	}
	return d
}

func (h *commandHook) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		d := h.listening(ctx)
		if d == nil {
			return next(ctx, cmd)
		}
		start := time.Now()
		err := next(context.WithValue(ctx, inCommandKey{}, true), cmd)
		h.dispatch(ctx, d, cmd, err, time.Since(start))
		return err
	}
}

func (h *commandHook) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []goredis.Cmder) error {
		d := h.listening(ctx)
		if d == nil {
			return next(ctx, cmds)
		}
		start := time.Now()
		err := next(context.WithValue(ctx, inCommandKey{}, true), cmds)
		took := time.Since(start)
		for _, cmd := range cmds {
			h.dispatch(ctx, d, cmd, cmd.Err(), took)
		}
		return err
	}
}

// dispatch sends the event for cmd. Listener errors do not change the
// command's result.
func (h *commandHook) dispatch(ctx context.Context, d *events.Dispatcher, cmd goredis.Cmder, err error, took time.Duration) {
	var params []any
	if args := cmd.Args(); len(args) > 1 {
		params = args[1:]
	}
	if err != nil && !errors.Is(err, goredis.Nil) {
		if events.Listening[CommandFailed](d) {
			_ = events.DispatchTo(ctx, d, CommandFailed{Command: cmd.Name(), Parameters: params, Err: err, ConnectionName: h.name})
		}
		return
	}
	if events.Listening[CommandExecuted](d) {
		_ = events.DispatchTo(ctx, d, CommandExecuted{Command: cmd.Name(), Parameters: params, Time: took, ConnectionName: h.name})
	}
}
