package redis

import (
	"context"
	"errors"

	goredis "github.com/redis/go-redis/v9"
)

// Message is one message received by Subscribe or PSubscribe.
type Message struct {
	// Channel is the channel the message was published to.
	Channel string
	// Pattern is the pattern that matched the channel (PSubscribe only).
	Pattern string
	// Payload is the message.
	Payload string
}

// Subscribe listens on channels and calls fn for each message until ctx
// is done, the source framework's Connection::subscribe. It returns
// ctx's error, or the error that ended the subscription. Channel names
// are not prefixed, as with phpredis.
func (c *Conn) Subscribe(ctx context.Context, fn func(Message), channels ...string) error {
	return c.listen(ctx, fn, false, channels)
}

// PSubscribe is Subscribe for channel patterns, the source framework's
// Connection::psubscribe.
func (c *Conn) PSubscribe(ctx context.Context, fn func(Message), patterns ...string) error {
	return c.listen(ctx, fn, true, patterns)
}

func (c *Conn) listen(ctx context.Context, fn func(Message), pattern bool, names []string) error {
	if len(names) == 0 {
		return errors.New("redis: subscribe needs a channel")
	}
	var ps *goredis.PubSub
	if pattern {
		ps = c.UniversalClient.PSubscribe(ctx, names...)
	} else {
		ps = c.UniversalClient.Subscribe(ctx, names...)
	}
	defer func() { _ = ps.Close() }()
	// Wait for the confirmation so a publish after Subscribe has started
	// listening is not lost.
	if _, err := ps.Receive(ctx); err != nil {
		return err
	}
	ch := ps.Channel()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case m, ok := <-ch:
			if !ok {
				return errors.New("redis: subscription closed")
			}
			fn(Message{Channel: m.Channel, Pattern: m.Pattern, Payload: m.Payload})
		}
	}
}
