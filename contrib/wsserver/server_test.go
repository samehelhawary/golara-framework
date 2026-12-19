package wsserver

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestConnectionEstablished(t *testing.T) {
	t.Parallel()
	h := start(t, testApp())
	c := dialRaw(t, h.wsURL(testKey), nil)
	f := c.expect("pusher:connection_established")
	var d struct {
		SocketID        string `json:"socket_id"`
		ActivityTimeout int    `json:"activity_timeout"`
	}
	if err := json.Unmarshal([]byte(f.str()), &d); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d+\.\d+$`).MatchString(d.SocketID) || d.ActivityTimeout != 30 {
		t.Errorf("established %+v", d)
	}
	if st := h.srv.Stats(); len(st) != 1 || st[0].Connections != 1 || st[0].ID != testID {
		t.Errorf("stats %+v", st)
	}
}

func TestUnknownAppAndCapacity(t *testing.T) {
	t.Parallel()
	app := testApp()
	app.MaxConnections = 1
	h := start(t, app)

	bad := dialRaw(t, h.wsURL("nope"), nil)
	f := bad.expect("pusher:error")
	if !strings.Contains(string(f.Data), "4001") {
		t.Errorf("error %s", f.Data)
	}
	if code := bad.closeCode(); code != CodeAppNotFound {
		t.Errorf("close %d", code)
	}

	h.connect()
	full := dialRaw(t, h.wsURL(testKey), nil)
	full.expect("pusher:error")
	if code := full.closeCode(); code != CodeOverCapacity {
		t.Errorf("close %d", code)
	}
}

func TestPingPong(t *testing.T) {
	t.Parallel()
	h := start(t, testApp())
	c := h.connect()
	c.send("pusher:ping", map[string]any{})
	c.expect("pusher:pong")
}

func TestServerPingAndPongTimeout(t *testing.T) {
	t.Parallel()
	app := testApp()
	app.PingInterval = 100 * time.Millisecond
	app.ActivityTimeout = 150 * time.Millisecond
	h := start(t, app)

	// A client that answers stays connected.
	alive := h.connect()
	alive.expect("pusher:ping")
	alive.send("pusher:pong", map[string]any{})
	alive.expect("pusher:ping")

	// A client that does not is closed with 4201.
	idle := h.connect()
	idle.expect("pusher:ping")
	if code := idle.closeCode(); code != CodePongTimeout {
		t.Errorf("close %d", code)
	}
}

func TestPublicChannelAndHTTPPublish(t *testing.T) {
	t.Parallel()
	h := start(t, testApp())
	a, b := h.connect(), h.connect()
	f := h.subscribe(a, "news")
	if f.Channel != "news" || f.str() != "{}" {
		t.Errorf("succeeded %+v", f)
	}
	h.subscribe(b, "news")

	if err := h.client.Trigger(context.Background(), []string{"news", "other"}, "posted", map[string]any{"id": 1}, ""); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*client{a, b} {
		e := c.expect("posted")
		if e.Channel != "news" || e.str() != `{"id":1}` {
			t.Errorf("event %+v", e)
		}
	}

	// socket_id leaves out one connection: a receives only the second event.
	if err := h.client.Trigger(context.Background(), []string{"news"}, "first", "x", a.socketID); err != nil {
		t.Fatal(err)
	}
	if err := h.client.Trigger(context.Background(), []string{"news"}, "second", "y", ""); err != nil {
		t.Fatal(err)
	}
	a.expect("second")
	b.expect("first")
	b.expect("second")

	// After unsubscribing, nothing more arrives.
	a.send("pusher:unsubscribe", map[string]any{"channel": "news"})
	a.send("pusher:ping", map[string]any{}) // the unsubscribe was handled once pong arrives
	a.expect("pusher:pong")
	if err := h.client.TriggerBatch(context.Background(), []pusherEvent{{Channel: "news", Name: "third", Data: "z"}}); err != nil {
		t.Fatal(err)
	}
	b.expect("third")
	a.silent()
}

func TestPrivateChannelAuth(t *testing.T) {
	t.Parallel()
	h := start(t, testApp())
	c := h.connect()
	h.subscribe(c, "private-orders.1")
	h.subscribe(c, "private-encrypted-secret")

	for _, auth := range []string{"", "app-key:bad", "other:" + sign(testSecret, c.socketID+":private-orders.2")} {
		c.send("pusher:subscribe", map[string]any{"channel": "private-orders.2", "auth": auth})
		e := c.expect("pusher:error")
		if !strings.Contains(string(e.Data), "4009") {
			t.Errorf("error %s", e.Data)
		}
	}
	// A signature for another socket does not work either.
	c.send("pusher:subscribe", map[string]any{"channel": "private-orders.2", "auth": testKey + ":" + sign(testSecret, "1.2:private-orders.2")})
	c.expect("pusher:error")
	c.send("pusher:subscribe", map[string]any{"channel": "bad channel!"})
	c.expect("pusher:error")

	// Encrypted events pass through untouched: the server cannot read
	// them.
	sealed := `{"nonce":"bm9uY2U=","ciphertext":"c2VhbGVk"}`
	if err := h.client.Trigger(context.Background(), []string{"private-encrypted-secret"}, "e", sealed, ""); err != nil {
		t.Fatal(err)
	}
	if e := c.expect("e"); e.str() != sealed {
		t.Errorf("event %s", e.Data)
	}
	// A wrong secret is refused with the API's 401.
	bad := apiClient(t, h.http.URL, App{ID: testID, Key: testKey, Secret: "wrong"})
	var api *apiErr
	if err := bad.Trigger(context.Background(), []string{"news"}, "x", "y", ""); !asAPIError(err, &api) || api.Status != 401 {
		t.Errorf("trigger with a wrong secret: %v", err)
	}
}

func TestPresenceChannel(t *testing.T) {
	t.Parallel()
	h := start(t, testApp())
	a, b, b2 := h.connect(), h.connect(), h.connect()
	const ch = "presence-chat.1"

	f := h.subscribe(a, ch, 1, map[string]any{"name": "Ann"})
	var snap presenceSnapshot
	if err := json.Unmarshal([]byte(f.str()), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Presence.Count != 1 || snap.Presence.IDs[0] != "1" || string(snap.Presence.Hash["1"]) != `{"name":"Ann"}` {
		t.Errorf("snapshot %s", f.str())
	}

	f = h.subscribe(b, ch, "2", map[string]any{"name": "Bob"})
	_ = json.Unmarshal([]byte(f.str()), &snap)
	if snap.Presence.Count != 2 || strings.Join(snap.Presence.IDs, ",") != "1,2" {
		t.Errorf("snapshot %s", f.str())
	}
	added := a.expect("pusher_internal:member_added")
	if added.Channel != ch || added.str() != `{"user_id":"2","user_info":{"name":"Bob"}}` {
		t.Errorf("member_added %+v", added)
	}

	// Bob's second connection adds no member.
	h.subscribe(b2, ch, "2", map[string]any{"name": "Bob"})
	status, users := h.get("/channels/"+ch+"/users", nil)
	if status != 200 || len(users["users"].([]any)) != 2 {
		t.Errorf("users %d %v", status, users)
	}

	// Bob leaves with one connection: still a member; with both: removed.
	b2.send("pusher:unsubscribe", map[string]any{"channel": ch})
	_ = b.ws.Close(websocket.StatusNormalClosure, "")
	removed := a.expect("pusher_internal:member_removed")
	if removed.str() != `{"user_id":"2"}` {
		t.Errorf("member_removed %s", removed.Data)
	}

	// channel_data must be signed and carry a user_id.
	c := h.connect()
	c.send("pusher:subscribe", map[string]any{"channel": ch, "auth": testKey + ":x", "channel_data": `{"user_id":"3"}`})
	c.expect("pusher:error")
	cd := `{"user_info":{}}`
	c.send("pusher:subscribe", map[string]any{"channel": ch, "auth": testKey + ":" + sign(testSecret, c.socketID+":"+ch+":"+cd), "channel_data": cd})
	c.expect("pusher:error")
}

func TestClientEvents(t *testing.T) {
	t.Parallel()
	h := start(t, testApp())
	a, b := h.connect(), h.connect()
	const ch = "presence-room"
	h.subscribe(a, ch, "1", nil)
	h.subscribe(b, ch, "2", nil)
	a.expect("pusher_internal:member_added")
	h.subscribe(a, "news")

	a.send("client-typing", map[string]any{"on": true}, ch)
	e := b.expect("client-typing")
	if e.Channel != ch || string(e.Data) != `{"on":true}` || e.UserID != "2" && e.UserID != "1" {
		t.Errorf("client event %+v", e)
	}
	if e.UserID != "1" {
		t.Errorf("user_id %q", e.UserID)
	}

	// Not echoed: the sender's next frame is the next server event.
	if err := h.client.Trigger(context.Background(), []string{ch}, "after", "", ""); err != nil {
		t.Fatal(err)
	}
	a.expect("after")
	b.expect("after")

	// Public channels and channels not joined are refused.
	a.send("client-x", "{}", "news")
	a.expect("pusher:error")
	a.send("client-x", "{}", "private-elsewhere")
	a.expect("pusher:error")
	a.send("unknown", "{}")
	a.expect("pusher:error")
	if err := a.ws.Write(context.Background(), websocket.MessageText, []byte("not json")); err != nil {
		t.Fatal(err)
	}
	a.expect("pusher:error")
}

func TestClientEventsDisabled(t *testing.T) {
	t.Parallel()
	app := testApp()
	app.EnableClientMessages = false
	h := start(t, app)
	c := h.connect()
	h.subscribe(c, "private-x")
	c.send("client-x", "{}", "private-x")
	e := c.expect("pusher:error")
	if !strings.Contains(string(e.Data), "not enabled") {
		t.Errorf("error %s", e.Data)
	}
}

func TestOrigins(t *testing.T) {
	t.Parallel()
	app := testApp()
	app.AllowedOrigins = []string{"*.example.com", "app.test"}
	h := start(t, app)
	for origin, ok := range map[string]bool{
		"https://www.example.com": true,
		"http://app.test:3000":    true,
		"https://evil.test":       false,
		"::bad":                   false,
	} {
		c := dialRaw(t, h.wsURL(testKey), http.Header{"Origin": {origin}})
		f, err := c.read(5 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.Event == "pusher:connection_established"; got != ok {
			t.Errorf("%s: %s", origin, f.Event)
		}
		if !ok && c.closeCode() != CodeUnauthorized {
			t.Errorf("%s: close code", origin)
		}
	}
	if !originAllowed([]string{"*"}, "https://any.where") || !originAllowed(nil, "") {
		t.Error("wildcard")
	}
}

func TestMaxMessageSize(t *testing.T) {
	t.Parallel()
	app := testApp()
	app.MaxMessageSize = 100
	h := start(t, app)
	c := h.connect()
	c.send("pusher:ping", strings.Repeat("x", 200))
	if code := c.closeCode(); code != websocket.StatusMessageTooBig {
		t.Errorf("close %d", code)
	}
	// The HTTP API refuses larger data.
	err := h.client.Trigger(context.Background(), []string{"news"}, "big", strings.Repeat("x", 101), "")
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("trigger: %v", err)
	}
}

func TestSlowConsumerIsDisconnected(t *testing.T) {
	t.Parallel()
	app := testApp()
	app.MaxMessageSize = 1 << 20
	h := start(t, app, WithSendBuffer(2))
	slow := h.connect()
	h.subscribe(slow, "feed")
	fast := h.connect()
	h.subscribe(fast, "feed")

	data := jsonString(strings.Repeat("x", 64<<10))
	publish := func(event string) {
		h.srv.apply(envelope{App: testID, Type: typeEvent, Channels: []string{"feed"}, Event: event, Data: data})
	}
	a := h.srv.byID[testID]
	a.mu.RLock()
	dropped := a.conns[slow.socketID].done
	a.mu.RUnlock()

	// Each event is published once the fast client has the one before, so
	// its buffer never fills. The slow client reads nothing: its socket's
	// buffers fill up, then its send buffer. Publishing never waits for it.
	for deadline, open := time.Now().Add(20*time.Second), true; open; {
		if time.Now().After(deadline) {
			t.Fatal("the slow client was not disconnected")
		}
		publish("tick")
		fast.expect("tick")
		select {
		case <-dropped:
			open = false
		default:
		}
	}
	// The close frame follows the messages that were already sent, so the
	// client gets it when it reads again.
	if code := slow.closeCode(); code != CodeReconnect {
		t.Errorf("close %d", code)
	}
	// The client that keeps up is still connected.
	publish("last")
	fast.expect("last")
}

func TestGracefulShutdown(t *testing.T) {
	t.Parallel()
	srv, err := New(Config{Apps: []App{testApp()}}, WithShutdownTimeout(5*time.Second))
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

	c := dialRaw(t, "ws://"+ln.Addr().String()+"/app/"+testKey, nil)
	c.expect("pusher:connection_established")
	cancel()
	if code := c.closeCode(); code != CodeReconnect {
		t.Errorf("close %d", code)
	}
	if err := <-done; err != nil {
		t.Errorf("serve: %v", err)
	}
}

func TestShutdownRefusesNewConnections(t *testing.T) {
	t.Parallel()
	h := start(t, testApp())
	if err := h.srv.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(h.http.URL + "/app/" + testKey)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status %d", res.StatusCode)
	}
}

func TestRunListens(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	srv, _ := New(Config{Host: "127.0.0.1", Port: port, Apps: []App{testApp()}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	var res *http.Response
	for range 50 {
		if res, err = http.Get("http://" + srv.cfg.Addr() + "/up"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	cancel()
	if err := <-done; err != nil {
		t.Error(err)
	}
	// A taken address is an error.
	busy, _ := net.Listen("tcp", "127.0.0.1:0")
	defer busy.Close()
	srv2, _ := New(Config{Host: "127.0.0.1", Port: busy.Addr().(*net.TCPAddr).Port, Apps: []App{testApp()}})
	if err := srv2.Run(context.Background()); err == nil {
		t.Error("listening on a taken port")
	}
}
