package pusher

import (
	"context"
	"crypto/md5" //nolint:gosec // protocol
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/broadcast"
	gerrors "github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	htest "github.com/samehelhawary/golara-framework/http/httptest"
)

// The pusher-php-server test vectors.
const (
	testKey    = "278d425bdf160c739803"
	testSecret = "7ad3773142a6692b25b8"
)

var fixed = time.Unix(1353088179, 0)

// request is a received API request.
type request struct {
	Path  string
	Query url.Values
	Body  map[string]any
	Raw   string
}

// server is a fake Pusher HTTP API that checks the signatures.
type server struct {
	t      *testing.T
	mu     sync.Mutex
	reqs   []request
	status int
	srv    *httptest.Server
}

func newServer(t *testing.T) *server {
	s := &server{t: t, status: 200}
	s.srv = httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		body, _ := io.ReadAll(r.Body)
		q := r.URL.Query()
		sum := md5.Sum(body) //nolint:gosec // protocol
		if q.Get("body_md5") != hex.EncodeToString(sum[:]) {
			t.Errorf("body_md5 = %s", q.Get("body_md5"))
		}
		// Recompute the signature from the received query, as the server.
		params := map[string]string{}
		for k := range q {
			if k != "auth_key" && k != "auth_timestamp" && k != "auth_version" && k != "auth_signature" {
				params[k] = q.Get(k)
			}
		}
		want := SignQuery(q.Get("auth_key"), testSecret, "POST", r.URL.Path, params, time.Unix(atoi(q.Get("auth_timestamp")), 0))
		if !strings.HasSuffix(want, "auth_signature="+q.Get("auth_signature")) {
			t.Errorf("signature %s, want %s", q.Get("auth_signature"), want)
		}
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		s.mu.Lock()
		s.reqs = append(s.reqs, request{Path: r.URL.Path, Query: q, Body: m, Raw: string(body)})
		status := s.status
		s.mu.Unlock()
		w.WriteHeader(status)
		if status != 200 {
			_, _ = w.Write([]byte("Unknown auth_key"))
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func atoi(s string) int64 {
	var n int64
	for _, c := range s {
		n = n*10 + int64(c-'0')
	}
	return n
}

func (s *server) requests() []request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]request(nil), s.reqs...)
}

func (s *server) client(t *testing.T, mod ...func(*Config)) *Client {
	t.Helper()
	u, _ := url.Parse(s.srv.URL)
	cfg := Config{Key: testKey, Secret: testSecret, AppID: "3", Host: u.Hostname(), Scheme: "http", Now: func() time.Time { return fixed }}
	_, port, _ := strings.Cut(u.Host, ":")
	cfg.Port = int(atoi(port))
	for _, f := range mod {
		f(&cfg)
	}
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// Source: pusher-php-server's build_auth_query_params (vector computed by
// PHP: body {"name":"foo","data":"{\"a\":1}","channels":["c"]}, timestamp
// 1353088179).
func TestSignQuery(t *testing.T) {
	q := SignQuery(testKey, testSecret, "POST", "/apps/3/events", map[string]string{"body_md5": "6020882c9047e76b214ca70bb2c0e6aa"}, fixed)
	want := "auth_key=278d425bdf160c739803&auth_timestamp=1353088179&auth_version=1.0&body_md5=6020882c9047e76b214ca70bb2c0e6aa" +
		"&auth_signature=74bb24d6dc9ab55109d83e8823deb19a97bb7824e1e1a11b2b4562f23c14492c"
	if q != want {
		t.Errorf("query = %s", q)
	}
}

func TestTrigger(t *testing.T) {
	s := newServer(t)
	c := s.client(t)
	ctx := context.Background()
	if err := c.Trigger(ctx, []string{"c"}, "foo", map[string]any{"a": 1}, ""); err != nil {
		t.Fatal(err)
	}
	reqs := s.requests()
	if len(reqs) != 1 || reqs[0].Path != "/apps/3/events" || reqs[0].Raw != `{"name":"foo","data":"{\"a\":1}","channels":["c"]}` {
		t.Fatalf("request = %+v", reqs)
	}
	if reqs[0].Query.Get("auth_timestamp") != "1353088179" || reqs[0].Query.Get("auth_version") != "1.0" {
		t.Errorf("query = %v", reqs[0].Query)
	}
	if err := c.Trigger(ctx, []string{"a", "b"}, "e", "raw", "1.2"); err != nil {
		t.Fatal(err)
	}
	if b := s.requests()[1].Body; b["data"] != "raw" || b["socket_id"] != "1.2" {
		t.Errorf("body = %v", b)
	}

	// Validation.
	many := make([]string, 101)
	for i := range many {
		many[i] = "c"
	}
	for _, tc := range []struct {
		channels []string
		socket   string
	}{
		{many, ""}, {[]string{"bad channel"}, ""}, {[]string{strings.Repeat("a", 201)}, ""}, {[]string{"c"}, "1.2:3"},
		{[]string{"private-encrypted-a", "b"}, ""}, {[]string{"private-encrypted-a"}, ""},
	} {
		if err := c.Trigger(ctx, tc.channels, "e", "d", tc.socket); err == nil {
			t.Errorf("%v %q accepted", len(tc.channels), tc.socket)
		}
	}
	if err := c.Trigger(ctx, []string{"c"}, "e", func() {}, ""); err == nil {
		t.Error("unencodable data")
	}

	// API errors.
	s.status = 401
	err := c.Trigger(ctx, []string{"c"}, "e", "d", "")
	var api *APIError
	if !errors.As(err, &api) || api.Status != 401 || api.Error() != "Unknown auth_key" {
		t.Errorf("err = %v", err)
	}
	// Transport errors.
	c2 := s.client(t, func(cfg *Config) { cfg.Port = 1 })
	if err := c2.Trigger(ctx, []string{"c"}, "e", "d", ""); err == nil {
		t.Error("unreachable server")
	}
}

func TestTriggerBatch(t *testing.T) {
	s := newServer(t)
	key := []byte(strings.Repeat("k", 32))
	c := s.client(t, func(cfg *Config) { cfg.EncryptionMasterKey = key; cfg.Path = "/base/" })
	err := c.TriggerBatch(context.Background(), []Event{
		{Channel: "a", Name: "e1", Data: map[string]any{"x": 1}},
		{Channel: "private-encrypted-b", Name: "e2", Data: "secret", SocketID: "1.1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := s.requests()[0]
	if r.Path != "/base/apps/3/batch_events" {
		t.Errorf("path = %s", r.Path)
	}
	batch := r.Body["batch"].([]any)
	first, second := batch[0].(map[string]any), batch[1].(map[string]any)
	if first["channel"] != "a" || first["data"] != `{"x":1}` || second["socket_id"] != "1.1" {
		t.Errorf("batch = %v", batch)
	}
	if plain, err := c.Decrypt("private-encrypted-b", second["data"].(string)); err != nil || plain != "secret" {
		t.Errorf("decrypt = %q %v", plain, err)
	}
	for _, bad := range []Event{{Channel: "bad channel"}, {Channel: "a", SocketID: "x"}, {Channel: "a", Data: func() {}}} {
		if err := c.TriggerBatch(context.Background(), []Event{bad}); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	noKey := s.client(t)
	if err := noKey.TriggerBatch(context.Background(), []Event{{Channel: "private-encrypted-b", Data: "x"}}); err == nil {
		t.Error("encrypted without key")
	}
}

// Source: pusher-php-server's AuthorizeChannel, AuthorizePresenceChannel,
// AuthenticateUser and shared secret tests (vectors computed by PHP).
func TestAuthorize(t *testing.T) {
	c, err := NewClient(Config{Key: testKey, Secret: testSecret, AppID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.AuthorizeChannel("private-foobar", "1234.1234", "")
	if err != nil || res["auth"] != testKey+":58df8b0c36d6982b82c3ecf6b4662e34fe8c25bba48f5369f135bf843651c3a4" || len(res) != 1 {
		t.Errorf("private = %v %v", res, err)
	}
	res, err = c.AuthorizePresenceChannel("presence-foobar", "1234.1234", 10, map[string]any{"name": "Mr. Channels"})
	if err != nil || res["auth"] != testKey+":31935e7d86dba64c2a90aed31fdc61869f9b22ba9d8863bba239c03ca481bc80" ||
		res["channel_data"] != `{"user_id":10,"user_info":{"name":"Mr. Channels"}}` {
		t.Errorf("presence = %v %v", res, err)
	}
	res, _ = c.AuthorizePresenceChannel("presence-foobar", "1234.1234", "u", map[string]any{})
	if res["channel_data"] != `{"user_id":"u"}` {
		t.Errorf("empty info = %v", res)
	}
	res, err = c.AuthenticateUser("1234.1234", map[string]any{"id": "12345"})
	if err != nil || res["auth"] != testKey+":4708d583dada6a56435fb8bc611c77c359a31eebde13337c16ab43aa6de336ba" || res["user_data"] != `{"id":"12345"}` {
		t.Errorf("user = %v %v", res, err)
	}
	for _, bad := range []map[string]any{{"id": 1}, {"id": ""}, {}} {
		if _, err := c.AuthenticateUser("1234.1234", bad); err == nil {
			t.Errorf("user %v accepted", bad)
		}
	}
	if _, err := c.AuthenticateUser("x", map[string]any{"id": "1"}); err == nil {
		t.Error("bad socket")
	}
	if _, err := c.AuthorizeChannel("bad channel", "1.1", ""); err == nil {
		t.Error("bad channel")
	}
	if _, err := c.AuthorizeChannel("private-a", "1.1.1", ""); err == nil {
		t.Error("bad socket")
	}
	if _, err := c.AuthorizeChannel("private-encrypted-x", "1.1", ""); err == nil {
		t.Error("encrypted without key")
	}
	if _, err := c.AuthorizePresenceChannel("presence-a", "1.1", 1, map[string]any{"f": func() {}}); err == nil {
		t.Error("unencodable info")
	}

	enc, _ := NewClient(Config{Key: testKey, Secret: testSecret, AppID: "1", EncryptionMasterKey: []byte(strings.Repeat("k", 32))})
	res, err = enc.AuthorizeChannel("private-encrypted-x", "1.1", "")
	if err != nil || res["shared_secret"] != "mA1o1C9jkj3s/HiI3zFDn3BLY7n3xqf+o7KgA669cZo=" {
		t.Errorf("shared secret = %v %v", res, err)
	}
	for _, v := range []any{nil, false, "", "0", []any{}, true, "x", []any{1}, 1} {
		if nonEmpty(v) != broadcast.Truthy(v) {
			t.Errorf("nonEmpty(%#v)", v)
		}
	}
}

func TestDecryptErrors(t *testing.T) {
	c, _ := NewClient(Config{Key: "k", Secret: "s", AppID: "1", EncryptionMasterKey: []byte(strings.Repeat("k", 32))})
	for _, m := range []string{"{", `{"nonce":"!","ciphertext":""}`, `{"nonce":"` + base64.StdEncoding.EncodeToString(make([]byte, 24)) + `","ciphertext":"AAAA"}`} {
		if _, err := c.Decrypt("private-encrypted-x", m); err == nil {
			t.Errorf("%s decrypted", m)
		}
	}
	noKey, _ := NewClient(Config{Key: "k", Secret: "s", AppID: "1"})
	if _, err := noKey.Decrypt("private-encrypted-x", "{}"); err == nil {
		t.Error("no key")
	}
}

func TestConfig(t *testing.T) {
	cfg, err := ConfigFromMap(map[string]any{
		"key": "k", "secret": "s", "app_id": 7,
		"options": map[string]any{
			"host": "https://ws.example.com", "port": "6001", "scheme": "https", "useTLS": true, "cluster": "eu",
			"timeout": 5, "path": "/p", "encryption_master_key_base64": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("m", 32))),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewClient(cfg)
	if err != nil || c.BaseURL() != "https://ws.example.com:6001" || c.Key() != "k" || cfg.AppID != "7" || cfg.Timeout != 5*time.Second {
		t.Errorf("client = %v %v %+v", c.BaseURL(), err, cfg)
	}
	cases := []struct {
		cfg  Config
		want string
	}{
		{Config{}, "https://api-mt1.pusher.com:443"},
		{Config{Cluster: "eu"}, "https://api-eu.pusher.com:443"},
		{Config{UseTLS: new(false)}, "http://api-mt1.pusher.com:80"},
		{Config{Host: "http://localhost", Port: 8080}, "https://localhost:8080"},
	}
	for _, tc := range cases {
		tc.cfg.Key, tc.cfg.Secret, tc.cfg.AppID = "k", "s", "1"
		c, err := NewClient(tc.cfg)
		if err != nil || c.BaseURL() != tc.want {
			t.Errorf("%+v: %s %v", tc.cfg, c.BaseURL(), err)
		}
	}
	if _, err := NewClient(Config{Key: "k"}); !errors.Is(err, ErrConfig) {
		t.Errorf("missing config = %v", err)
	}
	if _, err := NewClient(Config{Key: "k", Secret: "s", AppID: "1", EncryptionMasterKey: []byte("short")}); err == nil {
		t.Error("short key")
	}
	if _, err := ConfigFromMap(map[string]any{"options": map[string]any{"encryption_master_key_base64": "!"}}); err == nil {
		t.Error("bad base64")
	}
	cfg, _ = ConfigFromMap(map[string]any{"app_id": int64(3), "options": map[string]any{"port": 1.0, "encrypted": false}})
	if cfg.AppID != "3" || cfg.Port != 1 || *cfg.UseTLS {
		t.Errorf("cfg = %+v", cfg)
	}
	cfg, _ = ConfigFromMap(map[string]any{"app_id": 3.0, "options": map[string]any{"port": int64(2)}})
	if cfg.AppID != "3" || cfg.Port != 2 || str(nil) != "" {
		t.Errorf("cfg = %+v", cfg)
	}
}

// ctxFor is a request ctx with form input.
func ctxFor(t *testing.T, form url.Values) *http.Ctx {
	t.Helper()
	r := httptest.NewRequest(stdhttp.MethodPost, "/broadcasting/auth", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return htest.NewCtx(t, nil, r)
}

type user struct{ ID int }

func (u *user) AuthIdentifier() any { return u.ID }

// authEnv is a broadcaster and channels whose "test" channel answers
// result.
func authEnv(t *testing.T, result any, withUser, jsonp bool) (*Broadcaster, *broadcast.Channels) {
	t.Helper()
	c, err := NewClient(Config{Key: testKey, Secret: testSecret, AppID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	ch := broadcast.NewChannels()
	ch.ResolveUsersUsing(func(*http.Ctx, string) (any, error) {
		if withUser {
			return &user{ID: 42}, nil
		}
		return nil, nil
	})
	ch.Channel("test", func(context.Context, any, broadcast.Params) (any, error) { return result, nil })
	if jsonp {
		return New(c, JSONP()), ch
	}
	return New(c), ch
}

func isDenied(err error) bool {
	var he *gerrors.HTTPError
	return errors.As(err, &he) && he.Status == 403
}

// Source: PusherBroadcasterTest::testAuthCallValidAuthenticationResponseWithPrivateChannelWhenCallbackReturnTrue,
// testAuthCallValidAuthenticationResponseWithPresenceChannelWhenCallbackReturnAnArray,
// testAuthThrowAccessDeniedHttpException*, testValidAuthenticationResponseCallPusherSocketAuthMethodWithPrivateChannel,
// testValidAuthenticationResponseCallPusherPresenceAuthMethodWithPresenceChannel
func TestBroadcasterAuth(t *testing.T) {
	b, ch := authEnv(t, true, true, false)
	res, err := b.Auth(ctxFor(t, url.Values{"channel_name": {"private-test"}, "socket_id": {"1234.1234"}}), ch)
	m, _ := res.(map[string]any)
	if err != nil || !strings.HasPrefix(m["auth"].(string), testKey+":") || len(m) != 1 {
		t.Errorf("private = %v %v", res, err)
	}

	b, ch = authEnv(t, map[string]any{"name": "Taylor"}, true, false)
	res, err = b.Auth(ctxFor(t, url.Values{"channel_name": {"presence-test"}, "socket_id": {"1234.1234"}}), ch)
	m, _ = res.(map[string]any)
	if err != nil || m["channel_data"] != `{"user_id":42,"user_info":{"name":"Taylor"}}` {
		t.Errorf("presence = %v %v", res, err)
	}

	denied := []struct {
		channel  string
		result   any
		withUser bool
	}{
		{"private-test", false, true}, {"private-test", true, false},
		{"presence-test", nil, true}, {"presence-test", []any{1}, false}, {"", true, true},
	}
	for _, tc := range denied {
		b, ch := authEnv(t, tc.result, tc.withUser, false)
		if _, err := b.Auth(ctxFor(t, url.Values{"channel_name": {tc.channel}, "socket_id": {"1.1"}}), ch); !isDenied(err) {
			t.Errorf("%+v: %v", tc, err)
		}
	}
	// A channel_name array is denied.
	b, ch = authEnv(t, true, true, false)
	if _, err := b.Auth(ctxFor(t, url.Values{"channel_name": {"a", "b"}}), ch); !isDenied(err) {
		t.Errorf("array channel = %v", err)
	}
	// A bad socket ID is an error, not a grant.
	if _, err := b.Auth(ctxFor(t, url.Values{"channel_name": {"private-test"}, "socket_id": {"x"}}), ch); err == nil {
		t.Error("bad socket")
	}
}

// Source: PusherBroadcasterTest::testValidAuthenticationResponseWithJsonpCallback (jsonp
// allowed), testValidAuthenticationResponseIgnoresCallbackWhenJsonpIsNotAllowed
func TestBroadcasterJSONP(t *testing.T) {
	form := url.Values{"channel_name": {"private-test"}, "socket_id": {"1.1"}, "callback": {"cb"}}
	b, ch := authEnv(t, true, true, true)
	res, err := b.Auth(ctxFor(t, form), ch)
	if p, ok := res.(broadcast.JSONP); !ok || p.Callback != "cb" || err != nil {
		t.Errorf("jsonp = %v %v", res, err)
	}
	b, ch = authEnv(t, true, true, false)
	if res, _ := b.Auth(ctxFor(t, form), ch); reflect.TypeOf(res) != reflect.TypeFor[map[string]any]() {
		t.Errorf("without jsonp = %T", res)
	}
}

// Source: PusherBroadcasterTest::testUserAuthenticationForPusher
func TestBroadcasterAuthenticateUser(t *testing.T) {
	b, _ := authEnv(t, true, true, false)
	res, err := b.AuthenticateUser(ctxFor(t, url.Values{"socket_id": {"1234.1234"}}), map[string]any{"id": "12345"})
	m, _ := res.(map[string]any)
	if err != nil || m["auth"] != testKey+":4708d583dada6a56435fb8bc611c77c359a31eebde13337c16ab43aa6de336ba" {
		t.Errorf("user = %v %v", res, err)
	}
}

// Source: PusherBroadcaster::broadcast (socket_id from the payload,
// chunks of 100, encrypted channels one by one, "Pusher error: %s.")
func TestBroadcast(t *testing.T) {
	s := newServer(t)
	b := New(s.client(t, func(c *Config) { c.EncryptionMasterKey = []byte(strings.Repeat("k", 32)) }))
	channels := make([]string, 0, 152)
	for i := range 150 {
		channels = append(channels, "c"+string(rune('a'+i%26))+strings.Repeat("x", i/26))
	}
	channels = append(channels, "private-encrypted-1", "private-encrypted-2")
	payload := map[string]any{"foo": "bar", "socket": "1.2"}
	if err := b.Broadcast(context.Background(), channels, "ev", payload); err != nil {
		t.Fatal(err)
	}
	if payload["socket"] != "1.2" {
		t.Error("payload modified")
	}
	reqs := s.requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests", len(reqs))
	}
	if n := len(reqs[0].Body["channels"].([]any)); n != 100 || len(reqs[1].Body["channels"].([]any)) != 50 {
		t.Errorf("chunks = %d", n)
	}
	if reqs[0].Body["data"] != `{"foo":"bar"}` || reqs[0].Body["socket_id"] != "1.2" || reqs[0].Body["name"] != "ev" {
		t.Errorf("body = %v", reqs[0].Body)
	}
	enc := reqs[2].Body
	if plain, err := b.Client().Decrypt("private-encrypted-1", enc["data"].(string)); err != nil || plain != `{"foo":"bar"}` {
		t.Errorf("encrypted = %q %v", plain, err)
	}
	// Without socket and payload.
	if err := b.Broadcast(context.Background(), []string{"a"}, "ev", map[string]any{"socket": nil}); err != nil {
		t.Fatal(err)
	}
	if r := s.requests()[4]; r.Body["data"] != "[]" || r.Body["socket_id"] != nil {
		t.Errorf("empty = %v", r.Body)
	}
	s.status = 403
	err := b.Broadcast(context.Background(), []string{"a"}, "ev", nil)
	var be *broadcast.Error
	if !errors.As(err, &be) || be.Message != "Pusher error: Unknown auth_key." {
		t.Errorf("err = %v", err)
	}
	if err := b.Broadcast(context.Background(), []string{"bad channel"}, "ev", nil); err == nil || errors.As(err, &be) {
		t.Errorf("validation err = %v", err)
	}
	if err := b.Broadcast(context.Background(), []string{"a"}, "ev", map[string]any{"f": func() {}}); err == nil {
		t.Error("unencodable payload")
	}
}

func TestRegister(t *testing.T) {
	m := broadcast.NewManager(broadcast.Config{Default: "pusher", Connections: map[string]map[string]any{
		"pusher": {"driver": "pusher", "key": "k", "secret": "s", "app_id": "1", "jsonp": true},
		"reverb": {"driver": "reverb", "key": "k", "secret": "s", "app_id": "1", "options": map[string]any{"host": "localhost", "port": 8080, "scheme": "http"}},
		"broken": {"driver": "pusher"},
		"badkey": {"driver": "pusher", "options": map[string]any{"encryption_master_key_base64": "!"}},
	}})
	Register(m)
	b, err := m.Connection()
	if pb, ok := b.(*Broadcaster); err != nil || !ok || !pb.jsonp {
		t.Errorf("pusher = %T %v", b, err)
	}
	b, err = m.Connection("reverb")
	if pb, ok := b.(*Broadcaster); err != nil || !ok || pb.Client().BaseURL() != "http://localhost:8080" {
		t.Errorf("reverb = %T %v", b, err)
	}
	for _, name := range []string{"broken", "badkey"} {
		if _, err := m.Connection(name); err == nil {
			t.Errorf("%s connected", name)
		}
	}
}
