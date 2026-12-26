package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Route is a named route of the application, as route:list --json
// gives it.
type Route struct {
	Name       string `json:"name"`
	Method     string `json:"method"`
	URI        string `json:"uri"`
	Action     string `json:"action"`
	Definition string `json:"definition,omitempty"` // file:line, relative to the app root or absolute
}

// ListRoutes runs the application's route:list --json in its root. A
// field of Server so tests can replace it.
func ListRoutes(ctx context.Context, root string) ([]Route, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "run", "./cmd/app", "route:list", "--json")
	cmd.Dir = root
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errOut.String())
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return nil, fmt.Errorf("route:list in %s: %w: %s", root, err, msg)
	}
	// Anything printed before the JSON (a log line) is skipped.
	body := out.Bytes()
	if i := bytes.IndexByte(body, '['); i > 0 {
		body = body[i:]
	}
	var rows []struct {
		Name       *string `json:"name"`
		Method     string  `json:"method"`
		URI        string  `json:"uri"`
		Action     string  `json:"action"`
		Definition *string `json:"definition"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("route:list in %s: %w", root, err)
	}
	var routes []Route
	for _, r := range rows {
		if r.Name == nil || *r.Name == "" {
			continue
		}
		rt := Route{Name: *r.Name, Method: r.Method, URI: r.URI, Action: r.Action}
		if r.Definition != nil {
			rt.Definition = *r.Definition
		}
		routes = append(routes, rt)
	}
	return routes, nil
}

// frameworkModule is the module an application's go.mod requires.
const frameworkModule = "github.com/samehelhawary/golara-framework"

// appRoots caches each application's routes; loading runs in the
// background and a request uses what is there.
type appRoutes struct {
	mu      sync.Mutex
	routes  []Route
	loading bool
	again   bool // a reload was asked for while loading
	loaded  chan struct{}
}

// appRoot returns the directory of the go.mod above path, and whether
// it is a Golara application whose routes can be listed: its go.mod
// requires the framework and it has a cmd/app. The server runs that
// program, so it must not for any other module.
func appRoot(path string) (string, bool) {
	for dir := filepath.Dir(path); ; {
		if mod, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
			golara := bytes.Contains(mod, []byte(frameworkModule+" ")) || bytes.Contains(mod, []byte(frameworkModule+"\n"))
			return dir, golara && isDir(filepath.Join(dir, "cmd", "app"))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func fileExists(p string) bool { st, err := os.Stat(p); return err == nil && !st.IsDir() }
func isDir(p string) bool      { st, err := os.Stat(p); return err == nil && st.IsDir() }

func (s *Server) appRoutes(root string) *appRoutes {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.apps[root]
	if a == nil {
		a = &appRoutes{loaded: make(chan struct{})}
		s.apps[root] = a
	}
	return a
}

// loadRoutes (re)loads an application's routes in the background.
func (s *Server) loadRoutes(root string) {
	s.mu.Lock()
	run := s.runApp
	s.mu.Unlock()
	if !run {
		return
	}
	a := s.appRoutes(root)
	a.mu.Lock()
	if a.loading {
		a.again = true
		a.mu.Unlock()
		return
	}
	a.loading = true
	a.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			routes, err := s.ListRoutes(s.ctx, root)
			a.mu.Lock()
			if err != nil {
				_ = s.c.notify("window/logMessage", map[string]any{"type": 2, "message": err.Error()})
			} else {
				a.routes = routes
			}
			select {
			case <-a.loaded:
			default:
				close(a.loaded)
			}
			if !a.again || s.ctx.Err() != nil {
				a.loading = false
				a.mu.Unlock()
				return
			}
			a.again = false
			a.mu.Unlock()
		}
	}()
}

// routes returns an application's routes, waiting up to wait for the
// first load.
func (s *Server) routes(root string, wait time.Duration) []Route {
	a := s.appRoutes(root)
	select {
	case <-a.loaded:
	case <-time.After(wait):
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Route(nil), a.routes...)
}

// routeLocation returns where a route is declared: its definition from
// route:list, else the first routes/*.go line naming it in quotes, else
// for a resource route (ideas.show) the line that registers the
// resource ("ideas").
func routeLocation(root string, routes []Route, name string) (string, int, bool) {
	for _, r := range routes {
		if r.Name != name || r.Definition == "" {
			continue
		}
		i := strings.LastIndex(r.Definition, ":")
		if i < 0 {
			continue
		}
		line, err := strconv.Atoi(r.Definition[i+1:])
		if err != nil {
			continue
		}
		file := filepath.FromSlash(r.Definition[:i])
		if !filepath.IsAbs(file) {
			file = filepath.Join(root, file)
		}
		return file, line, true
	}
	files, _ := filepath.Glob(filepath.Join(root, "routes", "*.go"))
	find := func(re *regexp.Regexp) (string, int, bool) {
		for _, f := range files {
			src, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			if loc := re.FindIndex(src); loc != nil {
				return f, bytes.Count(src[:loc[0]], []byte("\n")) + 1, true
			}
		}
		return "", 0, false
	}
	if f, l, ok := find(regexp.MustCompile(`"` + regexp.QuoteMeta(name) + `"`)); ok {
		return f, l, true
	}
	if i := strings.LastIndex(name, "."); i > 0 {
		res := name[:i]
		return find(regexp.MustCompile(`Resources?\w*\(\s*"` + regexp.QuoteMeta(res) + `"`))
	}
	return "", 0, false
}
