package strata

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// This file is the morph map: the aliases polymorphic relations store in
// their type columns (the source framework's Relation::morphMap). Go has
// no class names to store, so the map is always enforced, as the
// source's Relation::enforceMorphMap: every model used in a polymorphic
// relation needs an alias.
//
//	func init() {
//		strata.MorphAlias[Post]("post")
//		strata.MorphAlias[Video]("video")
//	}

// morphModel is the type-erased view of a model type with a morph alias:
// what MorphTo needs to load, match and touch models of a type it only
// knows by alias.
type morphModel interface {
	// modelName returns the model's Go name, for errors.
	modelName() string
	// intKeys reports whether the owner key column holds integers, so
	// ids stored as text match ("1" and 1).
	intKeys(ownerKey string) bool
	// load returns the models whose ownerKey ("" for the primary key) is
	// one of keys, by normalized key, as *T values.
	load(ctx context.Context, conn *database.Connection, ownerKey string, keys []any, spec morphTypeLoad) (map[any]any, error)
	// keyOf returns the ownerKey value of m, a *T.
	keyOf(m any, ownerKey string) (any, error)
	// loadMissing loads nested relations into models (*T values) where
	// they are missing.
	loadMissing(ctx context.Context, conn *database.Connection, models []any, nested []any, without []string) error
	// touch updates the update timestamp of the row whose ownerKey is
	// key, then fires saved on model (a *T, or nil when not loaded) and
	// touches its owners.
	touch(ctx context.Context, conn *database.Connection, ownerKey string, key, model any, seen map[touchKey]bool) error
	// hasQuery returns the subquery of a HasMorph check for this type
	// (relation_exists.go).
	hasQuery(conn *database.Connection, from, foreignKey, ownerKey string, s hasSpec) (*query.Builder, error)
	// ownerKeys returns the ownerKey values of the models in v; ok is
	// false when v holds no model of this type.
	ownerKeys(v any, ownerKey string) (keys []any, ok bool, err error)
	// loadAggregate loads aggregates of relations into models (*T
	// values), as LoadCountMany (relation_aggregate.go).
	loadAggregate(ctx context.Context, models []any, items []any, column any, fn string) error
	// appendJSON and mapValue serialize a model (a *T) of this type
	// (serialize.go).
	appendJSON(e *jsonEnc, m any) error
	mapValue(enc *mapEnc, m any) (any, error)
}

// morphTypeLoad is what a MorphTo eager load applies to the query of one
// type: the nested loads shared by every type, the type's own (from
// MorphWith), its constraint (from MorphConstrain) and its relation
// counts (from MorphWithCount).
type morphTypeLoad struct {
	nested    []any
	without   []string
	columns   []any
	constrain any
	counts    []any
}

var (
	morphMu      sync.RWMutex
	morphByAlias = map[string]morphModel{}
	morphByType  = map[any]string{}
)

// MorphAlias registers alias as the value polymorphic relations store in
// their type column for models of type T (the source framework's
// Relation::morphMap([alias => T::class]), always enforced). Call it at
// boot, before the relations are used. Registering the same alias for T
// again does nothing; giving T a second alias, or an alias to a second
// type, panics: stored type values must keep meaning one model.
func MorphAlias[T any](alias string) {
	if alias == "" {
		panic(fmt.Sprintf("strata: empty morph alias for %T", *new(T)))
	}
	key := metaKey[T]()
	morphMu.Lock()
	defer morphMu.Unlock()
	if cur, ok := morphByType[key]; ok {
		if cur == alias {
			return
		}
		panic(fmt.Sprintf("strata: %T already has the morph alias %q, cannot also be %q", *new(T), cur, alias))
	}
	if other, ok := morphByAlias[alias]; ok {
		panic(fmt.Sprintf("strata: morph alias %q is already used by %s", alias, other.modelName()))
	}
	morphByType[key] = alias
	morphByAlias[alias] = &morphOf[T]{name: alias}
}

// MorphAliasOf returns the morph alias of T (the source's getMorphClass).
// A model with no alias is a *ClassMorphViolationError.
func MorphAliasOf[T any]() (string, error) {
	morphMu.RLock()
	alias, ok := morphByType[metaKey[T]()]
	morphMu.RUnlock()
	if ok {
		return alias, nil
	}
	name := fmt.Sprintf("%T", *new(T))
	if meta, err := MetaOf[T](); err == nil {
		name = meta.Name
	}
	return "", &ClassMorphViolationError{Model: name}
}

// MorphedModel returns the name of the model registered for alias (the
// source's Relation::getMorphedModel); ok is false for an unknown alias.
func MorphedModel(alias string) (name string, ok bool) {
	m, ok := morphModelOf(alias)
	if !ok {
		return "", false
	}
	return m.modelName(), true
}

// MorphAliases returns the registered aliases, sorted.
func MorphAliases() []string {
	morphMu.RLock()
	defer morphMu.RUnlock()
	out := make([]string, 0, len(morphByAlias))
	for a := range morphByAlias {
		out = append(out, a)
	}
	slices.Sort(out)
	return out
}

func morphModelOf(alias string) (morphModel, bool) {
	morphMu.RLock()
	defer morphMu.RUnlock()
	m, ok := morphByAlias[alias]
	return m, ok
}

// ClassMorphViolationError is returned when a model with no morph alias
// is used in a polymorphic relation (the source framework's
// ClassMorphViolationException).
type ClassMorphViolationError struct {
	// Model is the model name.
	Model string
}

func (e *ClassMorphViolationError) Error() string {
	return "No morph map defined for model [" + e.Model + "]."
}

// UnknownMorphTypeError is returned when a type column holds an alias no
// model is registered for (the source fails to resolve the class).
type UnknownMorphTypeError struct {
	// Type is the stored type value.
	Type string
}

func (e *UnknownMorphTypeError) Error() string {
	return "strata: no model is registered for the morph type \"" + e.Type + "\"; register it with strata.MorphAlias"
}

// morphOf is the morphModel of model type T.
type morphOf[T any] struct {
	name string
}

func (m *morphOf[T]) modelName() string {
	if meta, err := MetaOf[T](); err == nil {
		return meta.Name
	}
	return fmt.Sprintf("%T", *new(T))
}

// ownerColumn returns the Meta of T and the index of the owner key.
func (m *morphOf[T]) ownerColumn(ownerKey string) (*Meta[T], int, string, error) {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil, 0, "", err
	}
	if ownerKey == "" {
		ownerKey = meta.PrimaryKey
	}
	i, ok := meta.column(ownerKey)
	if !ok {
		return nil, 0, "", fmt.Errorf("strata: %s has no column %q", meta.Name, ownerKey)
	}
	return meta, i, ownerKey, nil
}

func (m *morphOf[T]) intKeys(ownerKey string) bool {
	meta, err := MetaOf[T]()
	if err != nil {
		return false
	}
	return (ownerKey == "" || ownerKey == meta.PrimaryKey) && meta.KeyType == "int"
}

func (m *morphOf[T]) query(ctx context.Context, conn *database.Connection, meta *Meta[T]) *Q[T] {
	// The related query runs on the parent's connection unless the model
	// names its own, as the source's createModelByType.
	if meta.Connection != "" || conn == nil {
		return Query[T](ctx)
	}
	return newQ(meta, conn)
}

func (m *morphOf[T]) load(ctx context.Context, conn *database.Connection, ownerKey string, keys []any, spec morphTypeLoad) (map[any]any, error) {
	meta, col, ownerKey, err := m.ownerColumn(ownerKey)
	if err != nil {
		return nil, err
	}
	q := m.query(ctx, conn, meta)
	if len(spec.nested) > 0 {
		q.With(spec.nested...)
	}
	if len(spec.without) > 0 {
		q.Without(spec.without...)
	}
	if len(spec.columns) > 0 {
		q.Select(spec.columns...)
	}
	q.WhereIn(meta.qualify(ownerKey), keys)
	if len(spec.counts) > 0 {
		q.WithCount(spec.counts...)
	}
	if spec.constrain != nil {
		fn, ok := spec.constrain.(func(*Q[T]))
		if !ok {
			return nil, fmt.Errorf("strata: the morph constraint for %q is a %T, not a func(*strata.Q[%s])", m.name, spec.constrain, meta.Name)
		}
		fn(q)
	}
	results, err := q.Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[any]any, len(results))
	for i := range results {
		// The last model of a key wins, as the source's dictionary.
		if k, _, ok := matchKey(meta.Value(&results[i], col)); ok {
			out[k] = &results[i]
		}
	}
	return out, nil
}

func (m *morphOf[T]) keyOf(model any, ownerKey string) (any, error) {
	t, ok := model.(*T)
	if !ok || t == nil {
		return nil, fmt.Errorf("strata: morph model is a %T, not a *%s", model, m.modelName())
	}
	meta, col, _, err := m.ownerColumn(ownerKey)
	if err != nil {
		return nil, err
	}
	return meta.Value(t, col), nil
}

func (m *morphOf[T]) loadMissing(ctx context.Context, conn *database.Connection, models []any, nested []any, without []string) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	ptrs := make([]*T, 0, len(models))
	for _, x := range models {
		if t, ok := x.(*T); ok && t != nil {
			ptrs = append(ptrs, t)
		}
	}
	if len(ptrs) == 0 {
		return nil
	}
	nodes, err := parseEager(meta, nested, without)
	if err != nil {
		return err
	}
	if meta.Connection != "" || conn == nil {
		if conn, err = meta.conn(ctx); err != nil {
			return err
		}
	}
	for _, n := range nodes {
		if err := n.rel.loadMissing(ctx, conn, ptrs, n); err != nil {
			return err
		}
	}
	return nil
}

func (m *morphOf[T]) touch(ctx context.Context, conn *database.Connection, ownerKey string, key, model any, seen map[touchKey]bool) error {
	meta, _, ownerKey, err := m.ownerColumn(ownerKey)
	if err != nil {
		return err
	}
	if isIgnoringTouch(ctx, meta) {
		return nil
	}
	if meta.Connection != "" || conn == nil {
		if conn, err = meta.conn(ctx); err != nil {
			return err
		}
	}
	if _, err := query.Table(conn, meta.Table).Where(meta.qualify(ownerKey), "=", key).
		Update(ctx, map[string]any{meta.UpdatedAt: FreshTimestamp(ctx)}); err != nil {
		return err
	}
	t, ok := model.(*T)
	if !ok || t == nil {
		return nil
	}
	if err := fire(ctx, Saved, t); err != nil {
		return err
	}
	return meta.touchOwners(ctx, t, seen)
}
