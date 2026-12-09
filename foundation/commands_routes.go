package foundation

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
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
		" {--name= : Filter the routes by name}" +
		" {--domain= : Filter the routes by domain}" +
		" {--path= : Only show routes matching the given path pattern}" +
		" {--except-path= : Do not display the routes matching the given path pattern}" +
		" {--r|reverse : Reverse the ordering of the routes}" +
		" {--sort=uri : The column (domain, method, uri, name, action) to sort by}"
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
	name := io.Option("name")
	domain := io.Option("domain")
	paths := splitList(io.Option("path"))
	except := splitList(io.Option("except-path"))

	var rows []routeRow
	for _, rt := range c.app.router.Routes() {
		rawMethods := strings.Join(rt.Methods(), "|")
		row := routeRow{
			Method:     methodLabel(rt.Methods()),
			URI:        rt.URI(),
			Action:     actionLabel(rt.Action()),
			Middleware: rt.GatheredMiddleware(),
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

	sortKey := io.Option("sort")
	slices.SortStableFunc(rows, func(a, b routeRow) int {
		return strings.Compare(sortValue(a, sortKey), sortValue(b, sortKey))
	})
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

// closureRe matches the names Go gives anonymous functions (pkg.fn.func1).
var closureRe = regexp.MustCompile(`\.func\d+(\.\d+)*$`)

// actionLabel reports anonymous functions as "Closure", as the source
// framework does.
func actionLabel(action string) string {
	if action == "" || closureRe.MatchString(action) {
		return "Closure"
	}
	return action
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
		uri := strings.TrimPrefix(r.URI, "/")
		if uri == "" {
			uri = "/"
		}
		if r.Domain != nil {
			uri = *r.Domain + "/" + uri
		}
		action := r.Action
		if action == "Closure" {
			// Like the source framework, closures show only the route name.
			action = ""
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
