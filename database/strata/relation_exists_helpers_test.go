package strata

import (
	"regexp"
	"testing"
)

// The existence tests use the models of the source framework's builder
// tests, with the same tables and keys, so the expected SQL is the
// source's: a parent with foo (belongsTo), roles (belongsToMany through
// user_role) and morph (morphTo); a close related model with bar
// (hasMany); a far related model; and a model related to itself.

type ebParent struct {
	IDModel
	FooID     int64
	Name      string
	MorphType *string
	MorphID   *int64
	Foo       *ebClose
	Address   *ebClose
	Roles     []*ebFar
	Morph     *Morph
}

type ebClose struct {
	IDModel
	Price    float64
	Discount float64
	Bar      []*ebFar
}

type ebFar struct {
	IDModel
	CloseID    int64
	ForeignKey int64
	Roles      []*ebParent
}

type ebSelf struct {
	IDModel
	ParentID   *int64
	Name       string
	ParentFoo  *ebSelf
	ChildFoo   *ebSelf
	ChildFoos  []*ebSelf
	ParentBars []*ebSelf
	ChildBars  []*ebSelf
	Bazes      []*ebFar
}

var (
	ebParentFoo     = &Relation[*ebParent, *ebClose]{Name: "foo", Kind: BelongsTo, ForeignKey: "foo_id", One: func(m *ebParent) **ebClose { return &m.Foo }}
	ebParentAddress = &Relation[*ebParent, *ebClose]{Name: "address", Kind: BelongsTo, ForeignKey: "foo_id", One: func(m *ebParent) **ebClose { return &m.Address }}
	ebParentRoles   = &Relation[*ebParent, *ebFar]{Name: "roles", Kind: BelongsToMany, Table: "user_role", ForeignPivotKey: "self_id", RelatedPivotKey: "related_id",
		Many: func(m *ebParent) *[]*ebFar { return &m.Roles }}
	ebParentMorph = &Relation[*ebParent, *Morph]{Name: "morph", Kind: MorphTo, One: func(m *ebParent) **Morph { return &m.Morph }}
	ebCloseBar    = &Relation[*ebClose, *ebFar]{Name: "bar", Kind: HasMany, ForeignKey: "eloquent_builder_test_model_close_related_stub_id",
		Many: func(m *ebClose) *[]*ebFar { return &m.Bar }}
	ebFarRoles = &Relation[*ebFar, *ebParent]{Name: "roles", Kind: BelongsToMany, Table: "user_role", ForeignPivotKey: "related_id", RelatedPivotKey: "self_id",
		Many: func(m *ebFar) *[]*ebParent { return &m.Roles }}

	ebSelfParentFoo  = &Relation[*ebSelf, *ebSelf]{Name: "parentFoo", Kind: BelongsTo, ForeignKey: "parent_id", One: func(m *ebSelf) **ebSelf { return &m.ParentFoo }}
	ebSelfChildFoo   = &Relation[*ebSelf, *ebSelf]{Name: "childFoo", Kind: HasOne, ForeignKey: "parent_id", One: func(m *ebSelf) **ebSelf { return &m.ChildFoo }}
	ebSelfChildFoos  = &Relation[*ebSelf, *ebSelf]{Name: "childFoos", Kind: HasMany, ForeignKey: "parent_id", Many: func(m *ebSelf) *[]*ebSelf { return &m.ChildFoos }}
	ebSelfParentBars = &Relation[*ebSelf, *ebSelf]{Name: "parentBars", Kind: BelongsToMany, Table: "self_pivot", ForeignPivotKey: "child_id", RelatedPivotKey: "parent_id",
		Many: func(m *ebSelf) *[]*ebSelf { return &m.ParentBars }}
	ebSelfChildBars = &Relation[*ebSelf, *ebSelf]{Name: "childBars", Kind: BelongsToMany, Table: "self_pivot", ForeignPivotKey: "parent_id", RelatedPivotKey: "child_id",
		Many: func(m *ebSelf) *[]*ebSelf { return &m.ChildBars }}
	ebSelfBazes = &Relation[*ebSelf, *ebFar]{Name: "bazes", Kind: HasMany, ForeignKey: "foreign_key", Many: func(m *ebSelf) *[]*ebFar { return &m.Bazes }}
)

func init() {
	Register(&Meta[*ebParent]{
		Name: "EloquentBuilderTestModelParentStub", Table: "eloquent_builder_test_model_parent_stubs", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns: []string{"id", "foo_id", "name", "morph_type", "morph_id"},
		Ptr: func(m *ebParent, i int) any {
			return []any{&m.ID, &m.FooID, &m.Name, &m.MorphType, &m.MorphID}[i]
		},
		Value:     func(m *ebParent, i int) any { return []any{m.ID, m.FooID, m.Name, m.MorphType, m.MorphID}[i] },
		State:     func(m *ebParent) *State { return m.StrataState() },
		Relations: []Relationship[*ebParent]{ebParentFoo, ebParentAddress, ebParentRoles, ebParentMorph},
	})
	Register(&Meta[*ebClose]{
		Name: "EloquentBuilderTestModelCloseRelatedStub", Table: "eloquent_builder_test_model_close_related_stubs", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns:   []string{"id", "price", "discount"},
		Ptr:       func(m *ebClose, i int) any { return []any{&m.ID, &m.Price, &m.Discount}[i] },
		Value:     func(m *ebClose, i int) any { return []any{m.ID, m.Price, m.Discount}[i] },
		State:     func(m *ebClose) *State { return m.StrataState() },
		Relations: []Relationship[*ebClose]{ebCloseBar},
	})
	Register(&Meta[*ebFar]{
		Name: "EloquentBuilderTestModelFarRelatedStub", Table: "eloquent_builder_test_model_far_related_stubs", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns:   []string{"id", "eloquent_builder_test_model_close_related_stub_id", "foreign_key"},
		Ptr:       func(m *ebFar, i int) any { return []any{&m.ID, &m.CloseID, &m.ForeignKey}[i] },
		Value:     func(m *ebFar, i int) any { return []any{m.ID, m.CloseID, m.ForeignKey}[i] },
		State:     func(m *ebFar) *State { return m.StrataState() },
		Relations: []Relationship[*ebFar]{ebFarRoles},
	})
	Register(&Meta[*ebSelf]{
		Name: "EloquentBuilderTestModelSelfRelatedStub", Table: "self_related_stubs", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns: []string{"id", "parent_id", "name"},
		Ptr:     func(m *ebSelf, i int) any { return []any{&m.ID, &m.ParentID, &m.Name}[i] },
		Value:   func(m *ebSelf, i int) any { return []any{m.ID, m.ParentID, m.Name}[i] },
		State:   func(m *ebSelf) *State { return m.StrataState() },
		Relations: []Relationship[*ebSelf]{
			ebSelfParentFoo, ebSelfChildFoo, ebSelfChildFoos, ebSelfParentBars, ebSelfChildBars, ebSelfBazes,
		},
	})
}

// selfAlias replaces the self-relation aliases with "self_alias_hash",
// as the source's tests do.
var selfAlias = regexp.MustCompile(`\blaravel_reserved_\d+\b`)

// sqlOf compiles q, failing the test on an error.
func sqlOf[T any](t *testing.T, q *Q[T]) string {
	t.Helper()
	s, err := q.ToSQL()
	if err != nil {
		t.Fatal(err)
	}
	return selfAlias.ReplaceAllString(s, "self_alias_hash")
}

// wantSQL compares the SQL of q with want.
func wantSQL[T any](t *testing.T, q *Q[T], want string) {
	t.Helper()
	if got := sqlOf(t, q); got != want {
		t.Errorf("sql\n got: %s\nwant: %s", got, want)
	}
}
