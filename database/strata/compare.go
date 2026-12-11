package strata

// isMorph is Is for a MorphTo relation: m points at the model p's type
// and id columns name (the source's MorphTo::is, which compares the
// type as well as the key).
func relIsMorph[P, R any](r *Relation[P, R], p *P, m *Morph) bool {
	if m == nil || m.Model == nil {
		return false
	}
	typ, err := relMorphTypeOf(r, p)
	if err != nil || typ == "" || typ != m.Type {
		return false
	}
	entry, ok := morphModelOf(m.Type)
	if !ok {
		return false
	}
	key, err := entry.keyOf(m.Model, r.OwnerKey)
	if err != nil {
		return false
	}
	i, _ := r.pm.column(r.MorphID)
	a, _, ok := matchKey(r.pm.Value(p, i))
	if !ok {
		return false
	}
	b, _, ok := matchKey(key)
	return ok && equivalent(a, b)
}
