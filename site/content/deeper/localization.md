# Localization

<!-- go:prelude
type Money struct{ Cents int64 }
-->

The `translation` package turns keys into text in the user's language. Lines live in JSON language files, one directory per locale; a translator looks a key up in the current locale, falls back to a second locale, and fills in placeholders and plural forms.

## Setting up the translator

The application builds the translator at boot and makes it the default; `app.Translator()` returns it. It reads the framework's own English lines and, over them, the files of the application's `lang` directory, so there is nothing to set up.

To build it differently (another loader, a missing-key handler, a locale resolver), create one in a service provider's `Register` and make it the default instead:

```go
type LangServiceProvider struct{}

func (LangServiceProvider) Register(ctx context.Context, app *foundation.App) error {
	loader := translation.NewFileLoader(translation.DefaultLang(), os.DirFS(app.LangPath()))
	tr, err := translation.New(loader,
		config.Get[string](app.Config(), "app.locale"),
		translation.WithFallback(config.Get[string](app.Config(), "app.fallback_locale")),
		translation.WithMissingKeyHandler(func(ctx context.Context, key string, args translation.Args, locale string, fallback bool) string {
			log.Warning(ctx, "missing translation", "key", key, "locale", locale)
			return key
		}))
	if err != nil {
		return err
	}
	translation.SetDefault(tr)
	return nil
}

func (LangServiceProvider) Boot(ctx context.Context, app *foundation.App) error { return nil }
```

`app.locale` and `app.fallback_locale` come from `APP_LOCALE` and `APP_FALLBACK_LOCALE` (both `en` by default). `app.LangPath()` is the `lang` directory at the application root; `foundation.UseLangPath(dir)` moves it.

`translation.DefaultLang()` holds the framework's own English lines (`validation`, `auth`, `pagination`, `passwords`). It goes first in the loader, so that the application's files override it key by key.

The package functions `translation.T` and `translation.Choice` use the default translator, and so do validation messages, pagination labels, the built-in mail and notification views, and the Katana helpers.

## Language files

A file loader reads two kinds of files from each of its roots:

```
lang/
├── en/
│   ├── messages.json      "messages.welcome", "messages.cart.empty"
│   └── validation.json    overrides the framework's lines
├── fr/
│   └── messages.json
├── en.json                the strings file of en
└── fr.json
```

`{locale}/{group}.json` holds the lines of a group. Lines may be nested; the key is the group and the path, joined with dots:

```json
{
    "welcome": "Welcome, :name!",
    "cart": {
        "empty": "Your cart is empty.",
        "items": "{0} No items|{1} One item|[2,*] :count items"
    }
}
```

`{locale}.json` is the strings file: the keys are the text of the default language, which suits applications that write their texts in place:

```json
{
    "Reset Password": "Réinitialiser le mot de passe",
    "Hello, :name": "Bonjour, :name"
}
```

A key is looked up in the strings file first, then as `group.item`. Language files are JSON only; the source framework's PHP language files map one to one once converted.

The roots are `fs.FS` values, so language files can be embedded in the binary with `embed` instead of read from disk. Later roots override earlier ones. `loader.AddPath(root)` adds a root and `loader.AddJSONPath(root)` adds a location that only holds strings files.

## Retrieving lines

```go
func greet(c *http.Ctx) error {
	welcome := translation.T(c, "messages.welcome", translation.Args{"name": "Sara"})
	empty := translation.T(c, "messages.cart.empty")
	reset := translation.T(c, "Reset Password") // from the strings file

	return c.JSON(200, []string{welcome, empty, reset})
}
```

A key without a translation is returned as it is, with its placeholders replaced, so `translation.T(ctx, "Hello, :name", ...)` still reads well before anybody translated it.

The `*translation.Translator` has more precise methods. Each takes the replacements (or `nil`) and an optional locale as last argument:

```go
tr := translation.Default()

s := tr.Get(ctx, "messages.welcome", translation.Args{"name": "Sara"}, "fr") // in French, whatever the context says
s, ok := tr.GetOK(ctx, "messages.welcome", nil)                             // ok is false when there is no translation
exists := tr.Has(ctx, "messages.welcome")                                   // in the locale or the fallback
here := tr.HasForLocale(ctx, "messages.welcome")                            // in the locale itself
cart := tr.GetAny(ctx, "messages.cart", nil)                                // a nested group, as a map[string]any
```

`Get` returns the key for a line that is not a string (a nested group); `GetAny` returns it as stored, and `String` and `Array` return an error when the line has the other shape.

## Placeholders

A placeholder is a colon and a name. The case of the name in the line decides the case of the value:

| In the line | With `Args{"name": "sara"}` |
|---|---|
| `:name` | `sara` |
| `:Name` | `Sara` |
| `:NAME` | `SARA` |

Values may be strings, numbers, bools, `nil` (an empty string), and `fmt.Stringer` or `error` values. `translation.Stringable` registers how values of one of your types are written:

```go
tr := translation.Default()
translation.Stringable(tr, func(m Money) string {
	return fmt.Sprintf("%d.%02d", m.Cents/100, m.Cents%100)
})

total := tr.Get(ctx, "Your total is :total", translation.Args{"total": Money{Cents: 1250}})
```

A `translation.TagFunc` value replaces a pair of tags instead of a placeholder. The line `"Read the <link>terms</link>"` with this argument becomes a link:

```go
terms := translation.T(ctx, "Read the <link>terms</link>", translation.Args{
	"link": translation.TagFunc(func(children string) string {
		return `<a href="/terms">` + children + `</a>`
	}),
})
```

## Pluralization

A line with several forms separates them with `|`. `Choice` picks the form for a number:

```go
one := translation.Choice(ctx, "messages.cart.items", 1)                     // "One item"
many := translation.Choice(ctx, "messages.cart.items", 12)                   // "12 items"
apples := translation.Choice(ctx, "apple|apples", 3)                         // "apples"
mins := translation.Choice(ctx, "{1} :n minute|[2,*] :n minutes", 5, translation.Args{"n": 5})
```

A form may start with an exact number (`{0}`) or a range (`[1,19]`, `[20,*]`). Without a matching condition the plural rule of the locale chooses, so `"apple|apples"` works in English and a three-form line works in Russian or Arabic. `translation.PluralIndex(locale, n)` returns the index a locale uses for a number.

The `:count` placeholder is the number unless you pass your own. The number may be an integer or float, a numeric string, or a slice, a map or a value with a `Len()` or `Count()` method, which is counted.

## The current locale

The translator is created with a default locale. A lookup uses, in this order: the locale passed to the method, the locale stored in the context, the translator's default.

`translation.WithLocale` stores a locale in a context. The translator is shared by every request, so this is the per-request form of the source framework's `App::setLocale`: the locale travels with the request instead of being set on the application.

### The locale of a request

The `middleware.SetLocale` middleware chooses the locale of each request and puts it in the request's context:

```go
func Routes(r *routing.Router) {
	r.Use(middleware.SetLocale(middleware.LocaleOptions{
		Supported: []string{"en", "fr", "pt_BR"},
		// Optional: the "lang" cookie wins over the Accept-Language header.
		Resolve: func(c *http.Ctx) string {
			lang, _ := c.Cookie("lang")
			return lang
		},
	}))
}
```

The locale is the one `Resolve` returns, else the best match of the `Accept-Language` header (by its `q` values), and in both cases only a locale of `Supported`, spelled as it is listed there. `fr-CA` matches a listed `fr_CA`, then `fr`; `pt` matches `pt_BR` when `pt` itself is not listed. A request that matches nothing keeps the translator's default locale. `Resolve` may read a cookie, the session, a route parameter or the signed-in user, provided the middleware runs after the one that loads it; `IgnoreHeader: true` leaves the choice to `Resolve` alone.

Everything that receives the request's context after that (handlers, views, validation) translates into that locale: `translation.T(c, "messages.welcome")` in a handler, `__()` and `@lang` in a view, and the messages of a failed validation.

To choose the locale by other means, write the middleware yourself:

```go
// SetLocale takes the locale from the "lang" cookie.
func SetLocale(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		if locale, ok := c.Cookie("lang"); ok && slices.Contains([]string{"en", "fr", "ar"}, locale) {
			c.R = c.R.WithContext(translation.WithLocale(c.R.Context(), locale))
		}
		return next(c)
	}
}
```

Check the value against the locales you support, as above: it becomes part of a file name. The loader refuses locales with path characters in any case.

`translation.LocaleFrom(ctx)` returns the locale of a context. `tr.SetLocale(locale)` changes the default of the whole process; it returns `translation.ErrInvalidLocale` for a locale with path characters. Mail and notifications sent with a locale render their views in a context that carries it.

### The fallback locale

`translation.WithFallback("en")` (or `tr.SetFallback`) names the locale searched when the current one has no line for a key.

### Choosing the locales to search

By default a lookup searches the requested locale, then the fallback. `translation.WithLocaleResolver` replaces that list: the callback receives it and returns the locales to search, in order. This is how a regional locale falls back to its language first:

```go
resolver := translation.WithLocaleResolver(func(locales []string) []string {
	var out []string
	for _, l := range locales {
		out = append(out, l)
		if base, _, ok := strings.Cut(l, "_"); ok {
			out = append(out, base) // "fr_CA" also searches "fr"
		}
	}
	return out
})
tr := translation.MustNew(translation.NewFileLoader(translation.DefaultLang()), "fr_CA", resolver)
```

`tr.DetermineLocalesUsing(fn)` sets the same callback later.

## Missing keys

`translation.WithMissingKeyHandler` is called for every key without a translation. It returns the text to use; an empty string keeps the key. Use it to log untranslated keys during development:

```go
missing := translation.WithMissingKeyHandler(
	func(ctx context.Context, key string, args translation.Args, locale string, fallback bool) string {
		log.Warning(ctx, "missing translation", "key", key, "locale", locale)
		return ""
	})
tr := translation.MustNew(translation.NewFileLoader(translation.DefaultLang()), "en", missing)
```

`Has` and `GetOK` do not call the handler. `translation.WithLoadErrorHandler(func(err error))` reports language files that fail to parse; such a file counts as empty.

## In Katana views

Views use the request's context, so they translate into the locale the middleware chose.

```html
<h1>{{ __("messages.welcome", map[string]any{"name": user.Name}) }}</h1>
<p>{{ trans_choice("messages.cart.items", len(items)) }}</p>

<p>@lang('messages.welcome', ['name' => user.Name])</p>
<p>@choice('messages.cart.items', len(items))</p>
```

`__()` and `trans()` call `translation.T`, and `trans_choice()` calls `translation.Choice`. Printed with `{{ }}` the result is escaped. `@lang` and `@choice` print the line unescaped, as in the source framework, so use them for lines that hold HTML and never with untrusted replacements.

## Validation messages

Validation reads its messages from the `validation` group of the default translator, in the locale of the context it is given. Without a default translator it uses the framework's English lines. To translate the messages, add `lang/{locale}/validation.json` with the same keys as the English file; its `attributes` and `custom` entries name fields and override single messages. `validation.WithTranslator(tr)` gives one validation a translator of its own. See [Validation](../basics/validation.md#messages).

## Package lines

A reusable package registers its language files under a namespace, and its keys are written `namespace::group.item`:

```go
import "io/fs"

// RegisterLang adds the package's language files; files holds
// "{locale}/{group}.json", for example an embed.FS.
func RegisterLang(tr *translation.Translator, files fs.FS) {
	tr.AddNamespace("billing", files)
}

func invoicePaid(ctx context.Context) string {
	return translation.T(ctx, "billing::invoices.paid")
}
```

An application overrides such lines in `lang/vendor/{namespace}/{locale}/{group}.json`.

## Testing

`translation.NewMapLoader` holds lines in memory, so a test needs no files. `SetDefault` returns the previous translator; put it back when the test ends. The default is process-wide: tests that change it must not run in parallel.

```go
func TestWelcome(t *testing.T) {
	loader := translation.NewMapLoader().
		AddMessages("en", "messages", map[string]any{"welcome": "Welcome, :name!"}).
		AddMessages("fr", "messages", map[string]any{"welcome": "Bienvenue, :name !"})
	prev := translation.SetDefault(translation.MustNew(loader, "en"))
	t.Cleanup(func() { translation.SetDefault(prev) })

	ctx := translation.WithLocale(context.Background(), "fr")
	if got := translation.T(ctx, "messages.welcome", translation.Args{"name": "Sara"}); got != "Bienvenue, Sara !" {
		t.Errorf("got %q", got)
	}
}
```

## Related

- [Views](../basics/views.md): the helpers and directives of Katana
- [Validation](../basics/validation.md): rules and their messages
- [Middleware](../basics/middleware.md): where the locale of a request is set
- [Configuration](../getting-started/configuration.md): `APP_LOCALE` and `APP_FALLBACK_LOCALE`

Package reference: [translation](https://pkg.go.dev/github.com/samehelhawary/golara-framework/translation)
