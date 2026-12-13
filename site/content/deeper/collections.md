# Collections and helpers

## Collections

`support/collection` is the Go form of the source framework's `Collection`: a fluent wrapper around a slice.

```go group=coll
type User struct {
	Name   string
	Role   string
	Active bool
	Age    int
}

func examples(users []User) {
	c := collection.From(users)

	// Methods that keep the element type chain.
	active := c.Filter(func(u User) bool { return u.Active }).
		SortFunc(func(a, b User) int { return cmp.Compare(b.Age, a.Age) }).
		Take(10)

	// Operations that change the type are functions.
	names := collection.Map(active, func(u User) string { return u.Name })
	list := collection.Join(names, ", ", " and ") // "Cy and Ann"
	byRole := collection.GroupBy(c, func(u User) string { return u.Role })
	totalAge := collection.SumBy(c, func(u User) int { return u.Age })

	first, ok := c.First(func(u User) bool { return u.Age > 26 })
	admins, others := c.Partition(func(u User) bool { return u.Role == "admin" })

	_, _, _, _, _, _, _ = list, byRole, totalAge, first, ok, admins, others
}
```

Go methods cannot have their own type parameters, so `Map`, `GroupBy`, `KeyBy`, `Reduce`, `Pluck` and the like are package functions. Operations that need comparable or ordered elements (`Contains`, `Unique`, `Sort`, `Sum`, `Max`) are functions too; many methods have a `Func` form taking a comparison instead (`SortFunc`, `ContainsFunc`).

A collection is a list: its keys are its indexes, and operations that remove items reindex the result. Results keyed by something else (`GroupBy`, `KeyBy`, `MapWithKeys`) are insertion-ordered maps (`*omap.Map`), since Go maps have no order.

Methods never change the collection they are called on, except the few that do so in the source framework (`Push`, `Pop`, `Shift`, `Put`, `Forget`, `Pull`, `Splice`, `Transform`), which have a pointer receiver.

```go
nums := collection.New(1, 1, 2, 3, 4, 5)
unique := collection.Unique(nums)   // [1 2 3 4 5]
sum := collection.Sum(nums)         // 16
pages := collection.Chunk(nums, 2)  // [[1 1] [2 3] [4 5]]
json, err := nums.ToJSON()
```

### Lazy collections

The source framework's `LazyCollection` is `support/seq`, adapters over Go's `iter.Seq`. They only pull as many items as the consumer asks for, so a large file or query is never loaded into memory:

```go
func firstErrors(r io.Reader) []string {
	lines := seq.Keys(seq.Lines(r)) // Lines yields (line, error) pairs; keep the lines
	errs := seq.Filter(lines, func(l string) bool { return strings.Contains(l, "ERROR") })
	return seq.Collect(seq.Take(errs, 10))
}
```

Strata's `Cursor` and `Lazy` query methods return sequences you can use with these adapters.

## Array helpers

`support/arr` reads and writes nested JSON-like data (`map[string]any`, `[]any`) with dot notation, the source framework's `Arr`. [Helpers](helpers.md) covers it in depth, with `number`, `uri`, `fluent` and `chrono`.

```go
data := map[string]any{"user": map[string]any{"name": "Ann", "address": map[string]any{"city": "Cairo"}}}
city, ok := arr.Get(data, "user.address.city") // "Cairo", true
has := arr.Has(data, "user.name")               // true
arr.Set(data, "user.address.zip", "11511")
flat := arr.Dot(data)                           // {"user.name": "Ann", "user.address.city": "Cairo", ...}
```

`support/fluent` wraps such data in a `Fluent` value with typed readers (`Integer`, `Boolean`, `String`), as the source framework's `Fluent` does.

## Other helpers

| Source framework | Golara |
|---|---|
| `now()`, `Carbon` | `chrono.Now(ctx)`, plain `time.Time`; see [Mocking time](../testing/time.md) |
| `Str::` | [`support/str`](strings.md) |
| `Number::` | [`support/number`](strings.md#numbers) |
| `Arr::`, `data_get` | `support/arr` |
| `collect()` | `collection.From`, `collection.New` |
| `LazyCollection` | `support/seq` |
| `Pipeline` | the `pipeline` package |
| `Benchmark`, `Sleep` | the standard library's `testing.B` and `time` |
| `Uri` | `support/uri` |
| `retry()` | write a loop, or use the HTTP client's `Retry` |
| `tap()`, `with()`, `value()` | plain Go |
| `dd()`, `dump()` | `fmt.Printf("%#v\n", v)`; in templates, `@dump` |

API reference: [`support/collection`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/collection), [`support/seq`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/seq).
