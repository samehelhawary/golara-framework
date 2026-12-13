package debugpage

import (
	"bufio"
	"bytes"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
)

// Kind classifies a stack frame.
type Kind int

// Frame kinds. Application frames are expanded on the page, the others
// collapsed.
const (
	KindApp Kind = iota
	KindFramework
	KindStdlib
	KindVendor
)

// String returns the kind's label.
func (k Kind) String() string {
	switch k {
	case KindFramework:
		return "framework"
	case KindStdlib:
		return "go"
	case KindVendor:
		return "vendor"
	default:
		return "app"
	}
}

// Frame is one stack frame.
type Frame struct {
	Func string
	File string
	Line int
	Kind Kind
	// Link opens File at Line in the configured editor ("" when none).
	Link template.URL
	// Snippet is the source around Line, empty when the file could not be
	// read.
	Snippet []SourceLine
	// Handler marks the handler that returned the error. It is always
	// expanded.
	Handler bool
}

// IsApp reports whether the frame is application code.
func (f Frame) IsApp() bool { return f.Kind == KindApp }

// Open reports whether the frame is expanded on the page: application
// frames and the handler that returned the error.
func (f Frame) Open() bool { return f.IsApp() || f.Handler }

// Location returns "file:line".
func (f Frame) Location() string { return f.File + ":" + strconv.Itoa(f.Line) }

// SourceLine is one line of a snippet.
type SourceLine struct {
	N       int
	Text    string
	Current bool
}

// MaxFrames caps the frames shown.
const MaxFrames = 100

// ParseStack parses a goroutine stack in the text format of
// runtime/debug.Stack. The frames above the panic (the stack capture, the
// recovering function and the runtime's panic machinery) are dropped when
// the stack holds a panic, so the first frame is where the panic happened.
func ParseStack(stack []byte) []Frame {
	var frames []Frame
	var fn string
	sc := bufio.NewScanner(bytes.NewReader(stack))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.TrimSpace(line) == "":
			continue
		case strings.HasPrefix(line, "goroutine "), strings.HasPrefix(line, "created by "):
			fn = ""
		case strings.HasPrefix(line, "\t"):
			if fn == "" {
				continue
			}
			file, ln := splitLocation(strings.TrimSpace(line))
			frames = append(frames, Frame{Func: fn, File: file, Line: ln})
			fn = ""
		default:
			fn = stripArgs(line)
		}
	}
	for i, f := range frames {
		if f.Func == "panic" || f.Func == "runtime.gopanic" {
			frames = frames[i+1:]
			break
		}
	}
	if len(frames) > MaxFrames {
		frames = frames[:MaxFrames]
	}
	return frames
}

// CallerFrames turns program counters (runtime.Callers) into frames.
func CallerFrames(pcs []uintptr) []Frame {
	if len(pcs) == 0 {
		return nil
	}
	var frames []Frame
	it := runtime.CallersFrames(pcs)
	for len(frames) < MaxFrames {
		f, more := it.Next()
		if f.Function != "" || f.File != "" {
			frames = append(frames, Frame{Func: f.Function, File: f.File, Line: f.Line})
		}
		if !more {
			break
		}
	}
	return frames
}

// FuncFrame returns the frame of the function whose entry is pc (a
// function value's code pointer), located at its declaration. A method
// value's wrapper ("T.M-fm") is named after the method. It reports false
// when pc is not in a known function.
func FuncFrame(pc uintptr) (Frame, bool) {
	fn := runtime.FuncForPC(pc)
	if pc == 0 || fn == nil {
		return Frame{}, false
	}
	file, line := fn.FileLine(fn.Entry())
	return Frame{Func: strings.TrimSuffix(fn.Name(), "-fm"), File: file, Line: line}, true
}

// stripArgs removes the argument list from a stack line's function:
// "pkg.(*T).M(0x1, 0x2)" becomes "pkg.(*T).M".
func stripArgs(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, ")") {
		if i := strings.LastIndexByte(s, '('); i > 0 {
			return s[:i]
		}
	}
	return s
}

// splitLocation splits "file.go:12 +0x1d" into the file and the line.
func splitLocation(s string) (string, int) {
	if i := strings.Index(s, " +0x"); i >= 0 {
		s = s[:i]
	}
	i := strings.LastIndexByte(s, ':')
	if i < 0 {
		return s, 0
	}
	n, err := strconv.Atoi(s[i+1:])
	if err != nil {
		return s, 0
	}
	return s[:i], n
}

// Classify returns the kind of a frame: a dependency (in the module cache
// or a vendor directory), application code (its package is under
// appModule, the main module of the binary), framework code (under
// frameworkModule), the Go standard library, or else application code.
// The application's module is checked before the standard library
// because a module path need not contain a dot: "golara new blog"
// creates the module "blog", whose packages look like standard ones.
func Classify(f Frame, frameworkModule, appModule string) Kind {
	file := filepath.ToSlash(f.File)
	if strings.Contains(file, "/pkg/mod/") || strings.Contains(file, "/vendor/") {
		return KindVendor
	}
	pkg := packageOf(f.Func)
	under := func(mod string) bool { return mod != "" && (pkg == mod || strings.HasPrefix(pkg, mod+"/")) }
	if appModule != frameworkModule && under(appModule) {
		return KindApp
	}
	if under(frameworkModule) {
		return KindFramework
	}
	first, _, _ := strings.Cut(pkg, "/")
	if pkg != "" && pkg != "main" && !strings.Contains(first, ".") && !strings.HasPrefix(pkg, "command-line-arguments") {
		return KindStdlib
	}
	return KindApp
}

// mainModule is the module path of the running binary's main module, or
// "" when the binary carries no build information.
var mainModule = sync.OnceValue(func() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		return bi.Main.Path
	}
	return ""
})

// packageOf returns the import path of a qualified function name:
// "github.com/a/b.(*T).M" gives "github.com/a/b".
func packageOf(fn string) string {
	slash := strings.LastIndexByte(fn, '/')
	if dot := strings.IndexByte(fn[slash+1:], '.'); dot >= 0 {
		return fn[:slash+1+dot]
	}
	return fn
}

// Options configures Decorate.
type Options struct {
	// FrameworkModule is the framework's module path, for Classify.
	FrameworkModule string
	// AppModule is the application's module path, for Classify; empty
	// means the main module of the running binary.
	AppModule string
	// Editor is an editor name or URL template for the frame links.
	Editor string
	// Context is how many lines are shown around the frame's line.
	Context int
}

// Decorate classifies the frames and fills in their editor links and
// source snippets. Files are read at most once.
func Decorate(frames []Frame, o Options) {
	if o.Context <= 0 {
		o.Context = 8
	}
	if o.AppModule == "" {
		o.AppModule = mainModule()
	}
	src := sourceCache{}
	for i := range frames {
		f := &frames[i]
		f.Kind = Classify(*f, o.FrameworkModule, o.AppModule)
		f.Link = template.URL(EditorURL(o.Editor, f.File, f.Line)) //nolint:gosec // built from the trusted app.editor setting; the attribute is still escaped
		f.Snippet = src.snippet(f.File, f.Line, o.Context)
	}
}

// MaxSourceSize is the largest source file a snippet is read from.
const MaxSourceSize = 1 << 20

// sourceCache holds the lines of the files read for one page; nil marks a
// file that could not be read.
type sourceCache map[string][]string

func (s sourceCache) snippet(file string, line, around int) []SourceLine {
	if line <= 0 {
		return nil
	}
	lines, ok := s[file]
	if !ok {
		lines = readSource(file)
		s[file] = lines
	}
	if line > len(lines) {
		return nil
	}
	from, to := max(1, line-around), min(len(lines), line+around)
	out := make([]SourceLine, 0, to-from+1)
	for n := from; n <= to; n++ {
		out = append(out, SourceLine{N: n, Text: lines[n-1], Current: n == line})
	}
	return out
}

// readSource reads the lines of a Go source file named by a stack frame.
// Only an absolute path to a regular .go file no larger than MaxSourceSize
// is read; any failure gives nil.
func readSource(file string) []string {
	if !filepath.IsAbs(file) || filepath.Ext(file) != ".go" {
		return nil
	}
	f, err := os.Open(filepath.Clean(file))
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > MaxSourceSize {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxSourceSize+1))
	if err != nil || len(b) > MaxSourceSize {
		return nil
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// editors maps editor names to URL templates.
var editors = map[string]string{
	"vscode":          "vscode://file/{file}:{line}",
	"vscode-insiders": "vscode-insiders://file/{file}:{line}",
	"vscodium":        "vscodium://file/{file}:{line}",
	"cursor":          "cursor://file/{file}:{line}",
	"zed":             "zed://file/{file}:{line}",
	"goland":          "goland://open?file={file}&line={line}",
	"idea":            "idea://open?file={file}&line={line}",
	"sublime":         "subl://open?url=file://{file}&line={line}",
	"textmate":        "txmt://open?url=file://{file}&line={line}",
	"emacs":           "emacs://open?url=file://{file}&line={line}",
	"macvim":          "mvim://open/?url=file://{file}&line={line}",
	"atom":            "atom://core/open/file?filename={file}&line={line}",
	"nova":            "nova://open?path={file}&line={line}",
	"netbeans":        "netbeans://open/?f={file}:{line}",
}

// EditorURL returns the link opening file at line in editor: a known
// editor name ("vscode", "goland", "sublime", ...) or a URL template with
// {file} and {line} placeholders. It returns "" when editor is empty or
// unknown, or file is not absolute.
func EditorURL(editor, file string, line int) string {
	if editor == "" || file == "" {
		return ""
	}
	tmpl, ok := editors[strings.ToLower(editor)]
	if !ok {
		if !strings.Contains(editor, "{file}") {
			return ""
		}
		tmpl = editor
	}
	file = filepath.ToSlash(file)
	if !strings.HasPrefix(file, "/") && !filepath.IsAbs(filepath.FromSlash(file)) {
		return ""
	}
	if strings.Contains(tmpl, "/{file}") && !strings.Contains(tmpl, "//{file}") {
		// "scheme://file/{file}" takes the path without its leading slash;
		// "scheme://{file}" takes it whole, so a Unix path keeps its root.
		file = strings.TrimPrefix(file, "/")
	}
	file = strings.ReplaceAll(file, " ", "%20")
	return strings.NewReplacer("{file}", file, "{line}", strconv.Itoa(line)).Replace(tmpl)
}
