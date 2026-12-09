package middleware

import (
	stdhttp "net/http"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
)

// ErrMalformedURL is returned for request paths that are not valid UTF-8
// once decoded, the source framework's MalformedUrlException.
var ErrMalformedURL = errors.HTTP(stdhttp.StatusBadRequest, "Malformed URL.")

// ValidatePathEncoding rejects requests whose decoded path is not valid
// UTF-8 with a 400, the source framework's ValidatePathEncoding middleware.
// net/http has already percent-decoded the path into URL.Path.
func ValidatePathEncoding() http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if !utf8.ValidString(c.R.URL.Path) {
				return ErrMalformedURL
			}
			return next(c)
		}
	}
}
