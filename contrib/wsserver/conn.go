package wsserver

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// conn is one client connection.
type conn struct {
	srv *Server
	app *appState
	ws  *websocket.Conn
	id  string

	send      chan []byte
	done      chan struct{}
	closeOnce sync.Once

	// lastSeen is when the client last sent anything and pingSent when
	// the server's unanswered pusher:ping went out (0: none), in Unix
	// nanoseconds.
	lastSeen atomic.Int64
	pingSent atomic.Int64

	// channels maps the joined channels to the presence user ID ("" for
	// other channels), and user is the signed-in user ID; both are
	// guarded by app.mu.
	channels map[string]string
	user     string

	// node is the ID the connection's subscriptions are recorded under
	// in the PresenceStore.
	node string
}

// newSocketID returns a socket ID in the protocol's "digits.digits" form.
func newSocketID() string {
	return strconv.FormatInt(rand.Int64N(1_000_000_000), 10) + "." + strconv.FormatInt(rand.Int64N(1_000_000_000), 10)
}

// enqueue queues a message without blocking. A client whose buffer is
// full is too slow to keep up: it is disconnected so that it can
// reconnect, rather than holding up every broadcast.
func (c *conn) enqueue(msg []byte) {
	select {
	case <-c.done:
	case c.send <- msg:
	default:
		c.srv.logf("connection %s: send buffer full, closing", c.id)
		c.close(CodeReconnect, "Send buffer full")
	}
}

// close ends the connection with a close frame; it does not block.
func (c *conn) close(code int, reason string) {
	c.closeOnce.Do(func() {
		close(c.done)
		go func() { _ = c.ws.Close(websocket.StatusCode(code), reason) }()
	})
}

// presenceUsers returns the user IDs c joined presence channels as;
// app.mu must be held.
func (c *conn) presenceUsers() []string {
	var out []string
	for _, u := range c.channels {
		if u != "" {
			out = append(out, u)
		}
	}
	return out
}

// writeLoop writes queued messages and pings an idle client, closing the
// connection when the ping is not answered.
func (c *conn) writeLoop() {
	timer := time.NewTimer(c.app.PingInterval)
	defer timer.Stop()
	for {
		select {
		case <-c.done:
			return
		case msg := <-c.send:
			if err := c.write(msg); err != nil {
				c.srv.logf("connection %s: write: %v", c.id, err)
				c.close(CodeReconnect, "Write failed")
				return
			}
		case <-timer.C:
			timer.Reset(c.checkActivity())
		}
	}
}

// checkActivity pings a client that was silent for PingInterval, closes
// one that did not answer within ActivityTimeout, and returns when to
// check again.
func (c *conn) checkActivity() time.Duration {
	now := time.Now().UnixNano()
	if sent := c.pingSent.Load(); sent != 0 {
		if wait := time.Duration(sent + int64(c.app.ActivityTimeout) - now); wait > 0 {
			return wait
		}
		c.close(CodePongTimeout, "Pong reply not received in time")
		return c.app.PingInterval
	}
	idle := time.Duration(now - c.lastSeen.Load())
	if idle < c.app.PingInterval {
		return c.app.PingInterval - idle
	}
	c.pingSent.Store(now)
	if err := c.write(encodeFrame(frame{Event: "pusher:ping", Data: jsonString("{}")})); err != nil {
		c.close(CodeReconnect, "Write failed")
	}
	return c.app.ActivityTimeout
}

// write writes one message within the write timeout.
func (c *conn) write(msg []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.srv.writeTimeout)
	defer cancel()
	c.srv.debugFrame("send", c.id, msg)
	return c.ws.Write(ctx, websocket.MessageText, msg)
}

// readLoop reads and handles the client's messages until the
// connection ends.
func (c *conn) readLoop(ctx context.Context) {
	for {
		typ, data, err := c.ws.Read(ctx)
		if err != nil {
			return
		}
		c.lastSeen.Store(time.Now().UnixNano())
		c.pingSent.Store(0)
		if typ != websocket.MessageText {
			continue
		}
		c.srv.debugFrame("receive", c.id, data)
		c.handle(ctx, data)
	}
}

// handle dispatches one client message.
func (c *conn) handle(ctx context.Context, data []byte) {
	var in incoming
	if err := json.Unmarshal(data, &in); err != nil || in.Event == "" {
		c.enqueue(errorFrame(CodeUnauthorized, "Invalid message format"))
		return
	}
	switch in.Event {
	case "pusher:ping":
		c.enqueue(encodeFrame(frame{Event: "pusher:pong", Data: jsonString("{}")}))
	case "pusher:pong":
	case "pusher:subscribe":
		c.subscribe(ctx, in.Data)
	case "pusher:unsubscribe":
		var d subscribeData
		_ = json.Unmarshal(in.Data, &d)
		if user, ok := c.app.leave(c, d.Channel); ok && c.srv.store != nil {
			c.srv.leaveShared(ctx, c.node, c.app.ID, d.Channel, user)
		}
	case "pusher:signin":
		c.signin(in.Data)
	default:
		if strings.HasPrefix(in.Event, "client-") {
			c.clientEvent(ctx, in)
			return
		}
		c.enqueue(errorFrame(CodeUnauthorized, "Unknown event "+in.Event))
	}
}

// subscribe joins a channel after checking its authorization.
func (c *conn) subscribe(ctx context.Context, raw json.RawMessage) {
	var d subscribeData
	if err := json.Unmarshal(raw, &d); err != nil || !validChannel(d.Channel) {
		c.enqueue(errorFrame(CodeUnauthorized, "Invalid channel name"))
		return
	}
	kind := kindOf(d.Channel)
	var (
		user string
		info json.RawMessage
	)
	switch kind {
	case private, encrypted:
		if !validAuth(&c.app.App, d.Auth, c.id+":"+d.Channel) {
			c.enqueue(errorFrame(CodeUnauthorized, "Connection is unauthorized"))
			return
		}
	case presence:
		if !validAuth(&c.app.App, d.Auth, c.id+":"+d.Channel+":"+d.ChannelData) {
			c.enqueue(errorFrame(CodeUnauthorized, "Connection is unauthorized"))
			return
		}
		user = userID(json.RawMessage(d.ChannelData))
		if user == "" {
			c.enqueue(errorFrame(CodeUnauthorized, "channel_data needs a user_id"))
			return
		}
		var cd struct {
			UserInfo json.RawMessage `json:"user_info"`
		}
		_ = json.Unmarshal([]byte(d.ChannelData), &cd)
		info = cd.UserInfo
	}
	snap, ok := c.app.join(c, d.Channel, user, info)
	if !ok {
		return
	}
	data := jsonString("{}")
	if snap != nil {
		data = jsonOf(snap)
	}
	if c.srv.store != nil {
		// The store has the cluster's members; events of the channel may
		// reach the client before subscription_succeeded meanwhile.
		if data, ok = c.srv.joinShared(ctx, c, d.Channel, user, info); !ok {
			return
		}
	}
	c.enqueue(encodeFrame(frame{Event: "pusher_internal:subscription_succeeded", Channel: d.Channel, Data: data}))
}

// signin authenticates the user of the connection: the user data signed
// as "socket_id::user::user_data".
func (c *conn) signin(raw json.RawMessage) {
	var d signinData
	_ = json.Unmarshal(raw, &d)
	id := userID(json.RawMessage(d.UserData))
	if id == "" || !validAuth(&c.app.App, d.Auth, c.id+"::user::"+d.UserData) {
		c.enqueue(errorFrame(CodeUnauthorized, "Connection is unauthorized"))
		return
	}
	c.app.mu.Lock()
	c.user = id
	c.app.mu.Unlock()
	c.enqueue(encodeFrame(frame{Event: "pusher:signin_success", Data: jsonOf(map[string]string{"user_data": d.UserData})}))
}

// clientEvent relays a client- event to the other subscribers of a
// private or presence channel the sender joined.
func (c *conn) clientEvent(ctx context.Context, in incoming) {
	switch {
	case !c.app.EnableClientMessages:
		c.enqueue(errorFrame(CodeUnauthorized, "Client events are not enabled"))
		return
	case kindOf(in.Channel) == public:
		c.enqueue(errorFrame(CodeUnauthorized, "Client events need a private or presence channel"))
		return
	}
	user, ok := c.app.subscribed(c, in.Channel)
	if !ok {
		c.enqueue(errorFrame(CodeUnauthorized, "Client events need a subscription to the channel"))
		return
	}
	err := c.srv.publish(ctx, envelope{App: c.app.ID, Type: typeEvent, Channels: []string{in.Channel},
		Event: in.Event, Data: in.Data, UserID: user, Except: c.id})
	if err != nil {
		c.srv.logf("client event: %v", err)
	}
}
