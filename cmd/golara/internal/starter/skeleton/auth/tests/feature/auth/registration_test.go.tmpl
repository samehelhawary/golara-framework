package auth_test

import "testing"

func TestRegistrationScreenCanBeRendered(t *testing.T) {
	app := newApp(t)

	app.Get("/register").AssertOk()
}

func TestNewUsersCanRegister(t *testing.T) {
	app := newApp(t)

	response := app.Post("/register", map[string]any{
		"name":                  "Test User",
		"email":                 "test@example.com",
		"password":              "password",
		"password_confirmation": "password",
	})

	app.AssertAuthenticated()
	response.AssertRedirect("/dashboard")
}
