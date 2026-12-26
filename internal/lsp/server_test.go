package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// client drives a Server over pipes, as an editor would.
type client struct {
	srv  *Server
	t    *testing.T
	in   *io.PipeWriter
	conn *conn
	mu   sync.Mutex
	msgs []*message
	cond *sync.Cond
	done chan error
	id   int
}

func startServer(t *testing.T) *client {
	t.Helper()
	cr, sw := io.Pipe() // server → client
	sr, cw := io.Pipe() // client → server
	srv := NewServer(sr, sw)
	srv.Delay = 0
	c := &client{srv: srv, t: t, in: cw, conn: newConn(cr, cw), done: make(chan error, 1)}
	c.cond = sync.NewCond(&c.mu)
	go func() { c.done <- srv.Run(context.Background()); _ = sw.Close() }()
	go func() {
		for {
			m, err := c.conn.read()
			if err != nil {
				c.mu.Lock()
				c.cond.Broadcast()
				c.mu.Unlock()
				return
			}
			c.mu.Lock()
			c.msgs = append(c.msgs, m)
			c.cond.Broadcast()
			c.mu.Unlock()
		}
	}()
	t.Cleanup(func() { _ = cw.Close() })
	return c
}

// wait returns the first message received that matches, waiting up to
// five seconds, and removes it.
func (c *client) wait(what string, match func(*message) bool) *message {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	timer := time.AfterFunc(5*time.Second, func() { c.mu.Lock(); c.cond.Broadcast(); c.mu.Unlock() })
	defer timer.Stop()
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		for i, m := range c.msgs {
			if match(m) {
				c.msgs = append(c.msgs[:i], c.msgs[i+1:]...)
				return m
			}
		}
		if time.Now().After(deadline) {
			var got []string
			for _, m := range c.msgs {
				got = append(got, m.Method+" "+string(m.Params)+string(m.Result))
			}
			c.t.Fatalf("no %s; received:\n%s", what, strings.Join(got, "\n"))
		}
		c.cond.Wait()
	}
}

func (c *client) request(method string, params any) json.RawMessage {
	c.t.Helper()
	c.id++
	id := json.RawMessage(fmt.Sprint(c.id))
	raw, _ := json.Marshal(params)
	if err := c.conn.write(&message{ID: &id, Method: method, Params: raw}); err != nil {
		c.t.Fatal(err)
	}
	m := c.wait("reply to "+method, func(m *message) bool { return m.ID != nil && string(*m.ID) == string(id) })
	if m.Error != nil {
		c.t.Fatalf("%s: %s", method, m.Error.Message)
	}
	return m.Result
}

func (c *client) notify(method string, params any) {
	c.t.Helper()
	if err := c.conn.notify(method, params); err != nil {
		c.t.Fatal(err)
	}
}

// diagnostics waits for the diagnostics published for uri.
func (c *client) diagnostics(uri string) []Diagnostic {
	c.t.Helper()
	m := c.wait("diagnostics for "+uri, func(m *message) bool {
		if m.Method != "textDocument/publishDiagnostics" {
			return false
		}
		var p struct{ URI string }
		_ = json.Unmarshal(m.Params, &p)
		return p.URI == uri
	})
	var p struct{ Diagnostics []Diagnostic }
	if err := json.Unmarshal(m.Params, &p); err != nil {
		c.t.Fatal(err)
	}
	return p.Diagnostics
}

// app writes a small application's views and returns the views root.
func app(t *testing.T, files map[string]string) string {
	t.Helper()
	views := filepath.Join(t.TempDir(), "resources", "views")
	files["helpers.go"] = "package views\n"
	for name, body := range files {
		p := filepath.Join(views, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return views
}

func (c *client) open(path, text string) string {
	uri := pathToURI(path)
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "katana", "version": 1, "text": text}})
	return uri
}

func (c *client) initialize() {
	c.t.Helper()
	res := c.request("initialize", map[string]any{"processId": nil, "capabilities": map[string]any{}})
	if !strings.Contains(string(res), `"completionProvider"`) || !strings.Contains(string(res), `"hoverProvider":true`) {
		c.t.Fatalf("capabilities: %s", res)
	}
	c.notify("initialized", map[string]any{})
}

func TestDiagnosticsFollowTheBuffer(t *testing.T) {
	views := app(t, map[string]string{"home.katana.html": "<p>home</p>"})
	c := startServer(t)
	c.initialize()
	uri := c.open(filepath.Join(views, "home.katana.html"), "<p>ok</p>\n  @if(x\n")
	diags := c.diagnostics(uri)
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %+v", diags)
	}
	if d := diags[0]; d.Range.Start.Line != 1 || d.Range.Start.Character != 5 || !strings.Contains(d.Message, "not closed") || d.Severity != 1 || d.Source != "katana" {
		t.Errorf("diagnostic = %+v", d)
	}
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": uri, "version": 2},
		"contentChanges": []map[string]any{{"text": "<p>ok</p>\n  @if(x) y @endif\n"}},
	})
	if diags := c.diagnostics(uri); len(diags) != 0 {
		t.Fatalf("after the fix: %+v", diags)
	}
}

func TestDiagnosticsOfTemplatesThatUseAComponent(t *testing.T) {
	views := app(t, map[string]string{
		"components/card.katana.html": "@props(title string)\n<div>{{ title }}</div>",
		"index.katana.html":           `<x-card title="a" />` + "\n" + `<x-nosuch />`,
	})
	c := startServer(t)
	c.initialize()
	// Opening the card checks the whole views root: index's unknown
	// component is reported on index, which is not open.
	c.open(filepath.Join(views, "components", "card.katana.html"), "@props(title string)\n<div>{{ title }}</div>")
	diags := c.diagnostics(pathToURI(filepath.Join(views, "index.katana.html")))
	if len(diags) != 1 || !strings.Contains(diags[0].Message, "unknown component <x-nosuch>") || diags[0].Range.Start.Line != 1 {
		t.Fatalf("index diagnostics = %+v", diags)
	}
}

func labels(t *testing.T, res json.RawMessage) []string {
	t.Helper()
	var list struct{ Items []CompletionItem }
	if string(res) == "null" {
		return nil
	}
	if err := json.Unmarshal(res, &list); err != nil {
		t.Fatalf("%v: %s", err, res)
	}
	var out []string
	for _, it := range list.Items {
		out = append(out, it.Label)
	}
	return out
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestCompletion(t *testing.T) {
	views := app(t, map[string]string{
		"components/idea/card.katana.html":   "@props(idea string, userId int = 0)\n<div></div>",
		"components/alert/index.katana.html": "<div></div>",
		"ideas/show.katana.html":             "show",
	})
	c := startServer(t)
	c.initialize()
	text := "@fo\n<x-id\n<x-idea.card :\n@include(\"ide\nmail joe@els\n<x-idea.card :idea=\"a > b\" u"
	uri := c.open(filepath.Join(views, "ideas", "index.katana.html"), text)
	at := func(line, char int) []string {
		return labels(t, c.request("textDocument/completion", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": line, "character": char}}))
	}
	if got := at(0, 3); !has(got, "@foreach") || !has(got, "@forelse") {
		t.Errorf("@fo: %v", got)
	}
	if got := at(1, 5); !has(got, "idea.card") || !has(got, "alert") || has(got, "ideas.show") {
		t.Errorf("<x-id: %v", got)
	}
	if got := at(2, 14); !has(got, "idea") || !has(got, "user-id") {
		t.Errorf("props: %v", got)
	}
	if got := at(3, 13); !has(got, "ideas.show") || !has(got, "ideas.index") {
		t.Errorf("views: %v", got)
	}
	if got := at(4, 12); got != nil {
		t.Errorf("an e-mail address completes: %v", got)
	}
	if got := at(5, 29); !has(got, "user-id") {
		t.Errorf("props after a quoted >: %v", got)
	}
}

func hoverText(t *testing.T, res json.RawMessage) string {
	t.Helper()
	var h struct{ Contents markup }
	if string(res) == "null" {
		return ""
	}
	if err := json.Unmarshal(res, &h); err != nil {
		t.Fatal(err)
	}
	return h.Contents.Value
}

func TestHover(t *testing.T) {
	views := app(t, map[string]string{"components/card.katana.html": "@props(title string, open bool = false)\n<div></div>"})
	c := startServer(t)
	c.initialize()
	uri := c.open(filepath.Join(views, "page.katana.html"), "@foreach(xs as x) <x-card title=\"t\" /> joe@else.com @endforeach")
	at := func(char int) string {
		return hoverText(t, c.request("textDocument/hover", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 0, "character": char}}))
	}
	if got := at(3); !strings.Contains(got, "**@foreach**") || !strings.Contains(got, "@endforeach") {
		t.Errorf("@foreach: %q", got)
	}
	if got := at(22); !strings.Contains(got, "components/card.katana.html") || !strings.Contains(got, "| `open` | `bool` | `false` |") {
		t.Errorf("<x-card: %q", got)
	}
	if got := at(42); got != "" {
		t.Errorf("e-mail address: %q", got)
	}
}

func TestLifecycle(t *testing.T) {
	c := startServer(t)
	// Before initialize, requests fail.
	c.id++
	id := json.RawMessage(fmt.Sprint(c.id))
	_ = c.conn.write(&message{ID: &id, Method: "textDocument/hover", Params: json.RawMessage(`{}`)})
	if m := c.wait("not initialized", func(m *message) bool { return m.ID != nil && string(*m.ID) == string(id) }); m.Error == nil || m.Error.Code != codeNotInitialized {
		t.Fatalf("before initialize: %+v", m)
	}
	c.initialize()
	if res := c.request("shutdown", nil); string(res) != "null" {
		t.Errorf("shutdown = %s", res)
	}
	c.notify("exit", nil)
	select {
	case err := <-c.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after exit")
	}
}

func TestPositions(t *testing.T) {
	text := "a😀b\nsecond\r\nthird"
	starts := lineStarts(text)
	if got := positionOf(text, starts, strings.Index(text, "b")); got != (Position{0, 3}) {
		t.Errorf("after the emoji: %+v", got)
	}
	if got := offsetOf(text, starts, Position{0, 3}); text[got] != 'b' {
		t.Errorf("offset of 0:3 = %d", got)
	}
	if got := offsetOf(text, starts, Position{1, 99}); text[got] != '\r' {
		t.Errorf("past the end of line 1: %q", text[got:])
	}
	if lineAt(text, starts, 1) != "second" {
		t.Errorf("line 1 = %q", lineAt(text, starts, 1))
	}
	p := filepath.Join(t.TempDir(), "a b", "c.katana.html")
	if back, ok := uriToPath(pathToURI(p)); !ok || !samePath(back, p) {
		t.Errorf("uri round trip: %s → %s → %s", p, pathToURI(p), back)
	}
}
