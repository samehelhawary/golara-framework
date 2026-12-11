package ably

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/samehelhawary/golara-framework/broadcast"
	gerrors "github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
)

const testKey = "abcd:efgh"

type published struct {
	Channel string
	User    string
	Pass    string
	Body    map[string]any
}

// server is a fake Ably REST API.
type server struct {
	mu     sync.Mutex
	got    []published
	status int
	body   string
	srv    *httptest.Server
}

func newServer(t *testing.T) *server {
	s := &server{status: 201}
	s.srv = httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		ch, _ := url.PathUnescape(strings.TrimSuffix(strings.TrimPrefix(r.URL.EscapedPath(), "/channels/"), "/messages"))
		u, p, _ := r.BasicAuth()
		raw, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		s.mu.Lock()
		s.got = append(s.got, published{ch, u, p, m})
		status, body := s.status, s.body
		s.mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *server) broadcaster(t *testing.T) *Broadcaster {
	t.Helper()
	u, _ := url.Parse(s.srv.URL)
	_, port, _ := strings.Cut(u.Host, ":")
	b, err := New(Config{Key: testKey, RestHost: u.Hostname(), TLS: new(false), Port: num(port)})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Source: AblyBroadcaster::broadcast, buildAblyMessage, formatChannels
func TestBroadcast(t *testing.T) {
	s := newServer(t)
	b := s.broadcaster(t)
	err := b.Broadcast(context.Background(), []string{"private-a", "presence-b", "c", "private-encrypted-d"}, "ev",
		map[string]any{"foo": "bar", "socket": "1.2"})
	if err != nil {
		t.Fatal(err)
	}
	var chans []string
	for _, p := range s.got {
		chans = append(chans, p.Channel)
		if p.User != "abcd" || p.Pass != "efgh" {
			t.Errorf("basic auth = %s:%s", p.User, p.Pass)
		}
	}
	if strings.Join(chans, ",") != "private:a,presence:b,public:c,private:encrypted-d" {
		t.Errorf("channels = %v", chans)
	}
	body := s.got[0].Body
	if body["name"] != "ev" || body["data"] != `{"foo":"bar","socket":"1.2"}` || body["encoding"] != "json" || body["connectionKey"] != "1.2" {
		t.Errorf("message = %v", body)
	}
	s.got = nil
	if err := b.Broadcast(context.Background(), []string{"x"}, "ev", nil); err != nil {
		t.Fatal(err)
	}
	if body := s.got[0].Body; body["data"] != "[]" || body["connectionKey"] != nil {
		t.Errorf("empty = %v", body)
	}

	s.status, s.body = 401, `{"error":{"message":"Invalid key","code":40100}}`
	err = b.Broadcast(context.Background(), []string{"x"}, "ev", nil)
	var be *broadcast.Error
	if !errors.As(err, &be) || be.Message != "Ably error: Invalid key" {
		t.Errorf("err = %v", err)
	}
	s.body = "plain failure"
	if err := b.Broadcast(context.Background(), []string{"x"}, "ev", nil); err == nil || err.Error() != "Ably error: plain failure" {
		t.Errorf("err = %v", err)
	}
	if err := b.Broadcast(context.Background(), []string{"x"}, "ev", map[string]any{"f": func() {}}); err == nil {
		t.Error("unencodable payload")
	}
	down, _ := New(Config{Key: testKey, RestHost: "127.0.0.1", TLS: new(false), Port: 1})
	if err := down.Broadcast(context.Background(), []string{"x"}, "ev", nil); !errors.As(err, &be) {
		t.Errorf("transport err = %v", err)
	}
}

func ctxFor(t *testing.T, form url.Values) *http.Ctx {
	t.Helper()
	r := httptest.NewRequest(stdhttp.MethodPost, "/broadcasting/auth", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := http.AcquireCtx(httptest.NewRecorder(), r)
	t.Cleanup(func() { http.ReleaseCtx(c) })
	return c
}

type user struct{ ID int }

func (u *user) AuthIdentifier() any { return u.ID }

func authEnv(t *testing.T, result any, withUser bool) (*Broadcaster, *broadcast.Channels) {
	t.Helper()
	b, err := New(Config{Key: testKey})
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
	return b, ch
}

func isDenied(err error) bool {
	var he *gerrors.HTTPError
	return errors.As(err, &he) && he.Status == 403
}

// Source: AblyBroadcasterTest::testAuthCallValidAuthenticationResponseWithPrivateChannelWhenCallbackReturnTrue,
// testAuthCallValidAuthenticationResponseWithPresenceChannelWhenCallbackReturnAnArray,
// testAuthThrowAccessDeniedHttpException*; signatures computed by PHP
// with AblyBroadcaster::generateAblySignature.
func TestAuth(t *testing.T) {
	b, ch := authEnv(t, true, true)
	res, err := b.Auth(ctxFor(t, url.Values{"channel_name": {"private-test"}, "socket_id": {"1234.1234"}}), ch)
	m, _ := res.(map[string]any)
	if err != nil || m["auth"] != "abcd:"+b.Signature("private-test", "1234.1234", nil) || len(m) != 1 {
		t.Errorf("private = %v %v", res, err)
	}
	// The signature, against a vector computed by PHP.
	if sig := b.Signature("private:test", "1234.1234", nil); sig != "bb81671c427987184c0a4700f7eb93061ee0b5bc724ccd6c00bf08618e867f99" {
		t.Errorf("signature = %s", sig)
	}

	b, ch = authEnv(t, map[string]any{"name": "Taylor"}, true)
	res, err = b.Auth(ctxFor(t, url.Values{"channel_name": {"presence-test"}, "socket_id": {"1234.1234"}}), ch)
	m, _ = res.(map[string]any)
	if err != nil || m["channel_data"] != `{"user_id":"42","user_info":{"name":"Taylor"}}` {
		t.Fatalf("presence = %v %v", res, err)
	}
	if want := "abcd:" + b.Signature("presence-test", "1234.1234", []byte(m["channel_data"].(string))); m["auth"] != want {
		t.Errorf("presence auth = %v", m["auth"])
	}
	if sig := b.Signature("presence:test", "1234.1234", []byte(`{"user_id":"42","user_info":{"name":"Taylor"}}`)); sig != "74d83c189eadc3496f1e179ee0aff82f38b45e69421d69ead21f2b3b95ad4145" {
		t.Errorf("presence signature = %s", sig)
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
		b, ch := authEnv(t, tc.result, tc.withUser)
		if _, err := b.Auth(ctxFor(t, url.Values{"channel_name": {tc.channel}}), ch); !isDenied(err) {
			t.Errorf("%+v: %v", tc, err)
		}
	}
	if _, err := b.Auth(ctxFor(t, url.Values{"channel_name": {"a", "b"}}), ch); !isDenied(err) {
		t.Errorf("array = %v", err)
	}
	b, ch = authEnv(t, map[string]any{"f": func() {}}, true)
	if _, err := b.Auth(ctxFor(t, url.Values{"channel_name": {"presence-test"}}), ch); err == nil || isDenied(err) {
		t.Errorf("unencodable info = %v", err)
	}
}

func TestUserData(t *testing.T) {
	cases := []struct {
		id, info any
		want     string
	}{
		{42, map[string]any{"a": 1}, `{"user_id":"42","user_info":{"a":1}}`},
		{"u", true, `{"user_id":"u","user_info":true}`},
		{0, true, `{"user_info":true}`},
		{nil, nil, `[]`},
		{"x", []any{}, `{"user_id":"x"}`},
	}
	for _, tc := range cases {
		if got, err := userData(tc.id, tc.info); err != nil || string(got) != tc.want {
			t.Errorf("userData(%v, %v) = %s %v", tc.id, tc.info, got, err)
		}
	}
	b, _ := New(Config{Key: testKey})
	if b.Signature("presence:x", "1.1", nil) == b.Signature("presence:x", "1.1", []byte("[]")) {
		t.Error("user data not signed")
	}
}

// Source: AblyBroadcasterTest (normalizeChannelName, isGuardedChannel)
func TestChannelNames(t *testing.T) {
	for in, want := range map[string]string{
		"private-a": "a", "presence-b": "b", "private-encrypted-c": "encrypted-c", "public-d": "public-d", "e": "e",
	} {
		if got := NormalizeChannelName(in); got != want {
			t.Errorf("NormalizeChannelName(%q) = %q", in, got)
		}
	}
}

func TestConfig(t *testing.T) {
	cases := []struct {
		cfg  map[string]any
		want string
	}{
		{map[string]any{"key": testKey}, "https://rest.ably.io:443"},
		{map[string]any{"key": testKey, "environment": "sandbox"}, "https://sandbox-rest.ably.io:443"},
		{map[string]any{"key": testKey, "environment": "production"}, "https://rest.ably.io:443"},
		{map[string]any{"key": testKey, "restHost": "localhost", "tls": false, "port": 8080}, "http://localhost:8080"},
		{map[string]any{"key": testKey, "tlsPort": "8443", "httpRequestTimeout": 2000.0}, "https://rest.ably.io:8443"},
		{map[string]any{"key": testKey, "tls": false, "port": int64(81)}, "http://rest.ably.io:81"},
	}
	for _, tc := range cases {
		b, err := New(ConfigFromMap(tc.cfg))
		if err != nil || b.BaseURL() != tc.want {
			t.Errorf("%v: %v %v", tc.cfg, b, err)
		}
	}
	if c := ConfigFromMap(map[string]any{"httpRequestTimeout": 1500}); c.Timeout.Milliseconds() != 1500 {
		t.Errorf("timeout = %v", c.Timeout)
	}
	if _, err := New(Config{Key: "nocolon"}); !errors.Is(err, ErrNoKey) {
		t.Errorf("err = %v", err)
	}

	m := broadcast.NewManager(broadcast.Config{Default: "ably", Connections: map[string]map[string]any{
		"ably":   {"driver": "ably", "key": testKey},
		"broken": {"driver": "ably"},
	}})
	Register(m)
	if b, err := m.Connection(); err != nil {
		t.Errorf("ably = %T %v", b, err)
	}
	if _, err := m.Connection("broken"); err == nil {
		t.Error("broken connected")
	}
}
