package events

import (
	"context"
	"sync"
)

// BroadcastFunc hands a dispatched event to broadcasting (the broadcast
// package installs it). It runs before the event's listeners; its error
// stops the dispatch and is returned, as the source framework's dispatcher
// lets broadcasting exceptions through.
type BroadcastFunc func(ctx context.Context, event any) error

// broadcastHook is the installed broadcasting: match reports whether an
// event is broadcast (an interface check), and types caches that answer per
// event type for the typed dispatch path.
type broadcastHook struct {
	match func(event any) bool
	fn    BroadcastFunc
	types sync.Map // type key -> bool
}

// UseBroadcast installs broadcasting: every dispatched event for which
// match reports true is handed to fn before its listeners run, the source
// framework's ShouldBroadcast check in Dispatcher::dispatch. match must be
// a type check (an interface assertion): it is also asked about the zero
// value of an event type, once per type, so typed dispatches of other
// types stay on the fast path. Faked, deferred and after-commit events are
// broadcast when (and if) their listeners run. A nil fn removes it.
func (d *Dispatcher) UseBroadcast(match func(event any) bool, fn BroadcastFunc) {
	if fn == nil || match == nil {
		d.broadcast.Store(nil)
		return
	}
	d.broadcast.Store(&broadcastHook{match: match, fn: fn})
}

// broadcasts reports whether events of type E are broadcast.
func broadcasts[E any](d *Dispatcher) bool {
	h := d.broadcast.Load()
	if h == nil {
		return false
	}
	k := typeKey[E]()
	if v, ok := h.types.Load(k); ok {
		b, _ := v.(bool)
		return b
	}
	var zero E
	b := h.match(any(zero))
	h.types.Store(k, b)
	return b
}
