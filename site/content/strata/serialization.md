# Serialization

Serialization turns a model into JSON, or into a map, for an API response or a message. `golara gen models` gives each model a `MarshalJSON` method that encodes it as the source framework's `toJson` does: column names as keys, relations that were loaded, and dates in ISO 8601. Because it is the standard `json.Marshaler` method, everything that encodes JSON uses it: `c.JSON`, `json.Marshal`, a slice of models, or a struct that holds one.

This page covers what is written by default and how to change it per model and per call. When a response needs a shape of its own, use an [API resource](resources.md) instead.

## Serializing models

```go gen=models group=ser
//golara:model hidden=updated_at appends=full_name
type Author struct {
	strata.IDModel
	First    string  `db:"first"`
	Last     string  `db:"last"`
	Password string  `db:"password" hidden:""`
	Books    []*Book `rel:"hasMany"`
}

// FullName is added to the JSON as full_name.
func (a Author) FullName() string { return a.First + " " + a.Last }

//golara:model
type Book struct {
	strata.IDModel
	AuthorID  int64       `db:"author_id"`
	Title     string      `db:"title"`
	Published strata.Date `db:"published" format:"2006-01-02"`
	Author    *Author     `rel:"belongsTo"`
}

func show(c *http.Ctx) error {
	a, err := strata.FindOrFail[*Author](c, c.Param("id"))
	if err != nil {
		return err
	}
	return c.JSON(200, a) // {"id":1,"created_at":"...","first":"Ann","last":"Lee","full_name":"Ann Lee"}
}
```

A slice of models encodes as an array:

```go group=ser
func index(c *http.Ctx) error {
	authors, err := strata.All[*Author](c)
	if err != nil {
		return err
	}
	return c.JSON(200, authors) // [{"id":1,...},{"id":2,...}]
}
```

### What is written, and in what order

The keys of the object are written in a fixed order:

1. the columns, in the order of the struct's fields, under their column names. The fields of the embedded `strata.IDModel` come first: `id`, `created_at`, `updated_at`;
2. aggregates the model has no field for, such as the `books_count` that `WithCount("books")` selects;
3. the appended values (`appends=`);
4. for a model loaded through a many-to-many relation, the pivot row under `pivot`; then the loaded relations.

A `nil` pointer field is written as `null`. So is a zero `time.Time`, as a NULL column would be: a model that was never saved has `"created_at":null`.

### Serializing to a map

`strata.ToMap` returns the same keys in the same order as an ordered map (`*omap.Map[string, any]`), the source framework's `toArray`. Times are already formatted strings, pointers to basic values are dereferenced, and a loaded relation is a map or a slice of maps. Use it to add or remove keys in code before encoding:

```go group=ser
func showWithLinks(c *http.Ctx) error {
	a, err := strata.FindOrFail[*Author](c, c.Param("id"))
	if err != nil {
		return err
	}
	m, err := strata.ToMap(a)
	if err != nil {
		return err
	}
	m.Set("url", "/authors/"+c.Param("id"))
	return c.JSON(200, m)
}
```

`strata.ToMapMany` does the same for a slice. `strata.MarshalJSON(model)` is what the generated method calls, and `strata.MarshalJSONMany(models)` encodes a slice into one buffer: the same output as `json.Marshal(models)`, a little faster for large lists.

## Hiding attributes

Some columns must never leave the server: password hashes, tokens, internal flags. Mark them hidden and they are left out of the JSON and of `ToMap`:

- `hidden:""` on a field hides its column.
- `hidden=a|b` in the `//golara:model` directive hides keys by name. It is for keys without a field of their own, such as the `updated_at` of the embedded `IDModel`, and it also takes relation names, append names and `pivot`.

The opposite is an allow list: with `visible:""` on fields, or `visible=a|b` in the directive, only those keys are shown.

```go gen=models group=ser
//golara:model visible=id
type Card struct {
	strata.IDModel
	Holder string `db:"holder" visible:""`
	Number string `db:"number"`
}

// A Card encodes as {"id":1,"holder":"Ann Lee"}.
```

A field cannot be tagged both `hidden` and `visible`; the generator refuses it. A key that is both in the visible list and the hidden list is hidden.

Hiding affects only serialization. The field is still read from the database and usable in Go code.

### Changing visibility for one model

The lists above apply to every instance. These functions change one model, for one response, without touching the others:

| Function | Effect |
|---|---|
| `strata.MakeHidden(m, keys...)` | Hide more keys |
| `strata.MakeVisible(m, keys...)` | Show keys that are hidden |
| `strata.SetHidden(m, keys...)` | Replace the hidden keys |
| `strata.SetVisible(m, keys...)` | Replace the visible keys; none shows every key that is not hidden |
| `strata.MergeHidden`, `strata.MergeVisible` | Add to the hidden or visible keys |
| `strata.MakeHiddenIf(cond, m, keys...)`, `strata.MakeVisibleIf` | The same, only when `cond` is true |

```go group=ser
func showForAdmin(c *http.Ctx) error {
	a, err := strata.FindOrFail[*Author](c, c.Param("id"))
	if err != nil {
		return err
	}
	// Staff see when the row last changed; nobody needs the first name twice.
	if err := strata.MakeVisible(a, "updated_at"); err != nil {
		return err
	}
	if err := strata.MakeHidden(a, "first", "last"); err != nil {
		return err
	}
	return c.JSON(200, a)
}
```

A key is a column name, an aggregate or append name, `pivot`, or the snake_case name of a relation. `strata.Hidden(m)` and `strata.Visible(m)` return the lists in effect for a model.

For a slice, `strata.MakeHiddenMany`, `strata.MakeVisibleMany`, `strata.SetHiddenMany` and `strata.SetVisibleMany` apply the change to every model:

```go group=ser
func publicIndex(c *http.Ctx) error {
	authors, err := strata.All[*Author](c)
	if err != nil {
		return err
	}
	if err := strata.MakeHiddenMany(authors, "created_at"); err != nil {
		return err
	}
	return c.JSON(200, authors)
}
```

## Appending values

An appended value is a key that is computed by a method instead of read from a column. Name it in `appends=` and write the method: the key `full_name` calls `FullName()`, which takes no argument and returns one value. The generator fails when the method does not exist. Appended keys come after the columns.

`appends=` is the list of what a model can append, and all of it is appended by default. Per model, `strata.SetAppends` replaces the list and `strata.AddAppends` adds to it; `strata.SetAppends(m)` with no names turns appends off for that model. Both accept only names listed in `appends=`, because Go cannot call a method by name at run time, and return an error for any other. `strata.Appends(m)` returns the current list and `strata.AddAppendsMany` applies to a slice.

```go group=ser
func compact(c *http.Ctx) error {
	a, err := strata.FindOrFail[*Author](c, c.Param("id"))
	if err != nil {
		return err
	}
	if err := strata.SetAppends(a); err != nil { // no full_name in this response
		return err
	}
	return c.JSON(200, a)
}
```

A value that needs the request, or a query, does not belong in an append: compute it in an [API resource](resources.md).

## Dates

A `time.Time` or `strata.Date` column is written as ISO 8601 in UTC with microseconds, the source framework's format: `"2026-12-10T08:30:00.000000Z"`. To change it:

- `format:"2006-01-02"` on a field sets the Go time layout of that field.
- `dateformat=` in the directive sets it for every time of the model, the `created_at` and `updated_at` of `IDModel` included. Quote a layout that has spaces: `//golara:model dateformat="2006-01-02 15:04:05"`.

A custom layout formats the time in its own location; only the default converts to UTC. That location is the application's timezone (`APP_TIMEZONE`, config `app.timezone`): the timestamps a save sets are in it, and the times of a loaded model are converted to it, whatever zone the database driver returned them in. The conversion never changes the instant a time stands for. Outside an application, `strata.SetLocation(loc)` sets the zone; without it a time keeps the zone of the clock or of the driver. The times a model saves, and a `time.Time` or `*time.Time` passed to a Strata query (`Where("created_at", ">=", t)`), are converted to the same zone, so on SQLite, where times are stored as text, every time of a model is stored in one zone and compares with the others by instant. The query builder used on its own leaves times in their own zone. A `strata.Date` holds midnight of a day, so without a format it is written as a full timestamp; give it `format:"2006-01-02"`, as `Book.Published` has above, to write the date alone.

The format changes only the serialized output, not how the column is stored.

## Casts

A cast type decides how its column is serialized (see [mutators and casts](casts.md)):

| Field type | JSON |
|---|---|
| `strata.JSON[T]` | The value itself: an object, an array or whatever `T` encodes to |
| `strata.Encrypted[T]` | The decrypted value |
| `strata.Decimal[S]` | A string with the scale's digits: `"12.30"` |
| `strata.Timestamp` | The Unix seconds, as a number |
| `strata.Date`, `time.Time` | A date string, as described above |
| A named type such as `type Status string` | Its underlying value |
| `[]byte` | A string when it is valid UTF-8, else base64 |
| Any type with a `MarshalJSON` method | What the method returns |

An encrypted column is stored encrypted but serialized as its decrypted value, as in the source framework: encryption protects the column at rest, not the output. Tag the field `hidden:""` unless clients are meant to read it.

## Relationships

A relation is included when it was loaded, by `With`, `strata.Load` or `strata.RelSet`, and left out otherwise. Serializing never runs a query, and assigning the struct field by hand does not mark the relation as loaded. The key is the snake_case name of the field: a `*Related` relation is an object, or `null` when there is none, and a `[]Related` relation is an array.

```go group=ser
func showWithBooks(c *http.Ctx) error {
	a, err := strata.Query[*Author](c).With("books").FindOrFail(c, c.Param("id"))
	if err != nil {
		return err
	}
	// {"id":1,...,"full_name":"Ann Lee","books":[{"id":7,"author_id":1,"title":"Go","published":"2026-12-10"}]}
	return c.JSON(200, a)
}
```

Each related model is serialized with its own rules: its hidden keys, appends and date formats. To leave a loaded relation out of one response, hide its key: `strata.MakeHidden(a, "books")`. To hide it always, list it in `hidden=`.

Relations that point back at each other do not loop: a model that is already being written higher up is written again without its relations.

## A custom MarshalJSON

The `nojson` option tells the generator to write no `MarshalJSON` method, so the model can declare its own. Without the option, a model that declares one is an error. `strata.ToMap` still follows the model's rules, so the method can start from it:

```go gen=models group=ser
//golara:model nojson
type Event struct {
	strata.IDModel
	Name     string    `db:"name"`
	StartsAt time.Time `db:"starts_at" format:"2006-01-02 15:04"`
}

func (e Event) MarshalJSON() ([]byte, error) {
	m, err := strata.ToMap(&e)
	if err != nil {
		return nil, err
	}
	m.Set("upcoming", e.StartsAt.After(time.Now()))
	return json.Marshal(m)
}
```

## When to use a resource

Model serialization follows the table: one key per column, the same for every caller. That suits internal tools, simple APIs and data passed to JavaScript. Reach for an [API resource](resources.md) (`http/resource`) when:

- keys should be named or nested differently from the columns;
- a field depends on the request, such as the current user's permissions;
- the response needs a `data` envelope, pagination links or metadata;
- the API must stay stable while the table changes.

A resource built with `resource.Of[*Author](nil)` writes each model with the serialization described here and adds the envelope and pagination. A plain struct with `json` tags is also fine for a one-off response.

## Testing

The rules need no database: build a model, encode it, and check the keys.

```go group=ser
func TestAuthorJSON(t *testing.T) {
	a := &Author{First: "Ann", Last: "Lee", Password: "secret"}
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["password"]; ok {
		t.Error("the password is serialized")
	}
	if got["full_name"] != "Ann Lee" {
		t.Errorf("full_name = %v", got["full_name"])
	}
}
```

In an [HTTP test](../testing/http.md), `AssertJSON`, `AssertJSONPath` and `AssertJSONMissingPath` check a response's keys.

## Related

- [Strata models](models.md): the `//golara:model` directive and its options.
- [Mutators and casts](casts.md): field types and accessors.
- [Relationships](relationships.md): loading the relations that are serialized.
- [API resources](resources.md): responses with their own shape.
- [`database/strata` on pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata)
