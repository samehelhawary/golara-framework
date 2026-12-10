package ctxdata

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// payload is the JSON form of the data. The field names match the
// source framework's dehydrated context.
type payload struct {
	Data   orderedEntries `json:"data"`
	Hidden orderedEntries `json:"hidden"`
}

// orderedEntries marshals entries as a JSON object in insertion order.
type orderedEntries []entry

func (es orderedEntries) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, e := range es {
		if i > 0 {
			buf.WriteByte(',')
		}
		k, err := json.Marshal(e.key)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(e.val)
		if err != nil {
			return nil, fmt.Errorf("ctxdata: key %q: %w", e.key, err)
		}
		buf.Write(k)
		buf.WriteByte(':')
		buf.Write(v)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func (es *orderedEntries) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		*es = nil
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return fmt.Errorf("ctxdata: expected object, got %v", tok)
	}
	var out []entry
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := kt.(string)
		var v any
		if err := dec.Decode(&v); err != nil {
			return err
		}
		out = append(out, entry{key, normalize(v)})
	}
	*es = out
	return nil
}

// normalize turns json.Number into int when it is a whole number and
// float64 otherwise, recursively.
func normalize(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return int(i)
		}
		f, _ := x.Float64()
		return f
	case []any:
		for i := range x {
			x[i] = normalize(x[i])
		}
		return x
	case map[string]any:
		for k := range x {
			x[k] = normalize(x[k])
		}
		return x
	default:
		return v
	}
}

// Dehydrate returns the visible and hidden data as JSON, for carrying the
// context into a queued job. It returns nil when there is no data, as the
// source framework returns null. The Dehydrating callbacks run first, on
// a copy.
func Dehydrate(ctx context.Context) ([]byte, error) {
	s := load(runHooks(ctx, true))
	if len(s.vis) == 0 && len(s.hid) == 0 {
		return nil, nil
	}
	return json.Marshal(payload{Data: s.vis, Hidden: s.hid})
}

// Hydrate returns ctx with the data from b, produced by Dehydrate, merged
// over any existing data, then runs the Hydrated callbacks. A nil or empty
// b leaves the data unchanged (the callbacks still run). Whole JSON
// numbers come back as int and others as float64.
func Hydrate(ctx context.Context, b []byte) (context.Context, error) {
	if len(bytes.TrimSpace(b)) == 0 || bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return runHooks(ctx, false), nil
	}
	var p payload
	if err := json.Unmarshal(b, &p); err != nil {
		return ctx, fmt.Errorf("ctxdata: hydrate: %w", err)
	}
	s := load(ctx)
	vis, hid := s.vis, s.hid
	for _, e := range p.Data {
		vis = set(vis, e.key, e.val)
	}
	for _, e := range p.Hidden {
		hid = set(hid, e.key, e.val)
	}
	return runHooks(with(ctx, &store{vis: vis, hid: hid}), false), nil
}
