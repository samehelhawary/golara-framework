# Helpers

The packages under `support/` hold Laravel's helper classes as plain Go functions. This page covers `arr` (nested data), `number` (formatting numbers for people), `uri` (building and reading URIs), `fluent` (a typed view over loose attributes) and `chrono` (the clock and calendar helpers).

Two helper packages have their own pages: [Strings](strings.md) for `support/str`, and [Collections](collections.md) for `support/collection` and `support/seq`.

## arr: nested data

`arr` reads and writes JSON-like data with dotted keys. It walks `map[string]any`, `[]any` and `*omap.Map[string, any]`; a segment that is a number indexes into a list.

```go
data := map[string]any{
	"user": map[string]any{
		"name":    "Ann",
		"age":     "31",
		"tags":    []any{"admin", "staff"},
		"address": map[string]any{"city": "Cairo"},
	},
}

city, ok := arr.Get(data, "user.address.city")   // "Cairo", true
tag, _ := arr.Get(data, "user.tags.1")           // "staff"
phone := arr.GetOr(data, "user.phone", "none")   // "none"
all := arr.Has(data, "user.name", "user.email")  // false: every key must exist
some := arr.HasAny(data, "user.name", "user.email") // true

arr.Set(data, "user.address.zip", "11511") // creates the missing maps
flat := arr.Dot(data)                      // {"user.name": "Ann", "user.tags.0": "admin", ...}
nested := arr.Undot(map[string]any{"a.b": 1, "a.c": 2}) // {"a": {"b": 1, "c": 2}}
```

A key that exists verbatim at the top level, dots included, wins over the walk.

### Typed reads

`String`, `Integer`, `Float`, `Boolean` and `Array` read a key and check its type. They return an error wrapping `arr.ErrType` when the value has another type, and an error when the key is missing and no default is given. They do not convert: `"31"` is not an integer.

```go
data := map[string]any{"user": map[string]any{"name": "Ann", "age": 31}}

name, err := arr.String(data, "user.name") // "Ann", nil
if err != nil {
	return err
}
age, err := arr.Integer(data, "user.age") // 31, nil
if err != nil {
	return err
}
limit, _ := arr.Integer(data, "user.limit", 7) // 7: the default for a missing key
_, err = arr.Integer(data, "user.name")        // errors.Is(err, arr.ErrType)
```

### Maps

`Only`, `Except`, `Add`, `Pull`, `Forget` and `PrependKeysWith` work on one level of a `map[string]any`:

```go
product := map[string]any{"name": "Desk", "price": 100, "stock": 3}

public := arr.Only(product, "name", "price") // {"name": "Desk", "price": 100}
same := arr.Except(product, "stock")         // {"name": "Desk", "price": 100}
stock, found := arr.Pull(product, "stock")   // 3, true; product no longer has "stock"
arr.Add(product, "name", "Chair")            // unchanged: Add only sets a missing key
```

### Lists of records

`Pluck`, `PluckKeyed`, `KeyBy` and `Select` take a `[]any` of maps, the shape `encoding/json` decodes an array of objects into. Paths are dotted.

```go
rows := []any{
	map[string]any{"id": 1, "dev": map[string]any{"name": "Ann"}},
	map[string]any{"id": 2, "dev": map[string]any{"name": "Bob"}},
}

names := arr.Pluck(rows, "dev.name")            // ["Ann", "Bob"]
byID := arr.PluckKeyed(rows, "dev.name", "id")  // {"1": "Ann", "2": "Bob"}
index := arr.KeyBy(rows, "id")                  // {"1": {...}, "2": {...}}
```

### Slices

The helpers Laravel applies to plain lists are generic functions over `[]T`. Predicates receive the element and its index.

```go
nums := []int{3, 1, 4, 1, 5}

first, ok := arr.First(nums, func(n, _ int) bool { return n > 3 })        // 4, true
big := arr.Where(nums, func(n, _ int) bool { return n > 2 })              // [3 4 5]
even, odd := arr.Partition(nums, func(n, _ int) bool { return n%2 == 0 }) // [4], [3 1 1 5]
labels := arr.Map(nums, func(n, _ int) string { return strconv.Itoa(n) }) // ["3" "1" "4" "1" "5"]
head := arr.Take(nums, 2)                                                 // [3 1]
tail := arr.Take(nums, -2)                                                // [1 5]
byLen := arr.SortBy([]string{"ccc", "a", "bb"}, func(s string) int { return len(s) }) // [a bb ccc]
list := arr.Join([]string{"Tailwind", "Alpine", "Katana"}, ", ", " and ") // "Tailwind, Alpine and Katana"
```

Others: `Last`, `Sole` (exactly one match, else an error), `Reject`, `Every`, `Some`, `Collapse`, `CrossJoin`, `Flatten`, `Prepend`, `Sort`, `SortDesc`, `SortByDesc`, `Shuffle`, `Random`, `RandomOne`, `OnlyValues`, `ExceptValues`, `MapWithKeys`, `Wrap` and `WhereNotNull`. `arr.Query(data)` encodes nested data as a query string (`order[column]=created_at`), and `arr.ToCSSClasses` and `arr.ToCSSStyles` build `class` and `style` attributes from conditional maps.

For longer pipelines over a slice, use a [collection](collections.md).

## number: numbers for people

`number` formats numbers with locale-aware separators, and in the locale's own digits where CLDR uses them (Arabic, Persian, Bengali, Marathi...). Options are passed as values after the number.

```go
number.Format(100000.123)                         // "100,000.123"
number.Format(100000.123, number.Precision(2))    // "100,000.12"
number.Format(100000.123, number.Locale("de"))    // "100.000,123"
number.Format(1234.5, number.Locale("ar"))        // "١٬٢٣٤٫٥"
number.Currency(1000)                             // "$1,000.00"
number.Currency(1000, number.In("EUR"))           // "€1,000.00"
number.Currency(1000, number.In("EUR"), number.Locale("de")) // "1.000,00 €"
number.Percentage(10.123, number.Precision(2))    // "10.12%"
number.FileSize(1024)                             // "1 KB"
number.FileSize(1572864, number.Precision(2))     // "1.50 MB"
number.Abbreviate(489939)                         // "490K"
number.ForHumans(1230000, number.Precision(2))    // "1.23 million"
number.Ordinal(22)                                // "22nd"
number.Spell(102)                                 // "one hundred two"
number.SpellOrdinal(21)                           // "twenty-first"
number.Clamp(105, 10, 100)                        // 100
```

| Option | Meaning |
|---|---|
| `number.Precision(n)` | exactly `n` fraction digits |
| `number.MaxPrecision(n)` | at most `n` fraction digits |
| `number.Locale(tag)` | the locale of this call (`"de"`, `"fr"`, ...) |
| `number.In(code)` | the currency of this call (`"EUR"`) |
| `number.After(n)`, `number.Until(n)` | `Spell` only: spell numbers above `n`, or up to `n`, and print the others as digits |

`Spell`, `SpellOrdinal` and `Ordinal` are English only.

### Defaults

The default locale is `en` and the default currency `USD`. `number.UseLocale` and `number.UseCurrency` change them for the whole process; call them once at boot, for example in a provider's `Boot`. The per-call options are safe for concurrent use.

```go
number.UseLocale("de")
number.UseCurrency("EUR")
```

### Parsing

`Parse` and `ParseFloat` read a formatted number back, `ParseInt` an integer. They take the same `Locale` option and return `number.ErrSyntax` for text that is not a number.

```go
price, err := number.Parse("1,234.56") // 1234.56
if err != nil {
	return err
}
total, err := number.ParseFloat("1.234,56", number.Locale("de")) // 1234.56; "١٬٢٣٤٫٥٦" with Locale("ar")
if err != nil {
	return err
}
```

`number.Pairs(to, by, start, offset)` splits a range into consecutive `[lower, upper]` pairs, for chunked work: `number.Pairs(25, 10, 0, 1)` returns `[0 9] [10 19] [20 25]`.

## uri: building and reading URIs

A `uri.URI` is an immutable value. Every `With*` method returns a new URI and leaves the receiver unchanged, so a URI can be shared and passed around freely.

```go
u := uri.Of("https://example.com/docs").
	WithQuery(uri.Q("page", 2, "tags", []string{"a", "b"})).
	WithFragment("intro")

encoded := u.String() // "https://example.com/docs?page=2&tags%5B0%5D=a&tags%5B1%5D=b#intro"
plain := u.Decode()   // "https://example.com/docs?page=2&tags[0]=a&tags[1]=b#intro"
```

`uri.Of` panics on an invalid URI, as Laravel throws. For input you do not control, use `uri.Parse`, which returns an error:

```go
u, err := uri.Parse(c.InputString("return_to"))
if err != nil {
	return errors.Abort(422)
}
if u.Host() != "example.com" {
	return errors.Abort(403)
}
```

### Reading the parts

```go
u := uri.Of("https://ann:secret@example.com:8080/docs/intro?page=2&filter[name]=ann#top")

scheme := u.Scheme()        // "https"
host := u.Host()            // "example.com"
port := u.Port()            // 8080
path := u.Path()            // "docs/intro": no leading slash, as in Laravel
segments := u.PathSegments() // ["docs" "intro"]
origin := u.Origin()        // "https://example.com:8080"
user := u.User()            // "ann"

page := u.Query().GetInt("page")           // 2
name := u.Query().GetString("filter.name") // "ann"
has := u.Query().Has("page", "sort")       // false
```

Query strings use bracket notation (`filter[name]=ann`, `tags[]=a`) in both directions, and the keys given to the query methods are dot paths. `Query()` also has `GetBool`, `GetFloat`, `Filled`, `Missing`, `HasAny`, `Only`, `Except` and `All`.

### Changing the query

`uri.Q` builds a query from alternating keys and values. Values may be nested maps and slices.

```go
u := uri.Of("https://example.com/docs?page=2&tags[0]=a")

merged := u.WithQuery(uri.Q("sort", "name"))                     // adds or overwrites keys
kept := u.WithQueryIfMissing(uri.Q("page", 9, "sort", "name"))  // page stays 2, sort is added
replaced := u.ReplaceQuery(uri.Q("q", "go"))                     // "https://example.com/docs?q=go"
pushed := u.PushOntoQuery("tags", "b")                           // tags[0]=a&tags[1]=b
without := u.WithoutQuery("tags")                                // "https://example.com/docs?page=2"
```

The other parts change the same way: `WithScheme`, `WithHost`, `WithPort`, `WithPath`, `WithUser`, `WithFragment` and `WithoutFragment`. A `URI` marshals to and from JSON as a string.

To build URLs of your own routes, use the URL generator instead: see [URLs](../basics/urls.md).

## fluent: loose attributes with typed readers

A `fluent.Fluent` wraps a `map[string]any`, such as a decoded JSON document or a settings column, and reads it with dotted keys and typed readers that take a default.

```go
f := fluent.New(map[string]any{
	"name":    "Ann",
	"age":     "31",
	"active":  "yes",
	"note":    "",
	"address": map[string]any{"city": "Cairo"},
})

city := f.Get("address.city")         // "Cairo" (an any)
zip := f.GetOr("address.zip", "n/a")  // "n/a"
age := f.Integer("age", 0)            // 31
active := f.Boolean("active", false)  // true
name := f.String("name", "")          // "Ann"

present := f.Has("note")     // true: the key exists
filled := f.Filled("note")   // false: it is empty
missing := f.Missing("email") // true
```

The readers come in two forms. `Integer`, `Float`, `Boolean` and `String` are lenient: they cast the way PHP does, so `"1ab"` reads as `1` and a word that is not a number reads as `0`. `IntegerStrict`, `FloatStrict`, `BooleanStrict` and `StringStrict` validate instead and report whether the value was usable:

```go
f := fluent.New(map[string]any{"per_page": "abc"})

perPage, ok := f.IntegerStrict("per_page") // 0, false
if !ok {
	perPage = 15
}
```

`Set` and `Unset` take dotted keys and chain; `Fill` merges a map. `Scope` returns a nested map as its own `Fluent`. `Only`, `Except` and `All` return plain maps, and a `Fluent` marshals to JSON as its attributes.

```go
f := fluent.New(map[string]any{"name": "Ann", "address": map[string]any{"city": "Cairo"}})

f.Set("address.zip", "11511").Unset("name")
address := f.Scope("address", nil)
city := address.String("city", "") // "Cairo"
body, err := f.ToJSON()            // {"address":{"city":"Cairo","zip":"11511"}}
if err != nil {
	return err
}
```

Others: `Lookup` (value and whether the key exists), `Value`, `Clamp`, `UUID`, `ULID`, `Blank`, `FilledAny`, `WhenHas`, `WhenFilled`, `WhenMissing`, `Each`, `Len` and `IsEmpty`. A `Fluent` is not safe for concurrent writes.

## chrono: the clock and the calendar

`chrono` works on plain `time.Time` values. It has two parts: a clock that tests can replace, and calendar helpers.

### The clock

Ask for the current time with `chrono.Now(ctx)` instead of `time.Now()`. The clock comes from the context, or else from the process default, which is the system clock. The context of every request, and of a test application (`app.Context()` and the requests its client makes), carries the application's clock, so `chrono.Now(c)` in a controller returns the time in `app.timezone`, not in the machine's zone. The framework reads the time this way everywhere (Strata timestamps, cache and session expiry, the scheduler, signed URLs), so a test that moves the clock moves all of them.

```go
func isExpired(ctx context.Context, expiresAt time.Time) bool {
	return !expiresAt.After(chrono.Now(ctx))
}
```

A handler passes its `*http.Ctx`, which is a `context.Context`. The helpers that compare with the current time take the context for the same reason:

```go
deadline := chrono.Now(ctx).Add(2 * time.Hour)

past := chrono.IsPast(ctx, deadline)          // false
today := chrono.IsToday(ctx, deadline)        // true unless it crosses midnight
wait := chrono.SecondsUntil(ctx, deadline)    // 7200
runAt := chrono.AvailableAt(ctx, time.Minute) // now plus a delay
```

### Fake clocks

`chrono.NewFake(t)` returns a clock frozen at `t`. Put it in a context with `chrono.WithClock`, and everything that reads the time from that context sees it:

```go
clock := chrono.NewFake(time.Date(2026, 1, 31, 15, 4, 5, 0, time.UTC))
ctx := chrono.WithClock(context.Background(), clock)

clock.Travel(time.Hour)                                  // forward one hour
later := chrono.Now(ctx)                                 // 2026-01-31 16:04:05 UTC
clock.TravelTo(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)) // jump to a time
clock.Resume()                                           // tick with real time from here
clock.Freeze()                                           // stop again
```

When the code under test does not receive your context, `chrono.SetDefault(t, clock)` replaces the process default until the test ends. Tests that call it must not run in parallel with tests that read the default clock.

In application tests you rarely build a fake yourself: the test application has one, with `FreezeTime`, `Travel` and `TravelTo`. See [Time](../testing/time.md).

### Calendar helpers

The calendar helpers are pure functions that keep the location of their argument.

```go
t := time.Date(2026, 1, 31, 15, 4, 5, 0, time.UTC) // a Saturday

dayStart := chrono.StartOfDay(t)                // 2026-01-31 00:00:00
dayEnd := chrono.EndOfDay(t)                    // 2026-01-31 23:59:59.999999999
weekStart := chrono.StartOfWeek(t, time.Monday) // 2026-01-26 00:00:00
monthEnd := chrono.EndOfMonth(t)                // 2026-01-31 23:59:59.999999999
days := chrono.DaysInMonth(t)                   // 31
weekend := chrono.IsWeekend(t)                  // true

next := chrono.AddMonthsNoOverflow(t, 1) // 2026-02-28 15:04:05
plain := t.AddDate(0, 1, 0)              // 2026-03-03 15:04:05: the standard library overflows
```

There are `StartOf` and `EndOf` functions for the minute, hour, day, week, month, quarter and year, and `AddYearsNoOverflow`, `SubMonthsNoOverflow`, `IsSameDay`, `IsWeekday`, `IsLeapYear`, `IsYesterday` and `IsTomorrow`.

### Relative times and parsing

`Humanize` describes a time relative to the clock, and `DiffForHumans` relative to another time. Both produce English.

```go
now := chrono.Now(ctx)

ago := chrono.Humanize(ctx, now.Add(-3*time.Hour))                              // "3 hours ago"
ahead := chrono.Humanize(ctx, now.Add(48*time.Hour))                            // "2 days from now"
before := chrono.DiffForHumans(now.Add(-90*time.Minute), now)                   // "1 hour before"
exact := chrono.DiffForHumans(now.Add(-90*time.Minute), now, chrono.Parts(2))   // "1 hour 30 minutes before"
short := chrono.DiffForHumans(now.Add(-90*time.Minute), now, chrono.Short())    // "1h before"
bare := chrono.DiffForHumans(now.Add(-90*time.Minute), now, chrono.Absolute())  // "1 hour"
took := chrono.RuntimeForHumans(90 * time.Second)                               // "1m 30s"
```

`chrono.Parse` reads RFC 3339 and the usual SQL layouts, plus `now`, `today`, `tomorrow`, `yesterday` and `@<unix seconds>`. A time without a zone is read in the location of the clock. It returns `chrono.ErrUnparsable` for anything else; relative expressions such as `+2 days` are not supported.

```go
at, err := chrono.Parse(ctx, "2026-03-04 10:00:00")
if err != nil {
	return err
}
```

## Related

- [Strings](strings.md): `support/str`
- [Collections](collections.md): `support/collection` and `support/seq`
- [Time](../testing/time.md): moving the clock in application tests
- [URLs](../basics/urls.md): URLs of the application's routes

Packages: [arr](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/arr), [number](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/number), [uri](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/uri), [fluent](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/fluent), [chrono](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/chrono).

API reference: [`support`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support).
