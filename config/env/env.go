package env

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// ErrMissing is wrapped by the error Must returns for a variable with no value.
var ErrMissing = errors.New("env: variable has no value")

// Env is an immutable view of the environment: the variables of the loaded
// file, overridden by the real process environment, plus the rest of the
// process environment. It never changes os.Environ. Env is safe for
// concurrent use.
type Env struct {
	vars   map[string]string
	keys   []string
	lookup func(string) (string, bool)
	path   string
}

// Options configures Load.
type Options struct {
	// Dir is the directory holding the environment file. It defaults to the
	// working directory.
	Dir string
	// File is the file name. It defaults to ".env".
	File string
	// Environment selects "<File>.<Environment>" when that file exists, the
	// equivalent of the source framework's --env console option. When empty,
	// the process APP_ENV variable is used the same way.
	Environment string
	// Lookup reads the process environment. It defaults to os.LookupEnv.
	Lookup func(string) (string, bool)
}

// Load reads the environment file described by opts.
//
// File selection follows the source framework: when Environment (or else the
// process APP_ENV) is set and "<File>.<env>" exists, that file is loaded
// instead of File. A missing file is not an error. Variables already set in
// the process environment always win over file values.
func Load(opts Options) (*Env, error) {
	lookup := opts.Lookup
	if lookup == nil {
		lookup = os.LookupEnv
	}
	file := opts.File
	if file == "" {
		file = ".env"
	}
	path := filepath.Join(opts.Dir, file)

	appEnv, _ := normalize(lookup("APP_ENV"))
	for _, name := range []string{opts.Environment, appEnv} {
		if name == "" {
			continue
		}
		if candidate := path + "." + name; isFile(candidate) {
			path = candidate
			break
		}
	}

	e := &Env{vars: map[string]string{}, lookup: lookup}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return e, nil
	}
	if err != nil {
		return nil, fmt.Errorf("env: %w", err)
	}
	defer f.Close()

	parsed, err := ParseWithLookup(f, lookup)
	if err != nil {
		return nil, fmt.Errorf("env: %s: %w", path, err)
	}
	e.path = path
	e.keys = parsed.Keys()
	for k, v := range parsed.All() {
		if pv, ok := lookup(k); ok {
			v = pv
		}
		e.vars[k] = v
	}
	return e, nil
}

// FromMap returns an Env holding exactly vars, with no process environment
// behind it. It is meant for tests.
func FromMap(vars map[string]string) *Env {
	e := &Env{vars: maps.Clone(vars)}
	if e.vars == nil {
		e.vars = map[string]string{}
	}
	e.keys = slices.Sorted(maps.Keys(e.vars))
	return e
}

// FromLookup returns an Env with no file, backed only by lookup.
func FromLookup(lookup func(string) (string, bool)) *Env {
	return &Env{vars: map[string]string{}, lookup: lookup}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// Path returns the file that was loaded, or "" when none was.
func (e *Env) Path() string { return e.path }

// Keys returns the names defined in the loaded file, in file order.
func (e *Env) Keys() []string { return append([]string(nil), e.keys...) }

// All returns a copy of the file variables, with process overrides applied.
func (e *Env) All() map[string]string { return maps.Clone(e.vars) }

func (e *Env) raw(key string) (string, bool) {
	if v, ok := e.vars[key]; ok {
		return v, true
	}
	if e.lookup != nil {
		return e.lookup(key)
	}
	return "", false
}

// normalize applies the source framework's special values: true/(true) and
// false/(false) become "true"/"false", empty/(empty) becomes "", null/(null)
// counts as unset, and a value wrapped in matching quotes is unquoted.
func normalize(v string, ok bool) (string, bool) {
	if !ok {
		return "", false
	}
	switch strings.ToLower(v) {
	case "true", "(true)":
		return "true", true
	case "false", "(false)":
		return "false", true
	case "empty", "(empty)":
		return "", true
	case "null", "(null)":
		return "", false
	}
	if n := len(v); n >= 2 && (v[0] == '"' || v[0] == '\'') && v[n-1] == v[0] {
		return v[1 : n-1], true
	}
	return v, true
}

// Get returns the value of key after applying the special values, and
// whether it is set. A null value counts as unset.
func (e *Env) Get(key string) (string, bool) { return normalize(e.raw(key)) }

// String returns the value of key, or def when it is unset. An empty value
// is returned as is.
func (e *Env) String(key, def string) string {
	if v, ok := e.Get(key); ok {
		return v
	}
	return def
}

// Must returns the value of key, or an error wrapping ErrMissing when it is
// unset, the equivalent of the source framework's Env::getOrFail.
func (e *Env) Must(key string) (string, error) {
	if v, ok := e.Get(key); ok {
		return v, nil
	}
	return "", fmt.Errorf("%w: environment variable [%s] has no value", ErrMissing, key)
}

// Int returns key parsed as an integer, or def when it is unset or invalid.
func (e *Env) Int(key string, def int) int {
	if v, ok := e.Get(key); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

// Float returns key parsed as a float, or def when it is unset or invalid.
func (e *Env) Float(key string, def float64) float64 {
	if v, ok := e.Get(key); ok {
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return f
		}
	}
	return def
}

// Bool returns key as a bool. true/1/yes/on are true; false/0/no/off and
// the empty string are false. It returns def when key is unset or holds
// anything else.
func (e *Env) Bool(key string, def bool) bool {
	v, ok := e.Get(key)
	if !ok {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off", "":
		return false
	}
	return def
}

// Duration returns key parsed with time.ParseDuration ("1h30m"). A bare
// integer is a number of seconds. It returns def when key is unset or invalid.
func (e *Env) Duration(key string, def time.Duration) time.Duration {
	v, ok := e.Get(key)
	if !ok {
		return def
	}
	v = strings.TrimSpace(v)
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Second
	}
	if d, err := time.ParseDuration(v); err == nil {
		return d
	}
	return def
}

// List returns key split on commas, with each item trimmed and empty items
// dropped. It returns def when key is unset.
func (e *Env) List(key string, def []string) []string {
	v, ok := e.Get(key)
	if !ok {
		return def
	}
	out := []string{}
	for item := range strings.SplitSeq(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

var (
	processEnv = FromLookup(os.LookupEnv)
	current    atomic.Pointer[Env]
)

// Default returns the Env set with SetDefault, or one backed only by the
// process environment. The application sets it once at boot; the
// package-level helpers read it.
func Default() *Env {
	if e := current.Load(); e != nil {
		return e
	}
	return processEnv
}

// SetDefault replaces the Env returned by Default and returns the previous
// one (nil when none was set). Tests that call it must restore the previous
// value and must not run in parallel with other tests that read Default.
func SetDefault(e *Env) *Env { return current.Swap(e) }

// Get calls Default().Get.
func Get(key string) (string, bool) { return Default().Get(key) }

// String calls Default().String.
func String(key, def string) string { return Default().String(key, def) }

// Must calls Default().Must.
func Must(key string) (string, error) { return Default().Must(key) }

// Int calls Default().Int.
func Int(key string, def int) int { return Default().Int(key, def) }

// Float calls Default().Float.
func Float(key string, def float64) float64 { return Default().Float(key, def) }

// Bool calls Default().Bool.
func Bool(key string, def bool) bool { return Default().Bool(key, def) }

// Duration calls Default().Duration.
func Duration(key string, def time.Duration) time.Duration { return Default().Duration(key, def) }

// List calls Default().List.
func List(key string, def []string) []string { return Default().List(key, def) }
