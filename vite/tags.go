package vite

import (
	"context"
	"crypto/md5" //nolint:gosec // the manifest hash is the source framework's md5_file, not a security hash
	"encoding/hex"
	"os"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/katana"
)

// isCSSPath reports whether path is a stylesheet: the source framework's
// /\.(css|less|sass|scss|styl|stylus|pcss|postcss)(\?[^\.]*)?$/.
func isCSSPath(path string) bool {
	dot := strings.LastIndexByte(path, '.')
	if dot < 0 {
		return false
	}
	ext := path[dot+1:]
	if q := strings.IndexByte(ext, '?'); q >= 0 {
		ext = ext[:q]
	}
	switch ext {
	case "css", "less", "sass", "scss", "styl", "stylus", "pcss", "postcss":
		return true
	}
	return false
}

// render is the per-call state: the nonce and the preload collector.
type render struct {
	v        *Vite
	nonce    string
	preloads *Preloads
}

func (v *Vite) render(ctx context.Context) *render {
	p := PreloadsFrom(ctx)
	if p == nil {
		p = &Preloads{}
	}
	return &render{v: v, nonce: Nonce(ctx), preloads: p}
}

func (r *render) nonceValue() any {
	if r.nonce == "" {
		return false
	}
	return r.nonce
}

// Tags returns the tags for entries (the source framework's
// Vite::__invoke): while the dev server runs, its client and the entries
// from it; otherwise, from the build manifest of buildDirectory (the
// configured one when omitted), the preloads of the entries and their
// imports (stylesheets first), the stylesheets and the module scripts,
// followed by the prefetch script when prefetching is configured. Nil
// entries render the configured entry points. Preloaded assets are
// recorded in ctx's collector ([WithPreloads]).
func (v *Vite) Tags(ctx context.Context, entries []string, buildDirectory ...string) (katana.HTML, error) {
	if v.fake {
		return "", nil
	}
	if entries == nil {
		entries = v.cfg.EntryPoints
	}
	r := v.render(ctx)
	if v.IsRunningHot() {
		dev := v.devServerURL()
		var b strings.Builder
		for _, e := range append([]string{"@vite/client"}, entries...) {
			b.WriteString(r.tagForChunk(e, v.hotAsset(dev, e), nil, nil))
		}
		return katana.HTML(b.String()), nil
	}
	dir := v.buildDir(buildDirectory)
	m, err := v.Manifest(dir)
	if err != nil {
		return "", err
	}
	type preload struct {
		src, url string
		chunk    Chunk
	}
	var preloads []preload
	var tags []string
	css := func(file string) {
		key, c := m.cssChunk(file)
		url := v.assetPath(dir + "/" + file)
		preloads = append(preloads, preload{key, url, c})
		tags = append(tags, r.tagForChunk(key, url, c, m))
	}
	for _, e := range entries {
		c, err := chunk(m, e)
		if err != nil {
			return "", err
		}
		preloads = append(preloads, preload{c.Src(), v.assetPath(dir + "/" + c.File()), c})
		for _, imp := range resolveImports(m, c) {
			ic, _ := m.Get(imp)
			preloads = append(preloads, preload{imp, v.assetPath(dir + "/" + ic.File()), ic})
			for _, f := range ic.CSS() {
				css(f)
			}
		}
		tags = append(tags, r.tagForChunk(e, v.assetPath(dir+"/"+c.File()), c, m))
		for _, f := range c.CSS() {
			css(f)
		}
	}

	var b strings.Builder
	// Preloads: unique, stylesheets first (a stable partition).
	seen := map[string]bool{}
	var cssPre, jsPre []preload
	for _, p := range preloads {
		k := p.src + "\x00" + p.url
		if seen[k] {
			continue
		}
		seen[k] = true
		if isCSSPath(p.url) {
			cssPre = append(cssPre, p)
		} else {
			jsPre = append(jsPre, p)
		}
	}
	for _, p := range append(cssPre, jsPre...) {
		b.WriteString(r.preloadTag(p.src, p.url, p.chunk, m))
	}
	// Tags: unique, stylesheets before scripts.
	seenTag := map[string]bool{}
	var links, scripts []string
	for _, t := range tags {
		if seenTag[t] {
			continue
		}
		seenTag[t] = true
		if strings.HasPrefix(t, "<link") {
			links = append(links, t)
		} else {
			scripts = append(scripts, t)
		}
	}
	for _, t := range links {
		b.WriteString(t)
	}
	for _, t := range scripts {
		b.WriteString(t)
	}
	if v.cfg.Prefetch.Strategy == PrefetchNone {
		return katana.HTML(b.String()), nil
	}
	b.WriteString(r.prefetchScript(entries, dir, m))
	return katana.HTML(b.String()), nil
}

// tagForChunk returns the script or stylesheet tag of a chunk
// (makeTagForChunk); chunk and m are nil while hot.
func (r *render) tagForChunk(src, url string, c Chunk, m *Manifest) string {
	v := r.v
	_, hasIntegrity := c[v.cfg.IntegrityKey]
	if r.nonce == "" && !v.cfg.NoIntegrity && !hasIntegrity &&
		len(v.cfg.ScriptAttributes) == 0 && len(v.cfg.StyleAttributes) == 0 {
		return r.makeTag(url, nil)
	}
	if isCSSPath(url) {
		return r.makeTag(url, r.styleAttrs(src, url, c, m))
	}
	return r.makeTag(url, r.scriptAttrs(src, url, c, m))
}

func (r *render) makeTag(url string, attrs Attrs) string {
	if isCSSPath(url) {
		base := Attrs{{"rel", "stylesheet"}, {"href", url}, {"nonce", r.nonceValue()}}
		return tag("link", base.merge(attrs), " />")
	}
	base := Attrs{{"type", "module"}, {"src", url}, {"nonce", r.nonceValue()}}
	return tag("script", base.merge(attrs), "></script>")
}

func (r *render) integrity(c Chunk) Attrs {
	if r.v.cfg.NoIntegrity {
		return Attrs{}
	}
	val, ok := c[r.v.cfg.IntegrityKey]
	if !ok || val == nil {
		val = false
	}
	return Attrs{{"integrity", val}}
}

func (r *render) scriptAttrs(src, url string, c Chunk, m *Manifest) Attrs {
	attrs := r.integrity(c)
	for _, fn := range r.v.cfg.ScriptAttributes {
		attrs = attrs.merge(fn(src, url, c, m))
	}
	return attrs
}

func (r *render) styleAttrs(src, url string, c Chunk, m *Manifest) Attrs {
	attrs := r.integrity(c)
	for _, fn := range r.v.cfg.StyleAttributes {
		attrs = attrs.merge(fn(src, url, c, m))
	}
	return attrs
}

// preloadAttrs returns the attributes of a chunk's preload tag, false
// when a PreloadAttributes function suppresses it.
func (r *render) preloadAttrs(src, url string, c Chunk, m *Manifest) (Attrs, bool) {
	var attrs Attrs
	if isCSSPath(url) {
		co, ok := r.styleAttrs(src, url, c, m).lookup("crossorigin")
		if !ok || co == nil {
			co = false
		}
		attrs = Attrs{{"rel", "preload"}, {"as", "style"}, {"href", url}, {"nonce", r.nonceValue()}, {"crossorigin", co}}
	} else {
		co, ok := r.scriptAttrs(src, url, c, m).lookup("crossorigin")
		if !ok || co == nil {
			co = false
		}
		attrs = Attrs{{"rel", "modulepreload"}, {"as", "script"}, {"href", url}, {"nonce", r.nonceValue()}, {"crossorigin", co}}
	}
	if !r.v.cfg.NoIntegrity {
		attrs = attrs.merge(r.integrity(c))
	}
	for _, fn := range r.v.cfg.PreloadAttributes {
		extra, ok := fn(src, url, c, m)
		if !ok {
			return nil, false
		}
		attrs = attrs.merge(extra)
	}
	return attrs, true
}

// preloadTag returns a chunk's preload tag and records it.
func (r *render) preloadTag(src, url string, c Chunk, m *Manifest) string {
	attrs, ok := r.preloadAttrs(src, url, c, m)
	if !ok {
		return ""
	}
	r.preloads.Add(url, attrs.without("href").rendered())
	return tag("link", attrs, " />")
}

// prefetchScript returns the script prefetching the dynamic imports of
// entries, with their imports and CSS, each once.
func (r *render) prefetchScript(entries []string, dir string, m *Manifest) string {
	discovered := map[string]bool{}
	var walk func(c Chunk) []Chunk
	walk = func(c Chunk) []Chunk {
		out := []Chunk{c}
		// All of the chunk's new imports are claimed before any is
		// walked, so each appears under the first chunk importing it.
		var fresh []string
		for _, imp := range append(c.Imports(), c.DynamicImports()...) {
			if !discovered[imp] {
				discovered[imp] = true
				fresh = append(fresh, imp)
			}
		}
		for _, imp := range fresh {
			if next, ok := m.Get(imp); ok {
				out = append(out, walk(next)...)
			}
		}
		for _, css := range c.CSS() {
			if _, cc := m.cssChunk(css); cc != nil {
				out = append(out, cc)
			} else {
				out = append(out, Chunk{"file": css})
			}
		}
		return out
	}
	var assets []Attrs
	hrefs := map[string]bool{}
	for _, e := range entries {
		ec, _ := m.Get(e)
		for _, imp := range ec.DynamicImports() {
			c, ok := m.Get(imp)
			if !ok {
				continue
			}
			if f := c.File(); !strings.HasSuffix(f, ".js") && !strings.HasSuffix(f, ".css") {
				continue
			}
			for _, c := range walk(c) {
				url := r.v.assetPath(dir + "/" + c.File())
				attrs, ok := r.preloadAttrs(c.Src(), url, c, m)
				if !ok {
					continue
				}
				attrs = attrs.merge(Attrs{{"rel", "prefetch"}, {"fetchpriority", "low"}, {"href", url}})
				norm := make(Attrs, 0, len(attrs))
				for _, at := range attrs {
					switch _, kind := attrText(at.Value); kind {
					case attrBare:
						norm = norm.set(at.Key, at.Key)
					case attrValued:
						norm = norm.set(at.Key, at.Value)
					}
				}
				if r.preloads.Has(url) || hrefs[url] {
					continue
				}
				hrefs[url] = true
				assets = append(assets, norm)
			}
		}
	}
	nonce := ""
	if r.nonce != "" {
		nonce = ` nonce="` + r.nonce + `"`
	}
	script := aggressiveScript
	if r.v.cfg.Prefetch.Strategy == PrefetchWaterfall {
		script = waterfallScript
	}
	return strings.NewReplacer(
		"{{nonce}}", nonce,
		"{{event}}", r.v.cfg.Prefetch.Event,
		"{{assets}}", jsFrom(assets),
		"{{concurrency}}", strconv.Itoa(r.v.cfg.Prefetch.Concurrency),
	).Replace(script)
}

// ReactRefresh returns the React Refresh preamble while the dev server
// runs, "" otherwise (reactRefresh()).
func (v *Vite) ReactRefresh(ctx context.Context) katana.HTML {
	if !v.IsRunningHot() {
		return ""
	}
	attrs := string(Attrs{{"nonce", nonceOrFalse(Nonce(ctx))}}.appendTo(nil))
	return katana.HTML(strings.NewReplacer(
		"{{attrs}}", attrs,
		"{{url}}", v.hotAsset(v.devServerURL(), "@react-refresh"),
	).Replace(reactRefreshScript))
}

func nonceOrFalse(n string) any {
	if n == "" {
		return false
	}
	return n
}

// Asset returns the URL of asset: from the dev server while it runs,
// else of its built file (asset()).
func (v *Vite) Asset(asset string, buildDirectory ...string) (string, error) {
	if v.fake {
		return "", nil
	}
	dir := v.buildDir(buildDirectory)
	if v.IsRunningHot() {
		return v.hotAsset(v.devServerURL(), asset), nil
	}
	m, err := v.Manifest(dir)
	if err != nil {
		return "", err
	}
	c, err := chunk(m, asset)
	if err != nil {
		return "", err
	}
	return v.assetPath(dir + "/" + c.File()), nil
}

// Content returns the contents of asset's built file (content()).
func (v *Vite) Content(asset string, buildDirectory ...string) ([]byte, error) {
	dir := v.buildDir(buildDirectory)
	m, err := v.Manifest(dir)
	if err != nil {
		return nil, err
	}
	c, err := chunk(m, asset)
	if err != nil {
		return nil, err
	}
	path := v.publicPath(dir + "/" + c.File())
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errorf("Unable to locate file from Vite manifest: %s.", path)
	}
	return b, nil
}

// ManifestHash returns the MD5 hash of the build manifest, "" while the
// dev server runs or when there is no manifest (manifestHash()).
func (v *Vite) ManifestHash(buildDirectory ...string) string {
	if v.IsRunningHot() {
		return ""
	}
	b, err := os.ReadFile(v.manifestPath(v.buildDir(buildDirectory)))
	if err != nil {
		return ""
	}
	sum := md5.Sum(b) //nolint:gosec // see the import
	return hex.EncodeToString(sum[:])
}
