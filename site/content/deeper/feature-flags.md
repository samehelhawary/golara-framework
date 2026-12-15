# Feature flags

<!-- go:prelude
func reports(c *http.Ctx) error { return nil }
func export(c *http.Ctx) error  { return nil }
-->

Feature flags turn parts of your application on and off per user: a gradual rollout of a new page, a beta program, an A/B test of a button, or a kill switch for a feature that misbehaves. The `feature` package decides a feature's value for each user the first time it is checked, stores it, and gives the same answer from then on.

If you know Laravel Pennant, the model is the same: definitions with resolvers, stored values per scope, rich values, and the same commands, middleware and directives.

## Defining features

Define features in a service provider's `Boot`. A resolver decides the value for a user:

```go ignore
// app/providers/app_service_provider.go
func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	f := app.Features()

	// Staff see the new dashboard.
	f.Define("new-dashboard", feature.Func(func(ctx context.Context, u *models.User) bool {
		return strings.HasSuffix(u.Email, "@example.com")
	}))

	// About one user in ten gets the new search.
	f.Define("new-search", feature.Lottery(1, 10))

	// A/B test: each user gets one of two colors, and keeps it.
	f.Define("purchase-button", feature.Unscoped(func(ctx context.Context) string {
		return []string{"blue", "green"}[rand.IntN(2)]
	}))

	// Off for everyone, until you turn it on for some.
	f.Define("beta-reports", feature.Static(false))
	return nil
}
```

| Resolver | Decides |
|---|---|
| `feature.Func(func(ctx, u *models.User) V)` | From the user. A guest, or a scope of another type, gets an inactive feature without calling the function, and nothing is stored for it |
| `feature.FuncErr(func(ctx, u *models.User) (V, error))` | The same, for a resolver that can fail, such as one that queries the database. An error is not stored: the next check tries again |
| `feature.Unscoped(func(ctx) V)` | Without looking at the user; still once per user, guests included |
| `feature.Static(v)` | The same value for everyone |
| `feature.Lottery(odds, outOf)` | Active for about `odds` in `outOf` users |

`feature.Define(name, resolver)` defines on the application's manager too, as it is the package's default.

## Checking features

```go
func dashboard(c *http.Ctx) error {
	if feature.Active(c, "new-dashboard") {
		return c.View(200, "dashboard.new", nil)
	}
	return c.View(200, "dashboard", nil)
}
```

The checks are for the user of the request (the gate's user, nil for a guest); pass the `*http.Ctx`, or a context made from it.

| Call | Returns |
|---|---|
| `feature.Active(ctx, name)` / `Inactive` | Whether the value is active: anything but `false` (and nil) |
| `feature.AllActive(ctx, names...)` / `SomeActive` | Whether all, or any, of the features are active |
| `feature.Value(ctx, name)` | The value, as JSON decodes it: `bool`, `string`, `float64`, `map[string]any`... |
| `feature.ValueAs[T](ctx, name)` | The value decoded into a `T`; the zero `T` when the feature is inactive |
| `feature.Values(ctx, names...)` | The values by name |

`Active` and the other checks that return a bool report an error (to the exception handler) and count the feature inactive; `Value` and `ValueAs` return it. A feature that is neither defined nor stored is inactive, and dispatches a `feature.UnknownResolved` event: listen to it to find typos and checks of removed features.

### Rich values

A feature's value can be any JSON value, for variants:

```go
color, err := feature.ValueAs[string](c, "purchase-button")
if err != nil {
	return err
}
_ = color // "blue" or "green"
```

## Scopes

A feature is checked for a *scope*: the current user unless you name another with `For`. A team, an organization or a tenant works the same way:

```go ignore
f.Define("billing-v2", feature.Func(func(ctx context.Context, t *models.Team) bool {
	return t.Plan == "enterprise"
}))

if feature.For(team).Active(c, "billing-v2") {
	// ...
}
```

The store identifies a scope with a string, by these rules:

| Scope | Stored as |
|---|---|
| `nil`, a guest | `__null` |
| a type with `FeatureScope() string` (`feature.Scoper`) | what it returns |
| a string or an integer | itself |
| a user (anything with `AuthIdentifier()`, such as `models.User`) | its type and id, `models.User|42` |

Give other types a `FeatureScope` method:

```go ignore
func (t *Team) FeatureScope() string { return "team|" + strconv.FormatInt(t.ID, 10) }
```

## Storage

The first check of a feature for a scope runs the resolver and stores the value; later checks read it, so a user keeps their variant even when the resolver would now decide otherwise. Within one request each value is read once.

The `FEATURE_STORE` variable picks the store:

| Store | Keeps values |
|---|---|
| `array` (the default) | In the process's memory, until it exits. Each process decides for itself; fine for tests and for features every process resolves the same way |
| `database` | In the `features` table, shared by every process and kept across deploys |

For the database store, write its migration and run it:

```sh
go run ./cmd/app make:features-table
go run ./cmd/app migrate
```

and set `FEATURE_STORE=database` in `.env`. `DB_FEATURE_CONNECTION` and `DB_FEATURE_TABLE` choose another connection or table.

## Changing values

```go
// For the current user.
if err := feature.Activate(c, "beta-reports"); err != nil {
	return err
}
_ = feature.Activate(c, "purchase-button", "green") // a value
_ = feature.Deactivate(c, "new-search")

// For another scope.
_ = feature.For(42).Activate(c, "beta-reports")
```

On the manager (`app.Features()`):

| Method | Does |
|---|---|
| `Forget(ctx, name)` | Removes the user's stored value: the next check resolves it again |
| `ActivateForEveryone(ctx, name[, value])` | Stores the value for every scope that has one. Scopes without a stored value still resolve with the definition: change it too to turn the feature on for new users |
| `DeactivateForEveryone(ctx, name)` | Stores `false` for every scope that has a value |
| `Purge(ctx[, names...])` | Removes the stored values of the features, or of all: every scope resolves again |
| `Stored(ctx)` | The names of the features with stored values |

After you change a definition, or remove a feature from the code, purge its stored values:

```sh
go run ./cmd/app feature:purge new-dashboard
go run ./cmd/app feature:purge                      # every feature
go run ./cmd/app feature:purge --except-registered  # the features the code no longer defines
```

## Routes

The `features` middleware requires features to be active for the user, and answers `400 Bad Request` otherwise:

```go
r.Get("/reports", reports).Middleware("features:beta-reports")
r.Get("/reports/export", export).Middleware(feature.Using("beta-reports", "exports"))
```

Change the answer with `RespondWhenInactive`, in a provider:

```go
app.Features().RespondWhenInactive(func(c *http.Ctx, names []string) error {
	return errors.Abort(404)
})
```

## Views

```html
@feature('new-dashboard')
    @include('dashboard.new')
@else
    @include('dashboard')
@endfeature

@feature('purchase-button', 'green')
    <button class="bg-green-600">Buy</button>
@endfeature

@featureany(['new-search', 'beta-reports'])
    <span class="badge">Beta</span>
@endfeatureany
```

`@feature('name')` renders when the feature is active for the user, and `@feature('name', value)` when it has that value; `@featureany` when any of the list is active. `@else` and `@elseif` add branches.

## Single-page applications

Pages built with [Golara Bridge](../basics/bridge.md) receive the values as a shared prop. Add it in `HandleBridgeRequests`:

```go
bridge.Share(c, bridge.Props{
	"features": feature.Prop("new-dashboard", "purchase-button"),
})
```

Every page then has `features["new-dashboard"]` and `features["purchase-button"]`, read when the page renders.

## Events

The manager dispatches `feature.Resolved` (a definition decided a value), `feature.UnknownResolved`, `feature.Updated` (`Activate`, `Deactivate`), `feature.UpdatedForEveryone`, `feature.Deleted` (`Forget`) and `feature.Purged`. Listen to them as to any [event](events.md), for example to log who got which variant.

## Testing

`feature.Fake` fixes values for every user until the test ends, without storing anything:

```go ignore
func TestTheNewDashboard(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	feature.Fake(t, map[string]any{"new-dashboard": true, "purchase-button": "green"})

	app.Get("/dashboard").AssertOk().AssertSee("New dashboard")
}
```

Features not named resolve as usual, from the array store in tests unless `.env.testing` sets `FEATURE_STORE`. To test a resolver itself, check it for a user: `app.Features().For(user).Active(ctx, "new-dashboard")`.
