package mercure

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/broadcast"
	gerrors "github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	htest "github.com/samehelhawary/golara-framework/http/httptest"
)

const secret = "!ChangeThisMercureHubJWTSecretKey!"

// update is one request the fake hub received.
type update struct {
	Auth        string
	ContentType string
	Form        url.Values
}

// hub is a fake Mercure hub.
type hub struct {
	mu     sync.Mutex
	got    []update
	status int
	body   string
	srv    *httptest.Server
}

func newHub(t *testing.T) *hub {
	h := &hub{status: 200, body: "urn:uuid:1"}
	h.srv = httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		h.mu.Lock()
		h.got = append(h.got, update{r.Header.Get("Authorization"), r.Header.Get("Content-Type"), form})
		status, body := h.status, h.body
		h.mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *hub) url() string { return h.srv.URL + "/.well-known/mercure" }

// verifyHS256 decodes and verifies a token independently of the package
// code, returning its claims.
func verifyHS256(t *testing.T, key, token string) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token %q has %d parts", token, len(parts))
	}
	head, _ := base64.RawURLEncoding.DecodeString(parts[0])
	var h map[string]any
	if err := json.Unmarshal(head, &h); err != nil || h["alg"] != "HS256" || h["typ"] != "JWT" {
		t.Fatalf("header = %s", head)
	}
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(parts[0] + "." + parts[1]))
	if want := base64.RawURLEncoding.EncodeToString(m.Sum(nil)); want != parts[2] {
		t.Fatalf("signature = %s, want %s", parts[2], want)
	}
	body, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]any
	if err := json.Unmarshal(body, &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestBroadcast(t *testing.T) {
	h := newHub(t)
	b, err := New(Config{URL: h.url(), JWTSecret: secret, TopicPrefix: "https://example.com/", Retry: 2 * time.Second},
		WithUpdateID(func(event string, _ map[string]any) string { return "id-" + event }))
	if err != nil {
		t.Fatal(err)
	}
	err = b.Broadcast(context.Background(), []string{"news", "private-orders.1", "presence-chat.2", "feed"}, "order.shipped",
		map[string]any{"status": "shipped", "socket": "1.2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.got) != 2 {
		t.Fatalf("got %d updates", len(h.got))
	}
	pub, priv := h.got[0], h.got[1]
	for _, u := range h.got {
		if u.ContentType != "application/x-www-form-urlencoded" {
			t.Errorf("content type = %q", u.ContentType)
		}
		token, ok := strings.CutPrefix(u.Auth, "Bearer ")
		if !ok {
			t.Fatalf("auth = %q", u.Auth)
		}
		if c := verifyHS256(t, secret, token); jsonOf(c) != `{"mercure":{"publish":["*"]}}` {
			t.Errorf("publisher claims = %v", c)
		}
		if u.Form.Get("type") != "order.shipped" || u.Form.Get("retry") != "2000" {
			t.Errorf("form = %v", u.Form)
		}
		if d := u.Form.Get("data"); d != `{"event":"order.shipped","data":{"socket":"1.2","status":"shipped"},"socket":"1.2"}` {
			t.Errorf("data = %s", d)
		}
	}
	if !slices.Equal(pub.Form["topic"], []string{"https://example.com/news", "https://example.com/feed"}) ||
		pub.Form.Has("private") || pub.Form.Get("id") != "id-order.shipped" {
		t.Errorf("public update = %v", pub.Form)
	}
	if !slices.Equal(priv.Form["topic"], []string{"https://example.com/private-orders.1", "https://example.com/presence-chat.2"}) ||
		priv.Form.Get("private") != "on" || priv.Form.Get("id") != "id-order.shipped-private" {
		t.Errorf("private update = %v", priv.Form)
	}

	// Only private channels, an empty payload, no channels.
	h.got = nil
	if err := b.Broadcast(context.Background(), []string{"private-a"}, "ev", nil); err != nil {
		t.Fatal(err)
	}
	if len(h.got) != 1 || h.got[0].Form.Get("data") != `{"event":"ev","data":[],"socket":null}` || h.got[0].Form.Get("private") != "on" {
		t.Errorf("got = %+v", h.got)
	}
	if err := b.Broadcast(context.Background(), nil, "ev", nil); err != nil || len(h.got) != 1 {
		t.Errorf("no channels: %v %d", err, len(h.got))
	}
	if err := b.Broadcast(context.Background(), []string{"a"}, "ev", map[string]any{"f": func() {}}); err == nil {
		t.Error("unencodable payload")
	}
}

func TestPublisherToken(t *testing.T) {
	h := newHub(t)
	// A static token is sent as it is.
	b, err := New(Config{URL: h.url(), JWT: "static.jwt.token"})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Publish(context.Background(), url.Values{"topic": {"x"}, "data": {"raw"}}); err != nil {
		t.Fatal(err)
	}
	if h.got[0].Auth != "Bearer static.jwt.token" || h.got[0].Form.Get("data") != "raw" {
		t.Errorf("got = %+v", h.got[0])
	}
	// Custom claims.
	claims := map[string]any{"mercure": map[string]any{"publish": []string{"https://example.com/{id}"}}}
	b, err = New(Config{URL: h.url(), JWTSecret: secret, PublisherClaims: claims})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Broadcast(context.Background(), []string{"a"}, "ev", nil); err != nil {
		t.Fatal(err)
	}
	if c := verifyHS256(t, secret, strings.TrimPrefix(h.got[1].Auth, "Bearer ")); jsonOf(c) != jsonOf(claims) {
		t.Errorf("claims = %v", c)
	}
	if _, err := New(Config{URL: h.url(), JWTSecret: secret, PublisherClaims: map[string]any{"f": func() {}}}); err == nil {
		t.Error("unencodable claims")
	}
}

func TestHubError(t *testing.T) {
	h := newHub(t)
	b, _ := New(Config{URL: h.url(), JWTSecret: secret})
	h.status, h.body = 401, "Unauthorized\n"+strings.Repeat("x", 1000)
	err := b.Broadcast(context.Background(), []string{"a"}, "ev", nil)
	var be *broadcast.Error
	var he *HubError
	if !errors.As(err, &be) || !errors.As(err, &he) {
		t.Fatalf("err = %#v", err)
	}
	if he.Status != 401 || len(he.Body) != 512 || !strings.HasPrefix(he.Body, "Unauthorized\nxx") {
		t.Errorf("hub error = %d %q", he.Status, he.Body)
	}
	if !strings.HasPrefix(be.Message, "Mercure error: hub answered 401: Unauthorized") {
		t.Errorf("message = %q", be.Message)
	}
	h.body = ""
	if err := b.Broadcast(context.Background(), []string{"a"}, "ev", nil); err == nil || err.Error() != "Mercure error: hub answered 401" {
		t.Errorf("err = %v", err)
	}
	down, _ := New(Config{URL: "http://127.0.0.1:1/.well-known/mercure", JWTSecret: secret}, WithHTTPClient(&stdhttp.Client{Timeout: time.Second}))
	if err := down.Broadcast(context.Background(), []string{"a"}, "ev", nil); !errors.As(err, &be) || errors.As(err, &he) {
		t.Errorf("transport err = %v", err)
	}
	bad, _ := New(Config{URL: "http://bad host/", PublicURL: "https://hub", JWTSecret: secret})
	if err := bad.Broadcast(context.Background(), []string{"a"}, "ev", nil); err == nil {
		t.Error("bad url published")
	}
}

func ctxFor(t *testing.T, form url.Values, cookies ...*stdhttp.Cookie) (*http.Ctx, *httptest.ResponseRecorder) {
	t.Helper()
	r := httptest.NewRequest(stdhttp.MethodPost, "/broadcasting/auth", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, ck := range cookies {
		r.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	return htest.NewCtx(t, w, r), w
}

type user struct{ ID int }

func (u *user) AuthIdentifier() any { return u.ID }

var clock = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func authEnv(t *testing.T, cfg Config, result any, userID int) (*Broadcaster, *broadcast.Channels) {
	t.Helper()
	if cfg.URL == "" {
		cfg.URL = "https://hub.example.com/.well-known/mercure"
	}
	b, err := New(cfg, WithClock(func() time.Time { return clock }))
	if err != nil {
		t.Fatal(err)
	}
	ch := broadcast.NewChannels()
	ch.ResolveUsersUsing(func(*http.Ctx, string) (any, error) {
		if userID != 0 {
			return &user{ID: userID}, nil
		}
		return nil, nil
	})
	ch.Channel("orders.{id}", func(context.Context, any, broadcast.Params) (any, error) { return result, nil })
	ch.Channel("chat", func(context.Context, any, broadcast.Params) (any, error) { return result, nil })
	return b, ch
}

func setCookie(t *testing.T, w *httptest.ResponseRecorder) *stdhttp.Cookie {
	t.Helper()
	cks := w.Result().Cookies()
	if len(cks) != 1 {
		t.Fatalf("cookies = %v", cks)
	}
	return cks[0]
}

func TestAuthPrivate(t *testing.T) {
	b, ch := authEnv(t, Config{JWT: "pub", JWTSecret: "pubkey", SubscriberJWTSecret: secret, TopicPrefix: "https://example.com/"}, true, 42)
	c, w := ctxFor(t, url.Values{"channel_name": {"private-orders.1"}})
	res, err := b.Auth(c, ch)
	if err != nil {
		t.Fatal(err)
	}
	a, ok := res.(*Authorization)
	if !ok {
		t.Fatalf("res = %T", res)
	}
	claims := verifyHS256(t, secret, a.Token)
	want := `{"exp":` + jsonOf(clock.Add(time.Hour).Unix()) + `,"mercure":{"subscribe":["https://example.com/private-orders.1"]},"sub":"42"}`
	if jsonOf(claims) != want {
		t.Errorf("claims = %s", jsonOf(claims))
	}
	if a.Hub != "https://hub.example.com/.well-known/mercure" || !slices.Equal(a.Topics, []string{"https://example.com/private-orders.1"}) ||
		!slices.Equal(a.Granted, a.Topics) || a.ExpiresAt != clock.Add(time.Hour).Unix() {
		t.Errorf("authorization = %+v", a)
	}
	ck := setCookie(t, w)
	if ck.Name != "mercureAuthorization" || ck.Value != a.Token || ck.Path != "/.well-known/mercure" || !ck.HttpOnly ||
		!ck.Secure || ck.SameSite != stdhttp.SameSiteStrictMode || ck.MaxAge != 3600 || ck.Domain != "" {
		t.Errorf("cookie = %+v", ck)
	}

	// A second channel keeps the first one's topic.
	c, w = ctxFor(t, url.Values{"channel_name": {"private-orders.2"}}, ck)
	res, err = b.Auth(c, ch)
	if err != nil {
		t.Fatal(err)
	}
	a = res.(*Authorization)
	if !slices.Equal(a.Granted, []string{"https://example.com/private-orders.1", "https://example.com/private-orders.2"}) {
		t.Errorf("granted = %v", a.Granted)
	}
	if sub := verifyHS256(t, secret, setCookie(t, w).Value)["mercure"].(map[string]any)["subscribe"]; len(sub.([]any)) != 2 {
		t.Errorf("subscribe = %v", sub)
	}

	// Another user's, a forged or an expired cookie is not merged.
	other, _ := authEnv(t, Config{JWTSecret: secret}, true, 7)
	oc, _ := ctxFor(t, nil)
	stale, _ := other.Authorize(oc, AuthorizeOptions{Subject: "7"}, "private-orders.9")
	forged, _ := SignToken([]byte("other key"), map[string]any{"sub": "42", "exp": clock.Add(time.Hour).Unix(), "mercure": map[string]any{"subscribe": []string{"x"}}})
	expired, _ := SignToken([]byte(secret), map[string]any{"sub": "42", "exp": clock.Unix(), "mercure": map[string]any{"subscribe": []string{"x"}}})
	for _, tok := range []string{stale.Token, forged, expired, "garbage"} {
		c, _ := ctxFor(t, url.Values{"channel_name": {"private-orders.3"}}, &stdhttp.Cookie{Name: "mercureAuthorization", Value: tok})
		res, err := b.Auth(c, ch)
		if err != nil || len(res.(*Authorization).Granted) != 1 {
			t.Errorf("merged %q: %v %v", tok, res, err)
		}
	}
}

func TestAuthPresence(t *testing.T) {
	b, ch := authEnv(t, Config{JWTSecret: secret}, map[string]any{"name": "Ada"}, 42)
	c, _ := ctxFor(t, url.Values{"channel_name": {"presence-chat"}})
	res, err := b.Auth(c, ch)
	if err != nil {
		t.Fatal(err)
	}
	claims := verifyHS256(t, secret, res.(*Authorization).Token)
	if got := jsonOf(claims["mercure"]); got != `{"payload":{"user_id":42,"user_info":{"name":"Ada"}},"subscribe":["presence-chat"]}` {
		t.Errorf("mercure claim = %s", got)
	}
}

func TestAuthDenied(t *testing.T) {
	cases := []struct {
		channel string
		result  any
		userID  int
	}{
		{"private-orders.1", false, 42}, {"private-orders.1", true, 0}, {"presence-chat", nil, 42}, {"private-unknown", true, 42}, {"", true, 42},
	}
	for _, tc := range cases {
		b, ch := authEnv(t, Config{JWTSecret: secret}, tc.result, tc.userID)
		c, w := ctxFor(t, url.Values{"channel_name": {tc.channel}})
		_, err := b.Auth(c, ch)
		var he *gerrors.HTTPError
		if !errors.As(err, &he) || he.Status != 403 {
			t.Errorf("%+v: %v", tc, err)
		}
		if len(w.Result().Cookies()) != 0 {
			t.Errorf("%+v: cookie set", tc)
		}
	}
	b, ch := authEnv(t, Config{JWTSecret: secret}, true, 42)
	c, _ := ctxFor(t, url.Values{"channel_name": {"a", "b"}})
	if _, err := b.Auth(c, ch); !errors.Is(err, broadcast.ErrAccessDenied) {
		t.Errorf("array = %v", err)
	}
	// Publishing with a static token only: no key to sign subscriber tokens.
	b, ch = authEnv(t, Config{JWT: "static"}, true, 42)
	c, _ = ctxFor(t, url.Values{"channel_name": {"private-orders.1"}})
	if _, err := b.Auth(c, ch); !errors.Is(err, ErrNoSubscriberKey) {
		t.Errorf("no key = %v", err)
	}
	b, ch = authEnv(t, Config{JWTSecret: secret}, map[string]any{"f": func() {}}, 42)
	c, _ = ctxFor(t, url.Values{"channel_name": {"presence-chat"}})
	if _, err := b.Auth(c, ch); err == nil {
		t.Error("unencodable payload")
	}
}

func TestCookieOptions(t *testing.T) {
	secure := false
	b, _ := authEnv(t, Config{
		URL: "http://localhost:3000/.well-known/mercure", PublicURL: "https://mercure.example.com/hub", JWTSecret: secret, SubscriberTTL: time.Minute,
		Cookie: CookieConfig{Name: "sub", Path: "/", Domain: ".example.com", Secure: &secure, SameSite: stdhttp.SameSiteLaxMode},
	}, true, 1)
	c, w := ctxFor(t, nil)
	a, err := b.Authorize(c, AuthorizeOptions{}, "news")
	if err != nil {
		t.Fatal(err)
	}
	ck := setCookie(t, w)
	if ck.Name != "sub" || ck.Path != "/" || ck.Domain != "example.com" || ck.Secure || ck.SameSite != stdhttp.SameSiteLaxMode || ck.MaxAge != 60 {
		t.Errorf("cookie = %+v", ck)
	}
	if a.Hub != "https://mercure.example.com/hub" || b.HubURL() != a.Hub {
		t.Errorf("hub = %s", a.Hub)
	}
	if _, ok := verifyHS256(t, secret, a.Token)["sub"]; ok {
		t.Error("empty subject in token")
	}

	// Defaults from an http public URL without a path.
	b, _ = authEnv(t, Config{URL: "http://localhost:3000", JWTSecret: secret}, true, 1)
	c, w = ctxFor(t, nil)
	if _, err := b.Authorize(c, AuthorizeOptions{}, "news"); err != nil {
		t.Fatal(err)
	}
	if ck := setCookie(t, w); ck.Path != "/" || ck.Secure {
		t.Errorf("default cookie = %+v", ck)
	}

	// Disabled: no cookie, the token only in the answer, no merging.
	b, _ = authEnv(t, Config{JWTSecret: secret, Cookie: CookieConfig{Disabled: true}}, true, 1)
	prev, _ := SignToken([]byte(secret), map[string]any{"exp": clock.Add(time.Hour).Unix(), "mercure": map[string]any{"subscribe": []string{"old"}}})
	c, w = ctxFor(t, nil, &stdhttp.Cookie{Name: DefaultCookieName, Value: prev})
	a, err = b.Authorize(c, AuthorizeOptions{}, "news", "feed")
	if err != nil || a.Token == "" || len(w.Result().Cookies()) != 0 || !slices.Equal(a.Granted, []string{"news", "feed"}) {
		t.Errorf("disabled = %+v %v %v", a, err, w.Result().Cookies())
	}
}

func TestTopicLimit(t *testing.T) {
	b, _ := authEnv(t, Config{JWTSecret: secret}, true, 1)
	var ck *stdhttp.Cookie
	for i := range maxTopics + 5 {
		var cks []*stdhttp.Cookie
		if ck != nil {
			cks = append(cks, ck)
		}
		c, w := ctxFor(t, nil, cks...)
		if _, err := b.Authorize(c, AuthorizeOptions{Subject: "1"}, "c"+jsonOf(i)); err != nil {
			t.Fatal(err)
		}
		ck = setCookie(t, w)
	}
	sub := verifyHS256(t, secret, ck.Value)["mercure"].(map[string]any)["subscribe"].([]any)
	if len(sub) != maxTopics || sub[0] != "c5" || sub[maxTopics-1] != "c36" {
		t.Errorf("subscribe = %v", sub)
	}
}

func TestDiscover(t *testing.T) {
	b, _ := New(Config{URL: "https://hub.example.com/.well-known/mercure", JWT: "x"})
	c, w := ctxFor(t, nil)
	b.Discover(c)
	if got := w.Header().Get("Link"); got != `<https://hub.example.com/.well-known/mercure>; rel="mercure"` {
		t.Errorf("link = %q", got)
	}
}

func TestToken(t *testing.T) {
	tok, err := SignToken([]byte("k"), map[string]any{"a": 1})
	if err != nil {
		t.Fatal(err)
	}
	var dst map[string]any
	if err := VerifyToken([]byte("k"), tok, &dst); err != nil || dst["a"] != 1.0 {
		t.Errorf("verify = %v %v", dst, err)
	}
	parts := strings.Split(tok, ".")
	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	for _, bad := range []string{
		"a.b", "!." + parts[1] + "." + parts[2], none + "." + parts[1] + "." + parts[2],
		parts[0] + "." + parts[1] + ".x", parts[0] + ".!!." + sign([]byte("k"), parts[0]+".!!"),
	} {
		if err := VerifyToken([]byte("k"), bad, &dst); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := SignToken([]byte("k"), func() {}); err == nil {
		t.Error("unencodable claims")
	}
}

func TestConfig(t *testing.T) {
	c, err := ConfigFromMap(map[string]any{
		"driver": "mercure", "url": "http://hub/.well-known/mercure", "public_url": "https://example.com/.well-known/mercure",
		"jwt": "tok", "jwt_secret": "s", "subscriber_jwt_secret": "ss", "topic_prefix": "https://example.com/",
		"publisher_claims": map[string]any{"mercure": map[string]any{"publish": []any{"a"}}},
		"timeout":          5, "subscriber_ttl": "2h", "retry": 1500.0,
		"cookie": map[string]any{"name": "n", "path": "/p", "domain": "d", "secure": true, "same_site": "None", "disabled": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.URL != "http://hub/.well-known/mercure" || c.PublicURL != "https://example.com/.well-known/mercure" || c.JWT != "tok" ||
		c.JWTSecret != "s" || c.SubscriberJWTSecret != "ss" || c.TopicPrefix != "https://example.com/" || c.PublisherClaims == nil ||
		c.Timeout != 5*time.Second || c.SubscriberTTL != 2*time.Hour || c.Retry != 1500*time.Millisecond {
		t.Errorf("config = %+v", c)
	}
	if ck := c.Cookie; ck.Name != "n" || ck.Path != "/p" || ck.Domain != "d" || !*ck.Secure || ck.SameSite != stdhttp.SameSiteNoneMode || !ck.Disabled {
		t.Errorf("cookie = %+v", ck)
	}
	for _, tc := range []struct {
		v    any
		unit time.Duration
		want time.Duration
	}{
		{int64(3), time.Second, 3 * time.Second}, {"1.5", time.Second, 1500 * time.Millisecond}, {"", time.Second, 0},
		{time.Minute, time.Second, time.Minute}, {nil, time.Second, 0},
	} {
		if got, err := duration(tc.v, tc.unit); err != nil || got != tc.want {
			t.Errorf("duration(%v) = %v %v", tc.v, got, err)
		}
	}
	for _, s := range []string{"lax", "strict"} {
		if _, err := ConfigFromMap(map[string]any{"cookie": map[string]any{"same_site": s}}); err != nil {
			t.Error(err)
		}
	}
	for _, bad := range []map[string]any{
		{"timeout": "soon"}, {"subscriber_ttl": true}, {"retry": "x"}, {"cookie": map[string]any{"same_site": "sometimes"}},
	} {
		if _, err := ConfigFromMap(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}

	if _, err := New(Config{JWT: "x"}); !errors.Is(err, ErrNoURL) {
		t.Errorf("no url = %v", err)
	}
	if _, err := New(Config{URL: "http://hub"}); !errors.Is(err, ErrNoCredentials) {
		t.Errorf("no credentials = %v", err)
	}
	if _, err := New(Config{URL: "http://hub", PublicURL: "::bad", JWT: "x"}); err == nil {
		t.Error("bad public url")
	}
	b, _ := New(Config{URL: "http://hub", JWTSecret: "k"})
	if got := b.Config(); got.SubscriberJWTSecret != "k" || got.SubscriberTTL != time.Hour || got.Cookie.Name != DefaultCookieName || got.Timeout != 0 {
		t.Errorf("defaults = %+v", got)
	}
	if b.Topic("a") != "a" {
		t.Errorf("topic = %s", b.Topic("a"))
	}

	h := newHub(t)
	m := broadcast.NewManager(broadcast.Config{Default: "mercure", Connections: map[string]map[string]any{
		"mercure": {"driver": "mercure", "url": h.url(), "jwt_secret": secret},
		"broken":  {"driver": "mercure", "url": h.url()},
		"invalid": {"driver": "mercure", "url": h.url(), "jwt": "x", "timeout": "soon"},
	}})
	Register(m, WithHTTPClient(h.srv.Client()))
	if err := m.Broadcast(context.Background(), []string{"a"}, "ev", nil); err != nil || len(h.got) != 1 {
		t.Errorf("manager broadcast = %v", err)
	}
	for _, name := range []string{"broken", "invalid"} {
		if _, err := m.Connection(name); err == nil {
			t.Errorf("%s connected", name)
		}
	}
}
