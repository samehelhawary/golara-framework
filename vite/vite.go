package vite

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/str"
)

// PrefetchStrategy selects how dynamic imports of the entry points are
// prefetched once the page has loaded.
type PrefetchStrategy uint8

const (
	// PrefetchNone does not prefetch (the default).
	PrefetchNone PrefetchStrategy = iota
	// PrefetchWaterfall loads Concurrency assets at a time, starting the
	// next one as each finishes (usePrefetchStrategy('waterfall')).
	PrefetchWaterfall
	// PrefetchAggressive adds every asset at once
	// (usePrefetchStrategy('aggressive')).
	PrefetchAggressive
)

// Prefetch configures prefetching (the source framework's prefetch()).
type Prefetch struct {
	Strategy PrefetchStrategy
	// Concurrency is how many assets the waterfall loads at a time;
	// 0 means 3.
	Concurrency int
	// Event is the window event that starts prefetching; "" means "load".
	Event string
}

// AttrsFunc returns extra attributes for a script, stylesheet or preload
// tag (useScriptTagAttributes and friends). src is the manifest key of
// the chunk (the entry path while hot, "fonts" for font preloads); url is
// the asset URL; chunk and manifest are nil while hot and for fonts.
type AttrsFunc func(src, url string, chunk Chunk, manifest *Manifest) Attrs

// PreloadAttrsFunc is an AttrsFunc for preload tags that can suppress the
// preload by returning false.
type PreloadAttrsFunc func(src, url string, chunk Chunk, manifest *Manifest) (Attrs, bool)

// Static returns an AttrsFunc that always returns attrs (the source
// framework's array form of useScriptTagAttributes).
func Static(attrs Attrs) AttrsFunc {
	return func(string, string, Chunk, *Manifest) Attrs { return attrs }
}

// StaticPreload returns a PreloadAttrsFunc that always returns attrs.
func StaticPreload(attrs Attrs) PreloadAttrsFunc {
	return func(string, string, Chunk, *Manifest) (Attrs, bool) { return attrs, true }
}

// Config configures a Vite. The zero value works for an application run
// from its base directory with assets served from the site root.
type Config struct {
	// PublicPath is the public directory; "" means "public".
	PublicPath string
	// BuildDirectory is the build directory under PublicPath; "" means
	// "build".
	BuildDirectory string
	// HotFile is the file the dev server writes its URL to; "" means
	// PublicPath/hot.
	HotFile string
	// NoHotFile skips looking for the hot file, so tags always come from
	// the build manifest. Set it in production: the check is a file
	// system stat on every render (about 1µs on Linux, 25µs on Windows).
	// It also keeps a manifest in memory after the first read; without
	// it, a manifest that a new build replaced is read again.
	NoHotFile bool
	// ManifestFilename is the build manifest's name; "" means
	// "manifest.json".
	ManifestFilename string
	// FontsManifestFilename is the fonts manifest's name; "" means
	// "fonts-manifest.json".
	FontsManifestFilename string
	// AssetURL is the base URL of built assets (the source framework's
	// app.asset_url); "" serves them from the site root.
	AssetURL string
	// AssetPath, when set, turns a path under the public directory into
	// its URL instead of AssetURL (createAssetPathsUsing).
	AssetPath func(path string) string
	// IntegrityKey is the manifest key holding a chunk's subresource
	// integrity hash; "" means "integrity".
	IntegrityKey string
	// NoIntegrity disables integrity attributes (useIntegrityKey(false)).
	NoIntegrity bool
	// EntryPoints are rendered when Render is given nil entries
	// (withEntryPoints).
	EntryPoints []string
	// ScriptAttributes, StyleAttributes and PreloadAttributes add
	// attributes to the generated tags, in order; later ones win.
	ScriptAttributes  []AttrsFunc
	StyleAttributes   []AttrsFunc
	PreloadAttributes []PreloadAttrsFunc
	// Prefetch configures prefetching of dynamic imports.
	Prefetch Prefetch
}

// Vite renders the tags of Vite-built assets. It is immutable once
// created and safe for concurrent use; parsed manifests are cached.
type Vite struct {
	cfg       Config
	fake      bool
	manifests sync.Map // path → cached[*Manifest]
	fonts     sync.Map // path → cached[*fontsManifest] (build mode only)
}

// New returns a Vite for cfg, with its defaults filled in.
func New(cfg Config) *Vite {
	if cfg.PublicPath == "" {
		cfg.PublicPath = "public"
	}
	if cfg.BuildDirectory == "" {
		cfg.BuildDirectory = "build"
	}
	if cfg.HotFile == "" {
		cfg.HotFile = filepath.Join(cfg.PublicPath, "hot")
	}
	if cfg.ManifestFilename == "" {
		cfg.ManifestFilename = "manifest.json"
	}
	if cfg.FontsManifestFilename == "" {
		cfg.FontsManifestFilename = "fonts-manifest.json"
	}
	if cfg.IntegrityKey == "" {
		cfg.IntegrityKey = "integrity"
	}
	if cfg.Prefetch.Concurrency <= 0 {
		cfg.Prefetch.Concurrency = 3
	}
	if cfg.Prefetch.Event == "" {
		cfg.Prefetch.Event = "load"
	}
	cfg.EntryPoints = append([]string(nil), cfg.EntryPoints...)
	cfg.ScriptAttributes = append([]AttrsFunc(nil), cfg.ScriptAttributes...)
	cfg.StyleAttributes = append([]AttrsFunc(nil), cfg.StyleAttributes...)
	cfg.PreloadAttributes = append([]PreloadAttrsFunc(nil), cfg.PreloadAttributes...)
	return &Vite{cfg: cfg}
}

// NewFake returns a Vite that renders nothing and resolves every asset to
// "" (the source framework's withoutVite), for tests of pages whose
// assets are not built. Fake installs one as the default.
func NewFake() *Vite { return &Vite{cfg: New(Config{}).cfg, fake: true} }

// IsFake reports whether v is a fake (NewFake).
func (v *Vite) IsFake() bool { return v.fake }

// Fake makes a NewFake Vite the default until the test ends and returns
// it. An application booted while it is the default keeps it, so Fake
// works before and after the test boots the application. It is
// process-wide: not for parallel tests.
func Fake(t support.TB) *Vite {
	t.Helper()
	f := NewFake()
	prev := SetDefault(f)
	t.Cleanup(func() { SetDefault(prev) })
	return f
}

// Config returns the configuration, with defaults filled in.
func (v *Vite) Config() Config { return v.cfg }

// HotFile returns the path of the dev server's hot file.
func (v *Vite) HotFile() string { return v.cfg.HotFile }

// IsRunningHot reports whether the dev server is running (its hot file
// exists).
func (v *Vite) IsRunningHot() bool {
	if v.fake || v.cfg.NoHotFile {
		return false
	}
	fi, err := os.Stat(v.cfg.HotFile)
	return err == nil && fi.Mode().IsRegular()
}

// DevServerURL returns the dev server's URL, "" when it is not running.
func (v *Vite) DevServerURL() string {
	if !v.IsRunningHot() {
		return ""
	}
	return v.devServerURL()
}

func (v *Vite) devServerURL() string {
	b, err := os.ReadFile(v.cfg.HotFile)
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(b), " \t\n\r\x00\x0B")
}

func (v *Vite) hotAsset(dev, asset string) string { return dev + "/" + asset }

// assetPath turns a path under the public directory into its URL.
func (v *Vite) assetPath(path string) string {
	if v.cfg.AssetPath != nil {
		return v.cfg.AssetPath(path)
	}
	return strings.TrimRight(v.cfg.AssetURL, "/") + "/" + strings.TrimLeft(path, "/")
}

func (v *Vite) publicPath(path string) string {
	return filepath.Join(v.cfg.PublicPath, filepath.FromSlash(path))
}

func (v *Vite) buildDir(dir []string) string {
	if len(dir) > 0 && dir[0] != "" {
		return dir[0]
	}
	return v.cfg.BuildDirectory
}

// cached is a parsed manifest and the state of its file when it was read.
type cached[M any] struct {
	manifest M
	modTime  time.Time
	size     int64
}

// load returns the manifest at path from cache, or parses it with parse
// and caches it. Unless keep is set, it parses a file that has changed
// since it was cached again: "npm run build" gives the assets new names
// and deletes the old ones while the application runs.
func load[M any](cache *sync.Map, path string, keep bool, parse func() (M, error)) (M, error) {
	old, ok := cache.Load(path)
	if ok && keep {
		return old.(cached[M]).manifest, nil
	}
	// The state is taken before the file is read: a build that replaces
	// it in between makes the next call read it again.
	var now cached[M]
	if info, err := os.Stat(path); err == nil {
		now.modTime, now.size = info.ModTime(), info.Size()
		if ok {
			if c := old.(cached[M]); c.size == now.size && c.modTime.Equal(now.modTime) {
				return c.manifest, nil
			}
		}
	}
	m, err := parse()
	if err != nil {
		// A build is replacing the file. Forget the old manifest: the
		// new file can have the same size and, where file times are
		// coarse, the same time.
		cache.Delete(path)
		return m, err
	}
	now.manifest = m
	cache.Store(path, now)
	return m, nil
}

// Flush forgets the cached manifests, so the next render reads them
// again. Only a Vite with NoHotFile needs it after a build.
func (v *Vite) Flush() {
	v.manifests.Clear()
	v.fonts.Clear()
}

type ctxKey struct{}

var defaultVite atomic.Pointer[Vite]

// SetDefault sets the Vite used when a context carries none. Call it at
// boot; it is process-wide, so tests relying on it must not run in
// parallel.
// It returns the previous default, so a test can put it back.
func SetDefault(v *Vite) *Vite { return defaultVite.Swap(v) }

// Default returns the default Vite, a New(Config{}) until SetDefault.
func Default() *Vite {
	if v := defaultVite.Load(); v != nil {
		return v
	}
	v := New(Config{})
	if defaultVite.CompareAndSwap(nil, v) {
		return v
	}
	return defaultVite.Load()
}

// WithVite returns a copy of ctx carrying v.
func WithVite(ctx context.Context, v *Vite) context.Context {
	return context.WithValue(ctx, ctxKey{}, v)
}

// From returns the Vite of ctx, else the default.
func From(ctx context.Context) *Vite {
	if ctx != nil {
		if v, ok := ctx.Value(ctxKey{}).(*Vite); ok && v != nil {
			return v
		}
	}
	return Default()
}

type nonceKey struct{}

// WithNonce returns a copy of ctx whose tags carry the CSP nonce
// (useCspNonce($nonce)).
func WithNonce(ctx context.Context, nonce string) context.Context {
	return context.WithValue(ctx, nonceKey{}, nonce)
}

// UseCSPNonce returns a copy of ctx with a new random 40-character CSP
// nonce, and the nonce (useCspNonce()).
func UseCSPNonce(ctx context.Context) (context.Context, string) {
	n := str.Random(40)
	return WithNonce(ctx, n), n
}

// Nonce returns the CSP nonce of ctx (cspNonce()), "" when none is set.
func Nonce(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	n, _ := ctx.Value(nonceKey{}).(string)
	return n
}
