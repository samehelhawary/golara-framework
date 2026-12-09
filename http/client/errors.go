package client

import (
	"fmt"
	stdhttp "net/http"
	"sort"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

// DefaultTruncateAt is the length at which a RequestError's body summary is
// truncated, as in the source framework.
const DefaultTruncateAt = 120

// truncateAt holds the package-wide summary length; a negative value turns
// truncation off and prints the whole response.
var truncateAt atomic.Int64

func init() { truncateAt.Store(DefaultTruncateAt) }

// Truncate restores the default summary length (120 bytes) for
// RequestError messages.
func Truncate() { truncateAt.Store(DefaultTruncateAt) }

// TruncateAt sets the summary length for RequestError messages.
func TruncateAt(n int) { truncateAt.Store(int64(max(n, 0))) }

// DontTruncate makes RequestError messages include the whole response
// (status line, headers and body) instead of a truncated body summary.
func DontTruncate() { truncateAt.Store(-1) }

// RequestError is returned for a response with a 4xx or 5xx status when
// throwing is enabled (PendingRequest.Throw, Response.Throw, retries that
// are exhausted). The response stays available.
type RequestError struct {
	Response *Response
	msg      string
}

func newRequestError(r *Response, truncate *int) *RequestError {
	at := int(truncateAt.Load())
	if truncate != nil {
		at = *truncate
	}
	return &RequestError{Response: r, msg: requestErrorMessage(r, at)}
}

// Error returns the source framework's message: the status code followed by
// a body summary.
func (e *RequestError) Error() string { return e.msg }

// Status returns the response status code.
func (e *RequestError) Status() int { return e.Response.Status() }

func requestErrorMessage(r *Response, at int) string {
	msg := fmt.Sprintf("HTTP request returned status code %d", r.Status())
	var summary string
	if at >= 0 {
		summary = bodySummary(r.Bytes(), at)
	} else if !r.streaming() {
		summary = responseString(r)
	}
	if summary == "" {
		return msg
	}
	return msg + ":\n" + summary + "\n"
}

// bodySummary mirrors the summary of the source framework's HTTP library:
// the first n bytes of the body, marked when truncated, or nothing when the
// body is empty or contains non-printable characters.
func bodySummary(body []byte, n int) string {
	if len(body) == 0 {
		return ""
	}
	s := body
	truncated := false
	if len(s) > n {
		s, truncated = s[:n], true
		for len(s) > 0 && !utf8.Valid(s) {
			s = s[:len(s)-1]
		}
	}
	str := string(s)
	for _, r := range str {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if !unicode.IsPrint(r) && !unicode.IsSpace(r) {
			return ""
		}
	}
	if truncated {
		str += " (truncated...)"
	}
	return str
}

// responseString renders the response as an HTTP message.
func responseString(r *Response) string {
	var b strings.Builder
	fmt.Fprintf(&b, "HTTP/1.1 %d %s", r.Status(), r.Reason())
	h := r.Headers()
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "\r\n%s: %s", k, strings.Join(h[k], ", "))
	}
	b.WriteString("\r\n\r\n")
	b.Write(r.Bytes())
	return b.String()
}

// ConnectionError is returned when no response was received: DNS and
// connection failures, timeouts, TLS errors and too many redirects. It
// wraps the transport error, so errors.Is(err, context.DeadlineExceeded)
// works for timeouts.
type ConnectionError struct {
	Request *Request
	Err     error
}

// Error returns the transport error's message.
func (e *ConnectionError) Error() string { return e.Err.Error() }

// Unwrap returns the transport error.
func (e *ConnectionError) Unwrap() error { return e.Err }

// StrayRequestError is returned for a request that matches no fake while
// stray requests are prevented.
type StrayRequestError struct{ URL string }

// Error returns the source framework's message.
func (e *StrayRequestError) Error() string {
	return "Attempted request to [" + e.URL + "] without a matching fake."
}

// ErrSequenceEmpty is returned when a ResponseSequence has no responses
// left and was not told to keep going.
var ErrSequenceEmpty = fmt.Errorf("client: a request was made, but the response sequence is empty")

func statusReason(code int, status string) string {
	if _, reason, ok := strings.Cut(status, " "); ok && reason != "" {
		return reason
	}
	return stdhttp.StatusText(code)
}
