package strata

import "errors"

// This file is the relation contract between "golara gen models" and the
// runtime. For every field tagged rel:"..." the generator emits a
// *Relation[P, R] (P the model declaring the field, R the related model)
// in the model's <Model>Rel variable and in Meta.Relations:
//
//	//golara:model
//	type User struct {
//		strata.IDModel
//		Posts   []Post   `rel:"hasMany"`
//		Profile *Profile `rel:"hasOne"`
//		Roles   []Role   `rel:"belongsToMany,withPivot=expires_at,timestamps"`
//	}
//
//	//golara:model
//	type Post struct {
//		strata.IDModel
//		UserID int64
//		Author *User `rel:"belongsTo,foreignKey=user_id,touch"`
//	}
//
//	var UserRel = struct {
//		Posts   *strata.Relation[User, Post]
//		...
//	}{Posts: &strata.Relation[User, Post]{Name: "posts", Kind: strata.HasMany,
//		ForeignKey: "user_id", LocalKey: "id",
//		Many: func(m *User) *[]Post { return &m.Posts }}, ...}
//
// One relations (BelongsTo, HasOne) are *R fields: nil when there is no
// related row (or a zero R with the withDefault option). Many relations
// (HasMany, BelongsToMany) are []R fields.
//
// Key names the generator cannot know (they depend on the related model,
// which may live in another package) are left "" and resolved by the
// runtime from the related Meta on first use, with the source
// framework's defaults:
//
//	BelongsTo      ForeignKey = snake(Name) + "_" + OwnerKey; OwnerKey = R's key
//	HasOne/HasMany ForeignKey = snake(P's Name) + "_" + LocalKey; LocalKey = P's key
//	BelongsToMany  Table = the two snake singular model names, sorted, joined
//	               by "_" ("role_user"); ForeignPivotKey = snake(P) + "_" +
//	               ParentKey; RelatedPivotKey = snake(R) + "_" + RelatedKey;
//	               ParentKey = P's key; RelatedKey = R's key

// RelKind is the kind of a relation.
type RelKind uint8

// The relation kinds of this slice; through, morph and ofMany relations
// are added later.
const (
	BelongsTo RelKind = iota + 1
	HasOne
	HasMany
	BelongsToMany
)

// String returns the source framework's name of the kind ("belongsTo").
func (k RelKind) String() string {
	switch k {
	case BelongsTo:
		return "belongsTo"
	case HasOne:
		return "hasOne"
	case HasMany:
		return "hasMany"
	case BelongsToMany:
		return "belongsToMany"
	}
	return "unknown"
}

// Relationship is the type-erased view of a relation of model P, as held
// in Meta.Relations. Only *Relation implements it.
type Relationship[P any] interface {
	// RelationName returns the relation name ("posts").
	RelationName() string
	// RelationKind returns the relation kind.
	RelationKind() RelKind
	relationship(P)
}

// Relation describes one relation from model P to model R. The generator
// fills the exported fields; the runtime resolves the empty key names
// once (see the file comment) and owns the unexported state.
type Relation[P, R any] struct {
	// Name is the relation name: the field name with a lower-case first
	// letter ("posts", "profilePhoto"), as the source's method names, and
	// the segment used in string eager-load paths ("posts.comments").
	Name string
	// Kind is the relation kind.
	Kind RelKind

	// ForeignKey is, for BelongsTo, the column on P holding R's key, and
	// for HasOne/HasMany the column on R holding P's key.
	ForeignKey string
	// LocalKey is the column on P that HasOne/HasMany match ForeignKey to.
	LocalKey string
	// OwnerKey is the column on R that BelongsTo matches ForeignKey to.
	OwnerKey string

	// Table is the BelongsToMany pivot table.
	Table string
	// ForeignPivotKey is the pivot column holding P's key; RelatedPivotKey
	// the pivot column holding R's key.
	ForeignPivotKey, RelatedPivotKey string
	// ParentKey is the column on P and RelatedKey the column on R that
	// the pivot keys refer to.
	ParentKey, RelatedKey string
	// PivotColumns are extra pivot columns loaded with the related models
	// (withPivot).
	PivotColumns []string
	// PivotTimestamps maintains created_at/updated_at on the pivot table
	// (withTimestamps).
	PivotTimestamps bool
	// PivotAccessor names the pivot in serialized output (the source's
	// as(); default "pivot").
	PivotAccessor string

	// Touch updates the related models' update timestamp whenever P is
	// saved or deleted (the source's $touches), for BelongsTo and
	// BelongsToMany.
	Touch bool
	// WithDefault makes BelongsTo and HasOne load a new zero R instead of
	// nil when there is no related row (the source's withDefault()).
	WithDefault bool

	// One returns the field of a BelongsTo or HasOne relation.
	One func(p *P) **R
	// Many returns the field of a HasMany or BelongsToMany relation.
	Many func(p *P) *[]R

	// index is the relation's position in Meta[P].Relations, set by
	// Register; it selects the bit in State.loaded.
	index int //nolint:unused // contract: set by Register
}

// RelationName returns the relation name.
func (r *Relation[P, R]) RelationName() string { return r.Name }

// RelationKind returns the relation kind.
func (r *Relation[P, R]) RelationKind() RelKind { return r.Kind }

func (r *Relation[P, R]) relationship(P) {}

// errNotImplemented is returned by contract stubs not yet implemented.
var errNotImplemented = //nolint:unused // contract stubs
errors.New("strata: not implemented")

// BelongsToMany relations are queried, eager loaded and written by the
// methods in relation_pivot.go: belongsToManyQuery (R joined to the pivot,
// constrained to one parent, selecting the pivot columns) and
// belongsToManyEager (one query for all parents, assigning the related
// models and their pivot rows). The generic relation code calls them for
// Kind == BelongsToMany.
