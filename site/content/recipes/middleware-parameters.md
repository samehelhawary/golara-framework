# Write middleware that takes parameters

Use this when several routes need the same check with a different value each time: one route for admins and editors, another for admins only. You register the middleware once under an alias and write the values on the route, as in `"role:admin,editor"`. [Middleware](../basics/middleware.md#middleware-parameters) introduces factories; this page builds a complete one, places it in the right order and tests it.

## A role column

The example gives each user one role. Add the column with `golara make:migration add_role_to_users_table --table=users`:

```go
package migrations

func init() {
	migrate.Register("2026_12_13_145954_add_role_to_users_table",
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				t.String("role").Default("member")
			})
		},
		func(ctx context.Context, s *schema.Builder) error {
			return s.Table(ctx, "users", func(t *schema.Blueprint) {
				t.DropColumn("role")
			})
		},
	)
}
```

Add ``Role string `db:"role"` `` to the `User` struct in `app/models/user.go`, run `golara gen models app/models`, and give the model a method that answers the question:

```go
// HasRole reports whether the user has the role.
func (u *User) HasRole(role string) bool { return u.Role == role }
```

## The middleware

`golara make:middleware EnsureUserHasRole` writes a plain middleware. Change it into a `routing.MiddlewareFactory`, a function that receives the parameters and returns the middleware:

```go group=role
// roleHolder is a user that has roles: models.User implements it.
type roleHolder interface {
	HasRole(role string) bool
}

// EnsureUserHasRole lets the request through when the user has one of the
// roles: "role:admin,editor" passes ["admin", "editor"].
func EnsureUserHasRole(roles []string) http.Middleware {
	if len(roles) == 0 {
		panic("role middleware: no role given")
	}
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			user, err := auth.User(c)
			if err != nil {
				return err
			}
			u, ok := user.(roleHolder)
			if !ok || !slices.ContainsFunc(roles, u.HasRole) {
				return errors.Abort(403, "You do not have the required role.")
			}
			return next(c)
		}
	}
}
```

The router splits the text after the colon on commas and passes the pieces as they are: `"role:admin,editor"` gives `["admin", "editor"]`, and `"role"` alone gives an empty slice. Spaces are not trimmed, so `"role:admin, editor"` passes `" editor"`; write the list without them.

The factory runs once per route when the router is compiled, at boot, not on every request. Parse and check the parameters there. A panic in the factory stops the application from starting, which is what you want for a route written as `"role"` with no role. `auth.User` returns `nil` for a guest; the type assertion then fails and the request gets 403.

## Register the alias and its priority

In `bootstrap/app.go`:

```go group=role
func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithMiddleware(func(m *foundation.Middleware) {
			m.Alias("role", EnsureUserHasRole)
			m.Priority(append(routing.DefaultPriority(), "role")...)
		})
}
```

`role` needs the user, so it must run after `auth`. The router sorts each route's middleware by the priority list, so adding `role` to the end of the default list puts it after `auth` (and after `bindings` and `can`) however a route lists them. Without that line, a name that is not on the list stays where it was written: on a route outside the `web` and `api` groups, `Middleware("role:admin", "auth")` would check the role of a guest. `golara route:list -v` shows the order a route ends up with.

## Use it on routes

```go group=role
func Routes(r *routing.Router) {
	r.Get("/admin/posts", posts).Middleware("auth", "role:admin,editor")
	r.Get("/admin/users", users).Middleware("auth", "role:admin")
	r.Group(func(r *routing.Router) {
		r.Get("/admin/settings", settings)
	}, routing.Middleware("auth", "role:admin"))
}
```

## Testing it

The factory accepts a map of columns as a state. A guest is sent to the login page, a user without a matching role gets 403, and one with it gets through:

```go group=role
func TestRoleMiddleware(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	ctx := app.Context()
	editor, err := factories.UserFactory.CreateOne(ctx, map[string]any{"role": "editor"})
	if err != nil {
		t.Fatal(err)
	}
	member, err := factories.UserFactory.CreateOne(ctx)
	if err != nil {
		t.Fatal(err)
	}

	app.Get("/admin/posts").AssertRedirect("/login")
	app.ActingAs(member).Get("/admin/posts").AssertForbidden()
	app.ActingAs(editor).Get("/admin/posts").AssertOk()
	app.ActingAs(editor).Get("/admin/users").AssertForbidden()
}
```

## Related

- [Middleware](../basics/middleware.md): aliases, groups and sorting.
- [Authorization](../security/authorization.md): for checks about a model ("may this user edit this post"), the `can` middleware and policies fit better than roles.
- [HTTP tests](../testing/http.md#acting-as-a-user): `ActingAs` and `WithoutMiddleware`.

<!-- go:prelude
type User struct {
	auth.Authenticatable
	Role string
}

func posts(c *http.Ctx) error    { return nil }
func users(c *http.Ctx) error    { return nil }
func settings(c *http.Ctx) error { return nil }

var bootstrap struct{ App func() *foundation.Builder }

var factories struct{ UserFactory *factory.Factory[*User] }
-->
