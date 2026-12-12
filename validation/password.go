package validation

import (
	"context"
	"crypto/sha1" //nolint:gosec // the HIBP range API is keyed by SHA-1 prefixes
	"encoding/hex"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/http/client"
)

// Failures is an error carrying several failures for one attribute. A
// custom Rule returns it to report more than one failed requirement, as the
// password rule does (one failure per missing letter, number, ... check);
// each entry is recorded as if a built-in rule had failed.
type Failures []Failure

// Error joins the rule names.
func (f Failures) Error() string {
	names := make([]string, len(f))
	for i, x := range f {
		names[i] = x.Rule
	}
	return "validation: " + strings.Join(names, ", ")
}

// UncompromisedVerifier checks that a password has not appeared in a data
// leak, the source framework's UncompromisedVerifier. It returns true when
// the password is safe to use.
type UncompromisedVerifier interface {
	Verify(ctx context.Context, value string, threshold int) bool
}

// DefaultPwnedRangeURL is the Have I Been Pwned range API endpoint; the
// first five hex characters of the password's SHA-1 are appended.
const DefaultPwnedRangeURL = "https://api.pwnedpasswords.com/range/"

// NotPwnedVerifier verifies passwords against the Have I Been Pwned range
// API with k-anonymity: only the first five characters of the SHA-1 hash
// leave the process. It is the source framework's NotPwnedVerifier.
type NotPwnedVerifier struct {
	// Client sends the request; nil uses client.Default(), so client.Fake
	// applies in tests.
	Client *client.Factory
	// URL is the range endpoint; empty means DefaultPwnedRangeURL.
	URL string
	// Timeout bounds the request; 0 means 30 seconds, as in the source.
	Timeout time.Duration
	// OnError, when set, receives request failures (the source reports
	// them). The verifier fails open: a failed request counts as safe.
	OnError func(ctx context.Context, err error)
}

// Verify reports whether value was seen in fewer than threshold+1 leaks. An
// empty value fails, as in the source framework.
func (n *NotPwnedVerifier) Verify(ctx context.Context, value string, threshold int) bool {
	if value == "" {
		return false
	}
	sum := sha1.Sum([]byte(value)) //nolint:gosec // required by the API
	hash := strings.ToUpper(hex.EncodeToString(sum[:]))
	prefix := hash[:5]
	for _, line := range n.search(ctx, prefix) {
		suffix, count, ok := strings.Cut(line, ":")
		if !ok || prefix+strings.TrimSpace(suffix) != hash {
			continue
		}
		c, err := strconv.Atoi(strings.TrimSpace(count))
		if err == nil && c > threshold {
			return false
		}
	}
	return true
}

func (n *NotPwnedVerifier) search(ctx context.Context, prefix string) []string {
	f := n.Client
	if f == nil {
		f = client.Default()
	}
	url := n.URL
	if url == "" {
		url = DefaultPwnedRangeURL
	}
	timeout := n.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	resp, err := f.New().WithHeader("Add-Padding", "true").Timeout(timeout).Get(ctx, url+prefix)
	if err != nil {
		if n.OnError != nil {
			n.OnError(ctx, err)
		}
		return nil
	}
	if !resp.Successful() {
		return nil
	}
	var lines []string
	for line := range strings.SplitSeq(strings.TrimSpace(resp.Body()), "\n") {
		if strings.Contains(line, ":") {
			lines = append(lines, strings.TrimRight(line, "\r"))
		}
	}
	return lines
}

var uncompromised atomic.Pointer[UncompromisedVerifier]

// SetUncompromisedVerifier replaces the verifier used by the password
// rule's Uncompromised check (a fake in tests) and returns the previous
// one, nil when the default was in use. nil restores the default
// NotPwnedVerifier. It is package state: not for parallel tests.
func SetUncompromisedVerifier(v UncompromisedVerifier) UncompromisedVerifier {
	var prev *UncompromisedVerifier
	if v == nil {
		prev = uncompromised.Swap(nil)
	} else {
		prev = uncompromised.Swap(&v)
	}
	if prev == nil {
		return nil
	}
	return *prev
}

// DefaultUncompromisedVerifier returns the verifier set with
// SetUncompromisedVerifier, or a NotPwnedVerifier using client.Default().
func DefaultUncompromisedVerifier() UncompromisedVerifier {
	if v := uncompromised.Load(); v != nil {
		return *v
	}
	return &NotPwnedVerifier{}
}
