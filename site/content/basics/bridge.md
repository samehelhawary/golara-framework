# Bridge

Golara Bridge builds single-page applications with React, Vue or Svelte while keeping the routing, controllers, middleware, validation and sessions on the server. A controller answers with a page, a frontend component and its props, instead of a view. The browser loads the application once, and from then on the Bridge client turns each link click and form submission into an XHR. The server answers it with the next page as JSON, and the client swaps the component and updates the browser history. There is no API to design and no client-side router.

The server side is the `bridge` package. The clients are npm packages: `@golara/bridge` holds the protocol, and `@golara/bridge-react`, `@golara/bridge-vue` and `@golara/bridge-svelte` hold the components and hooks for each framework.

To start with a working application, use a [starter kit](../security/starter-kits.md#the-react-vue-and-svelte-stacks): `golara new blog --auth=react` (or `vue`, `svelte`) writes the login, registration and profile pages as Bridge pages.

## Rendering pages

```go
func showPost(c *http.Ctx) error {
	return bridge.Render(c, "Posts/Show", bridge.Props{
		"post": map[string]any{"id": 1, "title": "Hello"},
	})
}
```

`bridge.Render` sends the component name and its props. The client resolves the name to a component, here `resources/js/Pages/Posts/Show.jsx` (or `.vue`, `.svelte`), and renders it with the props. Props are anything `encoding/json` encodes, such as Strata models: their `hidden` fields stay out, as in any JSON response.

### The root view

The first visit gets HTML: the root view, a Katana view called `app` (set `Config.RootView` for another). It loads the scripts and prints the page in the `data-page` attribute of the element the client mounts on:

```html
@props(page string)
<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
@viteReactRefresh
@vite(["resources/js/app.jsx"])
</head>
<body>
<div id="app" data-page="{{ page }}"></div>
</body>
</html>
```

`@viteReactRefresh` is for React only: while `npm run dev` runs, React's Vite plugin needs it before the scripts load, or pages fail with "can't detect preamble". Vue and Svelte leave it out.

### Shared props

Some props belong to every page, such as the signed-in user or a flash message. Return them from `Config.Share`, or add them for one request with `bridge.Share`, typically in a middleware:

```go
func shareUser(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		u, _ := auth.User(c)
		bridge.Share(c, bridge.Props{"auth": map[string]any{"user": u}})
		return next(c)
	}
}
```

A page's own props win over shared ones, and `bridge.Share` wins over `Config.Share`.

### Validation errors

Every page has an `errors` prop: the validation errors of the request that redirected to it, with the first message of each field. A form posts with the client, and a failed validation redirects back as it does for any form. The page that follows shows the messages from `errors`, and the client keeps the form's state.

When a page has several forms, give each form an error bag (`errorBag` in the client, which sends the `X-Bridge-Error-Bag` header), and `errors` holds that form's messages under its name, so the other forms don't show them. The server needs nothing more: the errors of a form request, flashed into the default bag, come under the name the form gave. A controller can also flash them under the name itself, with `WithErrors(errs, "createPost")`.

### Lazy, optional and always props

A prop can be a function, which runs only when the prop is sent: `func() any`, `func() (any, error)`, `func(*http.Ctx) any` or `func(*http.Ctx) (any, error)`. A partial reload that asks for other props never computes it.

```go
func listUsers(c *http.Ctx) error {
	return bridge.Render(c, "Users/Index", bridge.Props{
		"users": func(c *http.Ctx) (any, error) { return loadUsers(c) },
		// Only when a partial reload asks for "stats".
		"stats": bridge.Optional(func(c *http.Ctx) (any, error) { return loadStats(c) }),
		// Even when a partial reload leaves it out.
		"flash": bridge.Always("saved"),
	})
}
```

<!-- go:prelude
func loadUsers(c *http.Ctx) (any, error) { return nil, nil }
func loadStats(c *http.Ctx) (any, error) { return nil, nil }
-->

### Leaving the application

`bridge.Location(c, url)` sends the browser to a page outside the single-page application, such as a payment provider's, with a full page load. A Bridge visit gets a 409 with `X-Bridge-Location`, which the client follows with `window.location`, and a plain request gets a redirect.

## The middleware

Add `bridge.Middleware` to the `web` group, after the session middleware:

```go
func configure(b *foundation.Builder) *foundation.Builder {
	return b.WithMiddleware(func(m *foundation.Middleware) {
		m.WebAppend(bridge.Middleware)
	})
}
```

It handles the protocol for the routes it wraps:

- **Asset version.** A visit made by a client loaded with another version of the assets (after a deploy) gets a 409 with `X-Bridge-Location`, so the client reloads the page and gets the new scripts. The flashed session data is kept for that reload.
- **Redirects.** A 302 after a `PUT`, `PATCH` or `DELETE` becomes a 303, so the browser follows it with a `GET`.
- **Caching.** Responses carry `Vary: X-Bridge`, because the same URL answers with HTML or JSON.

## Bridge pages next to Katana pages

One application can have both, such as Katana pages for customers and a React area for managers. Give the area its own entry points and root view, so neither side loads the other's scripts and styles:

- Add the area's CSS and JavaScript files to `input` in `vite.config.js`, next to the Katana ones, and the framework's plugin, such as `react()`.
- Name them in the `@vite` directive of the root view, `resources/views/app.katana.html`. The Katana layout keeps its own.
- Put the area's routes in a group with the Bridge middleware, so the Katana pages don't run it.

To go from a Bridge page to a Katana page, use a plain `<a href>`: a `Link` expects a Bridge page.

A Bridge visit can still end at a Katana page by a redirect. The usual case is a session that has expired: the `auth` middleware redirects to a Katana login page, and the client shows it in a dialog, because it is not a Bridge page. Answer such a visit with a full page load:

```go
// LeaveBridge loads the Katana pages in full when a Bridge visit
// arrives at one. The Bridge pages are under /manager.
func LeaveBridge(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		path := c.Path() // without the leading slash
		if c.Method() != "GET" || !bridge.IsBridge(c) || path == "manager" || strings.HasPrefix(path, "manager/") {
			return next(c)
		}
		// Keep the flashed messages for the request that follows.
		if s := c.Session(); s != nil {
			s.Reflash()
		}
		return bridge.Location(c, c.FullURL())
	}
}
```

Add it to the `web` group with `m.WebAppend(LeaveBridge)`, so it also sees the redirects.

## Configuration

```go
func boot() {
	bridge.SetDefault(bridge.New(bridge.Config{
		RootView: "app",
		Version:  func(*http.Ctx) string { return "2026-12-15" },
		Share: func(c *http.Ctx) (bridge.Props, error) {
			return bridge.Props{"appName": "Blog"}, nil
		},
	}))
}
```

| Field | Default | Does |
|---|---|---|
| `RootView` | `app` | The Katana view of the first visit, rendered with the prop `page` |
| `Version` | The hash of the Vite build manifest; empty while the Vite dev server runs | The asset version a client must have |
| `Share` | None | Props for every page |
| `SSR` | Off, unless `BRIDGE_SSR_ENABLED` is true | Renders first visits on a server; see [Server-side rendering](#server-side-rendering) |

Call `bridge.SetDefault` in a service provider's `Boot`. The package functions `Render` and `Middleware` use the default Bridge.

## The client

Install the package for your framework. It brings `@golara/bridge`, the protocol, with it:

```sh
npm install @golara/bridge-react   # or @golara/bridge-vue, @golara/bridge-svelte
```

### Starting the application

`resources/js/app.jsx` reads the page from the root view, resolves its component and mounts the application:

```jsx
import { createRoot } from 'react-dom/client';
import { createBridgeApp, resolvePageComponent } from '@golara/bridge-react';

createBridgeApp({
    resolve: (name) => resolvePageComponent(`./Pages/${name}.jsx`, import.meta.glob('./Pages/**/*.jsx')),
    title: (title) => `${title} - Blog`,
    setup: ({ el, App, props }) => createRoot(el).render(<App {...props} />),
});
```

With Vue, `setup` mounts the `App` and installs the `plugin`, which registers `Link` and `Head` globally:

```js
import { createApp, h } from 'vue';
import { createBridgeApp, resolvePageComponent } from '@golara/bridge-vue';

createBridgeApp({
    resolve: (name) => resolvePageComponent(`./Pages/${name}.vue`, import.meta.glob('./Pages/**/*.vue')),
    setup: ({ el, App, props, plugin }) => createApp({ render: () => h(App, props) }).use(plugin).mount(el),
});
```

With Svelte, leave `setup` out and `createBridgeApp` mounts the application on the element.

`createBridgeApp` takes:

| Option | Does |
|---|---|
| `resolve` | Turns a component name into the component, or a module whose default export it is |
| `setup` | Mounts the `App` on `el` with `props` |
| `id` | The id of the element with `data-page`; `app` by default |
| `title` | Builds the document title from the title a page gives `Head` |
| `progress` | The progress bar shown during slow visits: `{ delay, color }`, or `false` for none |

### Pages and layouts

A page component gets the props as its props. A page can name a layout that stays mounted from page to page, so its state, such as an open menu, survives the visits. In React the layout is a function, and in Vue it is a component or a list of components, outermost first:

```jsx
export default function Show({ post }) {
    return <article><Head title={post.title} /><h1>{post.title}</h1></article>;
}

Show.layout = (page) => <AppLayout>{page}</AppLayout>;
```

`usePage()` returns the current page, with its `component`, `props`, `url` and `version`: the place to read shared props such as `auth.user`. In Vue it is reactive. In Svelte the page is the store `page`, read as `$page.props`.

### Links

`Link` renders an `a` that visits its `href` with the client instead of loading the page. A click with a modifier key, or on a link with a `target`, is left to the browser:

```jsx
<Link href="/posts">Posts</Link>
<Link href="/logout" method="post">Log out</Link>
<Link href="/posts?page=2" preserveScroll only={['posts']}>Next</Link>
```

A link with a method other than `get` renders a `button`; `as` chooses the element. Links take the visit options below. In Svelte, the action `use:link` makes any `a` or `button` such a link: `<a href="/posts" use:link>`.

### Forms

`useForm` holds a form's data, its validation errors and its submission:

```jsx
export default function Create() {
    const form = useForm({ title: '', body: '' });

    function submit(e) {
        e.preventDefault();
        form.post('/posts', { onSuccess: () => form.reset() });
    }

    return (
        <form onSubmit={submit}>
            <input value={form.data.title} onChange={(e) => form.setData('title', e.target.value)} />
            {form.errors.title && <p>{form.errors.title}</p>}
            <button disabled={form.processing}>Save</button>
        </form>
    );
}
```

In Vue the form is reactive, so `v-model="form.data.title"` binds a field. In Svelte it is a store: `bind:value={$form.data.title}`, `$form.errors.title`, `$form.post('/posts')`.

| Member | Is |
|---|---|
| `data`, `setData(key, value)`, `setData({...})` | The field values |
| `errors`, `hasErrors` | The messages of the last submission, by field |
| `processing` | True while the form is submitting |
| `wasSuccessful`, `recentlySuccessful` | The last submission succeeded; `recentlySuccessful` turns false after two seconds, for a "Saved." message |
| `isDirty` | The data differ from the defaults |
| `reset(...fields)`, `setDefaults()` | Restores the defaults, or makes the current data the defaults |
| `clearErrors(...fields)`, `setError(field, message)` | Change the errors |
| `transform(fn)` | Changes the data before it is sent |
| `submit(method, url)`, `get`, `post`, `put`, `patch`, `delete`, `cancel` | Submit the form |

A form with a file is sent as `multipart/form-data`, and a `PUT`, `PATCH` or `DELETE` with a file is sent as a `POST` with a `_method` field, which the router reads as the method.

### Visits from code

The `router` makes the same visits as links and forms:

```js
import { router } from '@golara/bridge';

router.visit('/posts', { method: 'get', data: { q: 'go' } });
router.post('/posts', { title: 'Hello' }, { onSuccess: (page) => {} });
router.delete(`/posts/${id}`, { preserveScroll: true });
router.reload({ only: ['notifications'] });
```

| Option | Does |
|---|---|
| `method`, `data` | The request; a `get` puts the data in the query string |
| `replace` | Replaces the history entry instead of adding one |
| `preserveState` | Keeps the component's state when the next page has the same component; `'errors'` keeps it only when there are errors. Forms and non-`get` links keep it by default |
| `preserveScroll` | Keeps the scroll position; `'errors'` keeps it only when there are errors |
| `only`, `except` | A partial reload of these props; the other props keep their values |
| `errorBag` | The error bag of the form, for a page with several forms |
| `headers` | More request headers |
| `onBefore`, `onStart`, `onSuccess`, `onError`, `onCancel`, `onFinish` | Callbacks; `onBefore` returning `false` cancels the visit |

A new visit cancels the visit in progress. `router.on('navigate', (page) => {})` listens to the router's events, which are also dispatched on `document` as `bridge:before`, `bridge:start`, `bridge:success`, `bridge:error`, `bridge:invalid`, `bridge:exception`, `bridge:cancel`, `bridge:finish` and `bridge:navigate`. A listener of `before` or `invalid` that returns `false` cancels it.

A response that is not a page, such as the error page of an exception in development, is shown in a dialog over the application. Escape or a click closes it.

### The document title

`Head` sets the document title through the `title` option of `createBridgeApp`: `<Head title="Posts" />` gives "Posts - Blog".

## Server-side rendering

Without server-side rendering, the first visit gets an empty element, and the page appears once its JavaScript has loaded and run. With it, a Node server renders the page's components, the root view prints their HTML, and the client hydrates it instead of rendering it again. The page shows before the scripts load, and search engines and link previews see its content. Later visits are rendered by the client, as always.

The starter kits are ready for it. `npm run build` builds the browser assets and also `bootstrap/ssr/ssr.js`, the server's bundle. To use it:

```sh
npm run build
golara bridge:start-ssr   # or go run ./cmd/app bridge:start-ssr
```

and in `.env`:

```sh
BRIDGE_SSR_ENABLED=true
```

`bridge:start-ssr` runs the bundle with Node (`--runtime` for another runtime) until Ctrl+C, and `bridge:stop-ssr` stops it. Restart it after each build. In production, run it next to the application under a process manager, such as a systemd unit or a container. With [`golara dock`](../getting-started/dock.md), `golara dock:add ssr` runs it in a container.

When the server is down, slow or fails to render a page, the application does not fail: the page goes out without the rendered HTML, the client renders it, and the error is reported to the exception handler.

| `.env` | Default | Does |
|---|---|---|
| `BRIDGE_SSR_ENABLED` | `false` | Sends first visits to the server |
| `BRIDGE_SSR_URL` | `http://127.0.0.1:13714` | The server's address; its port is the one `bridge:start-ssr` listens on |
| `BRIDGE_SSR_BUNDLE` | `bootstrap/ssr/ssr.js` | The bundle `bridge:start-ssr` runs |
| `BRIDGE_SSR_TIMEOUT` | `3s` | How long a first visit waits for its render, as `500ms` or a number of seconds. While the server is down or restarting, as during a deploy, each first visit waits this long before the client renders the page |

A `Bridge` built with `bridge.New` sets `Config.SSR` itself. Timeout is 3 seconds when left at zero:

```go
func bootSSR() {
	bridge.SetDefault(bridge.New(bridge.Config{
		SSR: bridge.SSR{URL: bridge.DefaultSSRURL, Timeout: 2 * time.Second},
	}))
}
```

A page that cannot render on the server, such as one that reads `window` while rendering, calls `bridge.WithoutSSR(c)` before `bridge.Render`: the client renders it.

### The root view of a rendered page

The root view gets two more props when the page was rendered: `ssrHead`, the elements for the head (the page's `<title>`), and `ssrBody`, the HTML for the element the client mounts on:

```html
@props(page string, ssrHead string = "", ssrBody string = "")
<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
@if(ssrHead != "")
{!! ssrHead !!}
@else
<title>{{ config("app.name") }}</title>
@endif
@viteReactRefresh
@vite(["resources/js/app.jsx"])
</head>
<body>
<div id="app" data-page="{{ page }}">{!! ssrBody !!}</div>
</body>
</html>
```

### The bundle

`resources/js/ssr.jsx` (or `ssr.js`) starts the server with `createServer`, and renders each page with `createBridgeApp`, given the page and the framework's render function:

```jsx
import { renderToString } from 'react-dom/server';
import { createBridgeApp, resolvePageComponent } from '@golara/bridge-react';
import { createServer } from '@golara/bridge-react/server';

createServer((page) =>
    createBridgeApp({
        page,
        render: renderToString,
        title: (title) => `${title} - Blog`,
        resolve: (name) => resolvePageComponent(`./Pages/${name}.jsx`, import.meta.glob('./Pages/**/*.jsx', { eager: true })),
        setup: ({ App, props }) => <App {...props} />,
    }),
);
```

With Vue, `render` is `renderToString` from `vue/server-renderer` and `setup` returns `createSSRApp({ render: () => h(App, props) }).use(plugin)`. With Svelte, `render` is `render` from `svelte/server`, and there is no `setup`. `vite.config.js` names the bundle's entry point in the `ssr` option of the Golara plugin, and `vite build --ssr` builds it.

In the browser, `app.jsx` hydrates the page when the server rendered it: `el.hasChildNodes() ? hydrateRoot(el, <App {...props} />) : createRoot(el).render(<App {...props} />)`. Vue uses `createSSRApp` instead of `createApp` in the same case, and Svelte's `createBridgeApp` hydrates on its own.

Components render on the server as in the browser, without `window` or `document`. Keep code that uses them in effects (`useEffect`, `onMounted`, `$effect`), which run only in the browser. Elements a Vue component teleports to `<body>` are not part of the rendered HTML, so render the `Teleport` once the component is mounted, as the starter kits' `Modal` does.

### The SSR server's protocol

The application posts the page object to `POST /render` and gets back `{"head": [...], "body": "..."}`, or an error status. `GET /health` answers `{"status": "OK"}`, and `GET /shutdown` stops the server. A server for another framework needs nothing else.

## Testing

`AssertBridge` checks the component of a page and, optionally, some of its props, by dotted path. It reads the JSON of a Bridge visit or the root view's page on a first visit:

```go
func TestPostsPage(t *testing.T) {
	app := gtest.NewApp(t, configureApp)

	app.Get("/posts/1").
		AssertOk().
		AssertBridge("Posts/Show", map[string]any{"post.title": "Hello"}).
		AssertBridgeMissing("post.password")
}
```

<!-- go:prelude
func configureApp() *foundation.Builder { return nil }
-->

Props are compared as JSON, so `2` equals `2.0`. `BridgePage` returns the whole page for other checks.

## The protocol

This is what the clients implement. A client for another framework needs nothing else.

### The page object

| Field | Holds |
|---|---|
| `component` | The component name, such as `Posts/Show` |
| `props` | The props, with `errors` always present |
| `url` | The path and query string of the page |
| `version` | The asset version |

### Requests

| Header | Sent by | Means |
|---|---|---|
| `X-Bridge: true` | Client | A Bridge visit, made with XHR; the response is the page as JSON |
| `X-Bridge-Version` | Client | The asset version of the page the client was loaded with |
| `X-Bridge-Partial-Component` | Client | A partial reload of this component; the next two headers apply only when it is the page's component |
| `X-Bridge-Partial-Data` | Client | The props to send, separated by commas; `Always` props are sent too |
| `X-Bridge-Partial-Except` | Client | The props to leave out |
| `X-Bridge-Error-Bag` | Client | The error bag whose errors `errors` holds, under its name |
| `X-Requested-With: XMLHttpRequest` | Client | Marks the request as XHR |

The client sends `Accept: text/html, application/xhtml+xml`, so a failed validation redirects back instead of answering with JSON.

### Responses

| Response | Means | The client |
|---|---|---|
| 200 with `X-Bridge: true` and the page as JSON | The next page | Renders the component and pushes `url` to the history (or replaces it) |
| 302 or 303 | A redirect | The browser follows it with the XHR; the client renders the page at its end |
| 409 with `X-Bridge-Location` | A full page load is needed: another asset version, or `bridge.Location` | Sets `window.location` to the header's URL |
| Any other response | Not a page, such as an error page | Shows it in a dialog in development |

The first visit is a normal request. Its response is HTML in which the root view prints the page object in `data-page`, and the client starts from there. When the user goes back or forward, the client renders the page it stored in `history.state`, without a request.

API reference: [`bridge`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/bridge).
