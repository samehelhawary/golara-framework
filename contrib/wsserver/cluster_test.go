package wsserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Short heartbeats so that dead nodes are found quickly.
const (
	testHeartbeat = 50 * time.Millisecond
	testNodeTTL   = 250 * time.Millisecond
)

// sharedNode is a server of a cluster sharing a PubSub and a
// PresenceStore; stop ends its heartbeat without closing its
// connections, as if the process had frozen.
type sharedNode struct {
	*harness
	stop context.CancelFunc
}

func startShared(t *testing.T, ps PubSub, st PresenceStore, opts ...Option) *sharedNode {
	t.Helper()
	opts = append([]Option{WithPubSub(ps), WithPresenceStore(st), WithHeartbeat(testHeartbeat, testNodeTTL),
		WithLogger(slog.New(slog.DiscardHandler))}, opts...)
	srv, err := New(Config{Apps: []App{testApp()}}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	srv.tick(ctx) // register before serving, as Serve does
	go func() { _ = srv.Subscribe(ctx) }()
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { cancel(); hs.Close() })
	return &sharedNode{harness: &harness{t: t, srv: srv, http: hs, client: apiClient(t, hs.URL, testApp())}, stop: cancel}
}

// link waits until each node delivers the events the other publishes.
func link(t *testing.T, a, b *harness) {
	t.Helper()
	for _, p := range [][2]*harness{{a, b}, {b, a}} {
		from, to := p[0], p[1]
		c := to.connect()
		to.subscribe(c, "link")
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			for ctx.Err() == nil {
				_ = from.client.Trigger(ctx, []string{"link"}, "probe", "", "")
				time.Sleep(20 * time.Millisecond)
			}
		}()
		c.expect("probe")
		cancel()
		_ = c.ws.Close(websocket.StatusNormalClosure, "")
	}
}

func decodeSnapshot(t *testing.T, r received) presenceSnapshot {
	t.Helper()
	var snap presenceSnapshot
	if err := json.Unmarshal([]byte(r.str()), &snap); err != nil {
		t.Fatal(err)
	}
	return snap
}

// presenceScenario checks presence across two nodes: a user is one
// member however many nodes it connects through, subscribers see the
// members of the other node, and the HTTP API answers for the cluster.
func presenceScenario(t *testing.T, a, b *sharedNode) {
	const ch = "presence-room"
	ca := a.connect()
	a.subscribe(ca, ch, "1", map[string]any{"name": "Ann"})

	cb := b.connect()
	snap := decodeSnapshot(t, b.subscribe(cb, ch, 2, nil))
	if snap.Presence.Count != 2 || strings.Join(snap.Presence.IDs, ",") != "1,2" ||
		string(snap.Presence.Hash["1"]) != `{"name":"Ann"}` || string(snap.Presence.Hash["2"]) != "null" {
		t.Errorf("snapshot on the other node %+v", snap)
	}
	if added := ca.expect("pusher_internal:member_added"); added.str() != `{"user_id":"2"}` {
		t.Errorf("member_added %s", added.Data)
	}

	// User 2 connects through node a as well: still one member, no
	// member_added.
	cb2 := a.connect()
	if snap := decodeSnapshot(t, a.subscribe(cb2, ch, 2, nil)); snap.Presence.Count != 2 {
		t.Errorf("snapshot %+v", snap)
	}
	public := a.connect()
	a.subscribe(public, "news")

	for _, n := range []*sharedNode{a, b} {
		if status, body := n.get("/channels/"+ch+"/users", nil); status != 200 || sprint(body) != `map[users:[map[id:1] map[id:2]]]` {
			t.Errorf("users %d %v", status, body)
		}
		if _, body := n.get("/channels/"+ch, map[string]string{"info": "user_count,subscription_count"}); sprint(body) != `map[occupied:true subscription_count:3 user_count:2]` {
			t.Errorf("channel %v", body)
		}
		if _, body := n.get("/channels", map[string]string{"filter_by_prefix": "presence-", "info": "user_count"}); sprint(body) != `map[channels:map[presence-room:map[user_count:2]]]` {
			t.Errorf("channels %v", body)
		}
		if _, body := n.get("/channels/news", map[string]string{"info": "subscription_count"}); sprint(body) != `map[occupied:true subscription_count:1]` {
			t.Errorf("public channel %v", body)
		}
	}
	if status, body := b.post("/events", `{"name":"x","data":"d","channel":"`+ch+`","info":"user_count,subscription_count"}`); status != 200 ||
		sprint(body) != `map[channels:map[presence-room:map[subscription_count:3 user_count:2]]]` {
		t.Errorf("events info %d %v", status, body)
	}
	ca.expect("x")
	cb.expect("x")
	cb2.expect("x")

	// User 2 leaves node b, then node a: one member_removed, after the
	// last connection.
	cb.send("pusher:unsubscribe", map[string]any{"channel": ch})
	_ = cb2.ws.Close(websocket.StatusNormalClosure, "")
	if removed := ca.expect("pusher_internal:member_removed"); removed.str() != `{"user_id":"2"}` {
		t.Errorf("member_removed %s", removed.Data)
	}
	if _, body := b.get("/channels/"+ch+"/users", nil); sprint(body) != `map[users:[map[id:1]]]` {
		t.Errorf("users after leaving %v", body)
	}
}

// deadNodeScenario freezes node b: node a removes b's members once b's
// heartbeat expires, and b starts over when it comes back.
func deadNodeScenario(t *testing.T, a, b *sharedNode) {
	const ch = "presence-dead"
	ca, cb := a.connect(), b.connect()
	a.subscribe(ca, ch, "1", nil)
	b.subscribe(cb, ch, "2", nil)
	ca.expect("pusher_internal:member_added")

	b.stop()
	if removed := ca.expect("pusher_internal:member_removed"); removed.str() != `{"user_id":"2"}` {
		t.Errorf("member_removed %s", removed.Data)
	}
	if _, body := a.get("/channels/"+ch, map[string]string{"info": "user_count,subscription_count"}); sprint(body) != `map[occupied:true subscription_count:1 user_count:1]` {
		t.Errorf("channel after cleanup %v", body)
	}

	// b comes back: its heartbeat was lost, so it closes its connections
	// for their clients to subscribe again under a new node ID.
	old := b.srv.presenceNode()
	b.srv.tick(context.Background())
	if code := cb.closeCode(); code != CodeReconnect {
		t.Errorf("close %d", code)
	}
	if b.srv.presenceNode() == old {
		t.Error("node ID not renewed")
	}
	cb = b.connect()
	b.subscribe(cb, ch, "2", nil)
	if added := ca.expect("pusher_internal:member_added"); added.str() != `{"user_id":"2"}` {
		t.Errorf("member_added %s", added.Data)
	}
}

func TestPresenceAcrossNodes(t *testing.T) {
	t.Parallel()
	ps, st := &memPubSub{}, NewMemoryPresenceStore()
	a, b := startShared(t, ps, st), startShared(t, ps, st)
	link(t, a.harness, b.harness)
	presenceScenario(t, a, b)
}

func TestDeadNodeCleanup(t *testing.T) {
	t.Parallel()
	ps, st := &memPubSub{}, NewMemoryPresenceStore()
	a, b := startShared(t, ps, st), startShared(t, ps, st)
	link(t, a.harness, b.harness)
	deadNodeScenario(t, a, b)
}

func TestSharedShutdown(t *testing.T) {
	t.Parallel()
	ps, st := &memPubSub{}, NewMemoryPresenceStore()
	a := startShared(t, ps, st)
	srv, err := New(Config{Apps: []App{testApp()}}, WithPubSub(ps), WithPresenceStore(st),
		WithLogger(slog.New(slog.DiscardHandler)))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, ln) }()
	b := &sharedNode{harness: &harness{t: t, srv: srv, http: &httptest.Server{URL: "http://" + ln.Addr().String()}, client: apiClient(t, "http://"+ln.Addr().String(), testApp())}}
	link(t, a.harness, b.harness)

	ca, cb := a.connect(), b.connect()
	a.subscribe(ca, "presence-x", "1", nil)
	b.subscribe(cb, "presence-x", "2", nil)
	ca.expect("pusher_internal:member_added")
	cancel()
	if code := cb.closeCode(); code != CodeReconnect {
		t.Errorf("close %d", code)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
	ca.expect("pusher_internal:member_removed")
	if dead, _ := st.DeadNodes(context.Background()); len(dead) != 0 {
		t.Errorf("dead nodes left %v", dead)
	}
}

// faultyStore fails the operations whose names are in fail.
type faultyStore struct {
	PresenceStore
	fail atomic.Value // map[string]bool
}

var errStore = errors.New("store down")

func (f *faultyStore) failing(op string) bool {
	m, _ := f.fail.Load().(map[string]bool)
	return m[op]
}

func (f *faultyStore) set(ops ...string) {
	m := map[string]bool{}
	for _, op := range ops {
		m[op] = true
	}
	f.fail.Store(m)
}

func (f *faultyStore) Join(ctx context.Context, node string, m PresenceMember, info json.RawMessage) (bool, map[string]json.RawMessage, error) {
	if f.failing("join") {
		return false, nil, errStore
	}
	return f.PresenceStore.Join(ctx, node, m, info)
}

func (f *faultyStore) Leave(ctx context.Context, node string, m PresenceMember) (bool, error) {
	if f.failing("leave") {
		return false, errStore
	}
	return f.PresenceStore.Leave(ctx, node, m)
}

func (f *faultyStore) Channels(ctx context.Context, app, prefix string) ([]ChannelInfo, error) {
	if f.failing("channels") {
		return nil, errStore
	}
	return f.PresenceStore.Channels(ctx, app, prefix)
}

func (f *faultyStore) Members(ctx context.Context, app, channel string) (map[string]json.RawMessage, error) {
	if f.failing("members") {
		return nil, errStore
	}
	return f.PresenceStore.Members(ctx, app, channel)
}

func (f *faultyStore) Heartbeat(ctx context.Context, node string, ttl time.Duration) (bool, error) {
	if f.failing("heartbeat") {
		return false, errStore
	}
	return f.PresenceStore.Heartbeat(ctx, node, ttl)
}

func (f *faultyStore) Forget(ctx context.Context, node string) error {
	if f.failing("forget") {
		return errStore
	}
	return f.PresenceStore.Forget(ctx, node)
}

func (f *faultyStore) DeadNodes(ctx context.Context) ([]string, error) {
	if f.failing("dead") {
		return nil, errStore
	}
	return f.PresenceStore.DeadNodes(ctx)
}

func (f *faultyStore) RemoveNode(ctx context.Context, node string) ([]PresenceMember, error) {
	if f.failing("remove") {
		return nil, errStore
	}
	return f.PresenceStore.RemoveNode(ctx, node)
}

func TestPresenceStoreFailures(t *testing.T) {
	t.Parallel()
	st := &faultyStore{PresenceStore: NewMemoryPresenceStore()}
	srv, err := New(Config{Apps: []App{testApp()}}, WithPresenceStore(st), WithHeartbeat(time.Hour, time.Hour),
		WithLogger(slog.New(slog.DiscardHandler)))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	h := &harness{t: t, srv: srv, http: hs, client: apiClient(t, hs.URL, testApp())}
	ctx := context.Background()
	srv.tick(ctx)

	// A failed join closes the connection, for its client to retry.
	st.set("join")
	c := h.connect()
	c.send("pusher:subscribe", map[string]any{"channel": "news"})
	if code := c.closeCode(); code != CodeUnavailable {
		t.Errorf("close %d", code)
	}
	if !srv.dirty.Load() {
		t.Error("a failed join should reset the node")
	}

	// The HTTP API reports the store's failures.
	st.set("channels", "members")
	for _, path := range []string{"/channels", "/channels/presence-a", "/channels/presence-a/users"} {
		if status, _ := h.get(path, nil); status != 500 {
			t.Errorf("%s: status %d", path, status)
		}
	}
	for _, body := range []string{`{"name":"x","data":"d","channel":"a","info":"subscription_count"}`} {
		if status, _ := h.post("/events", body); status != 500 {
			t.Errorf("events info: status %d", status)
		}
	}
	if status, _ := h.post("/batch_events", `{"batch":[{"channel":"a","name":"x","data":"d","info":"subscription_count"}]}`); status != 500 {
		t.Errorf("batch info: status %d", status)
	}

	// A failed heartbeat changes nothing; the next one resets the node,
	// closing its connections.
	st.set()
	live := h.connect()
	h.subscribe(live, "presence-a", "1", nil)
	st.set("heartbeat")
	srv.tick(ctx)
	if !srv.dirty.Load() {
		t.Error("dirty flag cleared by a failed heartbeat")
	}
	st.set("forget", "dead")
	srv.tick(ctx)
	if code := live.closeCode(); code != CodeReconnect {
		t.Errorf("close %d", code)
	}

	// A failed leave marks the node again.
	st.set()
	c = h.connect()
	h.subscribe(c, "presence-a", "1", nil)
	st.set("leave")
	c.send("pusher:unsubscribe", map[string]any{"channel": "presence-a"})
	deadline := time.Now().Add(5 * time.Second)
	for !srv.dirty.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !srv.dirty.Load() {
		t.Error("a failed leave should reset the node")
	}

	// Removing nodes and retiring log their failures.
	st.set("remove", "forget")
	srv.removeNode(ctx, "x")
	srv.retire(ctx)
}

func TestSubscribeMaintainsWithoutPubSub(t *testing.T) {
	t.Parallel()
	st := NewMemoryPresenceStore()
	srv, _ := New(Config{Apps: []App{testApp()}}, WithPresenceStore(st), WithHeartbeat(-1, -1))
	if srv.heartbeat != DefaultHeartbeat || srv.nodeTTL != DefaultNodeTTL {
		t.Errorf("defaults %v %v", srv.heartbeat, srv.nodeTTL)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := srv.Subscribe(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err %v", err)
	}
	if alive, _ := st.Heartbeat(context.Background(), srv.presenceNode(), time.Second); !alive {
		t.Error("no heartbeat")
	}
}

// storeContract checks a PresenceStore's semantics.
func storeContract(t *testing.T, st PresenceStore, app string) {
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const ch = "presence-c"
	m1 := PresenceMember{App: app, Channel: ch, UserID: "1"}

	alive, err := st.Heartbeat(ctx, "n1", time.Minute)
	must(err)
	if alive {
		t.Error("a first heartbeat is not alive")
	}
	alive, err = st.Heartbeat(ctx, "n1", time.Minute)
	must(err)
	if !alive {
		t.Error("a renewed heartbeat is alive")
	}
	_, err = st.Heartbeat(ctx, "n2", time.Minute)
	must(err)

	first, members, err := st.Join(ctx, "n1", m1, json.RawMessage(`{"a":1}`))
	must(err)
	if !first || len(members) != 1 || string(members["1"]) != `{"a":1}` {
		t.Errorf("first join %v %v", first, members)
	}
	first, members, err = st.Join(ctx, "n2", m1, nil)
	must(err)
	if first || len(members) != 1 || string(members["1"]) != `{"a":1}` {
		t.Errorf("second join %v %v", first, members)
	}
	_, members, err = st.Join(ctx, "n2", PresenceMember{App: app, Channel: ch, UserID: "2"}, nil)
	must(err)
	if len(members) != 2 || string(members["2"]) != "null" {
		t.Errorf("members %v", members)
	}
	first, members, err = st.Join(ctx, "n1", PresenceMember{App: app, Channel: "public"}, nil)
	must(err)
	if first || members != nil {
		t.Errorf("public join %v %v", first, members)
	}

	infos, err := st.Channels(ctx, app, "")
	must(err)
	if sprint(infos) != "[{presence-c 3 2} {public 1 0}]" {
		t.Errorf("channels %v", infos)
	}
	infos, err = st.Channels(ctx, app, "pub")
	must(err)
	if sprint(infos) != "[{public 1 0}]" {
		t.Errorf("channels by prefix %v", infos)
	}

	last, err := st.Leave(ctx, "n1", m1)
	must(err)
	if last {
		t.Error("user 1 is still connected through n2")
	}
	last, err = st.Leave(ctx, "n1", m1)
	must(err)
	if last {
		t.Error("a leave that was not joined")
	}
	last, err = st.Leave(ctx, "n9", m1)
	must(err)
	if last {
		t.Error("a leave of an unknown node")
	}
	_, err = st.Leave(ctx, "n1", PresenceMember{App: app, Channel: "public"})
	must(err)
	infos, err = st.Channels(ctx, app, "")
	must(err)
	if sprint(infos) != "[{presence-c 2 2} {public 0 0}]" && sprint(infos) != "[{presence-c 2 2}]" {
		t.Errorf("channels after leaving %v", infos)
	}

	// n2 is alive: nothing is removed. Once forgotten, it is dead and its
	// members leave.
	left, err := st.RemoveNode(ctx, "n2")
	must(err)
	if len(left) != 0 {
		t.Errorf("removed a live node: %v", left)
	}
	must(st.Forget(ctx, "n2"))
	dead, err := st.DeadNodes(ctx)
	must(err)
	if sprint(dead) != "[n2]" {
		t.Errorf("dead %v", dead)
	}
	left, err = st.RemoveNode(ctx, "n2")
	must(err)
	if sprint(left) != sprint([]PresenceMember{{app, ch, "1"}, {app, ch, "2"}}) {
		t.Errorf("left %v", left)
	}
	left, err = st.RemoveNode(ctx, "n2")
	must(err)
	if len(left) != 0 {
		t.Errorf("removed twice: %v", left)
	}
	members, err = st.Members(ctx, app, ch)
	must(err)
	if len(members) != 0 {
		t.Errorf("members %v", members)
	}
	infos, err = st.Channels(ctx, app, "")
	must(err)
	if len(infos) != 0 {
		t.Errorf("channels after removal %v", infos)
	}
	dead, err = st.DeadNodes(ctx)
	must(err)
	if len(dead) != 0 {
		t.Errorf("dead after removal %v", dead)
	}

	// A heartbeat expires after its TTL.
	_, err = st.Heartbeat(ctx, "n3", 30*time.Millisecond)
	must(err)
	_, _, err = st.Join(ctx, "n3", PresenceMember{App: app, Channel: ch, UserID: "3"}, nil)
	must(err)
	time.Sleep(100 * time.Millisecond)
	alive, err = st.Heartbeat(ctx, "n3", time.Minute)
	must(err)
	if alive {
		t.Error("an expired heartbeat is alive")
	}
	must(st.Forget(ctx, "n3"))
	left, err = st.RemoveNode(ctx, "n3")
	must(err)
	if sprint(left) != sprint([]PresenceMember{{app, ch, "3"}}) {
		t.Errorf("left %v", left)
	}
	must(st.Forget(ctx, "n1"))
	_, err = st.RemoveNode(ctx, "n1")
	must(err)
}

func TestMemoryPresenceStore(t *testing.T) {
	t.Parallel()
	storeContract(t, NewMemoryPresenceStore(), "1")
}
