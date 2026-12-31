package lsp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fullApp writes an application: go.mod, cmd/app, routes and views.
func fullApp(t *testing.T) (root, views string) {
	t.Helper()
	root = t.TempDir()
	files := map[string]string{
		"go.mod":          "module example.com/app\n\ngo 1.25\n\nrequire github.com/samehelhawary/golara-framework v1.7.31\n",
		"cmd/app/main.go": "package main\n\nfunc main() {}\n",
		"routes/web.go": "package routes\n\nfunc Web(r *routing.Router) {\n" +
			"\tr.Get(\"/\", h).As(\"home\")\n" + // line 4
			"\tr.Resource(\"ideas\", c)\n" + // line 5
			"}\n",
		"resources/views/helpers.go":                       "package views\n",
		"resources/views/ideas/index.katana.html":          "@include(\"ideas.row\")\n<a href=\"{{ route(\"ideas.show\", 1) }}\">x</a>\n<x-idea.card />",
		"resources/views/ideas/row.katana.html":            "row",
		"resources/views/components/idea/card.katana.html": "card",
		"resources/views/zz_ideas_index.katana.go":         "package views\n",
		"app/http/controllers/idea.go": "package controllers\n\nfunc (IdeaController) Index(c *http.Ctx) error {\n" +
			"\treturn c.View(200, \"ideas.index\", nil)\n}\n\nvar _ = views.IdeasRow\nvar _ = c.Redirect().Route(\"home\")\n",
	}
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root, filepath.Join(root, "resources", "views")
}

func startApp(t *testing.T, routes []Route) *client {
	t.Helper()
	c := startServer(t)
	c.srv.ListRoutes = func(context.Context, string) ([]Route, error) { return routes, nil }
	c.initialize()
	return c
}

func locations(t *testing.T, res json.RawMessage) []Location {
	t.Helper()
	var locs []Location
	if string(res) == "null" {
		return nil
	}
	if err := json.Unmarshal(res, &locs); err != nil {
		t.Fatalf("%v: %s", err, res)
	}
	return locs
}

func TestDefinition(t *testing.T) {
	root, views := fullApp(t)
	c := startApp(t, []Route{
		{Name: "home", Method: "GET|HEAD", URI: "/", Action: "Closure", Definition: "routes/web.go:4"},
		{Name: "ideas.show", Method: "GET|HEAD", URI: "/ideas/{idea}", Action: "IdeaController@show"}, // no definition: an older golara
	})
	index := filepath.Join(views, "ideas", "index.katana.html")
	src, _ := os.ReadFile(index)
	tmpl := c.open(index, string(src))
	ctrlPath := filepath.Join(root, "app", "http", "controllers", "idea.go")
	src, _ = os.ReadFile(ctrlPath)
	ctrl := c.open(ctrlPath, string(src))
	def := func(uri string, line, char int) []Location {
		return locations(t, c.request("textDocument/definition", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": line, "character": char}}))
	}
	expect := func(what string, locs []Location, file string, line int) {
		t.Helper()
		if len(locs) != 1 {
			t.Fatalf("%s: %+v", what, locs)
		}
		got, _ := uriToPath(locs[0].URI)
		if !samePath(got, filepath.Join(root, filepath.FromSlash(file))) || locs[0].Range.Start.Line != line-1 {
			t.Errorf("%s: %s:%d, want %s:%d", what, got, locs[0].Range.Start.Line+1, file, line)
		}
	}
	expect("@include view", def(tmpl, 0, 12), "resources/views/ideas/row.katana.html", 1)
	expect("route() without a definition: the resource line", def(tmpl, 1, 25), "routes/web.go", 5)
	expect("component", def(tmpl, 2, 5), "resources/views/components/idea/card.katana.html", 1)
	expect("c.View in Go", def(ctrl, 3, 24), "resources/views/ideas/index.katana.html", 1)
	expect("views.IdeasRow in Go", def(ctrl, 6, 15), "resources/views/ideas/row.katana.html", 1)
	expect("Route(\"home\") in Go, from its definition", def(ctrl, 7, 31), "routes/web.go", 4)
	if locs := def(tmpl, 1, 3); locs != nil {
		t.Errorf("plain HTML: %+v", locs)
	}

	var gen struct {
		URI    string
		Exists bool
	}
	if err := json.Unmarshal(c.request("golara/generatedFile", map[string]any{"uri": tmpl}), &gen); err != nil {
		t.Fatal(err)
	}
	if got, _ := uriToPath(gen.URI); !gen.Exists || !strings.HasSuffix(got, "zz_ideas_index.katana.go") {
		t.Errorf("generated file = %+v", gen)
	}
}

func TestRouteCompletion(t *testing.T) {
	_, views := fullApp(t)
	c := startApp(t, []Route{
		{Name: "home", Method: "GET|HEAD", URI: "/", Action: "Closure"},
		{Name: "ideas.show", Method: "GET|HEAD", URI: "/ideas/{idea}", Action: "IdeaController@show"},
	})
	text := `{{ route("id") }} @class(["active" => routeIs(w, "ho")])`
	uri := c.open(filepath.Join(views, "page.katana.html"), text)
	at := func(char int) []string {
		return labels(t, c.request("textDocument/completion", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 0, "character": char}}))
	}
	if got := at(12); !has(got, "ideas.show") || !has(got, "home") {
		t.Errorf("route(: %v", got)
	}
	if got := at(strings.Index(text, `"ho"`) + 3); !has(got, "home") {
		t.Errorf("routeIs(w, : %v", got)
	}
}

func TestStringAt(t *testing.T) {
	l := `a("b", 'c d') "e`
	for col, want := range map[int]string{3: "b", 9: "c d", 1: "", 15: ""} {
		got, _, _ := stringAt(l, col)
		if got != want {
			t.Errorf("col %d: %q, want %q", col, got, want)
		}
	}
	if _, before, _ := stringAt(l, 3); before != "a(" {
		t.Errorf("before = %q", before)
	}
}

func TestAppRootNeedsTheFramework(t *testing.T) {
	root, views := fullApp(t)
	if r, ok := appRoot(filepath.Join(views, "x.katana.html")); !ok || !samePath(r, root) {
		t.Errorf("golara app: %q %v", r, ok)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/other\n\ngo 1.25\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := appRoot(filepath.Join(views, "x.katana.html")); ok {
		t.Error("a module without the framework must not be run")
	}
}

func TestRunAppOff(t *testing.T) {
	_, views := fullApp(t)
	c := startServer(t)
	ran := make(chan struct{}, 1)
	c.srv.ListRoutes = func(context.Context, string) ([]Route, error) { ran <- struct{}{}; return nil, nil }
	c.request("initialize", map[string]any{"capabilities": map[string]any{}, "initializationOptions": map[string]any{"runApp": false}})
	c.open(filepath.Join(views, "ideas", "row.katana.html"), "row")
	c.request("shutdown", nil) // the open is handled before this reply
	select {
	case <-ran:
		t.Fatal("route:list ran with runApp false")
	default:
	}
}

func TestRoutesRequest(t *testing.T) {
	root, _ := fullApp(t)
	c := startApp(t, []Route{
		{Name: "home", Method: "GET|HEAD", URI: "/", Action: "Closure", Definition: "routes/web.go:4"},
		{Name: "ideas.show", Method: "GET|HEAD", URI: "/ideas/{idea}", Action: "IdeaController@show"},
		{Method: "POST", URI: "/x", Action: "Closure"},
	})
	var res struct {
		Root   string
		Routes []RouteRow
		Error  string
	}
	if err := json.Unmarshal(c.request("golara/routes", map[string]any{"uri": pathToURI(root)}), &res); err != nil {
		t.Fatal(err)
	}
	if res.Error != "" || len(res.Routes) != 3 || !samePath(res.Root, root) {
		t.Fatalf("%+v", res)
	}
	for _, r := range res.Routes[:2] {
		got, _ := uriToPath(r.File)
		if !samePath(got, filepath.Join(root, "routes", "web.go")) || r.Line == 0 {
			t.Errorf("%s at %s:%d", r.Name, got, r.Line)
		}
	}
	if res.Routes[2].File != "" {
		t.Errorf("an unnamed route without a definition: %+v", res.Routes[2])
	}
	// Elsewhere: no application.
	if err := json.Unmarshal(c.request("golara/routes", map[string]any{"uri": pathToURI(t.TempDir())}), &res); err != nil || res.Error == "" {
		t.Errorf("no app: %+v %v", res, err)
	}
}

// TestRoutesFileChangedOutsideTheEditor: routes/web.go changes on disk
// with no save in the editor (a git checkout, a script). A definition
// never answers with a line route:list gave before the change, and a
// watched-file notice for it reloads the routes.
func TestRoutesFileChangedOutsideTheEditor(t *testing.T) {
	root, _ := fullApp(t)
	web := filepath.Join(root, "routes", "web.go")
	var mu sync.Mutex
	loads := 0
	c := startServer(t)
	// Like route:list: the line of the route named home, read from the file.
	c.srv.ListRoutes = func(context.Context, string) ([]Route, error) {
		src, err := os.ReadFile(web)
		if err != nil {
			return nil, err
		}
		line := 1 + strings.Count(string(src[:strings.Index(string(src), `As("home")`)]), "\n")
		mu.Lock()
		loads++
		mu.Unlock()
		return []Route{{Name: "home", Method: "GET|HEAD", URI: "/", Action: "Closure", Definition: "routes/web.go:" + strconv.Itoa(line)}}, nil
	}
	c.initialize()
	count := func() int { mu.Lock(); defer mu.Unlock(); return loads }
	idle := func() {
		t.Helper()
		var res struct{ Routes []RouteRow }
		if err := json.Unmarshal(c.request("golara/routes", map[string]any{"uri": pathToURI(root)}), &res); err != nil {
			t.Fatal(err)
		}
	}
	ctrlPath := filepath.Join(root, "app", "http", "controllers", "idea.go")
	src, _ := os.ReadFile(ctrlPath)
	ctrl := c.open(ctrlPath, string(src))
	idle()
	home := func() int {
		t.Helper()
		locs := locations(t, c.request("textDocument/definition", map[string]any{"textDocument": map[string]any{"uri": ctrl}, "position": map[string]any{"line": 7, "character": 31}}))
		if len(locs) != 1 {
			t.Fatalf("Route(\"home\"): %+v", locs)
		}
		return locs[0].Range.Start.Line + 1
	}
	if got := home(); got != 4 {
		t.Fatalf("before the change: line %d, want 4", got)
	}
	// Two lines above the route, written on disk after the load, and
	// before the next one.
	write := func(name, body string) {
		t.Helper()
		time.Sleep(50 * time.Millisecond)
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	write("routes/web.go", "package routes\n\nfunc Web(r *routing.Router) {\n\tr.Get(\"/a\", h)\n\tr.Get(\"/b\", h)\n\tr.Get(\"/\", h).As(\"home\")\n}\n")
	before := count()
	if got := home(); got != 6 {
		t.Errorf("after the change: line %d, want 6, read from the file", got)
	}
	idle()
	if count() != before+1 {
		t.Errorf("a stale definition reloads the routes: %d loads, want %d", count(), before+1)
	}
	if got := home(); got != 6 {
		t.Errorf("after the reload: line %d, want 6", got)
	}

	// A watched-file notice: a Go file of the app reloads the routes, a
	// generated one does not, and a change older than the last load does not.
	notice := func(name string) {
		c.notify("workspace/didChangeWatchedFiles", map[string]any{"changes": []map[string]any{{"uri": pathToURI(filepath.Join(root, filepath.FromSlash(name))), "type": 2}}})
		idle()
	}
	before = count()
	write("resources/views/zz_ideas_index.katana.go", "package views\n\n// regenerated\n")
	notice("resources/views/zz_ideas_index.katana.go")
	if count() != before {
		t.Errorf("a generated file reloaded the routes")
	}
	write("routes/web.go", "package routes\n\nfunc Web(r *routing.Router) {\n\tr.Get(\"/\", h).As(\"home\")\n}\n")
	notice("routes/web.go")
	if count() != before+1 {
		t.Errorf("a changed routes file: %d loads, want %d", count(), before+1)
	}
	if got := home(); got != 4 {
		t.Errorf("after the notice: line %d, want 4", got)
	}
	c.request("golara/routes", map[string]any{"uri": pathToURI(root), "refresh": true}) // a load later than the file
	before = count()
	notice("routes/web.go")
	if count() != before {
		t.Errorf("a change older than the last load reloaded the routes")
	}
}
