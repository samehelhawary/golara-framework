package middleware

import "github.com/samehelhawary/golara-framework/http"

type precognitiveKey struct{}

// HandlePrecognitiveRequests returns middleware for precognitive requests,
// those sent with the header "Precognition: true". It marks them on the
// Ctx (see Precognitive) so validation can stop before the handler's side
// effects, and adds "Precognition: true" to their responses. Every
// response gets "Precognition" added to its Vary header.
func HandlePrecognitiveRequests() http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			attempting := c.IsPrecognitive()
			if attempting {
				c.Set(precognitiveKey{}, true)
			}
			c.W.BeforeWriteHeader(func() {
				h := c.W.Header()
				if attempting {
					h.Set("Precognition", "true")
				}
				addVary(h, "Precognition")
			})
			return next(c)
		}
	}
}

// Precognitive reports whether HandlePrecognitiveRequests marked the
// request as precognitive.
func Precognitive(c *http.Ctx) bool {
	v, _ := c.Get(precognitiveKey{})
	b, _ := v.(bool)
	return b
}
