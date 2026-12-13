# API resources

A resource is the layer between a model and the JSON an API returns. A model's own [serialization](serialization.md) follows its columns; a resource lets the response have its own shape: other key names, values computed per request, fields shown only to some users, relations included only when they were loaded. Resources live in the `http/resource` package.

## Defining a resource

A resource is a package-level value built from a function that turns one model into a `resource.Map`, the list of the fields to write:

```go gen=models group=resources
//golara:model
type User struct {
	strata.IDModel
	Name  string  `db:"name"`
	Email string  `db:"email"`
	Posts []*Post `rel:"hasMany"`
}

//golara:model
type Post struct {
	strata.IDModel
	UserID   int64      `db:"user_id"`
	Title    string     `db:"title"`
	Body     string     `db:"body"`
	Draft    bool       `db:"draft"`
	User     *User      `rel:"belongsTo"`
	Comments []*Comment `rel:"hasMany"`
}

//golara:model
type Comment struct {
	strata.IDModel
	PostID int64  `db:"post_id"`
	Body   string `db:"body"`
}

var UserResource = resource.Of(func(c *http.Ctx, u *User) resource.Map {
	return resource.Map{
		{"id", u.ID},
		{"name", u.Name},
	}
})

func showUser(c *http.Ctx) error {
	user, err := strata.FindOrFail[*User](c, c.Param("id"))
	if err != nil {
		return err
	}
	return UserResource.Make(user).Respond(c)
}
```

The handler answers `{"data":{"id":1,"name":"Ann Lee"}}`. `Make` returns the resource for one model and `Respond` writes it as the JSON response.

A `resource.Map` keeps its fields in the order written. Each field is a key and a value; the value can be anything that encodes to JSON, another `resource.Map` for a nested object, or another resource. The function receives the request, so a value may depend on the user, the query string or a route parameter.

`resource.Of[*User](nil)`, with no function, writes each model as its own serialization. It is what the generator creates, and it is useful for adding the resource envelope and pagination to models as they are.

`Respond` answers with status 200, or 201 when the model was created in this request. `Status(code)` and `Header(key, value)` on the value `Make` returns change the response:

```go group=resources
func storeUser(c *http.Ctx) error {
	user := &User{Name: "Ann Lee", Email: "ann@example.com"}
	if err := strata.Save(c, user); err != nil {
		return err
	}
	// 201 Created, since the user was just inserted.
	return UserResource.Make(user).Header("X-Resource", "user").Respond(c)
}
```

## Collections

`Collection` transforms a slice of models with the same resource:

```go group=resources
func listUsers(c *http.Ctx) error {
	users, err := strata.All[*User](c)
	if err != nil {
		return err
	}
	return UserResource.Collection(users).Respond(c) // {"data":[{...},{...}]}
}
```

When the collection needs fields of its own next to the list, define a collection resource with `resource.CollectionOf`. Its function receives the transformed items and the models, and returns the whole output:

```go group=resources
var UserCollection = resource.CollectionOf(UserResource, func(c *http.Ctx, data []any, users []*User) resource.Map {
	return resource.Map{
		{"data", data},
		{"count", len(users)},
	}
})

func listUsersWithCount(c *http.Ctx) error {
	users, err := strata.All[*User](c)
	if err != nil {
		return err
	}
	return UserCollection.Make(users).Respond(c) // {"data":[...],"count":2}
}
```

## Pagination

`Paginate` takes a page from any of Strata's paginators (`Paginate`, `SimplePaginate`, `CursorPaginate`) and adds the page's links and counters to the response:

```go group=resources
func pagedUsers(c *http.Ctx) error {
	page, err := strata.Query[*User](c).OrderBy(UserColName).Paginate(c, 15, 0)
	if err != nil {
		return err
	}
	return UserResource.Paginate(page).Respond(c)
}
```

```json
{
  "data": [{"id": 1, "name": "Ann Lee"}],
  "links": {
    "first": "http://localhost/users?page=1",
    "last": "http://localhost/users?page=4",
    "prev": null,
    "next": "http://localhost/users?page=2"
  },
  "meta": {
    "current_page": 1,
    "from": 1,
    "last_page": 4,
    "links": [{"url": null, "label": "&laquo; Previous", "active": false}],
    "path": "http://localhost/users",
    "per_page": 15,
    "to": 15,
    "total": 50
  }
}
```

`links` holds the first, last, previous and next URLs, and `meta` the paginator's other fields (its own `links` entry is the list of page links), which differ by paginator type; see [Pagination](../database/pagination.md). On the value `Paginate` returns, `PreserveQuery()` keeps the request's query string in the links and `WithQuery(params...)` adds parameters to them.

To change the links and meta, give the resource a `PaginationInformation` function. It receives the paginator's fields and the default `links` and `meta`, and returns the fields to write instead:

```go group=resources
var CompactUserResource = resource.Of[*User](nil).
	PaginationInformation(func(c *http.Ctx, paginated, def resource.Map) resource.Map {
		return resource.Map{{"links", def[0][1]}}
	})
```

## Wrapping

Responses are wrapped in a `data` key, so that links, meta and other top-level fields have a place. The wrapper is left out when the output already has a `data` key of its own, as `UserCollection` above does. Resources nested in another resource are never wrapped.

| Call | Effect |
|---|---|
| `resource.Wrap("user")` | Use another key for every resource |
| `resource.WithoutWrapping()` | Do not wrap, for every resource that sets no key itself |
| `resource.ForceWrap(true)` | Wrap even when the output already has the key |
| `UserResource.Wrap("user")`, `.WithoutWrapping()`, `.ForceWrap(true)` | The same for one resource or collection resource |

Call the package functions once at boot, and the methods where the resource is declared:

```go group=resources
var ProfileResource = resource.Of(func(c *http.Ctx, u *User) resource.Map {
	return resource.Map{{"name", u.Name}}
}).WithoutWrapping() // {"name":"Ann Lee"}
```

A response with pagination information or other top-level fields is wrapped even when wrapping is off, since the list needs a key next to them.

## Conditional attributes

The conditional helpers return `resource.Missing` when their condition fails, and a field with that value is left out of the output, key included.

```go group=resources
var AccountResource = resource.Of(func(c *http.Ctx, u *User) resource.Map {
	self := c.Param("id") == fmt.Sprint(u.ID)
	return resource.Map{
		{"id", u.ID},
		{"name", u.Name},
		// Only when the condition holds.
		{"email", resource.When(self, u.Email)},
		// A function is called only when the value is used.
		{"posts_total", resource.When(self, func() any { return len(u.Posts) })},
		// Several fields under one condition.
		resource.MergeWhen(self, resource.Map{
			{"created_at", u.CreatedAt},
			{"updated_at", u.UpdatedAt},
		}),
	}
})
```

| Helper | Value |
|---|---|
| `When(cond, v, def...)`, `Unless(cond, v, def...)` | `v` when the condition holds (or fails, for `Unless`), else the default, else left out |
| `WhenNotNull(v, def...)`, `WhenNull(v, def...)` | `v` when it is not nil (or is nil) |
| `Transform(v, fn, def...)` | `fn(v)` when `v` is filled: not nil, not blank, not empty |
| `MergeWhen(cond, m, def...)`, `MergeUnless(cond, m, def...)` | The fields of a `Map` merged into the enclosing one |
| `Merge(m)` | The fields of a `Map`, or the output of another resource, merged in |
| `Attributes(&model, keys...)` | The named keys of the model's own serialization, merged in |

A typed nil pointer is not nil to `WhenNotNull`, by Go's interface rules: pass it through a condition instead, `resource.When(p != nil, p)`.

## Conditional relationships

A resource should not trigger queries of its own. `WhenLoaded` includes a relation only when the handler loaded it, so one resource serves both the list that does not need the relation and the detail page that does:

```go group=resources
var CommentResource = resource.Of(func(c *http.Ctx, m *Comment) resource.Map {
	return resource.Map{{"id", m.ID}, {"body", m.Body}}
})

var PostResource = resource.Of(func(c *http.Ctx, p *Post) resource.Map {
	return resource.Map{
		{"id", p.ID},
		{"title", p.Title},
		{"author", resource.WhenLoadedRel(p, PostRel.User, func() any { return UserResource.Make(p.User) })},
		{"comments", resource.WhenLoaded(p, "comments", func() any { return CommentResource.Collection(p.Comments) })},
		{"comments_count", resource.WhenCounted(p, "comments", nil)},
	}
})

func showPost(c *http.Ctx) error {
	post, err := strata.Query[*Post](c).With("user", "comments").WithCount("comments").FindOrFail(c, c.Param("id"))
	if err != nil {
		return err
	}
	return PostResource.Make(post).Respond(c)
}
```

Nested resources and collections are written without their own wrapper: `"author":{"id":1,"name":"Ann Lee"}`.

- `WhenLoaded(model, "relation", value)` takes the relation's name. Pass the value as a `func() any` so it is built only when the relation is loaded.
- `WhenLoadedRel(model, PostRel.User, value)` takes the typed relation. For a one-relation that is loaded but holds no model it writes `null` without calling the function, where `WhenLoaded` would call it. Prefer it for `belongsTo` and `hasOne`.
- `WhenCounted(model, "comments", nil)` writes the count loaded by `WithCount`; a `func(any) any` instead of `nil` receives the count. `WhenAggregated(model, "comments", "id", "max", nil)` does the same for `WithSum`, `WithAvg`, `WithMin` and `WithMax`, and `WhenExistsLoaded(model, "comments", nil)` for `WithExists`.
- `WhenPivotLoaded(model, value)` writes a value when the model was loaded through a many-to-many relation and carries its pivot row; a `func(map[string]any) any` receives the row.

## Top-level fields

`With` adds fields next to `data` on every response of a resource; `Additional` adds them to one response. `WithResponse` runs before a response is written, to set headers.

```go group=resources
var VersionedPostResource = resource.Of[*Post](nil).
	With(func(c *http.Ctx) resource.Map {
		return resource.Map{{"meta", resource.Map{{"api", "v2"}}}}
	}).
	WithResponse(func(c *http.Ctx) {
		c.SetHeader("X-API-Version", "2")
	})

func latestPost(c *http.Ctx) error {
	post, err := strata.Query[*Post](c).Latest().FirstOrFail(c)
	if err != nil {
		return err
	}
	return VersionedPostResource.Make(post).
		Additional(resource.Map{{"meta", resource.Map{{"cached", false}}}}).
		Respond(c) // {"data":{...},"meta":{"api":"v2","cached":false}}
}
```

The configuration methods (`Wrap`, `With`, `WithResponse`, `PaginationInformation`) change the resource itself and return it. Call them where the resource is declared, not in handlers.

To use a resource outside a response, `JSON(c)` returns the body `Respond` would write, and `json.Marshal` of a resource value gives its output without the wrapper.

## JSON:API resources

`resource.JSONAPI` defines a resource that writes [JSON:API](https://jsonapi.org) documents: resource objects with `id`, `type`, `attributes` and `relationships`, related objects in `included`, and the `application/vnd.api+json` content type. Relationships are declared with the model's relation values, so what a request includes is loaded with one query per relation.

```go group=resources
var AuthorAPI = resource.JSONAPI[*User](nil).AttributeNames("name")

var PostAPI = resource.JSONAPI(func(c *http.Ctx, p *Post) resource.Map {
	return resource.Map{{"title", p.Title}, {"body", p.Body}}
})

func init() {
	PostAPI.Relationships(
		resource.Rel(PostRel.User, AuthorAPI),
		resource.Rel(PostRel.Comments),
	)
}

func apiPosts(c *http.Ctx) error {
	page, err := strata.Query[*Post](c).Paginate(c, 15, 0)
	if err != nil {
		return err
	}
	return PostAPI.Paginate(page).Respond(c)
}
```

- The request chooses the fields and the relationships: `?fields[posts]=title` cuts the attributes to a sparse fieldset, and `?include=user,comments` adds those relationships and their resource objects.
- The `type` is the model's morph alias, or its snake-case plural name (`posts`); `Type("articles")` sets another. The `id` is the model's key unless `ID(fn)` computes it. `Links(fn)` and `Meta(fn)` add those members to each resource object.
- `resource.Rel(PostRel.Comments)` without a resource uses the one registered for the related model with `resource.UseJSONAPIResource`, or a default that writes the model's serialized attributes. `RelOne` and `RelMany` declare a relationship from a function instead of a relation.
- Declare relationships in an `init` function when resources refer to each other, so their package variables do not depend on one another.
- `resource.ConfigureJSONAPI(resource.JSONAPIInfo{Version: "1.1"})` adds the top-level `jsonapi` member to every response.

### Relationship depth

An include path can nest: `?include=comments.user.posts`. Each level may load more rows, so the depth a request can ask for is limited. The default is 5 levels; deeper parts of a path are ignored. The first level is always honoured, even with a limit of 0. Set the limit once at boot:

```go
resource.SetMaxRelationshipDepth(2) // include=a.b is honoured, a.b.c is cut to a.b
```

The limit is global and applies to JSON:API resources only: in a plain resource you decide what is nested when you write the function.

## Generating resources

```sh
golara make:resource UserResource
golara make:resource UserCollection
golara make:resource PostResource --json-api
```

writes `app/http/resources/user_resource.go` with `var UserResource = resource.Of[any](nil)`: replace `any` with the model type and `nil` with the function. A name ending in `Collection`, or `--collection` (`-c`), creates a collection resource; `--json-api` (`-j`) creates a JSON:API resource. `--force` (`-f`) overwrites an existing file.

## Testing

Test a resource through the route that returns it, with the [HTTP test](../testing/http.md) assertions:

```go group=resources
func TestShowUser(t *testing.T) {
	app := gtest.NewApp(t, nil, gtest.RefreshDatabase())

	user := &User{Name: "Ann Lee", Email: "ann@example.com"}
	if err := strata.Save(app.Context(), user); err != nil {
		t.Fatal(err)
	}

	app.Get(fmt.Sprintf("/users/%d", user.ID)).
		AssertOk().
		AssertJSONPath("data.name", "Ann Lee").
		AssertJSONStructure([]any{"data"})
}
```

A real test passes the application's builder instead of `nil`; see [Testing](../testing/getting-started.md). The package settings (`Wrap`, `ForceWrap`, `SetMaxRelationshipDepth`, `ConfigureJSONAPI`) are global: a test that changes one should call `resource.FlushState()` when it ends to restore the defaults.

## Related

- [Serialization](serialization.md): the model's own JSON, which a resource with no function writes.
- [Relationships](relationships.md): eager loading and counts, which the conditional helpers look for.
- [Pagination](../database/pagination.md): the paginators and their fields.
- [Responses](../basics/responses.md): the other ways a handler answers.

Package reference: [http/resource](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http/resource).
