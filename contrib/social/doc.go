// Package social signs users in with their accounts at other services:
// GitHub, Google, Microsoft, or any OpenID Connect provider (an Okta,
// Auth0, Keycloak or Entra tenant). It runs the OAuth 2.0 authorization
// code flow with PKCE, keeps its state in the session, and returns the
// signed-in account as a User.
//
// Install the provider and set the credentials in .env:
//
//	foundation.Configure(...).WithProviders(social.Provider{})
//
//	GITHUB_CLIENT_ID=...
//	GITHUB_CLIENT_SECRET=...
//
// Then two routes do the work: one sends the user to the service, the
// other receives them back:
//
//	r.Get("/auth/{provider}/redirect", func(c *http.Ctx) error {
//		return social.Redirect(c, c.Param("provider"))
//	})
//	r.Get("/auth/{provider}/callback", func(c *http.Ctx) error {
//		u, err := social.Callback(c, c.Param("provider"))
//		if err != nil {
//			return err
//		}
//		// Find or create the application's user for u, sign them in.
//	})
//
// The callback URL registered with the service is
// {APP_URL}/auth/{provider}/callback unless {NAME}_REDIRECT_URI says
// otherwise. Fake replaces the services in tests.
package social
