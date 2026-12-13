package strata

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
)

// This file is the strata side of queued model references (the source
// framework's QueueableEntity and QueueableCollection): what a job stores
// for a model, and how the worker loads it again. The queue package
// reaches it through QueueModels, installed by the application, so that
// queue does not import strata.

// QueueableClass returns the class name stored for model type T in queued
// payloads: its package and type name ("models.User"), the name the model
// events use.
func QueueableClass[T any]() string { return className[T]() }

func className[T any]() string {
	return strings.TrimPrefix(fmt.Sprintf("%T", *new(T)), "*")
}

// QueueableID returns the identifier stored for m (the source framework's
// getQueueableId): its primary key.
func QueueableID[T any](m T) any { return Key(m) }

// QueueableIDMany returns the identifiers of models, in order (the source
// framework's getQueueableIds): each model's QueueableID.
func QueueableIDMany[T any](models []T) []any {
	ids := make([]any, len(models))
	for i := range models {
		ids[i] = QueueableID(models[i])
	}
	return ids
}

// QueueableRelations returns the relations loaded on m, nested ones as
// dotted paths ("posts", "posts.comments"): the relations a queued
// reference loads again (the source framework's getQueueableRelations).
// Morph-to relations are listed without nesting.
func QueueableRelations[T any](m T) []string {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil
	}
	return meta.queueRelations(m)
}

// QueueableRelationsAll returns the relations loaded on every one of
// models (the source framework's collection getQueueableRelations: only
// the relations common to all, so none is loaded on a model that lacks
// it).
func QueueableRelationsAll[T any](models []T) []string {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil
	}
	return meta.queueRelationsAll(models)
}

func (meta *Meta[T]) queueRelations(m T) []string {
	var out []string
	for _, rel := range meta.Relations {
		if !rel.isLoaded(m) {
			continue
		}
		name := rel.RelationName()
		out = appendUnique(out, name)
		for _, sub := range rel.queueRelations(m) {
			out = appendUnique(out, name+"."+sub)
		}
	}
	return out
}

func (meta *Meta[T]) queueRelationsAll(models []T) []string {
	if len(models) == 0 {
		return []string{}
	}
	common := meta.queueRelations(models[0])
	for i := 1; i < len(models) && len(common) > 0; i++ {
		rels := meta.queueRelations(models[i])
		common = slices.DeleteFunc(common, func(r string) bool { return !slices.Contains(rels, r) })
	}
	if common == nil {
		common = []string{}
	}
	return common
}

// queueRelations returns the relations loaded on the models of r in p,
// for nested queueable relations.
func (r *Relation[P, R]) queueRelations(p P) []string {
	meta, err := MetaOf[R]()
	if err != nil || r.Resolve() != nil {
		return nil
	}
	if r.Kind.one() {
		v := *r.One(p)
		if isNil(v) {
			return nil
		}
		return meta.queueRelations(v)
	}
	return meta.queueRelationsAll(*r.Many(p))
}

func appendUnique(s []string, v string) []string {
	if slices.Contains(s, v) {
		return s
	}
	return append(s, v)
}

// queueConnection is the connection name stored for models of meta: its
// own connection, else the default one.
func (meta *Meta[T]) queueConnection() string {
	if meta.Connection != "" {
		return meta.Connection
	}
	if m := database.Default(); m != nil {
		return m.DefaultConnection()
	}
	return ""
}

// QueueModels returns the model store of queued model references; the
// application installs it with queue.SetModels. Its methods take the
// registry key of a model type T (a typed nil T) and work with T and
// []T values.
func QueueModels() ModelStore { return ModelStore{} }

// ModelStore identifies and loads models for queued references, without
// knowing their type at compile time.
type ModelStore struct{}

// queueable is implemented by every *Meta[T].
type queueable interface {
	qIdentify(model any) (class string, id any, relations []string, connection string, err error)
	qIdentifyAll(models any) (class string, ids []any, relations []string, connection string, err error)
	qLoad(ctx context.Context, id any, relations []string, connection string) (any, bool, error)
	qLoadAll(ctx context.Context, ids []any, relations []string, connection string) (any, error)
	qKey(model any) (key any, ok bool)
}

// ErrNotModel is returned for a type that is not a registered model.
var ErrNotModel = errors.New("strata: not a registered model")

func queueableFor(key any) (queueable, error) {
	metasMu.RLock()
	m, ok := metas[key]
	metasMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %T; mark it //golara:model and run \"golara gen models\"", ErrNotModel, key)
	}
	return m.(queueable), nil
}

// SameModel reports whether a and b are models of the same registered
// type that are the same row: Is for values held as interfaces, when the
// model type is not known at compile time. Two pointers to separately
// loaded copies of one row are the same model; values that are not
// registered models, nil models and models without a key never are. It
// looks the model type up among the registered ones on every call, so
// prefer Is where the type is known.
func SameModel(a, b any) bool {
	if a == nil || b == nil {
		return false
	}
	metasMu.RLock()
	defer metasMu.RUnlock()
	for _, m := range metas {
		ka, ok := m.(queueable).qKey(a)
		if !ok {
			continue
		}
		kb, ok := m.(queueable).qKey(b)
		return ok && !isZeroKey(ka) && equivalent(normalizeKey(ka), normalizeKey(kb))
	}
	return false
}

// qKey returns the key of model when it is a non-nil T.
func (meta *Meta[T]) qKey(model any) (any, bool) {
	m, ok := model.(T)
	if !ok || isNil(m) {
		return nil, false
	}
	return meta.key(m), true
}

// Identify returns what a queued reference stores for model, a T.
func (ModelStore) Identify(key, model any) (class string, id any, relations []string, connection string, err error) {
	q, err := queueableFor(key)
	if err != nil {
		return "", nil, nil, "", err
	}
	return q.qIdentify(model)
}

// IdentifyAll returns what a queued reference stores for models, a []T.
func (ModelStore) IdentifyAll(key, models any) (class string, ids []any, relations []string, connection string, err error) {
	q, err := queueableFor(key)
	if err != nil {
		return "", nil, nil, "", err
	}
	return q.qIdentifyAll(models)
}

// Load loads the model with key id and its relations, as a T; found is
// false when the row is gone. Global scopes do not apply, as in the
// source framework's newQueryForRestoration, and the write connection is
// used.
func (ModelStore) Load(ctx context.Context, key, id any, relations []string, connection string) (model any, found bool, err error) {
	q, err := queueableFor(key)
	if err != nil {
		return nil, false, err
	}
	return q.qLoad(ctx, id, relations, connection)
}

// LoadAll loads the models with keys ids and their relations, as a []T in
// the order of ids; the rows that are gone are left out.
func (ModelStore) LoadAll(ctx context.Context, key any, ids []any, relations []string, connection string) (any, error) {
	q, err := queueableFor(key)
	if err != nil {
		return nil, err
	}
	return q.qLoadAll(ctx, ids, relations, connection)
}

func (meta *Meta[T]) qIdentify(model any) (string, any, []string, string, error) {
	m, ok := model.(T)
	if !ok || isNil(m) {
		return "", nil, nil, "", fmt.Errorf("strata: queueable model of %s is %T", meta.Name, model)
	}
	rels := meta.queueRelations(m)
	if rels == nil {
		rels = []string{}
	}
	return className[T](), meta.key(m), rels, meta.queueConnection(), nil
}

func (meta *Meta[T]) qIdentifyAll(models any) (string, []any, []string, string, error) {
	ms, ok := models.([]T)
	if !ok {
		return "", nil, nil, "", fmt.Errorf("strata: queueable models of %s are %T", meta.Name, models)
	}
	ids := make([]any, len(ms))
	for i := range ms {
		ids[i] = meta.key(ms[i])
	}
	return className[T](), ids, meta.queueRelationsAll(ms), meta.queueConnection(), nil
}

func (meta *Meta[T]) restoreQuery(ctx context.Context, connection string) *Q[T] {
	var q *Q[T]
	if connection != "" && connection != meta.Connection {
		if m := database.ManagerFrom(ctx); m != nil {
			if conn, err := m.Connection(connection); err == nil {
				q = QueryOn[T](conn)
			}
		}
	}
	if q == nil {
		q = Query[T](ctx)
	}
	return q.WithoutGlobalScopes().UseWriteConnection()
}

func (meta *Meta[T]) qLoad(ctx context.Context, id any, relations []string, connection string) (any, bool, error) {
	q := meta.restoreQuery(ctx, connection).WhereKey(id)
	if len(relations) > 0 {
		q = q.With(relations)
	}
	m, found, err := q.First(ctx)
	if err != nil || !found {
		return nil, found, err
	}
	return m, true, nil
}

func (meta *Meta[T]) qLoadAll(ctx context.Context, ids []any, relations []string, connection string) (any, error) {
	if len(ids) == 0 {
		return []T{}, nil
	}
	ms, err := meta.restoreQuery(ctx, connection).WhereKey(ids).Get(ctx)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]int, len(ms))
	for i := range ms {
		byKey[fmt.Sprint(meta.key(ms[i]))] = i
	}
	out := make([]T, 0, len(ids))
	for _, id := range ids {
		if i, ok := byKey[fmt.Sprint(id)]; ok {
			out = append(out, ms[i])
		}
	}
	if len(relations) > 0 && len(out) > 0 {
		if err := LoadMissingMany(ctx, out, relations); err != nil {
			return nil, err
		}
	}
	return out, nil
}
