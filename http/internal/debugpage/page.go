package debugpage

import (
	"bytes"
	"io"
	"slices"
	"strconv"
	"strings"
)

// Redacted replaces the value of a sensitive header or field.
const Redacted = "[redacted]"

// KV is a name and a value shown in a table.
type KV struct{ Name, Value string }

// ChainEntry is one wrapped error. Depth is 1 for the errors the reported
// error wraps directly, 2 for the ones they wrap, and so on.
type ChainEntry struct {
	Depth         int
	Type, Message string
	// Note annotates the entry, for example "with stack" for an error
	// annotated by errors.WithStack (the annotation itself is not listed).
	Note string
}

// Indent returns the CSS left padding for the entry's depth.
func (e ChainEntry) Indent() string { return strconv.Itoa((e.Depth-1)*16) + "px" }

// Route describes the matched route.
type Route struct {
	Name, URI string
	Methods   []string
	Params    []KV
}

// Query is one logged SQL query.
type Query struct {
	Connection, SQL, Bindings, Time string
}

// Page is everything the debug page shows.
type Page struct {
	Type, Message string
	Status        int
	Method, URL   string

	AppName, Environment, Version, GoVersion string

	Chain  []ChainEntry
	Frames []Frame
	// StackNote explains why there are no frames.
	StackNote string

	// Returned is the stack where the error was returned to the
	// framework; ReturnedNote explains it.
	Returned     []Frame
	ReturnedNote string

	Headers, Query, Form []KV
	Route                *Route
	UserID               string

	Runtime []KV
	Queries []Query
}

// sensitiveHeaders are always masked, whatever their name contains.
var sensitiveHeaders = []string{
	"authorization", "proxy-authorization", "cookie", "set-cookie", "x-csrf-token", "x-xsrf-token",
}

// Sensitive reports whether a header or field named name holds a value
// that must not be shown: the authorization, cookie and CSRF headers, and
// any name containing "token", "secret", "password" or "key"
// (case-insensitively).
func Sensitive(name string) bool {
	n := strings.ToLower(name)
	if slices.Contains(sensitiveHeaders, n) {
		return true
	}
	for _, s := range []string{"token", "secret", "password", "key"} {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}

// Masked returns value, or Redacted when name is Sensitive.
func Masked(name, value string) string {
	if Sensitive(name) {
		return Redacted
	}
	return value
}

// SortKVs sorts rows by name, then value.
func SortKVs(rows []KV) {
	slices.SortStableFunc(rows, func(a, b KV) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Value, b.Value)
	})
}

// AppFrames counts the application frames.
func (p *Page) AppFrames() int {
	n := 0
	for _, f := range p.Frames {
		if f.IsApp() {
			n++
		}
	}
	return n
}

// MarkdownFrames is how many frames the Markdown report lists.
const MarkdownFrames = 15

// Markdown returns the plain-text report the page's copy button copies:
// the error, its chain and the top frames.
func (p *Page) Markdown() string {
	var b strings.Builder
	b.WriteString("# " + p.Type + ": " + p.Message + "\n\n")
	b.WriteString("- Status: " + strconv.Itoa(p.Status) + "\n")
	b.WriteString("- Request: " + p.Method + " " + p.URL + "\n")
	if p.Route != nil && (p.Route.Name != "" || p.Route.URI != "") {
		b.WriteString("- Route: " + strings.TrimSpace(p.Route.Name+" "+p.Route.URI) + "\n")
	}
	b.WriteString("- Go: " + p.GoVersion + "\n")
	if p.Version != "" {
		b.WriteString("- Framework: " + p.Version + "\n")
	}
	if len(p.Chain) > 0 {
		b.WriteString("\n## Error chain\n\n")
		for _, e := range p.Chain {
			b.WriteString(strings.Repeat("  ", e.Depth-1) + "- `" + e.Type + "`")
			if e.Note != "" {
				b.WriteString(" (" + e.Note + ")")
			}
			b.WriteString(": " + e.Message + "\n")
		}
	}
	markdownFrames(&b, "Stack", p.Frames)
	markdownFrames(&b, "Returned to the framework at", p.Returned)
	return b.String()
}

// markdownFrames writes a section listing the top frames.
func markdownFrames(b *strings.Builder, title string, frames []Frame) {
	if len(frames) == 0 {
		return
	}
	b.WriteString("\n## " + title + "\n\n")
	for i, f := range frames {
		if i == MarkdownFrames {
			b.WriteString("- ... " + strconv.Itoa(len(frames)-i) + " more\n")
			break
		}
		b.WriteString(strconv.Itoa(i+1) + ". `" + f.Func + "` " + f.Location())
		if !f.IsApp() {
			b.WriteString(" (" + f.Kind.String() + ")")
		}
		if f.Handler {
			b.WriteString(" (handler)")
		}
		b.WriteString("\n")
	}
}

// Render writes the page as an HTML document.
func Render(w io.Writer, p *Page) error {
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, p); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}
