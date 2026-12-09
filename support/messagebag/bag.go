// Package messagebag provides Bag, an ordered collection of messages keyed
// by field, and ViewErrorBag, a set of named bags. They are the equivalents
// of the source framework's MessageBag and ViewErrorBag, used for validation
// errors.
package messagebag

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/support/str"
)

// DefaultFormat is the default message format.
const DefaultFormat = ":message"

// Bag holds messages per key, in insertion order. The zero value is an
// empty bag ready to use. A Bag is not safe for concurrent writes.
type Bag struct {
	keys     []string
	messages map[string][]string
	format   string
}

// New returns a bag with the given messages. Keys are added in sorted
// order, since Go maps have no order; use Add to control the order.
// Duplicate messages under a key are dropped, as in the source framework.
func New(messages ...map[string][]string) *Bag {
	b := &Bag{}
	for _, m := range messages {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			for _, msg := range m[k] {
				b.Add(k, msg)
			}
			if len(m[k]) == 0 {
				b.ensure(k)
			}
		}
	}
	return b
}

func (b *Bag) ensure(key string) {
	if b.messages == nil {
		b.messages = map[string][]string{}
	}
	if _, ok := b.messages[key]; !ok {
		b.keys = append(b.keys, key)
		b.messages[key] = nil
	}
}

// Keys returns the keys in insertion order.
func (b *Bag) Keys() []string { return slices.Clone(b.keys) }

// Add adds a message under key unless it is already there.
func (b *Bag) Add(key, message string) *Bag {
	b.ensure(key)
	if !slices.Contains(b.messages[key], message) {
		b.messages[key] = append(b.messages[key], message)
	}
	return b
}

// AddIf adds the message when cond is true.
func (b *Bag) AddIf(cond bool, key, message string) *Bag {
	if cond {
		b.Add(key, message)
	}
	return b
}

// Merge appends other's messages, key by key, like array_merge_recursive
// (duplicates are kept).
func (b *Bag) Merge(other *Bag) *Bag {
	if other == nil {
		return b
	}
	for _, k := range other.keys {
		b.ensure(k)
		b.messages[k] = append(b.messages[k], other.messages[k]...)
	}
	return b
}

// MergeMap merges plain messages, keys in sorted order.
func (b *Bag) MergeMap(m map[string][]string) *Bag { return b.Merge(New(m)) }

// Has reports whether every key has a message. Keys may use "*" wildcards.
// With no keys, it reports whether the bag has any message.
func (b *Bag) Has(keys ...string) bool {
	if b.IsEmpty() {
		return false
	}
	if len(keys) == 0 {
		return b.Any()
	}
	for _, k := range keys {
		if b.First(k) == "" {
			return false
		}
	}
	return true
}

// HasAny reports whether any of the keys has a message.
func (b *Bag) HasAny(keys ...string) bool {
	if b.IsEmpty() {
		return false
	}
	for _, k := range keys {
		if b.Has(k) {
			return true
		}
	}
	return false
}

// Missing reports whether none of the keys has a message.
func (b *Bag) Missing(keys ...string) bool { return !b.HasAny(keys...) }

// First returns the first message for key ("" for all keys), or "".
func (b *Bag) First(key string, format ...string) string {
	if key == "" {
		if all := b.All(format...); len(all) > 0 {
			return all[0]
		}
		return ""
	}
	if msgs := b.Get(key, format...); len(msgs) > 0 {
		return msgs[0]
	}
	return ""
}

// Get returns the messages for key. A key with "*" wildcards returns the
// messages of every matching key, in key order; GetMatching keeps them
// grouped by key.
func (b *Bag) Get(key string, format ...string) []string {
	f := b.checkFormat(format)
	if msgs, ok := b.messages[key]; ok {
		return transform(msgs, f, key)
	}
	if strings.Contains(key, "*") {
		var out []string
		for _, k := range b.keys {
			if str.Is(key, k) {
				out = append(out, transform(b.messages[k], f, k)...)
			}
		}
		return out
	}
	return nil
}

// Group is the messages of one key.
type Group struct {
	Key      string
	Messages []string
}

// GetMatching returns the messages of every key matching the wildcard
// pattern, grouped by key in insertion order: the source framework's get()
// for wildcard keys.
func (b *Bag) GetMatching(pattern string, format ...string) []Group {
	f := b.checkFormat(format)
	var out []Group
	for _, k := range b.keys {
		if str.Is(pattern, k) {
			out = append(out, Group{Key: k, Messages: transform(b.messages[k], f, k)})
		}
	}
	return out
}

// All returns every message, in key order.
func (b *Bag) All(format ...string) []string {
	f := b.checkFormat(format)
	var out []string
	for _, k := range b.keys {
		out = append(out, transform(b.messages[k], f, k)...)
	}
	return out
}

// Unique returns every distinct message.
func (b *Bag) Unique(format ...string) []string {
	all := b.All(format...)
	out := all[:0:0]
	for _, m := range all {
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// Forget removes key.
func (b *Bag) Forget(key string) *Bag {
	if _, ok := b.messages[key]; ok {
		delete(b.messages, key)
		b.keys = slices.DeleteFunc(b.keys, func(k string) bool { return k == key })
	}
	return b
}

// Messages returns a copy of the messages per key.
func (b *Bag) Messages() map[string][]string {
	out := make(map[string][]string, len(b.keys))
	for _, k := range b.keys {
		out[k] = slices.Clone(b.messages[k])
	}
	return out
}

// Format returns the message format (":message" by default).
func (b *Bag) Format() string {
	if b.format == "" {
		return DefaultFormat
	}
	return b.format
}

// SetFormat sets the default format. ":message" and ":key" are replaced.
func (b *Bag) SetFormat(format string) *Bag {
	b.format = format
	return b
}

// IsEmpty reports whether the bag has no keys.
func (b *Bag) IsEmpty() bool { return b == nil || len(b.keys) == 0 }

// IsNotEmpty reports whether the bag has keys.
func (b *Bag) IsNotEmpty() bool { return !b.IsEmpty() }

// Any reports whether the bag has any message.
func (b *Bag) Any() bool { return b.Count() > 0 }

// Count returns the number of messages.
func (b *Bag) Count() int {
	if b == nil {
		return 0
	}
	n := 0
	for _, k := range b.keys {
		n += len(b.messages[k])
	}
	return n
}

// MarshalJSON encodes the bag as an object of key to messages, in key
// order.
func (b *Bag) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	if b != nil {
		for i, k := range b.keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			kb, err := json.Marshal(k)
			if err != nil {
				return nil, err
			}
			buf.Write(kb)
			buf.WriteByte(':')
			msgs := b.messages[k]
			if msgs == nil {
				msgs = []string{}
			}
			mb, err := json.Marshal(msgs)
			if err != nil {
				return nil, err
			}
			buf.Write(mb)
		}
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// String returns the JSON encoding, as the source framework's __toString.
func (b *Bag) String() string {
	out, _ := b.MarshalJSON()
	return string(out)
}

func (b *Bag) checkFormat(format []string) string {
	if len(format) > 0 && format[0] != "" {
		return format[0]
	}
	return b.Format()
}

func transform(msgs []string, format, key string) []string {
	if format == DefaultFormat {
		return slices.Clone(msgs)
	}
	out := make([]string, len(msgs))
	for i, m := range msgs {
		// str_replace runs the pairs in order over the growing result.
		out[i] = strings.ReplaceAll(strings.ReplaceAll(format, ":message", m), ":key", key)
	}
	return out
}

// ViewErrorBag holds named bags, the source framework's ViewErrorBag. The
// methods that read messages forward to the "default" bag.
type ViewErrorBag struct {
	bags map[string]*Bag
	keys []string
}

// NewViewErrorBag returns an empty set of bags.
func NewViewErrorBag() *ViewErrorBag { return &ViewErrorBag{} }

// HasBag reports whether the named bag ("default" when empty) exists.
func (v *ViewErrorBag) HasBag(name ...string) bool {
	if v == nil {
		return false
	}
	_, ok := v.bags[bagName(name)]
	return ok
}

// Bag returns the named bag, or an empty bag.
func (v *ViewErrorBag) Bag(name string) *Bag {
	if v != nil {
		if b, ok := v.bags[name]; ok {
			return b
		}
	}
	return &Bag{}
}

// Bags returns the bag names in the order they were put.
func (v *ViewErrorBag) Bags() []string {
	if v == nil {
		return nil
	}
	return slices.Clone(v.keys)
}

// Put stores a bag under name.
func (v *ViewErrorBag) Put(name string, b *Bag) *ViewErrorBag {
	if v.bags == nil {
		v.bags = map[string]*Bag{}
	}
	if _, ok := v.bags[name]; !ok {
		v.keys = append(v.keys, name)
	}
	v.bags[name] = b
	return v
}

// Default returns the "default" bag.
func (v *ViewErrorBag) Default() *Bag { return v.Bag("default") }

// Any reports whether the default bag has messages.
func (v *ViewErrorBag) Any() bool { return v.Count() > 0 }

// Count returns the number of messages in the default bag.
func (v *ViewErrorBag) Count() int { return v.Default().Count() }

// Has forwards to the default bag.
func (v *ViewErrorBag) Has(keys ...string) bool { return v.Default().Has(keys...) }

// First forwards to the default bag.
func (v *ViewErrorBag) First(key string, format ...string) string {
	return v.Default().First(key, format...)
}

// Get forwards to the default bag.
func (v *ViewErrorBag) Get(key string, format ...string) []string {
	return v.Default().Get(key, format...)
}

// All forwards to the default bag.
func (v *ViewErrorBag) All(format ...string) []string { return v.Default().All(format...) }

// String returns the default bag's JSON.
func (v *ViewErrorBag) String() string { return v.Default().String() }

func bagName(name []string) string {
	if len(name) > 0 && name[0] != "" {
		return name[0]
	}
	return "default"
}
