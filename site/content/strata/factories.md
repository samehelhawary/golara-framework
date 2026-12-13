# Factories

A factory makes models filled with fake data, for tests and for [seeding](../database/seeding.md). You describe a model's default attributes once, then ask for as many models as a test needs and change only the attributes that test cares about. Factories live in the `database/strata/factory` package.

## Defining a factory

A factory is a package-level value built from a definition: a function that returns a new model. The definition receives a `*factory.F`, which generates the fake values.

```go gen=models group=factories
//golara:model
type User struct {
	strata.IDModel
	Name  string  `db:"name"`
	Email string  `db:"email"`
	Admin bool    `db:"admin"`
	Posts []*Post `rel:"hasMany"`
	Roles []*Role `rel:"belongsToMany,withPivot=active"`
}

//golara:model
type Post struct {
	strata.IDModel
	strata.SoftDeletes
	UserID    int64  `db:"user_id"`
	Title     string `db:"title"`
	Status    string `db:"status"`
	Published bool   `db:"published"`
	User      *User  `rel:"belongsTo"`
}

//golara:model
type Role struct {
	strata.IDModel
	Name string `db:"name"`
}

var UserFactory = factory.New(func(f *factory.F) *User {
	return &User{Name: f.Name(), Email: f.Email()}
})

var PostFactory = factory.New(func(f *factory.F) *Post {
	return &Post{Title: f.Sentence(), Status: "draft"}
})

var RoleFactory = factory.New(func(f *factory.F) *Role {
	return &Role{Name: f.JobTitle()}
})
```

The model type is a pointer (`*User`), as everywhere in [Strata](models.md#retrieving-models). In an application the factories are in `database/factories` and name the models through their package: `factory.New(func(f *factory.F) *models.User { ... })`.

## Making and creating models

`Make` builds models without saving them. `Create` builds and saves them, which runs the model's [events](events.md), timestamps and unique IDs as `strata.Save` does. Both return a slice; `MakeOne` and `CreateOne` return one model.

```go group=factories
user, err := UserFactory.CreateOne(ctx)
if err != nil {
	return err
}

users, err := UserFactory.Count(3).Create(ctx) // three saved users
if err != nil {
	return err
}

draft, err := PostFactory.MakeOne(ctx) // not saved
if err != nil {
	return err
}
```

Without `Count`, `Make` and `Create` return one model in the slice. `CreateOne` and `MakeOne` ignore the count.

Factories are immutable: `Count`, `State` and every other builder method return a new factory and leave the original as it was. A package-level factory can therefore be shared by all tests and extended freely.

Other ways to get the result:

| Method | Result |
|---|---|
| `CreateMany(ctx, records...)`, `MakeMany(ctx, records...)` | One model per record, each record a state (see below) |
| `CreateQuietly`, `CreateOneQuietly`, `CreateManyQuietly` | The same as `Create`…, without model events |
| `Insert(ctx)` | All models in one `INSERT` statement, without events, returning only an error |
| `Raw(ctx)`, `RawOne(ctx)` | The models' columns as `map[string]any`, unsaved |
| `Lazy()` | A `func(ctx) ([]T, error)` that creates the models when called |

`Connection("name")` makes the factory read and write on another [database connection](../database/queries.md).

## Fake data

`factory.F` embeds a [gofakeit](https://pkg.go.dev/github.com/brianvoe/gofakeit/v7) `*Faker`, so every generator of that library is a method: `f.Name()`, `f.Email()`, `f.Sentence()`, `f.IntRange(1, 10)`, `f.UUID()`, `f.Date()` and so on. It also carries the position of the model being made:

- `f.Index` is the model's position in the call, from 0, and `f.Count` is how many the call makes;
- `f.Parent` is the parent model when the model is made as a child through `Has` (see below), else nil;
- `f.Context()` is the context given to `Make` or `Create`, for a definition that needs the application or the clock.

The data is random on every run. `factory.Seed(n)` makes every factory call after it reproducible. In tests, `factory.SeedT(t)` picks a seed and logs it when the test fails; set the `GOLARA_FAKER_SEED` environment variable to that value to replay the run. The seed is package-wide, so do not rely on it in parallel tests.

## States

A state changes the models after the definition has run. `State`, `Make`, `Create` and their variants accept states in any of these forms, applied in order:

| Form | Use |
|---|---|
| `func(m T)` | Change the model |
| `func(f *factory.F, m T)` | Change it with fake data or the index |
| `func(f *factory.F, m T) error` | The same, and an error stops the call |
| `map[string]any` | Set columns by name |
| `string` | A state named with `Define` |

```go group=factories
admin, err := UserFactory.CreateOne(ctx, func(u *User) { u.Admin = true })
if err != nil {
	return err
}

named, err := UserFactory.CreateOne(ctx, map[string]any{"name": "Ann Lee"})
if err != nil {
	return err
}

numbered, err := PostFactory.Count(3).
	State(func(f *factory.F, p *Post) { p.Title = fmt.Sprintf("Post %d of %d", f.Index+1, f.Count) }).
	Make(ctx)
if err != nil {
	return err
}
```

A map sets columns without regard to `fillable`. States given to `Make` or `Create` apply after the factory's own. `Set("status", "published")` is a state for one column, and `PrependState` adds a state that runs before the others.

### Named states

Where the source framework adds a state method to the factory class, name the state with `Define` and apply it by name:

```go group=factories
var ArticleFactory = PostFactory.
	Define("published", func(p *Post) { p.Published, p.Status = true, "published" }).
	Define("archived", map[string]any{"status": "archived"})

func publishedPosts(ctx context.Context) ([]*Post, error) {
	return ArticleFactory.Count(5).State("published").Create(ctx)
}
```

### Trashed models

For a model that [soft deletes](scopes.md#soft-deletes), `Trashed()` sets the soft-delete column to a day before now, or to the time you pass:

```go group=factories
trashed, err := PostFactory.Trashed().CreateOne(ctx)
if err != nil {
	return err
}
```

## Sequences

A sequence cycles through states, one per model. Its steps take the same forms as states, plus `func(s factory.Seq, m T)`, where `s.Index` counts the models the sequence has been applied to and `s.Count` is the number of steps.

```go group=factories
// Alternates: draft, published, draft, published.
posts, err := PostFactory.Count(4).
	Sequence(map[string]any{"status": "draft"}, map[string]any{"status": "published"}).
	Create(ctx)
if err != nil {
	return err
}

// One model per step: the count is set to the number of steps.
roles, err := RoleFactory.
	ForEachSequence(map[string]any{"name": "admin"}, map[string]any{"name": "editor"}).
	Create(ctx)
if err != nil {
	return err
}

titled, err := PostFactory.Count(3).
	Sequence(func(s factory.Seq, p *Post) { p.Title = fmt.Sprintf("Post %d", s.Index+1) }).
	Make(ctx)
if err != nil {
	return err
}
```

`CrossJoinSequence([]any{a, b}, []any{x, y})` cycles through every combination of one step from each group: a+x, a+y, b+x, b+y.

The position of a sequence belongs to the factory `Sequence` returns, and is shared by every call on that factory and on the factories built from it. Build the sequence where you use it when each call should start from the first step.

## Relationships

Factory relationships take the [relation values](relationships.md) `golara gen models` generates (`UserRel.Posts`, `PostRel.User`), so the compiler checks that the related factory makes the right model.

### Children

`Has` creates related models after each model is saved. `factory.Children` is for `hasOne`, `hasMany`, `morphOne` and `morphMany` relations, and sets the foreign key of each child:

```go group=factories
// One user with three posts.
author, err := UserFactory.
	Has(factory.Children(UserRel.Posts, PostFactory.Count(3))).
	CreateOne(ctx)
if err != nil {
	return err
}
```

A child's definition or state can read its parent from `f.Parent`:

```go group=factories
var OwnPostFactory = PostFactory.State(func(f *factory.F, p *Post) {
	if u, ok := f.Parent.(*User); ok {
		p.Title = u.Name + "'s post"
	}
})
```

### Parents

`For` sets a `belongsTo` parent before each model is saved. Given a factory, `factory.Parent` creates one parent per call, shared by every model the call makes; given a model, it uses that model.

```go group=factories
// Three posts of one new user.
byNewUser, err := PostFactory.Count(3).
	For(factory.Parent(PostRel.User, UserFactory.State(map[string]any{"name": "Ann Lee"}))).
	Create(ctx)
if err != nil {
	return err
}

// Three posts of an existing user.
author, err := UserFactory.CreateOne(ctx)
if err != nil {
	return err
}
byAuthor, err := PostFactory.Count(3).For(factory.Parent(PostRel.User, author)).Create(ctx)
if err != nil {
	return err
}
```

`Make` also creates the parents, since the unsaved models need their keys. For a `morphTo` relation use `factory.MorphParent(CommentRel.Commentable, PostFactory)`; the parent model must have a morph alias.

### Many to many

`factory.Attached` attaches models through a `belongsToMany`, `morphToMany` or `morphedByMany` relation. Its source is a factory, whose models are created for each parent, or existing models (one model or a slice). An optional last argument gives the pivot columns.

```go group=factories
member, err := UserFactory.
	Has(factory.Attached(UserRel.Roles, RoleFactory.Count(2), map[string]any{"active": true})).
	CreateOne(ctx)
if err != nil {
	return err
}

// Attach roles that already exist.
roles, err := RoleFactory.Count(2).Create(ctx)
if err != nil {
	return err
}
editor, err := UserFactory.Has(factory.Attached(UserRel.Roles, roles)).CreateOne(ctx)
if err != nil {
	return err
}
```

The pivot argument may also be a `func(p P) map[string]any`, called with each parent, or a `[]map[string]any` cycled per attachment.

### Recycling models

`Recycle` gives a factory existing models to use wherever it, or a factory it uses, would create a parent of that type. This keeps a deep graph attached to one parent instead of creating a new one at each level:

```go group=factories
author, err := UserFactory.CreateOne(ctx)
if err != nil {
	return err
}
shared, err := PostFactory.Count(5).
	Recycle(author).
	For(factory.Parent(PostRel.User, UserFactory)).
	Create(ctx)
if err != nil {
	return err
}
```

## Callbacks

`AfterMaking` runs on every model after it is made; `Create` runs it before saving. `AfterCreating` runs after the model and its children are saved. Both take a `func(ctx context.Context, m T) error`, and an error stops the call, which returns it.

```go group=factories
var AuditedUserFactory = UserFactory.
	AfterMaking(func(ctx context.Context, u *User) error {
		u.Email = strings.ToLower(u.Email)
		return nil
	}).
	AfterCreating(func(ctx context.Context, u *User) error {
		log.Info(ctx, "user created", "id", u.ID)
		return nil
	})
```

In an `AfterCreating` callback of a model created through `Has`, `factory.ParentOf(ctx)` returns the parent model. `WithoutAfterMaking()` and `WithoutAfterCreating()` return a factory without the callbacks.

## Generating factories

```sh
golara make:factory PostFactory
golara make:factory PostFactory --model=Post
```

writes `database/factories/post_factory.go` with a `PostFactory` for `models.Post`. The model defaults to the factory's name without `Factory`; `--model` (`-m`) names another. `golara make:model Post -f` creates the model and its factory together.

## Testing

Factories are the usual way to arrange a test's data. With `gtest.RefreshDatabase()` each test runs in a transaction that is rolled back, so the models it creates do not leak into the next test.

```go group=factories
func TestAuthorHasPosts(t *testing.T) {
	app := gtest.NewApp(t, nil, gtest.RefreshDatabase())
	factory.SeedT(t)

	user, err := UserFactory.
		Has(factory.Children(UserRel.Posts, PostFactory.Count(2))).
		CreateOne(app.Context())
	if err != nil {
		t.Fatal(err)
	}

	gtest.AssertModelExists(app, user)
	app.AssertDatabaseCount("posts", 2)
}
```

A real test passes the application's builder (`bootstrap.App`) instead of `nil`; see [Testing](../testing/getting-started.md).

## Related

- [Seeding](../database/seeding.md): filling a database with factories.
- [Strata models](models.md) and [relationships](relationships.md).
- [Model events](events.md): what `Create` fires and `CreateQuietly` does not.

Package reference: [database/strata/factory](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata/factory).
