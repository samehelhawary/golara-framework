package omap

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

// ErrKeyType is returned when a key type cannot be used as a JSON object key.
var ErrKeyType = errors.New("omap: key type cannot be a JSON object key")

// MarshalJSON encodes the map as a JSON object, keys in insertion order.
// Keys must be strings, integers or implement encoding.TextMarshaler.
func (m *Map[K, V]) MarshalJSON() ([]byte, error) {
	if m == nil {
		return []byte("null"), nil
	}
	var buf bytes.Buffer
	buf.WriteByte('{')
	first := true
	for k, v := range m.All() {
		if !first {
			buf.WriteByte(',')
		}
		first = false
		ks, err := keyString(k)
		if err != nil {
			return nil, err
		}
		kb, err := json.Marshal(ks)
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		vb, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		buf.Write(vb)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// UnmarshalJSON decodes a JSON object, keeping the order of its keys.
// Existing entries are kept; decoded keys are set over them.
func (m *Map[K, V]) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return fmt.Errorf("omap: cannot unmarshal %v into an ordered map", tok)
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		ks, _ := tok.(string)
		key, err := parseKey[K](ks)
		if err != nil {
			return err
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		var v V
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		m.Set(key, v)
	}
	_, err = dec.Token()
	return err
}

func keyString(k any) (string, error) {
	switch k := k.(type) {
	case string:
		return k, nil
	case encoding.TextMarshaler:
		b, err := k.MarshalText()
		return string(b), err
	case int:
		return strconv.Itoa(k), nil
	case int8:
		return strconv.FormatInt(int64(k), 10), nil
	case int16:
		return strconv.FormatInt(int64(k), 10), nil
	case int32:
		return strconv.FormatInt(int64(k), 10), nil
	case int64:
		return strconv.FormatInt(k, 10), nil
	case uint:
		return strconv.FormatUint(uint64(k), 10), nil
	case uint8:
		return strconv.FormatUint(uint64(k), 10), nil
	case uint16:
		return strconv.FormatUint(uint64(k), 10), nil
	case uint32:
		return strconv.FormatUint(uint64(k), 10), nil
	case uint64:
		return strconv.FormatUint(k, 10), nil
	}
	return "", fmt.Errorf("%w: %T", ErrKeyType, k)
}

func parseKey[K comparable](s string) (K, error) {
	var key K
	switch p := any(&key).(type) {
	case *string:
		*p = s
	case encoding.TextUnmarshaler:
		return key, p.UnmarshalText([]byte(s))
	case *int:
		n, err := strconv.Atoi(s)
		*p = n
		return key, err
	case *int64:
		n, err := strconv.ParseInt(s, 10, 64)
		*p = n
		return key, err
	case *uint64:
		n, err := strconv.ParseUint(s, 10, 64)
		*p = n
		return key, err
	default:
		return key, fmt.Errorf("%w: %T", ErrKeyType, key)
	}
	return key, nil
}
