# Authorization

The gate decides whether the current user may perform an action. Define abilities as callbacks, or group them in policies for a model.

## Gates

```go
type Post struct{ UserID int64 }

type Account struct{ ID int64 }

func Abilities(app *foundation.App) {
	app.Gate().Define("update-post", gate.Func1(func(ctx context.Context, u *Account, p *Post) gate.Response {
		return gate.When(u != nil && u.ID == p.UserID)
	}))
}

func update(c *http.Ctx, post *Post) error {
	if err := gate.Authorize(c, "update-post", post); err != nil {
		return err // 403
	}
	return c.NoContent(204)
}
```

`gate.Allows`, `gate.Denies` and `gate.Check` return a boolean instead of an error. In routes, `.Middleware("can:update-post,post")` checks an ability with a route parameter; in templates, `@can("update-post", post)`.

A callback whose user or argument has another type does not decide, and an undecided check is denied.

### The user's type

The gate passes the user the guard returned, an `auth.Authenticatable`. With the default Strata user provider, a model that does not implement `auth.Authenticatable` itself is wrapped in `*authprovider.User[models.User]` (its `Model` field is the model). The `User` model of a new application (`golara new`) implements the interface, so it receives `*models.User`. For other models, type the user parameter of callbacks and policy methods as the wrapper, or implement the `auth.Authenticatable` methods (`AuthIdentifierName`, `AuthIdentifier`, `AuthPasswordName`, `AuthPassword`, `RememberToken`, `SetRememberToken`, `RememberTokenName`) on `*models.User` so that the model itself is the user.

## Policies

`golara make:policy PostPolicy --model=Post` creates a policy with the conventional methods (`ViewAny`, `View`, `Create`, `Update`, `Delete`, `Restore`, `ForceDelete`):

```go ignore
type PostPolicy struct{}

func (PostPolicy) Update(ctx context.Context, user *models.User, post *models.Post) bool {
	return user.ID == post.UserID
}
```

`golara gen policies ./app/policies` writes `zz_policies.go` with a `RegisterPolicies(g *gate.Gate)` function that registers every policy for its model type; call it from a provider's `Boot`. Then `gate.Authorize(c, "update", post)` dispatches to `PostPolicy.Update`.

A policy method returns `bool`, or `gate.Response` for a message (`gate.Deny("You do not own this post.")`, `gate.DenyAsNotFound()`). A `Before` method runs before the others.
