# Frontend assets

The `vite` package connects [Vite](https://vite.dev), the JavaScript and CSS bundler, to Katana views. A view names its entry points; the package prints the `<script>` and `<link>` tags for them. While the Vite dev server runs, the tags point at it, so the browser gets hot reloading. Otherwise they point at the built, versioned files listed in the build manifest.

The package only writes tags. Vite itself, with Laravel's Vite plugin, is installed and run with npm as in Laravel; the plugin writes the hot file and the manifest that this package reads.

## The smallest example

A layout asks for its entry points with `@vite`:

```html
<!DOCTYPE html>
<html>
<head>
    <title>{{ title }}</title>
    @vite(['resources/css/app.css', 'resources/js/app.js'])
</head>
<body>
    {{ slot }}
</body>
</html>
```

With `npm run dev` running, this prints the dev server's client and the two entries from it. After `npm run build` it prints the stylesheet, the module script and the preloads of the chunks they import, read from `public/build/manifest.json`.

The application builds its Vite at boot; `app.Vite()` returns it. It reads the hot file and the manifest from the application's public directory and takes the base URL of built assets from `ASSET_URL` (`app.asset_url`). In production it does not look for the hot file.

## Configuration

To set other options, build a `*vite.Vite` from a `vite.Config` and make it the default in a service provider:

```go
type ViteServiceProvider struct{}

func (ViteServiceProvider) Register(ctx context.Context, app *foundation.App) error {
	vite.SetDefault(vite.New(vite.Config{
		PublicPath:     app.PublicPath(),
		BuildDirectory: "dist",
		AssetURL:       config.Get[string](app.Config(), "app.asset_url"),
		NoHotFile:      app.IsProduction(),
	}))
	return nil
}

func (ViteServiceProvider) Boot(ctx context.Context, app *foundation.App) error { return nil }
```

Every field has a default, so set only what differs:

| Field | Default | Meaning |
|---|---|---|
| `PublicPath` | `public` | The public directory |
| `BuildDirectory` | `build` | The build directory under `PublicPath` |
| `ManifestFilename` | `manifest.json` | The build manifest, in the build directory |
| `HotFile` | `PublicPath/hot` | The file the dev server writes its URL to |
| `NoHotFile` | `false` | Never look for the hot file, and [keep the manifest](#the-manifest) after the first read |
| `AssetURL` | | The base URL of built assets, such as a CDN; empty serves them from the site root |
| `AssetPath` | | A function from a path under the public directory to its URL, used instead of `AssetURL` |
| `EntryPoints` | | The entries printed by a bare `@vite` |
| `IntegrityKey`, `NoIntegrity` | `integrity` | See [Subresource integrity](#subresource-integrity) |
| `ScriptAttributes`, `StyleAttributes`, `PreloadAttributes` | | See [Tag attributes](#tag-attributes) |
| `Prefetch` | none | See [Prefetching](#prefetching) |
| `FontsManifestFilename` | `fonts-manifest.json` | The manifest `@fonts` reads |

A `Vite` is immutable and safe for concurrent use. The package does not serve the files: `public/build` is served like the other [static files](../getting-started/serving.md#static-files).

## The dev server and the hot file

The dev server writes its URL into the hot file when it starts and removes the file when it stops. The package checks for the file on every render: when it exists, tags point at the dev server and the manifest is not read.

That check is a file system call per render. In production set `NoHotFile`, as in the example above, so that tags always come from the manifest. `v.IsRunningHot()` and `v.DevServerURL()` tell which mode is active.

## The manifest

`npm run build` writes the built files and `manifest.json` into the build directory. The manifest maps each entry point to its versioned file, its CSS and the chunks it imports. It is parsed on first use and cached.

A new build gives the files new names and deletes the old ones. In development the next page uses the new files: the manifest is read again when it has changed. With `NoHotFile`, as in production, it stays in memory, so restart the application after a build, as a deployment does, or call `v.Flush()`.

An entry that is not in the manifest fails the render, and a missing manifest gives an error that matches `vite.ErrManifestNotFound`:

```go
func assetInfo(v *vite.Vite) error {
	m, err := v.Manifest()
	if errors.Is(err, vite.ErrManifestNotFound) {
		return errors.New("run npm run build first")
	}
	if err != nil {
		return err
	}
	if chunk, ok := m.Get("resources/js/app.js"); ok {
		_ = chunk.File() // "assets/app-4ed993c7.js"
	}

	url, err := v.Asset("resources/images/logo.png") // the URL of a built file
	if err != nil {
		return err
	}
	_ = url
	return nil
}
```

`v.Asset` gives the URL of any file Vite processed, and `v.Content` its bytes. `v.ManifestHash()` changes when the build changes.

## Directives

| Directive | Prints |
|---|---|
| `@vite('resources/js/app.js')` | The tags of one entry |
| `@vite(['resources/css/app.css', 'resources/js/app.js'])` | The tags of several entries |
| `@vite('resources/js/admin.js', 'admin')` | The same, from the build directory `public/admin` |
| `@vite` | The tags of `Config.EntryPoints` |
| `@viteReactRefresh` | The React Refresh preamble while the dev server runs; put it before `@vite` |
| `@fonts`, `@fonts(['Inter'])` | The font preloads and the `@font-face` style of the fonts manifest, for all fonts or the named ones |

They compile to `vite.Render`, `vite.ReactRefresh` and `vite.Fonts`, which use the `Vite` stored in the context with `vite.WithVite`, or else the default. Go code that needs the tags as a value calls `v.Tags(ctx, entries)`.

## Preloading

In build mode `@vite` prints a `<link rel="modulepreload">` for each entry and each chunk it imports, and a stylesheet preload for their CSS, before the tags themselves.

The `AddLinkHeadersForPreloadedAssets` middleware also announces these assets in a `Link` response header, so the browser can start fetching before it parses the page. The argument caps how many are sent; 0 sends all:

```go
func App() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithMiddleware(func(m *foundation.Middleware) {
			m.Append(middleware.AddLinkHeadersForPreloadedAssets(10))
		})
}
```

### Prefetching

`Config.Prefetch` makes the page fetch the chunks its entries import dynamically (the other pages of a single-page application, for example) once it has loaded:

```go
v := vite.New(vite.Config{
	Prefetch: vite.Prefetch{Strategy: vite.PrefetchWaterfall, Concurrency: 3},
})
```

`PrefetchWaterfall` loads `Concurrency` assets at a time (3 by default). `PrefetchAggressive` requests all of them at once. `Event` names the window event that starts prefetching, `load` by default.

## Content Security Policy nonce

A nonce stored in the request's context is added to every tag the package prints. `vite.UseCSPNonce` generates one; `vite.WithNonce` uses yours. Set it in a middleware, and send the same value in the policy header:

```go
func AddCSP(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		ctx, nonce := vite.UseCSPNonce(c.R.Context())
		c.R = c.R.WithContext(ctx)
		c.W.Header().Set("Content-Security-Policy", "script-src 'nonce-"+nonce+"'")
		return next(c)
	}
}
```

`vite.Nonce(ctx)` returns the nonce, for inline scripts of your own.

## Subresource integrity

When a chunk of the manifest has an `integrity` key, written by a Vite plugin that computes the hashes, the tags carry it as the `integrity` attribute. `Config.IntegrityKey` names another manifest key, and `Config.NoIntegrity` turns the attribute off.

## Tag attributes

`ScriptAttributes`, `StyleAttributes` and `PreloadAttributes` add attributes to the generated tags. Each is a list of functions that receive the entry's source path, its URL, its manifest chunk and the manifest; `vite.Static` wraps a fixed list:

```go
v := vite.New(vite.Config{
	ScriptAttributes: []vite.AttrsFunc{
		vite.Static(vite.Attrs{{Key: "data-turbo-track", Value: "reload"}, vite.Flag("async")}),
		func(src, url string, chunk vite.Chunk, manifest *vite.Manifest) vite.Attrs {
			if src == "resources/js/analytics.js" {
				return vite.Attrs{{Key: "defer", Value: true}}
			}
			return nil
		},
	},
	PreloadAttributes: []vite.PreloadAttrsFunc{
		func(src, url string, chunk vite.Chunk, manifest *vite.Manifest) (vite.Attrs, bool) {
			return nil, src != "resources/js/admin.js" // false: no preload for this one
		},
	},
})
```

A string or number value is written as `key="value"`, `true` as the bare key, and `false` or `nil` leaves the attribute out. While the dev server runs, `chunk` and `manifest` are nil.

## Testing

A test that renders a page fails when the assets are not built, because there is no manifest. `vite.Fake(t)` installs a `Vite` that prints nothing and resolves every asset to an empty string, until the test ends. Call it before or after booting the application with `gtest.NewApp`: an application booted while a fake is installed keeps the fake as its `Vite`.

```go
func TestHomePage(t *testing.T) {
	vite.Fake(t)

	html, err := view.RenderString(context.Background(), "welcome", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = html // the page, without asset tags
}
```

`Fake` replaces the process-wide default, so do not use it in parallel tests. `vite.NewFake()` returns the same kind of `Vite` without installing it; pass it to one context with `vite.WithVite`:

```go
ctx := vite.WithVite(context.Background(), vite.NewFake())
html, err := view.RenderString(ctx, "welcome", nil)
```

## Related

- [Views](views.md): layouts and directives
- [Middleware](middleware.md): registering the preload and CSP middleware
- [Serving](../getting-started/serving.md#static-files): serving `public/`
- [Deployment](../getting-started/deployment.md): what to ship

Package reference: [vite](https://pkg.go.dev/github.com/samehelhawary/golara-framework/vite)
