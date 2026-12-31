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

// ListRoutes runs the application's route:list --json in its root and
// returns its routes, named or not. Server.ListRoutes defaults to it.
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
		rt := Route{Method: r.Method, URI: r.URI, Action: r.Action}
		if r.Name != nil {
			rt.Name = *r.Name
		}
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
	at      time.Time // when the load that listed routes started
	running time.Time // when the load in progress started
	err     error     // of the last load
	tried   bool      // a load was started
	loading bool
	again   bool          // a reload was asked for while loading
	loaded  chan struct{} // closed when the first load ends
	idle    chan struct{} // closed when the loads in progress end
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
	a.loading, a.tried = true, true
	a.idle = make(chan struct{})
	a.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			a.mu.Lock()
			start := time.Now()
			a.running = start
			a.mu.Unlock()
			routes, err := s.ListRoutes(s.ctx, root)
			a.mu.Lock()
			a.err = err
			if err != nil {
				_ = s.c.notify("window/logMessage", map[string]any{"type": 2, "message": err.Error()})
			} else {
				a.routes, a.at = routes, start
			}
			select {
			case <-a.loaded:
			default:
				close(a.loaded)
			}
			if !a.again || s.ctx.Err() != nil {
				a.loading = false
				close(a.idle)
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
	routes, _ := s.routesAt(root, wait)
	return routes
}

// routesAt is routes, with when the load that listed them started.
func (s *Server) routesAt(root string, wait time.Duration) ([]Route, time.Time) {
	a := s.appRoutes(root)
	select {
	case <-a.loaded:
	case <-time.After(wait):
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Route(nil), a.routes...), a.at
}

// reloadIfChanged reloads an application's routes after a file of it
// changed at mod, unless a load started since: a load started after
// the change already sees it.
func (s *Server) reloadIfChanged(root string, mod time.Time) {
	a := s.appRoutes(root)
	a.mu.Lock()
	since := a.at
	if a.loading {
		since = a.running
	}
	tried := a.tried
	a.mu.Unlock()
	if !tried || !since.After(mod) {
		s.loadRoutes(root)
	}
}

// changedSince returns when the file was modified, and whether that
// is after t: then a line number route:list gave for it at t may be out
// of date.
func changedSince(file string, t time.Time) (time.Time, bool) {
	st, err := os.Stat(file)
	if err != nil {
		return time.Time{}, false
	}
	return st.ModTime(), st.ModTime().After(t)
}

// routeLocation returns where a route is declared: its definition from
// route:list, listed at the time at, else the first routes/*.go line
// naming it in quotes, else for a resource route (ideas.show) the line
// that registers the resource ("ideas"). A definition in a file that
// changed after at is not used, and stale reports it: the file was
// edited outside the editor, or saved while they were being listed, so
// its lines may have moved; stale is then when it was modified.
func routeLocation(root string, routes []Route, at time.Time, name string) (file string, line int, ok bool, stale time.Time) {
	for _, r := range routes {
		if r.Name != name {
			continue
		}
		if f, l, ok := definitionOf(root, r); ok {
			if mod, changed := changedSince(f, at); changed {
				stale = mod
				continue
			}
			return f, l, true, time.Time{}
		}
	}
	file, line, ok = routeSearch(root, name)
	return file, line, ok, stale
}

// routeSearch finds a route by reading the routes files: the first
// routes/*.go line naming it in quotes, else for a resource route
// (ideas.show) the line that registers the resource ("ideas").
func routeSearch(root, name string) (string, int, bool) {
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

// definitionOf parses a route's definition, file:line.
func definitionOf(root string, r Route) (string, int, bool) {
	i := strings.LastIndex(r.Definition, ":")
	if i <= 0 {
		return "", 0, false
	}
	line, err := strconv.Atoi(r.Definition[i+1:])
	if err != nil {
		return "", 0, false
	}
	file := filepath.FromSlash(r.Definition[:i])
	if !filepath.IsAbs(file) {
		file = filepath.Join(root, file)
	}
	return file, line, true
}

// RouteRow is a route as golara/routes answers it, with where it is
// declared when that is known.
type RouteRow struct {
	Route
	File string `json:"file,omitempty"` // a file URI
	Line int    `json:"line,omitempty"` // 1-based
}

// routesRequest answers golara/routes: the routes of the application
// around uri (a folder or a file in it), reloaded first when refresh
// is set. It waits for the load, so it runs outside the message loop.
func (s *Server) routesRequest(uri string, refresh bool) (any, *rpcError) {
	path, ok := uriToPath(uri)
	if !ok {
		return nil, &rpcError{Code: codeInvalidParams, Message: "not a file URI: " + uri}
	}
	if isDir(path) {
		path = filepath.Join(path, "go.mod")
	}
	answer := func(root string, rows []RouteRow, msg string) any {
		if rows == nil {
			rows = []RouteRow{}
		}
		out := map[string]any{"root": root, "routes": rows}
		if msg != "" {
			out["error"] = msg
		}
		return out
	}
	root, ok := appRoot(path)
	if !ok {
		return answer("", nil, "not a Golara application (a go.mod requiring "+frameworkModule+", and cmd/app)"), nil
	}
	s.mu.Lock()
	run := s.runApp
	s.mu.Unlock()
	if !run {
		return answer(root, nil, "the workspace is not trusted, so the application is not run"), nil
	}
	a := s.appRoutes(root)
	a.mu.Lock()
	load := refresh || !a.tried
	a.mu.Unlock()
	if load {
		s.loadRoutes(root)
	}
	a.mu.Lock()
	idle := a.idle
	a.mu.Unlock()
	if idle != nil {
		select {
		case <-idle:
		case <-s.ctx.Done():
		}
	}
	a.mu.Lock()
	routes, err := a.routes, a.err
	a.mu.Unlock()
	rows := make([]RouteRow, 0, len(routes))
	for _, r := range routes {
		row := RouteRow{Route: r}
		if f, l, ok := definitionOf(root, r); ok {
			row.File, row.Line = pathToURI(f), l
		} else if r.Name != "" {
			if f, l, ok := routeSearch(root, r.Name); ok {
				row.File, row.Line = pathToURI(f), l
			}
		}
		rows = append(rows, row)
	}
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return answer(root, rows, msg), nil
}
