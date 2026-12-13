package wsserver

import (
	"context"
	"encoding/json"
	"time"

	"github.com/samehelhawary/golara-framework/redis"
)

// PubSub carries events between server processes. Publish sends a
// message to every subscriber, the publishing process included;
// Subscribe calls fn for each message until ctx is done.
type PubSub interface {
	Publish(ctx context.Context, message []byte) error
	Subscribe(ctx context.Context, fn func(message []byte)) error
}

// DefaultChannel is the Redis channel of RedisPubSub when none is given.
const DefaultChannel = "golara-websockets"

// RedisPubSub returns a PubSub over a Redis channel (DefaultChannel when
// channel is "") of a Redis connection.
func RedisPubSub(conn *redis.Conn, channel string) PubSub {
	if channel == "" {
		channel = DefaultChannel
	}
	return &redisPubSub{conn: conn, channel: channel}
}

type redisPubSub struct {
	conn    *redis.Conn
	channel string
}

func (r *redisPubSub) Publish(ctx context.Context, message []byte) error {
	return r.conn.Publish(ctx, r.channel, message).Err()
}

func (r *redisPubSub) Subscribe(ctx context.Context, fn func([]byte)) error {
	return r.conn.Subscribe(ctx, func(m redis.Message) { fn([]byte(m.Payload)) }, r.channel)
}

// Envelope types.
const (
	typeEvent     = "event"
	typeTerminate = "terminate"
)

// envelope is an action every process applies to its own connections:
// an event to deliver, or a user whose connections to close.
type envelope struct {
	Node     string          `json:"node"`
	App      string          `json:"app"`
	Type     string          `json:"type"`
	Channels []string        `json:"channels,omitempty"`
	Event    string          `json:"event,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
	UserID   string          `json:"user_id,omitempty"`
	Except   string          `json:"except,omitempty"`
}

// publish applies env to this process's connections and, with a PubSub,
// sends it to the other processes.
func (s *Server) publish(ctx context.Context, env envelope) error {
	s.apply(env)
	if s.pubsub == nil {
		return nil
	}
	env.Node = s.node
	b, err := json.Marshal(env)
	if err != nil {
		return err
	}
	return s.pubsub.Publish(ctx, b)
}

// apply delivers an envelope to this process's connections.
func (s *Server) apply(env envelope) {
	a := s.byID[env.App]
	if a == nil {
		return
	}
	switch env.Type {
	case typeEvent:
		a.deliver(env.Channels, env.Event, env.Data, env.UserID, env.Except)
	case typeTerminate:
		a.terminate(env.UserID)
	}
}

// Subscribe receives the envelopes the other processes publish, until
// ctx is done, resubscribing after a failure. With a PresenceStore it
// also renews the node's heartbeat and removes dead nodes. Run calls it;
// call it when serving Handler yourself with a PubSub or a
// PresenceStore.
func (s *Server) Subscribe(ctx context.Context) error {
	if s.store != nil {
		if s.pubsub == nil {
			s.maintain(ctx)
			return ctx.Err()
		}
		go s.maintain(ctx)
	}
	if s.pubsub == nil {
		return nil
	}
	for {
		err := s.pubsub.Subscribe(ctx, func(msg []byte) {
			var env envelope
			if json.Unmarshal(msg, &env) != nil || env.Node == s.node {
				return
			}
			s.apply(env)
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.logger.Warn("wsserver: pub/sub subscription ended, retrying", "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
