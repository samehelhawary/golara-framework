package foundation

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/routing"
)

// routeListCommand ports the source framework's route:list command.
type routeListCommand struct{ app *App }

func (*routeListCommand) Signature() string {
	return "route:list" +
		" {--json : Output the route list as JSON}" +
		" {--method= : Filter the routes by method}" +
		" {--action= : Filter the routes by action}" +
		" {--name= : Filter the routes by name}" +
		" {--domain= : Filter the routes by domain}" +
		" {--middleware= : Filter the routes by middleware}" +
		" {--path= : Only show routes matching the given path pattern}" +
		" {--except-path= : Do not display the routes matching the given path pattern}" +
		" {--r|reverse : Reverse the ordering of the routes}" +
		" {--sort=uri : The column (domain, method, uri, name, action, middleware, definition) to sort by}" +
		" {--except-vendor : Do not display routes defined by vendor packages}" +
		" {--only-vendor : Only display routes defined by vendor packages}"
}

func (*routeListCommand) Description() string { return "List all registered routes" }

// routeRow is one route as route:list shows it. The JSON keys match the
// source framework's --json output.
type routeRow struct {
	Domain     *string  `json:"domain"`
	Method     string   `json:"method"`
	URI        string   `json:"uri"`
	Name       *string  `json:"name"`
	Action     string   `json:"action"`
	Middleware []string `json:"middleware"`
	// Path is where a closure route's function is defined (file:line),
	// null for other routes.
	Path *string `json:"path"`
	// Vendor reports a route whose handler is defined in a dependency.
	Vendor bool `json:"vendor"`
	// Definition is where the route was registered (file:line, relative
	// to the base path when it is inside it), such as routes/web.go:31;
	// null when unknown. Editors jump to it from a route name.
	Definition *string `json:"definition"`
}

func (c *routeListCommand) Handle(_ context.Context, io *console.IO) error {
	rows := c.rows(io)
	if len(rows) == 0 {
		if io.OptionBool("json") {
			io.Writeln("[]")
			return nil
		}
		io.Components().Error("Your application doesn't have any routes matching the given criteria.")
		return console.Exit(1)
	}
	if io.OptionBool("json") {
		data, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		io.Writeln(string(data))
		return nil
	}
	c.printCLI(io, rows)
	return nil
}

func (c *routeListCommand) rows(io *console.IO) []routeRow {
	method := strings.ToUpper(io.Option("method"))
	action := io.Option("action")
	name := io.Option("name")
	domain := io.Option("domain")
	middleware := io.Option("middleware")
	exceptVendor, onlyVendor := io.OptionBool("except-vendor"), io.OptionBool("only-vendor")
	paths := splitList(io.Option("path"))
	except := splitList(io.Option("except-path"))

	var rows []routeRow
	for _, rt := range c.app.router.Routes() {
		rawMethods := strings.Join(rt.Methods(), "|")
		row := routeRow{
			Method:     methodLabel(rt.Methods()),
			URI:        resolveRouteURI(rt),
			Action:     actionLabel(rt.Action()),
			Middleware: rt.GatheredMiddleware(),
		}
		file, line, framework := handlerSource(rt.Handler())
		if row.Action == "Closure" && file != "" {
			path := c.relativePath(file) + ":" + strconv.Itoa(line)
			row.Path = &path
		}
		row.Vendor = file != "" && !framework && c.isVendorFile(file)
		if f, l := rt.Definition(); f != "" {
			def := c.relativePath(f) + ":" + strconv.Itoa(l)
			row.Definition = &def
		}
		if row.Middleware == nil {
			row.Middleware = []string{}
		}
		if d := rt.DomainPattern(); d != "" {
			row.Domain = &d
		}
		if n := rt.Name(); n != "" {
			row.Name = &n
		}
		switch {
		case method != "" && !strings.Contains(rawMethods, method):
			continue
		case action != "" && !strings.Contains(row.Action, action):
			continue
		case middleware != "" && !strings.Contains(strings.Join(row.Middleware, "\n"), middleware):
			continue
		case exceptVendor && row.Vendor, onlyVendor && !row.Vendor:
			continue
		case name != "" && (row.Name == nil || !strings.Contains(*row.Name, name)):
			continue
		case domain != "" && (row.Domain == nil || !strings.Contains(*row.Domain, domain)):
			continue
		case len(paths) > 0 && !containsAny(row.URI, paths):
			continue
		case len(except) > 0 && containsAny(row.URI, except):
			continue
		}
		rows = append(rows, row)
	}

	if sortKey := io.Option("sort"); sortKey != "definition" {
		keys := strings.Split(sortKey, ",")
		slices.SortStableFunc(rows, func(a, b routeRow) int {
			for _, k := range keys {
				if c := strings.Compare(sortValue(a, k), sortValue(b, k)); c != 0 {
					return c
				}
			}
			return 0
		})
	}
	if io.OptionBool("reverse") {
		slices.Reverse(rows)
	}
	return rows
}

// allVerbs is the source framework's Router::$verbs. A route answering to all
// of them is shown as ANY.
var allVerbs = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "QUERY"}

func methodLabel(methods []string) string {
	if len(methods) == len(allVerbs) {
		all := true
		for _, v := range allVerbs {
			if !slices.Contains(methods, v) {
				all = false
				break
			}
		}
		if all {
			return "ANY"
		}
	}
	return strings.Join(methods, "|")
}

func sortValue(r routeRow, key string) string {
	switch key {
	case "domain":
		if r.Domain != nil {
			return *r.Domain
		}
		return ""
	case "method":
		return r.Method
	case "name":
		if r.Name != nil {
			return *r.Name
		}
		return ""
	case "action":
		return r.Action
	case "middleware":
		return strings.Join(r.Middleware, "\n")
	default:
		return r.URI
	}
}

func splitList(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.Trim(strings.TrimSpace(p), "/"); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func containsAny(uri string, parts []string) bool {
	uri = strings.TrimPrefix(uri, "/")
	for _, p := range parts {
		if strings.HasPrefix(uri, p) || strings.Contains(uri, p) {
			return true
		}
	}
	return false
}

// resolveRouteURI adds the binding fields back to the URI, as the source's
// resolveUri does: "users/{user:name}".
func resolveRouteURI(rt *routing.Route) string {
	uri := rt.URI()
	for param, field := range rt.BindingFields() {
		if field != "" {
			uri = strings.ReplaceAll(uri, "{"+param+"}", "{"+param+":"+field+"}")
		}
	}
	return uri
}

// frameworkPrefix is the import path prefix of the framework's own
// functions, whose routes (redirects, health checks) are never vendor
// routes, as the source's isFrameworkController.
const frameworkPrefix = "github.com/samehelhawary/golara-framework/"

// handlerSource returns the file and line where the handler function is
// defined, and whether it belongs to the framework. It reads the code
// pointer from fmt's %p formatting, so no reflection is needed.
func handlerSource(h any) (file string, line int, framework bool) {
	pc, err := strconv.ParseUint(strings.TrimPrefix(fmt.Sprintf("%p", h), "0x"), 16, 64)
	if err != nil || pc == 0 {
		return "", 0, false
	}
	fn := runtime.FuncForPC(uintptr(pc))
	if fn == nil {
		return "", 0, false
	}
	file, line = fn.FileLine(fn.Entry())
	name := fn.Name()
	framework = strings.HasPrefix(name, frameworkPrefix)
	return file, line, framework
}

// relativePath is the source's getClosurePath: the file relative to the
// base path, or else to the working directory, with forward slashes.
func (c *routeListCommand) relativePath(file string) string {
	for _, base := range []string{c.app.BasePath(), workingDir()} {
		if base == "" {
			continue
		}
		if rel, err := filepath.Rel(base, filepath.FromSlash(file)); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(file)
}

func workingDir() string {
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return wd
}

// isVendorFile reports a file in the base path's vendor directory or in
// the Go module cache: a dependency rather than the application.
func (c *routeListCommand) isVendorFile(file string) bool {
	f := filepath.ToSlash(file)
	if strings.Contains(f, "/pkg/mod/") {
		return true
	}
	vendor := filepath.ToSlash(c.app.BasePath("vendor")) + "/"
	return strings.HasPrefix(f, vendor)
}

// shortPath shows a file in the Go module cache from its module path on
// (github.com/…@v1.2.3/file.go), as the source shows vendor/…: the cache
// is under the user's home folder, and its full path says nothing more.
// Only the table is shortened; --json keeps the path editors open.
func shortPath(p string) string {
	if i := strings.LastIndex(p, "/pkg/mod/"); i >= 0 {
		return p[i+len("/pkg/mod/"):]
	}
	return p
}

// closureRe matches the names Go gives anonymous functions (pkg.fn.func1).
var closureRe = regexp.MustCompile(`\.func\d+(\.\d+)*$`)

// actionLabel reports anonymous functions as "Closure", as the source
// framework does.
func actionLabel(action string) string {
	if action == "" || closureRe.MatchString(action) {
		return "Closure"
	}
	// A method value (ctrl.Show) is named "pkg.(*ctrl).Show-fm".
	return strings.TrimSuffix(action, "-fm")
}

var routeParamRe = regexp.MustCompile(`(\{[^}]+\})`)

// printCLI renders the rows the way the source framework's forCli does:
//
//	GET|HEAD       posts/{post} ........ posts.show › PostController@show
func (c *routeListCommand) printCLI(io *console.IO, rows []routeRow) {
	width := console.TerminalWidth()
	maxMethod := 0
	for _, r := range rows {
		maxMethod = max(maxMethod, len(r.Method))
	}

	io.NewLine(1)
	for _, r := range rows {
		// The source's uri: "/" for the root, "domain/path" with a domain.
		uri := strings.TrimPrefix(r.URI, "/")
		if r.Domain != nil {
			uri = *r.Domain + "/" + uri
		} else if uri == "" {
			uri = "/"
		}
		action := r.Action
		if action == "Closure" {
			// Like the source framework, closures show the route name and
			// where the closure is defined.
			action = ""
			if r.Path != nil {
				action = shortPath(*r.Path)
			}
		}
		if r.Name != nil {
			if action != "" {
				action = *r.Name + " › " + action
			} else {
				action = *r.Name
			}
		}

		spaces := strings.Repeat(" ", max(maxMethod+6-len(r.Method), 0))
		used := console.Width(r.Method+spaces+uri+action) + 6
		if action != "" {
			used++
		}
		dots := strings.Repeat(".", max(width-used, 0))
		if dots != "" {
			dots = " " + dots
		}
		// The source's rule: truncate the action only when the line would
		// overflow the terminal.
		if action != "" && !io.IsVerbose() && console.Width(r.Method+spaces+uri+action+dots) > width-6 {
			room := width - 7 - console.Width(r.Method+spaces+uri+dots)
			if room > 0 {
				action = truncateRunes(action, room) + "…"
			}
		}

		methods := strings.Split(r.Method, "|")
		for i, m := range methods {
			methods[i] = "<fg=" + verbColor(m) + ">" + m + "</>"
		}
		io.Writeln(fmt.Sprintf("  <options=bold>%s</> %s%s<fg=gray>%s %s</>",
			strings.Join(methods, "<fg=gray>|</>"),
			spaces,
			routeParamRe.ReplaceAllString(uri, "<fg=yellow>$1</>"),
			dots,
			action,
		))
		if io.IsVerbose() {
			for _, mw := range r.Middleware {
				io.Writeln(fmt.Sprintf("<fg=gray>         %s⇂ %s</>", strings.Repeat(" ", maxMethod), mw))
			}
		}
	}
	io.NewLine(1)
	count := fmt.Sprintf("Showing [%d] routes", len(rows))
	io.Writeln(strings.Repeat(" ", max(width-console.Width(count)-2, 0)) + "<options=bold>" + count + "</>")
	io.NewLine(1)
}

func verbColor(m string) string {
	switch m {
	case "ANY":
		return "red"
	case "GET", "HEAD", "OPTIONS":
		return "blue"
	case "POST", "PUT", "PATCH":
		return "yellow"
	case "DELETE":
		return "red"
	default:
		return "default"
	}
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if n >= len(r) {
		return s
	}
	return string(r[:n])
}

// compile-time check that the router exposes what route:list needs.
var _ = (*routing.Router).Routes
