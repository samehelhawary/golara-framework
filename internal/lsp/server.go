package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/internal/gen/katana/compiler"
)

// Server is one language server session.
type Server struct {
	c *conn
	// Delay is how long the server waits after the last change before it
	// checks the views again; tests set 0.
	Delay time.Duration
	// ListRoutes lists an application's named routes; tests replace it.
	ListRoutes func(ctx context.Context, root string) ([]Route, error)
	// ListExports finds the export data of packages for typed
	// completion; tests replace it.
	ListExports func(ctx context.Context, root string, pkgs []string) (map[string]string, error)

	ctx   context.Context
	apps  map[string]*appRoutes // by application root
	types map[string]*typeEnv   // by module root, guarded by mu
	// typesWait is how long a completion waits for the export data of
	// the views' imports the first time.
	typesWait time.Duration

	mu          sync.Mutex
	docs        map[string]*document // by URI
	initialized bool
	shutdown    bool
	// runApp allows running the application (route:list); the client
	// turns it off with initializationOptions.runApp false, as VS Code
	// does for a workspace it does not trust.
	runApp    bool
	timers    map[string]*time.Timer // by views directory
	published map[string][]string    // views directory → URIs with diagnostics
	checking  map[string]*sync.Mutex // one check at a time per views directory
	wg        sync.WaitGroup
}

type document struct {
	uri, path, text, languageID string
	version                     int
}

// NewServer returns a server that reads requests from r and writes to w.
func NewServer(r io.Reader, w io.Writer) *Server {
	return &Server{
		c: newConn(r, w), Delay: 200 * time.Millisecond, ListRoutes: ListRoutes, ListExports: ListExports,
		ctx: context.Background(), apps: map[string]*appRoutes{}, types: map[string]*typeEnv{}, typesWait: 5 * time.Second,
		docs: map[string]*document{}, timers: map[string]*time.Timer{},
		published: map[string][]string{}, checking: map[string]*sync.Mutex{},
	}
}

// errExit ends Run after the exit notification.
var errExit = errors.New("exit")

// Run serves until the client sends exit, the input ends or ctx is done.
func (s *Server) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	s.ctx = ctx
	defer s.wg.Wait()
	defer cancel()
	msgs := make(chan *message)
	errs := make(chan error, 1)
	go func() {
		for {
			m, err := s.c.read()
			if err != nil {
				errs <- err
				return
			}
			msgs <- m
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-errs:
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		case m := <-msgs:
			if err := s.handle(m); err != nil {
				if errors.Is(err, errExit) {
					s.stopTimers()
					return nil
				}
				return err
			}
		}
	}
}

func (s *Server) stopTimers() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.timers {
		if t.Stop() {
			s.wg.Done()
		}
	}
}

func (s *Server) handle(m *message) error {
	if m.Error != nil && m.Method == "" && m.ID == nil {
		return s.c.reply(nil, nil, m.Error) // a body that was not JSON
	}
	if m.Method == "" {
		return nil // a response to a request of ours
	}
	isRequest := m.ID != nil
	s.mu.Lock()
	ready, down := s.initialized, s.shutdown
	s.mu.Unlock()
	switch {
	case m.Method == "exit":
		return errExit
	case !ready && m.Method != "initialize":
		if isRequest {
			return s.c.reply(m.ID, nil, &rpcError{Code: codeNotInitialized, Message: "not initialized"})
		}
		return nil
	case down && isRequest:
		return s.c.reply(m.ID, nil, &rpcError{Code: -32600, Message: "shut down"})
	}
	if m.Method == "golara/routes" && isRequest {
		// It can wait for a build of the application: answer later.
		var p struct {
			URI     string `json:"uri"`
			Refresh bool   `json:"refresh"`
		}
		if rerr := decode(m, &p); rerr != nil {
			return s.c.reply(m.ID, nil, rerr)
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			result, rerr := s.routesRequest(p.URI, p.Refresh)
			_ = s.c.reply(m.ID, result, rerr)
		}()
		return nil
	}
	result, rerr := s.dispatch(m)
	if !isRequest {
		return nil
	}
	return s.c.reply(m.ID, result, rerr)
}

func decode(m *message, v any) *rpcError {
	if err := json.Unmarshal(m.Params, v); err != nil {
		return &rpcError{Code: codeInvalidParams, Message: err.Error()}
	}
	return nil
}

func (s *Server) dispatch(m *message) (any, *rpcError) {
	switch m.Method {
	case "initialize":
		var p struct {
			InitializationOptions struct {
				RunApp *bool `json:"runApp"`
			} `json:"initializationOptions"`
		}
		_ = json.Unmarshal(m.Params, &p)
		s.mu.Lock()
		s.initialized = true
		s.runApp = p.InitializationOptions.RunApp == nil || *p.InitializationOptions.RunApp
		s.mu.Unlock()
		return map[string]any{
			"capabilities": map[string]any{
				"textDocumentSync": map[string]any{"openClose": true, "change": 1, "save": map[string]any{"includeText": false}},
				"completionProvider": map[string]any{
					"triggerCharacters": []string{"@", "-", ":", `"`, "'", " ", "."},
				},
				"hoverProvider":      true,
				"definitionProvider": true,
			},
			"serverInfo": map[string]any{"name": "golara lsp"},
		}, nil
	case "initialized", "$/cancelRequest", "$/setTrace", "workspace/didChangeConfiguration":
		return nil, nil
	case "workspace/didChangeWatchedFiles":
		// Go files changed on disk, maybe outside the editor (a git
		// checkout, a script, a generator): the routes and the types of
		// their application may have changed.
		var p struct {
			Changes []struct {
				URI string `json:"uri"`
			} `json:"changes"`
		}
		if err := decode(m, &p); err != nil {
			return nil, err
		}
		apps, modules := map[string]time.Time{}, map[string]bool{}
		for _, ch := range p.Changes {
			path, ok := uriToPath(ch.URI)
			base := filepath.Base(path)
			if !ok || (!strings.HasSuffix(base, ".go") && base != "go.mod") {
				continue
			}
			if root, ok := moduleRoot(filepath.Dir(path)); ok {
				modules[root] = true
			}
			// Generated files (zz_*) do not declare routes; golara gen
			// views writes many of them at each template save.
			if strings.HasPrefix(base, "zz_") {
				continue
			}
			if root, ok := appRoot(path); ok {
				mod := time.Now()
				if st, err := os.Stat(path); err == nil {
					mod = st.ModTime()
				}
				if mod.After(apps[root]) {
					apps[root] = mod
				}
			}
		}
		for root := range modules {
			s.forgetTypes(root)
		}
		for root, mod := range apps {
			s.reloadIfChanged(root, mod)
		}
		return nil, nil
	case "shutdown":
		s.mu.Lock()
		s.shutdown = true
		s.mu.Unlock()
		return nil, nil
	case "textDocument/didOpen":
		var p struct {
			TextDocument struct {
				URI, LanguageID, Text string
				Version               int
			} `json:"textDocument"`
		}
		if err := decode(m, &p); err != nil {
			return nil, err
		}
		td := p.TextDocument
		path, _ := uriToPath(td.URI)
		s.mu.Lock()
		s.docs[td.URI] = &document{uri: td.URI, path: path, text: td.Text, version: td.Version, languageID: td.LanguageID}
		s.mu.Unlock()
		s.schedule(path)
		if root, ok := appRoot(path); ok {
			a := s.appRoutes(root)
			a.mu.Lock()
			first := !a.tried
			a.mu.Unlock()
			if first {
				s.loadRoutes(root)
			}
		}
		return nil, nil
	case "textDocument/didChange":
		var p struct {
			TextDocument struct {
				URI     string
				Version int
			} `json:"textDocument"`
			ContentChanges []struct {
				Range *Range `json:"range"`
				Text  string `json:"text"`
			} `json:"contentChanges"`
		}
		if err := decode(m, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		d := s.docs[p.TextDocument.URI]
		if d != nil {
			for _, ch := range p.ContentChanges {
				if ch.Range == nil {
					d.text = ch.Text
					continue
				}
				// Incremental changes, should a client send them anyway.
				starts := lineStarts(d.text)
				a, b := offsetOf(d.text, starts, ch.Range.Start), offsetOf(d.text, starts, ch.Range.End)
				d.text = d.text[:a] + ch.Text + d.text[b:]
			}
			d.version = p.TextDocument.Version
		}
		s.mu.Unlock()
		if d != nil {
			s.schedule(d.path)
		}
		return nil, nil
	case "textDocument/didSave", "textDocument/didClose":
		var p struct {
			TextDocument struct{ URI string } `json:"textDocument"`
		}
		if err := decode(m, &p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		d := s.docs[p.TextDocument.URI]
		if m.Method == "textDocument/didClose" {
			delete(s.docs, p.TextDocument.URI)
		}
		s.mu.Unlock()
		if d != nil {
			s.schedule(d.path)
			// A saved Go file of the application may change its routes.
			if m.Method == "textDocument/didSave" && strings.HasSuffix(d.path, ".go") {
				if root, ok := appRoot(d.path); ok {
					s.loadRoutes(root)
				}
				if root, ok := moduleRoot(filepath.Dir(d.path)); ok {
					s.forgetTypes(root)
				}
			}
		}
		return nil, nil
	case "textDocument/definition":
		var p positionParams
		if err := decode(m, &p); err != nil {
			return nil, err
		}
		return s.definition(p), nil
	case "golara/generatedFile":
		var p struct {
			URI string `json:"uri"`
		}
		if err := decode(m, &p); err != nil {
			return nil, err
		}
		return s.generatedFile(p.URI), nil
	case "textDocument/completion":
		var p positionParams
		if err := decode(m, &p); err != nil {
			return nil, err
		}
		return s.complete(p), nil
	case "textDocument/hover":
		var p positionParams
		if err := decode(m, &p); err != nil {
			return nil, err
		}
		return s.hover(p), nil
	}
	return nil, &rpcError{Code: codeMethodNotFound, Message: "method not found: " + m.Method}
}

type positionParams struct {
	TextDocument struct{ URI string } `json:"textDocument"`
	Position     Position             `json:"position"`
	// Context is a completion's: the character that triggered it.
	Context *struct {
		TriggerCharacter string `json:"triggerCharacter"`
	} `json:"context"`
}

// viewsDir returns the views root a template belongs to: the closest
// resources/views above it.
func viewsDir(path string) (string, bool) {
	for dir := filepath.Dir(path); ; {
		if strings.EqualFold(filepath.Base(dir), "views") && strings.EqualFold(filepath.Base(filepath.Dir(dir)), "resources") {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// schedule checks the views of path's application after Delay; changes
// in the meantime push the check back.
func (s *Server) schedule(path string) {
	if !strings.HasSuffix(path, compiler.Suffix) {
		return
	}
	dir, ok := viewsDir(path)
	if !ok {
		dir = filepath.Dir(path) // a template outside resources/views: checked with its folder
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// A timer stopped before it fired never runs its function: release
	// its count here. One that already fired releases its own.
	if old := s.timers[dir]; old != nil && old.Stop() {
		s.wg.Done()
	}
	s.wg.Add(1)
	s.timers[dir] = time.AfterFunc(s.Delay, func() {
		defer s.wg.Done()
		s.check(dir)
	})
}

// Diagnostic is the protocol's.
type Diagnostic struct {
	Range    Range  `json:"range"`
	Severity int    `json:"severity"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}

// check compiles the views under dir, with the open documents as they
// are in the editor, and publishes the errors.
func (s *Server) check(dir string) {
	s.mu.Lock()
	lock := s.checking[dir]
	if lock == nil {
		lock = &sync.Mutex{}
		s.checking[dir] = lock
	}
	overlay := map[string][]byte{}
	// The open documents by relative path, their text copied: a change
	// replaces it while the views are checked.
	open := map[string]document{}
	for _, d := range s.docs {
		if rel, ok := relativeTemplate(dir, d.path); ok {
			overlay[rel] = []byte(d.text)
			open[rel] = *d
		}
	}
	s.mu.Unlock()
	lock.Lock()
	defer lock.Unlock()

	byURI := map[string][]Diagnostic{}
	for _, err := range compiler.Check(compiler.Options{Dir: dir, Overlay: overlay}) {
		var e *compiler.Error
		if !errors.As(err, &e) || e.Pos.File == "" {
			_ = s.c.notify("window/logMessage", map[string]any{"type": 1, "message": err.Error()})
			continue
		}
		rel := filepath.ToSlash(e.Pos.File)
		uri, text := "", ""
		if d, ok := open[rel]; ok {
			uri, text = d.uri, d.text
		} else {
			path := filepath.Join(dir, filepath.FromSlash(rel))
			src, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			uri, text = pathToURI(path), string(src)
		}
		byURI[uri] = append(byURI[uri], Diagnostic{Range: errorRange(text, e.Pos), Severity: 1, Source: "katana", Message: e.Msg})
	}
	s.mu.Lock()
	previous := s.published[dir]
	var now []string
	for uri := range byURI {
		now = append(now, uri)
	}
	sort.Strings(now)
	s.published[dir] = now
	s.mu.Unlock()
	for _, uri := range previous {
		if _, still := byURI[uri]; !still {
			_ = s.c.notify("textDocument/publishDiagnostics", map[string]any{"uri": uri, "diagnostics": []Diagnostic{}})
		}
	}
	for _, uri := range now {
		_ = s.c.notify("textDocument/publishDiagnostics", map[string]any{"uri": uri, "diagnostics": byURI[uri]})
	}
}

// errorRange returns the range of an error at pos: the directive, tag
// or word that starts there.
func errorRange(text string, pos compiler.Pos) Range {
	starts := lineStarts(text)
	line := pos.Line - 1
	if line < 0 {
		line = 0
	}
	if line >= len(starts) {
		line = len(starts) - 1
	}
	l := lineAt(text, starts, line)
	col := pos.Col - 1
	if col < 0 {
		col = 0
	}
	if col > len(l) {
		col = len(l)
	}
	end := col
	if end < len(l) && (l[end] == '@' || l[end] == '<' || l[end] == '{') {
		end++
	}
	for end < len(l) && end-col < 60 && l[end] != ' ' && l[end] != '\t' && l[end] != '(' && l[end] != '>' {
		end++
	}
	if end == col && end < len(l) {
		end++
	}
	off := starts[line]
	return Range{Start: positionOf(text, starts, off+col), End: positionOf(text, starts, off+end)}
}

func (s *Server) doc(uri string) *document {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.docs[uri]; d != nil {
		cp := *d
		return &cp
	}
	return nil
}

// readTemplate returns a template's text: the open buffer, else the file.
func (s *Server) readTemplate(path string) ([]byte, error) {
	s.mu.Lock()
	for _, d := range s.docs {
		if samePath(d.path, path) {
			text := d.text
			s.mu.Unlock()
			return []byte(text), nil
		}
	}
	s.mu.Unlock()
	return os.ReadFile(path)
}
