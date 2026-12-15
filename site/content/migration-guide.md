# Migrating from the PHP framework

Golara follows the source framework's design and names closely, so most of what you know carries over: routes, middleware, validation rules, Blade syntax, Eloquent concepts, artisan commands and configuration keys. What changes is how things are wired: Go has no runtime reflection over classes, so what the source framework discovers at run time is declared in Go or generated at build time.

## Concept mapping

| Source framework | Golara |
|---|---|
| Facades (`Cache::get`, `Log::info`) | Package functions (`log.Info(ctx, ...)`, `events.Dispatch`) or application accessors (`app.Cache()`, `app.Storage()`) |
| `app()`, `resolve()` | `foundation.FromContext(ctx)`, `container.Make[T](app.Container())` |
| Container autowiring | Explicit factories (`container.Singleton`), or [`golara gen di`](deeper/container.md#generated-wiring-golara-gen-di) |
| Service providers | `foundation.Provider` with `Register` and an optional `Boot` |
| `$request` | `c *http.Ctx`, which is also the `context.Context` |
| Controllers returning responses | Handlers `func(c *http.Ctx) error` that write the response |
| Eloquent models | Strata models: structs with `//golara:model`, plus `golara gen models` |
| `Post::where(...)->get()` | `strata.Query[*Post](ctx).Where(...).Get(ctx)` |
| Blade (`.blade.php`) | Katana (`.katana.html`), same directives, Go expressions; `golara katana:convert` |
| `view('posts.index', $data)` | `c.View(200, "posts.index", data)` or the typed `http.RenderView` |
| `artisan` | Two tools: `golara` (create, generate, serve) and the application binary (`go run ./cmd/app migrate`) |
| `config/*.php` arrays | The `config` repository, set in `WithConfig` hooks; `config.Get[T]` |
| `env()` | `env.String`, `env.Int`, ... (only in configuration hooks) |
| Closures, macros | Functions, generics and methods on your own types |
| Exceptions, `abort(404)` | Returned errors; `errors.Abort(404)`, `errors.HTTP(status, msg)` |
| `App\Exceptions\Handler`, `withExceptions` | `WithExceptions(func(h *errors.Handler))` |
| Form requests | Structs with `Rules()` and `validation.Validated[T](c)` |
| Jobs (`ShouldQueue`) | Structs with `Handle(ctx) error`, registered with `queue.Register` |
| Events and listeners | Any value; `events.Listen`, `golara gen events` for discovery |
| Policies | `*Policy` types and `golara gen policies` |
| PHPUnit / Pest | `go test`, with the `gtest` package (`gtest.NewApp`, `app.Get(...)->AssertOk()`) |
| Carbon, `now()` | `time.Time`, `chrono.Now(ctx)` |
| Collections | `support/collection` (generic), `support/seq` for lazy ones |
| `Str::`, `Arr::` | `support/str`, `support/arr` |

## What is dropped, and why

- **`config:cache`, `route:cache`, `view:cache`, `event:cache`, `optimize`.** The application is compiled: routes and configuration are built once at boot, templates and event discovery are compiled into the binary. There is nothing to cache.
- **Macros (`Macroable`).** Go types cannot gain methods at run time. Write a function, or a type that wraps the framework's.
- **Runtime reflection: autowiring, method injection, implicit model binding by type-hint, attribute discovery.** Each is replaced by an explicit registration (`routebind.Model[*Post](r, "post")`, `container.Bind`) or by generated code (`gen di`, `gen events`, `gen policies`, `gen models`).
- **Magic attributes and accessors on models.** Fields are typed struct fields; computed attributes are methods (`appends=` adds them to JSON).
- **Dynamic `__call`-style APIs** (`whereTitle(...)`, `$user->posts`). Use `Where(PostColTitle, ...)` and the generated `UserRel.Posts`.
- **Mutable global state per request** (the `Context` facade, `Auth::setUser`). Request state lives in the context and the `*http.Ctx`.

## Porting checklist

1. Create the application: `golara new myapp --auth` (the `katana` stack has the starter kit's Tailwind pages; see [Starter kits](security/starter-kits.md)), and copy your `.env` values (the variable names are the same).
2. Port the configuration you changed from the defaults into `config/` hooks (`r.Set("services.stripe.key", env.String("STRIPE_KEY", ""))`).
3. Port the migrations: create each with `golara make:migration` and translate the blueprint calls (`$table->string('title')` becomes `t.String("title")`). The `migrations` table format is the same, so an existing database keeps its history.
4. Port the models: one struct per model with `//golara:model`, `db` tags for columns, `fillable:""` and `hidden:""`, `rel:"..."` for relations; run `golara gen models`.
5. Port the routes: `Route::get('/x', [C::class, 'm'])` becomes `r.Get("/x", C{}.M)`; names, groups, middleware aliases and resource routes keep their names. Register route model binding with `routebind.Model`.
6. Port the controllers to handlers, form requests to structs with `Rules()`, and policies to `*Policy` types (`golara gen policies`).
7. Convert the views: `golara katana:convert resources/views`, review the listed expressions, add `@props` to each view, then `golara gen views`.
8. Port jobs, events, listeners, mail and notifications; register jobs by name.
9. Port the tests to `go test` with `gtest`; assertion names are the same (`AssertOk`, `AssertSessionHasErrors`, `AssertDatabaseHas`).
10. Build, run `go test ./...`, deploy the binary.

## Side by side

A route and controller action:

```php
Route::get('/posts/{post}', [PostController::class, 'show'])->name('posts.show');

public function show(Post $post) {
    return view('posts.show', ['post' => $post]);
}
```

```go ignore
r.Get("/posts/{post}", controllers.PostController{}.Show).As("posts.show")

func (PostController) Show(c *http.Ctx) error {
	post, _ := routebind.Get[*models.Post](c, "post")
	return http.RenderView(c, 200, views.PostsShow, views.PostsShowData{Post: *post})
}
```

Validation:

```php
$data = $request->validate(['title' => 'required|max:255']);
```

```go
func store(c *http.Ctx) error {
	data, err := validation.ValidateRequest(c, validation.Rules{"title": "required|max:255"})
	if err != nil {
		return err
	}
	return c.JSON(201, data)
}
```

A query:

```php
$posts = Post::where('user_id', $id)->latest()->take(10)->get();
```

```go ignore
posts, err := strata.Query[*models.Post](ctx).Where(models.PostColUserID, id).Latest().Limit(10).Get(ctx)
```

A template:

```blade
@foreach ($posts as $post)
    <a href="{{ route('posts.show', $post) }}">{{ $post->title }}</a>
@endforeach
```

```html
@foreach(posts as post)
    <a href="/posts/{{ post.ID }}">{{ post.Title }}</a>
@endforeach
```

A test:

```php
$this->actingAs($user)->post('/posts', ['title' => 'Hi'])->assertRedirect('/posts');
```

```go ignore
app.ActingAs(user).Post("/posts", map[string]any{"title": "Hi"}).AssertRedirect("/posts")
```
