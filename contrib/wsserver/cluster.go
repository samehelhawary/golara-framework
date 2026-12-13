package wsserver

import (
	"context"
	"encoding/json"
	"time"
)

// Defaults of the node heartbeat of a server with a PresenceStore.
const (
	// DefaultHeartbeat is how often a node renews its heartbeat and
	// looks for dead nodes.
	DefaultHeartbeat = 10 * time.Second
	// DefaultNodeTTL is how long a heartbeat lives: a node silent for
	// that long counts as dead, and its members leave.
	DefaultNodeTTL = 30 * time.Second
)

// storeTimeout bounds one PresenceStore call.
const storeTimeout = 5 * time.Second

// WithPresenceStore shares the presence members and the channel counts
// of the HTTP API with the other server processes using st, such as
// RedisPresenceStore: a user connected through two processes is one
// member, and the HTTP API answers for the whole cluster. Use it with
// WithPubSub, which carries the member_added and member_removed events.
// The server then renews a heartbeat in st and removes the members of
// processes whose heartbeat expired (see WithHeartbeat); Run does it,
// and so does Subscribe when you serve Handler yourself.
func WithPresenceStore(st PresenceStore) Option { return func(s *Server) { s.store = st } }

// WithHeartbeat sets how often the server renews its heartbeat in the
// PresenceStore and removes dead nodes (DefaultHeartbeat), and how long
// a heartbeat lives (DefaultNodeTTL). ttl should be a few intervals.
func WithHeartbeat(interval, ttl time.Duration) Option {
	return func(s *Server) { s.heartbeat, s.nodeTTL = interval, ttl }
}

// presenceNode returns the node ID the server's subscriptions are
// recorded under in the PresenceStore.
func (s *Server) presenceNode() string {
	s.nodeMu.Lock()
	defer s.nodeMu.Unlock()
	return s.storeNode
}

func storeContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
}

// joinShared records a subscription in the PresenceStore, announces a
// new member to the whole cluster and returns the data of
// subscription_succeeded. It returns false when the store failed: the
// connection then leaves the channel locally and is closed, so that the
// client reconnects and subscribes again.
func (s *Server) joinShared(ctx context.Context, c *conn, name, user string, info json.RawMessage) (json.RawMessage, bool) {
	if !s.registered.Load() {
		// Without a heartbeat, another node would take this one for dead
		// and remove the subscription.
		s.tick(ctx)
	}
	sctx, cancel := storeContext(ctx)
	defer cancel()
	first, members, err := s.store.Join(sctx, c.node, PresenceMember{App: c.app.ID, Channel: name, UserID: user}, info)
	if err != nil {
		s.storeFailed("join", err)
		c.app.leave(c, name)
		c.close(CodeUnavailable, "Presence state unavailable")
		return nil, false
	}
	if user == "" {
		return jsonString("{}"), true
	}
	if first {
		data := jsonOf(struct {
			UserID   string          `json:"user_id"`
			UserInfo json.RawMessage `json:"user_info,omitempty"`
		}{user, info})
		s.announce(sctx, envelope{App: c.app.ID, Type: typeEvent, Channels: []string{name},
			Event: "pusher_internal:member_added", Data: data, Except: c.id})
	}
	return jsonOf(snapshotOf(members)), true
}

// leaveShared forgets a subscription of the node in the PresenceStore
// and announces a member that left the cluster.
func (s *Server) leaveShared(ctx context.Context, node, app, name, user string) {
	sctx, cancel := storeContext(ctx)
	defer cancel()
	last, err := s.store.Leave(sctx, node, PresenceMember{App: app, Channel: name, UserID: user})
	if err != nil {
		s.storeFailed("leave", err)
		return
	}
	if last {
		s.memberRemoved(sctx, PresenceMember{App: app, Channel: name, UserID: user})
	}
}

// memberRemoved tells every node's subscribers that a member left.
func (s *Server) memberRemoved(ctx context.Context, m PresenceMember) {
	s.announce(ctx, envelope{App: m.App, Type: typeEvent, Channels: []string{m.Channel},
		Event: "pusher_internal:member_removed", Data: jsonOf(struct {
			UserID string `json:"user_id"`
		}{m.UserID})})
}

func (s *Server) announce(ctx context.Context, env envelope) {
	if err := s.publish(ctx, env); err != nil {
		s.logger.Warn("wsserver: publishing a presence event failed", "event", env.Event, "error", err)
	}
}

// storeFailed logs a PresenceStore failure and marks the node's state as
// unreliable: the next heartbeat starts the node over (see restart).
func (s *Server) storeFailed(op string, err error) {
	s.logger.Warn("wsserver: presence store "+op+" failed", "error", err)
	s.dirty.Store(true)
}

// maintain renews the node's heartbeat and removes dead nodes every
// heartbeat interval until ctx is done.
func (s *Server) maintain(ctx context.Context) {
	t := time.NewTicker(s.heartbeat)
	defer t.Stop()
	for {
		s.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// tick renews the heartbeat, starts the node over when its state in the
// store may be wrong, and removes dead nodes.
func (s *Server) tick(ctx context.Context) {
	s.tickMu.Lock()
	defer s.tickMu.Unlock()
	sctx, cancel := storeContext(ctx)
	defer cancel()
	node := s.presenceNode()
	alive, err := s.store.Heartbeat(sctx, node, s.nodeTTL)
	if err != nil {
		s.logger.Warn("wsserver: presence heartbeat failed", "error", err)
		return
	}
	registered := s.registered.Swap(true)
	if (registered && !alive) || s.dirty.Swap(false) {
		s.restart(sctx, node)
	}
	s.sweep(sctx)
}

// restart starts the node over under a new node ID, after its heartbeat
// expired (other nodes may have removed its members) or a store call
// failed (its counts may be wrong). The connections are closed with
// CodeReconnect: their clients reconnect and subscribe again, recorded
// under the new ID, while the entries of the old ID are removed as those
// of a dead node.
func (s *Server) restart(ctx context.Context, old string) {
	s.logger.Warn("wsserver: presence state of this node was lost, reconnecting its clients", "node", old)
	s.nodeMu.Lock()
	s.storeNode = newSocketID()
	node := s.storeNode
	s.nodeMu.Unlock()
	if _, err := s.store.Heartbeat(ctx, node, s.nodeTTL); err != nil {
		s.dirty.Store(true)
	}
	if err := s.store.Forget(ctx, old); err != nil {
		s.logger.Warn("wsserver: presence store forget failed", "error", err)
	}
	for _, a := range s.byID {
		a.closeAll(CodeReconnect, "Server state was reset")
	}
}

// sweep removes the subscriptions of the dead nodes and announces the
// members that thereby left.
func (s *Server) sweep(ctx context.Context) {
	dead, err := s.store.DeadNodes(ctx)
	if err != nil {
		s.logger.Warn("wsserver: listing dead nodes failed", "error", err)
		return
	}
	for _, node := range dead {
		s.removeNode(ctx, node)
	}
}

func (s *Server) removeNode(ctx context.Context, node string) {
	left, err := s.store.RemoveNode(ctx, node)
	if err != nil {
		s.logger.Warn("wsserver: removing a dead node failed", "node", node, "error", err)
	}
	for _, m := range left {
		if s.byID[m.App] != nil {
			s.memberRemoved(ctx, m)
		}
	}
}

// retire ends the node's heartbeat and removes what remains of its
// subscriptions, when the server shuts down.
func (s *Server) retire(ctx context.Context) {
	sctx, cancel := storeContext(ctx)
	defer cancel()
	node := s.presenceNode()
	if err := s.store.Forget(sctx, node); err != nil {
		s.logger.Warn("wsserver: presence store forget failed", "error", err)
		return
	}
	s.removeNode(sctx, node)
}

// channelInfos lists an application's occupied channels: the cluster's
// with a PresenceStore, else this process's.
func (s *Server) channelInfos(ctx context.Context, a *appState, prefix string) ([]ChannelInfo, error) {
	if s.store == nil {
		return a.channelInfos(prefix), nil
	}
	return s.store.Channels(ctx, a.ID, prefix)
}

// channelInfo describes one channel (zero when it is not occupied).
func (s *Server) channelInfo(ctx context.Context, a *appState, name string) (ChannelInfo, error) {
	infos, err := s.channelInfos(ctx, a, name)
	for _, ci := range infos {
		if ci.Name == name {
			return ci, err
		}
	}
	return ChannelInfo{}, err
}

// users lists the user IDs of a presence channel, sorted.
func (s *Server) users(ctx context.Context, a *appState, name string) ([]string, error) {
	if s.store == nil {
		return a.users(name), nil
	}
	members, err := s.store.Members(ctx, a.ID, name)
	if err != nil {
		return nil, err
	}
	return snapshotOf(members).Presence.IDs, nil
}
