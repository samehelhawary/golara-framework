# Strings

The `support/str` package holds the source framework's string helpers. Lengths, offsets and paddings count characters, not bytes.

```go
str.Snake("fooBar")                    // "foo_bar"
str.Camel("foo_bar")                   // "fooBar"
str.Studly("foo_bar")                  // "FooBar"
str.Kebab("fooBar")                    // "foo-bar"
str.Slug("Golara 5 Framework")         // "golara-5-framework"
str.Title("a nice title")              // "A Nice Title"
str.Headline("steve_jobs")             // "Steve Jobs"
str.Limit("The quick brown fox", 9)    // "The quick..."
str.Words("Perfectly balanced, as all things should be.", 3) // "Perfectly balanced, as..."
str.Squish("  laravel    framework  ") // "laravel framework"
str.Plural("child")                    // "children"
str.Singular("cars")                   // "car"
str.Plural("apple", 1)                 // "apple"
str.After("This is my name", "This is") // " my name"
str.Before("This is my name", "my name") // "This is "
str.Contains("This is my name", "my")  // true
str.StartsWith("This is", "This")      // true
str.Mask("taylor@example.com", "*", 3) // "tay***************"
```

Others: `AfterLast`, `BeforeLast`, `Between`, `Ascii`, `Excerpt`, `Finish`, `Start`, `Is` (wildcard match), `IsJSON`, `IsURL`, `IsUUID`, `IsULID`, `Lcfirst`, `Ucfirst`, `Length`, `Markdown`, `PadBoth`, `PadLeft`, `PadRight`, `Remove`, `Replace`, `ReplaceFirst`, `ReplaceLast`, `Reverse`, `Swap`, `Take`, `Transliterate`, `Trim`, `Ucsplit`, `WordCount`, `WordWrap`, `Wrap` and `Unwrap`. Functions that took a PHP regular expression take a compiled `*regexp.Regexp`.

## Fluent strings

`str.Of` wraps a string in an immutable `Stringable` whose methods chain:

```go
a := str.Of("hello world").Title().Append("!").String() // "Hello World!"
b := str.Of("  golara  ").Trim().Upper().Finish("/").String() // "GOLARA/"
c := str.Of("users").When(true, func(s str.Stringable) str.Stringable {
	return s.Upper()
}).String() // "USERS"
```

## Random values and identifiers

```go
token := str.Random(40)
id := str.UUID()     // a version 4 UUID
ordered := str.UUID7() // time-ordered
ulid := str.ULID()
```

In tests, `str.FakeUUIDs`, `str.FreezeUUIDs`, `str.FakeRandomStrings` and the ULID equivalents make them predictable. They change the generators for the whole process, so a test that uses them must not call `t.Parallel()`.

A context can carry its own generators instead. `str.WithUUIDs`, `str.WithULIDs` and `str.WithRandomStrings` put a factory in a context, and `str.UUIDFor(ctx)`, `str.ULIDFor(ctx)` and `str.RandomFor(ctx, n)` use it. Model unique IDs, queued job UUIDs, batch IDs and notification IDs are made this way. In an application test, `app.FreezeUUIDs()` and `app.FreezeULIDs()` freeze them on that test's requests only, so parallel tests are not affected:

```go
func TestCreatesOrder(t *testing.T) {
	t.Parallel()
	app := gtest.NewApp(t, bootstrapApp)
	id := app.FreezeUUIDs()

	app.PostJSON("/orders", map[string]any{"sku": "A1"}).
		AssertCreated().
		AssertJSONPath("data.id", id.String())
}
```

## Numbers

The `support/number` package formats numbers for people:

```go
number.Format(100000.123, number.Precision(2)) // "100,000.12"
number.Currency(1000)                           // "$1,000.00"
number.Currency(1, number.In("EUR"), number.Locale("de")) // "1,00 €"
number.FileSize(1024)                           // "1 KB"
number.Percentage(10)                           // "10%"
number.Abbreviate(1000000)                      // "1M"
number.Ordinal(21)                              // "21st"
number.Spell(42)                                // "forty-two"
```

<!-- go:prelude
func bootstrapApp() *foundation.Builder { return foundation.Configure() }
-->

API reference: [`support/str`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/str).
