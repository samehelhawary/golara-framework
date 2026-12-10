package strata

import "context"

// Push saves m and then, recursively, every model of the relations
// loaded into it (the source framework's push): one relations, many
// relations, pivot relations (the related models, not their pivot rows),
// through relations and MorphTo targets. It does not set foreign keys:
// like the source framework it saves each model as it is. Every model is
// saved at most once, so relations that loop back to a model already
// pushed (a parent loaded into its children) are safe.
func Push[T any](ctx context.Context, m *T) error {
	return pushModel(ctx, m, map[any]bool{})
}

// PushQuietly is Push without model events.
func PushQuietly[T any](ctx context.Context, m *T) error {
	return Push(WithoutEvents(ctx), m)
}

func pushModel[T any](ctx context.Context, m *T, seen map[any]bool) error {
	if m == nil || seen[m] {
		return nil
	}
	seen[m] = true
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	conn, err := meta.conn(ctx)
	if err != nil {
		return err
	}
	if err := meta.save(ctx, conn, m); err != nil {
		return err
	}
	for _, rel := range meta.Relations {
		if p, ok := rel.(pusher[T]); ok {
			if err := p.pushRelated(ctx, m, seen); err != nil {
				return err
			}
		}
	}
	return nil
}

// pusher pushes the models of a loaded relation (implemented by
// *Relation[P, R]).
type pusher[P any] interface {
	pushRelated(ctx context.Context, p *P, seen map[any]bool) error
}

// morphPusher pushes a MorphTo target (implemented by *morphOf[T]).
type morphPusher interface {
	push(ctx context.Context, m any, seen map[any]bool) error
}

func (m *morphOf[T]) push(ctx context.Context, model any, seen map[any]bool) error {
	t, ok := model.(*T)
	if !ok {
		return nil
	}
	return pushModel(ctx, t, seen)
}

func (r *Relation[P, R]) pushRelated(ctx context.Context, p *P, seen map[any]bool) error {
	if !r.isLoaded(p) {
		return nil
	}
	if r.Kind == MorphTo {
		mv := r.morphValue(p)
		if mv == nil || mv.Model == nil {
			return nil
		}
		mm, ok := morphModelOf(mv.Type)
		if !ok {
			return nil
		}
		if mp, ok := mm.(morphPusher); ok {
			return mp.push(ctx, mv.Model, seen)
		}
		return nil
	}
	if r.Kind.one() {
		return pushModel(ctx, *r.One(p), seen)
	}
	s := *r.Many(p)
	for i := range s {
		if err := pushModel(ctx, &s[i], seen); err != nil {
			return err
		}
	}
	return nil
}
