package tinker

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/katana/expr"
	"github.com/samehelhawary/golara-framework/support/omap"
)

// The model functions read Strata models by name, in their serialized
// form: hidden fields stay hidden and appended values are added.

func (s *session) modelFuncs() []funcDoc {
	return []funcDoc{
		{"models", s.fnModels, "models(): the names of the registered Strata models"},
		{"model_find", s.fnModelFind, "model_find(model, id): the model whose key is id, serialized, or null"},
		{"model_rows", s.fnModelRows, "model_rows(model, where?, limit?): the models matching where (a map), at most limit (100; 0 for all)"},
		{"model_count", s.fnModelCount, "model_count(model, where?): the number of models matching where"},
	}
}

// model looks the model named by the first argument up and returns a
// context for its queries: the application's database manager and the
// session's connection.
func (s *session) model(ctx context.Context, fn string, args []any) (strata.ModelInfo, context.Context, []any, error) {
	if len(args) == 0 {
		return strata.ModelInfo{}, nil, nil, argErr("%s takes a model name", fn)
	}
	name, ok := args[0].(string)
	if !ok || name == "" {
		return strata.ModelInfo{}, nil, nil, argErr("the model of %s must be a name, such as \"User\"", fn)
	}
	info, err := strata.ModelByName(name)
	if err != nil {
		if errors.Is(err, strata.ErrNotModel) {
			return strata.ModelInfo{}, nil, nil, errors.New("no model is named " + name + " (models() lists them)")
		}
		return strata.ModelInfo{}, nil, nil, err
	}
	m := s.app.DB()
	if m == nil {
		return strata.ModelInfo{}, nil, nil, errors.New("the application has no database")
	}
	ctx = database.WithManager(ctx, m)
	if s.conn != "" {
		ctx = database.WithConnection(ctx, s.conn)
	}
	return info, ctx, args[1:], nil
}

func (s *session) fnModels(_ context.Context, args []any) (any, error) {
	if len(args) != 0 {
		return nil, argErr("models takes no arguments")
	}
	names := strata.Models()
	out := make([]any, len(names))
	for i, n := range names {
		out[i] = n
	}
	return out, nil
}

func (s *session) fnModelFind(ctx context.Context, args []any) (any, error) {
	info, ctx, args, err := s.model(ctx, "model_find", args)
	if err != nil {
		return nil, err
	}
	if len(args) != 1 {
		return nil, argErr("model_find takes a model name and an id")
	}
	b, found, err := info.Find(ctx, args[0])
	if err != nil || !found {
		return nil, err
	}
	return decodeModel(b)
}

func (s *session) fnModelRows(ctx context.Context, args []any) (any, error) {
	info, ctx, args, err := s.model(ctx, "model_rows", args)
	if err != nil {
		return nil, err
	}
	if len(args) > 2 {
		return nil, argErr("model_rows takes a model name, a where map and a limit")
	}
	var conds map[string]any
	if len(args) > 0 {
		if conds, err = conditions(args[0]); err != nil {
			return nil, err
		}
	}
	limit := defaultLimit
	if len(args) > 1 {
		n, ok := expr.ToInt(args[1])
		if !ok || n < 0 {
			return nil, argErr("the limit must be a number of rows")
		}
		limit = n
	}
	b, err := info.Rows(ctx, conds, limit)
	if err != nil {
		return nil, err
	}
	var items []json.RawMessage
	if err := json.Unmarshal(b, &items); err != nil {
		return nil, err
	}
	out := make([]any, len(items))
	for i, it := range items {
		if out[i], err = decodeModel(it); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *session) fnModelCount(ctx context.Context, args []any) (any, error) {
	info, ctx, args, err := s.model(ctx, "model_count", args)
	if err != nil {
		return nil, err
	}
	if len(args) > 1 {
		return nil, argErr("model_count takes a model name and a where map")
	}
	var conds map[string]any
	if len(args) == 1 {
		if conds, err = conditions(args[0]); err != nil {
			return nil, err
		}
	}
	n, err := info.Count(ctx, conds)
	if err != nil {
		return nil, err
	}
	return int(n), nil
}

// decodeModel decodes the JSON of a model into a row, keeping its keys
// in order.
func decodeModel(b []byte) (any, error) {
	var m omap.Map[string, any]
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return row{cols: m.Keys(), vals: m.ToMap()}, nil
}
