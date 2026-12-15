package auth_test

import (
	"testing"
)

func TestPasswordCanBeUpdated(t *testing.T) {
	app := newApp(t)
	user := createUser(t, app)

	app.ActingAs(user).From("/profile").Put("/password", map[string]any{
		"current_password":      "password",
		"password":              "new-password",
		"password_confirmation": "new-password",
	}).AssertSessionHasNoErrors().AssertRedirect("/profile")

	if !app.Hash().Check("new-password", reload(t, app, user).Password) {
		t.Error("the password was not updated")
	}
}

func TestCorrectPasswordMustBeProvidedToUpdatePassword(t *testing.T) {
	app := newApp(t)
	user := createUser(t, app)

	app.ActingAs(user).From("/profile").Put("/password", map[string]any{
		"current_password":      "wrong-password",
		"password":              "new-password",
		"password_confirmation": "new-password",
	}).AssertSessionHasErrorsIn("updatePassword", "current_password").AssertRedirect("/profile")
}
