# API tokens

API tokens let mobile applications, command-line tools and other programs call your API as a user, without a session. The `contrib/apitokens` module gives each user any number of personal access tokens, each with a name, a list of abilities and an optional expiry date. It also lets your own single-page application call the same API with the session cookie it already has.

It is a separate Go module, so applications that do not need it do not compile it:

```sh
go get github.com/samehelhawary/golara-framework/contrib/apitokens
```

## Setup

`golara new shop --auth=api` makes an API-only application with all of this set up, and with registration, login, logout, password reset and email verification endpoints that issue tokens: see [Starter kits](starter-kits.md#the-api-stack). `golara auth:install` adds the same to an existing API-only application.

Otherwise, add the provider and the commands to the application, and the `personal_access_tokens` table to its migrations:

```go ignore
import "github.com/samehelhawary/golara-framework/contrib/apitokens"

func Builder() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithRouting(routes.API).
		WithProviders(apitokens.Provider{}).
		WithCommands(apitokens.Commands()...)
}
```

With the commands registered, `go run ./cmd/app make:tokens-table` (`golara dock app make:tokens-table` in a golara dock project) writes the table's migration into `database/migrations`, as `make:cache-table` does for the cache table. It is a command of the application, from `apitokens.Commands()`, so the `golara` tool itself has no `make:tokens-table`. If you prefer not to own the file, register the migration the module ships instead:

```go ignore
migrate.Register(apitokens.MigrationName, apitokens.CreateTable, apitokens.DropTable)
```

The provider:

- registers the `tokens` auth guard driver, and adds a guard named `tokens` with that driver when `config/auth` has none, so `auth:tokens` works without configuration;
- registers the `abilities` and `ability` middleware aliases;
- installs the token manager for the package functions (`apitokens.CreateToken`, `apitokens.FindToken`, ...) and binds it in the container as `*apitokens.Manager`.

The `tokens` guard looks token owners up with the user provider of the default guard (`users`). To use another one, or to name the guard differently, configure it in `config/auth`:

```go ignore
"guards": map[string]any{
	"web": map[string]any{"driver": "session", "provider": "users"},
	"api": map[string]any{"driver": "tokens", "provider": "users"},
},
```

## Issuing tokens

A token belongs to an `auth.Authenticatable`, usually the `User` model. The usual way to hand one out is an endpoint that takes an email address, a password and a device name:

```go ignore
func issueToken(c *http.Ctx) error {
	g, err := auth.GuardFor(c, "tokens")
	if err != nil {
		return err
	}
	creds := auth.Credentials{"email": c.InputString("email"), "password": c.InputString("password")}
	u, err := g.Provider().RetrieveByCredentials(c, creds)
	if err != nil {
		return err
	}
	if u == nil {
		return errors.Abort(422, "The provided credentials are incorrect.")
	}
	if ok, err := g.Provider().ValidateCredentials(c, u, creds); err != nil || !ok {
		return errors.Abort(422, "The provided credentials are incorrect.")
	}
	nt, err := apitokens.CreateToken(c, u, c.InputString("device_name"), []string{"posts:read"}, apitokens.CreateOptions{})
	if err != nil {
		return err
	}
	return c.JSON(201, map[string]any{"token": nt.PlainText})
}
```

`nt.PlainText` is `<id>|<secret>`: the token's id, then 40 random characters followed by an 8-character checksum. The client sends it back as `Authorization: Bearer <token>`. Only the SHA-256 hash of the secret is stored, so the plain text cannot be shown again; give it to the client now. `nt.Token` is the stored row, an `*apitokens.Token`.

Set `apitokens.token_prefix` in the configuration to start every secret with a fixed prefix (`"glr_"`, say). Secret scanners, such as the one of your Git host, can then recognize leaked tokens.

The owner's `tokenable_type` is `user`, or `apitokens.owner_type` from the configuration. An application with several kinds of owners gives each kind a `TokenableType() string` method, and configures a guard per kind with its own provider and `"type"` option. A guard only accepts tokens of its type.

## Listing and revoking tokens

```go ignore
tokens, err := apitokens.TokensOf(ctx, user) // []*apitokens.Token, oldest first
ok, err := apitokens.Revoke(ctx, tokens[0].ID)
n, err := apitokens.RevokeAll(ctx, user)
```

In a request authenticated with a token, `apitokens.RevokeCurrentToken(c)` deletes that token: a "log out" endpoint for API clients. Before revoking a token whose id comes from the request, check that it belongs to the user with `token.BelongsTo(user, "user")`.

## Protecting routes

Routes behind `auth:tokens` need a valid token. The token's owner is the request's user, so `auth.User(c)`, the gate and policies work as with the session guard:

```go ignore
func API(r *routing.Router) {
	r.Post("/tokens", issueToken)
	r.Middleware("auth:tokens").Group(func(r *routing.Router) {
		r.Get("/user", showUser)
		r.Delete("/tokens/current", logout)
	})
}
```

A request without a token, with an unknown or expired one, or one whose owner no longer exists gets `401` (`{"message": "Unauthenticated."}`).

## Abilities

Abilities are strings you choose, such as `posts:read` or `posts:write`. `"*"` grants every ability, and a `nil` list when creating a token means `["*"]`. Check them in a handler:

```go ignore
func updatePost(c *http.Ctx) error {
	if !apitokens.TokenCan(c, "posts:write") {
		return errors.Abort(403)
	}
	// ...
	return c.NoContent(204)
}
```

or on the route with the middleware: `abilities` needs every listed ability, `ability` any one of them.

```go ignore
r.Middleware("auth:tokens", "abilities:posts:read,posts:write").Put("/posts/{post}", updatePost)
r.Middleware("auth:tokens", "ability:posts:read,posts:admin").Get("/posts", listPosts)
```

A request without a token gets `401`, and one whose token lacks an ability gets `403` (`{"message": "Invalid ability provided."}`, an `*apitokens.MissingAbilityError`).

`apitokens.CurrentToken(c)` returns the request's token as an `apitokens.HasAbilities`. It is an `*apitokens.Token` for a bearer token; type-assert it to read the name or id. Abilities limit what a token may do; they do not replace authorization. A policy still decides whether this user may change this post.

## Expiry

Tokens do not expire by default. Two settings make them:

- `apitokens.expiration`, in minutes, limits the age of every token.
- `CreateOptions.ExpiresAt` gives one token an expiry date: `apitokens.CreateOptions{ExpiresAt: time.Now().Add(7 * 24 * time.Hour)}`.

An expired token no longer authenticates. Expired rows stay in the table until you prune them.

Each request authenticated with a token sets its `last_used_at` column. The update runs after the response is sent; when it fails, the error goes to the exception handler and the request is not affected. Set `apitokens.last_used_at` to `false` to turn it off.

## Configuration

The `apitokens` section of the configuration takes:

| Key | Default | Meaning |
|---|---|---|
| `expiration` | none | Lifetime of every token, in minutes |
| `token_prefix` | `""` | Prefix of new secrets |
| `stateful` | `localhost`, `localhost:3000`, `127.0.0.1`, `127.0.0.1:8000`, `::1` and the host of `app.url` | First-party SPA domains (a list or a comma-separated string; `*` is a wildcard) |
| `guard` | `["web"]` | Guards tried for stateful requests |
| `last_used_at` | `true` | Update `last_used_at` on each use |
| `owner_type` | `user` | `tokenable_type` of owners without a `TokenableType` method |
| `table`, `connection` | `personal_access_tokens`, default | Where tokens are stored |

## Single-page applications

A single-page application served from your own domain does not need tokens: it can log in through the usual session login route and send the session cookie with each API call. For a request that comes from a domain in `apitokens.stateful` (by its `Referer` or `Origin` header) and has a session, the `tokens` guard first asks the guards of `apitokens.guard` (`web`) for the user. Such a request's token is an `apitokens.TransientToken`, which has every ability.

The request needs a session. The `stateful` middleware (`apitokens.EnsureFrontendRequestsAreStateful`, registered by the provider) gives it one: for a request from a stateful domain it runs cookie encryption, the session and the CSRF check, the session parts of the `web` group; requests from other programs pass through without a session, a cookie or a CSRF check, and authenticate with their bearer token. Put it at the start of the `api` group:

```go ignore
foundation.Configure(foundation.UseBasePath(".")).
	WithProviders(apitokens.Provider{}).
	WithMiddleware(func(m *foundation.Middleware) {
		m.APIPrepend(apitokens.MiddlewareStateful)
	})
```

Or add it to the routes the SPA calls:

```go ignore
r.Middleware("stateful", "auth:tokens").Get("/api/user", showUser)
```

The SPA first calls a route that runs the `web` group (any page, or one that only returns the CSRF cookie) to get its session and `XSRF-TOKEN` cookies, logs in through the session login route, and then sends the `X-XSRF-TOKEN` header with each change, as with any session form. Do not combine `stateful` and `web` on one route: the session would start twice. Cross-origin calls also need CORS headers that allow credentials, and the session cookie a domain both the SPA and the API share.

## Pruning expired tokens

```sh
golara tokens:prune-expired --hours=24
```

deletes the tokens that expired more than 24 hours ago (the default), by their own expiry date or by `apitokens.expiration`. Run it daily from the [scheduler](../deeper/scheduling.md):

```go ignore
s.Command("tokens:prune-expired").Daily()
```

## Testing

`apitokens.ActingAs(user, abilities...)` authenticates the test client's requests as `user` on the `tokens` guard, with a token of the given abilities. Nothing is stored; the token is an `*apitokens.Token` with id 0.

```go ignore
func TestUpdatePost(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	user, err := factories.UserFactory.CreateOne(app.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	app.WithContext(apitokens.ActingAs(user, "posts:write"))
	app.PutJSON("/posts/1", map[string]any{"title": "New"}).AssertNoContent()

	app.WithContext(apitokens.ActingAs(user, "posts:read"))
	app.PutJSON("/posts/1", map[string]any{"title": "New"}).AssertForbidden()
}
```

`apitokens.ActingAsOn("api", user, ...)` does the same on another guard. To test the real flow, create a token with `apitokens.CreateToken(app.Context(), ...)` and send it with `app.WithToken(nt.PlainText)`.

## Differences from Laravel

- Tokens are looked up with the query builder, not a model, and the owner is resolved through the guard's user provider, not a polymorphic relation.
- The `tokens` guard does not run a custom token validation callback or dispatch an event when a token authenticates.

API reference: [`contrib/apitokens`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/contrib/apitokens). See also [Authentication](authentication.md) and [Authorization](authorization.md).
