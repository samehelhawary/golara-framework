# Relationships

A relation is a field with a `rel` tag. `golara gen models` turns each one into a typed `strata.Relation` value: `UserRel.Posts`, `PostRel.User`. You query, load and write related models through these values.

## Defining relations

```go gen=models group=rels
//golara:model
type User struct {
	strata.IDModel
	Name    string   `db:"name"`
	Profile *Profile `rel:"hasOne"`
	Posts   []*Post   `rel:"hasMany"`
	Roles   []*Role   `rel:"belongsToMany,withPivot=expires_at,timestamps"`
	Latest  *Post    `rel:"hasOne,latestOfMany"`
}

//golara:model
type Profile struct {
	strata.IDModel
	UserID int64  `db:"user_id"`
	Bio    string `db:"bio"`
}

//golara:model
type Post struct {
	strata.IDModel
	UserID   int64     `db:"user_id"`
	Title    string    `db:"title"`
	User     *User     `rel:"belongsTo,touch"`
	Comments []*Comment `rel:"hasMany"`
}

//golara:model
type Comment struct {
	strata.IDModel
	PostID int64  `db:"post_id"`
	Body   string `db:"body"`
}

//golara:model
type Role struct {
	strata.IDModel
	Name string `db:"name"`
}
```

The tag is the relation kind, then options separated by commas:

| Kind | Field | Default keys |
|---|---|---|
| `belongsTo` | `*Related` | `user_id` on this model, `id` on the related one |
| `hasOne`, `hasMany` | `*Related`, `[]Related` | `user_id` on the related model |
| `belongsToMany` | `[]Related` | the pivot table `role_user`, with `user_id` and `role_id` |
| `hasOneThrough`, `hasManyThrough` | `*Related`, `[]Related` | needs `through=Model` |
| `morphOne`, `morphMany`, `morphToMany`, `morphedByMany` | `*Related`, `[]Related` | needs `name=commentable` |
| `morphTo` | `*strata.Morph` | `<field>_type` and `<field>_id` |

To change the keys, use `foreignKey=`, `localKey=`, `ownerKey=`, `table=`, `foreignPivotKey=`, `relatedPivotKey=`, `firstKey=` and `secondKey=`. Other options:

- `withPivot=a|b` loads extra pivot columns, and `timestamps` maintains the pivot's `created_at` and `updated_at`.
- `as=membership` renames the pivot in JSON.
- `touch` updates the parent's `updated_at` when this model is saved.
- `withDefault` loads an empty model instead of nil.
- `latestOfMany`, `oldestOfMany` and `ofMany=price:max` pick one model of a has-many.
- `chaperone` links loaded children back to their parent.

The relation name, used in strings such as `With("posts.comments")`, is the field name with a lower-case first letter.

## Querying relations

```go group=rels
func reading(ctx context.Context, user *User) error {
	posts, err := UserRel.Posts.Get(ctx, user)
	if err != nil {
		return err
	}
	recent, err := UserRel.Posts.Query(ctx, user).Latest().Limit(5).Get(ctx)
	if err != nil {
		return err
	}
	profile, found, err := UserRel.Profile.First(ctx, user)
	if err != nil {
		return err
	}
	_, _, _, _ = posts, recent, profile, found
	return nil
}
```

A `belongsTo` relation whose foreign key is null runs no query: `First` and `Get` return nothing, and eager loading binds only the keys that are not null.

## Eager loading

Loading the relation of every model separately runs one query per model. `With` loads a relation for all of them in one query:

```go group=rels
func eager(ctx context.Context) error {
	posts, err := strata.Query[*Post](ctx).With(PostRel.User, "comments").Get(ctx)
	if err != nil {
		return err
	}
	for _, p := range posts {
		_ = p.User.Name // loaded, no query
	}

	// Nested relations and constraints.
	users, err := strata.Query[*User](ctx).With(
		UserRel.Posts.Constrain(func(q *strata.Q[*Post]) { q.Where(PostColTitle, "like", "%Go%") }).
			With(PostRel.Comments),
	).Get(ctx)
	if err != nil {
		return err
	}

	// After the fact, on models already loaded.
	if err := strata.LoadMany(ctx, users, "profile"); err != nil {
		return err
	}
	return strata.LoadMissing(ctx, users[0], UserRel.Roles)
}
```

`strata.PreventLazyLoading` makes it an error to read a relation that was not loaded, which catches N+1 queries in development.

## Relation existence and counts

```go group=rels
func existence(ctx context.Context) error {
	withPosts, err := strata.Query[*User](ctx).Has(UserRel.Posts).Get(ctx)
	if err != nil {
		return err
	}
	commented, err := strata.Query[*Post](ctx).
		WhereHas(PostRel.Comments, func(q *strata.Q[*Comment]) { q.Where(CommentColBody, "like", "%thanks%") }).
		Get(ctx)
	if err != nil {
		return err
	}

	users, err := strata.Query[*User](ctx).WithCount("posts").Get(ctx)
	if err != nil {
		return err
	}
	n, _ := strata.AggregateInt(users[0], "posts_count")

	_, _, _ = withPosts, commented, n
	return nil
}
```

`DoesntHave`, `WhereDoesntHave`, `HasCount`, `WithSum`, `WithAvg`, `WithMax`, `WithMin` and `WithExists` work the same way. `LoadCount` and the other `Load*` functions add aggregates to models already loaded.

## Inserting and updating related models

```go group=rels
func writing(ctx context.Context, user *User, post *Post) error {
	// hasMany: the foreign key is set for you.
	if _, err := UserRel.Posts.Create(ctx, user, map[string]any{"title": "Hello"}); err != nil {
		return err
	}
	if err := UserRel.Posts.Save(ctx, user, &Post{Title: "Second"}); err != nil {
		return err
	}

	// belongsTo: set the owner, then save.
	if err := PostRel.User.Associate(post, user); err != nil {
		return err
	}
	if err := strata.Save(ctx, post); err != nil {
		return err
	}

	// belongsToMany: attach, detach and sync pivot rows.
	if err := UserRel.Roles.Attach(ctx, user, []int64{1, 2}, map[string]any{"expires_at": nil}); err != nil {
		return err
	}
	changes, err := UserRel.Roles.Sync(ctx, user, []int64{2, 3})
	if err != nil {
		return err
	}
	_ = changes.Attached // [3]; changes.Detached is [1]
	_, err = UserRel.Roles.Detach(ctx, user, 3)
	return err
}
```

Less common operations are package functions that take the relation, such as `strata.RelToggle(ctx, UserRel.Roles, user, ids)`, `strata.RelSyncWithoutDetaching`, `strata.RelUpdateExistingPivot`, `strata.RelCreateMany` and `strata.RelFirstOrCreate`. They are functions rather than methods to keep build times low: Go compiles every method of a generic type for each model, but a function only where it is called. `strata.PivotOf(&role)` returns the pivot columns of a model loaded through a `belongsToMany`.

## Polymorphic relations

A polymorphic relation stores the parent's type in a column. Strata always stores a registered alias, never a Go type name, so register one for each model at boot:

```go gen=models group=morph
//golara:model
type Photo struct {
	strata.IDModel
	Path     string  `db:"path"`
	Comments []*Note  `rel:"morphMany,name=notable"`
}

//golara:model
type Video struct {
	strata.IDModel
	URL   string `db:"url"`
	Notes []*Note `rel:"morphMany,name=notable"`
}

//golara:model
type Note struct {
	strata.IDModel
	NotableType string        `db:"notable_type"`
	NotableID   int64         `db:"notable_id"`
	Body        string        `db:"body"`
	Notable     *strata.Morph `rel:"morphTo"`
}

func registerMorphs() {
	strata.MorphAlias[*Photo]("photo")
	strata.MorphAlias[*Video]("video")
}

func parentOf(ctx context.Context, n *Note) error {
	if err := strata.Load(ctx, n, NoteRel.Notable); err != nil {
		return err
	}
	if photo, ok := strata.As[*Photo](n.Notable); ok {
		_ = photo.Path
	}
	return nil
}
```

To eager load a `morphTo` relation with different nested loads, constraints or counts per type, pass `strata.RelMorph` a `strata.MorphTypes`, keyed by alias:

```go group=morph
func notesWithParents(ctx context.Context) ([]*Note, error) {
	return strata.Query[*Note](ctx).With(strata.RelMorph(NoteRel.Notable, strata.MorphTypes{
		With:      map[string][]any{"video": {"notes"}},
		Constrain: map[string]any{"photo": func(q *strata.Q[*Photo]) { q.Where("path", "like", "%.jpg") }},
		Count:     map[string][]any{"photo": {"comments"}},
	})).Get(ctx)
}
```
