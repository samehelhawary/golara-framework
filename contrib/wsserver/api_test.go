package wsserver

import (
	"crypto/md5" //nolint:gosec // protocol
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestChannelsAPI(t *testing.T) {
	t.Parallel()
	h := start(t, testApp())
	a, b := h.connect(), h.connect()
	h.subscribe(a, "presence-room", "1", nil)
	h.subscribe(b, "presence-room", "2", nil)
	a.expect("pusher_internal:member_added")
	h.subscribe(a, "news")
	h.subscribe(b, "news")

	tests := []struct {
		name   string
		path   string
		params map[string]string
		status int
		want   string
	}{
		{"all channels", "/channels", nil, 200, `map[channels:map[news:map[] presence-room:map[]]]`},
		{"prefix", "/channels", map[string]string{"filter_by_prefix": "presence-", "info": "user_count"}, 200,
			`map[channels:map[presence-room:map[user_count:2]]]`},
		{"user_count needs presence", "/channels", map[string]string{"info": "user_count"}, 400, ""},
		{"channel", "/channels/news", map[string]string{"info": "subscription_count"}, 200, `map[occupied:true subscription_count:2]`},
		{"presence channel", "/channels/presence-room", map[string]string{"info": "user_count"}, 200, `map[occupied:true user_count:2]`},
		{"unoccupied", "/channels/empty", nil, 200, `map[occupied:false]`},
		{"user_count of public", "/channels/news", map[string]string{"info": "user_count"}, 400, ""},
		{"users", "/channels/presence-room/users", nil, 200, `map[users:[map[id:1] map[id:2]]]`},
		{"users of empty", "/channels/presence-none/users", nil, 200, `map[users:[]]`},
		{"users of public", "/channels/news/users", nil, 400, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := h.get(tt.path, tt.params)
			if status != tt.status {
				t.Fatalf("status %d %v", status, body)
			}
			if tt.want != "" && sprint(body) != tt.want {
				t.Errorf("got %s, want %s", sprint(body), tt.want)
			}
		})
	}
	if got := h.srv.Channels(testID, "pres"); len(got) != 1 || got[0].Users != 2 {
		t.Errorf("Channels %+v", got)
	}
	if h.srv.Channels("nope", "") != nil {
		t.Error("unknown app")
	}
}

func TestAPIAuthentication(t *testing.T) {
	t.Parallel()
	h := start(t, testApp())
	path := "/apps/" + testID + "/channels"
	now := time.Now()
	good := signQuery(testKey, testSecret, "GET", path, nil, now)

	tests := []struct {
		name   string
		method string
		path   string
		body   string
		status int
	}{
		{"good", "GET", path + "?" + good, "", 200},
		{"bad signature", "GET", path + "?" + signQuery(testKey, "wrong", "GET", path, nil, now), "", 401},
		{"no signature", "GET", path, "", 401},
		{"wrong key", "GET", path + "?" + signQuery("other", testSecret, "GET", path, nil, now), "", 401},
		{"expired", "GET", path + "?" + signQuery(testKey, testSecret, "GET", path, nil, now.Add(-time.Hour)), "", 401},
		{"bad timestamp", "GET", path + "?auth_key=" + testKey + "&auth_timestamp=x", "", 401},
		{"other method", "POST", path + "?" + good, "", 405},
		{"unknown app", "GET", "/apps/9/channels?" + good, "", 404},
		{"body_md5", "POST", "/apps/" + testID + "/events?" + signQuery(testKey, testSecret, "POST", "/apps/"+testID+"/events",
			map[string]string{"body_md5": "00"}, now), `{"name":"x","channels":["a"],"data":"d"}`, 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := h.do(tt.method, tt.path, strings.NewReader(tt.body))
			if status != tt.status {
				t.Errorf("status %d %v", status, body)
			}
		})
	}
}

// post sends a signed POST with a raw body.
func (h *harness) post(path, body string) (int, map[string]any) {
	h.t.Helper()
	full := "/apps/" + testID + path
	sum := md5.Sum([]byte(body)) //nolint:gosec // protocol
	q := signQuery(testKey, testSecret, "POST", full, map[string]string{"body_md5": hex.EncodeToString(sum[:])}, time.Now())
	return h.do("POST", full+"?"+q, strings.NewReader(body))
}

func TestEventsAPIValidation(t *testing.T) {
	t.Parallel()
	h := start(t, testApp())
	c := h.connect()
	h.subscribe(c, "presence-room", "1", nil)
	many := make([]string, 101)
	for i := range many {
		many[i] = `"c` + strconv.Itoa(i) + `"`
	}
	tests := []struct {
		name, path, body string
		status           int
		want             string
	}{
		{"invalid json", "/events", `{`, 400, ""},
		{"no name", "/events", `{"channels":["a"],"data":"d"}`, 400, ""},
		{"no channels", "/events", `{"name":"x","data":"d"}`, 400, ""},
		{"too many channels", "/events", `{"name":"x","data":"d","channels":[` + strings.Join(many, ",") + `]}`, 400, ""},
		{"bad channel", "/events", `{"name":"x","data":"d","channels":["a b"]}`, 400, ""},
		{"bad socket", "/events", `{"name":"x","data":"d","channel":"a","socket_id":"abc"}`, 400, ""},
		{"single channel", "/events", `{"name":"x","data":"d","channel":"a"}`, 200, `map[]`},
		{"info", "/events", `{"name":"x","data":{"k":1},"channels":["presence-room"],"info":"user_count,subscription_count"}`, 200,
			`map[channels:map[presence-room:map[subscription_count:1 user_count:1]]]`},
		{"batch", "/batch_events", `{"batch":[{"channel":"a","name":"x","data":"d"}]}`, 200, `map[]`},
		{"batch info", "/batch_events", `{"batch":[{"channel":"presence-room","name":"x","data":"d","info":"user_count"},{"channel":"a","name":"y","data":"d"}]}`, 200,
			`map[batch:[map[user_count:1] map[]]]`},
		{"batch invalid", "/batch_events", `{"batch":[{"channel":"a","data":"d"}]}`, 400, ""},
		{"batch bad json", "/batch_events", `[`, 400, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := h.post(tt.path, tt.body)
			if status != tt.status {
				t.Fatalf("status %d %v", status, body)
			}
			if tt.want != "" && sprint(body) != tt.want {
				t.Errorf("got %s, want %s", sprint(body), tt.want)
			}
		})
	}
	// Non-string data arrives as its JSON text.
	e := c.expect("x")
	if e.str() != `{"k":1}` {
		t.Errorf("data %s", e.Data)
	}
}

func TestTerminateConnections(t *testing.T) {
	t.Parallel()
	h := start(t, testApp())
	member, signed, other := h.connect(), h.connect(), h.connect()
	h.subscribe(member, "presence-room", 7, nil)

	user := `{"id":"7","name":"Ann"}`
	signed.send("pusher:signin", map[string]any{"user_data": user, "auth": testKey + ":" + sign(testSecret, signed.socketID+"::user::"+user)})
	if f := signed.expect("pusher:signin_success"); !strings.Contains(f.str(), `\"id\":\"7\"`) && !strings.Contains(f.str(), `"id":"7"`) {
		t.Errorf("signin %s", f.str())
	}
	other.send("pusher:signin", map[string]any{"user_data": user, "auth": testKey + ":bad"})
	other.expect("pusher:error")

	status, _ := h.post("/users/7/terminate_connections", "")
	if status != 200 {
		t.Fatalf("status %d", status)
	}
	for _, c := range []*client{member, signed} {
		if code := c.closeCode(); code != CodeUnauthorized {
			t.Errorf("close %d", code)
		}
	}
	other.send("pusher:ping", map[string]any{})
	other.expect("pusher:pong")
}
