package http

import (
	"fmt"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http/internal/debugpage"
)

// DebugQuery is a SQL query shown on the debug page (RenderOptions.Queries).
type DebugQuery struct {
	// Connection is the connection name.
	Connection string
	// SQL is the query.
	SQL string
	// Bindings are the query's bound values.
	Bindings []any
	// Time is how long the query took.
	Time time.Duration
}

// frameworkModule is the module path whose frames the debug page collapses
// as framework code.
const frameworkModule = "github.com/samehelhawary/golara-framework"

// maxChain caps the error chain shown on the debug page.
const maxChain = 50

// stackNote explains an empty stack on the debug page.
const stackNote = "Go errors carry no stack trace. Wrap the error with errors.WithStack where it is " +
	"created to see its origin here. Recovered panics are shown with the stack captured where " +
	"they were recovered; an error type can provide its own with a Callers() []uintptr method " +
	"(program counters from runtime.Callers)."

// Notes on the "Returned to the framework at" section of the debug page.
const (
	returnedNote = "The route handler returned the error to the framework here. The handler is " +
		"shown at its declaration (Go keeps no record of the line that returned), followed by " +
		"the middleware and the router that received the error."
	renderedNote = "Captured when the error reached the error renderer: the code that returned " +
		"it had already finished, so this is the path through which the framework received it."
)

// callersError is an error that recorded where it was created, with
// runtime.Callers.
type callersError interface {
	error
	Callers() []uintptr
}

// debugPage renders the developer error page for err.
func debugPage(c *Ctx, err error, status int, o *RenderOptions) string {
	p := &debugpage.Page{
		Type:        errorType(err),
		Message:     err.Error(),
		Status:      status,
		Method:      c.R.Method,
		URL:         maskedURL(c.R.URL),
		AppName:     o.AppName,
		Environment: o.Environment,
		Version:     o.Version,
		GoVersion:   runtime.Version(),
		Chain:       errorChain(withoutStack(err)),
		Headers:     debugHeaders(c),
		Query:       maskedValues(c.R.URL.Query()),
		Form:        debugForm(c),
		Runtime: []debugpage.KV{
			{Name: "Go version", Value: runtime.Version()},
			{Name: "Compiler", Value: runtime.Compiler},
			{Name: "OS / architecture", Value: runtime.GOOS + "/" + runtime.GOARCH},
			{Name: "CPUs", Value: strconv.Itoa(runtime.NumCPU())},
			{Name: "GOMAXPROCS", Value: strconv.Itoa(runtime.GOMAXPROCS(0))},
			{Name: "Goroutines", Value: strconv.Itoa(runtime.NumGoroutine())},
		},
	}
	if pe, ok := errors.AsType[*errors.PanicError](err); ok && len(pe.Stack) > 0 {
		p.Frames = debugpage.ParseStack(pe.Stack)
	} else if ce, ok := errors.AsType[callersError](err); ok {
		p.Frames = debugpage.CallerFrames(ce.Callers())
	}
	if len(p.Frames) == 0 {
		p.StackNote = stackNote
	}
	if _, panicked := errors.AsType[*errors.PanicError](err); !panicked {
		if ra := returnedAtFor(c, err); ra != nil {
			p.Returned = returnedFrames(ra)
			p.ReturnedNote = returnedNote
			if ra.rendered {
				p.ReturnedNote = renderedNote
			}
		}
	}
	dopts := debugpage.Options{FrameworkModule: frameworkModule, Editor: o.Editor}
	debugpage.Decorate(p.Frames, dopts)
	debugpage.Decorate(p.Returned, dopts)
	if r := c.Route(); r != nil {
		rt := &debugpage.Route{Name: r.Name(), URI: r.URI(), Methods: r.Methods()}
		for _, prm := range c.Params() {
			rt.Params = append(rt.Params, debugpage.KV{Name: prm.Key, Value: prm.Value})
		}
		p.Route = rt
	}
	if o.User != nil {
		p.UserID = o.User(c)
	}
	if o.Queries != nil {
		for _, q := range o.Queries(c) {
			dq := debugpage.Query{Connection: q.Connection, SQL: q.SQL, Time: q.Time.String()}
			if len(q.Bindings) > 0 {
				dq.Bindings = fmt.Sprint(q.Bindings)
			}
			p.Queries = append(p.Queries, dq)
		}
	}
	var b strings.Builder
	_ = debugpage.Render(&b, p)
	return b.String()
}

// errorChain lists the errors err wraps, depth first, following both
// Unwrap() error and Unwrap() []error. The annotations of errors.WithStack
// are not listed: the error they annotate is, marked "with stack".
func errorChain(err error) []debugpage.ChainEntry {
	var out []debugpage.ChainEntry
	var walk func(e error, depth int)
	add := func(w error, depth int) {
		note := ""
		if u := withoutStack(w); u != w { //nolint:errorlint // identity tells whether an annotation was removed
			w, note = u, "with stack"
		}
		if w == nil || len(out) >= maxChain {
			return
		}
		out = append(out, debugpage.ChainEntry{Depth: depth, Type: fmt.Sprintf("%T", w), Message: w.Error(), Note: note})
		walk(w, depth+1)
	}
	walk = func(e error, depth int) {
		switch u := e.(type) { //nolint:errorlint // walks the chain one level at a time
		case interface{ Unwrap() error }:
			add(u.Unwrap(), depth)
		case interface{ Unwrap() []error }:
			for _, w := range u.Unwrap() {
				add(w, depth)
			}
		}
	}
	walk(err, 1)
	return out
}

// debugHeaders returns the request headers, sorted, with the sensitive ones
// masked.
func debugHeaders(c *Ctx) []debugpage.KV {
	rows := make([]debugpage.KV, 0, len(c.R.Header))
	for k, vs := range c.R.Header {
		rows = append(rows, debugpage.KV{Name: k, Value: debugpage.Masked(k, strings.Join(vs, ", "))})
	}
	debugpage.SortKVs(rows)
	return rows
}

// maskedValues returns the values sorted by name, with the sensitive ones
// masked.
func maskedValues(v url.Values) []debugpage.KV {
	rows := make([]debugpage.KV, 0, len(v))
	for k, vs := range v {
		rows = append(rows, debugpage.KV{Name: k, Value: debugpage.Masked(k, strings.Join(vs, ", "))})
	}
	debugpage.SortKVs(rows)
	return rows
}

// maskedURL returns u with the values of sensitive query parameters
// replaced.
func maskedURL(u *url.URL) string {
	q := u.Query()
	masked := false
	for k := range q {
		if debugpage.Sensitive(k) {
			q[k] = []string{"redacted"}
			masked = true
		}
	}
	if !masked {
		return u.String()
	}
	cp := *u
	cp.RawQuery = q.Encode()
	return cp.String()
}

// debugForm returns the request body fields when the body was already
// parsed (by Input and friends, or by ParseForm); it never reads the body.
func debugForm(c *Ctx) []debugpage.KV {
	var rows []debugpage.KV
	switch {
	case c.state.bodyParsed && c.state.body != nil:
		flattenInput(&rows, "", c.state.body)
	case c.R.PostForm != nil:
		return maskedValues(c.R.PostForm)
	default:
		return nil
	}
	debugpage.SortKVs(rows)
	return rows
}

// flattenInput adds v to rows with dotted names, masking sensitive fields.
func flattenInput(rows *[]debugpage.KV, name string, v any) {
	join := func(k string) string {
		if name == "" {
			return k
		}
		return name + "." + k
	}
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			flattenInput(rows, join(k), t[k])
		}
	case []any:
		for i, e := range t {
			flattenInput(rows, join(strconv.Itoa(i)), e)
		}
	default:
		val := ""
		if v != nil {
			val = fmt.Sprint(v)
		}
		*rows = append(*rows, debugpage.KV{Name: name, Value: debugpage.Masked(name, val)})
	}
}
