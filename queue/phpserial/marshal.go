package phpserial

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Marshal encodes v in PHP's serialize() format, so that the source
// framework's unserialize() reads it: nil, booleans, integers, floats,
// strings, []any and map[string]any (keys sorted), *Array and *Object.
// Other values are converted through their JSON form first, so a struct
// becomes an associative array of its JSON fields.
func Marshal(v any) (string, error) {
	var b strings.Builder
	if err := marshal(&b, v, 0); err != nil {
		return "", err
	}
	return b.String(), nil
}

func marshal(b *strings.Builder, v any, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("phpserial: value nested too deeply")
	}
	switch x := v.(type) {
	case nil:
		b.WriteString("N;")
	case bool:
		if x {
			b.WriteString("b:1;")
		} else {
			b.WriteString("b:0;")
		}
	case int:
		writeInt(b, int64(x))
	case int8:
		writeInt(b, int64(x))
	case int16:
		writeInt(b, int64(x))
	case int32:
		writeInt(b, int64(x))
	case int64:
		writeInt(b, x)
	case uint8:
		writeInt(b, int64(x))
	case uint16:
		writeInt(b, int64(x))
	case uint32:
		writeInt(b, int64(x))
	case uint:
		if uint64(x) > math.MaxInt64 {
			return writeFloat(b, float64(x))
		}
		writeInt(b, int64(x))
	case uint64:
		if x > math.MaxInt64 {
			return writeFloat(b, float64(x))
		}
		writeInt(b, int64(x))
	case float32:
		return writeFloat(b, float64(x))
	case float64:
		return writeFloat(b, x)
	case json.Number:
		if i, err := x.Int64(); err == nil {
			writeInt(b, i)
			return nil
		}
		f, err := x.Float64()
		if err != nil {
			return fmt.Errorf("phpserial: invalid number %q", x)
		}
		return writeFloat(b, f)
	case string:
		writeString(b, x)
	case []any:
		fmt.Fprintf(b, "a:%d:{", len(x))
		for i, e := range x {
			writeInt(b, int64(i))
			if err := marshal(b, e, depth+1); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Fprintf(b, "a:%d:{", len(keys))
		for _, k := range keys {
			writeKey(b, k)
			if err := marshal(b, x[k], depth+1); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case *Array:
		fmt.Fprintf(b, "a:%d:{", len(x.Keys))
		for i, k := range x.Keys {
			switch k := k.(type) {
			case int64:
				writeInt(b, k)
			default:
				writeString(b, keyString(k))
			}
			if err := marshal(b, x.Values[i], depth+1); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case *Object:
		writeObject(b, x)
		return marshalProps(b, x, depth)
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("phpserial: %T: %w", v, err)
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var g any
		if err := dec.Decode(&g); err != nil {
			return err
		}
		return marshal(b, g, depth+1)
	}
	return nil
}

func writeObject(b *strings.Builder, o *Object) {
	fmt.Fprintf(b, "O:%d:\"%s\":%d:{", len(o.Class), o.Class, len(o.Order))
}

func marshalProps(b *strings.Builder, o *Object, depth int) error {
	for _, name := range o.Order {
		key := name
		switch vis := o.Visibility[name]; vis {
		case "", "public":
		case "protected":
			key = "\x00*\x00" + name
		default:
			key = "\x00" + vis + "\x00" + name
		}
		writeString(b, key)
		if err := marshal(b, o.Props[name], depth+1); err != nil {
			return err
		}
	}
	b.WriteByte('}')
	return nil
}

// writeKey writes an array key: PHP stores a decimal integer string key
// as an integer.
func writeKey(b *strings.Builder, k string) {
	if n, err := strconv.ParseInt(k, 10, 64); err == nil && strconv.FormatInt(n, 10) == k {
		writeInt(b, n)
		return
	}
	writeString(b, k)
}

func writeInt(b *strings.Builder, n int64) {
	b.WriteString("i:")
	b.WriteString(strconv.FormatInt(n, 10))
	b.WriteByte(';')
}

func writeFloat(b *strings.Builder, f float64) error {
	b.WriteString("d:")
	switch {
	case math.IsNaN(f):
		b.WriteString("NAN")
	case math.IsInf(f, 1):
		b.WriteString("INF")
	case math.IsInf(f, -1):
		b.WriteString("-INF")
	default:
		// PHP's serialize_precision -1: the shortest round-tripping form.
		b.WriteString(strconv.FormatFloat(f, 'G', -1, 64))
	}
	b.WriteByte(';')
	return nil
}

func writeString(b *strings.Builder, s string) {
	b.WriteString("s:")
	b.WriteString(strconv.Itoa(len(s)))
	b.WriteString(`:"`)
	b.WriteString(s)
	b.WriteString(`";`)
}
