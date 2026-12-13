# Strata models

Strata is Golara's ORM, the port of the source framework's Eloquent. A model is a plain struct; `golara gen models` generates its metadata (table, columns, relations, JSON encoding) as Go code, so queries need no reflection.

## Defining models

`golara make:model Post -mfs` creates a model with a migration, a [factory](factories.md) and a [seeder](../database/seeding.md).

```go gen=models group=models
//golara:model
type User struct {
	strata.IDModel
	Name     string `db:"name" fillable:""`
	Email    string `db:"email" fillable:""`
	Password string `db:"password" hidden:""`
	Posts    []*Post `rel:"hasMany"`
}

//golara:model
type Post struct {
	strata.IDModel        // id, created_at, updated_at
	UserID int64  `db:"user_id"`
	Title  string `db:"title" fillable:""`
	Body   string `db:"body" fillable:""`
	User   *User  `rel:"belongsTo"`
}
```

Run the generator in the models package after changing a model:

```sh
golara gen models ./app/models
```

It writes `zz_generated_models.go` with, for each model, the column-name constants (`PostColTitle`), a `PostCols` value, a `PostRel` value holding the relations, and a `MarshalJSON` method.

- The table is the snake_case plural of the type (`posts`); `//golara:model table=articles` changes it.
- A column is the `db` tag, or the snake_case field name.
- Only fields tagged `fillable:""` are mass assignable; `hidden:""` fields are left out of JSON.
- A one-relation field is a pointer (`User *User`); a many-relation field is a slice of pointers (`Posts []*Post`).
- Other directive options: `softdeletes=deleted_at`, `uuid`, `ulid`, `notimestamps`, `connection=name`, `key=column`, `hidden=a|b`, `appends=a|b`.

## Retrieving models

Model type arguments are pointers: `strata.Query[*Post]`, `strata.Find[*Post]`, `strata.Relation[*User, *Post]`. Queries return `*Post` and `[]*Post`, many-relation fields are `[]*Post`, and factories make `*Post`. Go compiles generic code once for all pointer type arguments but once per struct type argument, so this keeps build time and memory flat as an application gains models. A struct type argument (`strata.Query[Post]`) compiles, but every call returns an error naming the pointer type to use.

```go group=models
func queries(ctx context.Context) error {
	all, err := strata.All[*Post](ctx)
	if err != nil {
		return err
	}

	posts, err := strata.Query[*Post](ctx).
		Where(PostColUserID, 1).
		Latest().
		Limit(10).
		Get(ctx)
	if err != nil {
		return err
	}

	post, found, err := strata.Query[*Post](ctx).Where(PostColTitle, "Hello").First(ctx)
	if err != nil {
		return err
	}

	byID, ok, err := strata.Find[*Post](ctx, 1)      // ok is false when missing
	if err != nil || !ok {
		return err
	}
	_, err = strata.FindOrFail[*Post](ctx, 1)        // a 404 error when missing
	count, _ := strata.Query[*Post](ctx).Count(ctx)

	_, _, _, _, _, _ = all, posts, post, found, byID, count
	return err
}
```

`strata.Query` has methods for the common clauses (`Where`, `OrWhere`, `WhereIn`, `WhereNull`, `WhereHas`, `With`, `OrderBy`, `Limit`, …). The rest of the [query builder](../database/queries.md)'s clauses are values applied with `Apply`, which keeps the chain:

```go group=models
func recent(ctx context.Context) ([]*Post, error) {
	return strata.Query[*Post](ctx).
		Where(PostColUserID, 1).
		Apply(strata.WhereJSONContains("tags", "go"), strata.OrWhereBetween("id", []any{1, 10})).
		Get(ctx)
}
```

They are values rather than methods to keep build times low: Go compiles every method of a generic type for each model.

Returning the error of `FindOrFail` from a handler answers 404, as the source framework's `ModelNotFoundException` does. To read which model and keys were missing, use `errors.As` with a `*strata.NotFoundError`. Large results are processed with `Chunk(ctx, 100, fn)`, or iterated with `Lazy(ctx)` and `Cursor(ctx)`, which yield `(model, error)` pairs.

### Models by name

Tools that only have a model's name, such as the [interactive console](../deeper/tinker.md), look it up with `strata.ModelByName`: the Go type name or the morph alias. `strata.Models()` lists the names. The `ModelInfo` it returns reads the models in their [serialized](serialization.md) form, as JSON, through the model's normal query, so global scopes apply:

```go group=models
func activeCount(ctx context.Context, name string) (int64, error) {
	info, err := strata.ModelByName(name) // strata.ErrNotModel, strata.ErrAmbiguousModel
	if err != nil {
		return 0, err
	}
	return info.Count(ctx, map[string]any{"active": true})
}
```

`Find(ctx, key)` returns one model and `Rows(ctx, where, limit)` a JSON array. Where the type is known, use `strata.Query`: it returns typed models.

## Inserting, updating and deleting

```go group=models
func writes(ctx context.Context) error {
	post := &Post{UserID: 1, Title: "Hello", Body: "First post"}
	if err := strata.Save(ctx, post); err != nil { // INSERT, sets ID and timestamps
		return err
	}

	post.Title = "Hello again"
	if err := strata.Save(ctx, post); err != nil { // UPDATE of the changed columns
		return err
	}

	// Mass assignment: only fillable fields are set.
	if err := strata.Fill(post, map[string]any{"title": "Filled", "user_id": 99}); err != nil {
		return err
	}

	return strata.Delete(ctx, post)
}
```

`strata.Query[*Post](ctx).Create(ctx, attrs)` fills and saves in one call; `strata.Create(ctx, post)` inserts a model you built yourself. `strata.Query[*Post](ctx).Where(...).Update(ctx, values)` and `.Delete(ctx)` change many rows at once.

### Column defaults

An insert writes every column of the model. A Go field always has a value, so a field you did not set is written as its zero value (`""`, `0`, `false`), and the default of the column in the migration does not apply. This differs from the source framework, which inserts only the attributes that were assigned.

To let the database default apply, name the columns once at boot:

```go group=models
func registerDefaults() error {
	// posts.title is t.String("title").Default("Untitled") in the migration.
	return strata.UseDatabaseDefaults[*Post](PostColTitle)
}
```

When an insert finds the zero value in one of these columns, it leaves the column out of the `INSERT`, and reads the stored value back into the model before the `created` event, at the cost of one more query by key. A value you set is written as usual. The zero value itself can then no longer be inserted into such a column through a model; write it with an update, or with `strata.Query[*Post](ctx).Insert`. For a nullable column with a default, a nil pointer counts as the zero value. The bulk helpers such as `FillAndInsert` still write every column.

## Relationships

The generated `PostRel` and `UserRel` values hold the relations:

```go group=models
func relations(ctx context.Context, user *User) error {
	posts, err := UserRel.Posts.Get(ctx, user)            // the user's posts
	if err != nil {
		return err
	}
	_, err = UserRel.Posts.Query(ctx, user).Where(PostColTitle, "Hello").Get(ctx)
	if err != nil {
		return err
	}

	// Eager loading avoids one query per post.
	withAuthors, err := strata.Query[*Post](ctx).With("user").Get(ctx)
	if err != nil {
		return err
	}
	_, _ = posts, withAuthors
	return nil
}
```

Relation kinds: `belongsTo` and `hasOne` (`*Related` fields), `hasMany` and `belongsToMany` (`[]Related`), with options such as `foreignKey=`, `table=` and `withPivot=`. `WithCount("posts")`, `WhereHas` and `Has` work as in the source framework. See [relationships](relationships.md) for every kind, eager loading and pivot tables, and [mutators and casts](casts.md) for field types.

## Events

Models fire `creating`, `created`, `updating`, `updated`, `saving`, `saved`, `deleting` and `deleted` events. Register callbacks with `strata.On` or an observer type with `strata.Observe` ([Model events](events.md) has the full list and the details); `golara make:observer` creates one.

API reference: [`database/strata`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata).
