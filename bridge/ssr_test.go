package bridge_test

import (
	"encoding/json"
	"html"
	"io"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/bridge"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/routing"
	gtest "github.com/samehelhawary/golara-framework/testing"
	"github.com/samehelhawary/golara-framework/view"
)

// ssrRootView prints what the root view gets: the page, and the
// server-rendered head and body when there are some.
type ssrRootView struct{}

func (ssrRootView) Name() string { return "ssr-root" }

func (ssrRootView) Render(w *katana.Writer, data any) error {
	m := data.(map[string]any)
	page, _ := m["page"].(string)
	head, hasHead := m["ssrHead"].(string)
	body, _ := m["ssrBody"].(string)
	if !hasHead {
		head = "<title>App</title>"
	}
	w.Raw("<head>" + head + `</head><div id="app" data-page="` + html.EscapeString(page) + `">` + body + "</div>")
	return nil
}

func init() { view.Register(ssrRootView{}) }

// ssrServer is a stand-in for the Node server: it renders the page's
// component name and title prop.
func ssrServer(t *testing.T, renders *atomic.Int32, handler stdhttp.HandlerFunc) *httptest.Server {
	t.Helper()
	if handler == nil {
		handler = func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			renders.Add(1)
			if r.Method != stdhttp.MethodPost || r.URL.Path != "/render" || r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("render request: %s %s %q", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
			}
			var p bridge.Page
			b, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(b, &p); err != nil {
				t.Errorf("the page: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"head": []string{"<title>" + p.Props["title"].(string) + "</title>", `<meta name="x" content="y">`},
				"body": "<h1>" + p.Component + "</h1>",
			})
		}
	}
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	return s
}

func ssrApp(t *testing.T, ssr bridge.SSR) *gtest.App {
	t.Helper()
	b := bridge.New(bridge.Config{RootView: "ssr-root", Version: func(*http.Ctx) string { return "v1" }, SSR: ssr})
	return gtest.NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).
			WithEnvLookup(func(string) (string, bool) { return "", false }).
			WithRouting(func(r *routing.Router) {
				r.Group(func(r *routing.Router) {
					r.Get("/posts", func(c *http.Ctx) error {
						return b.Render(c, "Posts/Index", bridge.Props{"title": "Posts"})
					})
					r.Get("/client-only", func(c *http.Ctx) error {
						bridge.WithoutSSR(c)
						return b.Render(c, "Map", bridge.Props{"title": "Map"})
					})
				}, routing.Middleware("web", b.Middleware))
			})
	}, gtest.Config("app.key", "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="))
}

func TestSSRRendersFirstVisits(t *testing.T) {
	var renders atomic.Int32
	s := ssrServer(t, &renders, nil)
	app := ssrApp(t, bridge.SSR{URL: s.URL + "/"})

	r := app.Get("/posts").AssertOk()
	body := r.Content()
	if !strings.Contains(body, "<head><title>Posts</title>\n<meta name=\"x\" content=\"y\"></head>") {
		t.Errorf("head: %s", body)
	}
	if !strings.Contains(body, `"><h1>Posts/Index</h1></div>`) || !strings.Contains(body, `data-page="{&#34;component&#34;:&#34;Posts/Index&#34;`) {
		t.Errorf("body: %s", body)
	}

	// A page can stay on the client.
	if c := app.Get("/client-only").AssertOk().Content(); !strings.Contains(c, "<title>App</title>") || strings.Contains(c, "<h1>") {
		t.Errorf("WithoutSSR: %s", c)
	}
	// A Bridge visit gets JSON; the client renders it.
	app.WithHeaders(visit).Get("/posts").AssertOk().AssertHeader("X-Bridge", "true")
	if renders.Load() != 1 {
		t.Errorf("renders = %d, want 1", renders.Load())
	}
}

func TestSSRFallsBackToTheClient(t *testing.T) {
	cases := map[string]stdhttp.HandlerFunc{
		"an error status": func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
			stdhttp.Error(w, "ReferenceError: window is not defined", 500)
		},
		"not JSON": func(w stdhttp.ResponseWriter, _ *stdhttp.Request) { _, _ = w.Write([]byte("<html>")) },
		"too slow": func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(500 * time.Millisecond):
			}
		},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			s := ssrServer(t, nil, h)
			var reported []error
			app := ssrApp(t, bridge.SSR{URL: s.URL, Timeout: 100 * time.Millisecond,
				Report: func(_ *http.Ctx, err error) { reported = append(reported, err) }})

			c := app.Get("/posts").AssertOk().Content()
			if !strings.Contains(c, "<title>App</title>") || !strings.Contains(c, `data-page="`) || strings.Contains(c, "<h1>") {
				t.Errorf("not the client page: %s", c)
			}
			if len(reported) != 1 || !strings.Contains(reported[0].Error(), "server-side rendering of /posts failed") {
				t.Errorf("reported %v", reported)
			}
		})
	}
	t.Run("no server", func(t *testing.T) {
		s := ssrServer(t, nil, nil)
		url := s.URL
		s.Close()
		app := ssrApp(t, bridge.SSR{URL: url})
		if c := app.Get("/posts").AssertOk().Content(); !strings.Contains(c, "<title>App</title>") {
			t.Errorf("not the client page: %s", c)
		}
	})
}
