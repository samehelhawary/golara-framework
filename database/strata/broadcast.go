package strata

import (
	"context"
	"fmt"
	"sync/atomic"
)

// Model broadcasting (the source framework's BroadcastsEvents trait).
//
// This file is the contract: Strata decides when a model event is
// broadcast and what it carries; the application delivers it through
// its broadcast manager (foundation installs the broadcaster with
// SetModelBroadcaster when it boots). A model opts in by implementing
// BroadcastsEvents on its pointer type:
//
//	func (p *Post) BroadcastOn(event string) []string {
//		return []string{"private-" + strata.ModelChannel(p), "posts"}
//	}
//
// Channel names are used as given: prefix a private channel with
// "private-" and a presence channel with "presence-".
//
// It then broadcasts after its created, updated, deleted, trashed (soft
// deletes) and restored events, in that model event's place: after the
// hook method and the listeners, and not at all under WithoutEvents or
// WithoutBroadcasting. Models that do not implement it pay nothing: the
// check is made once per model type.

// BroadcastsEvents is implemented by models that broadcast their events.
// BroadcastOn returns the channel names for the event ("created",
// "updated", "deleted", "trashed", "restored"); no channels means no
// broadcast, as in the source.
type BroadcastsEvents interface {
	BroadcastOn(event string) []string
}

// BroadcastNamer overrides the broadcast name; the default is the model
// name followed by the studly event ("PostCreated"), the source's
// BroadcastableModelEventOccurred::broadcastAs.
type BroadcastNamer interface {
	BroadcastAs(event string) string
}

// BroadcastPayloader overrides the payload; the default is {"model": m},
// serialized like the model's own JSON.
type BroadcastPayloader interface {
	BroadcastWith(event string) map[string]any
}

// BroadcastConnectioner names the broadcast connection (the source's
// broadcastConnection).
type BroadcastConnectioner interface{ BroadcastConnection() string }

// BroadcastQueuer names the broadcast queue (the source's broadcastQueue).
type BroadcastQueuer interface{ BroadcastQueue() string }

// BroadcastAfterCommitter asks for the broadcast to wait for the
// surrounding transaction to commit (the source's broadcastAfterCommit).
type BroadcastAfterCommitter interface{ BroadcastAfterCommit() bool }

// ModelBroadcast is one model event to broadcast, handed to the
// broadcaster installed with SetModelBroadcaster.
type ModelBroadcast struct {
	// Event is the model event: Created, Updated, Deleted, Trashed or
	// Restored. Event.String gives its name ("created").
	Event Event
	// Name is the broadcast name (BroadcastAs, default "PostCreated").
	Name string
	// Channels are the channel names from BroadcastOn.
	Channels []string
	// Payload is BroadcastWith's payload, or nil for the default
	// {"model": Model}.
	Payload map[string]any
	// Model is the model, a T.
	Model any
	// Connection and Queue are the broadcast connection and queue ("" for
	// the defaults); AfterCommit asks to broadcast after the transaction
	// in ctx commits.
	Connection, Queue string
	AfterCommit       bool
}

// ModelBroadcaster delivers model broadcasts.
type ModelBroadcaster func(ctx context.Context, b ModelBroadcast) error

var modelBroadcaster atomic.Pointer[ModelBroadcaster]

// SetModelBroadcaster installs the function that delivers model
// broadcasts and returns the previous one; nil turns model broadcasting
// off. An application installs one when it boots; without an application
// there is none.
func SetModelBroadcaster(fn ModelBroadcaster) ModelBroadcaster {
	var prev *ModelBroadcaster
	if fn == nil {
		prev = modelBroadcaster.Swap(nil)
	} else {
		prev = modelBroadcaster.Swap(&fn)
	}
	if prev == nil {
		return nil
	}
	return *prev
}

type withoutBroadcastingKey struct{}

// WithoutBroadcasting returns a context in which model events are not
// broadcast, while their hooks and listeners still run (the source's
// Model::withoutBroadcasting).
func WithoutBroadcasting(ctx context.Context) context.Context {
	return context.WithValue(ctx, withoutBroadcastingKey{}, true)
}

// broadcastEvents has bit e set for the events models broadcast.
const broadcastEvents = 1<<Created | 1<<Updated | 1<<Deleted | 1<<Trashed | 1<<Restored

// isBroadcaster reports whether T implements BroadcastsEvents.
func isBroadcaster[T any]() bool {
	_, ok := any(*new(T)).(BroadcastsEvents)
	return ok
}

// broadcastModel broadcasts event e of m when it is a broadcast event, a
// broadcaster is installed and ctx allows it. The caller has checked
// that T implements BroadcastsEvents.
func broadcastModel[T any](ctx context.Context, e Event, m T) error {
	if broadcastEvents&(1<<e) == 0 {
		return nil
	}
	fn := modelBroadcaster.Load()
	if fn == nil {
		return nil
	}
	if off, _ := ctx.Value(withoutBroadcastingKey{}).(bool); off {
		return nil
	}
	b, ok := newModelBroadcast(e, m)
	if !ok {
		return nil
	}
	return (*fn)(ctx, b)
}

// newModelBroadcast builds the broadcast of event for m; ok is false when
// the model names no channels for it.
func newModelBroadcast[T any](e Event, m T) (ModelBroadcast, bool) {
	event := e.String()
	var v any = m
	channels := v.(BroadcastsEvents).BroadcastOn(event)
	if len(channels) == 0 {
		return ModelBroadcast{}, false
	}
	b := ModelBroadcast{Event: e, Channels: channels, Model: m}
	if n, ok := v.(BroadcastNamer); ok {
		b.Name = n.BroadcastAs(event)
	}
	if b.Name == "" {
		b.Name = modelName[T]() + studlyEvent(event)
	}
	if p, ok := v.(BroadcastPayloader); ok {
		b.Payload = p.BroadcastWith(event)
	}
	if c, ok := v.(BroadcastConnectioner); ok {
		b.Connection = c.BroadcastConnection()
	}
	if q, ok := v.(BroadcastQueuer); ok {
		b.Queue = q.BroadcastQueue()
	}
	if a, ok := v.(BroadcastAfterCommitter); ok {
		b.AfterCommit = a.BroadcastAfterCommit()
	}
	return b, true
}

// studlyEvent upper-cases the first letter of a model event name.
func studlyEvent(event string) string {
	if event == "" || event[0] < 'a' || event[0] > 'z' {
		return event
	}
	return string(event[0]-'a'+'A') + event[1:]
}

// ModelChannel returns the model's own channel name, "<Model>.<key>"
// ("Post.1"): the source's broadcastChannel, with the model name in
// place of the PHP class name. It has no prefix: return
// "private-"+ModelChannel(m) from BroadcastOn for the source's default
// of broadcasting on the model's private channel.
func ModelChannel[T any](m T) string {
	return modelName[T]() + "." + fmt.Sprint(Key(m))
}
