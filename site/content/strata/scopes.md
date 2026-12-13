# Scopes, soft deletes and pruning

A scope is a reusable piece of a query. A local scope is a function you apply where you need it; a global scope is applied to every query of a model. Soft deleting is the global scope Strata ships with: deleted rows stay in the table and are left out of queries. Pruning deletes the rows a model declares obsolete, on a schedule.

This page uses these models:

```go gen=models group=scopes
//golara:model
type User struct {
	strata.IDModel
	Name  string  `db:"name"`
	Posts []*Post `rel:"hasMany"`
}

//golara:model
type Post struct {
	strata.IDModel
	strata.SoftDeletes // deleted_at
	UserID    int64  `db:"user_id"`
	Title     string `db:"title"`
	Votes     int    `db:"votes"`
	Published bool   `db:"published"`
	User      *User  `rel:"belongsTo"`
}
```

## Local scopes

A local scope is a function that takes the model's query, `*strata.Q[*Post]`, and adds constraints to it. Apply scopes with the query's `Scope` method:

```go group=scopes
// Popular keeps the posts with more than 100 votes.
func Popular(q *strata.Q[*Post]) {
	q.Where(PostColVotes, ">", 100)
}

// Published keeps the published posts.
func Published(q *strata.Q[*Post]) {
	q.Where(PostColPublished, true)
}

func popularPosts(ctx context.Context) ([]*Post, error) {
	return strata.Query[*Post](ctx).Scope(Popular, Published).Latest().Get(ctx)
}
```

The source framework finds scopes by a method-name prefix on the model. Here a scope is an ordinary function, so it can live next to the model, be exported, and be tested on its own.

A scope that takes arguments is a function returning a scope:

```go group=scopes
// ByAuthor keeps the posts of one user.
func ByAuthor(userID int64) func(*strata.Q[*Post]) {
	return func(q *strata.Q[*Post]) {
		q.Where(PostColUserID, userID)
	}
}

func authorPosts(ctx context.Context, user *User) ([]*Post, error) {
	return strata.Query[*Post](ctx).Scope(ByAuthor(user.ID), Published).Get(ctx)
}
```

`Scope` groups the conditions each scope adds. When a scope uses `OrWhere`, its conditions are put in parentheses, and so are the ones the query already had, so the "or" cannot change the meaning of the rest of the query:

```go group=scopes
// Featured keeps posts that are popular or pinned by title.
func Featured(q *strata.Q[*Post]) {
	q.Where(PostColVotes, ">", 100).OrWhere(PostColTitle, "Pinned")
}

func featuredPublished(ctx context.Context) ([]*Post, error) {
	// where published = true and (votes > 100 or title = 'Pinned')
	return strata.Query[*Post](ctx).Where(PostColPublished, true).Scope(Featured).Get(ctx)
}
```

Scopes work on relation queries too, since those are the same query type: `UserRel.Posts.Query(ctx, user).Scope(Published)`. For a condition that is not worth naming, `When(cond, fn)` and `Unless(cond, fn)` apply a function only if the condition holds, and `Tap(fn)` always applies it; none of the three groups the conditions.

## Global scopes

A global scope constrains every query of a model: a tenant filter, or "published only". Register it at boot, for example in a provider's `Boot` method, with a name that queries can use to remove it:

```go group=scopes
type AppServiceProvider struct{}

func (AppServiceProvider) Register(ctx context.Context, app *foundation.App) error { return nil }

func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	strata.AddGlobalScope[*Post]("published", func(q *strata.Q[*Post]) {
		q.Where(PostColPublished, true)
	})
	return nil
}
```

Global scopes are applied when the query runs, after the query's own constraints, and each scope's conditions are grouped as for local scopes. They apply to `Get`, `First`, `Count`, `Update`, `Delete` and the other query methods, and to relation queries and eager loads of the model. Adding a scope under a name that exists replaces it.

### Global scopes that read the context

A scope that depends on the request, such as a tenant filter, is registered with `strata.AddGlobalScopeContext`. It receives the context of the call that runs the query, the one given to `Get`, `Count` or `Update`:

```go group=scopes
type teamKey struct{}

func (AppServiceProvider) bootTeams() {
	strata.AddGlobalScopeContext[*Post]("team", func(ctx context.Context, q *strata.Q[*Post]) {
		if team, ok := ctx.Value(teamKey{}).(int64); ok {
			q.Where("team_id", team)
		}
	})
}
```

`WhereHas` and `WithCount` subqueries of the model use the context of the outer query (the one given to `strata.Query`), and `ToSQL` and `Bindings` use that one too. [Scope every query to the current tenant](../recipes/tenant-scope.md) builds a complete tenant filter.

### Removing global scopes

```go group=scopes
func drafts(ctx context.Context) error {
	// Without the "published" scope.
	all, err := strata.Query[*Post](ctx).WithoutGlobalScopes("published").Get(ctx)
	if err != nil {
		return err
	}

	// Without any global scope, soft deletes included.
	raw, err := strata.Query[*Post](ctx).WithoutGlobalScopes().Get(ctx)
	if err != nil {
		return err
	}

	_, _ = all, raw
	return nil
}
```

`WithoutGlobalScopesExcept("published")` removes all the others. `WithGlobalScope(name, fn)` adds a named scope to one query only. `strata.HasGlobalScope[*Post]("published")` reports whether a scope is registered, and `strata.FlushGlobalScopes[*Post]()` removes the registered scopes of a model in tests.

With no names, `WithoutGlobalScopes()` also removes the soft-delete scope, so trashed rows come back. Name the scopes to remove when that is not what you want.

### Generating a scope

```sh
golara make:scope AncientScope
```

writes `app/models/scopes/ancient_scope.go` with a generic function, `func AncientScope[T any](q *strata.Q[T])`, which one or several models can register: `strata.AddGlobalScope[*models.Post]("ancient_scope", scopes.AncientScope[*models.Post])`.

## Soft deletes

A model that embeds `strata.SoftDeletes` is not removed from the table when it is deleted. Its `deleted_at` column is set instead, and queries leave the row out. The table needs the column: `t.SoftDeletes()` in a [migration](../database/migrations.md) adds it.

`strata.SoftDeletes` declares the field `DeletedAt *time.Time`. To use another column, declare the field yourself and name it in the directive: `//golara:model softdeletes=removed_at`.

```go group=scopes
func trash(ctx context.Context, post *Post) error {
	if err := strata.Delete(ctx, post); err != nil { // sets deleted_at
		return err
	}
	if !strata.IsTrashed(post) {
		return errors.New("not trashed")
	}

	if err := strata.Restore(ctx, post); err != nil { // clears deleted_at
		return err
	}

	return strata.ForceDelete(ctx, post) // removes the row
}
```

`strata.Delete` fires the `deleting`, `trashed` and `deleted` [events](events.md). `strata.Restore` fires `restoring` and `restored`, and `strata.ForceDelete` fires `forceDeleting`, `deleting`, `deleted` and `forceDeleted`. `RestoreQuietly` and `ForceDeleteQuietly` fire none. `strata.Destroy[*Post](ctx, 1, 2, 3)` deletes by key, and `strata.ForceDestroy` force deletes by key, both one model at a time so the events fire.

`strata.Restore` on a model that does not soft delete returns an error; `strata.ForceDelete` on one is a plain delete.

### Querying trashed models

```go group=scopes
func trashedQueries(ctx context.Context, user *User) error {
	// Trashed and not trashed.
	all, err := strata.Query[*Post](ctx).WithTrashed().Get(ctx)
	if err != nil {
		return err
	}

	// Only trashed.
	trashed, err := strata.Query[*Post](ctx).OnlyTrashed().Get(ctx)
	if err != nil {
		return err
	}

	// A relation, trashed posts included.
	posts, err := UserRel.Posts.Query(ctx, user).WithTrashed().Get(ctx)
	if err != nil {
		return err
	}

	_, _, _ = all, trashed, posts
	return nil
}
```

`WithoutTrashed()` undoes `WithTrashed()`. On a model that does not soft delete, `OnlyTrashed` and `WithoutTrashed` make the query return an error when it runs.

### Many rows at once

The query methods change rows without loading models and without events:

```go group=scopes
func bulk(ctx context.Context, user *User) error {
	// Soft deletes the matching rows.
	if _, err := strata.Query[*Post](ctx).Where(PostColUserID, user.ID).Delete(ctx); err != nil {
		return err
	}

	// Restores them: Restore looks at trashed rows too.
	if _, err := strata.Query[*Post](ctx).Where(PostColUserID, user.ID).Restore(ctx); err != nil {
		return err
	}

	// Removes the matching rows, trashed or not.
	_, err := strata.Query[*Post](ctx).Where(PostColVotes, "<", 0).ForceDelete(ctx)
	return err
}
```

`RestoreOrCreate(ctx, attrs, values)` finds the first model matching `attrs`, trashed or not, or creates it, and restores it. `CreateOrRestore` tries the insert first and falls back to the existing row when a unique constraint rejects it.

In a `deleting` or `deleted` hook, `strata.IsForceDeleting(ctx)` tells a force delete from a soft delete. `strata.SoftDeletable[*Post]()` reports whether a model type soft deletes.

## Pruning

Pruning deletes models that are no longer needed: old log entries, expired tokens, rows trashed long ago. A model is prunable when its pointer type has a `Prunable` method that returns the query of the models to delete:

```go gen=models group=prune
//golara:model
type Session struct {
	strata.IDModel
	Token string `db:"token"`
}

// Prunable selects the sessions created more than a month ago.
func (*Session) Prunable(q *strata.Q[*Session]) *strata.Q[*Session] {
	return q.Where(SessionColCreatedAt, "<", time.Now().AddDate(0, -1, 0))
}

// Pruning runs before each session is deleted.
func (s *Session) Pruning(ctx context.Context) error {
	log.Info(ctx, "pruning session", "id", s.ID)
	return nil
}
```

Prunable models are loaded and deleted one at a time, so their `deleting` and `deleted` events fire. The optional `Pruning` hook runs before each deletion; an error from it keeps that model and is reported, and the pruning goes on with the next one. A model that soft deletes is force deleted, and its trashed rows are matched too.

When the events are not needed, declare `MassPrunable` instead, with the same signature. The rows are then deleted with bulk queries, without loading models, firing events or calling `Pruning`:

```go gen=models group=massprune
//golara:model
type Visit struct {
	strata.IDModel
	Path string `db:"path"`
}

// MassPrunable selects the visits older than a week.
func (*Visit) MassPrunable(q *strata.Q[*Visit]) *strata.Q[*Visit] {
	return q.Where(VisitColCreatedAt, "<", time.Now().AddDate(0, 0, -7))
}
```

A model with both methods is mass pruned.

### The prune command

`model:prune` prunes every prunable model of the application:

```sh
go run ./cmd/app model:prune
go run ./cmd/app model:prune --model=Session --model=Visit
go run ./cmd/app model:prune --except=Visit
go run ./cmd/app model:prune --pretend
```

| Option | Effect |
|---|---|
| `--model=` | Prune only these models (repeatable) |
| `--except=` | Prune all but these models (repeatable); cannot be combined with `--model` |
| `--chunk=1000` | How many models are deleted at a time |
| `--pretend` | Print how many rows each model would lose, and delete nothing |

Models are named by their type name (`Session`). The command knows the models whose package the application imports: their generated code registers them. Run it every day from the [schedule](../deeper/scheduling.md):

```go
func Schedule(s *schedule.Schedule) {
	s.Command("model:prune").Daily()
}
```

To prune from your own code, call `strata.Prune`. It returns how many models were deleted, and the joined errors of the models that could not be:

```go group=prune
func pruneSessions(ctx context.Context) error {
	n, err := strata.Prune[*Session](ctx, strata.PruneOptions{Chunk: 500})
	log.Info(ctx, "sessions pruned", "count", n)
	return err
}
```

A chunk of 0 uses the model's `PrunableChunkSize() int` method when it has one, else 1000. `strata.PrunableCount[*Session](ctx)` counts the rows without deleting them.

## Testing

The test helpers assert a model's soft-delete state against the database:

```go group=scopes
func TestTrashingPosts(t *testing.T) {
	app := gtest.NewApp(t, nil, gtest.RefreshDatabase())
	ctx := app.Context()

	post := &Post{Title: "Hello"}
	if err := strata.Save(ctx, post); err != nil {
		t.Fatal(err)
	}
	if err := strata.Delete(ctx, post); err != nil {
		t.Fatal(err)
	}
	gtest.AssertSoftDeleted(app, post)

	if err := strata.Restore(ctx, post); err != nil {
		t.Fatal(err)
	}
	gtest.AssertNotSoftDeleted(app, post)
}
```

A real test passes the application's builder instead of `nil`; see [Testing](../testing/getting-started.md). A factory makes trashed models with [`Trashed()`](factories.md#trashed-models). Global scopes are registered per model type for the whole process: a test that adds one should remove it with `strata.FlushGlobalScopes` when it ends.

## Related

- [Strata models](models.md): queries and the model directive.
- [Model events](events.md): the events deleting and restoring fire.
- [Query builder](../database/queries.md): the clauses a scope can add.

Package reference: [database/strata](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata).
