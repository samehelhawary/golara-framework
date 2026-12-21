package middleware

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
)

// DefaultTrimExcept returns the input keys TrimStrings never trims, a
// new slice on every call.
func DefaultTrimExcept() []string {
	return []string{"current_password", "password", "password_confirmation"}
}

// TrimOptions configures TrimStrings.
type TrimOptions struct {
	// Except lists input keys (dot notation) to leave untrimmed, in
	// addition to DefaultTrimExcept.
	Except []string
	// Skip lists callbacks that bypass the middleware when one returns true.
	Skip []func(c *http.Ctx) bool
}

// TrimStrings returns middleware that trims whitespace from every string
// of the request input, except the keys in DefaultTrimExcept and
// o.Except. The trimming happens lazily, when the input is first read.
func TrimStrings(o TrimOptions) http.Middleware {
	// Clipped, so appending to it per request always copies.
	except := slices.Clip(slices.Concat(DefaultTrimExcept(), o.Except))
	skips := slices.Clone(o.Skip)
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if !skip(c, skips) {
				opts := c.InputOptions()
				opts.Trim = true
				if len(opts.TrimExcept) == 0 {
					opts.TrimExcept = except
				} else {
					opts.TrimExcept = slices.Concat(opts.TrimExcept, except)
				}
				c.SetInputOptions(opts)
			}
			return next(c)
		}
	}
}

// ConvertEmptyStringsToNull returns middleware that turns empty strings in
// the request input into nil. skips are callbacks that bypass it when one
// returns true.
func ConvertEmptyStringsToNull(skips ...func(c *http.Ctx) bool) http.Middleware {
	skips = slices.Clone(skips)
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if !skip(c, skips) {
				opts := c.InputOptions()
				opts.EmptyToNil = true
				c.SetInputOptions(opts)
			}
			return next(c)
		}
	}
}

// PostSizeDrain is how many bytes past the limit ValidatePostSize reads and
// discards before it answers 413. A browser that is still sending the body
// when the server closes the connection shows a network error instead of
// the 413 page, so the body is read first, as PHP reads it past
// post_max_size. A larger body is not read: its connection closes.
const PostSizeDrain = 64 << 20

// ValidatePostSize returns middleware that rejects requests whose declared
// Content-Length exceeds limit bytes with a 413, and caps the body read
// at limit for requests that do not declare a length. A limit of zero or
// less disables the check.
func ValidatePostSize(limit int64) http.Middleware {
	return func(next http.Handler) http.Handler {
		if limit <= 0 {
			return next
		}
		return func(c *http.Ctx) error {
			if c.R.ContentLength > limit {
				if c.R.Body != nil && c.R.ContentLength <= limit+PostSizeDrain {
					_, _ = io.Copy(io.Discard, c.R.Body)
				}
				return errors.HTTP(413, "The POST data is too large.")
			}
			c.SetMaxBodyBytes(limit)
			return next(c)
		}
	}
}

// parseSize parses a size in the php.ini shorthand the source framework
// reads post_max_size in: a number of bytes with an optional K, M or G
// suffix, such as "8M".
func parseSize(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("middleware: empty size")
	}
	mult := int64(1)
	switch s[len(s)-1] {
	case 'k', 'K':
		mult = 1 << 10
	case 'm', 'M':
		mult = 1 << 20
	case 'g', 'G':
		mult = 1 << 30
	}
	if mult != 1 {
		s = s[:len(s)-1]
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("middleware: invalid size %q: %w", s, err)
	}
	return n * mult, nil
}
