package mailproviders

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/mail"
)

// Register registers the mailgun, postmark, resend and cloudflare
// transports with m.
func Register(m *mail.Manager) {
	m.Extend("mailgun", newMailgunFromConfig)
	m.Extend("postmark", newPostmarkFromConfig)
	m.Extend("resend", newResendFromConfig)
	m.Extend("cloudflare", newCloudflareFromConfig)
}

// DefaultTimeout bounds API requests when no client is given (the
// mailer's client.timeout, in seconds, overrides it).
const DefaultTimeout = 30 * time.Second

// httpClient returns the client of a mailer configuration: client.timeout
// sets its timeout (the source framework's getHttpClient).
func httpClient(cfg map[string]any) *http.Client {
	timeout := DefaultTimeout
	if c, ok := cfg["client"].(map[string]any); ok {
		if d := mail.Duration(c["timeout"]); d > 0 {
			timeout = d
		}
	}
	return &http.Client{Timeout: timeout}
}

// first returns the first non-empty value of the keys in cfg, else of
// the keys under services.<service>.
func first(m *mail.Manager, cfg map[string]any, service string, keys ...string) string {
	for _, k := range keys {
		if v := mail.String(cfg[k]); v != "" {
			return v
		}
	}
	for _, k := range keys {
		if v := mail.String(m.Config().Get("services." + service + "." + k)); v != "" {
			return v
		}
	}
	return ""
}

// postJSON posts body as JSON and decodes the response into out; it
// returns the status code.
func postJSON(ctx context.Context, c *http.Client, url string, header http.Header, body, out any) (int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header = header.Clone()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	return do(c, req, out)
}

func do(c *http.Client, req *http.Request, out any) (int, error) {
	if c == nil {
		c = &http.Client{Timeout: DefaultTimeout}
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if len(bytes.TrimSpace(data)) > 0 && json.Unmarshal(data, out) != nil {
		return resp.StatusCode, fmt.Errorf("unexpected response (code %d): %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return resp.StatusCode, nil
}

// addresses returns the addresses of list (without names).
func addresses(list []mail.Address) []string {
	out := make([]string, len(list))
	for i, a := range list {
		out[i] = a.Address
	}
	return out
}

// formatted returns the addresses of list with their names.
func formatted(list []mail.Address) []string {
	out := make([]string, len(list))
	for i, a := range list {
		out[i] = a.String()
	}
	return out
}

func b64(data []byte) string { return base64.StdEncoding.EncodeToString(data) }

// transportError is the error of a provider API.
func transportError(name string, format string, args ...any) error {
	return &mail.TransportError{Transport: name, Err: fmt.Errorf(format, args...)}
}

// baseURL returns endpoint as a URL: an endpoint with a scheme as is,
// else https://endpoint.
func baseURL(endpoint string) string {
	if strings.Contains(endpoint, "://") {
		return strings.TrimSuffix(endpoint, "/")
	}
	return "https://" + strings.TrimSuffix(endpoint, "/")
}
