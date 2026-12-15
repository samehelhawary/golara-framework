package auth_test

import "testing"

func TestConfirmPasswordScreenCanBeRendered(t *testing.T) {
	app := newApp(t)
	user := createUser(t, app)

	app.ActingAs(user).Get("/confirm-password").AssertOk()
}

func TestPasswordCanBeConfirmed(t *testing.T) {
	app := newApp(t)
	user := createUser(t, app)

	app.ActingAs(user).Post("/confirm-password", map[string]any{"password": "password"}).
		AssertRedirect().AssertSessionHasNoErrors()
}

func TestPasswordIsNotConfirmedWithInvalidPassword(t *testing.T) {
	app := newApp(t)
	user := createUser(t, app)

	app.ActingAs(user).Post("/confirm-password", map[string]any{"password": "wrong-password"}).
		AssertSessionHasErrors("password")
}
