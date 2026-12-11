package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/ctxdata"
	"github.com/samehelhawary/golara-framework/queue/phpserial"
)

// ContextPayloadKey is the payload key holding the context data
// (ctxdata) of the dispatching code, as the source framework names it.
const ContextPayloadKey = "illuminate:log:context"

// ContextPayload is a payload hook (Manager.CreatePayloadUsing) that
// carries the ctxdata values of the dispatching ctx into the job, in the
// source framework's format: {"data": {key: serialized}, "hidden": {...}},
// each value in PHP's serialize() format, so PHP and Go workers read each
// other's context. Model references (ModelRef, ModelsRef, a
// ModelIdentifier) are stored as the source's ModelIdentifier object,
// without relations; other values as their JSON-like form. The
// Dehydrating callbacks of ctxdata run first; an empty context is null.
// The application installs it.
func ContextPayload(ctx context.Context, _, _ string, _ *Payload) ([]Field, error) {
	data, hidden := ctxdata.Export(ctx)
	if data == nil && hidden == nil {
		// The source framework writes null for an empty context.
		return []Field{{Key: ContextPayloadKey, Value: json.RawMessage("null")}}, nil
	}
	var b bytes.Buffer
	b.WriteString(`{"data":`)
	if err := writeContextValues(&b, data); err != nil {
		return nil, err
	}
	b.WriteString(`,"hidden":`)
	if err := writeContextValues(&b, hidden); err != nil {
		return nil, err
	}
	b.WriteByte('}')
	return []Field{{Key: ContextPayloadKey, Value: b.Bytes()}}, nil
}

func writeContextValues(b *bytes.Buffer, es []ctxdata.Entry) error {
	if len(es) == 0 {
		// PHP's json_encode writes an empty array as [].
		b.WriteString("[]")
		return nil
	}
	b.WriteByte('{')
	for i, e := range es {
		if i > 0 {
			b.WriteByte(',')
		}
		s, err := serializeContextValue(e.Value)
		if err != nil {
			return fmt.Errorf("queue: context value %q: %w", e.Key, err)
		}
		k, _ := json.Marshal(e.Key)
		v, _ := json.Marshal(s)
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return nil
}

// identifiable is a model reference in a context value.
type identifiable interface {
	Identifier() (ModelIdentifier, error)
}

func serializeContextValue(v any) (string, error) {
	var id ModelIdentifier
	switch x := v.(type) {
	case ModelIdentifier:
		id = x
	case identifiable:
		var err error
		if id, err = x.Identifier(); err != nil {
			return "", err
		}
	default:
		return phpserial.Marshal(v)
	}
	return phpserial.Marshal(identifierObject(id))
}

// identifierObject is id as the source framework's ModelIdentifier
// object, without relations (as the source dehydrates context values).
func identifierObject(id ModelIdentifier) *phpserial.Object {
	var conn, coll any
	if id.Connection != "" {
		conn = id.Connection
	}
	if id.CollectionClass != "" {
		coll = id.CollectionClass
	}
	return &phpserial.Object{
		Class: ModelIdentifierClass,
		Order: []string{"class", "id", "relations", "connection", "collectionClass"},
		Props: map[string]any{"class": id.Class, "id": id.ID, "relations": []any{}, "connection": conn, "collectionClass": coll},
	}
}

// ContextErrorHandler decides the value of a context entry that cannot be
// restored (the source framework's handleUnserializeExceptionsUsing): it
// returns the value to use, or an error that fails the job.
type ContextErrorHandler func(err error, key, value string, hidden bool) (any, error)

var contextErrors atomic.Pointer[ContextErrorHandler]

// HandleContextErrorsUsing installs fn for context values that cannot be
// restored; nil restores the default, which fails the job. It is
// process-wide: not for parallel tests.
func HandleContextErrorsUsing(fn ContextErrorHandler) {
	if fn == nil {
		contextErrors.Store(nil)
		return
	}
	contextErrors.Store(&fn)
}

// ErrContextValue is wrapped by the errors of context values that cannot
// be restored.
var ErrContextValue = errors.New("queue: invalid context value")

// restoreContext replaces the ctxdata of ctx with the context carried in
// the job's payload, then runs the Hydrated callbacks (the source
// framework hydrates the context when a job is processing). A payload
// without the key leaves ctx as it is: ContextPayload was not installed.
func (j *Job) restoreContext(ctx context.Context) (context.Context, error) {
	p := j.p()
	if p == nil {
		return ctx, nil
	}
	raw, ok := p.Get(ContextPayloadKey)
	if !ok {
		return ctx, nil
	}
	data, hidden, err := DecodeContext(raw)
	if err != nil {
		return ctx, err
	}
	return ctxdata.Import(ctx, data, hidden), nil
}

// DecodeContext decodes the context carried in a payload (the value of
// ContextPayloadKey). PHP values come back as Go values: arrays as []any
// or map[string]any, integers as int; a ModelIdentifier object as a
// ModelIdentifier, which ContextModel and ContextModels load. Any other
// object, or a value that does not decode, goes to the handler installed
// with HandleContextErrorsUsing, and is an error without one.
func DecodeContext(raw json.RawMessage) (data, hidden []ctxdata.Entry, err error) {
	if len(bytes.TrimSpace(raw)) == 0 || isNull(raw) {
		return nil, nil, nil
	}
	var w struct {
		Data   json.RawMessage `json:"data"`
		Hidden json.RawMessage `json:"hidden"`
	}
	if err := json.Unmarshal(raw, &w); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrContextValue, err)
	}
	if data, err = decodeContextValues(w.Data, false); err != nil {
		return nil, nil, err
	}
	if hidden, err = decodeContextValues(w.Hidden, true); err != nil {
		return nil, nil, err
	}
	return data, hidden, nil
}

func decodeContextValues(raw json.RawMessage, hidden bool) ([]ctxdata.Entry, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || isNull(raw) || bytes.Equal(raw, []byte("[]")) {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("%w: context values are not an object", ErrContextValue)
	}
	var out []ctxdata.Entry
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrContextValue, err)
		}
		key, _ := kt.(string)
		var s string
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%w: %q: %w", ErrContextValue, key, err)
		}
		v, err := unserializeContextValue(s)
		if err != nil {
			h := contextErrors.Load()
			if h == nil {
				return nil, fmt.Errorf("%w: %q: %w", ErrContextValue, key, err)
			}
			if v, err = (*h)(err, key, s, hidden); err != nil {
				return nil, err
			}
		}
		out = append(out, ctxdata.Entry{Key: key, Value: v})
	}
	return out, nil
}

func unserializeContextValue(s string) (any, error) {
	v, err := phpserial.Unmarshal(s)
	if err != nil {
		return nil, err
	}
	if o, ok := v.(*phpserial.Object); ok {
		if o.Class != ModelIdentifierClass {
			return nil, fmt.Errorf("value is an object of class %s, which Go cannot restore", o.Class)
		}
		return identifierFromObject(o), nil
	}
	return toContextValue(phpserial.Native(v)), nil
}

// toContextValue turns int64 into int, as ctxdata values hold whole
// numbers, recursively.
func toContextValue(v any) any {
	switch x := v.(type) {
	case int64:
		return int(x)
	case []any:
		for i := range x {
			x[i] = toContextValue(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = toContextValue(x[k])
		}
	}
	return v
}

func identifierFromObject(o *phpserial.Object) ModelIdentifier {
	id := ModelIdentifier{}
	id.Class, _ = o.Props["class"].(string)
	id.Connection, _ = o.Props["connection"].(string)
	id.CollectionClass, _ = o.Props["collectionClass"].(string)
	switch v := o.Props["id"].(type) {
	case *phpserial.Array:
		ids := make([]any, len(v.Values))
		copy(ids, v.Values)
		id.ID = ids
	default:
		id.ID = v
	}
	if rels, ok := o.Props["relations"].(*phpserial.Array); ok {
		for _, r := range rels.Values {
			if s, ok := r.(string); ok {
				id.Relations = append(id.Relations, s)
			}
		}
	}
	return id
}

// ContextModel returns the model held under key in ctx's context data: a
// ModelRef[T] put there by the dispatching code, or the ModelIdentifier a
// job's context restored, loaded now. It returns nil when the key holds
// no model or the model is gone, as the source framework restores a
// deleted model as null.
func ContextModel[T any](ctx context.Context, key string) (T, error) {
	var zero T
	v, ok := ctxdata.Get(ctx, key)
	if !ok {
		return zero, nil
	}
	var ref ModelRef[T]
	switch x := v.(type) {
	case ModelRef[T]:
		ref = x
	case ModelIdentifier:
		if x.IsCollection() {
			return zero, fmt.Errorf("queue: context %q holds a list of models", key)
		}
		ref = ModelRef[T]{id: x, state: &refState[T]{}}
	default:
		return zero, nil
	}
	m, err := ref.Get(ctx)
	if errors.Is(err, ErrModelMissing) {
		return zero, nil
	}
	return m, err
}

// ContextModels returns the models held under key in ctx's context data,
// like ContextModel for a list: the models that are gone are left out.
func ContextModels[T any](ctx context.Context, key string) ([]T, error) {
	v, ok := ctxdata.Get(ctx, key)
	if !ok {
		return nil, nil
	}
	switch x := v.(type) {
	case ModelsRef[T]:
		return x.Get(ctx)
	case ModelIdentifier:
		ids, ok := x.ID.([]any)
		if !ok {
			ids = []any{x.ID}
		}
		x.ID = ids
		return ModelsRef[T]{id: x, state: &refsState[T]{}}.Get(ctx)
	}
	return nil, nil
}
