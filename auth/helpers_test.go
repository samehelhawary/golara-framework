package auth_test

import (
	"context"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/session"
)

// plainHasher "hashes" by prefixing, so tests are fast and readable.
type plainHasher struct{ outdated bool }

func (h plainHasher) Make(p string) (string, error) { return "hashed:" + p, nil }
func (h plainHasher) Check(p, hashed string) bool   { return hashed == "hashed:"+p }
func (h plainHasher) NeedsRehash(string) bool       { return h.outdated }

// user is an in-memory Authenticatable.
type user struct {
	ID       int64
	Email    string
	Password string
	Token    string
	Verified bool
}

func (u *user) AuthIdentifierName() string { return "id" }
func (u *user) AuthIdentifier() any        { return u.ID }
func (u *user) AuthPasswordName() string   { return "password" }
func (u *user) AuthPassword() string       { return u.Password }
func (u *user) RememberToken() string      { return u.Token }
func (u *user) SetRememberToken(t string)  { u.Token = t }
func (u *user) RememberTokenName() string  { return "remember_token" }

func (u *user) HasVerifiedEmail() bool { return u.Verified }
func (u *user) MarkEmailAsVerified(context.Context) error {
	u.Verified = true
	return nil
}
func (u *user) EmailForVerification() string { return u.Email }

// memProvider is an in-memory UserProvider.
type memProvider struct {
	mu      sync.Mutex
	users   []*user
	hasher  auth.Hasher
	rehash  int
	tokens  int
	lookups int
}

func newProvider() *memProvider {
	return &memProvider{hasher: plainHasher{}, users: []*user{
		{ID: 1, Email: "taylor@example.com", Password: "hashed:secret"},
		{ID: 2, Email: "abigail@example.com", Password: "hashed:other", Token: "existing-token"},
	}}
}

func (p *memProvider) find(fn func(u *user) bool) auth.Authenticatable {
	for _, u := range p.users {
		if fn(u) {
			return u
		}
	}
	return nil
}

func toInt(id any) int64 {
	switch v := id.(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case string:
		var n int64
		_, _ = fmt.Sscan(v, &n)
		return n
	}
	return -1
}

func (p *memProvider) RetrieveByID(_ context.Context, id any) (auth.Authenticatable, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lookups++
	return p.find(func(u *user) bool { return u.ID == toInt(id) }), nil
}

func (p *memProvider) RetrieveByToken(ctx context.Context, id any, token string) (auth.Authenticatable, error) {
	u, _ := p.RetrieveByID(ctx, id)
	if u == nil || u.RememberToken() == "" || u.RememberToken() != token {
		return nil, nil
	}
	return u, nil
}

func (p *memProvider) UpdateRememberToken(_ context.Context, u auth.Authenticatable, token string) error {
	p.tokens++
	u.SetRememberToken(token)
	return nil
}

func (p *memProvider) RetrieveByCredentials(_ context.Context, c auth.Credentials) (auth.Authenticatable, error) {
	if e, ok := c["email"].(string); ok {
		return p.find(func(u *user) bool { return u.Email == e }), nil
	}
	if t, ok := c["api_token"].(string); ok {
		return p.find(func(u *user) bool { return u.Token == t }), nil
	}
	return nil, nil
}

func (p *memProvider) ValidateCredentials(_ context.Context, u auth.Authenticatable, c auth.Credentials) (bool, error) {
	pw, ok := c.Password()
	return ok && p.hasher.Check(pw, u.AuthPassword()), nil
}

func (p *memProvider) RehashPasswordIfRequired(_ context.Context, u auth.Authenticatable, c auth.Credentials, force bool) error {
	if !force && !p.hasher.NeedsRehash(u.AuthPassword()) {
		return nil
	}
	p.rehash++
	pw, _ := c.Password()
	u.(*user).Password = "hashed:" + pw
	return nil
}

// request builds a Ctx with a started memory session.
type request struct {
	c  *http.Ctx
	w  *httptest.ResponseRecorder
	st *session.Store
}

var sessions = session.NewMemoryHandler(120)

func newRequest(t *testing.T, method, target string, sessionID string, cookies ...*stdhttp.Cookie) *request {
	t.Helper()
	r := httptest.NewRequest(method, target, nil)
	for _, ck := range cookies {
		r.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	c := httpKit.Acquire(w, r)
	t.Cleanup(func() { httpKit.Release(c) })
	st := session.NewStore("golara_session", sessions, sessionID)
	if err := st.Start(c); err != nil {
		t.Fatal(err)
	}
	httpKit.SetSession(c, st)
	return &request{c: c, w: w, st: st}
}

func (r *request) save(t *testing.T) string {
	t.Helper()
	if err := r.st.Save(r.c); err != nil {
		t.Fatal(err)
	}
	return r.st.ID()
}

func cookieNamed(w *httptest.ResponseRecorder, name string) *stdhttp.Cookie {
	// Read the live headers: Result snapshots them on its first call.
	for _, ck := range (&stdhttp.Response{Header: w.Header()}).Cookies() {
		if ck.Name == name {
			return ck
		}
	}
	return nil
}

// recorder records the auth events in order.
type recorder struct {
	mu  sync.Mutex
	got []string
}

func (r *recorder) add(s string) {
	r.mu.Lock()
	r.got = append(r.got, s)
	r.mu.Unlock()
}

func (r *recorder) String() string { return strings.Join(r.got, ",") }

func record(d *events.Dispatcher) *recorder {
	rec := &recorder{}
	events.Listen(d, func(_ context.Context, e auth.Attempting) error { rec.add("Attempting"); return nil })
	events.Listen(d, func(_ context.Context, e auth.Validated) error { rec.add("Validated"); return nil })
	events.Listen(d, func(_ context.Context, e auth.Authenticated) error { rec.add("Authenticated"); return nil })
	events.Listen(d, func(_ context.Context, e auth.Login) error {
		rec.add(fmt.Sprintf("Login(%v)", e.Remember))
		return nil
	})
	events.Listen(d, func(_ context.Context, e auth.Failed) error { rec.add("Failed"); return nil })
	events.Listen(d, func(_ context.Context, e auth.Logout) error { rec.add("Logout"); return nil })
	events.Listen(d, func(_ context.Context, e auth.CurrentDeviceLogout) error { rec.add("CurrentDeviceLogout"); return nil })
	events.Listen(d, func(_ context.Context, e auth.OtherDeviceLogout) error { rec.add("OtherDeviceLogout"); return nil })
	events.Listen(d, func(_ context.Context, e auth.Verified) error { rec.add("Verified"); return nil })
	return rec
}

// newManager returns a manager with the users provider on p.
func newManager(p *memProvider, d *events.Dispatcher, opts ...auth.Option) *auth.Manager {
	cfg := auth.DefaultConfig()
	cfg.Timebox = 0
	cfg.HashKey = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	cfg.Providers = map[string]map[string]any{"users": {"driver": "mem"}}
	cfg.Guards["api"] = map[string]any{"driver": "token", "provider": "users"}
	opts = append([]auth.Option{
		auth.WithEvents(d),
		auth.WithHasher(func() (auth.Hasher, error) { return plainHasher{}, nil }),
	}, opts...)
	m := auth.NewManager(cfg, opts...)
	m.Provider("mem", func(map[string]any) (auth.UserProvider, error) { return p, nil })
	return m
}
