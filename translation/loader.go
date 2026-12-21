package translation

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// Loader reads language lines, the source framework's Translation\Loader.
type Loader interface {
	// Load returns the lines of group for locale. namespace "*" means the
	// application's own files; group "*" with namespace "*" is the
	// "{locale}.json" strings file.
	Load(locale, group, namespace string) (map[string]any, error)
	// AddNamespace registers the files of a namespace ("package::group.key").
	AddNamespace(namespace string, hint fs.FS)
	// AddJSONPath adds a location for "{locale}.json" files.
	AddJSONPath(path fs.FS)
	// Namespaces returns the registered namespaces.
	Namespaces() map[string]fs.FS
}

//go:embed lang
var embedded embed.FS

// DefaultLang returns the source framework's default English lines
// (en/validation.json, en/auth.json, en/pagination.json,
// en/passwords.json), converted verbatim from its lang/en PHP files. Put it
// first in a FileLoader so the application's files override it:
//
//	translation.NewFileLoader(translation.DefaultLang(), os.DirFS("lang"))
func DefaultLang() fs.FS { return defaultLang }

var defaultLang = mustSub(embedded, "lang")

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

// FileLoader reads JSON language files, the source framework's FileLoader:
// "{locale}/{group}.json" holds a group's (possibly nested) lines and
// "{locale}.json" the strings file. Each root is an fs.FS (use fs.Sub for a
// subdirectory); later roots override earlier ones key by key, recursively.
// A namespace's lines may be overridden by
// "vendor/{namespace}/{locale}/{group}.json" in the roots.
//
// PHP language files are not read: convert them to JSON (the source
// framework's lang/*.php files map one to one).
type FileLoader struct {
	mu        sync.RWMutex
	paths     []fs.FS
	jsonPaths []fs.FS
	hints     map[string]fs.FS
}

// NewFileLoader returns a loader reading the given roots, in order.
func NewFileLoader(roots ...fs.FS) *FileLoader {
	return &FileLoader{paths: roots, hints: map[string]fs.FS{}}
}

// AddPath adds a root; it overrides the earlier ones.
func (l *FileLoader) AddPath(root fs.FS) {
	l.mu.Lock()
	l.paths = append(l.paths, root)
	l.mu.Unlock()
}

// AddJSONPath adds a location for "{locale}.json" files. The roots given to
// NewFileLoader and AddPath override these.
func (l *FileLoader) AddJSONPath(path fs.FS) {
	l.mu.Lock()
	l.jsonPaths = append(l.jsonPaths, path)
	l.mu.Unlock()
}

// AddNamespace registers the files of a namespace.
func (l *FileLoader) AddNamespace(namespace string, hint fs.FS) {
	l.mu.Lock()
	l.hints[namespace] = hint
	l.mu.Unlock()
}

// Namespaces returns the registered namespaces.
func (l *FileLoader) Namespaces() map[string]fs.FS {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return maps.Clone(l.hints)
}

// Paths returns the roots.
func (l *FileLoader) Paths() []fs.FS {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]fs.FS(nil), l.paths...)
}

// JSONPaths returns the JSON-only locations.
func (l *FileLoader) JSONPaths() []fs.FS {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]fs.FS(nil), l.jsonPaths...)
}

// Load implements Loader. Locales and groups that could escape the roots
// ("..", "\", NUL, or "/" in a locale) load nothing.
func (l *FileLoader) Load(locale, group, namespace string) (map[string]any, error) {
	if unsafeSegment(locale, false) || (group != "*" && unsafeSegment(group, true)) {
		return map[string]any{}, nil
	}
	l.mu.RLock()
	paths, jsonPaths, hint := l.paths, l.jsonPaths, l.hints[namespace]
	l.mu.RUnlock()

	if group == "*" && namespace == "*" {
		return loadJSON(append(append([]fs.FS(nil), jsonPaths...), paths...), locale)
	}
	if namespace == "" || namespace == "*" {
		return loadPaths(paths, locale+"/"+group+".json")
	}
	if hint == nil {
		return map[string]any{}, nil
	}
	lines, err := loadPaths([]fs.FS{hint}, locale+"/"+group+".json")
	if err != nil {
		return lines, err
	}
	overrides, err := loadPaths(paths, "vendor/"+namespace+"/"+locale+"/"+group+".json")
	return replaceRecursive(lines, overrides).(map[string]any), err
}

func unsafeSegment(v string, allowSlashes bool) bool {
	return v == "" || strings.Contains(v, "..") || strings.ContainsAny(v, "\\\x00") ||
		(!allowSlashes && strings.Contains(v, "/"))
}

// noSuchFile reports whether err means the file is not there. A name the
// file system rejects cannot name a file either: fs.ErrInvalid (a key such
// as "(and :count more errors)" has a colon, which os.DirFS refuses on
// Windows), and Windows' own ERROR_INVALID_NAME for the other characters
// it does not allow, such as "?" in "What happened?".
func noSuchFile(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) || invalidWindowsName(err)
}

// errorInvalidName is ERROR_INVALID_NAME: "The filename, directory name,
// or volume label syntax is incorrect."
const errorInvalidName = 123

func invalidWindowsName(err error) bool {
	var errno syscall.Errno
	return runtime.GOOS == "windows" && errors.As(err, &errno) && errno == errorInvalidName
}

// loadPaths merges name from every root, later roots winning
// (array_replace_recursive).
func loadPaths(roots []fs.FS, name string) (map[string]any, error) {
	out := map[string]any{}
	if !fs.ValidPath(name) {
		return out, nil
	}
	var errs []error
	for _, root := range roots {
		data, err := fs.ReadFile(root, name)
		if err != nil {
			if !noSuchFile(err) {
				errs = append(errs, err)
			}
			continue
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			errs = append(errs, fmt.Errorf("translation: file [%s] contains an invalid JSON structure: %w", name, err))
			continue
		}
		out = replaceRecursive(out, asMap(v)).(map[string]any)
	}
	return out, errors.Join(errs...)
}

// loadJSON merges "{locale}.json" from the roots (array_replace: one level).
func loadJSON(roots []fs.FS, locale string) (map[string]any, error) {
	out := map[string]any{}
	name := locale + ".json"
	if !fs.ValidPath(name) {
		return out, nil
	}
	var errs []error
	for _, root := range roots {
		data, err := fs.ReadFile(root, name)
		if err != nil {
			if !noSuchFile(err) {
				errs = append(errs, err)
			}
			continue
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil || m == nil {
			errs = append(errs, fmt.Errorf("translation: file [%s] contains an invalid JSON structure", name))
			continue
		}
		maps.Copy(out, m)
	}
	return out, errors.Join(errs...)
}

// asMap turns a decoded JSON document into a group: objects as they are,
// lists keyed by index, as PHP arrays are.
func asMap(v any) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		return x
	case []any:
		m := make(map[string]any, len(x))
		for i, e := range x {
			m[strconv.Itoa(i)] = e
		}
		return m
	}
	return map[string]any{}
}

// replaceRecursive is PHP's array_replace_recursive for decoded JSON:
// nested objects and lists merge, anything else is replaced.
func replaceRecursive(dst, src any) any {
	switch s := src.(type) {
	case map[string]any:
		d, ok := dst.(map[string]any)
		if !ok {
			return s
		}
		out := make(map[string]any, len(d)+len(s))
		maps.Copy(out, d)
		for k, v := range s {
			if old, ok := out[k]; ok {
				out[k] = replaceRecursive(old, v)
			} else {
				out[k] = v
			}
		}
		return out
	case []any:
		d, ok := dst.([]any)
		if !ok {
			return s
		}
		out := append([]any(nil), d...)
		for i, v := range s {
			if i < len(out) {
				out[i] = replaceRecursive(out[i], v)
			} else {
				out = append(out, v)
			}
		}
		return out
	}
	return src
}

// MapLoader holds lines in memory, the source framework's ArrayLoader.
type MapLoader struct {
	mu       sync.RWMutex
	messages map[string]map[string]map[string]map[string]any // namespace → locale → group → lines
}

// NewMapLoader returns an empty MapLoader.
func NewMapLoader() *MapLoader {
	return &MapLoader{messages: map[string]map[string]map[string]map[string]any{}}
}

// AddMessages sets the lines of a group. namespace defaults to "*".
func (l *MapLoader) AddMessages(locale, group string, messages map[string]any, namespace ...string) *MapLoader {
	ns := "*"
	if len(namespace) > 0 && namespace[0] != "" {
		ns = namespace[0]
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.messages[ns] == nil {
		l.messages[ns] = map[string]map[string]map[string]any{}
	}
	if l.messages[ns][locale] == nil {
		l.messages[ns][locale] = map[string]map[string]any{}
	}
	l.messages[ns][locale][group] = messages
	return l
}

// Load implements Loader.
func (l *MapLoader) Load(locale, group, namespace string) (map[string]any, error) {
	if namespace == "" {
		namespace = "*"
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if m := l.messages[namespace][locale][group]; m != nil {
		return m, nil
	}
	return map[string]any{}, nil
}

// AddNamespace does nothing: a MapLoader holds its lines itself.
func (*MapLoader) AddNamespace(string, fs.FS) {}

// AddJSONPath does nothing.
func (*MapLoader) AddJSONPath(fs.FS) {}

// Namespaces returns no namespaces.
func (*MapLoader) Namespaces() map[string]fs.FS { return map[string]fs.FS{} }
