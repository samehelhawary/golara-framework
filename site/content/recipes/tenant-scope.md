# Scope every query to the current tenant

Use this when several customers share one database and each row belongs to one of them: a `team_id` column on projects, invoices and the rest. Every query a customer's request runs must see only its own rows, and every row it creates must get its team. [Scopes](../strata/scopes.md#global-scopes) explains global scopes; this page builds a tenant scope from them.

The tenant belongs to the request, so the scope must read it from the context the query runs with. `strata.AddGlobalScopeContext` registers such a scope: it is called with that context each time a query of the model runs.

## Put the tenant in the context

Middleware reads the tenant from the signed-in user and stores it in the request's context with `ctxdata`, which also adds it to every log entry written during the request:

```go group=tenant
// WithTenant returns a context whose tenant is the team teamID.
func WithTenant(ctx context.Context, teamID int64) context.Context {
	return ctxdata.Add(ctx, "tenant_id", teamID)
}

// TenantID returns the team of the context.
func TenantID(ctx context.Context) (int64, bool) {
	return ctxdata.Value[int64](ctx, "tenant_id")
}

// SetTenant makes the signed-in user's team the tenant of the request.
func SetTenant(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		if user, ok := auth.UserAs[*User](c); ok {
			c.R = c.R.WithContext(WithTenant(c.R.Context(), user.TeamID))
		}
		return next(c)
	}
}
```

Put it after `auth` on the tenant's routes: register them in a group with `routing.Middleware("auth", SetTenant)`.

## Scope the queries

`ScopeToTenant` registers the scope for any model with a `team_id` column. Without a tenant in the context it matches no row, so a route that forgot the middleware, or a job that forgot to set the tenant, shows nothing rather than everything:

```go group=tenant
// ScopeToTenant limits every query of T to the current tenant's rows.
// Without a tenant in the context, the queries match no row.
func ScopeToTenant[T any]() {
	strata.AddGlobalScopeContext[T]("tenant", func(ctx context.Context, q *strata.Q[T]) {
		teamID, ok := TenantID(ctx)
		if !ok {
			q.Builder().WhereRaw("1 = 0")
			return
		}
		q.Where(q.QualifyColumn("team_id"), teamID)
	})
}
```

Register it at boot for each tenant model, in a provider's `Boot` method:

```go group=tenant
type AppServiceProvider struct{}

func (AppServiceProvider) Register(ctx context.Context, app *foundation.App) error { return nil }

func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	ScopeToTenant[*Project]()
	return nil
}
```

The handlers are ordinary queries. The scope reads the tenant from the context passed to `Get` and `FindOrFail`, the request's:

```go group=tenant
func projectIndex(c *http.Ctx) error {
	projects, err := strata.Query[*Project](c).OrderBy(ProjectColName).Get(c)
	if err != nil {
		return err
	}
	return c.JSON(200, projects)
}

func projectShow(c *http.Ctx) error {
	project, err := strata.Query[*Project](c).FindOrFail(c, c.Param("project"))
	if err != nil {
		return err
	}
	return c.JSON(200, project)
}
```

Another team's project answers 404, as a missing one does. Because the scope's conditions are grouped, an `OrWhere` in the query cannot widen it: `strata.Query[*Project](ctx).Where("name", "x").OrWhere("name", "y")` runs `where ("name" = ? or "name" = ?) and "projects"."team_id" = ?`. Relation queries, eager loads, `WhereHas` and `WithCount` of projects have the scope too. Route model binding (`routebind`) looks a model up with the request's context as well, so it is scoped when the tenant middleware runs before the `bindings` middleware.

Saving a model you loaded updates it by its key, without the scope, as in the source framework: the scope decides which rows a query finds, not which models can be saved.

## Set the tenant on create

A `Creating` hook fills the team of a new row from the context, and refuses to insert one without a tenant:

```go gen=models group=tenant
var ErrNoTenant = errors.New("tenancy: no tenant in the context")

//golara:model
type Project struct {
	strata.IDModel
	TeamID int64  `db:"team_id"`
	Name   string `db:"name" fillable:""`
}

// Creating sets the team of a new project to the current tenant.
func (p *Project) Creating(ctx context.Context) error {
	if p.TeamID != 0 {
		return nil
	}
	teamID, ok := TenantID(ctx)
	if !ok {
		return ErrNoTenant
	}
	p.TeamID = teamID
	return nil
}

func projectStore(c *http.Ctx) error {
	project := &Project{Name: c.InputString("name")}
	if err := strata.Save(c, project); err != nil {
		return err
	}
	return c.JSON(201, project)
}
```

## Bypass the scope in admin code

Code that works across tenants, such as an admin page, a report or a console command, removes the scope by name: `strata.Query[*Project](ctx).WithoutGlobalScopes("tenant")`. Code that works for one tenant outside a request, such as a queued job, sets it with `WithTenant(ctx, teamID)` first.

## Testing it

Make two teams' rows, act as a member of one, and check what the routes show and create:

```go group=tenant
func TestProjectsAreScopedToTheTeam(t *testing.T) {
	app := gtest.NewApp(t, bootstrap.App, gtest.RefreshDatabase())
	ctx := app.Context()
	ann, err := factories.UserFactory.CreateOne(ctx, map[string]any{"team_id": 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []*Project{{TeamID: 1, Name: "Apollo"}, {TeamID: 2, Name: "Borealis"}} {
		if err := strata.Save(ctx, p); err != nil {
			t.Fatal(err)
		}
	}

	app.ActingAs(ann)
	app.GetJSON("/projects").AssertOk().AssertJSONCount(1).AssertJSONPath("0.name", "Apollo")
	app.GetJSON("/projects/2").AssertNotFound()
	app.PostJSON("/projects", map[string]any{"name": "Cassini"}).AssertCreated()
	app.AssertDatabaseHas("projects", map[string]any{"name": "Cassini", "team_id": 1})

	if n, err := strata.Query[*Project](ctx).Count(ctx); err != nil || n != 0 {
		t.Fatalf("without a tenant: %d projects, %v", n, err)
	}
	if err := strata.Save(ctx, &Project{Name: "Orphan"}); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("created without a tenant: %v", err)
	}
}
```

The test's own context has no tenant, so it creates the fixtures with explicit teams and checks that the scope fails closed. `WithTenant(ctx, 2)` gives a test or a console command a tenant directly.

## Related

- [Scopes](../strata/scopes.md#global-scopes-that-read-the-context): global scopes, `WithoutGlobalScopes` and local scopes.
- [Model events](../strata/events.md): `Creating` and the other hooks.
- [Context](../deeper/context.md#contextual-data): `ctxdata` and logging.

<!-- go:prelude
type User struct {
	auth.Authenticatable
	TeamID int64
}

var bootstrap struct{ App func() *foundation.Builder }

var factories struct{ UserFactory *factory.Factory[*User] }
-->
