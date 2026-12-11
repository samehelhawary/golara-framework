package jsonschema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
)

// ErrInvalid is wrapped by every error about a schema the package cannot
// build, read or convert: the source framework's InvalidArgumentException.
var ErrInvalid = errors.New("jsonschema: invalid schema")

// MaxNodes bounds the fragments FromJSON, FromMap and Rules expand, the
// source framework's JsonSchema::MAX_NODES.
const MaxNodes = 20000

// maxRefDepth bounds chains of $ref, the source's MAX_REF_DEPTH.
const maxRefDepth = 64

// DecodeSchema decodes a JSON object into a Schema, keeping key order at
// every level. Numbers are json.Number.
func DecodeSchema(data []byte) (*Schema, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	v, err := decodeValue(d)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: trailing data after the schema", ErrInvalid)
	}
	s, ok := v.(*Schema)
	if !ok {
		return nil, fmt.Errorf("%w: the schema must be a JSON object", ErrInvalid)
	}
	return s, nil
}

func decodeValue(d *json.Decoder) (any, error) {
	tok, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			s := NewSchema()
			for d.More() {
				kt, err := d.Token()
				if err != nil {
					return nil, err
				}
				v, err := decodeValue(d)
				if err != nil {
					return nil, err
				}
				s.Set(kt.(string), v)
			}
			_, err := d.Token()
			return s, err
		case '[':
			list := []any{}
			for d.More() {
				v, err := decodeValue(d)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			_, err := d.Token()
			return list, err
		}
		return nil, fmt.Errorf("unexpected %v", t)
	default:
		return t, nil
	}
}

// FromJSON builds a Type from a JSON Schema document, the source
// framework's JsonSchema::fromArray over decoded JSON. Property order is
// kept.
func FromJSON(data []byte) (Type, error) {
	s, err := DecodeSchema(data)
	if err != nil {
		return nil, err
	}
	return FromSchema(s)
}

// FromMap builds a Type from a schema held in plain maps (as encoding/json
// decodes into map[string]any). Go maps have no order, so properties are
// taken in sorted order; use FromJSON or FromSchema to keep it. Whole
// float64 values are read as integers, since encoding/json decodes every
// number as float64.
func FromMap(m map[string]any) (Type, error) {
	s, ok := toSchema(m).(*Schema)
	if !ok {
		return nil, fmt.Errorf("%w: the schema must be an object", ErrInvalid)
	}
	return FromSchema(s)
}

func toSchema(v any) any {
	switch t := v.(type) {
	case map[string]any:
		s := NewSchema()
		for _, k := range sortedKeys(t) {
			s.Set(k, toSchema(t[k]))
		}
		return s
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = toSchema(e)
		}
		return out
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1<<53 {
			return int64(t)
		}
	}
	return v
}

// number reads a JSON number keyword value: int64, float64, json.Number or
// a numeric string (the source accepts is_numeric strings).
func number(v any) (n float64, isInt bool, ok bool) {
	switch t := v.(type) {
	case int:
		return float64(t), true, true
	case int64:
		return float64(t), true, true
	case float64:
		return t, false, true
	case wholeFloat:
		f := float64(t)
		return f, f == math.Trunc(f), true
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return float64(i), true, true
		}
		f, err := t.Float64()
		return f, false, err == nil
	case string:
		if i, err := strconv.ParseInt(t, 10, 64); err == nil {
			return float64(i), true, true
		}
		f, err := strconv.ParseFloat(t, 64)
		return f, false, err == nil
	}
	return 0, false, false
}

// intValue reads a keyword the source casts with (int).
func intValue(v any) int {
	n, _, ok := number(v)
	if !ok {
		if b, isBool := v.(bool); isBool && b {
			return 1
		}
		return 0
	}
	return int(n)
}

// truthy is PHP's (bool) cast of a keyword value.
func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != "" && t != "0"
	case []any:
		return len(t) > 0
	case *Schema:
		return t.Len() > 0
	}
	n, _, ok := number(v)
	return !ok || n != 0
}

// stringValue is PHP's (string) cast for title, description, pattern and
// format.
func stringValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		if t {
			return "1"
		}
		return ""
	case json.Number:
		return t.String()
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'g', -1, 64)
	case wholeFloat:
		return strconv.FormatFloat(float64(t), 'g', -1, 64)
	}
	return fmt.Sprint(v)
}
