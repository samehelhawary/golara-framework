package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	stdhttp "net/http"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/http"
)

// DefaultSSRURL is where the server-side rendering server listens by
// default: the port bridge:start-ssr and createServer use.
const DefaultSSRURL = "http://127.0.0.1:13714"

// DefaultSSRTimeout is how long a page waits for its render when SSR.Timeout
// is zero. While the server is down or restarting, each first visit waits
// this long before the client renders the page: BRIDGE_SSR_TIMEOUT sets it.
const DefaultSSRTimeout = 3 * time.Second

// SSR configures server-side rendering: the first visit of a page gets
// its HTML from a Node server that renders the frontend components
// (createServer of @golara/bridge/server), so the page shows before its
// JavaScript loads and search engines see it. Later visits are not
// rendered on the server: the client renders them.
//
// When the server fails or is slow, the page is rendered by the client
// as without server-side rendering, and the error is reported.
type SSR struct {
	// URL is the server's address, such as DefaultSSRURL; "" turns
	// server-side rendering off.
	URL string
	// Timeout bounds a render; DefaultSSRTimeout when zero.
	Timeout time.Duration
	// Client sends the render requests; a client without its own
	// timeout when nil.
	Client *stdhttp.Client
	// Report receives the errors of the renders that fell back to the
	// client.
	Report func(c *http.Ctx, err error)
}

// ssrResult is the server's answer to a render.
type ssrResult struct {
	// Head are the elements for the document's head, such as the
	// <title> of the page's Head component.
	Head []string `json:"head"`
	// Body is the HTML of the page, printed inside the element the
	// client mounts on.
	Body string `json:"body"`
}

// maxSSRResponse bounds a render's response.
const maxSSRResponse = 16 << 20

// render asks the server to render the page.
func (s SSR) render(ctx context.Context, page []byte) (ssrResult, error) {
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = DefaultSSRTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	url := strings.TrimRight(s.URL, "/") + "/render"
	req, err := stdhttp.NewRequestWithContext(ctx, stdhttp.MethodPost, url, bytes.NewReader(page))
	if err != nil {
		return ssrResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := s.Client
	if client == nil {
		client = stdhttp.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return ssrResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSSRResponse+1))
	if err != nil {
		return ssrResult{}, err
	}
	if resp.StatusCode != stdhttp.StatusOK {
		return ssrResult{}, fmt.Errorf("status %d: %s", resp.StatusCode, firstLine(body))
	}
	if len(body) > maxSSRResponse {
		return ssrResult{}, errors.New("the response is larger than 16 MiB")
	}
	var r ssrResult
	if err := json.Unmarshal(body, &r); err != nil {
		return ssrResult{}, fmt.Errorf("the response is not a render result: %w", err)
	}
	return r, nil
}

func firstLine(b []byte) string {
	s, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}

type noSSRKey struct{}

// WithoutSSR renders the request's page on the client only, for a page
// that cannot render on the server, such as one that reads window.
func WithoutSSR(c *http.Ctx) { c.Set(noSSRKey{}, true) }

// ssrData returns the root view's server-rendered head and body, or
// false when the page is not rendered on the server.
func (b *Bridge) ssrData(c *http.Ctx, page []byte) (head, body string, ok bool) {
	s := b.cfg.SSR
	if s.URL == "" {
		return "", "", false
	}
	if off, _ := c.Get(noSSRKey{}); off == true {
		return "", "", false
	}
	r, err := s.render(c, page)
	if err != nil {
		if s.Report != nil {
			s.Report(c, fmt.Errorf("bridge: server-side rendering of %s failed, the client renders it: %w", c.R.URL.Path, err))
		}
		return "", "", false
	}
	return strings.Join(r.Head, "\n"), r.Body, true
}
