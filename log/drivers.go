package log

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
)

// handler builds the unwrapped handler for a channel configuration.
func (m *Manager) handler(name string, cfg map[string]any) (slog.Handler, error) {
	return m.handlerFor(name, cfg, []string{name})
}

// handlerFor builds a handler. path lists the stack channels being built, to
// detect a stack that includes itself.
func (m *Manager) handlerFor(name string, cfg map[string]any, path []string) (slog.Handler, error) {
	driver := str(cfg, keyDriver, "")
	m.mu.Lock()
	custom, ok := m.creators[driver]
	m.mu.Unlock()
	if ok {
		return custom(m, cfg)
	}
	switch driver {
	case "single":
		return m.single(cfg)
	case "daily":
		return m.rotating(cfg, "2006-01-02", 14)
	case "monthly":
		return m.rotating(cfg, "2006-01", 12)
	case "stderr", "errorlog":
		return m.stream(cfg, m.stderr)
	case "stdout":
		return m.stream(cfg, m.stdout)
	case "syslog":
		return m.syslog(cfg)
	case "slack":
		return m.slack(cfg)
	case "papertrail":
		return m.papertrail(cfg)
	case "null":
		return slog.DiscardHandler, nil
	case "stack":
		return m.stack(name, cfg, path)
	case "":
		return nil, fmt.Errorf("log: channel [%s] does not specify a driver: %w", name, ErrDriverNotSupported)
	}
	return nil, fmt.Errorf("%w: [%s]", ErrDriverNotSupported, driver)
}

func (m *Manager) single(cfg map[string]any) (slog.Handler, error) {
	path, err := m.path(cfg)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	w, ok := m.files[path]
	m.mu.Unlock()
	if !ok {
		f, err := openFile(path, perm(cfg))
		if err != nil {
			return nil, err
		}
		m.mu.Lock()
		if existing, ok := m.files[path]; ok {
			_ = f.Close()
			w = existing
		} else {
			w = &lockedWriter{w: f, own: true}
			m.files[path] = w
			m.closers = append(m.closers, w)
		}
		m.mu.Unlock()
	}
	return m.format(cfg, m.async(cfg, w))
}

func (m *Manager) rotating(cfg map[string]any, layout string, defMax int) (slog.Handler, error) {
	path, err := m.path(cfg)
	if err != nil {
		return nil, err
	}
	w := newRotatingWriter(path, layout, num(cfg, keyDays, defMax), perm(cfg), m.clock)
	m.OnClose(w)
	return m.format(cfg, m.async(cfg, w))
}

func (m *Manager) stream(cfg map[string]any, out io.Writer) (slog.Handler, error) {
	return m.format(cfg, m.async(cfg, &lockedWriter{w: out}))
}

func (m *Manager) stack(name string, cfg map[string]any, path []string) (slog.Handler, error) {
	names := strList(cfg[keyChannels])
	hs := make([]slog.Handler, 0, len(names))
	for _, child := range names {
		if slices.Contains(path, child) {
			return nil, fmt.Errorf("log: stack channel [%s] includes itself through [%s]", name, child)
		}
		c, err := m.resolvePath(child, append(slices.Clone(path), child))
		if err != nil {
			return nil, err
		}
		hs = append(hs, c.handler)
	}
	return &fanout{handlers: hs, ignoreExceptions: boolean(cfg, keyIgnoreExceptions)}, nil
}

// format builds the JSON or text handler for w at the channel's level.
func (m *Manager) format(cfg map[string]any, w io.Writer) (slog.Handler, error) {
	level, err := ParseLevel(str(cfg, keyLevel, "debug"))
	if err != nil {
		return nil, err
	}
	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: replaceLevel}
	format := str(cfg, keyFormat, str(cfg, keyFormatter, "text"))
	switch strings.ToLower(format) {
	case "json":
		return slog.NewJSONHandler(w, opts), nil
	case "text", "line", "":
		return slog.NewTextHandler(w, opts), nil
	}
	return nil, fmt.Errorf("log: unknown format %q", format)
}

// async wraps w in an asynchronous writer when the channel sets async: true.
func (m *Manager) async(cfg map[string]any, w io.Writer) io.Writer {
	if !boolean(cfg, keyAsync) {
		return w
	}
	a := newAsyncWriter(w, num(cfg, keyBuffer, 1024), str(cfg, keyOverflow, "block") == "drop")
	m.OnClose(a)
	return a
}

func (m *Manager) path(cfg map[string]any) (string, error) {
	p := str(cfg, keyPath, "")
	if p == "" {
		return "", fmt.Errorf("log: channel requires a %q", keyPath)
	}
	return p, nil
}

func perm(cfg map[string]any) os.FileMode {
	switch v := cfg[keyPermission].(type) {
	case int:
		return os.FileMode(v)
	case string:
		if n, err := strconv.ParseUint(v, 8, 32); err == nil {
			return os.FileMode(n)
		}
	}
	return 0o644
}

func str(cfg map[string]any, key, def string) string {
	if s, ok := cfg[key].(string); ok && s != "" {
		return s
	}
	return def
}

func num(cfg map[string]any, key string, def int) int {
	switch v := cfg[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func boolean(cfg map[string]any, key string) bool {
	switch v := cfg[key].(type) {
	case bool:
		return v
	case string:
		b, _ := strconv.ParseBool(v)
		return b
	}
	return false
}

// strList accepts a []string, a []any of strings, or a comma-separated
// string, as the source framework's parseChannels does.
func strList(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		var out []string
		for _, s := range strings.Split(x, ",") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
