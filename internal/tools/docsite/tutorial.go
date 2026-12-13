package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A tutorial page is replayed from its own source, so the page cannot
// drift from an application that works. Three kinds of HTML comment,
// invisible on the rendered page, say what a reader would do by hand:
//
//	<!-- tutorial-step -->
//	```sh
//	golara make:model Post -m
//	```
//
// runs the block's commands, in the directory the earlier steps left
// (cd is followed). A step with a body runs the body instead of the
// block, for a command the page shows that would not end or that names
// a value of one run:
//
//	<!-- tutorial-step
//	go run ./cmd/app queue:work --stop-when-empty
//	-->
//
// A file the page shows whole is written as it is shown; a * in the path
// stands for the part of a generated name the page cannot know:
//
//	<!-- tutorial-file database/migrations/*_create_posts_table.go -->
//	```go ignore
//	package migrations
//	```
//
// A change to part of a file is a patch: each hunk replaces text that
// must occur exactly once in the file (an empty old text appends). When
// a block follows, every line of it must be in the file after the patch,
// so what the page shows and what the patch does stay the same thing:
//
//	<!-- tutorial-patch routes/web.go
//	<<<<
//		Auth(r)
//	====
//		r.Resource("posts", controllers.PostController{})
//		Auth(r)
//	>>>>
//	-->
//	```go ignore
//		r.Resource("posts", controllers.PostController{})
//	```
//
// A page that builds on the application of another tutorial names it
// first, and that page is replayed before it, in the same directory:
//
//	<!-- tutorial-continues tutorial.md -->
//
// A step that needs Docker says so, and it is skipped (with a note in
// the log) where no Docker daemon answers:
//
//	<!-- tutorial-step needs=docker -->
//
// Commands: "golara" is the CLI built from this checkout, and "golara
// new" creates the application against this checkout. "go run ./cmd/app"
// with no command is the server: it is started on a free port, later
// curl commands to localhost:8000 are sent to it, and it is stopped when
// the page ends (or restarted by the next such line). A curl request
// fails the replay when it is answered with a status of 400 or more. A command that
// would not end (queue:work without a stopping flag, schedule:work) is
// an error: give the step a body.

// TutorialAction is one marked step of a tutorial page.
type TutorialAction struct {
	Kind    string   // "step", "file", "patch" or "continues"
	Needs   string   // step: "docker" when the step needs a Docker daemon
	Line    int      // the marker's line in the page, 1-based
	Path    string   // file, patch: the file, relative to the directory of the step
	Lines   []string // step: the commands
	Content string   // file: the file's content
	Hunks   [][2]string
	Visible string // patch: the block the page shows, "" when none
}

var tutorialMarkRe = regexp.MustCompile(`^<!--\s*tutorial-(step|file|patch|continues)\b(.*)$`)

// TutorialActions returns the marked steps of a page, in order.
func TutorialActions(p *Page) ([]TutorialAction, error) {
	lines := strings.Split(strings.ReplaceAll(string(p.Src), "\r\n", "\n"), "\n")
	var acts []TutorialAction
	for i := 0; i < len(lines); i++ {
		m := tutorialMarkRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		a := TutorialAction{Kind: m[1], Line: i + 1}
		at := func(format string, args ...any) error {
			return fmt.Errorf("%s:%d: %s", p.Path, a.Line, fmt.Sprintf(format, args...))
		}
		// The comment: the rest of the marker's line, then the body up to "-->".
		head, body, closed := m[2], []string(nil), false
		if h, ok := strings.CutSuffix(strings.TrimRight(head, " \t"), "-->"); ok {
			head, closed = h, true
		}
		for !closed {
			if i++; i >= len(lines) {
				return nil, at("the comment is not closed")
			}
			if strings.TrimSpace(lines[i]) == "-->" {
				closed = true
			} else {
				body = append(body, lines[i])
			}
		}
		a.Path = strings.TrimSpace(head)
		// The block that follows, if any.
		block, blockEnd, has := "", i, false
		j := i + 1
		for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
			j++
		}
		if j < len(lines) {
			if f := fenceRe.FindStringSubmatch(lines[j]); f != nil && strings.TrimSpace(f[3]) != "" {
				k := j + 1
				for k < len(lines) && strings.TrimSpace(lines[k]) != f[2] {
					k++
				}
				if k == len(lines) {
					return nil, at("the block at line %d is not closed", j+1)
				}
				block, blockEnd, has = strings.Join(lines[j+1:k], "\n"), k, true
			}
		}
		switch a.Kind {
		case "continues":
			if a.Path == "" || len(body) > 0 {
				return nil, at("tutorial-continues needs a page and no body")
			}
			has = false // the block that follows is the page's own
		case "step":
			switch a.Path {
			case "":
			case "needs=docker":
				a.Needs, a.Path = "docker", ""
			default:
				return nil, at("tutorial-step takes only needs=docker on its line: %q", a.Path)
			}
			src := block
			if len(body) > 0 {
				src = strings.Join(body, "\n")
			} else if !has {
				return nil, at("tutorial-step needs a block or a body")
			}
			a.Lines = commandLines(src)
		case "file":
			if a.Path == "" || !has || len(body) > 0 {
				return nil, at("tutorial-file needs a path and a block, and no body")
			}
			a.Content = block + "\n"
		case "patch":
			if a.Path == "" {
				return nil, at("tutorial-patch needs a path")
			}
			hunks, err := parseHunks(body)
			if err != nil {
				return nil, at("%v", err)
			}
			a.Hunks = hunks
			if has {
				a.Visible = block
			}
		}
		if has {
			i = blockEnd
		}
		acts = append(acts, a)
	}
	return acts, nil
}

// commandLines splits a shell block into commands: blank lines and
// comments are dropped, and a line ending in a backslash continues.
func commandLines(src string) []string {
	var out []string
	cur := ""
	for _, l := range strings.Split(src, "\n") {
		l = strings.TrimSpace(l)
		if cur == "" && (l == "" || strings.HasPrefix(l, "#")) {
			continue
		}
		if rest, ok := strings.CutSuffix(l, "\\"); ok {
			cur += rest
			continue
		}
		out = append(out, cur+l)
		cur = ""
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func parseHunks(body []string) ([][2]string, error) {
	var hunks [][2]string
	const none, inOld, inNew = 0, 1, 2
	state := none
	var old, repl []string
	for _, l := range body {
		switch t := strings.TrimSpace(l); {
		case t == "<<<<" && state == none:
			state, old, repl = inOld, nil, nil
		case t == "====" && state == inOld:
			state = inNew
		case t == ">>>>" && state == inNew:
			state = none
			hunks = append(hunks, [2]string{strings.Join(old, "\n"), strings.Join(repl, "\n")})
		case state == inOld:
			old = append(old, l)
		case state == inNew:
			repl = append(repl, l)
		case t != "":
			return nil, fmt.Errorf("text outside a hunk: %q", l)
		}
	}
	if state != none {
		return nil, errors.New("a hunk is not closed with >>>>")
	}
	if len(hunks) == 0 {
		return nil, errors.New("tutorial-patch has no hunk (<<<<, ====, >>>>)")
	}
	return hunks, nil
}

// TutorialRunner replays tutorial pages.
type TutorialRunner struct {
	Root string    // the framework checkout, absolute
	CLI  string    // the golara binary built from it
	Log  io.Writer // progress and command output
	Site *Site     // resolves tutorial-continues; nil: the marker is an error

	docker *bool // whether a Docker daemon answers, once asked
}

// BuildCLI builds the golara CLI of root into dir.
func BuildCLI(root, dir string) (string, error) {
	cli := filepath.Join(dir, "golara")
	if runtime.GOOS == "windows" {
		cli += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", cli, "./cmd/golara")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build the CLI: %w\n%s", err, out)
	}
	return cli, nil
}

type tutorialRun struct {
	*TutorialRunner
	page   *Page
	work   string // where the page starts
	cwd    string
	server *exec.Cmd
	port   int
}

// Run replays the page in the empty directory work.
func (r *TutorialRunner) Run(ctx context.Context, p *Page, work string) error {
	acts, err := TutorialActions(p)
	if err != nil {
		return err
	}
	run := &tutorialRun{TutorialRunner: r, page: p, work: work, cwd: work}
	defer run.stopServer()
	return run.replay(ctx, p, acts, map[string]bool{p.Path: true})
}

// replay performs the actions of page p; seen holds the pages being
// replayed, to refuse a loop of tutorial-continues markers.
func (r *tutorialRun) replay(ctx context.Context, p *Page, acts []TutorialAction, seen map[string]bool) error {
	for _, a := range acts {
		var err error
		switch a.Kind {
		case "continues":
			err = r.continues(ctx, a, seen)
		case "step":
			if a.Needs == "docker" && !r.hasDocker(ctx) {
				r.logf("  (skipped: needs Docker, and no Docker daemon answers)")
				continue
			}
			for _, l := range a.Lines {
				if err = r.command(ctx, l); err != nil {
					break
				}
			}
		case "file":
			err = r.writeFile(a)
		case "patch":
			err = r.patch(a)
		}
		if err != nil {
			return fmt.Errorf("%s:%d: %w", p.Path, a.Line, err)
		}
	}
	return nil
}

func (r *tutorialRun) continues(ctx context.Context, a TutorialAction, seen map[string]bool) error {
	if r.Site == nil {
		return errors.New("tutorial-continues needs the site's pages")
	}
	q, ok := r.Site.Pages[a.Path]
	if !ok {
		return fmt.Errorf("tutorial-continues: no page %s", a.Path)
	}
	if seen[q.Path] {
		return fmt.Errorf("tutorial-continues: %s is already being replayed", q.Path)
	}
	acts, err := TutorialActions(q)
	if err != nil {
		return err
	}
	r.logf("  -- replaying %s first", q.Path)
	seen[q.Path] = true
	defer delete(seen, q.Path)
	return r.replay(ctx, q, acts, seen)
}

func (r *TutorialRunner) hasDocker(ctx context.Context) bool {
	if r.docker == nil {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		ok := exec.CommandContext(ctx, "docker", "info").Run() == nil
		r.docker = &ok
	}
	return *r.docker
}

func (r *tutorialRun) logf(format string, args ...any) {
	if r.Log != nil {
		fmt.Fprintf(r.Log, format+"\n", args...)
	}
}

// resolve returns the file a marker's path names.
func (r *tutorialRun) resolve(path string, mustExist bool) (string, error) {
	full := filepath.Join(r.cwd, filepath.FromSlash(path))
	if !strings.Contains(path, "*") {
		if _, err := os.Stat(full); mustExist && err != nil {
			return "", fmt.Errorf("%s does not exist", path)
		}
		return full, nil
	}
	matches, err := filepath.Glob(full)
	if err != nil {
		return "", err
	}
	if len(matches) != 1 {
		return "", fmt.Errorf("%s matches %d files, want 1", path, len(matches))
	}
	return matches[0], nil
}

func (r *tutorialRun) writeFile(a TutorialAction) error {
	file, err := r.resolve(a.Path, false)
	if err != nil {
		return err
	}
	r.logf("  write %s", a.Path)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(a.Content), 0o644) //nolint:gosec // a source file of a scratch application
}

func (r *tutorialRun) patch(a TutorialAction) error {
	file, err := r.resolve(a.Path, true)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	src := strings.ReplaceAll(string(b), "\r\n", "\n")
	for n, h := range a.Hunks {
		switch c := strings.Count(src, h[0]); {
		case h[0] == "":
			if !strings.HasSuffix(src, "\n") {
				src += "\n"
			}
			src += h[1] + "\n"
		case c != 1:
			return fmt.Errorf("%s: hunk %d: its old text occurs %d times, want 1:\n%s", a.Path, n+1, c, h[0])
		default:
			src = strings.Replace(src, h[0], h[1], 1)
		}
	}
	have := map[string]bool{}
	for _, l := range strings.Split(src, "\n") {
		have[strings.TrimSpace(l)] = true
	}
	for _, l := range strings.Split(a.Visible, "\n") {
		if t := strings.TrimSpace(l); t != "" && !elided(t) && !have[t] {
			return fmt.Errorf("%s: the page shows a line the patched file does not have: %q", a.Path, t)
		}
	}
	r.logf("  patch %s", a.Path)
	return os.WriteFile(file, []byte(src), 0o644) //nolint:gosec // a source file of a scratch application
}

// elided reports whether a line of a shown fragment stands for lines the
// page leaves out.
func elided(t string) bool {
	t = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(t, "//"), "{{--"), "<!--"), "--}}"))
	t = strings.TrimSpace(strings.TrimSuffix(t, "-->"))
	return t == "..." || t == "…"
}

var envAssignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// command runs one line of a step.
func (r *tutorialRun) command(ctx context.Context, line string) error {
	words, err := shellWords(line)
	if err != nil {
		return fmt.Errorf("%q: %w", line, err)
	}
	var env []string
	for len(words) > 0 && envAssignRe.MatchString(words[0]) {
		env, words = append(env, words[0]), words[1:]
	}
	if len(words) == 0 {
		return fmt.Errorf("%q: no command", line)
	}
	switch words[0] {
	case "cd":
		if len(words) != 2 {
			return fmt.Errorf("%q: cd takes one directory", line)
		}
		r.cwd = filepath.Join(r.cwd, filepath.FromSlash(words[1]))
		if st, err := os.Stat(r.cwd); err != nil || !st.IsDir() {
			return fmt.Errorf("%q: no such directory", line)
		}
		return nil
	case "golara":
		words[0] = r.CLI
		if len(words) > 1 && words[1] == "new" {
			words = append(words, "--framework", filepath.ToSlash(r.Root))
		}
		if len(words) > 1 && words[1] == "serve" {
			return fmt.Errorf("%q would not end: give the step a body", line)
		}
	case "go":
		if slices.Equal(words, []string{"go", "run", "./cmd/app"}) || slices.Equal(words, []string{"go", "run", "./cmd/app", "serve"}) {
			return r.startServer(ctx, env)
		}
		if len(words) > 3 && words[1] == "run" && endless(words[3:]) {
			return fmt.Errorf("%q would not end: give the step a body", line)
		}
	case "curl":
		if r.port != 0 {
			for i, w := range words {
				for _, host := range []string{"localhost:8000", "127.0.0.1:8000"} {
					w = strings.ReplaceAll(w, host, "127.0.0.1:"+strconv.Itoa(r.port))
				}
				words[i] = w
			}
		}
		words = append(words, "-sS", "--fail-with-body")
	}
	r.logf("  $ %s", line)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, words[0], words[1:]...)
	cmd.Dir = r.cwd
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%q: %w\n%s", line, err, out)
	}
	if r.Log != nil && len(bytes.TrimSpace(out)) > 0 {
		fmt.Fprintf(r.Log, "%s\n", indent(out))
	}
	return nil
}

// endless reports whether the application command in args runs until it
// is interrupted.
func endless(args []string) bool {
	has := func(flags ...string) bool {
		return slices.ContainsFunc(args[1:], func(a string) bool {
			name, _, _ := strings.Cut(a, "=")
			return slices.Contains(flags, name)
		})
	}
	switch args[0] {
	case "serve", "schedule:work", "queue:listen", "reverb:start":
		return true
	case "queue:work":
		return !has("--stop-when-empty", "--stop-when-empty-for", "--once", "--max-jobs", "--max-time")
	}
	return false
}

// startServer builds the application and serves it on a free port,
// replacing the server an earlier step started.
func (r *tutorialRun) startServer(ctx context.Context, env []string) error {
	r.stopServer()
	bin := filepath.Join(r.work, "tutorial-server")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	r.logf("  $ go run ./cmd/app   (built and started in the background)")
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/app")
	build.Dir = r.cwd
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("build the server: %w\n%s", err, out)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	var out bytes.Buffer
	cmd := exec.Command(bin, "serve", "--port="+strconv.Itoa(port))
	cmd.Dir = r.cwd
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	addr := "127.0.0.1:" + strconv.Itoa(port)
	for deadline := time.Now().Add(time.Minute); ; {
		if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			c.Close()
			break
		}
		select {
		case err := <-done:
			return fmt.Errorf("the server stopped: %w\n%s", err, out.Bytes())
		case <-time.After(200 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			return fmt.Errorf("the server did not listen on %s within a minute\n%s", addr, out.Bytes())
		}
	}
	r.server, r.port = cmd, port
	return nil
}

func (r *tutorialRun) stopServer() {
	if r.server == nil {
		return
	}
	_ = r.server.Process.Kill()
	_, _ = r.server.Process.Wait()
	r.server = nil
}

func indent(b []byte) []byte {
	return append([]byte("    "), bytes.ReplaceAll(bytes.TrimRight(b, "\r\n"), []byte("\n"), []byte("\n    "))...)
}

// shellWords splits a command line into words, honouring single and
// double quotes. Nothing is expanded.
func shellWords(line string) ([]string, error) {
	var words []string
	var cur strings.Builder
	in, quote := false, rune(0)
	for _, c := range line {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteRune(c)
			}
		case c == '\'' || c == '"':
			quote, in = c, true
		case c == ' ' || c == '\t':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(c)
			in = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unclosed quote")
	}
	if in {
		words = append(words, cur.String())
	}
	return words, nil
}

// Tutorials returns the pages that have tutorial markers, sorted.
func (s *Site) Tutorials() []*Page {
	var out []*Page
	for _, p := range s.sorted() {
		if bytes.Contains(p.Src, []byte("<!-- tutorial-step")) {
			out = append(out, p)
		}
	}
	return out
}
