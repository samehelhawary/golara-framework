package foundation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/strata"
)

// modelBroadcast is the broadcast event of a model event: the source
// framework's BroadcastableModelEventOccurred. Its payload is rendered
// when the model event fires, so a later change to the model, or its
// deletion, does not change what is broadcast.
type modelBroadcast struct {
	name       string
	channels   []broadcast.Channel
	payload    map[string]any
	connection string
	queue      string
}

func (e *modelBroadcast) BroadcastOn() []broadcast.Channel { return e.channels }
func (e *modelBroadcast) BroadcastAs() string              { return e.name }
func (e *modelBroadcast) BroadcastWith() map[string]any    { return e.payload }
func (e *modelBroadcast) BroadcastQueue() string           { return e.queue }
func (e *modelBroadcast) BroadcastConnections() []string {
	if e.connection == "" {
		return nil
	}
	return []string{e.connection}
}

// broadcastModelEvent delivers a Strata model broadcast through the
// broadcast manager of ctx: the application in ctx, else the manager in
// ctx or the default one. It is the function Strata calls for models
// that implement strata.BroadcastsEvents.
func broadcastModelEvent(ctx context.Context, b strata.ModelBroadcast) error {
	m := modelBroadcastManager(ctx)
	if m == nil {
		return nil
	}
	payload := b.Payload
	if payload == nil {
		model, err := modelPayload(b.Model)
		if err != nil {
			return err
		}
		payload = map[string]any{"model": model}
	}
	ev := &modelBroadcast{name: b.Name, payload: payload, connection: b.Connection, queue: b.Queue}
	for _, name := range b.Channels {
		ev.channels = append(ev.channels, broadcast.Channel{Name: name})
	}
	if !b.AfterCommit {
		return m.Queue(ctx, ev)
	}
	// After the commit there is no caller left to return the error to.
	database.AfterCommit(ctx, func(ctx context.Context) {
		if err := m.Queue(ctx, ev); err != nil {
			slog.ErrorContext(ctx, "broadcast: model event after commit", "event", b.Name, "error", err)
		}
	})
	return nil
}

func modelBroadcastManager(ctx context.Context) *broadcast.Manager {
	if a, ok := ctx.Value(appKey{}).(*App); ok && a != nil && a.broadcast != nil {
		return a.broadcast
	}
	return broadcast.From(ctx)
}

// modelPayload is the model as its JSON object, with numbers kept exact.
func modelPayload(model any) (any, error) {
	data, err := json.Marshal(model)
	if err != nil {
		return nil, fmt.Errorf("broadcast: encoding %T: %w", model, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("broadcast: encoding %T: %w", model, err)
	}
	return out, nil
}
