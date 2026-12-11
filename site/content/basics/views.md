# Views and Katana

<!-- go:prelude
var posts []string
-->

Katana is Golara's template language: the source framework's Blade syntax, with Go expressions. Templates are compiled into Go code by `golara gen views` (and by `golara serve`, which runs it for you), so a template with a type error fails `go build` instead of a request.

## Writing a view

Templates live under `resources/views` with the extension `.katana.html`. A view's name is its path with dots: `resources/views/posts/index.katana.html` is `posts.index`.

`@props` declares the data a view takes, with Go types and optional defaults:

```html
@props(title string = "Blog", posts []models.Post)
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

Expressions are Go: fields are `post.Title`, string concatenation is `+`, and `w` (the `*katana.Writer`) is in scope for helpers such as `katana.Old(w, "email")`.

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
@props(posts []Post)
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

## Forms

```html
<form method="POST" action="/posts/{{ post.ID }}">
    @csrf
    @method("PUT")

    <input name="title" value="{{ katana.Old(w, "title", post.Title) }}"
           class="@error("title") is-invalid @enderror">
    @error("title")
        <div class="error">{{ message }}</div>
    @enderror
</form>
```

- `@csrf` writes the [CSRF](csrf.md) token field.
- `@method` writes the `_method` field.
- `katana.Old` reads the input flashed after a failed validation, with a default.
- `@error` renders when the field has a validation error, with `message` in scope.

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
