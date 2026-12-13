# Rendering templates from a string

<!-- go:prelude
var w io.Writer
var templateSource, layoutSource, headerSource string
var tpl *dynamic.Template
var pageSource string
func loadTemplate(ctx context.Context, name string) (string, error) { return "", dynamic.ErrNotFound }
type Order struct{ ID int; Total float64 }
-->

Views under `resources/views` are compiled to Go by `golara gen views`. Some templates do not exist when the application is built: an e-mail body an administrator edits, a CMS snippet stored in the database, a notification text per tenant. Package `katana/dynamic` parses and renders such a template at run time, with the Katana syntax that does not need Go and the same escaping as compiled views.

## Rendering a template string

```go
out, err := view.RenderInline(ctx, `Hello {{ user.name }}, you have {{ count(orders) }} orders.`, map[string]any{
	"user":   map[string]any{"name": "Ann"},
	"orders": []any{1, 2, 3},
})
```

`out` is `Hello Ann, you have 3 orders.` A template rendered often is parsed once and executed many times. A `*dynamic.Template` is immutable and safe for concurrent use:

```go
tpl, err := dynamic.Parse(templateSource, dynamic.WithName("emails.welcome"))
if err != nil {
	return err // emails.welcome:3:14: unexpected name b
}
err = tpl.Execute(ctx, w, map[string]any{"user": map[string]any{"name": "Ann"}})
```

`Execute` writes nothing when the render fails, as compiled views do. `ExecuteString` returns the output instead, and `dynamic.RenderString(ctx, w, src, data, opts...)` parses and executes in one call. In a handler, `http.RenderTemplate` sends the output as `text/html`:

```go
return http.RenderTemplate(c, 200, tpl, map[string]any{"title": "Welcome"})
```

## When to use it

Use compiled views for the templates of the application: they are checked by the compiler, type-safe, faster, and can use any Go expression, every component of the application and the request helpers. Use runtime templates only for text that changes without a deploy, and give them only the data and functions they need. A runtime template cannot read files, the environment or the configuration: it sees its data and the functions the application passes to it, nothing else.

## Data

The data is a `map[string]any` of plain values: maps (`map[string]any`, and maps of strings, numbers or bools keyed by string), lists (`[]any`, and slices of strings, numbers, bools, maps, `katana.HTML` or times), strings, numbers, bools, `nil`, `katana.HTML`, `time.Time` and `json.Number`. Templates read map keys as fields: `user.name` is `user["name"]`. A field written with a capital (`post.Title`) also finds the key `title`, so templates written for compiled views often work as they are.

Runtime templates do not use reflection, so they cannot read the fields of a Go struct. Convert structs with `katana.ToData`, a JSON round trip that keeps the `json` tags:

```go
data, err := katana.ToData(map[string]any{"order": Order{ID: 7, Total: 19.5}})
if err != nil {
	return err
}
err = tpl.Execute(ctx, w, data.(map[string]any)) // {{ order.ID }} {{ order.Total }}
```

A type can also expose its fields itself by implementing `katana.RuntimeValue`:

```go
type Money struct{ Cents int64 }

func (m Money) KatanaField(name string) (any, bool) {
	switch name {
	case "cents":
		return m.Cents, true
	case "amount":
		return float64(m.Cents) / 100, true
	}
	return nil, false
}
```

A missing map key is `nil`. An undefined variable, a missing `RuntimeValue` field, an index out of range or a field of `nil` is an error, except inside `isset()`, `empty()` and `default()`, on the left of `??` and in `@isset` and `@empty`, where it is `nil`.

## Supported syntax

| | |
|---|---|
| Echoes | `{{ x }}` escaped, `{!! x !!}` raw, `{{-- comment --}}`, `@{{ literal }}`, `@verbatim … @endverbatim`, `@@if` |
| Conditionals | `@if`, `@elseif`, `@else`, `@unless`, `@isset`, `@empty(x)`, `@switch`/`@case`/`@default`, `@hasSection`, `@sectionMissing`, `@hasStack` |
| Loops | `@foreach(items as item)`, `@foreach(items as key => item)`, `@forelse … @empty … @endforelse`, `@for(i := 0; i < n; i++)`, `@for(i := range n)`, `@while(cond)`, `@break`, `@continue` (with a level or a condition) |
| Helpers | `@json(x)`, `@js(x)`, `@class([...])`, `@style([...])`, `@bool(x)`, `@checked`, `@selected`, `@disabled`, `@readonly`, `@required` |
| Data | `@props(title string = "Blog", posts)` sets defaults for missing variables, as does `@props(['title' => 'Blog'])`; the Go types matter only to [components](#components) |
| Layouts | `@include`, `@includeIf`, `@includeWhen`, `@includeUnless`, `@includeFirst`, `@includeIsolated`, `@each`, `@extends`, `@section`/`@endsection`/`@show`/`@append`/`@overwrite`/`@stop`, `@yield`, `@parent`, `@push`, `@prepend`, `@pushOnce`, `@prependOnce`, `@pushIf`/`@elsePushIf`/`@elsePush`, `@stack`, `@once`, `@fragment` |
| Components | `<x-alert type="error" :message="msg">…</x-alert>`, `<x-icon />`, `<x-slot:title>`, `<x-slot name="title">`, `<x-dynamic-component :component="name">`, `@aware`, `@component`/`@slot`, components written in Go |

Inside `@foreach` and `@forelse`, `loop` holds the iteration: `loop.index`, `loop.iteration`, `loop.remaining`, `loop.count`, `loop.first`, `loop.last`, `loop.even`, `loop.odd`, `loop.depth` and `loop.parent` (the Go names, `loop.Index` and so on, work too).

Text, newlines and `@` are handled as compiled views handle them: the newline after a directive is dropped, an `@` straight after a word is text (`joe@example.com`), and an `@` followed by an unknown name is text. The directives of compiled Katana that need Go, the request or the application are parse errors that wrap `dynamic.ErrUnsupported`: `@php`, `@go`, `@use`, `@auth`, `@can`, `@csrf`, `@error`, `@session`, `@env`, `@lang`, `@vite` and the rest. Custom directives of the views package are not known at run time and print as text.

### Expressions

Expressions are those of compiled Katana without the Go-only parts: variables (`user`, or `$user`), fields and indexes (`user.name`, `user["name"]`, `items[0]`, `user->name`), literals (`"text"`, `'text'`, `` `raw` ``, `12`, `1.5`, `true`, `nil`, `null`), lists `[1, 2]` and maps `{title: "Hi"}` or `['title' => 'Hi']`, the operators `!`, `not`, `*`, `/`, `%`, `+`, `-`, `==`, `!=`, `===`, `!==`, `<`, `<=`, `>`, `>=`, `&&`, `and`, `||`, `or`, `cond ? a : b`, `a ?: b` and `a ?? b`, parentheses and function calls.

`+` concatenates when either side is a string. As in Go, dividing two integers truncates: `7 / 2` is `3`, `7 / 2.0` is `3.5`. Only the methods of a component's attribute bag and slots can be called (see [Components](#components)): `post.Excerpt()` is an error. Register a function instead.

The parser and evaluator are package `katana/expr`, usable on their own:

```go
x, err := expr.Parse(`price * qty > 100 ? "bulk" : "retail"`)
if err != nil {
	return err
}
v, err := x.Eval(ctx, expr.Map{Vars: map[string]any{"price": 12.5, "qty": 10}})
fmt.Println(v, err) // bulk <nil>
```

## Functions

| Function | Result |
|---|---|
| `count(x)`, `len(x)` | the length of a list, map or string |
| `upper(s)`, `lower(s)`, `ucfirst(s)`, `lcfirst(s)`, `trim(s[, chars])` | the changed text |
| `str_limit(s, n[, end])` | `s` cut to `n` characters, ending with `...` or `end` |
| `replace(s, old, new)`, `contains(s, sub)`, `starts_with(s, p)`, `ends_with(s, p)` | text helpers |
| `implode(sep, list)`, `join(list, sep)` | the elements joined |
| `in_array(x, list)` | whether `list` holds `x` |
| `number_format(n[, decimals[, point[, thousands]]])` | `1,234.50` |
| `round(x[, precision])`, `abs(x)`, `min(...)`, `max(...)` | numbers |
| `int(x)`, `float(x)`, `str(x)` | conversions |
| `date(format[, t])`, `now()` | `t` (a time, Unix seconds or a date string; now by default) in the source framework's date format: `date("Y-m-d H:i", post.created)` |
| `e(x)` | `x` escaped, as trusted HTML |
| `json(x)` | `x` as JSON text |
| `isset(x, ...)`, `empty(x)`, `default(x, d)` | tests that accept undefined values |

`now()` and `date()` read the clock of the context (`chrono.WithClock`), so tests can fix the time.

Pass more functions with `dynamic.WithFuncs`. A function has one of a fixed set of shapes, checked with a type switch: `func(...any) any`, `func(...any) (any, error)`, `func(context.Context, ...any) (any, error)`, `func() any`, `func(any) any`, `func(any) (any, error)`, `func(any) string`, `func(any) bool`, `func(string) string`, `func(string) (string, error)` and `func(string) bool`. Another shape fails `Parse`. A function of a built-in's name replaces it, except for `isset`, `empty` and `default`.

```go
tpl, err := dynamic.Parse(`{{ money(order.total) }} {{ route("orders.show", order.id) }}`,
	dynamic.WithFuncs(map[string]any{
		"money": func(v any) string {
			f, _ := expr.ToFloat(v)
			return "$" + expr.NumberFormat(f, 2, ".", ",")
		},
		"route": func(ctx context.Context, args ...any) (any, error) {
			return "/orders/" + expr.ToString(args[1]), nil
		},
	}))
```

`Parse` reports a call of an unknown function with its line and column. `view.RenderInline` adds `shared("key")`, which reads the data [shared with every view](views.md#sharing-data-with-every-view).

## Includes and layouts

`@include`, `@extends`, `@each` and [component tags](#components) load other runtime templates by name, never compiled views. Give the templates with `dynamic.WithTemplates`, or a function with `dynamic.WithLoader`:

```go
tpl, err := dynamic.Parse(templateSource,
	dynamic.WithTemplates(map[string]string{
		"layouts.mail":    layoutSource,
		"partials.header": headerSource,
	}))
```

```go
tpl, err := dynamic.Parse(templateSource, dynamic.WithLoader(loadTemplate))
```

A loader returns an error wrapping `dynamic.ErrNotFound` for a name it does not have; `@includeIf` then renders nothing. Names use dots, and slashes are read as dots. A `Template` parses each loaded template once and keeps it: parse the root template again to see changed sources. An included template sees the variables of the one that includes it, plus its data; `@includeIsolated` and `@each` see only their data.

## Components

Component tags work as in [compiled views](views.md#components). `<x-alert>` renders the runtime template `components.alert` (then `components.alert.index`, then `components.alert.alert`); `<x-forms.input>` and `<x-forms:input>` render `components.forms.input`, and `<x-mail::button>` renders `mail::components.button`, then `mail::button`. The loader provides them like any other template:

```go
tpl, err := dynamic.Parse(pageSource, dynamic.WithTemplates(map[string]string{
	"components.alert": `@props(kind string = "info", message string)
<div {{ attributes.Merge("class", "alert alert-" + kind) }}>{{ message }} {{ slot }}</div>`,
	"components.forms.input": `@props(name string, value string = "")
<input name="{{ name }}" value="{{ value }}" {{ attributes.merge({class: "input"}) }}>`,
}))
```

With `pageSource`:

```html
<x-alert kind="error" :message="msg" class="mb-4">Check the form.</x-alert>
<x-forms.input name="email" :value="email" required />
```

renders `<div class="alert alert-error mb-4">…</div>` and `<input name="email" value="…" class="input" required="required">`. The rules are those of compiled components, and the same template gives the same bytes both ways:

- An attribute named like a prop of the component (`message`, or `user-id` for `userId`) sets the prop; the others go into `attributes`. `name="text {{ x }}"` is text with echoes, `:name="expr"` binds an expression (`:$name` is `:name="name"`), `::name` passes the attribute `:name` on (for Alpine), and a name alone passes `true`.
- The Go type of a prop in `@props` converts what it receives, as compiled components do: `size int` turns `size="20"` into a number, `title katana.Slot` takes a named slot, `string` props hold text. A prop given no value holds its default, or the zero value of its type (`""`, `0`, `false`, an empty slot). A value that does not convert is an error.
- `attributes.Merge("class", "btn")`, or `attributes.merge({class: "btn"})`, puts the defaults first: `class` and `style` values are joined (the default first), other attributes of the tag win. `attributes.Class(...)`, `.Style(...)`, `.Only(...)`, `.Except(...)`, `.Get(...)`, `.Has(...)`, `.Prepends(...)`, `.WhereStartsWith(...)` and the other methods of `katana.Attributes` can be called, in either case (`merge` or `Merge`); `{{ attributes }}` writes the bag.
- `{{ slot }}` (or `{{ $slot }}`) is the tag's content, trimmed. `<x-slot:title class="t">…</x-slot>` and `<x-slot name="title">` fill the prop `title`, or `slots["title"]` and the variable `title` when there is no such prop; `title.attributes` holds the slot tag's attributes. `slot.isEmpty()`, `slot.isNotEmpty()` and `slot.hasActualContent()` test a slot, and so do `@if(slot)` and `empty(slot)`.
- `{{ attributes }}` in a component tag, or `:attributes="bag"`, forwards a bag to an inner component. `@aware(color string = "gray")` reads a value a parent component tag passed. `<x-dynamic-component :component="name">` picks the component at run time; `@component("components.alert", {message: "Hi"})` with `@slot("title") … @endslot` is the older block form.
- A component sees only its props, `attributes`, `slot`, `slots` and its named slots, not the variables of the template that uses it. `@break` and `@continue` cannot leave a component tag.

### Components written in Go

A runtime template cannot reach the components of compiled views or class-based components. Register those a template may use with `dynamic.WithComponents`; a registered name is used before the loader's templates. The component receives every attribute (no props are taken out), the default slot and the named slots:

```go
tpl, err := dynamic.Parse(pageSource, dynamic.WithComponents(map[string]dynamic.Component{
	"badge": dynamic.ComponentFunc(func(w *katana.Writer, c katana.Component) error {
		w.Raw(`<span `)
		katana.Escape(w, c.Attributes.Merge("class", "badge"))
		w.Raw(`>`)
		katana.Escape(w, c.Slot)
		w.Raw(`</span>`)
		return nil
	}),
	// A component of the compiled views, exposed as <x-alert>.
	"alert": dynamic.ComponentFunc(func(w *katana.Writer, c katana.Component) error {
		return view.Component(w, "alert", c.Attributes, c.Slot, c.Slots)
	}),
}))
```

## Fragments

`@fragment("name") … @endfragment` marks part of a template. `ExecuteFragment` renders the template and writes only the named fragments, in the order given, for htmx and Turbo responses:

```go
err := tpl.ExecuteFragment(ctx, w, map[string]any{"items": []any{"a", "b"}}, "list")
```

A fragment the render did not reach is an error wrapping `dynamic.ErrFragmentNotFound`.

## Limits

| Option | Default | Error |
|---|---|---|
| `WithMaxOutput(bytes)` | 8 MiB | `ErrOutputLimit` |
| `WithMaxIterations(n)`, all loops of a render (`@while` too) | 100,000 | `ErrIterationLimit` |
| `WithMaxIncludeDepth(n)`, includes, layouts and components | 16 | `ErrIncludeDepth` |
| `WithMaxSize(bytes)`, each template source | 1 MiB | `ErrTooLarge` |

A render also stops when its context is cancelled. Expressions cannot loop or recurse, so these limits bound what a template can cost. The content of a slot counts toward the output limit while it renders, and again each time the component writes it.

## Errors

Every error is a `*dynamic.Error` with the template's name, line and column, and wraps the cause: `dynamic.ErrSyntax`, `dynamic.ErrUnsupported`, a limit, `dynamic.ErrNotFound`, or an expression error (`expr.ErrUndefined`, `expr.ErrType`, `expr.ErrIndex`, `expr.ErrUnknownFunc`, or the error a function returned).

```go
_, err := dynamic.Parse("<p>\n  {{ user.name + }}\n</p>", dynamic.WithName("snippet"))
fmt.Println(err) // snippet:2:17: unexpected end of expression
```

Show parse errors to the person editing the template, and log render errors.

## Security

A runtime template is code its author runs on your server. The engine limits what it can do, but:

- Never pass functions that read files, environment variables, configuration, the database or other users' data to a template that an untrusted person can edit. A function is a capability: the template can call it with any arguments.
- `{!! !!}`, `@js` and functions returning `katana.HTML` write markup unescaped. A template author can write any HTML and script into the page anyway: render templates from untrusted authors only where that is acceptable (an e-mail body), or sanitize the output.
- Keep the limits low for templates users submit, and render them with a context that has a timeout.

## Testing

Render the template with test data and compare the output:

```go
func TestWelcomeMail(t *testing.T) {
	tpl, err := dynamic.Parse(`Hi {{ name }}@if(admin) (admin)@endif`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tpl.ExecuteString(t.Context(), map[string]any{"name": "<Ann>", "admin": true})
	if err != nil {
		t.Fatal(err)
	}
	if want := "Hi &lt;Ann&gt; (admin)"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
```

To check a template an administrator saves, call `dynamic.Parse` before storing it and return the error to the form. `errors.Is(err, dynamic.ErrUnsupported)` tells unsupported directives apart from syntax errors.

API reference: [`katana/dynamic`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/katana/dynamic), [`katana/expr`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/katana/expr), [`view.RenderInline`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/view#RenderInline). See also [Views and Katana](views.md).
