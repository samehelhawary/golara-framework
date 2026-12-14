package middleware

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"math/rand/v2"

	"github.com/samehelhawary/golara-framework/ctxdata"
	"github.com/samehelhawary/golara-framework/http"
)

// RequestIDKey is the ctxdata key that RequestID stores the ID under: the
// key of the ID in log records and in the context of queued jobs.
const RequestIDKey = "request_id"

// RequestIDOptions configure RequestID. The zero value uses the
// X-Request-Id header and trusts an ID the request brings.
type RequestIDOptions struct {
	// Header is the request and response header of the ID. Default
	// "X-Request-Id".
	Header string
	// IgnoreIncoming makes every request get a new ID, even when it
	// brings one. Leave it off behind a load balancer or proxy that sets
	// the ID, so that its logs and the application's share it.
	IgnoreIncoming bool
}

// maxRequestIDLen bounds an incoming ID that RequestID accepts.
const maxRequestIDLen = 128

// RequestID gives each request an ID, to find all the log lines of one
// request (and of the jobs it queues). It takes the ID from the request's
// header when that is a reasonable ID (up to 128 letters, digits, and
// "-", "_", ".", ":"), or makes a random 32-character hex one, then:
//
//   - adds it to the request's context data (ctxdata) under "request_id",
//     so every log record written with the request's context has it, and
//     jobs dispatched with that context carry it to the worker;
//   - sends it back in the response's header, so a client can report it.
//
// Prepend it to the global middleware, so the middleware after it log with
// the ID too. RequestIDFrom returns the ID.
func RequestID(o RequestIDOptions) http.Middleware {
	header := o.Header
	if header == "" {
		header = "X-Request-Id"
	}
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			id := ""
			if !o.IgnoreIncoming {
				if v := c.R.Header.Get(header); validRequestID(v) {
					id = v
				}
			}
			if id == "" {
				id = newRequestID()
			}
			c.W.Header().Set(header, id)
			c.R = c.R.WithContext(ctxdata.Add(c.R.Context(), RequestIDKey, id))
			return next(c)
		}
	}
}

// RequestIDFrom returns the ID that RequestID gave the request of ctx (a
// request's Ctx, or a context made from it, including a queued job's), or
// "" when it has none.
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctxdata.Value[string](ctx, RequestIDKey)
	return id
}

// newRequestID returns 128 random bits in hex. The IDs need to be unique,
// not secret, so they come from the runtime's fast per-thread generator
// rather than crypto/rand.
func newRequestID() string {
	var b [16]byte
	binary.LittleEndian.PutUint64(b[:8], rand.Uint64())
	binary.LittleEndian.PutUint64(b[8:], rand.Uint64())
	return hex.EncodeToString(b[:])
}

// validRequestID reports whether an incoming ID is safe to log and send
// back: not empty, not too long, and without spaces, quotes or line breaks
// that could forge a log line or a header.
func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		switch ch := id[i]; {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9',
			ch == '-', ch == '_', ch == '.', ch == ':':
		default:
			return false
		}
	}
	return true
}
