package notifications

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/auth/passwords"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/notify"
	"github.com/samehelhawary/golara-framework/routing"
)

// user is a notifiable user that can reset its password and verify its
// address.
type user struct{ email string }

func (u *user) AuthIdentifierName() string                { return "id" }
func (u *user) AuthIdentifier() any                       { return 42 }
func (u *user) AuthPasswordName() string                  { return "password" }
func (u *user) AuthPassword() string                      { return "" }
func (u *user) RememberToken() string                     { return "" }
func (u *user) SetRememberToken(string)                   {}
func (u *user) RememberTokenName() string                 { return "remember_token" }
func (u *user) HasVerifiedEmail() bool                    { return false }
func (u *user) MarkEmailAsVerified(context.Context) error { return nil }
func (u *user) EmailForVerification() string              { return u.email }
func (u *user) EmailForPasswordReset() string             { return u.email }

var (
	_ auth.MustVerifyEmail       = (*user)(nil)
	_ passwords.CanResetPassword = (*user)(nil)
	_ notify.Notification        = ResetPassword{}
	_ notify.MailNotification    = VerifyEmail{}
)

func configure(t *testing.T) {
	t.Helper()
	r := routing.New()
	r.Get("/reset-password/{token}", func(*http.Ctx) error { return nil }).As("password.reset")
	r.Get("/email/verify/{id}/{hash}", func(*http.Ctx) error { return nil }).As("verification.verify")
	g := routing.NewURLGenerator(r, routing.WithRootURL("https://app.test"), routing.WithKeys("secret"))
	prev := settings.Load()
	Configure(Settings{
		URL:          func(context.Context) routing.URL { return g.For(nil) },
		ResetExpire:  func() int { return 30 },
		VerifyExpire: func() time.Duration { return time.Hour },
	})
	t.Cleanup(func() {
		settings.Store(prev)
		ResetCreateURLUsing(nil)
		ResetToMailUsing(nil)
		VerifyCreateURLUsing(nil)
		VerifyToMailUsing(nil)
	})
}

// ResetPassword::toMail and resetUrl (the source framework's
// Illuminate\Auth\Notifications\ResetPassword).
func TestResetPassword(t *testing.T) {
	configure(t)
	ctx := context.Background()
	u := &user{email: "taylor@laravel.com"}
	n := ResetPassword{Token: "tok"}
	if n.Via(ctx, u)[0] != notify.Mail || n.DefaultMailRoute(u) != "taylor@laravel.com" || n.DefaultMailRoute(1) != nil {
		t.Error("via/route")
	}
	link, err := n.ResetURL(ctx, u)
	if err != nil || link != "https://app.test/reset-password/tok?email=taylor%40laravel.com" {
		t.Fatalf("url = %q %v", link, err)
	}
	content, err := n.ToMail(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	m := content.(*notify.MailMessage)
	if m.Subject != "Reset your password" {
		t.Errorf("subject = %q", m.Subject)
	}
	if m.IntroLines[0] != "You are receiving this email because we received a password reset request for your account." ||
		m.ActionText != "Reset Password" || m.ActionURL != link ||
		m.OutroLines[0] != "This password reset link will expire in 30 minutes." ||
		m.OutroLines[1] != "If you did not request a password reset, no further action is required." {
		t.Errorf("message = %+v", m.SimpleMessage)
	}

	ResetCreateURLUsing(func(_ context.Context, _ any, token string) (string, error) {
		return "https://spa.test/reset/" + token, nil
	})
	if link, _ := n.ResetURL(ctx, u); link != "https://spa.test/reset/tok" {
		t.Errorf("createUrlUsing = %q", link)
	}
	ResetToMailUsing(func(_ context.Context, _ any, token string) (notify.MailContent, error) {
		return notify.NewMail().WithSubject("custom " + token), nil
	})
	if c, _ := n.ToMail(ctx, u); c.(*notify.MailMessage).Subject != "custom tok" {
		t.Error("toMailUsing")
	}
	ResetToMailUsing(nil)
	ResetCreateURLUsing(func(context.Context, any, string) (string, error) { return "", errors.New("x") })
	if _, err := n.ToMail(ctx, u); err == nil {
		t.Error("url error")
	}
	ResetCreateURLUsing(nil)
	settings.Store(nil)
	if _, err := n.ResetURL(ctx, u); !errors.Is(err, errNoURL) {
		t.Errorf("unconfigured = %v", err)
	}
}

// VerifyEmail::toMail and verificationUrl.
func TestVerifyEmail(t *testing.T) {
	configure(t)
	ctx := context.Background()
	u := &user{email: "taylor@laravel.com"}
	n := VerifyEmail{}
	if n.Via(ctx, u)[0] != notify.Mail || n.DefaultMailRoute(u) != "taylor@laravel.com" || n.DefaultMailRoute(1) != nil {
		t.Error("via/route")
	}
	link, err := n.VerificationURL(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := url.Parse(link)
	if !strings.HasPrefix(link, "https://app.test/email/verify/42/"+auth.EmailHash(u.email)) || p.Query().Get("signature") == "" || p.Query().Get("expires") == "" {
		t.Errorf("url = %q", link)
	}
	content, err := n.ToMail(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	m := content.(*notify.MailMessage)
	if m.Subject != "Verify your email address" {
		t.Errorf("subject = %q", m.Subject)
	}
	if m.IntroLines[0] != "Please click the button below to verify your email address." || m.ActionText != "Verify Email Address" ||
		m.OutroLines[0] != "If you did not create an account, no further action is required." {
		t.Errorf("message = %+v", m.SimpleMessage)
	}
	VerifyCreateURLUsing(func(context.Context, any) (string, error) { return "https://spa.test/verify", nil })
	VerifyToMailUsing(func(_ context.Context, _ any, link string) (notify.MailContent, error) {
		return notify.NewMail().Action("Go", link), nil
	})
	if c, _ := n.ToMail(ctx, u); c.(*notify.MailMessage).ActionURL != "https://spa.test/verify" {
		t.Error("hooks")
	}
	VerifyCreateURLUsing(nil)
	if _, err := n.VerificationURL(ctx, struct{}{}); !errors.Is(err, errNotVerifiable) {
		t.Errorf("not verifiable = %v", err)
	}
	VerifyCreateURLUsing(func(context.Context, any) (string, error) { return "", errors.New("x") })
	if _, err := n.ToMail(ctx, u); err == nil {
		t.Error("url error")
	}
	VerifyCreateURLUsing(nil)
	settings.Store(nil)
	if _, err := n.VerificationURL(ctx, u); !errors.Is(err, errNoURL) {
		t.Errorf("unconfigured = %v", err)
	}
}

// The default senders send the notices through notify.
func TestSenders(t *testing.T) {
	configure(t)
	f := notify.Fake(t, nil)
	ctx := context.Background()
	u := &user{email: "a@b.c"}
	if err := SendResetLink(ctx, u, "t1"); err != nil {
		t.Fatal(err)
	}
	if err := SendVerification(ctx, u); err != nil {
		t.Fatal(err)
	}
	notify.AssertSentTo(t, f, u, func(n ResetPassword, _ []string) bool { return n.Token == "t1" })
	notify.AssertSentTo[VerifyEmail](t, f, u)
	Install()
	t.Cleanup(func() {
		passwords.SendUsing(nil)
		auth.SendVerificationUsing(nil)
	})
}
