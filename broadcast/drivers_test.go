package broadcast

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/redis"
)

// redisManager connects to GOLARA_REDIS_URL (docker compose up -d redis)
// with prefix, or skips.
func redisManager(t *testing.T, prefix string) *redis.Manager {
	t.Helper()
	u := os.Getenv("GOLARA_REDIS_URL")
	if u == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	cfg, err := redis.ParseConfig(map[string]any{
		"options": map[string]any{"prefix": prefix},
		"default": map[string]any{"url": u},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := redis.NewManager(cfg)
	t.Cleanup(func() { _ = m.Close() })
	return m
}

// redisAuth is a RedisBroadcaster whose channels grant per test.
func redisAuth(t *testing.T, result any, withUser bool) (*RedisBroadcaster, *Channels) {
	t.Helper()
	b := NewRedisBroadcaster(nil, "", "")
	r := NewChannels()
	users := map[string]any{}
	if withUser {
		users[""] = &user{ID: 42}
	}
	r.ResolveUsersUsing(usersBy(users, nil))
	r.Channel("test", func(context.Context, any, Params) (any, error) { return result, nil })
	return b, r
}

// Source: RedisBroadcasterTest::testAuthCallValidAuthenticationResponseWithPrivateChannelWhenCallbackReturnTrue,
// testValidAuthenticationResponseWithPrivateChannel
func TestRedisAuthPrivate(t *testing.T) {
	b, r := redisAuth(t, true, true)
	c, _ := request(t, url.Values{"channel_name": {"private-test"}}, nil)
	res, err := b.Auth(c, r)
	if err != nil || string(res.(RawJSON)) != "true" {
		t.Errorf("auth = %v %v", res, err)
	}
}

// Source: RedisBroadcasterTest::testAuthCallValidAuthenticationResponseWithPresenceChannelWhenCallbackReturnAnArray,
// testValidAuthenticationResponseWithPresenceChannel
func TestRedisAuthPresence(t *testing.T) {
	b, r := redisAuth(t, map[string]any{"a": "b"}, true)
	c, _ := request(t, url.Values{"channel_name": {"presence-test"}}, nil)
	res, err := b.Auth(c, r)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.(RawJSON)); got != `{"channel_data":{"user_id":42,"user_info":{"a":"b"}}}` {
		t.Errorf("auth = %s", got)
	}
}

// Source: RedisBroadcasterTest::testAuthThrowAccessDeniedHttpExceptionWithPrivateChannelWhenCallbackReturnFalse,
// testAuthThrowAccessDeniedHttpExceptionWithPrivateChannelWhenRequestUserNotFound,
// testAuthThrowAccessDeniedHttpExceptionWithPresenceChannelWhenCallbackReturnNull,
// testAuthThrowAccessDeniedHttpExceptionWithPresenceChannelWhenRequestUserNotFound
func TestRedisAuthDenied(t *testing.T) {
	cases := []struct {
		channel  string
		result   any
		withUser bool
	}{
		{"private-test", false, true},
		{"private-test", true, false},
		{"presence-test", nil, true},
		{"presence-test", []any{1, 2, 3, 4}, false},
		{"", true, true},
	}
	for _, tc := range cases {
		b, r := redisAuth(t, tc.result, tc.withUser)
		c, _ := request(t, url.Values{"channel_name": {tc.channel}}, nil)
		if _, err := b.Auth(c, r); !isDenied(err) {
			t.Errorf("%s %v user=%v: err = %v", tc.channel, tc.result, tc.withUser, err)
		}
	}
}

// The key prefix is removed from the requested channel, as in the
// source's str_replace.
func TestRedisAuthPrefix(t *testing.T) {
	b := NewRedisBroadcaster(nil, "", "app_")
	r := NewChannels()
	r.ResolveUsersUsing(usersBy(map[string]any{"": &user{ID: 1}}, nil))
	r.Channel("test", func(context.Context, any, Params) (any, error) { return true, nil })
	c, _ := request(t, url.Values{"channel_name": {"private-app_test"}}, nil)
	if res, err := b.Auth(c, r); err != nil || string(res.(RawJSON)) != "true" {
		t.Errorf("auth = %v %v", res, err)
	}
}

// Source: RedisBroadcaster::broadcast (the message format and the Lua
// script publishing on every channel).
func TestRedisBroadcast(t *testing.T) {
	m := redisManager(t, "golara-bc-")
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	sub := conn.UniversalClient.Subscribe(ctx, "golara-bc-private-a", "golara-bc-b")
	defer func() { _ = sub.Close() }()
	if _, err := sub.Receive(ctx); err != nil {
		t.Fatal(err)
	}
	b := NewRedisBroadcaster(m, "", conn.Prefix())
	if err := b.Broadcast(ctx, nil, "ignored", nil); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"foo": "bar", "socket": "1.2"}
	if err := b.Broadcast(ctx, []string{"private-a", "b"}, "order.shipped", payload); err != nil {
		t.Fatal(err)
	}
	want := `{"event":"order.shipped","data":{"foo":"bar","socket":"1.2"},"socket":"1.2"}`
	got := map[string]string{}
	for range 2 {
		msg, err := sub.ReceiveMessage(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got[msg.Channel] = msg.Payload
	}
	if got["golara-bc-private-a"] != want || got["golara-bc-b"] != want {
		t.Errorf("messages = %v", got)
	}
	// An empty payload is an empty PHP array.
	if err := b.Broadcast(ctx, []string{"b"}, "e", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	msg, err := sub.ReceiveMessage(ctx)
	if err != nil || msg.Payload != `{"event":"e","data":[],"socket":null}` {
		t.Errorf("empty = %v %v", msg, err)
	}
	// Unknown connection.
	if err := NewRedisBroadcaster(m, "missing", "").Broadcast(ctx, []string{"b"}, "e", nil); err == nil {
		t.Error("missing connection accepted")
	}
}

// Source: LogBroadcaster::broadcast
func TestLogBroadcaster(t *testing.T) {
	var buf bytes.Buffer
	b := NewLogBroadcaster(slog.New(slog.NewTextHandler(&buf, nil)))
	if err := b.Broadcast(context.Background(), []string{"a", "private-b"}, "ev", map[string]any{"x": 1}); err != nil {
		t.Fatal(err)
	}
	want := "Broadcasting [ev] on channels [a, private-b] with payload:\\n{\\n    \\\"x\\\": 1\\n}"
	if !strings.Contains(buf.String(), want) {
		t.Errorf("log = %s", buf.String())
	}
	buf.Reset()
	_ = b.Broadcast(context.Background(), []string{"a"}, "ev", nil)
	if !strings.Contains(buf.String(), `payload:\n[]`) {
		t.Errorf("empty log = %s", buf.String())
	}
	if err := b.Broadcast(context.Background(), nil, "ev", map[string]any{"bad": func() {}}); err == nil {
		t.Error("unencodable payload accepted")
	}
	c, _ := request(t, nil, nil)
	if res, err := b.Auth(c, NewChannels()); res != nil || err != nil {
		t.Error("log auth")
	}
	if NewLogBroadcaster(nil).logger == nil {
		t.Error("default logger")
	}
	if res, err := (NullBroadcaster{}).Auth(c, NewChannels()); res != nil || err != nil {
		t.Error("null auth")
	}
	if err := (NullBroadcaster{}).Broadcast(context.Background(), []string{"a"}, "e", nil); err != nil {
		t.Error(err)
	}
}

func TestRecorder(t *testing.T) {
	r := NewRecorder()
	_ = r.Broadcast(context.Background(), []string{"a"}, "e", map[string]any{"k": "v"})
	if msgs := r.Messages(); len(msgs) != 1 || msgs[0].Event != "e" || !reflect.DeepEqual(msgs[0].Channels, []string{"a"}) {
		t.Errorf("messages = %+v", msgs)
	}
	r.Reset()
	if len(r.Messages()) != 0 {
		t.Error("reset")
	}
	ch := NewChannels()
	ch.ResolveUsersUsing(usersBy(map[string]any{"": &user{ID: 1}}, nil))
	ch.Channel("x", func(context.Context, any, Params) (any, error) { return "info", nil })
	c, _ := request(t, url.Values{"channel_name": {"private-x"}}, nil)
	if res, err := r.Auth(c, ch); err != nil || !reflect.DeepEqual(res, map[string]any{"result": "info"}) {
		t.Errorf("auth = %v %v", res, err)
	}
	c, _ = request(t, url.Values{"channel_name": {"a", "b"}}, nil)
	if _, err := r.Auth(c, ch); !isDenied(err) {
		t.Errorf("array channel = %v", err)
	}
}

func TestMarshalPayload(t *testing.T) {
	if b, _ := MarshalPayload(nil); string(b) != "[]" {
		t.Errorf("empty = %s", b)
	}
	if b, _ := MarshalPayload(map[string]any{"a": 1}); string(b) != `{"a":1}` {
		t.Errorf("payload = %s", b)
	}
	cause := errors.New("cause")
	e := &Error{Message: "Pusher error: x.", Err: cause}
	if e.Error() != "Pusher error: x." || !errors.Is(e, cause) {
		t.Error("Error")
	}
}
