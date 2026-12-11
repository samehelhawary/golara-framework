package log

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// field is one context entry of a record sent to a remote service: a scalar
// value, or a group (fields).
type field struct {
	key   string
	val   any
	group fields
}

// fields keeps the record's attributes in order. It marshals to a JSON
// object in that order.
type fields []field

func (fs fields) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range fs {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := marshalJSON(f.key, "")
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		v, err := marshalJSON(f.value(), "")
		if err != nil {
			return nil, err
		}
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func (f field) value() any {
	if f.group != nil {
		return f.group
	}
	return f.val
}

// marshalJSON encodes v without HTML escaping, as the source's JSON flags
// (unescaped slashes and unicode) do. indent "" means compact.
func marshalJSON(v any, indent string) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// toFields converts slog attributes, skipping empty ones and inlining groups
// with an empty key, as slog's handlers do.
func toFields(attrs []slog.Attr) fields {
	out := make(fields, 0, len(attrs))
	for _, a := range attrs {
		a.Value = a.Value.Resolve()
		if a.Equal(slog.Attr{}) {
			continue
		}
		if a.Value.Kind() == slog.KindGroup {
			g := toFields(a.Value.Group())
			if len(g) == 0 {
				continue
			}
			if a.Key == "" {
				out = append(out, g...)
				continue
			}
			out = append(out, field{key: a.Key, group: g})
			continue
		}
		out = append(out, field{key: a.Key, val: scalar(a.Value)})
	}
	return out
}

func scalar(v slog.Value) any {
	switch v.Kind() {
	case slog.KindString:
		return v.String()
	case slog.KindInt64:
		return v.Int64()
	case slog.KindUint64:
		return v.Uint64()
	case slog.KindFloat64:
		return v.Float64()
	case slog.KindBool:
		return v.Bool()
	case slog.KindDuration:
		return v.Duration().String()
	case slog.KindTime:
		return v.Time().Format(time.RFC3339Nano)
	}
	switch x := v.Any().(type) {
	case error:
		return x.Error()
	case fmt.Stringer:
		return x.String()
	default:
		if _, err := json.Marshal(x); err != nil {
			return fmt.Sprint(x)
		}
		return x
	}
}

// insert adds fs under the group path in root.
func insert(root fields, path []string, fs fields) fields {
	if len(path) == 0 {
		return append(root, fs...)
	}
	for i := range root {
		if root[i].key == path[0] && root[i].group != nil {
			root[i].group = insert(root[i].group, path[1:], fs)
			return root
		}
	}
	return append(root, field{key: path[0], group: insert(nil, path[1:], fs)})
}

// remoteRecord is a log record ready for a remote service.
type remoteRecord struct {
	time    time.Time
	level   slog.Level
	message string
	channel string
	context fields
}

// line formats the record as the source framework's default line format,
// "[%datetime%] %channel%.%level_name%: %message% %context%", with the
// context as JSON and left out when empty.
func (r remoteRecord) line() string {
	var b strings.Builder
	b.WriteString("[" + r.time.Format("2006-01-02 15:04:05") + "] ")
	b.WriteString(r.channel + "." + LevelName(r.level) + ": " + r.message)
	if len(r.context) > 0 {
		if ctx, err := marshalJSON(r.context, ""); err == nil {
			b.WriteByte(' ')
			b.Write(ctx)
		}
	}
	return b.String()
}

// segment is a WithAttrs call under the groups open at the time.
type segment struct {
	groups []string
	attrs  []slog.Attr
}

// remoteHandler collects records with their attributes and groups and
// passes them to send.
type remoteHandler struct {
	level    slog.Leveler
	channel  string
	segments []segment
	groups   []string
	send     func(ctx context.Context, r remoteRecord) error
}

func (h *remoteHandler) Enabled(_ context.Context, l slog.Level) bool {
	return l >= h.level.Level()
}

func (h *remoteHandler) Handle(ctx context.Context, r slog.Record) error {
	var root fields
	for _, s := range h.segments {
		root = insert(root, s.groups, toFields(s.attrs))
	}
	attrs := make([]slog.Attr, 0, r.NumAttrs())
	r.Attrs(func(a slog.Attr) bool {
		attrs = append(attrs, a)
		return true
	})
	if fs := toFields(attrs); len(fs) > 0 {
		root = insert(root, h.groups, fs)
	}
	return h.send(ctx, remoteRecord{time: r.Time, level: r.Level, message: r.Message, channel: h.channel, context: root})
}

func (h *remoteHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	c := *h
	c.segments = append(c.segments[:len(c.segments):len(c.segments)], segment{groups: h.groups, attrs: attrs})
	return &c
}

func (h *remoteHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	c := *h
	c.groups = append(c.groups[:len(c.groups):len(c.groups)], name)
	return &c
}

// flag reads a boolean option with a default.
func flag(cfg map[string]any, key string, def bool) bool {
	switch v := cfg[key].(type) {
	case bool:
		return v
	case string:
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}

// channelName is the source framework's parseChannel: the name option, else
// the application environment (app.env), else "production".
func (m *Manager) channelName(cfg map[string]any) string {
	if n := str(cfg, keyName, ""); n != "" {
		return n
	}
	if m.cfg != nil {
		if env, ok := m.cfg.Get("app.env").(string); ok && env != "" {
			return env
		}
	}
	return "production"
}
