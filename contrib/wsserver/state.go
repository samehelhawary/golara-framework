package wsserver

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
)

// appState is an application's live state: its connections and its
// occupied channels.
type appState struct {
	App

	// shared is set when a PresenceStore keeps the presence members:
	// the server then announces member_added and member_removed itself,
	// and join returns no snapshot.
	shared bool

	mu       sync.RWMutex
	conns    map[string]*conn
	channels map[string]*channelState
}

// channelState is an occupied channel: its subscribers and, for a
// presence channel, its members.
type channelState struct {
	subs    map[*conn]struct{}
	members map[string]*member
}

// member is a presence channel user: the info of its first connection
// and how many of its connections joined.
type member struct {
	info  json.RawMessage
	count int
}

func newAppState(a App) *appState {
	return &appState{App: a.withDefaults(), conns: map[string]*conn{}, channels: map[string]*channelState{}}
}

// addConn registers a connection unless the application is full.
func (a *appState) addConn(c *conn) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.MaxConnections > 0 && len(a.conns) >= a.MaxConnections {
		return false
	}
	// Read under a.mu: a restart that changes the node ID closes the
	// connections registered before, and this one sees the new ID.
	c.node = c.srv.presenceNode()
	a.conns[c.id] = c
	return true
}

// removeConn leaves every channel of c and forgets it. It returns the
// channels c had joined, with the presence user IDs.
func (a *appState) removeConn(c *conn) map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	left := make(map[string]string, len(c.channels))
	for name, user := range c.channels {
		left[name] = user
		a.leaveLocked(c, name)
	}
	delete(a.conns, c.id)
	return left
}

// presenceSnapshot is the data of a presence subscription_succeeded.
type presenceSnapshot struct {
	Presence struct {
		IDs   []string                   `json:"ids"`
		Hash  map[string]json.RawMessage `json:"hash"`
		Count int                        `json:"count"`
	} `json:"presence"`
}

// join subscribes c to a channel. For a presence channel, user and info
// identify the member: the other subscribers hear member_added when the
// user had no connection there yet. It returns the presence members
// (nil for other channels, and when the application is shared) and false
// when c was already subscribed.
func (a *appState) join(c *conn, name, user string, info json.RawMessage) (*presenceSnapshot, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := c.channels[name]; ok {
		return nil, false
	}
	ch := a.channels[name]
	if ch == nil {
		ch = &channelState{subs: map[*conn]struct{}{}}
		a.channels[name] = ch
	}
	ch.subs[c] = struct{}{}
	c.channels[name] = user
	if kindOf(name) != presence {
		return nil, true
	}
	return a.addMemberLocked(c, ch, name, user, info), true
}

// addMemberLocked counts a connection of a presence member and, unless
// the application is shared, announces a new member and returns the
// members.
func (a *appState) addMemberLocked(c *conn, ch *channelState, name, user string, info json.RawMessage) *presenceSnapshot {
	if ch.members == nil {
		ch.members = map[string]*member{}
	}
	m := ch.members[user]
	if m == nil {
		m = &member{info: info}
		ch.members[user] = m
	}
	m.count++
	if a.shared {
		return nil
	}
	if m.count == 1 {
		added := encodeFrame(frame{Event: "pusher_internal:member_added", Channel: name,
			Data: jsonOf(struct {
				UserID   string          `json:"user_id"`
				UserInfo json.RawMessage `json:"user_info,omitempty"`
			}{user, info})})
		for s := range ch.subs {
			if s != c {
				s.enqueue(added)
			}
		}
	}
	members := make(map[string]json.RawMessage, len(ch.members))
	for id, m := range ch.members {
		members[id] = m.info
	}
	return snapshotOf(members)
}

// snapshotOf is the presence data of members: user ID to user_info.
func snapshotOf(members map[string]json.RawMessage) *presenceSnapshot {
	snap := &presenceSnapshot{}
	snap.Presence.Hash = make(map[string]json.RawMessage, len(members))
	for id, info := range members {
		snap.Presence.IDs = append(snap.Presence.IDs, id)
		snap.Presence.Hash[id] = orNull(info)
	}
	slices.Sort(snap.Presence.IDs)
	snap.Presence.Count = len(members)
	return snap
}

// leave unsubscribes c from a channel. It returns the presence user ID
// c had joined as, and false when c was not subscribed.
func (a *appState) leave(c *conn, name string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	user, ok := c.channels[name]
	a.leaveLocked(c, name)
	return user, ok
}

func (a *appState) leaveLocked(c *conn, name string) {
	user, ok := c.channels[name]
	if !ok {
		return
	}
	delete(c.channels, name)
	ch := a.channels[name]
	if ch == nil {
		return
	}
	delete(ch.subs, c)
	if m := ch.members[user]; m != nil {
		m.count--
		if m.count <= 0 {
			delete(ch.members, user)
		}
		if m.count <= 0 && !a.shared {
			removed := encodeFrame(frame{Event: "pusher_internal:member_removed", Channel: name,
				Data: jsonOf(struct {
					UserID string `json:"user_id"`
				}{user})})
			for s := range ch.subs {
				s.enqueue(removed)
			}
		}
	}
	if len(ch.subs) == 0 {
		delete(a.channels, name)
	}
}

// subscribed reports whether c joined a channel.
func (a *appState) subscribed(c *conn, name string) (user string, ok bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	user, ok = c.channels[name]
	return user, ok
}

// deliver sends an event to the subscribers of each channel, except the
// connection with socket ID except.
func (a *appState) deliver(channels []string, event string, data json.RawMessage, userID, except string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, name := range channels {
		ch := a.channels[name]
		if ch == nil {
			continue
		}
		msg := encodeFrame(frame{Event: event, Channel: name, Data: data, UserID: userID})
		for s := range ch.subs {
			if s.id != except {
				s.enqueue(msg)
			}
		}
	}
}

// terminate closes the connections of a user: signed in, or a member of
// a presence channel.
func (a *appState) terminate(user string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, c := range a.conns {
		if c.user == user || slices.Contains(c.presenceUsers(), user) {
			c.close(CodeUnauthorized, "Connection terminated by the server")
		}
	}
}

// ChannelInfo describes an occupied channel.
type ChannelInfo struct {
	// Name is the channel name.
	Name string
	// Subscriptions is the number of subscribed connections.
	Subscriptions int
	// Users is the number of distinct users of a presence channel.
	Users int
}

// channelInfos lists the occupied channels whose names start with prefix,
// sorted by name.
func (a *appState) channelInfos(prefix string) []ChannelInfo {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]ChannelInfo, 0, len(a.channels))
	for name, ch := range a.channels {
		if strings.HasPrefix(name, prefix) {
			out = append(out, ChannelInfo{Name: name, Subscriptions: len(ch.subs), Users: len(ch.members)})
		}
	}
	slices.SortFunc(out, func(x, y ChannelInfo) int { return strings.Compare(x.Name, y.Name) })
	return out
}

// users lists the user IDs of a presence channel, sorted.
func (a *appState) users(name string) []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	ch := a.channels[name]
	if ch == nil {
		return []string{}
	}
	ids := make([]string, 0, len(ch.members))
	for id := range ch.members {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// stats counts the connections and channels.
func (a *appState) stats() AppStats {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return AppStats{ID: a.ID, Connections: len(a.conns), Channels: len(a.channels)}
}

// closeAll closes every connection.
func (a *appState) closeAll(code int, reason string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, c := range a.conns {
		c.close(code, reason)
	}
}

// dropAll closes every connection without a close handshake.
func (a *appState) dropAll() {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, c := range a.conns {
		_ = c.ws.CloseNow()
	}
}
