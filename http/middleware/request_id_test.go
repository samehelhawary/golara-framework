package middleware

import (
	"context"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/ctxdata"
	"github.com/samehelhawary/golara-framework/http"
)

var generatedID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// serveID serves one request through RequestID and returns the response
// header's ID and the ID the handler saw.
func serveID(t *testing.T, o RequestIDOptions, headers ...string) (sent, seen string) {
	t.Helper()
	req := httptest.NewRequest("GET", "/", nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h := func(c *http.Ctx) error {
		seen = RequestIDFrom(c)
		return c.String(200, "ok")
	}
	http.StdHandler(RequestID(o)(h), nil).ServeHTTP(w, req)
	header := o.Header
	if header == "" {
		header = "X-Request-Id"
	}
	return w.Header().Get(header), seen
}

func TestRequestIDGenerated(t *testing.T) {
	sent, seen := serveID(t, RequestIDOptions{})
	if !generatedID.MatchString(sent) || seen != sent {
		t.Fatalf("sent %q, handler saw %q", sent, seen)
	}
	if again, _ := serveID(t, RequestIDOptions{}); again == sent {
		t.Errorf("two requests got the same ID %q", sent)
	}
}

func TestRequestIDIncoming(t *testing.T) {
	for _, tc := range []struct {
		incoming string
		kept     bool
	}{
		{"edge-7f3a.1:2", true},
		{"Root=1-67891233-abcdef012345678912345678", false}, // "=" is not allowed
		{"has space", false},
		{"line\nbreak", false},
		{strings.Repeat("a", maxRequestIDLen), true},
		{strings.Repeat("a", maxRequestIDLen+1), false},
	} {
		sent, seen := serveID(t, RequestIDOptions{}, "X-Request-Id", tc.incoming)
		if kept := sent == tc.incoming; kept != tc.kept || seen != sent {
			t.Errorf("incoming %q: sent %q, saw %q; kept = %v, want %v", tc.incoming, sent, seen, kept, tc.kept)
		}
		if !tc.kept && !generatedID.MatchString(sent) {
			t.Errorf("incoming %q: replaced by %q", tc.incoming, sent)
		}
	}
	if sent, _ := serveID(t, RequestIDOptions{IgnoreIncoming: true}, "X-Request-Id", "from-client"); sent == "from-client" || !generatedID.MatchString(sent) {
		t.Errorf("IgnoreIncoming kept the client's ID: %q", sent)
	}
	if sent, seen := serveID(t, RequestIDOptions{Header: "X-Correlation-Id"}, "X-Correlation-Id", "abc-123"); sent != "abc-123" || seen != "abc-123" {
		t.Errorf("custom header: sent %q, saw %q", sent, seen)
	}
}

// TestRequestIDTravelsWithJobs checks that the ID is context data that a
// queued job carries: the queue dehydrates a dispatcher's context data and
// hydrates it in the worker.
func TestRequestIDTravelsWithJobs(t *testing.T) {
	var payload []byte
	h := func(c *http.Ctx) error {
		var err error
		payload, err = ctxdata.Dehydrate(c)
		return err
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Request-Id", "req-42")
	http.StdHandler(RequestID(RequestIDOptions{})(h), nil).ServeHTTP(httptest.NewRecorder(), req)
	worker, err := ctxdata.Hydrate(context.Background(), payload)
	if err != nil {
		t.Fatal(err)
	}
	if got := RequestIDFrom(worker); got != "req-42" {
		t.Errorf("job's request ID = %q", got)
	}
	if got := RequestIDFrom(context.Background()); got != "" {
		t.Errorf("no request: ID = %q", got)
	}
}

func BenchmarkSecurityHeadersAndRequestID(b *testing.B) {
	b.ReportAllocs()
	h := RequestID(RequestIDOptions{})(SecurityHeaders(DefaultSecurityHeaders())(ok))
	srv := http.StdHandler(h, nil)
	req := httptest.NewRequest("GET", "/", nil)
	for b.Loop() {
		srv.ServeHTTP(httptest.NewRecorder(), req)
	}
}
