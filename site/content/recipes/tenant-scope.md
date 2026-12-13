# Scope every query to the current tenant

Use this when several customers share one database and each row belongs to one of them: a `team_id` column on projects, invoices and the rest. Every query a customer's request runs must see only its own rows, and every row it creates must get its team. [Scopes](../strata/scopes.md#global-scopes) explains global scopes; this page builds a tenant scope from them.

A scope registered with `strata.AddGlobalScope` is shared by every query of the model in the process, and receives the query but not its context, so it cannot read the current request's tenant. Instead, a helper that has the context adds the scope to each query with `WithGlobalScope`. The scope then behaves like a global one: it is named, its conditions are grouped, and it is applied when the query runs.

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

`TenantQuery` starts a query for any model with a `team_id` column. Without a tenant in the context, it matches no row, so a route that forgot the middleware shows nothing rather than everything:

```go group=tenant
// TenantQuery starts a query for T limited to the current tenant's rows.
func TenantQuery[T any](ctx context.Context) *strata.Q[T] {
	teamID, ok := TenantID(ctx)
	return strata.Query[T](ctx).WithGlobalScope("tenant", func(q *strata.Q[T]) {
		if !ok {
			q.Builder().WhereRaw("1 = 0")
			return
		}
		q.Where(q.QualifyColumn("team_id"), teamID)
	})
}

func projectIndex(c *http.Ctx) error {
	projects, err := TenantQuery[*Project](c).OrderBy(ProjectColName).Get(c)
	if err != nil {
		return err
	}
	return c.JSON(200, projects)
}

func projectShow(c *http.Ctx) error {
	project, err := TenantQuery[*Project](c).FindOrFail(c, c.Param("project"))
	if err != nil {
		return err
	}
	return c.JSON(200, project)
}
```

Another team's project answers 404, as a missing one does. Because the scope's conditions are grouped, an `OrWhere` in the query cannot widen it: `TenantQuery[*Project](ctx).Where("name", "x").OrWhere("name", "y")` runs `where ("name" = ? or "name" = ?) and "projects"."team_id" = ?`.

The scope is only on queries started by `TenantQuery`. `strata.Query[*Project]` and relation queries do not have it, so make `TenantQuery` the one way tenant code reads tenant models.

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

Code that works across tenants, such as an admin page, a report or a console command, starts from `strata.Query[*Project](ctx)`, which has no tenant scope. A query built from `TenantQuery`, for example by a shared function that adds filters, drops the scope by name with `WithoutGlobalScopes("tenant")`.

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

	if n, err := TenantQuery[*Project](ctx).Count(ctx); err != nil || n != 0 {
		t.Fatalf("without a tenant: %d projects, %v", n, err)
	}
	if err := strata.Save(ctx, &Project{Name: "Orphan"}); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("created without a tenant: %v", err)
	}
}
```

The test's own context has no tenant, so it creates the fixtures with explicit teams and checks that the scope fails closed. `WithTenant(ctx, 2)` gives a test or a console command a tenant directly.

## Related

- [Scopes](../strata/scopes.md): global scopes, `WithoutGlobalScopes` and local scopes.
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
