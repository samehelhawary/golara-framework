package middleware

import (
	"slices"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// SignatureChecker validates signed URLs. *routing.URLGenerator implements
// it.
type SignatureChecker interface {
	VerifySignature(c *http.Ctx, opts ...routing.SignatureOption) error
}

// ValidateSignature rejects requests whose URL signature is missing or
// wrong with routing.ErrInvalidSignature, and expired ones with
// routing.ErrSignatureExpired (both 403), as the source
// framework's ValidateSignature middleware does. With relative set, the
// signature covers only the path and query (URLs from a relative
// SignedRoute). Query parameters named in ignore are left out of the
// check.
func ValidateSignature(v SignatureChecker, relative bool, ignore ...string) http.Middleware {
	opts := []routing.SignatureOption{routing.Ignore(ignore...)}
	if relative {
		opts = append(opts, routing.Relative())
	}
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if err := v.VerifySignature(c, opts...); err != nil {
				return err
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
