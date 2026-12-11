package jsonschema

// ToSchema implements Type: the source framework's Serializer::serialize.
// Keys follow the source's order: title, description, default, enum, the
// type's own keywords, then type (and required on objects).
func (f *fluent[T]) ToSchema() *Schema { return serialize(any(f.self).(Type)) }

// String implements Type: pretty-printed JSON, the source's toString.
func (f *fluent[T]) String() string { return f.ToSchema().String() }

// MarshalJSON implements Type and json.Marshaler.
func (f *fluent[T]) MarshalJSON() ([]byte, error) { return f.ToSchema().MarshalJSON() }

func serialize(t Type) *Schema {
	b := t.common()
	s := NewSchema()
	if b.title != nil {
		s.Set("title", *b.title)
	}
	if b.description != nil {
		s.Set("description", *b.description)
	}
	if b.hasDefault {
		s.Set("default", b.def)
	}
	if b.hasEnum {
		s.Set("enum", b.enum)
	}
	var name any
	switch t := t.(type) {
	case *AnyOfType:
		branches := make([]any, 0, len(t.schemas)+1)
		for _, sub := range t.schemas {
			branches = append(branches, serialize(sub))
		}
		if b.nullable {
			branches = append(branches, NewSchema().Set("type", "null"))
		}
		s.Set("anyOf", branches)
		return s
	case *StringType:
		setInt(s, "minLength", t.minLength)
		setInt(s, "maxLength", t.maxLength)
		if t.pattern != nil {
			s.Set("pattern", *t.pattern)
		}
		if t.format != nil {
			s.Set("format", *t.format)
		}
		name = "string"
	case *IntegerType:
		for _, kv := range []struct {
			k string
			v *int64
		}{{"minimum", t.minimum}, {"maximum", t.maximum}, {"multipleOf", t.multipleOf}} {
			if kv.v != nil {
				s.Set(kv.k, *kv.v)
			}
		}
		name = "integer"
	case *NumberType:
		for _, kv := range []struct {
			k string
			v *float64
		}{{"minimum", t.minimum}, {"maximum", t.maximum}, {"multipleOf", t.multipleOf}} {
			if kv.v != nil {
				s.Set(kv.k, wholeFloat(*kv.v))
			}
		}
		name = "number"
	case *BooleanType:
		name = "boolean"
	case *ArrayType:
		setInt(s, "minItems", t.minItems)
		setInt(s, "maxItems", t.maxItems)
		if t.items != nil {
			s.Set("items", serialize(t.items))
		}
		if t.uniqueItems {
			s.Set("uniqueItems", true)
		}
		name = "array"
	case *ObjectType:
		if t.noAdditional {
			s.Set("additionalProperties", false)
		}
		if len(t.properties) > 0 {
			props := NewSchema()
			for _, p := range t.properties {
				props.Set(p.Name, serialize(p.Type))
			}
			s.Set("properties", props)
		}
		name = "object"
	case *UnionType:
		types := make([]any, len(t.types))
		for i, n := range t.types {
			types[i] = n
		}
		name = types
	}
	if b.nullable {
		if list, ok := name.([]any); ok {
			name = append(list, "null")
		} else {
			name = []any{name, "null"}
		}
	}
	s.Set("type", name)
	if o, ok := t.(*ObjectType); ok {
		var required []any
		for _, p := range o.properties {
			if p.Type.common().required {
				required = append(required, p.Name)
			}
		}
		if len(required) > 0 {
			s.Set("required", required)
		}
	}
	return s
}

func setInt(s *Schema, key string, v *int) {
	if v != nil {
		s.Set(key, int64(*v))
	}
}
