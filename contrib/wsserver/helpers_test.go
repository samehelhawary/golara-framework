package wsserver

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // protocol
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const (
	testID     = "1"
	testKey    = "app-key"
	testSecret = "app-secret"
)

func testApp() App {
	return App{ID: testID, Key: testKey, Secret: testSecret, EnableClientMessages: true}
}

// harness is a server under test with its HTTP endpoint and a Pusher API
// client pointed at it.
type harness struct {
	t      *testing.T
	srv    *Server
	http   *httptest.Server
	client *pusherClient
}

func start(t *testing.T, app App, opts ...Option) *harness {
	t.Helper()
	srv, err := New(Config{Apps: []App{app}}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	return &harness{t: t, srv: srv, http: hs, client: apiClient(t, hs.URL, app)}
}

// pusherClient is a Pusher HTTP API client, written from the protocol
// and shaped like contrib/pusher's Client (which this module does not
// import, so that applications using it do not depend on contrib/pusher).
type pusherClient struct {
	base string
	app  App
}

// apiClient is the HTTP API client of the server at base.
func apiClient(_ *testing.T, base string, app App) *pusherClient {
	return &pusherClient{base: base, app: app}
}

// pusherEvent is one event of a batch.
type pusherEvent struct {
	Channel  string
	Name     string
	Data     any
	SocketID string
}

// apiErr is a non-200 answer.
type apiErr struct {
	Status int
	Body   string
}

func (e *apiErr) Error() string { return e.Body }

// signQuery signs an HTTP API request as the protocol requires.
func signQuery(key, secret, method, path string, params map[string]string, now time.Time) string {
	all := map[string]string{"auth_key": key, "auth_timestamp": strconv.FormatInt(now.Unix(), 10), "auth_version": "1.0"}
	maps.Copy(all, params)
	keys := slices.Sorted(maps.Keys(all))
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + all[k]
	}
	q := strings.Join(parts, "&")
	return q + "&auth_signature=" + sign(secret, method+"\n"+path+"\n"+q)
}

func encodeData(data any) string {
	if s, ok := data.(string); ok {
		return s
	}
	b, _ := json.Marshal(data)
	return string(b)
}

// Trigger sends an event to channels.
func (p *pusherClient) Trigger(ctx context.Context, channels []string, event string, data any, socketID string) error {
	return p.post(ctx, "/events", map[string]any{"name": event, "data": encodeData(data), "channels": channels, "socket_id": socketID})
}

// TriggerBatch sends several events.
func (p *pusherClient) TriggerBatch(ctx context.Context, batch []pusherEvent) error {
	items := make([]map[string]any, len(batch))
	for i, e := range batch {
		items[i] = map[string]any{"channel": e.Channel, "name": e.Name, "data": encodeData(e.Data), "socket_id": e.SocketID}
	}
	return p.post(ctx, "/batch_events", map[string]any{"batch": items})
}

func (p *pusherClient) post(ctx context.Context, path string, body any) error {
	b, _ := json.Marshal(body)
	full := "/apps/" + p.app.ID + path
	sum := md5.Sum(b) //nolint:gosec // protocol
	q := signQuery(p.app.Key, p.app.Secret, "POST", full, map[string]string{"body_md5": hex.EncodeToString(sum[:])}, time.Now())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, p.base+full+"?"+q, bytes.NewReader(b))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		return &apiErr{Status: res.StatusCode, Body: string(data)}
	}
	return nil
}

// AuthorizeChannel signs a private channel subscription, as the
// application's auth endpoint does.
func (p *pusherClient) AuthorizeChannel(channel, socketID, customData string) (map[string]any, error) {
	s := socketID + ":" + channel
	if customData != "" {
		s += ":" + customData
	}
	res := map[string]any{"auth": p.app.Key + ":" + sign(p.app.Secret, s)}
	if customData != "" {
		res["channel_data"] = customData
	}
	return res, nil
}

// AuthorizePresenceChannel signs a presence subscription with the
// member's channel_data.
func (p *pusherClient) AuthorizePresenceChannel(channel, socketID string, userID, userInfo any) (map[string]any, error) {
	data := map[string]any{"user_id": userID}
	if userInfo != nil {
		data["user_info"] = userInfo
	}
	b, _ := json.Marshal(data)
	return p.AuthorizeChannel(channel, socketID, string(b))
}

// client is a test WebSocket client.
type client struct {
	t        *testing.T
	ws       *websocket.Conn
	socketID string
}

// received is a frame the client read.
type received struct {
	Event   string          `json:"event"`
	Channel string          `json:"channel"`
	Data    json.RawMessage `json:"data"`
	UserID  string          `json:"user_id"`
}

// str decodes data that is a JSON string.
func (r received) str() string {
	var s string
	if err := json.Unmarshal(r.Data, &s); err != nil {
		return string(r.Data)
	}
	return s
}

func (h *harness) wsURL(key string) string {
	return "ws" + strings.TrimPrefix(h.http.URL, "http") + "/app/" + key + "?protocol=7&client=js&version=8.4.0"
}

// dialRaw connects without reading the connection_established frame.
func dialRaw(t *testing.T, u string, header http.Header) *client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, res, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	if res.Body != nil {
		_ = res.Body.Close()
	}
	ws.SetReadLimit(1 << 20)
	c := &client{t: t, ws: ws}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return c
}

// connect dials the application and reads its socket ID.
func (h *harness) connect() *client {
	h.t.Helper()
	c := dialRaw(h.t, h.wsURL(testKey), nil)
	f := c.expect("pusher:connection_established")
	var d struct {
		SocketID        string `json:"socket_id"`
		ActivityTimeout int    `json:"activity_timeout"`
	}
	if err := json.Unmarshal([]byte(f.str()), &d); err != nil {
		h.t.Fatal(err)
	}
	c.socketID = d.SocketID
	return c
}

func (c *client) send(event string, data any, channel ...string) {
	c.t.Helper()
	m := map[string]any{"event": event, "data": data}
	if len(channel) > 0 {
		m["channel"] = channel[0]
	}
	b, _ := json.Marshal(m)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.ws.Write(ctx, websocket.MessageText, b); err != nil {
		c.t.Fatal(err)
	}
}

// read returns the next frame, or an error (a close error included).
func (c *client) read(timeout time.Duration) (received, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_, b, err := c.ws.Read(ctx)
	if err != nil {
		return received{}, err
	}
	var r received
	err = json.Unmarshal(b, &r)
	return r, err
}

// expect reads the next frame and checks its event.
func (c *client) expect(event string) received {
	c.t.Helper()
	r, err := c.read(5 * time.Second)
	if err != nil {
		c.t.Fatalf("waiting for %s: %v", event, err)
	}
	if r.Event != event {
		c.t.Fatalf("got %s %s, want %s", r.Event, r.Data, event)
	}
	return r
}

// silent checks that no frame arrives for a moment. It ends the
// connection: a cancelled read closes it.
func (c *client) silent() {
	c.t.Helper()
	if r, err := c.read(200 * time.Millisecond); err == nil {
		c.t.Fatalf("unexpected frame %s %s", r.Event, r.Data)
	}
}

// closeCode reads until the connection closes and returns its status.
func (c *client) closeCode() websocket.StatusCode {
	c.t.Helper()
	for {
		_, err := c.read(10 * time.Second)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				c.t.Fatal("connection not closed")
			}
			return websocket.CloseStatus(err)
		}
	}
}

// subscribe joins a channel, signing private and presence channels with
// the pusher client as the application's auth endpoint does.
func (h *harness) subscribe(c *client, channel string, member ...any) received {
	h.t.Helper()
	data := map[string]any{"channel": channel}
	switch kindOf(channel) {
	case private, encrypted:
		res, err := h.client.AuthorizeChannel(channel, c.socketID, "")
		if err != nil {
			h.t.Fatal(err)
		}
		data["auth"] = res["auth"]
	case presence:
		res, err := h.client.AuthorizePresenceChannel(channel, c.socketID, member[0], member[1])
		if err != nil {
			h.t.Fatal(err)
		}
		data["auth"], data["channel_data"] = res["auth"], res["channel_data"]
	}
	c.send("pusher:subscribe", data)
	return c.expect("pusher_internal:subscription_succeeded")
}

// get sends a signed GET request to the HTTP API.
func (h *harness) get(path string, params map[string]string) (int, map[string]any) {
	h.t.Helper()
	full := "/apps/" + testID + path
	q := signQuery(testKey, testSecret, "GET", full, params, time.Now())
	return h.do("GET", full+"?"+q, nil)
}

func (h *harness) do(method, pathQuery string, body io.Reader) (int, map[string]any) {
	h.t.Helper()
	req, _ := http.NewRequest(method, h.http.URL+pathQuery, body)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var m map[string]any
	_ = json.NewDecoder(res.Body).Decode(&m)
	return res.StatusCode, m
}

func sprint(v any) string { return fmt.Sprint(v) }

func asAPIError(err error, target **apiErr) bool { return errors.As(err, target) }
