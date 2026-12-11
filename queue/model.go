package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
)

// ModelIdentifierClass is the PHP class of a model identifier, written
// when a reference is carried in a PHP-serialized context value.
const ModelIdentifierClass = `Illuminate\Contracts\Database\ModelIdentifier`

// ModelIdentifier is what a job stores for a model or a list of models
// (the source framework's ModelIdentifier): the model's class, its key or
// keys, the relations loaded on it and its connection.
type ModelIdentifier struct {
	Class string
	// ID is the model's key, or a []any of keys for a list of models.
	ID              any
	Relations       []string
	Connection      string // "" is null
	CollectionClass string // "" is null
}

// IsCollection reports whether the identifier is for a list of models.
func (id ModelIdentifier) IsCollection() bool {
	_, ok := id.ID.([]any)
	return ok
}

type wireIdentifier struct {
	Class           string          `json:"class"`
	ID              json.RawMessage `json:"id"`
	Relations       []string        `json:"relations"`
	Connection      *string         `json:"connection"`
	CollectionClass *string         `json:"collectionClass"`
}

// MarshalJSON writes the identifier with the source framework's
// property names.
func (id ModelIdentifier) MarshalJSON() ([]byte, error) {
	raw, err := json.Marshal(id.ID)
	if err != nil {
		return nil, err
	}
	w := wireIdentifier{Class: id.Class, ID: raw, Relations: id.Relations}
	if w.Relations == nil {
		w.Relations = []string{}
	}
	if id.Connection != "" {
		w.Connection = &id.Connection
	}
	if id.CollectionClass != "" {
		w.CollectionClass = &id.CollectionClass
	}
	return json.Marshal(w)
}

// UnmarshalJSON reads an identifier; whole-number keys become int64.
func (id *ModelIdentifier) UnmarshalJSON(b []byte) error {
	var w wireIdentifier
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*id = ModelIdentifier{Class: w.Class, Relations: w.Relations}
	if w.Connection != nil {
		id.Connection = *w.Connection
	}
	if w.CollectionClass != nil {
		id.CollectionClass = *w.CollectionClass
	}
	if len(w.ID) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(w.ID))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return err
	}
	id.ID = normalizeKey(v)
	return nil
}

// normalizeKey turns JSON numbers into int64 (or float64) and lists of
// keys into []any of them.
func normalizeKey(v any) any {
	switch x := v.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n
		}
		f, _ := x.Float64()
		return f
	case []any:
		for i := range x {
			x[i] = normalizeKey(x[i])
		}
		return x
	}
	return v
}

// ModelStore identifies and loads models for references; strata provides
// it (strata.QueueModels) and the application installs it with UseModels.
// key is the registry key of the model type T (a model pointer such as
// *Post), any((*T)(nil)); a model is a T and a list of models a []T.
type ModelStore interface {
	Identify(key, model any) (class string, id any, relations []string, connection string, err error)
	IdentifyAll(key, models any) (class string, ids []any, relations []string, connection string, err error)
	Load(ctx context.Context, key, id any, relations []string, connection string) (model any, found bool, err error)
	LoadAll(ctx context.Context, key any, ids []any, relations []string, connection string) (models any, err error)
}

var modelStore atomic.Pointer[ModelStore]

// modelKey is the registry key of the model type T: a typed nil *T.
func modelKey[T any]() any { return (*T)(nil) }

// UseModels installs the model store of model references; nil removes
// it. It is process-wide: not for parallel tests.
func UseModels(s ModelStore) {
	if s == nil {
		modelStore.Store(nil)
		return
	}
	modelStore.Store(&s)
}

// ErrNoModelStore is returned when a model reference is used without a
// model store (UseModels).
var ErrNoModelStore = errors.New("queue: no model store installed (queue.UseModels)")

func models() (ModelStore, error) {
	if s := modelStore.Load(); s != nil {
		return *s, nil
	}
	return nil, ErrNoModelStore
}

// ModelRef is a job field holding a model by reference (the source
// framework's SerializesModels for one model): its payload stores the
// model's identifier, and the worker loads the model again. Get returns
// the model; a job that implements ModelLoader loads its references
// before it runs, so a deleted model fails (or, with
// DeleteWhenMissingModels, silently deletes) the job before Handle.
type ModelRef[T any] struct {
	id    ModelIdentifier
	state *refState[T]
}

type refState[T any] struct {
	mu     sync.Mutex
	model  T
	loaded bool
}

// Model returns a reference to m, a model of a registered strata type
// (a *Post).
func Model[T any](m T) ModelRef[T] {
	return ModelRef[T]{state: &refState[T]{model: m, loaded: true}}
}

// Identifier returns the model's identifier: the stored one for a
// decoded reference, else the model's current one.
func (r ModelRef[T]) Identifier() (ModelIdentifier, error) {
	if r.state == nil || !r.state.loaded || any(r.state.model) == any(*new(T)) {
		return r.id, nil
	}
	s, err := models()
	if err != nil {
		return ModelIdentifier{}, err
	}
	class, id, rels, conn, err := s.Identify(modelKey[T](), r.state.model)
	if err != nil {
		return ModelIdentifier{}, err
	}
	return ModelIdentifier{Class: class, ID: id, Relations: rels, Connection: conn}, nil
}

// Get returns the model, loading it once with the relations it had when
// it was queued; the error wraps ErrModelMissing when the row is gone.
func (r ModelRef[T]) Get(ctx context.Context) (T, error) {
	var zero T
	if r.state == nil {
		return zero, fmt.Errorf("queue: empty model reference")
	}
	r.state.mu.Lock()
	defer r.state.mu.Unlock()
	if r.state.loaded {
		return r.state.model, nil
	}
	s, err := models()
	if err != nil {
		return zero, err
	}
	v, found, err := s.Load(ctx, modelKey[T](), r.id.ID, r.id.Relations, r.id.Connection)
	if err != nil {
		return zero, err
	}
	if !found {
		return zero, fmt.Errorf("%w: no query results for model [%s] %v", ErrModelMissing, r.id.Class, r.id.ID)
	}
	m, ok := v.(T)
	if !ok {
		return zero, fmt.Errorf("queue: model store returned %T for %s", v, r.id.Class)
	}
	r.state.model, r.state.loaded = m, true
	return m, nil
}

func (r ModelRef[T]) load(ctx context.Context) error {
	_, err := r.Get(ctx)
	return err
}

// MarshalJSON writes the model's identifier.
func (r ModelRef[T]) MarshalJSON() ([]byte, error) {
	id, err := r.Identifier()
	if err != nil {
		return nil, err
	}
	return id.MarshalJSON()
}

// UnmarshalJSON reads an identifier; the model is loaded by Get.
func (r *ModelRef[T]) UnmarshalJSON(b []byte) error {
	if err := r.id.UnmarshalJSON(b); err != nil {
		return err
	}
	r.state = &refState[T]{}
	return nil
}

// ModelsRef is a job field holding a list of models by reference (the
// source framework's SerializesModels for an Eloquent collection): the
// payload stores their keys and the relations loaded on all of them, and
// the worker loads them again in the same order, leaving out the ones
// that are gone.
type ModelsRef[T any] struct {
	id    ModelIdentifier
	state *refsState[T]
}

type refsState[T any] struct {
	mu     sync.Mutex
	models []T
	loaded bool
}

// Models returns a reference to ms, models of a registered strata type
// ([]*Post).
func Models[T any](ms []T) ModelsRef[T] {
	return ModelsRef[T]{state: &refsState[T]{models: ms, loaded: true}}
}

// Identifier returns the models' identifier.
func (r ModelsRef[T]) Identifier() (ModelIdentifier, error) {
	if r.state == nil || !r.state.loaded {
		return r.id, nil
	}
	s, err := models()
	if err != nil {
		return ModelIdentifier{}, err
	}
	ms := r.state.models
	if ms == nil {
		ms = []T{}
	}
	class, ids, rels, conn, err := s.IdentifyAll(modelKey[T](), ms)
	if err != nil {
		return ModelIdentifier{}, err
	}
	if ids == nil {
		ids = []any{}
	}
	return ModelIdentifier{Class: class, ID: ids, Relations: rels, Connection: conn}, nil
}

// Get returns the models, loading them once.
func (r ModelsRef[T]) Get(ctx context.Context) ([]T, error) {
	if r.state == nil {
		return nil, fmt.Errorf("queue: empty model reference")
	}
	r.state.mu.Lock()
	defer r.state.mu.Unlock()
	if r.state.loaded {
		return r.state.models, nil
	}
	ids, _ := r.id.ID.([]any)
	if len(ids) == 0 {
		r.state.models, r.state.loaded = []T{}, true
		return r.state.models, nil
	}
	s, err := models()
	if err != nil {
		return nil, err
	}
	v, err := s.LoadAll(ctx, modelKey[T](), ids, r.id.Relations, r.id.Connection)
	if err != nil {
		return nil, err
	}
	ms, ok := v.([]T)
	if !ok {
		return nil, fmt.Errorf("queue: model store returned %T for %s", v, r.id.Class)
	}
	r.state.models, r.state.loaded = ms, true
	return ms, nil
}

func (r ModelsRef[T]) load(ctx context.Context) error {
	_, err := r.Get(ctx)
	return err
}

// MarshalJSON writes the models' identifier.
func (r ModelsRef[T]) MarshalJSON() ([]byte, error) {
	id, err := r.Identifier()
	if err != nil {
		return nil, err
	}
	return id.MarshalJSON()
}

// UnmarshalJSON reads an identifier; the models are loaded by Get.
func (r *ModelsRef[T]) UnmarshalJSON(b []byte) error {
	if err := r.id.UnmarshalJSON(b); err != nil {
		return err
	}
	if _, ok := r.id.ID.([]any); !ok && r.id.ID != nil {
		r.id.ID = []any{r.id.ID}
	}
	r.state = &refsState[T]{}
	return nil
}

// Loader is a model reference: ModelRef and ModelsRef.
type Loader interface {
	load(ctx context.Context) error
}

// LoadModels loads refs, stopping at the first error. Jobs call it from
// their LoadModels method.
func LoadModels(ctx context.Context, refs ...Loader) error {
	for _, r := range refs {
		if err := r.load(ctx); err != nil {
			return err
		}
	}
	return nil
}

// ModelLoader is a job that loads its model references before it runs
// (the source framework restores models when it unserializes the job):
// the worker calls LoadModels before the middleware and Handle, and an
// error wrapping ErrModelMissing fails the job, or deletes it with
// DeleteWhenMissingModels. Implement it with queue.LoadModels:
//
//	func (j SendInvoice) LoadModels(ctx context.Context) error {
//		return queue.LoadModels(ctx, j.Order, j.Lines)
//	}
type ModelLoader interface {
	LoadModels(ctx context.Context) error
}
