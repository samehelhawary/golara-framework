# Social login

Social login lets users sign in with an account they already have at another service: GitHub, Google, Microsoft, or any OpenID Connect provider (Okta, Auth0, Keycloak, your company's single sign-on). The `contrib/social` module runs the OAuth 2.0 flow: it sends the user to the service, checks what the service sends back, and returns the user's details. What to do with them, such as finding or creating a user and signing them in, is your application's code.

It is a separate Go module, so applications that do not need it do not compile it:

```sh
go get github.com/samehelhawary/golara-framework/contrib/social
```

## With a starter kit

The quickest way in is `--social` on a [starter kit](starter-kits.md) with pages (`katana`, `react`, `vue`, `svelte` or `plain`):

```sh
golara new blog --auth=react --social
golara auth:install react --social     # in an existing application
```

This adds:

- `social.Provider{}` in `bootstrap/providers.go`, and the module in `go.mod`;
- `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` in `.env` and `.env.example`;
- the routes `GET /auth/{provider}/redirect` (`social.redirect`) and `GET /auth/{provider}/callback` (`social.callback`) in the guest group of `routes/auth.go`;
- `app/http/controllers/auth/social_controller.go`, which signs the user in;
- the `SocialAccount` model and the `social_accounts` table, which link a user to their accounts elsewhere;
- a "Continue with GitHub" button per configured service, under the login and register forms;
- `tests/feature/auth/social_test.go`.

A service has a button only once its client id is set, so a new application shows none. Register the application with the service (for GitHub: *Settings → Developer settings → OAuth Apps*), give it the callback URL, and put the credentials in `.env`:

```ini
GITHUB_CLIENT_ID=Iv1.0123456789abcdef
GITHUB_CLIENT_SECRET=...
```

The callback URL is `APP_URL` followed by `/auth/github/callback` (or `google`, `microsoft`, `oidc`): `http://localhost:8000/auth/github/callback` in development.

### How the controller decides who signs in

`SocialController.Callback` signs in, in this order:

1. the user already linked to this account at this service (in `social_accounts`), whatever email address the service now reports;
2. the user with the account's email address, **only if the service says it verified the address**, and then links the account to that user;
3. a new user, with the account's name and address and a random password, linked to the account. Their email is marked verified when the service verified it; otherwise the usual verification email is sent.

An unverified address that belongs to an existing user is refused, with a message asking the user to log in with their password: anyone can open an account at some service with someone else's address, so trusting it would let them into that user's account. GitHub and Google report whether an address is verified; Microsoft accounts do not, so with Microsoft only the first and third cases apply. The rule is in the controller: change it if your users come from one trusted provider.

A user created this way has a password nobody knows. "Forgot your password?" sets one, if they want to log in with a password as well.

## Services

The provider reads each service's settings from the environment (`.env` included):

| Service | Variables | Notes |
|---|---|---|
| `github` | `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` | Reads the primary email address and whether it is verified |
| `google` | `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | OpenID Connect; trusts Google's `email_verified` |
| `microsoft` | `MICROSOFT_CLIENT_ID`, `MICROSOFT_CLIENT_SECRET`, `MICROSOFT_TENANT` | Microsoft Entra ID; the tenant defaults to `common` (any work, school or personal account) |
| `oidc` | `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, `OIDC_LABEL` | Any OpenID Connect provider, found through `ISSUER/.well-known/openid-configuration`. `OIDC_LABEL` names the button ("Single sign-on" by default) |

Each also takes `{NAME}_REDIRECT_URI`, when the callback URL is not `APP_URL/auth/{name}/callback`.

The `social` section of the configuration overrides these, and adds services. A second OpenID Connect provider, say:

```go ignore
// config/config.go, in Configure
if err := r.Set("social.partners", map[string]any{
    "driver":        "oidc",
    "label":         "Partner portal",
    "issuer":        env.String("PARTNERS_ISSUER", ""),
    "client_id":     env.String("PARTNERS_CLIENT_ID", ""),
    "client_secret": env.String("PARTNERS_CLIENT_SECRET", ""),
    "scopes":        []string{"openid", "email", "profile"},
}); err != nil {
    return err
}
```

The keys are `driver` (`github`, `google`, `microsoft`, `oidc`, or one you add; the service's name by default), `label`, `client_id`, `client_secret`, `redirect`, `scopes`, `issuer`, `tenant`, and `auth_url`, `token_url` and `api_url` to point a driver at another host, such as GitHub Enterprise.

### Adding a driver

A service that is neither OpenID Connect nor built in needs a driver: where to send the user, and how to read the user with the token.

```go ignore
type Driver interface {
    Endpoint(ctx context.Context, client *http.Client) (oauth2.Endpoint, []string, error)
    User(ctx context.Context, client *http.Client, token *oauth2.Token) (*social.User, error)
}
```

`Endpoint` returns the authorization and token URLs and the default scopes. Register a factory on the provider:

```go ignore
social.Provider{Options: []social.Option{
    social.WithDriver("gitlab", func(cfg social.ServiceConfig) (social.Driver, error) {
        return gitlabDriver{cfg}, nil
    }),
}}
```

## Without the starter kit

Two routes and a controller are all it takes:

```go ignore
r.Get("/auth/{provider}/redirect", func(c *http.Ctx) error {
    return social.Redirect(c, c.Param("provider"))
})
r.Get("/auth/{provider}/callback", func(c *http.Ctx) error {
    account, err := social.Callback(c, c.Param("provider"))
    if err != nil {
        return err
    }
    // account.Provider, account.ID, account.Email, account.EmailVerified,
    // account.Name, account.Nickname, account.Avatar, account.Token, account.Raw
    return signIn(c, account) // find or create the user, and log in
})
```

`social.Redirect` saves a random `state` and a PKCE verifier in the session and redirects to the service; `social.Callback` checks both before it exchanges the code, so a callback the user did not start fails. They need the session middleware, which the web group has.

`Redirect` takes options: `social.Scopes("repo")` asks for more scopes than the driver's defaults, and `social.With(map[string]string{"prompt": "select_account"})` adds parameters to the service's URL.

`Callback` returns these errors, for `errors.Is`:

| Error | When |
|---|---|
| `social.ErrUnknownProvider` | The service is not configured (no client id). The starter's controller answers 404 |
| `social.ErrInvalidState` | The callback does not match a sign-in this session started, or it expired |
| `social.ErrDenied` | The user declined at the service. The error is a `*social.AuthError` with the service's code and description |

`social.Enabled()` lists the configured services (`Name` and `Label`) in a stable order, to show buttons for them.

## Testing

`social.Fake` skips the service: the redirect goes straight to the callback, which returns the user you give it. A faked service needs none of its settings, so tests run without the service's client id or `OIDC_ISSUER`.

```go ignore
func TestSignInWithGitHub(t *testing.T) {
    app := newApp(t)
    social.Fake(t, &social.User{Provider: "github", ID: "42", Email: "ada@example.com", EmailVerified: true})

    callback := app.Get("/auth/github/redirect").AssertRedirect().Header().Get("Location")
    app.Get(callback).AssertRedirect("/dashboard")

    app.AssertAuthenticated()
}
```

A faked service counts as configured, so it has a button and `Enabled` lists it. The fake is removed when the test ends.
