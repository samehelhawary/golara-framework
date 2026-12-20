# Model events

Strata models fire events at each step of their life: when they are read, created, updated, saved, deleted and restored. Events are where a model keeps its own rules, such as filling a slug before it is inserted, and where other code reacts to a change, such as clearing a cache after an update. You can handle them in three places: a method on the model, a listener function, or an observer type.

## A hook on the model

The shortest form is a method on the model's pointer type, named after the event, that takes a context and returns an error:

```go gen=models group=events
//golara:model
type Post struct {
	strata.IDModel
	strata.SoftDeletes
	UserID int64  `db:"user_id"`
	Title  string `db:"title"`
	Slug   string `db:"slug"`
}

// Creating runs before a new post is inserted.
func (p *Post) Creating(ctx context.Context) error {
	if p.Slug == "" {
		p.Slug = str.Slug(p.Title)
	}
	return nil
}
```

`strata.Save` now fills the slug of every new post. Nothing has to be registered: Strata finds the method by its name and signature, and models without hooks pay nothing for the feature.

## The events

| Event | Constant | Fired |
|---|---|---|
| `retrieved` | `strata.Retrieved` | After a model is read from the database |
| `saving` | `strata.Saving` | Before an insert or an update |
| `creating` | `strata.Creating` | Before an insert |
| `created` | `strata.Created` | After an insert |
| `updating` | `strata.Updating` | Before an update |
| `updated` | `strata.Updated` | After an update |
| `saved` | `strata.Saved` | After an insert or an update |
| `deleting` | `strata.Deleting` | Before a delete, soft or not |
| `deleted` | `strata.Deleted` | After a delete, soft or not |
| `trashed` | `strata.Trashed` | After a soft delete |
| `restoring`, `restored` | `strata.Restoring`, `strata.Restored` | Before and after a [restore](scopes.md#soft-deletes) |
| `forceDeleting`, `forceDeleted` | `strata.ForceDeleting`, `strata.ForceDeleted` | Before and after a force delete of a model that soft deletes |
| `replicating` | `strata.Replicating` | On the copy `strata.Replicate` returns |

The hook method of an event has the name of its constant: `Creating`, `Saved`, `ForceDeleted`.

Saving a new model fires `saving`, `creating`, `created`, `saved`, in that order. Saving an existing model fires `saving`, then `updating` and `updated` only when a column changed, then `saved`. In the after-events of a save the model still reports its changes: `strata.IsDirty(post, PostColTitle)` is true in `Updated` and `Saved` when the title changed.

### Cancelling an operation

An error returned from a before-event (`saving`, `creating`, `updating`, `deleting`, `restoring`, `forceDeleting`) cancels the operation: nothing is written, and `strata.Save` or `strata.Delete` returns the error. This is Laravel's "return false" from a listener.

```go group=events
var ErrLocked = errors.New("post is locked")

// Deleting refuses to delete posts that still have a title.
func (p *Post) Deleting(ctx context.Context) error {
	if p.Title != "" && !strata.IsForceDeleting(ctx) {
		return ErrLocked
	}
	return nil
}
```

An error from an after-event is also returned by the operation, and stops the handlers that have not run yet, but the row is already written. Run the operation in a [transaction](../database/queries.md#transactions) when such an error should undo the write.

### Events need a model

Events fire for operations on a model: `strata.Save`, `strata.Delete`, `strata.Restore`, `strata.ForceDelete`, `strata.Destroy`, and the query methods that build a model, such as `Create` and `FirstOrCreate`. Queries that change rows directly do not load models and fire nothing:

```go group=events
// No events: the rows are changed by one UPDATE and one DELETE statement.
_, err := strata.Query[*Post](ctx).Where(PostColUserID, 1).Update(ctx, map[string]any{"title": "Untitled"})
if err != nil {
	return err
}
_, err = strata.Query[*Post](ctx).Where(PostColUserID, 2).Delete(ctx)
if err != nil {
	return err
}
```

## Listeners

`strata.On` registers a function for one event of one model type, from outside the model. Register listeners at boot, for example in a provider's `Boot` method:

```go group=events
type AppServiceProvider struct{}

func (AppServiceProvider) Register(ctx context.Context, app *foundation.App) error { return nil }

func (AppServiceProvider) Boot(ctx context.Context, app *foundation.App) error {
	strata.On(strata.Created, func(ctx context.Context, p *Post) error {
		log.Info(ctx, "post created", "id", p.ID)
		return nil
	})
	return nil
}
```

The model type comes from the function's parameter. For each event the model's own hook method runs first, then the listeners in the order they were registered. The first error stops the rest.

Each call adds a listener, also when the same code runs again. A test boots the application, and its providers, once per `gtest.NewApp`, so a listener added with `strata.On` in `Boot` runs once more for every test application of the process. For handlers registered at boot, prefer an [observer](#observers), which is registered once.

## Observers

An observer groups the handlers of one model in a type. Each method is named after an event and takes the context and the model:

```go group=events
// PostObserver reacts to changes of posts.
type PostObserver struct{}

func (PostObserver) Created(ctx context.Context, p *Post) error {
	log.Info(ctx, "post created", "id", p.ID)
	return nil
}

func (PostObserver) Updated(ctx context.Context, p *Post) error {
	if strata.IsDirty(p, PostColTitle) {
		log.Info(ctx, "post renamed", "id", p.ID, "title", p.Title)
	}
	return nil
}

func (PostObserver) Deleted(ctx context.Context, p *Post) error {
	log.Info(ctx, "post deleted", "id", p.ID, "forced", strata.IsForceDeleting(ctx))
	return nil
}

func registerObservers() {
	strata.MustObserve[*Post](PostObserver{})
}
```

`strata.Observe[*Post](observer)` registers every event method the observer has, as `strata.On` would. An observer type is registered once per model type: observing the same type again replaces the earlier registration. That matters in tests, where every `gtest.NewApp` boots the providers again. It returns an error when the observer has none for that model type, which catches an observer registered for the wrong model type. A method named after an event but with another signature (no `error` result, no context, another model type) is not an event method: it is skipped without an error, because one observer may serve several model types, each with its own methods. When a handler does not run, check that its signature is exactly `func(ctx context.Context, p *Post) error`. `strata.MustObserve` is `Observe` that panics on an error, for boot code. An observer is an ordinary value, so it can hold the services it needs in fields.

### Generating an observer

```sh
golara make:observer PostObserver --model=Post
```

writes `app/models/post_observer.go` with `Created`, `Updated`, `Deleted`, `Restored` and `ForceDeleted` methods for `*Post`. Observers are generated next to the models, in the same package. Without `--model` (`-m`) the file holds an empty type. Register the observer at boot with `strata.Observe[*Post](PostObserver{})`.

## Muting events

A context from `strata.WithoutEvents(ctx)` fires no model events: neither hook methods nor listeners run for the operations that use it.

```go group=events
quiet := strata.WithoutEvents(ctx)
post := &Post{Title: "Imported", Slug: "imported"}
if err := strata.Save(quiet, post); err != nil {
	return err
}
```

For one operation, the `Quietly` functions do the same: `strata.SaveQuietly`, `UpdateQuietly`, `DeleteQuietly`, `ForceDeleteQuietly`, `RestoreQuietly`, `PushQuietly`, and `IncrementQuietly` and `DecrementQuietly`.

```go group=events
post, err := strata.FindOrFail[*Post](ctx, 1)
if err != nil {
	return err
}
post.Title = "Edited without events"
if err := strata.SaveQuietly(ctx, post); err != nil {
	return err
}
```

Muting follows the context, not the goroutine or the process: other requests are not affected, and a hook that saves another model with its own context decides for itself.

## Events and transactions

Model events fire when the statement runs, not when the transaction commits. A `created` handler inside a transaction therefore sees a row that may still be rolled back. That is right for work in the same database, which is rolled back with it, and wrong for side effects outside it: sending mail, dispatching a job, calling another service.

For those, defer the work with `database.AfterCommit`. The function runs after the outermost transaction in the context commits, and is dropped when it rolls back. With no transaction in the context it runs at once.

```go group=events
// InvoiceObserver tells the customer once the invoice is really stored.
type InvoiceObserver struct{}

func (InvoiceObserver) Created(ctx context.Context, p *Post) error {
	database.AfterCommit(ctx, func(ctx context.Context) {
		log.Info(ctx, "post committed", "id", p.ID)
	})
	return nil
}
```

Laravel's "handle events after commit" switch on an observer does not exist; `database.AfterCommit` is the one way to do it, and it works the same in hooks, listeners and observers.

## Broadcasting

A model with a `BroadcastOn(event string) []string` method broadcasts its `created`, `updated`, `deleted`, `trashed` and `restored` events to the browser. See [Broadcasting](../deeper/broadcasting.md) for the channels, the payload and `strata.WithoutBroadcasting`.

## Testing

Hook methods are part of the model, so a test only has to save a model and look at the result:

```go group=events
func TestSlugIsFilled(t *testing.T) {
	app := gtest.NewApp(t, nil, gtest.RefreshDatabase())

	post := &Post{Title: "Hello World"}
	if err := strata.Save(app.Context(), post); err != nil {
		t.Fatal(err)
	}
	if post.Slug != "hello-world" {
		t.Errorf("slug = %q", post.Slug)
	}
}
```

A real test passes the application's builder instead of `nil`; see [Testing](../testing/getting-started.md).

Listeners and observers are registered per model type for the whole process. A test that registers its own should remove them when it ends with `strata.FlushEventListeners[*Post]()`, which removes listeners and observers and keeps the hook methods. To arrange data without side effects, save with `strata.WithoutEvents(ctx)` or use a factory's [`CreateQuietly`](factories.md#making-and-creating-models).

## Related

- [Strata models](models.md): saving and deleting.
- [Scopes, soft deletes and pruning](scopes.md): the operations behind `trashed`, `restored` and `forceDeleted`.
- [Events](../deeper/events.md): application events and their dispatcher.
- [Broadcasting](../deeper/broadcasting.md): model broadcasting.

Package reference: [database/strata](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata).
