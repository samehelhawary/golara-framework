package http

import (
	stdhttp "net/http"

	"github.com/samehelhawary/golara-framework/errors"
)

// ErrorWriter renders an error returned by a Handler when nothing has been
// written yet. The foundation kernel installs the application's renderer;
// WriteError is the plain default.
type ErrorWriter func(c *Ctx, err error)

// WriteError is the default ErrorWriter: it sends the error's status (see
// errors.StatusOf) and, for an *errors.HTTPError, its headers and message.
// Other errors get the bare status text, so internal details never leak.
func WriteError(c *Ctx, err error) {
	status := errors.StatusOf(err)
	msg := stdhttp.StatusText(status)
	if he, ok := errors.AsType[*errors.HTTPError](err); ok {
		for k, vs := range he.Headers {
			for _, v := range vs {
				c.W.Header().Add(k, v)
			}
		}
		msg = he.Error()
	}
	if c.ExpectsJSON() {
		_ = c.JSON(status, map[string]string{"message": msg})
		return
	}
	_ = c.String(status, msg)
}

// StdHandler adapts h to a net/http Handler. Errors returned by h are
// rendered with onError (WriteError when nil) unless the response has
// already started.
func StdHandler(h Handler, onError ErrorWriter) stdhttp.Handler {
	if onError == nil {
		onError = WriteError
	}
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		c := AcquireCtx(w, r)
		defer ReleaseCtx(c)
		if err := h(c); err != nil && !c.W.Written() {
			onError(c, err)
		}
	})
}
