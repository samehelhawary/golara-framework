package strata

import (
	"context"
	"strings"
	"sync"
	"unicode"
)

// inverseState caches the resolved inverse relation of a chaperoned
// relation, per *Relation (the descriptors are shared, immutable values).
type inverseState[P, R any] struct {
	once sync.Once
	err  error
	// set links child back to parent; nil when the relation has no
	// inverse.
	set func(child R, parent P)
}

var inverseStates sync.Map // *Relation[P, R] → *inverseState[P, R]

// inverse returns the function linking a related model back to its
// parent, or nil when the relation is not chaperoned. Explicit inverse
// names that do not name a BelongsTo or MorphTo relation of R back to P
// are a *RelationNotFoundError, as the source's chaperone().
func relInverse[P, R any](r *Relation[P, R]) (func(child R, parent P), error) {
	if !r.Chaperone && r.Inverse == "" {
		return nil, nil
	}
	switch r.Kind {
	case HasOne, HasMany, MorphOne, MorphMany:
	default:
		return nil, nil
	}
	v, _ := inverseStates.LoadOrStore(r, &inverseState[P, R]{})
	st := v.(*inverseState[P, R])
	st.once.Do(func() { st.set, st.err = relResolveInverse(r) })
	return st.set, st.err
}

// resolveInverse finds the inverse relation on R: the named one, or the
// first of the source's possible inverse relations that exists.
func relResolveInverse[P, R any](r *Relation[P, R]) (func(child R, parent P), error) {
	if err := r.Resolve(); err != nil {
		return nil, err
	}
	names := []string{r.Inverse}
	if r.Inverse == "" {
		names = relPossibleInverses(r)
	}
	for _, name := range names {
		if set := relInverseSetter(r, name); set != nil {
			return set, nil
		}
	}
	name := r.Inverse
	if name == "" {
		name = "null"
	}
	return nil, &RelationNotFoundError{Model: r.rm.Name, Relation: name}
}

// possibleInverses returns the source's getPossibleInverseRelations: the
// foreign key without the parent's key name, the parent's foreign key
// name likewise, the parent's name, "owner", and "parent" when R is P.
func relPossibleInverses[P, R any](r *Relation[P, R]) []string {
	fk := r.ForeignKey
	if r.Kind.morph() {
		fk = r.MorphID
	}
	key := r.pm.PrimaryKey
	out := []string{
		camelName(beforeLast(fk, key)),
		camelName(beforeLast(snakeName(r.pm.Name)+"_"+key, key)),
		camelName(snakeName(r.pm.Name)),
		"owner",
	}
	if any(*new(P)) == any(*new(R)) || sameMeta(r.pm, r.rm) {
		out = append(out, "parent")
	}
	seen := map[string]bool{}
	uniq := out[:0]
	for _, n := range out {
		if n != "" && !seen[n] {
			seen[n] = true
			uniq = append(uniq, n)
		}
	}
	return uniq
}

// sameMeta reports whether two metas describe the same model type.
func sameMeta[P, R any](pm *Meta[P], rm *Meta[R]) bool {
	return any(pm) == any(rm)
}

// inverseSetter returns the function setting R's relation name to a
// parent, when R has a BelongsTo relation to P or a MorphTo relation of
// that name; nil otherwise.
func relInverseSetter[P, R any](r *Relation[P, R], name string) func(child R, parent P) {
	rel, ok := r.rm.relationByName(name)
	if !ok {
		return nil
	}
	// Through the interface, not a type switch on *Relation[R, P]: naming
	// that type would compile the reverse relation's methods for every
	// relation.
	set := rel.inverseSetter(any(*new(P)), MorphAliasOf[P])
	if set == nil {
		return nil
	}
	return func(child R, parent P) { set(child, parent) }
}

// inverseSetter returns the function setting this relation of a child to
// a parent of parent's type: when r is a BelongsTo relation to that type
// or a MorphTo relation (the parent's morph alias from alias); nil
// otherwise. relInverseSetter calls it on the related model's relation.
func (r *Relation[P, R]) inverseSetter(parent any, alias func() (string, error)) func(child P, parent any) {
	if (r.Kind != BelongsTo && r.Kind != MorphTo) || r.Resolve() != nil {
		return nil
	}
	if r.Kind == BelongsTo {
		if _, ok := parent.(R); !ok {
			return nil
		}
		return func(child P, parent any) {
			*r.One(child) = parent.(R)
			relMarkLoaded(r, child)
		}
	}
	a, err := alias()
	if err != nil {
		return nil
	}
	return func(child P, parent any) {
		*r.One(child) = any(&Morph{Type: a, Model: parent}).(R)
		relMarkLoaded(r, child)
	}
}

// applyInverse links the related models loaded into parents back to
// them (the source's applyInverseRelationToCollection after an eager
// load).
func relApplyInverse[P, R any](r *Relation[P, R], parents []P) error {
	set, err := relInverse(r)
	if err != nil || set == nil {
		return err
	}
	for _, p := range parents {
		if r.Kind.one() {
			if c := *r.One(p); !isNil(c) {
				set(c, p)
			}
			continue
		}
		children := *r.Many(p)
		for i := range children {
			set(children[i], p)
		}
	}
	return nil
}

// inverseModel links one related model back to p (the source's
// applyInverseRelationToModel, for models made or saved through the
// relation).
func relInverseModel[P, R any](r *Relation[P, R], m R, p P) error {
	set, err := relInverse(r)
	if err != nil || set == nil {
		return err
	}
	set(m, p)
	return nil
}

// inverseAfterQuery links the models a relation query for p returns
// back to p (the source's afterQuery callback of chaperone()).
func relInverseAfterQuery[P, R any](r *Relation[P, R], q *Q[R], p P) *Q[R] {
	set, err := relInverse(r)
	if err != nil {
		q.err = err
		return q
	}
	if set == nil {
		return q
	}
	return q.AfterQuery(func(_ context.Context, models []R) ([]R, error) {
		for i := range models {
			set(models[i], p)
		}
		return models, nil
	})
}

// beforeLast returns s before the last occurrence of sep (the whole of s
// when sep does not occur), the source's Str::beforeLast.
func beforeLast(s, sep string) string {
	if sep == "" {
		return s
	}
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i]
	}
	return s
}

// camelName is the source's Str::camel: words split on "_", "-" and
// spaces, the first lower-cased and the rest capitalized ("user_" is
// "user", "blog_post" is "blogPost").
func camelName(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' || r == ' ' })
	var b strings.Builder
	for i, w := range words {
		rs := []rune(w)
		if i == 0 {
			rs[0] = unicode.ToLower(rs[0])
		} else {
			rs[0] = unicode.ToUpper(rs[0])
		}
		b.WriteString(string(rs))
	}
	return b.String()
}
