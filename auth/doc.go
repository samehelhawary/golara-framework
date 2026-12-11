// Package auth authenticates users: guards, user providers, the auth
// manager, remember-me cookies and email verification. It ports the
// source framework's Illuminate\Auth.
//
// A Manager builds guards from the "auth" configuration. Each guard
// belongs to one request and is cached on it, so the user is looked up
// at most once per request:
//
//	g, err := app.Auth().Guard(c)        // the default guard ("web")
//	u, err := g.User()
//	ok, err := auth.Attempt(c, auth.Credentials{"email": e, "password": p}, remember)
//
// The guard drivers are "session" (SessionGuard: session plus a
// remember-me cookie, with the source framework's key and cookie names, so
// sessions and cookies written by an application on the source framework
// are recognized), "token" (TokenGuard) and custom ones (Extend,
// ViaRequest). The provider drivers are "strata" (alias "eloquent"; see
// database/strata/authprovider and Manager.Model), "database"
// (DatabaseUserProvider, returning *GenericUser) and custom ones
// (Provider).
//
// Password reset brokers live in the passwords subpackage, gates and
// policies in gate. The HTTP middleware (auth, auth.basic, auth.session,
// guest, verified, password.confirm) are in http/middleware.
package auth
