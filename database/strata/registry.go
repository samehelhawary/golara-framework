package strata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// This file is the registry by name: the registered model types seen
// without their Go types, for tools that only have a model's name, such
// as the interactive console. It does not use reflection: every *Meta[T]
// implements erasedModel, so the type-erased calls run the generic query
// and serialization code of T.

// ErrAmbiguousModel is returned by ModelByName when several registered
// model types answer to the name.
var ErrAmbiguousModel = errors.New("strata: ambiguous model name")

// erasedModel is implemented by every *Meta[T]. It is kept to two small
// methods: they are compiled for every model type.
type erasedModel interface {
	// erasedNames returns the model name and the table.
	erasedNames() (name, table string)
	// erasedRead runs a read of the model (see readOp): a key lookup, a
	// list of rows or a count.
	erasedRead(ctx context.Context, op readOp, key any, where map[string]any, limit int) (json.RawMessage, int64, bool, error)
}

// readOp is the kind of read erasedRead runs.
type readOp uint8

const (
	readFind readOp = iota
	readRows
	readCount
)

func (meta *Meta[T]) erasedNames() (string, string) { return meta.Name, meta.Table }

func (meta *Meta[T]) erasedRead(ctx context.Context, op readOp, key any, where map[string]any, limit int) (json.RawMessage, int64, bool, error) {
	q := Query[T](ctx)
	if len(where) > 0 {
		q = q.Where(where)
	}
	switch op {
	case readFind:
		m, ok, err := q.Find(ctx, key)
		if err != nil || !ok {
			return nil, 0, false, err
		}
		b, err := MarshalJSON(m)
		return b, 0, err == nil, err
	case readCount:
		n, err := q.Count(ctx)
		return nil, n, false, err
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	ms, err := q.Get(ctx)
	if err != nil {
		return nil, 0, false, err
	}
	b, err := MarshalJSONMany(ms)
	return b, 0, false, err
}

// ModelInfo is a registered model type known by name (ModelByName): its
// name and table, and reads that return the models in their serialized
// form, the JSON of MarshalJSON. Hidden keys stay hidden, and casts,
// date formats and appended values apply, as when the application
// serializes the models itself. The reads build a normal query of the
// model, so global scopes apply and soft-deleted rows are left out, and
// they run on the model's connection (its Meta.Connection, else the
// connection named in ctx, else the default) of the manager in ctx.
//
// The zero ModelInfo is not a model: its reads return ErrNotModel.
type ModelInfo struct {
	name, table, alias string
	m                  erasedModel
}

// Name returns the model name (Meta.Name, the Go type name).
func (i ModelInfo) Name() string { return i.name }

// Table returns the model's table.
func (i ModelInfo) Table() string { return i.table }

// MorphAlias returns the model's morph alias (MorphAlias), or "" when it
// has none.
func (i ModelInfo) MorphAlias() string { return i.alias }

// Find returns the JSON of the model whose primary key is key; found is
// false when there is none.
func (i ModelInfo) Find(ctx context.Context, key any) (model json.RawMessage, found bool, err error) {
	if i.m == nil {
		return nil, false, ErrNotModel
	}
	b, _, ok, err := i.m.erasedRead(ctx, readFind, key, nil, 0)
	return b, ok, err
}

// Rows returns a JSON array of the models whose columns equal the values
// of where (no conditions when where is empty), at most limit of them (no
// limit when limit is 0 or less), in the database's order.
func (i ModelInfo) Rows(ctx context.Context, where map[string]any, limit int) (json.RawMessage, error) {
	if i.m == nil {
		return nil, ErrNotModel
	}
	b, _, _, err := i.m.erasedRead(ctx, readRows, nil, where, limit)
	return b, err
}

// Count returns the number of models whose columns equal the values of
// where (all of them when where is empty).
func (i ModelInfo) Count(ctx context.Context, where map[string]any) (int64, error) {
	if i.m == nil {
		return 0, ErrNotModel
	}
	_, n, _, err := i.m.erasedRead(ctx, readCount, nil, where, 0)
	return n, err
}

// registered returns a ModelInfo for every registered model type.
func registered() []ModelInfo {
	metasMu.RLock()
	out := make([]ModelInfo, 0, len(metas))
	keys := make([]any, 0, len(metas))
	for k, m := range metas {
		e, ok := m.(erasedModel)
		if !ok {
			continue
		}
		name, table := e.erasedNames()
		out = append(out, ModelInfo{name: name, table: table, m: e})
		keys = append(keys, k)
	}
	metasMu.RUnlock()
	morphMu.RLock()
	for i, k := range keys {
		out[i].alias = morphByType[k]
	}
	morphMu.RUnlock()
	return out
}

// Models returns the names of the registered model types (Meta.Name),
// sorted, each name once.
func Models() []string {
	infos := registered()
	out := make([]string, 0, len(infos))
	for _, i := range infos {
		out = append(out, i.name)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// ModelByName returns the registered model type named name: its model
// name (Meta.Name) or its morph alias, compared exactly, else ignoring
// case. A name no model answers to is an ErrNotModel error; a name
// several model types answer to (two types with the same Meta.Name, or a
// name that is one type's name and another's alias) is an
// ErrAmbiguousModel error naming them, rather than a guess.
func ModelByName(name string) (ModelInfo, error) {
	infos := registered()
	for _, eq := range []func(a, b string) bool{
		func(a, b string) bool { return a == b },
		strings.EqualFold,
	} {
		var found []ModelInfo
		for _, i := range infos {
			if eq(i.name, name) || (i.alias != "" && eq(i.alias, name)) {
				found = append(found, i)
			}
		}
		switch len(found) {
		case 0:
			continue
		case 1:
			return found[0], nil
		}
		desc := make([]string, len(found))
		for j, i := range found {
			desc[j] = i.name + " (table " + i.table + ")"
		}
		slices.Sort(desc)
		return ModelInfo{}, fmt.Errorf("%w: %q is %d model types: %s", ErrAmbiguousModel, name, len(found), strings.Join(desc, ", "))
	}
	return ModelInfo{}, fmt.Errorf("%w: %q", ErrNotModel, name)
}
