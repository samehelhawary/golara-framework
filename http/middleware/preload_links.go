package middleware

import (
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/vite"
)

// AddLinkHeadersForPreloadedAssets ports the source framework's
// middleware of that name: the assets the views of the request preload
// with @vite and @fonts are announced in a Link header, so the browser
// can fetch them before it parses the page. limit caps how many are
// sent; 0 sends all. The header is added to any existing Link headers.
//
// It gives the request a preload collector ([vite.WithPreloads]) and
// writes the header just before the status line, once the view has been
// rendered.
func AddLinkHeadersForPreloadedAssets(limit int) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			ctx, preloads := vite.WithPreloads(c.Context())
			c.R = c.R.WithContext(ctx)
			c.W.BeforeWriteHeader(func() {
				if link := preloads.LinkHeader(limit); link != "" {
					c.W.Header().Add("Link", link)
				}
			})
			return next(c)
		}
	}
}
