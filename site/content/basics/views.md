# Views and Katana

<!-- go:prelude
var posts []string
-->

Katana is Golara's template language: Laravel's Blade syntax, with Go expressions. Templates are compiled into Go code by `golara gen views` (and by `golara serve`, which runs it for you), so a template with a type error fails `go build` instead of a request.

This page explains how templates work; the [directive reference](katana-directives.md) lists every directive.

## Writing a view

Templates live under `resources/views` with the extension `.katana.html`. A view's name is its path with dots: `resources/views/posts/index.katana.html` is `posts.index`.

`@props` declares the data a view takes, with Go types and optional defaults:

```html
@props(title string = "Blog", posts []*models.Post)
<h1>{{ title }}</h1>
```

`golara gen views` writes `zz_posts_index.katana.go` next to the views, holding:

- `PostsIndexData`, a struct with one field per prop (`Title`, `Posts`),
- `PostsIndex(w *katana.Writer, d PostsIndexData) error`, the compiled template,
- an `init` function that registers the view under its name.

The views directory is a Go package (`package views`). Import it once, for example blank-imported in the main package, so its views are registered. Types the templates use (like `models.Post`) are imported with `@use("your/module/app/models")`, or declared in a Go file of the views package.

## Rendering

```go
// By name, with a map (converted to the data struct) or the struct itself.
return c.View(200, "posts.index", map[string]any{"posts": posts})
```

The typed form is checked by the compiler:

```go ignore
return http.RenderView(c, 200, views.PostsIndex, views.PostsIndexData{Posts: posts})
```

Outside a request, `view.Render(ctx, w, name, data)` and `view.RenderString(ctx, name, data)` render to a writer or a string (for mail bodies, for example).

### Rendering a template string

Templates stored in the database or edited by users, which `golara gen views` cannot compile, are rendered at run time with `view.RenderInline` or package `katana/dynamic`:

```go
out, err := view.RenderInline(ctx, "Hello {{ name }}!", map[string]any{"name": "Ann"})
```

They support the Katana syntax that does not need Go, with the same escaping. See [Rendering templates from a string](katana-runtime.md).

### Sharing data with every view

```go
view.Share("appName", "Blog")
```

A template reads it with `shared("appName")`. To compute data for a view each time it renders, register a composer for its data type:

```go ignore
view.Composer("profile", func(ctx context.Context, d *views.ProfileData) {
	d.Count = countUsers(ctx)
})
```

## Displaying data

```html
Hello, {{ name }}.                  {{-- escaped --}}
The time is {{ time.Now().Format("15:04") }}.
{!! post.HTML !!}                   {{-- not escaped: only for trusted HTML --}}
@{{ This stays literal, for JavaScript frameworks }}
<script>const app = @json(data);</script>
```

Expressions are Go: fields are `post.Title`, string concatenation is `+`, and Laravel's helpers, such as `route("posts.show", post.ID)` and `old("email")`, work as they are (see [helpers](#helpers)). `w`, the `*katana.Writer`, is also in scope.

## Control structures

```html
@if(len(records) == 1)
    I have one record!
@elseif(len(records) > 1)
    I have multiple records!
@else
    I don't have any records!
@endif

@unless(user.IsAdmin)
    You are not an administrator.
@endunless

@isset(post.Author)
    By {{ post.Author.Name }}
@endisset

@switch(i)
    @case(1)
        First case...
        @break
    @default
        Default case...
@endswitch
```

A directive is recognised at the start of a line or after a character that is not a letter, a digit or `_`, as in Laravel. An `@` straight after a word is text, which is what keeps `joe@example.com` intact. On one line, leave a space before the directive:

```html
@if(ok) yes @else no @endif
```

`@if(ok)yes@else no@endif` does not compile: a branch or closer of the open block that is glued to a word (`yes@else`, `no@endif`) is reported by `golara gen views` with its line and column, since it would otherwise be printed as text and the branch lost. An address such as `joe@else.com` is still text, also inside a block; to print such a word on purpose, write `{{ "@else" }}`.

### Loops

```html
@foreach(users as user)
    <p>This is user {{ user.ID }}</p>
@endforeach

@foreach(users as i => user)
    {{ i }}: {{ user.Name }}
@endforeach

@forelse(posts as post)
    <li>{{ post.Title }}</li>
@empty
    <p>No posts</p>
@endforelse

@for(i := 0; i < 10; i++)
    The current value is {{ i }}
@endfor
```

Inside `@foreach` and `@forelse`, `loop` holds the iteration: `loop.Index`, `loop.Iteration`, `loop.First`, `loop.Last`, `loop.Count`, `loop.Remaining`, and `loop.Parent` in nested loops. `@continue` and `@break` take an optional condition.

## Layouts

A layout defines the page and yields sections:

```html
{{-- resources/views/layouts/app.katana.html --}}
@props(title string = "Blog")
<html>
<head>
    <title>{{ title }}</title>
    @stack("scripts")
</head>
<body>
    @yield("content")
</body>
</html>
```

A page extends it, passing its props, and fills its sections:

```html
{{-- resources/views/posts/index.katana.html --}}
@props(posts []*Post)
@extends("layouts.app", {title: "Posts"})

@section("content")
    @foreach(posts as post)
        <h2>{{ post.Title }}</h2>
    @endforeach
@endsection

@push("scripts")
    <script src="/js/posts.js"></script>
@endpush
```

The values in braces are expressions, as anywhere in a template, so they may call the view helpers: `@extends("layouts.app", {title: __("Posts")})` gives the layout a translated title.

`@parent` inside a section includes the layout's own content; `@show` ends a section and yields it at once. `@include("shared.errors")` renders another view in place; `@each("posts.item", posts, "post")` renders one per item.

## Components

A view under `components/` is a component, used as an HTML tag:

```html
{{-- resources/views/components/card.katana.html --}}
@props(title string)
<div {{ attributes.Merge("class", "card") }}>
    <h2>{{ title }}</h2>
    {{ slot }}
</div>
```

```html
<x-card :title="post.Title" class="shadow">
    {{ post.Body }}
</x-card>
```

Attributes named like a prop set it (`:title` binds a Go expression; a plain attribute is text). The others go into `attributes`, which the component prints. The tag's body is `slot`; `<x-slot:footer>` fills a prop named `footer`.

## Helpers

Templates call Laravel's view helpers by name. The compiler turns each call into a call of the Go function that does the work:

| Helper | Returns |
|---|---|
| `route("posts.show", post.ID)` | the URL of a named route; an unknown name fails the render |
| `url("about")`, `asset("css/app.css")`, `secure_asset(...)` | absolute URLs |
| `old("title", post.Title)` | the flashed input, or the default |
| `session("status")`, `config("app.name", "Golara")` | a session or configuration value, or the default |
| `csrf_token()`, `csrf_field()`, `method_field("PUT")` | the CSRF token, and the hidden form fields |
| `__("auth.failed")`, `trans(...)`, `trans_choice("apples", n)` | translations; see [Localization](../deeper/localization.md) |

The helpers work in mail and notification views too, where there is no request: URLs then come from the application's router and `APP_URL`.

A function of the views package with the same name takes precedence, so an application can replace a helper. Other helpers are ordinary Go functions in the views package that take `w`:

```go
// In resources/views/views.go: {{ pageTitle("Posts") }}
func pageTitle(w *katana.Writer, title string) string {
	return title + " | " + fmt.Sprint(katana.Config(w, "app.name", "Golara"))
}
```

## Forms

```html
<form method="POST" action="/posts/{{ post.ID }}">
    @csrf
    @method("PUT")

    <input name="title" value="{{ old("title", post.Title) }}"
           class="@error("title") is-invalid @enderror">
    @error("title")
        <div class="error">{{ message }}</div>
    @enderror
</form>
```

- `@csrf` writes the [CSRF](csrf.md) token field.
- `@method` writes the `_method` field.
- `katana.Old` reads the input flashed after a failed validation, with a default.
- `@error` renders when the field has a validation error, with `message` in scope. A `*` matches the fields of a list: `@error("files.*")` renders for `files.0`, `files.1` and so on, with the first of their messages.

## Authentication and authorization

```html
@auth
    Welcome back.
@else
    <a href="/login">Log in</a>
@endauth

@guest
    You are not logged in.
@endguest

@can("update", post)
    <a href="/posts/{{ post.ID }}/edit">Edit</a>
@endcan

@feature("new-dashboard")
    <a href="/dashboard/new">Try the new dashboard</a>
@endfeature

@session("status")
    <div class="alert">{{ value }}</div>
@endsession

@env("local")
    Debug toolbar
@endenv
```

## Fragments

`@fragment("list") ... @endfragment` marks part of a view; `c.ViewFragment(200, "posts.index", data, "list")` renders only that part, for htmx or Turbo responses.

## Converting Blade templates

```sh
golara katana:convert resources/views --dry-run
golara katana:convert resources/views
golara gen views resources/views
```

`katana:convert` writes a `.katana.html` next to each `.blade.php`, rewriting PHP expressions as Go (`$user->name` becomes `user.Name`, `.` becomes `+`), and lists what needs a manual review: static calls, closures, PHP arrays and helpers such as `route()`. Add the `@props` line to each converted view, then build.

API reference: [`katana`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/katana), [`view`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/view).
