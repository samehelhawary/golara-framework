package vite

import (
	"context"
	"strings"
	"sync"
)

// PreloadedAsset is an asset a page preloads: its URL and its preload
// attributes as written in the tag, href excluded (rel="modulepreload",
// as="script", …).
type PreloadedAsset struct {
	URL        string
	Attributes []string
}

// Preloads collects the assets preloaded while rendering one request (the
// source framework's preloadedAssets), in order. It is safe for
// concurrent use.
type Preloads struct {
	mu    sync.Mutex
	list  []PreloadedAsset
	index map[string]int
}

type preloadsKey struct{}

// WithPreloads returns a copy of ctx that records the assets the tags
// rendered with it preload, and the collector. The
// AddLinkHeadersForPreloadedAssets middleware calls it.
func WithPreloads(ctx context.Context) (context.Context, *Preloads) {
	p := &Preloads{}
	return context.WithValue(ctx, preloadsKey{}, p), p
}

// PreloadsFrom returns the collector of ctx, or nil.
func PreloadsFrom(ctx context.Context) *Preloads {
	if ctx == nil {
		return nil
	}
	p, _ := ctx.Value(preloadsKey{}).(*Preloads)
	return p
}

// PreloadedAssets returns the assets preloaded so far in ctx's request
// (preloadedAssets()); nil when ctx records none.
func (v *Vite) PreloadedAssets(ctx context.Context) []PreloadedAsset {
	return PreloadsFrom(ctx).All()
}

// Add records url with its attributes, replacing an earlier record of it
// in place.
func (p *Preloads) Add(url string, attrs []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i, ok := p.index[url]; ok {
		p.list[i].Attributes = attrs
		return
	}
	if p.index == nil {
		p.index = map[string]int{}
	}
	p.index[url] = len(p.list)
	p.list = append(p.list, PreloadedAsset{URL: url, Attributes: attrs})
}

// Has reports whether url was preloaded.
func (p *Preloads) Has(url string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.index[url]
	return ok
}

// All returns the preloaded assets in order.
func (p *Preloads) All() []PreloadedAsset {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]PreloadedAsset(nil), p.list...)
}

// Len returns the number of preloaded assets.
func (p *Preloads) Len() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.list)
}

// Flush forgets the preloaded assets (flush()).
func (p *Preloads) Flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list, p.index = nil, nil
}

// LinkHeader returns the Link header value announcing the first limit
// preloaded assets (all of them when limit is 0 or less), "" when there
// are none: <url>; rel="modulepreload"; as="script", ….
func (p *Preloads) LinkHeader(limit int) string {
	assets := p.All()
	if limit > 0 && len(assets) > limit {
		assets = assets[:limit]
	}
	var b strings.Builder
	for i, a := range assets {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("<" + a.URL + ">; ")
		b.WriteString(strings.Join(a.Attributes, "; "))
	}
	return b.String()
}
