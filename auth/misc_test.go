package auth_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http"
)

// Source: tests/Auth/AuthRecallerTest.
func TestRecaller(t *testing.T) {
	r := auth.NewRecaller("1|token|hash")
	if r.ID() != "1" || r.Token() != "token" || r.Hash() != "hash" || !r.Valid() {
		t.Errorf("recaller = %+v", r)
	}
	if got := auth.NewRecaller("1|token|hash|extra"); got.Hash() != "hash" || len(got.Segments()) != 4 {
		t.Error("extra segment")
	}
	// serialize("1|tok|h") from PHP.
	if got := auth.NewRecaller(`s:7:"1|tok|h";`); got.ID() != "1" || got.Hash() != "h" {
		t.Errorf("serialized = %+v", got)
	}
	for _, v := range []string{"", "nopipes", "1|token", " |token|h", "1| |h"} {
		if auth.NewRecaller(v).Valid() {
			t.Errorf("%q valid", v)
		}
	}
	if auth.NewRecaller("x").Token() != "" {
		t.Error("missing segment")
	}
}

func TestGenericUser(t *testing.T) {
	u := auth.NewGenericUser(map[string]any{"id": 1, "password": []byte("h"), "name": "Taylor"})
	if u.AuthIdentifier() != 1 || u.AuthPassword() != "h" || u.RememberToken() != "" || u.AuthIdentifierName() != "id" || u.AuthPasswordName() != "password" || u.RememberTokenName() != "remember_token" {
		t.Error("generic user accessors")
	}
	u.SetRememberToken("t")
	if u.RememberToken() != "t" {
		t.Error("SetRememberToken")
	}
	if v, ok := u.Get("name"); !ok || v != "Taylor" {
		t.Error("Get")
	}
	u.Set("n", 5)
	if u.Attributes()["n"] != 5 {
		t.Error("Set")
	}
	if auth.NewGenericUser(map[string]any{"remember_token": 7}).RememberToken() != "7" {
		t.Error("non-string token")
	}
}

func TestAuthenticationErrorJSON(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept", "application/json")
	c := httpKit.Acquire(w, r)
	defer httpKit.Release(c)
	e := &auth.AuthenticationError{}
	if err := e.Render(c); err != nil || w.Code != 401 || w.Body.String() != `{"message":"Unauthenticated."}` {
		t.Errorf("render = %v %d %q", err, w.Code, w.Body.String())
	}
	if e.StatusCode() != 401 || (&auth.AuthenticationError{Message: "x"}).Error() != "x" {
		t.Error("status/message")
	}
	if e.Target(c) != "" {
		t.Error("target")
	}
	auth.RedirectGuestsUsing(func(*http.Ctx) string { return "/signin" })
	defer auth.RedirectGuestsUsing(nil)
	if e.Target(c) != "/signin" || (&auth.AuthenticationError{RedirectTo: "/x"}).Target(c) != "/x" {
		t.Error("redirect callbacks")
	}
}

func TestEmailVerification(t *testing.T) {
	// sha1('taylor@example.com') from PHP.
	if got := auth.EmailHash("taylor@example.com"); got != "0d98ed83b30e922e1fa1196e351d7b35316cdf8a" {
		t.Errorf("hash = %s", got)
	}
	p := newProvider()
	u := p.users[0]
	sent := 0
	auth.SendVerificationUsing(func(context.Context, auth.MustVerifyEmail) error { sent++; return nil })
	t.Cleanup(func() { auth.SendVerificationUsing(nil) })
	if err := auth.SendEmailVerificationNotification(context.Background(), auth.Registered{User: u}); err != nil || sent != 1 {
		t.Errorf("sent = %d, %v", sent, err)
	}
	u.Verified = true
	_ = auth.SendEmailVerificationNotification(context.Background(), auth.Registered{User: u})
	_ = auth.SendEmailVerificationNotification(context.Background(), auth.Registered{User: auth.NewGenericUser(nil)})
	if sent != 1 {
		t.Error("sent to a verified or non-verifying user")
	}
	auth.SendVerificationUsing(nil)
	u.Verified = false
	if err := auth.SendEmailVerification(context.Background(), u); err != nil {
		t.Error(err)
	}

	d := events.New()
	rec := record(d)
	m := newManager(p, d)
	r := newRequest(t, "GET", "/email/verify/1/x", "")
	if err := auth.VerifyEmail(r.c, m); err == nil {
		t.Error("guest verified")
	}
	_ = m.ActingAs(r.c, u)
	r.c.SetParam("id", "1")
	r.c.SetParam("hash", "wrong")
	if err := auth.VerifyEmail(r.c, m); err == nil {
		t.Error("wrong hash verified")
	}
	r.c.SetParam("hash", auth.EmailHash(u.Email))
	if err := auth.VerifyEmail(r.c, m); err != nil || !u.Verified || rec.String() != "Authenticated,Verified" {
		t.Errorf("verify = %v (verified %v, events %s)", err, u.Verified, rec)
	}
	if err := auth.VerifyEmail(r.c, m); err != nil || rec.String() != "Authenticated,Verified" {
		t.Error("second verification fired again")
	}
	prev := auth.Default()
	auth.SetDefault(nil)
	defer auth.SetDefault(prev)
	if err := auth.VerifyEmail(r.c, nil); !errors.Is(err, auth.ErrNoManager) {
		t.Error("VerifyEmail without manager")
	}
}

// A context derived from the request's Ctx (the one views render with)
// leads back to the request even before any guard was used, so @auth,
// @guest and @can see the user on pages without auth middleware.
func TestRequestFromDerivedContext(t *testing.T) {
	c := httpKit.Acquire(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	defer httpKit.Release(c)
	type key struct{}
	m := auth.NewManager(auth.Config{})
	if got, ok := m.RequestFrom(context.WithValue(c, key{}, 1)); !ok || got != c {
		t.Errorf("RequestFrom(derived) = %v, %v", got, ok)
	}
	if _, ok := m.RequestFrom(context.Background()); ok {
		t.Error("RequestFrom should not find a request in a plain context")
	}
}
