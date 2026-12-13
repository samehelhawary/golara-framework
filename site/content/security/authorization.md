# Authorization

Authentication tells you who the user is. Authorization decides what that user may do: edit this post, see that page, delete an account. The `auth/gate` package answers such questions in two ways:

- an **ability** is a named callback, good for a rule that stands alone ("may see the dashboard");
- a **policy** groups the rules for one model type in a struct, one method per action ("may update this post").

Both are asked the same way, and both answer for the user the authentication guard returned for the request.

<!-- go:prelude
// What golara gen policies writes for PostPolicy.
func RegisterPolicies(g *gate.Gate) {}

func (p PostPolicy) GateHas(ability string) bool { return false }

func (p PostPolicy) GateBefore(ctx context.Context, user any, ability string, args []any) (gate.Response, error) {
	return gate.Response{}, nil
}

func (p PostPolicy) GateCall(ctx context.Context, user any, ability string, args []any) (gate.Response, error) {
	return gate.Response{}, nil
}
-->

## Gates

`app.Gate()` returns the application's gate. Define abilities on it at boot, in a provider's `Boot` or a function it calls. `gate.Func` wraps a callback that takes the user; `gate.Func1` and `gate.Func2` wrap callbacks that also take the first one or two arguments of the check:

```go group=authz
type User struct {
	ID    int64
	Admin bool
}

type Post struct {
	UserID    int64
	Published bool
}

func Abilities(app *foundation.App) {
	g := app.Gate()

	g.Define("view-dashboard", gate.Func(func(ctx context.Context, u *User) gate.Response {
		return gate.When(u.Admin)
	}))

	g.Define("update-post", gate.Func1(func(ctx context.Context, u *User, p *Post) gate.Response {
		return gate.When(u.ID == p.UserID)
	}))
}
```

The callbacks are typed, so there is nothing to convert by hand. A callback does not decide when the user has another type than its parameter, or when an argument is missing or has another type. A check that nothing decides is denied, and so is a check of an ability that was never defined.

A later `Define` with the same name replaces the earlier one. `g.Has("update-post")` reports whether an ability is defined and `g.Abilities()` lists the names.

### Responses

A callback returns a `gate.Response`:

| Response | Meaning |
|---|---|
| `gate.When(ok)` | Allow when `ok` is true, deny otherwise |
| `gate.Allow()` | Allow |
| `gate.Deny("message")` | Deny, with an optional message shown to the user |
| `gate.DenyWithStatus(status, "message")` | Deny, rendered with `status` instead of 403 |
| `gate.DenyAsNotFound()` | Deny, rendered as 404, to hide that the thing exists |
| `gate.Abstain()` | No decision; the zero `gate.Response` is the same |

```go group=authz
func MoreAbilities(g *gate.Gate) {
	g.Define("publish-post", gate.Func1(func(ctx context.Context, u *User, p *Post) gate.Response {
		switch {
		case u.Admin:
			return gate.Allow()
		case u.ID != p.UserID:
			return gate.DenyAsNotFound()
		case p.Published:
			return gate.Deny("The post is already published.").WithCode("already-published")
		}
		return gate.Allow()
	}))
}
```

`WithMessage`, `WithCode` and `WithStatus` return a changed copy of a response. The code is an application-specific string for clients that need more than the message.

A denial without a message shows "This action is unauthorized." (`gate.DefaultMessage`). `g.DefaultDenialResponse(gate.DenyAsNotFound())` changes what a `gate.When(false)` or an undecided check becomes, for example to answer every such denial with 404.

### Guest users

When nobody is logged in, callbacks are not called and the check is denied. To let a callback decide for guests, define it with `gate.AllowGuests()`. It then receives the zero value of its user type, `nil` for a pointer:

```go group=authz
func GuestAbilities(g *gate.Gate) {
	g.Define("view-post", gate.Func1(func(ctx context.Context, u *User, p *Post) gate.Response {
		return gate.When(p.Published || (u != nil && u.ID == p.UserID))
	}), gate.AllowGuests())
}
```

### The user's type

The gate passes the user the guard returned, an `auth.Authenticatable`. With the default Strata user provider, a model that does not implement `auth.Authenticatable` itself is wrapped in `*authprovider.User[*models.User]`. Abilities and policy methods still receive the model: a user parameter typed `*models.User` matches either the model or the wrapper around it. The `User` model of a new application (`golara new`) implements the interface itself.

The typed forms do this with `gate.AsUser`. Hooks and untyped callbacks receive the user as `any`; call `gate.AsUser[*User](user)` there to get the model in the same way. It returns the zero value and `true` for a guest, and `false` for a user of another type.

## Checking abilities

The package functions take the request context and check for the request's user:

```go group=authz
func update(c *http.Ctx, post *Post) error {
	if err := gate.Authorize(c, "update-post", post); err != nil {
		return err // rendered as 403, or as the response's status
	}
	return c.NoContent(204)
}

func show(c *http.Ctx, post *Post) error {
	canEdit := gate.Allows(c, "update-post", post)
	return c.JSON(200, map[string]any{"post": post, "can_edit": canEdit})
}
```

| Function | Result |
|---|---|
| `gate.Authorize(ctx, ability, args...)` | `nil`, or a `*gate.AuthorizationError` to return from the handler |
| `gate.Allows(ctx, ability, args...)` | `true` when allowed |
| `gate.Denies(ctx, ability, args...)` | `true` when denied |
| `gate.Check(ctx, abilities, args...)` | `true` when the user has every ability of the slice |
| `gate.Any(ctx, abilities, args...)` | `true` when the user has at least one |
| `gate.None(ctx, abilities, args...)` | `true` when the user has none |
| `gate.Inspect(ctx, ability, args...)` | the `gate.Response`, to read its message or code |

They use the gate carried by the context (`gate.WithGate`), else the default gate, which is the application's. The same checks exist as methods of `*gate.Gate`: `app.Gate().Allows(ctx, ...)`.

`*gate.AuthorizationError` carries its HTTP status, so returning it from a handler is enough: the error handler renders it as 403 with the response's message, or with the status the response set. It is not written to the error log. See [error handling](../basics/errors.md) for how errors are rendered.

`gate.Inspect` returns the response without failing, so a handler can pass `r.Allowed()`, `r.Message()` and `r.Code()` on to the client.

The boolean checks cannot return an error. When a callback fails with an error that is not an authorization error, they deny and report it; `g.ReportErrorsUsing` sets where such errors go.

### On-demand checks

`AllowIf` and `DenyIf` authorize a condition that has no named ability. They return a `*gate.AuthorizationError` when the condition fails:

```go group=authz
func destroy(c *http.Ctx, post *Post) error {
	g := gate.From(c)
	if _, err := g.DenyIf(c, post.Published, gate.Message("Published posts cannot be deleted.")); err != nil {
		return err
	}
	_, err := g.AllowIf(c, func(ctx context.Context, user any) bool {
		u, ok := gate.AsUser[*User](user)
		return ok && u.ID == post.UserID
	})
	return err
}
```

The condition is a `bool`, a `gate.Response`, a `gate.Callback`, or a `func(ctx, user) bool` or `func(ctx, user) gate.Response` called with the current user. A function is not called for a guest, who fails, unless `gate.AllowGuests()` is passed. `gate.Message` and `gate.Code` set the message and code of a denial built from a boolean.

### Acting for another user

`ForUser` returns a gate that checks for the user you give it instead of the request's user. It shares the abilities and policies of the gate it came from. Pass `nil` to check as a guest:

```go group=authz
func canAuthorEdit(c *http.Ctx, author *User, post *Post) bool {
	return gate.From(c).ForUser(author).Allows(c, "update-post", post)
}
```

## Before and after hooks

A before hook runs ahead of every check. A decided response is the result of the check; `gate.Abstain()` lets the check go on. This is the place for a rule such as "administrators may do everything":

```go group=authz
func Hooks(g *gate.Gate) {
	g.Before(func(ctx context.Context, user any, ability string, args []any) (gate.Response, error) {
		if u, ok := gate.AsUser[*User](user); ok && u != nil && u.Admin {
			return gate.Allow(), nil
		}
		return gate.Abstain(), nil
	})

	g.After(func(ctx context.Context, user any, ability string, result gate.Response, args []any) (gate.Response, error) {
		log.Debug(ctx, "authorization", "ability", ability, "allowed", result.Allowed())
		return gate.Abstain(), nil
	})
}
```

An after hook runs after every check and receives its result. The response it returns is used only when the check is still undecided. Hooks are skipped for guests unless registered with `gate.AllowGuests()`.

## Policies

A policy is a struct whose methods answer the abilities of one model type. `golara make:policy PostPolicy --model=Post` creates `app/policies/post_policy.go` with the conventional methods (`ViewAny`, `View`, `Create`, `Update`, `Delete`, `Restore`, `ForceDelete`), each returning `false`. The user argument is the application's `*models.User`; `--guard=admin` makes it the user model of that guard instead, the `model` of the guard's provider in the `auth` configuration that `config/` sets (a guard the configuration does not define is refused). Without `--model` it creates an empty policy struct. `golara make:model Post --policy` creates the policy with the model.

A policy method takes the context, the user and the arguments of the check:

```go group=authz
type PostPolicy struct{}

// Before runs ahead of every method of the policy.
func (PostPolicy) Before(ctx context.Context, user *User, ability string) gate.Response {
	if user.Admin {
		return gate.Allow()
	}
	return gate.Abstain()
}

// View lets anybody read a published post.
//
//golara:guests
func (PostPolicy) View(ctx context.Context, user *User, post *Post) bool {
	return post.Published || (user != nil && user.ID == post.UserID)
}

// Create takes no post: there is none yet.
func (PostPolicy) Create(ctx context.Context, user *User) bool {
	return user.ID != 0
}

func (PostPolicy) Update(ctx context.Context, user *User, post *Post) gate.Response {
	if user.ID != post.UserID {
		return gate.Deny("You do not own this post.")
	}
	return gate.Allow()
}

func (PostPolicy) Delete(ctx context.Context, user *User, post *Post) (bool, error) {
	return user.ID == post.UserID && !post.Published, nil
}
```

- A method returns `bool`, `gate.Response`, `(bool, error)` or `(gate.Response, error)`. Return a `gate.Response` for a message or a status (`gate.Deny("You do not own this post.")`, `gate.DenyAsNotFound()`).
- The ability is the method name with a lower-case first letter: `Update` answers `update`. A name of several words also answers the dashed form: `ForceDelete` answers `forceDelete` and `force-delete`.
- A method is not called for guests unless it has a `//golara:guests` comment; it then receives the zero user.
- A `Before(ctx, user, ability)` method runs before every method of the policy. A decided response is the result; `gate.Abstain()` lets the method answer. `//golara:guests` applies to it too.
- A method whose argument is missing or has another type does not decide.

### Registering policies

The source framework finds a policy's method by name at run time. Golara generates that dispatch instead. Run the generator after adding or changing policy methods:

```sh
golara gen policies              # scans app/policies
golara gen policies ./app/policies --check
```

It finds every exported type whose name ends in `Policy` and writes `zz_policies.go` with a `RegisterPolicies(g *gate.Gate)` function that registers every policy for its model type; call it from a provider's `Boot`. `--check` writes nothing and fails when the file is out of date, which suits CI; `-o` names the output file.

```go group=authz
type AuthServiceProvider struct{}

func (AuthServiceProvider) Register(ctx context.Context, app *foundation.App) error { return nil }

func (AuthServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	RegisterPolicies(app.Gate()) // policies.RegisterPolicies from another package
	return nil
}
```

The model type of a policy is the type of the first model argument of its methods. A `//golara:policy *models.Post` comment on the policy type names it explicitly. The generated function registers each policy with `gate.Policy[*models.Post](g, PostPolicy{})`, which you can also call yourself; the policy is built with its `NewPostPolicy()` constructor when the package has one without parameters.

### Checking through a policy

When the first argument of a check is a model with a registered policy, the policy answers. `gate.Authorize(c, "update", post)` dispatches to `PostPolicy.Update`. When the policy has no method for the ability, the ability defined on the gate with that name is used.

Actions such as `create` have no model yet. Pass `gate.Type` so the gate knows which policy to ask; the method is called without it:

```go group=authz
func store(c *http.Ctx) error {
	if err := gate.Authorize(c, "create", gate.Type[*Post]()); err != nil {
		return err
	}
	return c.NoContent(201)
}

func edit(c *http.Ctx, post *Post) error {
	if err := gate.Authorize(c, "update", post); err != nil {
		return err // 403 "You do not own this post."
	}
	return c.NoContent(204)
}
```

Two methods expose policy methods as named abilities, for code that has no model to pass:

```go group=authz
func PolicyAbilities(g *gate.Gate) {
	// posts.viewAny, posts.view, posts.create, posts.update, posts.delete
	g.Resource("posts", PostPolicy{}, nil)

	// edit-post is answered by PostPolicy.Update.
	g.DefineMethod("edit-post", PostPolicy{}, "update")
}
```

`Resource` takes a map from ability to policy method; `nil` uses `gate.DefaultResourceAbilities()`.

## The can middleware

The `can` middleware authorizes before the handler runs, so the handler needs no check of its own. Its parameters are the ability and the arguments of the check:

```go group=authz
func Routes(r *routing.Router) {
	r.Put("/posts/{post}", func(c *http.Ctx) error { return c.NoContent(204) }).
		Middleware("can:update,post")

	r.Post("/posts", store).Middleware("can:create,models.Post")

	r.Get("/dashboard", func(c *http.Ctx) error { return c.NoContent(204) }).
		Middleware(gate.Using("view-dashboard"))
}
```

Each argument is one of:

- the name of a route parameter: the model bound to it (see [route model binding](../basics/routing.md#route-model-binding)), else the parameter's text;
- a quoted literal, `'draft'` or `"draft"`: the string;
- the name of a type with a policy, as `g.Policies()` lists it (`models.Post`): the policy answers without an instance, as with `gate.Type`.

`gate.Using("update", "post")` builds the string `can:update,post`. A denied request gets the same error response as `gate.Authorize`.

## Checks in views

Katana views check abilities with `@can`, which takes the ability and its arguments:

```html
@can("update", post)
    <a href="/posts/{{ post.ID }}/edit">Edit</a>
@elsecan("view", post)
    <a href="/posts/{{ post.ID }}">Read</a>
@endcan

@cannot("delete", post)
    <span>Read-only</span>
@endcannot

@canany(['update', 'delete'], post)
    <button>Manage</button>
@endcanany
```

`@cannot` renders when the user lacks the ability and `@canany` when the user has at least one of the list; `@elsecan`, `@elsecannot`, `@elsecanany` and `@else` add branches. The directives ask the application's gate for the user of the request being rendered. `@auth` and `@guest` test only whether someone is logged in; see [views](../basics/views.md#authentication-and-authorization).

## Inspecting checks

The gate dispatches a `gate.Evaluated` [event](../deeper/events.md) after every check, with the user, the ability, the arguments and the raw result. Listen for it to audit decisions:

```go group=authz
func Audit(app *foundation.App) {
	events.Listen(app.Events(), func(ctx context.Context, e gate.Evaluated) error {
		log.Info(ctx, "gate", "ability", e.Ability, "allowed", e.Result.Allowed(), "decided", e.Result.Decided())
		return nil
	})
}
```

The event is built only when something listens for it. `g.Raw(ctx, ability, args...)` returns the same raw result: the zero response when nothing decided. `g.Policies()` lists the types with a policy, `g.PolicyFor(post)` returns the policy of a value, and `g.User(ctx)` the user checks run for.

## Testing

A gate needs no application. Build one, register what the test needs, and check for a user with `ForUser`:

```go group=authz
func TestOnlyTheOwnerUpdates(t *testing.T) {
	g := gate.New()
	g.Define("update-post", gate.Func1(func(ctx context.Context, u *User, p *Post) gate.Response {
		return gate.When(u.ID == p.UserID)
	}))
	post := &Post{UserID: 1}

	if !g.ForUser(&User{ID: 1}).Allows(t.Context(), "update-post", post) {
		t.Error("the owner should be allowed")
	}
	if g.ForUser(&User{ID: 2}).Allows(t.Context(), "update-post", post) {
		t.Error("another user should be denied")
	}
	if g.ForUser(nil).Allows(t.Context(), "update-post", post) {
		t.Error("a guest should be denied")
	}
}
```

Register policies in such a test with the generated `RegisterPolicies(g)`. A policy method is also an ordinary method: `PostPolicy{}.Update(ctx, user, post)` can be called directly.

`gate.New()` treats every request as a guest until `ResolveUsersUsing` is called; the application points its gate at the authentication guards when it boots.

In an [HTTP test](../testing/http.md), `ActingAs` sets the user the gate sees, and `AssertForbidden` or `AssertNotFound` checks the denial.

## Related

- [Authentication](authentication.md): guards, user providers and the user model.
- [Middleware](../basics/middleware.md): aliases, groups and route middleware.
- [Views](../basics/views.md): Katana directives.
- [Error handling](../basics/errors.md): how a denial is rendered.
- [`auth/gate` on pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/auth/gate)
