package example

import (
	"testing"

	strata "github.com/samehelhawary/golara-framework/database/strata"
)

// TestGeneratedMorphRelations checks the generated morph relation
// descriptors; morph_db_test.go runs them against a database.
func TestGeneratedMorphRelations(t *testing.T) {
	for name, c := range map[string]struct {
		kind      strata.RelKind
		morphName string
	}{
		"reactions": {PhotoRel.Reactions.Kind, PhotoRel.Reactions.MorphName},
		"cover":     {PhotoRel.Cover.Kind, PhotoRel.Cover.MorphName},
		"labels":    {PhotoRel.Labels.Kind, PhotoRel.Labels.MorphName},
		"reactable": {ReactionRel.Reactable.Kind, ReactionRel.Reactable.MorphName},
		"photos":    {LabelRel.Photos.Kind, LabelRel.Photos.MorphName},
	} {
		want := map[string]strata.RelKind{"reactions": strata.MorphMany, "cover": strata.MorphOne, "labels": strata.MorphToMany,
			"reactable": strata.MorphTo, "photos": strata.MorphedByMany}[name]
		if c.kind != want || c.morphName == "" {
			t.Errorf("%s: kind %s name %q", name, c.kind, c.morphName)
		}
	}
	if PhotoRel.Cover.OfMany != "max" || ReactionRel.Reactable.MorphName != "reactable" {
		t.Errorf("cover %+v reactable %+v", PhotoRel.Cover, ReactionRel.Reactable)
	}
	var r Reaction
	if p, ok := strata.As[*Photo](r.Reactable); ok || p != nil {
		t.Errorf("empty morph = %v", p)
	}
	r.Reactable = &strata.Morph{Type: "photo", Model: &Photo{Title: "x"}}
	if p, ok := strata.As[*Photo](r.Reactable); !ok || p.Title != "x" {
		t.Errorf("As = %v %v", p, ok)
	}
}
