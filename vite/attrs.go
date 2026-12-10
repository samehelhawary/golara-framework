package vite

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Attr is an attribute of a generated tag. A string or number value is
// written as key="value", true as the bare key; false and nil omit the
// attribute.
type Attr struct {
	Key   string
	Value any
}

// Attrs is an ordered attribute list. Merging replaces an attribute in
// place and appends new ones, like PHP's array_merge.
type Attrs []Attr

// flag marks a bare attribute given by position (['crossorigin'] in the
// source framework): it renders as the bare key, is always appended and
// is invisible to lookups by key.
type flag struct{}

// Flag returns a bare attribute: name with no value, as a positional
// entry in the source framework's attribute arrays.
func Flag(name string) Attr { return Attr{Key: name, Value: flag{}} }

// lookup returns the value of a keyed attribute (flags are not keyed).
func (a Attrs) lookup(key string) (any, bool) {
	for _, at := range a {
		if _, isFlag := at.Value.(flag); !isFlag && at.Key == key {
			return at.Value, true
		}
	}
	return nil, false
}

// set sets a keyed attribute in place, or appends it.
func (a Attrs) set(key string, value any) Attrs {
	for i, at := range a {
		if _, isFlag := at.Value.(flag); !isFlag && at.Key == key {
			a[i].Value = value
			return a
		}
	}
	return append(a, Attr{Key: key, Value: value})
}

// merge returns a with b merged in (array_merge).
func (a Attrs) merge(b Attrs) Attrs {
	out := make(Attrs, len(a), len(a)+len(b))
	copy(out, a)
	for _, at := range b {
		if _, isFlag := at.Value.(flag); isFlag {
			out = append(out, at)
			continue
		}
		out = out.set(at.Key, at.Value)
	}
	return out
}

// without returns a without the keyed attribute key.
func (a Attrs) without(key string) Attrs {
	out := make(Attrs, 0, len(a))
	for _, at := range a {
		if _, isFlag := at.Value.(flag); !isFlag && at.Key == key {
			continue
		}
		out = append(out, at)
	}
	return out
}

// rendered returns the attributes as written in a tag: key="value" or
// the bare key, false and nil omitted (parseAttributes).
func (a Attrs) rendered() []string {
	out := make([]string, 0, len(a))
	for _, at := range a {
		switch text, kind := attrText(at.Value); kind {
		case attrBare:
			out = append(out, at.Key)
		case attrValued:
			out = append(out, string(appendAttr(nil, at.Key, text)))
		}
	}
	return out
}

// appendTo appends the rendered attributes, separated by spaces.
func (a Attrs) appendTo(b []byte) []byte {
	first := true
	for _, at := range a {
		text, kind := attrText(at.Value)
		if kind == attrOmitted {
			continue
		}
		if !first {
			b = append(b, ' ')
		}
		first = false
		if kind == attrBare {
			b = append(b, at.Key...)
			continue
		}
		b = appendAttr(b, at.Key, text)
	}
	return b
}

func appendAttr(b []byte, key, text string) []byte {
	b = append(b, key...)
	b = append(b, '=', '"')
	for i := 0; i < len(text); i++ {
		if text[i] == '"' {
			b = append(b, "&quot;"...)
		} else {
			b = append(b, text[i])
		}
	}
	return append(b, '"')
}

type attrKind uint8

const (
	attrOmitted attrKind = iota
	attrBare
	attrValued
)

// attrText returns the text of v and how the attribute is written.
func attrText(v any) (string, attrKind) {
	switch x := v.(type) {
	case nil:
		return "", attrOmitted
	case flag:
		return "", attrBare
	case bool:
		if !x {
			return "", attrOmitted
		}
		return "", attrBare
	case string:
		return x, attrValued
	case int:
		return strconv.Itoa(x), attrValued
	case int64:
		return strconv.FormatInt(x, 10), attrValued
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), attrValued
	case json.Number:
		return x.String(), attrValued
	default:
		return toString(x), attrValued
	}
}

func toString(v any) string {
	if s, ok := v.(interface{ String() string }); ok {
		return s.String()
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return strings.Trim(string(b), `"`)
}

// tag returns <name attrs + end.
func tag(name string, attrs Attrs, end string) string {
	b := make([]byte, 0, 128)
	b = append(b, '<')
	b = append(b, name...)
	b = append(b, ' ')
	b = attrs.appendTo(b)
	b = append(b, end...)
	return string(b)
}
