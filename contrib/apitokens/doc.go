// Package apitokens issues personal access tokens and authenticates API
// requests with them: the source framework's token package for SPAs,
// mobile applications and simple APIs.
//
// A user can hold several tokens. Each has a name, a list of abilities,
// an optional expiry date, and a last-used date. The plain-text token,
// "<id>|<secret>", is shown once, when it is created; the
// personal_access_tokens table keeps only the SHA-256 of the secret.
//
// Add the provider to the application and the table to its migrations:
//
//	foundation.Configure(...).
//		WithProviders(apitokens.Provider{}).
//		WithCommands(apitokens.Commands()...)
//
//	migrate.Register("2026_01_01_000000_create_personal_access_tokens_table",
//		apitokens.CreateTable, apitokens.DropTable)
//
// (or run "make:tokens-table" to write that migration into the
// application). The provider registers the "tokens" auth guard driver, a
// guard named "tokens" when the auth configuration has none, and the
// "abilities" and "ability" middleware aliases:
//
//	r.Middleware("auth:tokens", "abilities:posts:write").Post("/posts", store)
//
// Issue a token after checking the user's credentials:
//
//	nt, err := apitokens.CreateToken(ctx, user, "iphone", []string{"posts:read"}, apitokens.CreateOptions{})
//	return c.JSON(201, map[string]any{"token": nt.PlainText})
//
// Handlers read the token of the request with CurrentToken and TokenCan.
// Tests authenticate as a user with a token of given abilities with
// ActingAs. The "tokens:prune-expired" command deletes expired tokens.
//
// It is a separate Go module so that applications which do not need
// personal access tokens do not carry the package.
package apitokens
