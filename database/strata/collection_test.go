package strata

import (
	"errors"
	"slices"
	"testing"
)

func ivTags(ids ...int64) []*ivTag {
	out := make([]*ivTag, len(ids))
	for i, id := range ids {
		out[i] = &ivTag{ID: id, Name: "t"}
	}
	return out
}

func tagIDs(ms []*ivTag) []int64 {
	out := make([]int64, len(ms))
	for i := range ms {
		out[i] = ms[i].ID
	}
	return out
}

// Source: DatabaseEloquentCollectionTest::testFindMethodFindsModelById,
// testContainsIndicatesIfKeyedModelInArray, testCollectionDictionaryReturnsModelKeys,
// testCollectionMergesWithGivenCollection, testCollectionDiffsWithGivenCollection,
// testCollectionReturnsDuplicateBasedOnlyOnKeys, testCollectionIntersectsWithGivenCollection,
// testCollectionIntersectWithNull, testCollectionReturnsUniqueItems, testOnlyReturnsCollectionWithGivenModelKeys,
// testExceptReturnsCollectionWithoutGivenModelKeys, testWithNonScalarKey (modelKeys).
func TestModelCollectionHelpers(t *testing.T) {
	ms := ivTags(1, 2, 3)
	if m, ok := FindIn(ms, "2"); !ok || m != ms[1] {
		t.Error("FindIn by string key")
	}
	if _, ok := FindIn(ms, 9); ok || !ContainsKey(ms, int32(3)) || ContainsKey(ms, nil) {
		t.Error("FindIn/ContainsKey")
	}
	if !slices.Equal(ModelKeys(ms), []any{int64(1), int64(2), int64(3)}) {
		t.Errorf("ModelKeys = %v", ModelKeys(ms))
	}
	if d := Dictionary(ms); len(d) != 3 || d[dictKey(int64(2))] != ms[1] || d[dictKey("2")] != ms[1] {
		t.Errorf("Dictionary = %v", d)
	}
	dup := append(ivTags(1, 2), ivTags(2, 1, 4)...)
	dup[2].Name = "replacement"
	for name, c := range map[string]struct{ got, want []int64 }{
		"unique":     {tagIDs(UniqueModels(dup)), []int64{1, 2, 4}},
		"duplicates": {tagIDs(DuplicateModels(dup)), []int64{2, 1}},
		"diff":       {tagIDs(DiffModels(ms, ivTags(2, 9))), []int64{1, 3}},
		"intersect":  {tagIDs(IntersectModels(ms, ivTags(3, 1))), []int64{1, 3}},
		"intersect0": {tagIDs(IntersectModels(ms, nil)), nil},
		"merge":      {tagIDs(MergeModels(ms, ivTags(3, 5))), []int64{1, 2, 3, 5}},
		"only":       {tagIDs(OnlyKeys(ms, 1, "3")), []int64{1, 3}},
		"only none":  {tagIDs(OnlyKeys(ms)), []int64{1, 2, 3}},
		"except":     {tagIDs(ExceptKeys(ms, 2)), []int64{1, 3}},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s = %v, want %v", name, c.got, c.want)
		}
	}
	merged := MergeModels(ivTags(1, 2), dup[2:3])
	if merged[1].Name != "replacement" {
		t.Error("merge does not replace by key")
	}
}

// Source: DatabaseEloquentCollectionTest::testEmptyCollectionStayEmptyOnFresh,
// testCanConvertCollectionOfModelsToEloquentQueryBuilder, testConvertingEmptyCollectionToQueryThrowsException;
// DatabaseEloquentIntegrationTest::testFreshMethodOnCollection.
func TestFreshModelsAndQueryFor(t *testing.T) {
	ctx, _, u := ivSetup(t)
	if got, err := FreshModels[*ivPost](ctx, nil); got != nil || err != nil {
		t.Error("fresh of no models")
	}
	if _, err := QueryFor[*ivPost](ctx, nil); !errors.Is(err, ErrEmptyCollection) {
		t.Errorf("QueryFor(nil) = %v", err)
	}
	posts, err := ivUserRel.Plain.Get(ctx, &u)
	must(t, err)
	slices.Reverse(posts)
	_, err = Query[*ivPost](ctx).WhereKey(2).Update(ctx, map[string]any{"title": "changed"})
	must(t, err)
	must(t, Delete(ctx, posts[0]))
	fresh, err := FreshModels(ctx, posts, "user")
	must(t, err)
	if len(fresh) != 2 || fresh[0].ID != 2 || fresh[0].Title != "changed" || fresh[1].ID != 1 || fresh[0].User == nil {
		t.Errorf("fresh = %+v", fresh)
	}
	q, err := QueryFor(ctx, fresh)
	must(t, err)
	sqlText, _ := q.ToSQL()
	if sqlText != `select * from "iv_posts" where "iv_posts"."id" in (?, ?)` {
		t.Errorf("sql = %s", sqlText)
	}
	if _, err := FreshModels(ctx, []*ivNoMeta{{}}); err == nil {
		t.Error("fresh of an unregistered model")
	}
}

type ivNoMeta struct{ ID int64 }
