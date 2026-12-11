package auth_test

import (
	"testing"

	"github.com/samehelhawary/golara-framework/auth/notifications"
	gtest "github.com/samehelhawary/golara-framework/testing"
)

func TestResetPasswordLinkScreenCanBeRendered(t *testing.T) {
	app := newApp(t)

	app.Get("/forgot-password").AssertOk()
}

func TestResetPasswordLinkCanBeRequested(t *testing.T) {
	app := newApp(t)
	fake := gtest.FakeNotifications(app)
	user := createUser(t, app)

	app.Post("/forgot-password", map[string]any{"email": user.Email})

	if n := len(sentTo[notifications.ResetPassword](fake, user)); n != 1 {
		t.Fatalf("sent %d ResetPassword notifications, want 1", n)
	}
}

func TestResetPasswordScreenCanBeRendered(t *testing.T) {
	app := newApp(t)
	fake := gtest.FakeNotifications(app)
	user := createUser(t, app)

	app.Post("/forgot-password", map[string]any{"email": user.Email})

	sent := sentTo[notifications.ResetPassword](fake, user)
	if len(sent) != 1 {
		t.Fatalf("sent %d ResetPassword notifications, want 1", len(sent))
	}
	app.Get("/reset-password/" + sent[0].Token).AssertOk()
}

func TestPasswordCanBeResetWithValidToken(t *testing.T) {
	app := newApp(t)
	fake := gtest.FakeNotifications(app)
	user := createUser(t, app)

	app.Post("/forgot-password", map[string]any{"email": user.Email})

	sent := sentTo[notifications.ResetPassword](fake, user)
	if len(sent) != 1 {
		t.Fatalf("sent %d ResetPassword notifications, want 1", len(sent))
	}
	app.Post("/reset-password", map[string]any{
		"token":                 sent[0].Token,
		"email":                 user.Email,
		"password":              "password",
		"password_confirmation": "password",
	}).AssertSessionHasNoErrors().AssertRedirect("/login")
}
