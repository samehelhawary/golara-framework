package jsonschema

import (
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strings"
)

func sortedKeys(m map[string]any) []string { return slices.Sorted(maps.Keys(m)) }

// FromSchema builds a Type from a decoded schema: the source framework's
// Deserializer. It resolves local $ref pointers (#, #/$defs/…,
// #/definitions/…), normalizes nullable unions (type arrays with "null",
// anyOf/oneOf with a null branch), infers a missing type from the
// keywords, and refuses what the builder cannot represent (tuples, boolean
// schemas, remote refs) with an error wrapping ErrInvalid.
func FromSchema(s *Schema) (Type, error) {
	d := &deserializer{root: s, refCache: map[string]*Schema{}}
	return d.build(s, nil)
}

type deserializer struct {
	root     *Schema
	nodes    int
	refCache map[string]*Schema
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

func (d *deserializer) build(s *Schema, refs []string) (Type, error) {
	d.nodes++
	if d.nodes > MaxNodes {
		return nil, invalid("the JSON Schema is too large to deserialize; it expands beyond [%d] fragments", MaxNodes)
	}
	s, refs, err := d.resolveRef(s, refs)
	if err != nil {
		return nil, err
	}
	if t, err := d.buildAnyOf(s, refs); err != nil || t != nil {
		if err != nil {
			return nil, err
		}
		return t, d.applyCommon(t, s)
	}
	s, nullableFromUnion, refs, err := d.normalizeUnions(s, refs)
	if err != nil {
		return nil, err
	}
	name, names, nullableFromType, err := d.resolveType(s)
	if err != nil {
		return nil, err
	}
	var t Type
	if names != nil {
		if err := unionKeywords(s); err != nil {
			return nil, err
		}
		u, err := Union(names...)
		if err != nil {
			return nil, err
		}
		t = u
	} else {
		switch name {
		case "object":
			t, err = d.buildObject(s, refs)
		case "array":
			t, err = d.buildArray(s, refs)
		case "string":
			t = buildString(s)
		case "integer":
			t, err = buildInteger(s)
		case "number":
			t, err = buildNumber(s)
		case "boolean":
			t = Boolean()
		default:
			return nil, invalid("unsupported JSON Schema type [%s]", name)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := d.applyCommon(t, s); err != nil {
		return nil, err
	}
	if nullableFromUnion || nullableFromType {
		t.common().nullable = true
	}
	return t, nil
}

func get(s *Schema, key string) (any, bool) {
	v, ok := s.Get(key)
	return v, ok && v != nil // PHP's isset
}

func (d *deserializer) buildAnyOf(s *Schema, refs []string) (Type, error) {
	raw, ok := get(s, "anyOf")
	list, isList := raw.([]any)
	if !ok || !isList {
		return nil, nil
	}
	nullable := false
	type branch struct {
		s    *Schema
		refs []string
	}
	var branches []branch
	for _, b := range list {
		bs, ok := b.(*Schema)
		if !ok {
			return nil, invalid("unable to represent the schema for an anyOf branch; boolean schemas are not supported")
		}
		bs, brefs, err := d.resolveRef(bs, refs)
		if err != nil {
			return nil, err
		}
		if isNullBranch(bs) {
			nullable = true
		} else {
			branches = append(branches, branch{bs, brefs})
		}
	}
	if nullable && len(branches) == 1 {
		return nil, nil
	}
	types := make([]Type, 0, len(branches))
	for _, b := range branches {
		t, err := d.build(b.s, b.refs)
		if err != nil {
			return nil, err
		}
		types = append(types, t)
	}
	t := AnyOf(types...)
	t.nullable = nullable
	return t, nil
}

func (d *deserializer) buildObject(s *Schema, refs []string) (Type, error) {
	o := Object()
	if raw, ok := get(s, "properties"); ok {
		if props, ok := raw.(*Schema); ok {
			required := map[string]bool{}
			if list, ok := s.vals["required"].([]any); ok {
				for _, r := range list {
					required[stringValue(r)] = true
				}
			}
			for _, key := range props.keys {
				def, ok := props.vals[key].(*Schema)
				if !ok {
					return nil, invalid("unable to represent the schema for property [%s]; boolean schemas are not supported", key)
				}
				p, err := d.build(def, refs)
				if err != nil {
					return nil, err
				}
				if required[key] {
					p.common().required = true
				}
				o.properties = append(o.properties, Property{key, p})
			}
		}
	}
	if v, _ := s.Get("additionalProperties"); v == false {
		o.noAdditional = true
	}
	return o, nil
}

func (d *deserializer) buildArray(s *Schema, refs []string) (Type, error) {
	a := Array()
	if raw, ok := get(s, "items"); ok && !isEmptyList(raw) {
		items, ok := raw.(*Schema)
		if !ok {
			return nil, invalid(`tuple and boolean JSON Schema "items" are not supported`)
		}
		t, err := d.build(items, refs)
		if err != nil {
			return nil, err
		}
		a.items = t
	}
	if v, ok := get(s, "minItems"); ok {
		a.Min(intValue(v))
	}
	if v, ok := get(s, "maxItems"); ok {
		a.Max(intValue(v))
	}
	if v, ok := get(s, "uniqueItems"); ok {
		a.uniqueItems = truthy(v)
	}
	return a, nil
}

func isEmptyList(v any) bool {
	if l, ok := v.([]any); ok {
		return len(l) == 0
	}
	if s, ok := v.(*Schema); ok {
		return s.Len() == 0
	}
	return false
}

func buildString(s *Schema) *StringType {
	t := String()
	if v, ok := get(s, "minLength"); ok {
		t.Min(intValue(v))
	}
	if v, ok := get(s, "maxLength"); ok {
		t.Max(intValue(v))
	}
	if v, ok := get(s, "pattern"); ok {
		t.Pattern(stringValue(v))
	}
	if v, ok := get(s, "format"); ok {
		t.Format(stringValue(v))
	}
	return t
}

var numericKeywords = []string{"minimum", "maximum", "multipleOf"}

func buildInteger(s *Schema) (*IntegerType, error) {
	t := Integer()
	for _, k := range numericKeywords {
		v, ok := get(s, k)
		if !ok {
			continue
		}
		n, _, isNum := number(v)
		if !isNum {
			return nil, invalid("the JSON Schema [%s] constraint must be a number", k)
		}
		if n != math.Trunc(n) {
			return nil, invalid("the JSON Schema integer constraint [%v] must be an integer", n)
		}
		i := int64(n)
		switch k {
		case "minimum":
			t.minimum = &i
		case "maximum":
			t.maximum = &i
		default:
			t.multipleOf = &i
		}
	}
	return t, nil
}

func buildNumber(s *Schema) (*NumberType, error) {
	t := Number()
	for _, k := range numericKeywords {
		v, ok := get(s, k)
		if !ok {
			continue
		}
		n, _, isNum := number(v)
		if !isNum {
			return nil, invalid("the JSON Schema [%s] constraint must be a number", k)
		}
		switch k {
		case "minimum":
			t.minimum = &n
		case "maximum":
			t.maximum = &n
		default:
			t.multipleOf = &n
		}
	}
	return t, nil
}

func (d *deserializer) applyCommon(t Type, s *Schema) error {
	b := t.common()
	if v, ok := get(s, "title"); ok {
		str := stringValue(v)
		b.title = &str
	}
	if v, ok := get(s, "description"); ok {
		str := stringValue(v)
		b.description = &str
	}
	if v, ok := get(s, "enum"); ok {
		if list, ok := v.([]any); ok {
			b.enum, b.hasEnum = slices.Clone(list), true
		}
	}
	if v, ok := s.Get("default"); ok {
		if v == nil {
			return invalid("a null JSON Schema [default] is not supported")
		}
		b.def, b.hasDefault = v, true
	}
	return nil
}

// resolveType returns a single type name, or names for a multi-type union.
func (d *deserializer) resolveType(s *Schema) (name string, names []string, nullable bool, err error) {
	raw, _ := get(s, "type")
	if list, ok := raw.([]any); ok {
		var out []string
		for _, v := range list {
			if v == "null" {
				nullable = true
				continue
			}
			n := stringValue(v)
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
		if len(out) > 1 {
			return "", out, nullable, nil
		}
		raw = nil
		if len(out) == 1 {
			raw = out[0]
		}
	}
	if raw == nil {
		if inferred, ok := inferType(s); ok {
			raw = inferred
		}
	}
	n, ok := raw.(string)
	if !ok {
		return "", nil, false, invalid("unable to determine the JSON Schema type for the given schema")
	}
	return n, nil, nullable, nil
}

func inferType(s *Schema) (string, bool) {
	has := func(keys ...string) bool {
		for _, k := range keys {
			if _, ok := get(s, k); ok {
				return true
			}
		}
		return false
	}
	switch {
	case has("properties", "additionalProperties", "required"):
		return "object", true
	case has("items", "minItems", "maxItems", "uniqueItems"):
		return "array", true
	}
	if v, ok := get(s, "enum"); ok {
		if list, ok := v.([]any); ok {
			return inferEnumType(list)
		}
	}
	switch {
	case has("minLength", "maxLength", "pattern", "format"):
		return "string", true
	case has("minimum", "maximum", "multipleOf"):
		return "number", true
	}
	return "", false
}

func inferEnumType(enum []any) (string, bool) {
	resolved := ""
	for _, v := range enum {
		var cur string
		switch v.(type) {
		case bool:
			cur = "boolean"
		case string:
			cur = "string"
		default:
			n, isInt, ok := number(v)
			if !ok {
				return "", false
			}
			_ = n
			if isInt {
				cur = "integer"
			} else {
				cur = "number"
			}
		}
		switch {
		case resolved == "" || resolved == cur:
			resolved = cur
		case (resolved == "integer" || resolved == "number") && (cur == "integer" || cur == "number"):
			resolved = "number"
		default:
			return "", false
		}
	}
	return resolved, resolved != ""
}

var unionTypeKeywords = []string{
	"minLength", "maxLength", "pattern", "format",
	"minimum", "maximum", "multipleOf",
	"items", "minItems", "maxItems", "uniqueItems",
	"properties", "required", "additionalProperties",
}

func unionKeywords(s *Schema) error {
	var found []string
	for _, k := range unionTypeKeywords {
		if s.Has(k) {
			found = append(found, k)
		}
	}
	if len(found) > 0 {
		return invalid("type-specific keywords [%s] are not supported on a multi-type JSON Schema union", strings.Join(found, ", "))
	}
	return nil
}

func (d *deserializer) normalizeUnions(s *Schema, refs []string) (*Schema, bool, []string, error) {
	for _, key := range []string{"anyOf", "oneOf"} {
		raw, ok := get(s, key)
		list, isList := raw.([]any)
		if !ok || !isList {
			continue
		}
		nullable := false
		var branch *Schema
		var branchRefs []string
		count := 0
		for _, b := range list {
			bs, ok := b.(*Schema)
			if !ok {
				continue
			}
			bs, brefs, err := d.resolveRef(bs, refs)
			if err != nil {
				return nil, false, nil, err
			}
			if isNullBranch(bs) {
				nullable = true
				continue
			}
			branch, branchRefs = bs, brefs
			count++
		}
		if !nullable || count != 1 {
			return nil, false, nil, invalid(`only a nullable %q (a single schema plus a "null" branch) is supported`, key)
		}
		merged := s.Clone()
		merged.Delete(key)
		for _, k := range merged.keys {
			if bv, ok := branch.vals[k]; ok && !equalValues(bv, merged.vals[k]) {
				return nil, false, nil, invalid("conflicting [%s] between a %q branch and its sibling keys", k, key)
			}
		}
		for _, k := range branch.keys {
			merged.Set(k, branch.vals[k])
		}
		return merged, true, branchRefs, nil
	}
	return s, false, refs, nil
}

func isNullBranch(s *Schema) bool {
	switch t := s.vals["type"].(type) {
	case string:
		return t == "null"
	case []any:
		return len(t) == 1 && t[0] == "null"
	}
	return false
}

func (d *deserializer) resolveRef(s *Schema, refs []string) (*Schema, []string, error) {
	for {
		ref, ok := s.vals["$ref"].(string)
		if !ok {
			return s, refs, nil
		}
		if slices.Contains(refs, ref) {
			return nil, nil, invalid("circular JSON Schema $ref [%s] detected", ref)
		}
		if len(refs) >= maxRefDepth {
			return nil, nil, invalid(`the JSON Schema nests "$ref" beyond [%d] levels`, maxRefDepth)
		}
		refs = append(slices.Clip(refs), ref)
		target, err := d.lookupRef(ref)
		if err != nil {
			return nil, nil, err
		}
		// array_merge($resolved, $siblings): the target's keys, then the
		// siblings over them. A $ref of the target is followed next round.
		merged := target.Clone()
		for _, k := range s.keys {
			if k != "$ref" {
				merged.Set(k, s.vals[k])
			}
		}
		s = merged
	}
}

func (d *deserializer) lookupRef(ref string) (*Schema, error) {
	if s, ok := d.refCache[ref]; ok {
		return s, nil
	}
	if ref == "#" {
		d.refCache[ref] = d.root
		return d.root, nil
	}
	if !strings.HasPrefix(ref, "#/") {
		return nil, invalid("unable to resolve non-local JSON Schema $ref [%s]", ref)
	}
	var target any = d.root
	for seg := range strings.SplitSeq(ref[2:], "/") {
		if dec, err := url.PathUnescape(seg); err == nil {
			seg = dec
		}
		seg = strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		s, ok := target.(*Schema)
		if !ok || !s.Has(seg) {
			return nil, invalid("unable to resolve JSON Schema $ref [%s]", ref)
		}
		target = s.vals[seg]
	}
	s, ok := target.(*Schema)
	if !ok {
		return nil, invalid("the JSON Schema $ref [%s] does not point to a schema", ref)
	}
	d.refCache[ref] = s
	return s, nil
}

// equalValues is PHP's !== negated over decoded JSON values.
func equalValues(a, b any) bool {
	switch x := a.(type) {
	case *Schema:
		y, ok := b.(*Schema)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for i, k := range x.keys {
			if y.keys[i] != k || !equalValues(x.vals[k], y.vals[k]) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !equalValues(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	an, aInt, aok := number(a)
	bn, bInt, bok := number(b)
	if _, isStr := a.(string); isStr {
		aok = false
	}
	if _, isStr := b.(string); isStr {
		bok = false
	}
	if aok && bok {
		return an == bn && aInt == bInt
	}
	return a == b
}
