package middleware

import (
	"slices"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// SignatureChecker validates signed URLs. *routing.URLGenerator implements
// it.
type SignatureChecker interface {
	HasValidSignature(c *http.Ctx, absolute bool, ignore ...string) bool
}

// ValidateSignature rejects requests whose URL signature is missing,
// wrong or expired with routing.ErrInvalidSignature (403), as the source
// framework's ValidateSignature middleware does. With relative set, the
// signature covers only the path and query (URLs from a relative
// SignedRoute). Query parameters named in ignore are left out of the
// check.
func ValidateSignature(v SignatureChecker, relative bool, ignore ...string) http.Middleware {
	ignore = slices.Clone(ignore)
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if !v.HasValidSignature(c, !relative, ignore...) {
				return routing.ErrInvalidSignature
			}
			return next(c)
		}
	}
}

// ValidateSignatureFactory returns the "signed" route middleware alias.
// Its parameters follow the source: "signed:relative" checks a relative
// signature and any further parameters ("signed:relative,utm",
// "signed:utm") name query parameters to ignore, on top of ignore, the
// application-wide list (the source's $ignore and neverValidate).
func ValidateSignatureFactory(v SignatureChecker, ignore ...string) routing.MiddlewareFactory {
	global := slices.Clone(ignore)
	return func(params []string) http.Middleware {
		relative := len(params) > 0 && params[0] == "relative"
		if relative {
			params = params[1:]
		}
		return ValidateSignature(v, relative, append(slices.Clone(params), global...)...)
	}
}
