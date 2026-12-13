package wsserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/samehelhawary/golara-framework/redis"
)

// memPubSub is an in-process PubSub shared by several servers.
type memPubSub struct {
	mu   sync.Mutex
	subs []func([]byte)
	fail error
}

func (m *memPubSub) Publish(_ context.Context, msg []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	for _, fn := range m.subs {
		fn(msg)
	}
	return nil
}

func (m *memPubSub) Subscribe(ctx context.Context, fn func([]byte)) error {
	m.mu.Lock()
	m.subs = append(m.subs, fn)
	m.mu.Unlock()
	<-ctx.Done()
	return ctx.Err()
}

// startNode starts a server of a cluster sharing ps.
func startNode(t *testing.T, ps PubSub) *harness {
	t.Helper()
	srv, err := New(Config{Apps: []App{testApp()}}, WithPubSub(ps))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = srv.Subscribe(ctx) }()
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { cancel(); hs.Close() })
	return &harness{t: t, srv: srv, http: hs, client: apiClient(t, hs.URL, testApp())}
}

// clusterTest publishes on one node and expects delivery on both, once.
func clusterTest(t *testing.T, ps PubSub) {
	a, b := startNode(t, ps), startNode(t, ps)
	ca, cb := a.connect(), b.connect()
	a.subscribe(ca, "private-news")
	b.subscribe(cb, "private-news")

	// Wait until both nodes listen: publish until b's client hears it.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := a.client.Trigger(context.Background(), []string{"private-news"}, "probe", "", ""); err != nil {
			t.Fatal(err)
		}
		ca.expect("probe")
		if r, err := cb.read(200 * time.Millisecond); err == nil && r.Event == "probe" {
			break
		} else if err != nil {
			t.Fatal("not delivered by the other node: ", err)
		}
		if time.Now().After(deadline) {
			t.Fatal("not delivered by the other node")
		}
	}
	if err := a.client.Trigger(context.Background(), []string{"private-news"}, "posted", "1", ""); err != nil {
		t.Fatal(err)
	}
	ca.expect("posted")
	cb.expect("posted")

	// Client events cross nodes and are not echoed.
	cb.send("client-hi", map[string]any{}, "private-news")
	ca.expect("client-hi")

	// So does terminate_connections, for a signed-in user.
	user := `{"id":"5"}`
	cb.send("pusher:signin", map[string]any{"user_data": user, "auth": testKey + ":" + sign(testSecret, cb.socketID+"::user::"+user)})
	cb.expect("pusher:signin_success")
	if status, _ := a.post("/users/5/terminate_connections", ""); status != 200 {
		t.Fatalf("status %d", status)
	}
	if code := cb.closeCode(); code != CodeUnauthorized {
		t.Errorf("close %d", code)
	}
}

func TestPubSubCluster(t *testing.T) {
	t.Parallel()
	clusterTest(t, &memPubSub{})
}

func TestPubSubFailure(t *testing.T) {
	t.Parallel()
	ps := &memPubSub{fail: errors.New("down")}
	h := startNode(t, ps)
	if status, _ := h.post("/events", `{"name":"x","channel":"a","data":"d"}`); status != 500 {
		t.Errorf("status %d", status)
	}
	if status, _ := h.post("/users/1/terminate_connections", ""); status != 500 {
		t.Errorf("status %d", status)
	}
	if status, _ := h.post("/batch_events", `{"batch":[{"channel":"a","name":"x","data":"d"}]}`); status != 500 {
		t.Errorf("status %d", status)
	}
	// A client event is still delivered on this node.
	c1, c2 := h.connect(), h.connect()
	h.subscribe(c1, "private-a")
	h.subscribe(c2, "private-a")
	c1.send("client-x", "{}", "private-a")
	c2.expect("client-x")
}

// failingPubSub fails to subscribe until ctx is done.
type failingPubSub struct{}

func (failingPubSub) Publish(context.Context, []byte) error { return nil }
func (failingPubSub) Subscribe(context.Context, func([]byte)) error {
	return errors.New("no connection")
}

func TestSubscribeRetries(t *testing.T) {
	t.Parallel()
	srv, _ := New(Config{Apps: []App{testApp()}}, WithPubSub(failingPubSub{}), WithLogger(slog.New(slog.DiscardHandler)))
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if err := srv.Subscribe(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err %v", err)
	}
	plain, _ := New(Config{Apps: []App{testApp()}})
	if err := plain.Subscribe(ctx); err != nil {
		t.Error(err)
	}
	// Envelopes of unknown applications are ignored.
	plain.apply(envelope{App: "nope", Type: typeEvent})
}

// TestRedisCluster runs the cluster over Redis when GOLARA_REDIS_URL is
// set (docker compose up -d redis).
func TestRedisCluster(t *testing.T) {
	u := os.Getenv("GOLARA_REDIS_URL")
	if u == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	opt, err := goredis.ParseURL(u)
	if err != nil {
		t.Fatal(err)
	}
	client := goredis.NewClient(opt)
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Skip("redis does not answer: ", err)
	}
	conn := redis.NewConn("default", "", client)
	clusterTest(t, RedisPubSub(conn, "golara-wsserver-test-"+newSocketID()))
	if RedisPubSub(conn, "").(*redisPubSub).channel != DefaultChannel {
		t.Error("default channel")
	}
}
