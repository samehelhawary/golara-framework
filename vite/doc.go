// Package vite integrates Vite-built assets with Katana views: the
// source framework's Vite class (@vite, @viteReactRefresh, @fonts).
//
// A [Vite] is configured once at boot ([New] with a [Config]) and is
// safe for concurrent use. While the Vite dev server runs (its hot file
// exists) tags point at the dev server; otherwise they come from the
// build manifest, with module preloads, stylesheets, integrity and
// prefetching of dynamic imports:
//
//	v := vite.New(vite.Config{AssetURL: "https://cdn.example.com"})
//	vite.SetDefault(v)
//
// Templates call [Render], [ReactRefresh] and [Fonts] (what @vite,
// @viteReactRefresh and @fonts compile to); they use the Vite of the
// writer's context ([WithVite]) or the default.
//
// What the source framework keeps on the Vite instance per request lives
// in the context here: the CSP nonce ([WithNonce], [UseCSPNonce]) and the
// assets preloaded so far ([WithPreloads]), which the
// AddLinkHeadersForPreloadedAssets middleware sends as Link headers.
package vite
