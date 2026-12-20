# Mutators and casts

Laravel converts attributes with a `$casts` array and accessor or mutator methods. A Strata model does both with Go types: a field's type decides how its column is read and written, and accessors are plain methods.

## Cast types

Declare the field with a cast type from the `strata` package:

```go gen=models group=casts
type Settings struct {
	Theme string `json:"theme"`
	Beta  bool   `json:"beta"`
}

//golara:model
type Account struct {
	strata.IDModel
	Options  strata.JSON[map[string]any]   `db:"options"`  // array / json
	Settings strata.JSON[Settings]         `db:"settings"` // object
	Tags     strata.JSON[[]string]         `db:"tags"`
	Secret   strata.Encrypted[string]      `db:"secret"`   // encrypted
	Balance  strata.Decimal[strata.Scale2] `db:"balance"`  // decimal:2
	Birthday strata.Date                   `db:"birthday"` // date
	SeenAt   *time.Time                    `db:"seen_at"`  // datetime, nullable
	Joined   strata.Timestamp              `db:"joined"`   // timestamp (Unix seconds)
	Website  strata.URI                    `db:"website"`  // AsUri
	Active   bool                          `db:"active"`   // boolean
}
```

| Source cast | Strata field type |
|---|---|
| `array`, `json`, `object`, `collection`, `AsArrayObject`, `AsCollection` | `strata.JSON[T]`, with `T` a map, slice, struct or `collection.Collection[E]` |
| `encrypted`, `encrypted:array`, `AsEncryptedCollection` | `strata.Encrypted[T]` |
| `decimal:N` | `strata.Decimal[S]`, where `S` is `strata.Scale0` to `strata.Scale8` or your own `Scale` |
| `date` | `strata.Date` |
| `datetime`, `immutable_datetime` | `time.Time`, or `*time.Time` when nullable |
| `timestamp` | `strata.Timestamp` |
| `integer`, `float`, `boolean`, `string` | the Go type: `int64`, `float64`, `bool`, `string` |
| `AsStringable` | `strata.Stringable` |
| `AsUri` | `strata.URI` |
| `AsBinary::uuid()`, `AsBinary::ulid()` | `strata.BinaryUUID`, `strata.BinaryULID` |
| `AsVector` (pgvector) | `strata.Vector` |
| enum casts | a named type, such as `type Role string` |

Use a pointer type (`*string`, `*time.Time`, `strata.JSON[*Settings]`) for a nullable column. Each cast type documents how it reads and writes NULL.

The values sit in the field `V` of `JSON` and `Encrypted`:

```go group=casts
func useCasts(ctx context.Context, a *Account) error {
	a.Settings.V.Theme = "dark"
	a.Tags.V = append(a.Tags.V, "vip")
	a.Secret.V = "s3cret"

	balance, err := strata.NewDecimal[strata.Scale2]("12.3")
	if err != nil {
		return err
	}
	a.Balance = balance                  // stored and serialized as "12.30"
	a.Birthday = strata.DateOf(time.Now()) // midnight of the day
	return strata.Save(ctx, a)
}
```

Dirty tracking sees in-place changes to a map or slice inside `JSON`. It ignores a different key order or spacing in the stored JSON. Encrypted columns are compared by their plaintext, so saving an unchanged model does not rewrite them.

Encrypted casts use the application's encrypter, which is set at boot when `APP_KEY` is set. The payloads match Laravel's, so both can read the same rows with the same key. See [encryption](../security/encryption.md).

## Enums

A named type works as an enum cast. A string- or integer-based type needs nothing else:

```go gen=models group=enums
type Status string

const (
	Draft     Status = "draft"
	Published Status = "published"
)

//golara:model
type Article struct {
	strata.IDModel
	Title  string `db:"title"`
	Status Status `db:"status"`
}

func publish(ctx context.Context, a *Article) error {
	a.Status = Published
	return strata.Save(ctx, a)
}
```

The enum type can live in another package, such as `app/enums`, where `golara make:enum` writes it once that folder exists. Strata assigns such fields, and pointers to them for nullable columns, by their kind: `strata.Fill(a, map[string]any{"status": "draft"})` works whether `Status` is declared next to the model or imported.

## Custom casts

Any type that implements `sql.Scanner` and `driver.Valuer` is a custom cast. `Scan` reads the column, and also receives the values `strata.Fill` assigns. `Value` returns what is written. Add `MarshalJSON` to control how the field serializes.

```go gen=models group=custom
// Money is stored as integer cents.
type Money struct{ Cents int64 }

func (m *Money) Scan(src any) error {
	switch v := src.(type) {
	case int64:
		m.Cents = v
	case nil:
		m.Cents = 0
	default:
		return fmt.Errorf("money: cannot scan %T", src)
	}
	return nil
}

func (m Money) Value() (driver.Value, error) { return m.Cents, nil }

func (m Money) String() string { return fmt.Sprintf("$%d.%02d", m.Cents/100, m.Cents%100) }

//golara:model
type Invoice struct {
	strata.IDModel
	Total Money `db:"total"`
}
```

For a nullable column, declare the field as a pointer, such as `Discount *Money`. A nil pointer is NULL everywhere, as `database/sql` binds it: it is written as NULL, compared as NULL by dirty tracking, and serialized as `null`, even though `Value` and `MarshalJSON` have value receivers. `strata.Fill` allocates the value and passes the input to `Scan`, and a nil input leaves the pointer nil. It does so through code that `golara gen models` writes for such fields, so run the generator again after adding one: a model generated by an older version refuses the value with an error that says so.

A cast that holds a map or slice can also implement `strata.CastSnapshotter`, so in-place changes count as changes. A cast whose stored form differs on every write can implement `strata.CastComparer`. `JSON` and `Encrypted` show how both are used.

## Accessors and mutators

An accessor is a method on the model. To include its value in the model's JSON, name it in `appends=` (see [serialization](serialization.md)):

```go gen=models group=accessors
//golara:model appends=full_name
type Person struct {
	strata.IDModel
	First string `db:"first"`
	Last  string `db:"last"`
	Email string `db:"email"`
}

// FullName is the full_name accessor.
func (p Person) FullName() string { return p.First + " " + p.Last }

// SetEmail is the mutator: it normalizes before assigning.
func (p *Person) SetEmail(email string) { p.Email = strings.ToLower(strings.TrimSpace(email)) }
```

To normalize a value whenever a model is saved, whichever code set it, use a `saving` [event](models.md#events).
