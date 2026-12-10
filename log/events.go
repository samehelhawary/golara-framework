package log

import (
	"context"
	"log/slog"
	"strings"

	"github.com/samehelhawary/golara-framework/events"
)

// MessageLogged is dispatched after a logger writes a record, the source
// framework's MessageLogged event; listen to it with
// events.Listen[log.MessageLogged], the source's Log::listen. It is
// dispatched through the dispatcher in ctx (or the default one) once per
// call on a logger, stack loggers included, and only for records the
// logger handles: a record below every channel's level is not logged and
// not dispatched, as in the source.
//
// Context holds the record's attributes and the shared context
// (ShareContext); ctxdata values, which the source adds in a processor,
// are not included. A listener that logs does not dispatch the event
// again.
type MessageLogged struct {
	Level   string // the level name: "info", "error", …
	Message string
	Context map[string]any
}

type loggingEventKey struct{}

// wantsLogged reports whether a MessageLogged for a record logged with
// ctx would reach a listener.
func wantsLogged(ctx context.Context) bool {
	if ctx == nil {
		return events.Listening[MessageLogged](events.Default())
	}
	return ctx.Value(loggingEventKey{}) == nil && events.Listening[MessageLogged](events.From(ctx))
}

// dispatchLogged dispatches MessageLogged for r.
func dispatchLogged(ctx context.Context, r slog.Record, shared []slog.Attr) error {
	if ctx == nil {
		ctx = context.Background()
	}
	d := events.From(ctx)
	fields := make(map[string]any, r.NumAttrs()+len(shared))
	for _, a := range shared {
		addField(fields, a)
	}
	r.Attrs(func(a slog.Attr) bool {
		addField(fields, a)
		return true
	})
	ctx = context.WithValue(ctx, loggingEventKey{}, true)
	return events.DispatchTo(ctx, d, MessageLogged{Level: strings.ToLower(LevelName(r.Level)), Message: r.Message, Context: fields})
}

func addField(m map[string]any, a slog.Attr) {
	v := a.Value.Resolve()
	if v.Kind() != slog.KindGroup {
		m[a.Key] = v.Any()
		return
	}
	group := map[string]any{}
	for _, g := range v.Group() {
		addField(group, g)
	}
	if a.Key == "" {
		for k, gv := range group {
			m[k] = gv
		}
		return
	}
	m[a.Key] = group
}

// Listen registers fn for MessageLogged on d (the default dispatcher when
// d is nil), the source framework's Log::listen.
func Listen(d *events.Dispatcher, fn func(ctx context.Context, e MessageLogged) error) {
	if d == nil {
		d = events.Default()
	}
	events.Listen(d, fn)
}
