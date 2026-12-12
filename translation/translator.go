package translation

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"sync"
)

// ErrInvalidLocale is returned for locales containing path characters, as
// in the source framework.
var ErrInvalidLocale = errors.New("Invalid characters present in locale.") //nolint:revive,staticcheck // the source framework's message, kept verbatim

// Args are the placeholder replacements of a line. ":name" is replaced by
// the value, ":Name" by the value with its first letter upper-cased and
// ":NAME" by the value upper-cased. Values may be strings, numbers, bools,
// nil (an empty string), fmt.Stringer or error values, or a TagFunc, which
// replaces "<key>...</key>" tags.
type Args map[string]any

// TagFunc replaces a tag pair, "<key>children</key>", with its result.
type TagFunc func(children string) string

// MissingKeyHandler is called for keys with no translation, the source
// framework's handleMissingKeysUsing callback. It returns the string to use
// in place of the key; an empty result keeps the key. Translations looked
// up through ctx inside the handler do not call it again.
type MissingKeyHandler func(ctx context.Context, key string, args Args, locale string, fallback bool) string

// Option configures a Translator.
type Option func(t *Translator)

// WithFallback sets the fallback locale.
func WithFallback(locale string) Option { return func(t *Translator) { t.fallback = locale } }

// WithMissingKeyHandler sets the missing-key handler.
func WithMissingKeyHandler(fn MissingKeyHandler) Option {
	return func(t *Translator) { t.missing = fn }
}

// WithLocaleResolver sets the callback that turns the requested locale
// and the fallback into the list of locales to search.
func WithLocaleResolver(fn func(locales []string) []string) Option {
	return func(t *Translator) { t.determine = fn }
}

// WithLoadErrorHandler sets a callback for catalog load errors (invalid JSON files).
// A catalog that fails to load is treated as empty and not retried.
func WithLoadErrorHandler(fn func(err error)) Option {
	return func(t *Translator) { t.onLoadError = fn }
}

type catalogKey struct{ namespace, group, locale string }

// Translator translates keys into language lines, the source framework's
// Translator. It is safe for concurrent use: catalogs load lazily, once,
// and lookups only take a read lock.
type Translator struct {
	loader   Loader
	selector MessageSelector

	mu          sync.RWMutex
	locale      string
	fallback    string
	loaded      map[catalogKey]map[string]any
	missing     MissingKeyHandler
	determine   func([]string) []string
	stringables []func(v any) (string, bool)
	onLoadError func(error)

	loadMu sync.Mutex // serializes loader calls
}

// New returns a translator for locale that reads lines from loader.
func New(loader Loader, locale string, opts ...Option) (*Translator, error) {
	if err := checkLocale(locale); err != nil {
		return nil, err
	}
	t := &Translator{loader: loader, locale: locale, loaded: map[catalogKey]map[string]any{}}
	for _, o := range opts {
		o(t)
	}
	return t, nil
}

// MustNew is New that panics on an invalid locale.
func MustNew(loader Loader, locale string, opts ...Option) *Translator {
	t, err := New(loader, locale, opts...)
	if err != nil {
		panic(err)
	}
	return t
}

func checkLocale(locale string) error {
	if strings.ContainsAny(locale, "/\\\x00") || strings.Contains(locale, "..") {
		return ErrInvalidLocale
	}
	return nil
}

// Loader returns the translator's loader.
func (t *Translator) Loader() Loader { return t.loader }

// Locale returns the default locale.
func (t *Translator) Locale() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.locale
}

// SetLocale changes the default locale. Locales containing "/", "\", ".."
// or NUL are rejected with ErrInvalidLocale.
func (t *Translator) SetLocale(locale string) error {
	if err := checkLocale(locale); err != nil {
		return err
	}
	t.mu.Lock()
	t.locale = locale
	t.mu.Unlock()
	return nil
}

// Fallback returns the fallback locale.
func (t *Translator) Fallback() string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.fallback
}

// SetFallback changes the fallback locale.
func (t *Translator) SetFallback(locale string) {
	t.mu.Lock()
	t.fallback = locale
	t.mu.Unlock()
}

// HandleMissingKeysUsing replaces the missing-key handler; nil removes it.
func (t *Translator) HandleMissingKeysUsing(fn MissingKeyHandler) {
	t.mu.Lock()
	t.missing = fn
	t.mu.Unlock()
}

// DetermineLocalesUsing replaces the locale-list callback; nil removes it.
func (t *Translator) DetermineLocalesUsing(fn func(locales []string) []string) {
	t.mu.Lock()
	t.determine = fn
	t.mu.Unlock()
}

// Stringable registers how values of type T are written into placeholders,
// the source framework's stringable(). Handlers are tried in registration
// order, before fmt.Stringer.
func Stringable[T any](t *Translator, fn func(v T) string) {
	t.mu.Lock()
	t.stringables = append(t.stringables, func(v any) (string, bool) {
		x, ok := v.(T)
		if !ok {
			return "", false
		}
		return fn(x), true
	})
	t.mu.Unlock()
}

// AddNamespace registers the language files of a namespace ("package::").
func (t *Translator) AddNamespace(namespace string, hint fs.FS) {
	t.loader.AddNamespace(namespace, hint)
}

// AddJSONPath adds a location for "{locale}.json" files.
func (t *Translator) AddJSONPath(path fs.FS) { t.loader.AddJSONPath(path) }

// AddLines adds lines for locale. Keys are "group.item" (items may be
// dotted, for nested lines). As in the source framework, a group that
// receives lines this way is considered loaded, so its files are not read
// afterwards.
func (t *Translator) AddLines(lines map[string]string, locale string, namespace ...string) {
	ns := "*"
	if len(namespace) > 0 && namespace[0] != "" {
		ns = namespace[0]
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, k := range slices.Sorted(maps.Keys(lines)) {
		group, item, _ := strings.Cut(k, ".")
		key := catalogKey{ns, group, locale}
		cat := cloneMap(t.loaded[key])
		setPath(cat, item, lines[k])
		t.loaded[key] = cat
	}
}

// Load loads the lines of a group (namespace "*" for the application's
// own files, group "*" with namespace "*" for the JSON strings file). Get
// loads lazily; Load is for warming the cache and for checking files.
func (t *Translator) Load(namespace, group, locale string) error {
	_, err := t.catalog(namespace, group, locale)
	return err
}

// catalog returns a loaded catalog, loading it on first use.
func (t *Translator) catalog(namespace, group, locale string) (map[string]any, error) {
	key := catalogKey{namespace, group, locale}
	t.mu.RLock()
	cat, ok := t.loaded[key]
	t.mu.RUnlock()
	if ok {
		return cat, nil
	}

	t.loadMu.Lock()
	defer t.loadMu.Unlock()
	t.mu.RLock()
	cat, ok = t.loaded[key]
	onErr := t.onLoadError
	t.mu.RUnlock()
	if ok {
		return cat, nil
	}
	lines, err := t.loader.Load(locale, group, namespace)
	if err != nil && onErr != nil {
		onErr(err)
	}
	if lines == nil {
		lines = map[string]any{}
	}
	t.mu.Lock()
	if existing, ok := t.loaded[key]; ok { // AddLines raced with the load
		lines = existing
	} else {
		t.loaded[key] = lines
	}
	t.mu.Unlock()
	return lines, err
}

// Parse splits a key into namespace, group and item, as the source
// framework's parseKey does: "package::group.item.sub" gives
// ("package", "group", "item.sub"); without "::" the namespace is "*". item
// is empty when the key names a whole group.
func Parse(key string) (namespace, group, item string) {
	namespace = "*"
	if ns, rest, ok := strings.Cut(key, "::"); ok {
		namespace = ns
		if i := strings.Index(rest, "::"); i >= 0 {
			rest = rest[:i]
		}
		key = rest
	}
	group, item, _ = strings.Cut(key, ".")
	return namespace, group, item
}

type ctxKey int

const (
	localeKey ctxKey = iota
	noMissingKey
)

// WithLocale returns a context whose translations use locale by default.
func WithLocale(ctx context.Context, locale string) context.Context {
	return context.WithValue(ctx, localeKey, locale)
}

// LocaleFrom returns the locale stored with WithLocale.
func LocaleFrom(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	l, ok := ctx.Value(localeKey).(string)
	return l, ok && l != ""
}

// resolveLocale returns the explicit locale, then the context's, then the
// default.
func (t *Translator) resolveLocale(ctx context.Context, locale []string) string {
	if len(locale) > 0 && locale[0] != "" {
		return locale[0]
	}
	if l, ok := LocaleFrom(ctx); ok {
		return l
	}
	return t.Locale()
}

// Get translates key, the source framework's __() and trans(). It returns
// the key itself (with replacements) when there is no translation. Lines
// that are arrays are not strings: Get returns the key for them; use
// GetAny or Array.
func (t *Translator) Get(ctx context.Context, key string, args Args, locale ...string) string {
	ln := t.get(ctx, key, args, t.resolveLocale(ctx, locale), true, true)
	if ln.arr == nil {
		return ln.s
	}
	return t.makeReplacements(key, args)
}

// GetAny translates key and returns the line as stored: a string, or for
// array lines a map[string]any or []any with replacements applied.
func (t *Translator) GetAny(ctx context.Context, key string, args Args, locale ...string) any {
	return t.get(ctx, key, args, t.resolveLocale(ctx, locale), true, true).value()
}

// GetOK translates key and reports whether a translation exists.
func (t *Translator) GetOK(ctx context.Context, key string, args Args, locale ...string) (string, bool) {
	l := t.resolveLocale(ctx, locale)
	if !t.has(ctx, key, l, true) {
		return t.makeReplacements(key, args), false
	}
	return t.Get(ctx, key, args, l), true
}

// String translates key and returns an error when the line is an array,
// the source framework's string().
func (t *Translator) String(ctx context.Context, key string, args Args, locale ...string) (string, error) {
	v := t.GetAny(ctx, key, args, locale...)
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("Translation value for key [%s] must be a string, %s given.", key, phpType(v)) //nolint:revive,staticcheck // the source framework's message
	}
	return s, nil
}

// Array translates key and returns an error unless the line is an array,
// the source framework's array().
func (t *Translator) Array(ctx context.Context, key string, args Args, locale ...string) (any, error) {
	v := t.GetAny(ctx, key, args, locale...)
	switch v.(type) {
	case map[string]any, []any:
		return v, nil
	}
	return nil, fmt.Errorf("Translation value for key [%s] must be an array, %s given.", key, phpType(v)) //nolint:revive,staticcheck // the source framework's message
}

func phpType(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case map[string]any, []any:
		return "array"
	}
	return fmt.Sprintf("%T", v)
}

// Has reports whether key has a translation in locale or the fallback.
func (t *Translator) Has(ctx context.Context, key string, locale ...string) bool {
	return t.has(ctx, key, t.resolveLocale(ctx, locale), true)
}

// HasForLocale reports whether key has a translation in locale itself.
func (t *Translator) HasForLocale(ctx context.Context, key string, locale ...string) bool {
	return t.has(ctx, key, t.resolveLocale(ctx, locale), false)
}

func (t *Translator) has(ctx context.Context, key, locale string, fallback bool) bool {
	ln := t.get(ctx, key, nil, locale, fallback, false)
	if json, _ := t.catalog("*", "*", locale); json != nil {
		if v, ok := json[key]; ok && v != nil {
			return true
		}
	}
	return ln.arr != nil || ln.s != key
}

// line is a resolved translation: a string, or arr for array lines. It
// keeps strings unboxed so the lookup path does not allocate.
type line struct {
	s   string
	arr any
}

func (l line) value() any {
	if l.arr != nil {
		return l.arr
	}
	return l.s
}

// get is the source framework's Translator::get.
func (t *Translator) get(ctx context.Context, key string, args Args, locale string, fallback, handleMissing bool) line {
	json, _ := t.catalog("*", "*", locale)
	if v, ok := json[key]; ok && v != nil {
		s, _ := v.(string)
		if s == "" {
			s = key
		}
		return line{s: t.makeReplacements(s, args)}
	}

	namespace, group, item := Parse(key)
	var buf [2]string
	for _, l := range t.localeArray(locale, buf[:0], fallback) {
		if ln, ok := t.getLine(namespace, group, l, item, args); ok {
			return ln
		}
	}
	if handleMissing {
		key = t.handleMissing(ctx, key, args, locale, fallback)
	}
	return line{s: t.makeReplacements(key, args)}
}

func (t *Translator) handleMissing(ctx context.Context, key string, args Args, locale string, fallback bool) string {
	if ctx != nil && ctx.Value(noMissingKey) != nil {
		return key
	}
	t.mu.RLock()
	fn := t.missing
	t.mu.RUnlock()
	if fn == nil {
		return key
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s := fn(context.WithValue(ctx, noMissingKey, true), key, args, locale, fallback); s != "" {
		return s
	}
	return key
}

// localeArray returns the locales to search: locale and the fallback,
// passed through DetermineLocalesUsing, without duplicates.
func (t *Translator) localeArray(locale string, buf []string, fallback bool) []string {
	t.mu.RLock()
	fb, determine := t.fallback, t.determine
	t.mu.RUnlock()
	if !fallback {
		return append(buf, locale)
	}
	if locale != "" {
		buf = append(buf, locale)
	}
	if fb != "" && fb != locale {
		buf = append(buf, fb)
	}
	if determine == nil {
		return buf
	}
	var out []string
	for _, l := range determine(slices.Clone(buf)) {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// getLine returns the line at item in a group, with replacements.
func (t *Translator) getLine(namespace, group, locale, item string, args Args) (line, bool) {
	cat, _ := t.catalog(namespace, group, locale)
	var raw any = cat
	if item != "" {
		var ok bool
		if raw, ok = lookup(cat, item); !ok {
			return line{}, false
		}
	}
	switch v := raw.(type) {
	case string:
		return line{s: t.makeReplacements(v, args)}, true
	case map[string]any:
		if len(v) == 0 {
			return line{}, false
		}
		return line{arr: t.replaceAll(v, args)}, true
	case []any:
		if len(v) == 0 {
			return line{}, false
		}
		return line{arr: t.replaceAll(v, args)}, true
	}
	return line{}, false
}

// replaceAll applies replacements to every string in a nested line, the
// source framework's array_walk_recursive; it always copies.
func (t *Translator) replaceAll(v any, args Args) any {
	switch x := v.(type) {
	case string:
		return t.makeReplacements(x, args)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = t.replaceAll(e, args)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = t.replaceAll(e, args)
		}
		return out
	}
	return v
}

// Choice translates key and picks the plural form for number, the source
// framework's trans_choice(). number may be any integer or float type, a
// numeric string, nil (zero), a slice or map of any/string values, or a
// value with a Len() or Count() method, which is counted. The ":count"
// placeholder defaults to the number.
func (t *Translator) Choice(ctx context.Context, key string, number any, args Args, locale ...string) string {
	l := t.localeForChoice(ctx, key, t.resolveLocale(ctx, locale))
	ln := t.get(ctx, key, nil, l, true, true)

	count, n := countOf(number)
	if _, ok := args["count"]; !ok {
		args = maps.Clone(args)
		if args == nil {
			args = Args{}
		}
		args["count"] = count
	}
	return t.makeReplacements(t.selector.Choose(ln.s, n, l), args)
}

// localeForChoice returns the first locale with a translation for key, or
// the fallback, so the plural rule matches the language of the line.
func (t *Translator) localeForChoice(ctx context.Context, key, locale string) string {
	var buf [2]string
	candidates := append([]string{locale}, t.localeArray(locale, buf[:0], true)...)
	seen := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if slices.Contains(seen, c) {
			continue
		}
		seen = append(seen, c)
		if t.has(ctx, key, c, false) {
			return c
		}
	}
	return t.Fallback()
}
