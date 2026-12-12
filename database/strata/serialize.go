package strata

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// Serialization: the source framework's toArray/toJson (HasAttributes,
// HidesAttributes). The generator emits, for every model without the
// nojson option,
//
//	func (m User) MarshalJSON() ([]byte, error) { return strata.MarshalJSON(&m) }
//
// so json.Marshal of a model, a slice of models or a struct holding them
// produces the source's shape, in the source's order:
//
//  1. the columns, in field order (times as ISO-8601 in UTC with
//     microseconds, "2026-12-10T08:30:00.000000Z", unless a format is
//     set; a zero time.Time is null, as a NULL column would be);
//  2. the aggregates the model has no field for (WithCount...), in
//     select order, and laravel_through_key for models loaded through a
//     through relation, as the source's attributes;
//  3. the appends (Meta.Appends, or the instance's SetAppends);
//  4. the pivot (under the relation's PivotAccessor, "pivot") of models
//     loaded through a pivot relation, then the loaded relations under
//     their snake_case names: a one relation is the model or null, a many
//     relation an array. Relations that are not loaded are left out.
//
// Hidden keys are left out and, when visible keys are set, only those are
// shown (Meta.Hidden/Visible, or the instance's MakeHidden, SetVisible...).
// A model already being serialized higher up (a loop through loaded
// relations) is written without its relations, as the source's
// withoutRecursion.

// --- per-model serialization metadata ----------------------------------------

// serialInfo is the serialization view of a Meta, built once.
type serialInfo struct {
	// layouts holds the time layout of each column ("" for the default).
	layouts []string
	// colShow, relShow and appShow say whether each column, relation
	// and append is shown by Meta.Hidden/Visible.
	colShow, relShow, appShow []bool
	// relKeys are the output keys of the relations.
	relKeys []string
	// appendNames are the names of Meta.Appends.
	appendNames []string
	// perModel is the JSON size of a model in the last MarshalJSONMany
	// call, to size the next one's buffer.
	perModel atomic.Int64
}

func (meta *Meta[T]) serialization() *serialInfo {
	meta.serialOnce.Do(func() {
		meta.buildIndex()
		s := &meta.serial
		f := keyFilter{hidden: meta.Hidden, visible: meta.Visible}
		s.layouts = make([]string, len(meta.Columns))
		s.colShow = make([]bool, len(meta.Columns))
		for i, c := range meta.Columns {
			s.layouts[i] = meta.layoutFor(c)
			s.colShow[i] = f.show(c)
		}
		s.relKeys = make([]string, len(meta.Relations))
		s.relShow = make([]bool, len(meta.Relations))
		for i, r := range meta.Relations {
			s.relKeys[i] = snakeName(r.RelationName())
			s.relShow[i] = f.show(s.relKeys[i])
		}
		s.appendNames = make([]string, len(meta.Appends))
		s.appShow = make([]bool, len(meta.Appends))
		for i, a := range meta.Appends {
			s.appendNames[i] = a.Name
			s.appShow[i] = f.show(a.Name)
		}
	})
	return &meta.serial
}

// layoutFor returns the time layout of key: its DateFormats entry, else
// DateFormat, else "" (the default).
func (meta *Meta[T]) layoutFor(key string) string {
	if l, ok := meta.DateFormats[key]; ok {
		return l
	}
	return meta.DateFormat
}

// keyFilter is the source's getArrayableItems: with visible keys only
// those are shown, and hidden keys never are.
type keyFilter struct{ hidden, visible []string }

func (f keyFilter) show(key string) bool {
	if len(f.visible) > 0 && !slices.Contains(f.visible, key) {
		return false
	}
	return !slices.Contains(f.hidden, key)
}

// view is how one model is serialized: the static Meta rules, or the
// instance's overrides.
type view struct {
	si *serialInfo
	// ov is the instance override, or nil.
	ov *serialOverride
	f  keyFilter
	// appends are the enabled append names when overridden.
	appends []string
}

func (meta *Meta[T]) view(st *State) view {
	v := view{si: meta.serialization()}
	if st.extra != nil && st.extra.serial != nil {
		v.ov = st.extra.serial
		v.f = v.ov.filter(meta)
		v.appends = v.ov.appendList(meta)
	}
	return v
}

func (v *view) showColumn(i int, key string) bool {
	if v.ov == nil {
		return v.si.colShow[i]
	}
	return v.f.show(key)
}

func (v *view) showRelation(i int) bool {
	if v.ov == nil {
		return v.si.relShow[i]
	}
	return v.f.show(v.si.relKeys[i])
}

func (v *view) showAppend(i int, name string) bool {
	if v.ov == nil {
		return v.si.appShow[i]
	}
	return slices.Contains(v.appends, name) && v.f.show(name)
}

// showKey filters the other keys (aggregates, the through key, the pivot).
func (v *view) showKey(meta keyFilter, key string) bool {
	if v.ov == nil {
		return meta.show(key)
	}
	return v.f.show(key)
}

// --- JSON ----------------------------------------------------------------------

// ErrUnsupportedValue is returned when a value has no JSON form (NaN or
// an infinite float), as encoding/json's UnsupportedValueError.
var ErrUnsupportedValue = errors.New("strata: unsupported JSON value")

// jsonEnc writes JSON into b. stack holds the models being written, for
// the recursion check; enc encodes the values strata does not write
// itself, through ebuf.
type jsonEnc struct {
	b     []byte
	stack []any
	ebuf  bytes.Buffer
	enc   *json.Encoder
}

// encode appends encoding/json's encoding of v, without HTML escaping.
func (e *jsonEnc) encode(v any) error {
	if e.enc == nil {
		e.enc = json.NewEncoder(&e.ebuf)
		e.enc.SetEscapeHTML(false)
	}
	e.ebuf.Reset()
	if err := e.enc.Encode(v); err != nil {
		return err
	}
	e.b = append(e.b, bytes.TrimSuffix(e.ebuf.Bytes(), []byte("\n"))...)
	return nil
}

// jsonPayload is implemented by the JSON casts: the value to encode.
type jsonPayload interface{ jsonPayload() any }

// encoders pools the encoders of MarshalJSON and MarshalJSONMany;
// buffers grown past maxPooledJSON are dropped.
var encoders = sync.Pool{New: func() any { return &jsonEnc{b: make([]byte, 0, 1024)} }}

const maxPooledJSON = 64 << 10

func getEnc() *jsonEnc { return encoders.Get().(*jsonEnc) }

func putEnc(e *jsonEnc) {
	if cap(e.b) > maxPooledJSON || e.ebuf.Cap() > maxPooledJSON {
		return
	}
	e.b, e.stack = e.b[:0], e.stack[:0]
	encoders.Put(e)
}

// MarshalJSON encodes m as the source framework's toJson does (see the
// file comment). Generated models call it from their MarshalJSON method.
func MarshalJSON[T any](m T) ([]byte, error) {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil, err
	}
	e := getEnc()
	defer putEnc(e)
	if err := appendModel(e, meta, m); err != nil {
		return nil, err
	}
	return slices.Clone(e.b), nil
}

// MarshalJSONMany encodes models as a JSON array into one buffer: the
// same output as json.Marshal(models) for generated models, without
// encoding/json's per-element copy and validation.
func MarshalJSONMany[T any](models []T) ([]byte, error) {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil, err
	}
	// Size the output from the last call's bytes per model.
	si := meta.serialization()
	per := si.perModel.Load()
	if per == 0 {
		per = 256
	}
	e := getEnc()
	pooled := e.b
	defer func() { e.b = pooled; putEnc(e) }()
	e.b = make([]byte, 0, int(per)*len(models)+len(models)/8+2)
	e.b = append(e.b, '[')
	for i := range models {
		if i > 0 {
			e.b = append(e.b, ',')
		}
		if err := appendModel(e, meta, models[i]); err != nil {
			return nil, err
		}
	}
	e.b = append(e.b, ']')
	if len(models) > 0 {
		si.perModel.Store(int64(len(e.b)/len(models) + 1))
	}
	return e.b, nil
}

// appendModel writes m as a JSON object.
func appendModel[T any](e *jsonEnc, meta *Meta[T], m T) error {
	if isNil(m) {
		e.b = append(e.b, "null"...)
		return nil
	}
	st := meta.State(m)
	v := meta.view(st)
	sf := keyFilter{hidden: meta.Hidden, visible: meta.Visible}
	e.b = append(e.b, '{')
	first := true
	key := func(k string) {
		if !first {
			e.b = append(e.b, ',')
		}
		first = false
		e.b = appendJSONString(e.b, k)
		e.b = append(e.b, ':')
	}
	for i, c := range meta.Columns {
		if !v.showColumn(i, c) {
			continue
		}
		key(c)
		layout := v.si.layouts[i]
		var err error
		if meta.AppendJSON != nil {
			e.b, err = meta.AppendJSON(e.b, m, i, layout)
		} else {
			err = e.value(meta.Value(m, i), layout)
		}
		if err != nil {
			return fmt.Errorf("strata: %s.%s: %w", meta.Name, c, err)
		}
	}
	x := st.extra
	if x != nil {
		for _, k := range aggregateKeys(x) {
			if _, isColumn := meta.index[k]; isColumn || !v.showKey(sf, k) {
				continue
			}
			key(k)
			if err := e.value(x.aggregates[k], meta.layoutFor(k)); err != nil {
				return fmt.Errorf("strata: %s.%s: %w", meta.Name, k, err)
			}
		}
		if x.throughKey != nil && v.showKey(sf, throughKeyAlias) {
			key(throughKeyAlias)
			if err := e.value(x.throughKey, ""); err != nil {
				return err
			}
		}
	}
	for i, a := range meta.Appends {
		if !v.showAppend(i, a.Name) {
			continue
		}
		key(a.Name)
		if err := e.value(a.Value(m), meta.layoutFor(a.Name)); err != nil {
			return fmt.Errorf("strata: %s.%s: %w", meta.Name, a.Name, err)
		}
	}
	if slices.Contains(e.stack, any(m)) {
		e.b = append(e.b, '}')
		return nil
	}
	if x != nil && x.pivot != nil {
		acc := pivotAccessor(x)
		if v.showKey(sf, acc) {
			key(acc)
			if err := e.pivot(x); err != nil {
				return err
			}
		}
	}
	if len(meta.Relations) > 0 {
		e.stack = append(e.stack, any(m))
		for i, r := range meta.Relations {
			if !r.isLoaded(m) || !v.showRelation(i) {
				continue
			}
			key(v.si.relKeys[i])
			if err := r.appendJSON(e, m); err != nil {
				return err
			}
		}
		e.stack = e.stack[:len(e.stack)-1]
	}
	e.b = append(e.b, '}')
	return nil
}

// aggregateKeys returns the aggregate names in select order (names set
// some other way follow, sorted).
func aggregateKeys(x *stateExtra) []string {
	if len(x.aggregates) == 0 {
		return nil
	}
	if len(x.aggKeys) == len(x.aggregates) {
		return x.aggKeys
	}
	keys := slices.Clone(x.aggKeys)
	rest := slices.Sorted(maps.Keys(x.aggregates))
	for _, k := range rest {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

func pivotAccessor(x *stateExtra) string {
	if x.pivotInfo != nil && x.pivotInfo.accessor != "" {
		return x.pivotInfo.accessor
	}
	return "pivot"
}

// pivotKeyOrder returns the pivot columns in select order.
func pivotKeyOrder(x *stateExtra) []string {
	if x.pivotInfo != nil && len(x.pivotInfo.columns) == len(x.pivot) {
		return x.pivotInfo.columns
	}
	return slices.Sorted(maps.Keys(x.pivot))
}

// pivotValue returns a pivot column's value; the pivot timestamps, which
// the driver may return as text, are read as times.
func pivotValue(x *stateExtra, k string) any {
	v := x.pivot[k]
	if s, ok := v.(string); ok && x.pivotInfo != nil && x.pivotInfo.timestamps &&
		(k == x.pivotInfo.createdAt || k == x.pivotInfo.updatedAt) {
		if t, err := parseTime(s); err == nil {
			return t
		}
	}
	return v
}

// pivot writes the pivot row as an object.
func (e *jsonEnc) pivot(x *stateExtra) error {
	e.b = append(e.b, '{')
	for j, k := range pivotKeyOrder(x) {
		if j > 0 {
			e.b = append(e.b, ',')
		}
		e.b = appendJSONString(e.b, k)
		e.b = append(e.b, ':')
		if err := e.value(pivotValue(x, k), ""); err != nil {
			return err
		}
	}
	e.b = append(e.b, '}')
	return nil
}

// appendJSON writes the relation's value for p: the model or null for a
// one relation, an array for a many relation.
func (r *Relation[P, R]) appendJSON(e *jsonEnc, p P) error {
	if r.Kind.one() {
		v := *r.One(p)
		if isNil(v) {
			e.b = append(e.b, "null"...)
			return nil
		}
		if mo, ok := any(v).(*Morph); ok {
			return appendMorph(e, mo)
		}
		return appendModel(e, r.rm, v)
	}
	ms := *r.Many(p)
	e.b = append(e.b, '[')
	for i := range ms {
		if i > 0 {
			e.b = append(e.b, ',')
		}
		if err := appendModel(e, r.rm, ms[i]); err != nil {
			return err
		}
	}
	e.b = append(e.b, ']')
	return nil
}

// appendMorph writes the model of a MorphTo relation with its own Meta.
func appendMorph(e *jsonEnc, mo *Morph) error {
	if mo.Model == nil {
		e.b = append(e.b, "null"...)
		return nil
	}
	mm, ok := morphModelOf(mo.Type)
	if !ok {
		return &UnknownMorphTypeError{Type: mo.Type}
	}
	return mm.appendJSON(e, mo.Model)
}

func (mo *morphOf[T]) appendJSON(e *jsonEnc, m any) error {
	t, ok := m.(T)
	if !ok {
		return fmt.Errorf("strata: morph model %T is not a %s", m, mo.modelName())
	}
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	return appendModel(e, meta, t)
}

func (mo *morphOf[T]) mapValue(enc *mapEnc, m any) (any, error) {
	t, ok := m.(T)
	if !ok {
		return nil, fmt.Errorf("strata: morph model %T is not a %s", m, mo.modelName())
	}
	meta, err := MetaOf[T]()
	if err != nil {
		return nil, err
	}
	return modelMap(enc, meta, t)
}

// value writes v. Times use layout ("" for the default: ISO-8601 in UTC
// with microseconds, as the source's Carbon toJSON); casts and other
// json.Marshaler values write themselves; other types go through
// encoding/json.
func (e *jsonEnc) value(v any, layout string) error {
	var err error
	switch x := v.(type) {
	case nil:
		e.b = append(e.b, "null"...)
	case string:
		e.b = appendJSONString(e.b, x)
	case bool:
		e.b = strconv.AppendBool(e.b, x)
	case int64:
		e.b = strconv.AppendInt(e.b, x, 10)
	case int:
		e.b = strconv.AppendInt(e.b, int64(x), 10)
	case int32:
		e.b = strconv.AppendInt(e.b, int64(x), 10)
	case int16:
		e.b = strconv.AppendInt(e.b, int64(x), 10)
	case int8:
		e.b = strconv.AppendInt(e.b, int64(x), 10)
	case uint64:
		e.b = strconv.AppendUint(e.b, x, 10)
	case uint:
		e.b = strconv.AppendUint(e.b, uint64(x), 10)
	case uint32:
		e.b = strconv.AppendUint(e.b, uint64(x), 10)
	case uint16:
		e.b = strconv.AppendUint(e.b, uint64(x), 10)
	case uint8:
		e.b = strconv.AppendUint(e.b, uint64(x), 10)
	case float64:
		e.b, err = appendJSONFloat(e.b, x, 64)
	case float32:
		e.b, err = appendJSONFloat(e.b, float64(x), 32)
	case time.Time:
		e.b = AppendJSONTime(e.b, x, layout)
	case *time.Time:
		if x == nil {
			e.b = append(e.b, "null"...)
		} else {
			e.b = AppendJSONTime(e.b, *x, layout)
		}
	case Date:
		e.b = AppendJSONTime(e.b, x.Time, layout)
	case *Date:
		if x == nil {
			e.b = append(e.b, "null"...)
		} else {
			e.b = AppendJSONTime(e.b, x.Time, layout)
		}
	case []byte:
		e.b = AppendJSONBytes(e.b, x)
	case *string:
		if x == nil {
			e.b = append(e.b, "null"...)
		} else {
			e.b = appendJSONString(e.b, *x)
		}
	case *int64:
		if x == nil {
			e.b = append(e.b, "null"...)
		} else {
			e.b = strconv.AppendInt(e.b, *x, 10)
		}
	case *int:
		if x == nil {
			e.b = append(e.b, "null"...)
		} else {
			e.b = strconv.AppendInt(e.b, int64(*x), 10)
		}
	case *float64:
		if x == nil {
			e.b = append(e.b, "null"...)
		} else {
			e.b, err = appendJSONFloat(e.b, *x, 64)
		}
	case *bool:
		if x == nil {
			e.b = append(e.b, "null"...)
		} else {
			e.b = strconv.AppendBool(e.b, *x)
		}
	case jsonPayload:
		err = e.generic(x.jsonPayload())
	case json.Marshaler:
		var raw []byte
		if raw, err = x.MarshalJSON(); err == nil {
			e.b = append(e.b, raw...)
		}
	default:
		err = e.encode(v)
	}
	return err
}

// generic writes a decoded-JSON value (the payload of a JSON cast) as
// encoding/json does: maps with sorted keys, numbers, strings, slices;
// other types go through encoding/json.
func (e *jsonEnc) generic(v any) error {
	switch x := v.(type) {
	case *map[string]any:
		return e.generic(*x)
	case *[]any:
		return e.generic(*x)
	case map[string]any:
		if x == nil {
			e.b = append(e.b, "null"...)
			return nil
		}
		var buf [16]string
		keys := buf[:0]
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		e.b = append(e.b, '{')
		for i, k := range keys {
			if i > 0 {
				e.b = append(e.b, ',')
			}
			e.b = appendJSONString(e.b, k)
			e.b = append(e.b, ':')
			if err := e.generic(x[k]); err != nil {
				return err
			}
		}
		e.b = append(e.b, '}')
		return nil
	case []any:
		if x == nil {
			e.b = append(e.b, "null"...)
			return nil
		}
		e.b = append(e.b, '[')
		for i, el := range x {
			if i > 0 {
				e.b = append(e.b, ',')
			}
			if err := e.generic(el); err != nil {
				return err
			}
		}
		e.b = append(e.b, ']')
		return nil
	case nil:
		e.b = append(e.b, "null"...)
	case string:
		e.b = appendJSONString(e.b, x)
	case bool:
		e.b = strconv.AppendBool(e.b, x)
	case float64:
		var err error
		e.b, err = appendJSONFloat(e.b, x, 64)
		return err
	case int:
		e.b = strconv.AppendInt(e.b, int64(x), 10)
	case int64:
		e.b = strconv.AppendInt(e.b, x, 10)
	case json.Number:
		if x == "" {
			e.b = append(e.b, '0')
		} else {
			e.b = append(e.b, x...)
		}
	default:
		return e.encode(v)
	}
	return nil
}

// --- exported helpers for generated code ----------------------------------------
//
// Code generated before v0.10.0 calls these; newer code calls the same
// functions in database/strata/genapi.

// AppendJSONString appends s as a JSON string.
//
// Deprecated: generated code calls the genapi package; regenerate models
// with golara gen models. AppendJSONString will be removed in 1.0.
func AppendJSONString(b []byte, s string) []byte { return appendJSONString(b, s) }

// AppendJSONTime appends t as a JSON string in layout ("" for the
// source's default, ISO-8601 in UTC with microseconds), or null for the
// zero time. A set layout formats t in its own location, as the source's
// date format casts do.
//
// Deprecated: generated code calls the genapi package; regenerate models
// with golara gen models. AppendJSONTime will be removed in 1.0.
func AppendJSONTime(b []byte, t time.Time, layout string) []byte {
	if t.IsZero() {
		return append(b, "null"...)
	}
	b = append(b, '"')
	if layout == "" {
		b = t.UTC().AppendFormat(b, jsonTimeLayout)
	} else {
		b = t.AppendFormat(b, layout)
	}
	return append(b, '"')
}

// AppendJSONBytes appends bytes as the source framework serializes a
// binary string: a JSON string when it is valid UTF-8, else base64 (the
// source would fail to encode it).
//
// Deprecated: generated code calls the genapi package; regenerate models
// with golara gen models. AppendJSONBytes will be removed in 1.0.
func AppendJSONBytes(b, v []byte) []byte {
	if v == nil {
		return append(b, "null"...)
	}
	if utf8.Valid(v) {
		return appendJSONString(b, string(v))
	}
	b = append(b, '"')
	b = base64.StdEncoding.AppendEncode(b, v)
	return append(b, '"')
}

// AppendJSONFloat appends f as encoding/json writes it; NaN and the
// infinities, which have no JSON form, are an ErrUnsupportedValue. bits is
// 32 or 64.
//
// Deprecated: generated code calls the genapi package; regenerate models
// with golara gen models. AppendJSONFloat will be removed in 1.0.
func AppendJSONFloat(b []byte, f float64, bits int) ([]byte, error) {
	return appendJSONFloat(b, f, bits)
}

// AppendJSONValue appends v as MarshalJSON writes a column value: times
// and strata.Date in layout, json.Marshaler values (the casts) through
// their method, the rest through encoding/json.
//
// Deprecated: generated code calls the genapi package; regenerate models
// with golara gen models. AppendJSONValue will be removed in 1.0.
func AppendJSONValue(b []byte, v any, layout string) ([]byte, error) {
	e := getEnc()
	own := e.b
	e.b = b
	err := e.value(v, layout)
	b, e.b = e.b, own
	putEnc(e)
	return b, err
}

// appendJSONFloat is encoding/json's float encoder.
func appendJSONFloat(b []byte, f float64, bits int) ([]byte, error) {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return b, fmt.Errorf("%w: %v", ErrUnsupportedValue, f)
	}
	abs := math.Abs(f)
	format := byte('f')
	if abs != 0 {
		if bits == 64 && (abs < 1e-6 || abs >= 1e21) || bits == 32 && (float32(abs) < 1e-6 || float32(abs) >= 1e21) {
			format = 'e'
		}
	}
	b = strconv.AppendFloat(b, f, format, -1, bits)
	if format == 'e' {
		// clean up e-09 to e-9
		n := len(b)
		if n >= 4 && b[n-4] == 'e' && b[n-3] == '-' && b[n-2] == '0' {
			b[n-2] = b[n-1]
			b = b[:n-1]
		}
	}
	return b, nil
}

const hexDigits = "0123456789abcdef"

// appendJSONString appends s as a JSON string, escaping as encoding/json
// does without HTML escaping (json.Marshal applies its own when it embeds
// the output): quotes, backslashes, control characters, U+2028, U+2029,
// and invalid UTF-8 as U+FFFD.
func appendJSONString(b []byte, s string) []byte {
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); {
		if c := s[i]; c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' {
				i++
				continue
			}
			b = append(b, s[start:i]...)
			switch c {
			case '"', '\\':
				b = append(b, '\\', c)
			case '\n':
				b = append(b, '\\', 'n')
			case '\r':
				b = append(b, '\\', 'r')
			case '\t':
				b = append(b, '\\', 't')
			case '\b':
				b = append(b, '\\', 'b')
			case '\f':
				b = append(b, '\\', 'f')
			default:
				b = append(b, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xF])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b = append(b, s[start:i]...)
			b = append(b, `�`...)
			i += size
			start = i
			continue
		}
		if r == ' ' || r == ' ' {
			b = append(b, s[start:i]...)
			b = append(b, '\\', 'u', '2', '0', '2', hexDigits[r&0xF])
			i += size
			start = i
			continue
		}
		i += size
	}
	b = append(b, s[start:]...)
	return append(b, '"')
}

// --- ToMap -----------------------------------------------------------------------

// mapEnc carries the models being converted, for the recursion check.
type mapEnc struct{ stack []any }

// ToMap returns m's serialized attributes in output order (the source's
// toArray): the same keys and order as MarshalJSON, with times as
// formatted strings and pointers dereferenced. A loaded one relation is a
// *omap.Map (an untyped nil when empty), a many relation a []*omap.Map; casts keep
// their Go value (they marshal themselves).
func ToMap[T any](m T) (*omap.Map[string, any], error) {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil, err
	}
	return modelMap(&mapEnc{}, meta, m)
}

// ToMapMany returns ToMap of every model.
func ToMapMany[T any](models []T) ([]*omap.Map[string, any], error) {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil, err
	}
	out := make([]*omap.Map[string, any], len(models))
	enc := &mapEnc{}
	for i := range models {
		if out[i], err = modelMap(enc, meta, models[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func modelMap[T any](enc *mapEnc, meta *Meta[T], m T) (*omap.Map[string, any], error) {
	if isNil(m) {
		return nil, nil
	}
	st := meta.State(m)
	v := meta.view(st)
	sf := keyFilter{hidden: meta.Hidden, visible: meta.Visible}
	out := omap.New[string, any](len(meta.Columns) + len(meta.Relations))
	for i, c := range meta.Columns {
		if v.showColumn(i, c) {
			out.Set(c, mapValue(meta.Value(m, i), v.si.layouts[i]))
		}
	}
	x := st.extra
	if x != nil {
		for _, k := range aggregateKeys(x) {
			if _, isColumn := meta.index[k]; !isColumn && v.showKey(sf, k) {
				out.Set(k, mapValue(x.aggregates[k], meta.layoutFor(k)))
			}
		}
		if x.throughKey != nil && v.showKey(sf, throughKeyAlias) {
			out.Set(throughKeyAlias, x.throughKey)
		}
	}
	for i, a := range meta.Appends {
		if v.showAppend(i, a.Name) {
			out.Set(a.Name, mapValue(a.Value(m), meta.layoutFor(a.Name)))
		}
	}
	if slices.Contains(enc.stack, any(m)) {
		return out, nil
	}
	if x != nil && x.pivot != nil {
		if acc := pivotAccessor(x); v.showKey(sf, acc) {
			pv := omap.New[string, any](len(x.pivot))
			for _, k := range pivotKeyOrder(x) {
				pv.Set(k, mapValue(pivotValue(x, k), ""))
			}
			out.Set(acc, pv)
		}
	}
	if len(meta.Relations) > 0 {
		enc.stack = append(enc.stack, any(m))
		for i, r := range meta.Relations {
			if !r.isLoaded(m) || !v.showRelation(i) {
				continue
			}
			rv, err := r.mapValue(enc, m)
			if err != nil {
				return nil, err
			}
			out.Set(v.si.relKeys[i], rv)
		}
		enc.stack = enc.stack[:len(enc.stack)-1]
	}
	return out, nil
}

// mapValue converts a column value for ToMap: times are formatted,
// pointers to basic values dereferenced, bytes read as text.
func mapValue(v any, layout string) any {
	switch x := v.(type) {
	case time.Time:
		return mapTime(x, layout)
	case *time.Time:
		if x == nil {
			return nil
		}
		return mapTime(*x, layout)
	case Date:
		return mapTime(x.Time, layout)
	case *Date:
		if x == nil {
			return nil
		}
		return mapTime(x.Time, layout)
	case []byte:
		if x == nil {
			return nil
		}
		if utf8.Valid(x) {
			return string(x)
		}
		return x
	case *string:
		if x == nil {
			return nil
		}
		return *x
	case *int64:
		if x == nil {
			return nil
		}
		return *x
	case *int:
		if x == nil {
			return nil
		}
		return *x
	case *float64:
		if x == nil {
			return nil
		}
		return *x
	case *bool:
		if x == nil {
			return nil
		}
		return *x
	}
	return v
}

func mapTime(t time.Time, layout string) any {
	if t.IsZero() {
		return nil
	}
	if layout == "" {
		return t.UTC().Format(jsonTimeLayout)
	}
	return t.Format(layout)
}

// mapValue returns the relation's value for p in ToMap form.
func (r *Relation[P, R]) mapValue(enc *mapEnc, p P) (any, error) {
	if r.Kind.one() {
		v := *r.One(p)
		if isNil(v) {
			return nil, nil
		}
		if mo, ok := any(v).(*Morph); ok {
			if mo.Model == nil {
				return nil, nil
			}
			mm, ok := morphModelOf(mo.Type)
			if !ok {
				return nil, &UnknownMorphTypeError{Type: mo.Type}
			}
			return mm.mapValue(enc, mo.Model)
		}
		return modelMap(enc, r.rm, v)
	}
	ms := *r.Many(p)
	out := make([]*omap.Map[string, any], len(ms))
	for i := range ms {
		om, err := modelMap(enc, r.rm, ms[i])
		if err != nil {
			return nil, err
		}
		out[i] = om
	}
	return out, nil
}
