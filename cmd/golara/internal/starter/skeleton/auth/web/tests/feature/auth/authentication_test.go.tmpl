package auth_test

import "testing"

func TestLoginScreenCanBeRendered(t *testing.T) {
	app := newApp(t)

	app.Get("/login").AssertOk()
}

func TestUsersCanAuthenticateUsingTheLoginScreen(t *testing.T) {
	app := newApp(t)
	user := createUser(t, app)

	response := app.Post("/login", map[string]any{
		"email":    user.Email,
		"password": "password",
	})

	app.AssertAuthenticated()
	response.AssertRedirect("/dashboard")
}

func TestUsersCanNotAuthenticateWithInvalidPassword(t *testing.T) {
	app := newApp(t)
	user := createUser(t, app)

	app.Post("/login", map[string]any{
		"email":    user.Email,
		"password": "wrong-password",
	})

	app.AssertGuest()
}

func TestUsersCanLogout(t *testing.T) {
	app := newApp(t)
	user := createUser(t, app)

	response := app.ActingAs(user).Post("/logout", nil)

	app.AssertGuest()
	response.AssertRedirect("/")
}
