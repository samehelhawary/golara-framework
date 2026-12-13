package wsserver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"
)

// PresenceStore keeps the state several server processes (nodes) share
// when they scale out: the members of presence channels and the
// subscription counts the HTTP API reports. Every operation is atomic,
// so that a user connected through two nodes is one member: Join tells
// whether it was the user's first connection to the channel in the whole
// cluster and Leave whether it was the last.
//
// Nodes keep themselves alive with Heartbeat; the entries of a node
// whose heartbeat expired are removed by RemoveNode, which any node
// calls for the DeadNodes it finds.
//
// RedisPresenceStore shares the state through Redis; NewMemoryPresenceStore
// shares it between the servers of one process, for tests.
type PresenceStore interface {
	// Join records a subscription of a connection through node. For a
	// presence channel (Member.UserID set) it returns whether this is the
	// user's first connection to the channel and the channel's members
	// afterwards, the new one included.
	Join(ctx context.Context, node string, m PresenceMember, info json.RawMessage) (first bool, members map[string]json.RawMessage, err error)
	// Leave forgets a subscription Join recorded and, for a presence
	// channel, reports whether it was the user's last connection. A
	// subscription that is not recorded (its node was removed) is
	// ignored.
	Leave(ctx context.Context, node string, m PresenceMember) (last bool, err error)
	// Channels lists an application's occupied channels whose names
	// start with prefix, sorted by name, with their subscription and
	// user counts.
	Channels(ctx context.Context, app, prefix string) ([]ChannelInfo, error)
	// Members returns the members of a presence channel: user ID to
	// user_info (null when the member has none).
	Members(ctx context.Context, app, channel string) (map[string]json.RawMessage, error)
	// Heartbeat marks node alive for ttl. It reports whether the node's
	// previous heartbeat was still alive: false the first time, and when
	// the node was silent for longer than ttl.
	Heartbeat(ctx context.Context, node string, ttl time.Duration) (alive bool, err error)
	// Forget ends the heartbeat of node, which then counts as dead.
	Forget(ctx context.Context, node string) error
	// DeadNodes lists the nodes that joined channels and whose heartbeat
	// expired.
	DeadNodes(ctx context.Context) ([]string, error)
	// RemoveNode removes the subscriptions of a dead node and returns the
	// presence members that thereby left their channels. It removes
	// nothing while the node is alive.
	RemoveNode(ctx context.Context, node string) ([]PresenceMember, error)
}

// PresenceMember is a subscription of a PresenceStore: an application's
// channel and, for a presence channel, the member's user ID.
type PresenceMember struct {
	App, Channel, UserID string
}

// memoryStore is a PresenceStore in memory.
type memoryStore struct {
	mu    sync.Mutex
	now   func() time.Time
	alive map[string]time.Time // node -> heartbeat expiry
	nodes map[string]*memNode  // nodes that joined channels
	apps  map[string]map[string]*memChannel
}

// memNode is what a node joined: per channel, its subscriptions and
// its members' connections.
type memNode struct {
	subs  map[memKey]int
	users map[memKey]map[string]int
}

type memKey struct{ app, channel string }

// memChannel is a channel's cluster-wide state.
type memChannel struct {
	subs  int
	info  map[string]json.RawMessage
	conns map[string]int
}

// NewMemoryPresenceStore returns a PresenceStore in memory, which the
// servers of one process share as if they were nodes of a cluster: give
// it to each with WithPresenceStore (and a shared PubSub with
// WithPubSub) to test scaling without Redis.
func NewMemoryPresenceStore() PresenceStore {
	return &memoryStore{now: time.Now, alive: map[string]time.Time{}, nodes: map[string]*memNode{},
		apps: map[string]map[string]*memChannel{}}
}

func (s *memoryStore) Join(_ context.Context, node string, m PresenceMember, info json.RawMessage) (bool, map[string]json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := memKey{m.App, m.Channel}
	n := s.nodes[node]
	if n == nil {
		n = &memNode{subs: map[memKey]int{}, users: map[memKey]map[string]int{}}
		s.nodes[node] = n
	}
	n.subs[k]++
	channels := s.apps[m.App]
	if channels == nil {
		channels = map[string]*memChannel{}
		s.apps[m.App] = channels
	}
	ch := channels[m.Channel]
	if ch == nil {
		ch = &memChannel{info: map[string]json.RawMessage{}, conns: map[string]int{}}
		channels[m.Channel] = ch
	}
	ch.subs++
	if m.UserID == "" {
		return false, nil, nil
	}
	if n.users[k] == nil {
		n.users[k] = map[string]int{}
	}
	n.users[k][m.UserID]++
	ch.conns[m.UserID]++
	if _, ok := ch.info[m.UserID]; !ok {
		ch.info[m.UserID] = orNull(info)
	}
	members := make(map[string]json.RawMessage, len(ch.info))
	for id, i := range ch.info {
		members[id] = i
	}
	return ch.conns[m.UserID] == 1, members, nil
}

func (s *memoryStore) Leave(_ context.Context, node string, m PresenceMember) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := memKey{m.App, m.Channel}
	n := s.nodes[node]
	if n == nil || n.subs[k] == 0 {
		return false, nil
	}
	if n.subs[k]--; n.subs[k] == 0 {
		delete(n.subs, k)
	}
	ch := s.apps[m.App][m.Channel]
	ch.subs--
	defer s.dropEmpty(k)
	if m.UserID == "" || n.users[k][m.UserID] == 0 {
		return false, nil
	}
	if n.users[k][m.UserID]--; n.users[k][m.UserID] == 0 {
		delete(n.users[k], m.UserID)
	}
	return s.release(ch, m.UserID, 1), nil
}

// release takes count connections of a user off a channel and reports
// whether the user left it.
func (s *memoryStore) release(ch *memChannel, user string, count int) bool {
	if ch.conns[user] -= count; ch.conns[user] > 0 {
		return false
	}
	delete(ch.conns, user)
	delete(ch.info, user)
	return true
}

// dropEmpty forgets a channel without subscriptions.
func (s *memoryStore) dropEmpty(k memKey) {
	if ch := s.apps[k.app][k.channel]; ch != nil && ch.subs <= 0 {
		delete(s.apps[k.app], k.channel)
	}
}

func (s *memoryStore) Channels(_ context.Context, app, prefix string) ([]ChannelInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []ChannelInfo{}
	for name, ch := range s.apps[app] {
		if strings.HasPrefix(name, prefix) {
			out = append(out, ChannelInfo{Name: name, Subscriptions: ch.subs, Users: len(ch.info)})
		}
	}
	slices.SortFunc(out, func(x, y ChannelInfo) int { return strings.Compare(x.Name, y.Name) })
	return out, nil
}

func (s *memoryStore) Members(_ context.Context, app, channel string) (map[string]json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]json.RawMessage{}
	if ch := s.apps[app][channel]; ch != nil {
		for id, i := range ch.info {
			out[id] = i
		}
	}
	return out, nil
}

func (s *memoryStore) Heartbeat(_ context.Context, node string, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	exp, ok := s.alive[node]
	s.alive[node] = now.Add(ttl)
	return ok && now.Before(exp), nil
}

func (s *memoryStore) Forget(_ context.Context, node string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.alive, node)
	return nil
}

// isAlive reports a live heartbeat; s.mu is held.
func (s *memoryStore) isAlive(node string) bool {
	exp, ok := s.alive[node]
	return ok && s.now().Before(exp)
}

func (s *memoryStore) DeadNodes(context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for node := range s.nodes {
		if !s.isAlive(node) {
			out = append(out, node)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (s *memoryStore) RemoveNode(_ context.Context, node string) ([]PresenceMember, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.nodes[node]
	if n == nil || s.isAlive(node) {
		return nil, nil
	}
	var left []PresenceMember
	for k, count := range n.subs {
		ch := s.apps[k.app][k.channel]
		ch.subs -= count
		for user, c := range n.users[k] {
			if s.release(ch, user, c) {
				left = append(left, PresenceMember{App: k.app, Channel: k.channel, UserID: user})
			}
		}
		s.dropEmpty(k)
	}
	delete(s.nodes, node)
	delete(s.alive, node)
	slices.SortFunc(left, func(x, y PresenceMember) int {
		return strings.Compare(x.App+"\n"+x.Channel+"\n"+x.UserID, y.App+"\n"+y.Channel+"\n"+y.UserID)
	})
	return left, nil
}

// orNull is info, or JSON null when there is none.
func orNull(info json.RawMessage) json.RawMessage {
	if len(info) == 0 {
		return json.RawMessage("null")
	}
	return info
}
