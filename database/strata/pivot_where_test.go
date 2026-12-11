package strata

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database/query"
)

// Source: DatabaseEloquentBelongsToManyWherePivotClosureTest::testWherePivotClosureWithInlineWhere,
// testOrWherePivotWithClosureCallsPivotModelScope, testWherePivotClosureWithMultipleScopeConditions.
func TestWherePivotFunc(t *testing.T) {
	ctx, log, u := ivSetup(t)
	log.reset()
	tags, err := ivUserRel.Tags.Query(ctx, &u).WherePivotFunc(func(b *query.Builder) {
		b.Where("pinned", 1).WhereNested(func(n *query.Builder) { n.Where("tag_id", ">", 0) })
	}).Get(ctx)
	must(t, err)
	if len(tags) != 1 || tags[0].Name != "go" {
		t.Errorf("tags = %+v", tags)
	}
	if !strings.Contains(log.sql[0], `("iv_tag_user"."pinned" = ? and ("iv_tag_user"."tag_id" > ?))`) {
		t.Errorf("sql = %s", log.sql[0])
	}
	tags, err = ivUserRel.Tags.Query(ctx, &u).WherePivot("pinned", 1).OrWherePivotFunc(func(b *query.Builder) {
		b.Where("iv_tag_user.pinned", 0)
	}).Get(ctx)
	must(t, err)
	if len(tags) != 2 {
		t.Errorf("or tags = %d", len(tags))
	}
	if err := Query[*ivTag](ctx).WherePivotFunc(func(*query.Builder) {}).Err(); err == nil {
		t.Error("WherePivotFunc outside a pivot query")
	}
}

// Source: DatabaseEloquentBelongsToManyChunkByIdTest::testBelongsToChunkById,
// testBelongsToChunkByIdDesc; BelongsToManyLazyByIdTest::testBelongsToLazyById;
// BelongsToManyEachByIdTest::testBelongsToEachById (LazyByID).
func TestBelongsToManyChunkByID(t *testing.T) {
	ctx, _, u := ivSetup(t)
	must(t, Create(ctx, &ivTag{Name: "rust"}))
	must(t, ivUserRel.Tags.Attach(ctx, &u, 3))
	var ids []int64
	_, err := ivUserRel.Tags.Query(ctx, &u).ChunkByID(ctx, 1, func(ms []*ivTag, _ int) error {
		ids = append(ids, ms[0].ID)
		return nil
	})
	must(t, err)
	var desc []int64
	_, err = ivUserRel.Tags.Query(ctx, &u).ChunkByIDDesc(ctx, 2, func(ms []*ivTag, _ int) error {
		for _, m := range ms {
			desc = append(desc, m.ID)
		}
		return nil
	})
	must(t, err)
	var lazy []int64
	for m, err := range ivUserRel.Tags.Query(ctx, &u).LazyByID(ctx, 1) {
		must(t, err)
		lazy = append(lazy, m.ID)
	}
	if !slices.Equal(ids, []int64{1, 2, 3}) || !slices.Equal(desc, []int64{3, 2, 1}) || !slices.Equal(lazy, ids) {
		t.Errorf("chunk %v desc %v lazy %v", ids, desc, lazy)
	}
}

// Source: DatabaseEloquentBelongsToManyCreateOrFirstTest::testCreateOrFirstMethodCreatesNewRelated,
// testCreateOrFirstMethodAssociatesExistingRelated, testCreateOrFirstMethodRetrievesExistingRelatedAlreadyAssociated,
// testFirstOrCreateMethodRetrievesExistingRelatedAlreadyAssociated, testFirstOrCreateMethodRetrievesExistingRelatedAndAssociate,
// testFirstOrCreateMethodCreatesNewRelated, testUpdateOrCreateMethodCreatesNewRelated,
// testUpdateOrCreateMethodUpdatesExistingRelated, testFirstOrNew* (behaviour on SQLite, not mocks).
func TestBelongsToManyCreateOrFirst(t *testing.T) {
	ctx, _, u := ivSetup(t)
	c := ivConn(t)
	must(t, c.Statement(ctx, "create unique index iv_tags_name on iv_tags (name)"))
	must(t, c.Statement(ctx, "create unique index iv_tag_user_pk on iv_tag_user (user_id, tag_id)"))
	other := ivUser{Name: "other"}
	must(t, Create(ctx, &other))
	count := func(where string) any {
		v, err := c.Scalar(ctx, "select count(*) from iv_tag_user where "+where)
		must(t, err)
		return v
	}

	// A new related model is created and attached with the joining
	// attributes.
	rust, err := RelCreateOrFirst(ctx, ivUserRel.Tags, &other, map[string]any{"name": "rust"}, nil, map[string]any{"pinned": 1})
	must(t, err)
	if rust.ID == 0 || count("user_id = 2 and tag_id = 3 and pinned = 1") != int64(1) {
		t.Errorf("created rust = %+v", rust)
	}
	// An existing, unattached related model is attached.
	goTag, err := RelCreateOrFirst(ctx, ivUserRel.Tags, &other, map[string]any{"name": "go"}, nil)
	must(t, err)
	if goTag.ID != 1 || count("user_id = 2 and tag_id = 1") != int64(1) {
		t.Errorf("attached go = %+v", goTag)
	}
	// An attached one is returned, with its pivot.
	again, err := RelCreateOrFirst(ctx, ivUserRel.Tags, &other, map[string]any{"name": "go"}, nil)
	must(t, err)
	if again.ID != 1 || count("user_id = 2") != int64(2) {
		t.Errorf("again = %+v", again)
	}
	if piv := PivotOf(again); piv["user_id"] != int64(2) {
		t.Errorf("pivot = %+v", piv)
	}

	// FirstOrCreate: attached, existing-and-attached, new.
	php, err := RelFirstOrCreate(ctx, ivUserRel.Tags, &other, map[string]any{"name": "php"}, nil)
	must(t, err)
	if php.ID != 2 || count("user_id = 2 and tag_id = 2") != int64(1) {
		t.Errorf("php = %+v", php)
	}
	php, err = RelFirstOrCreate(ctx, ivUserRel.Tags, &other, map[string]any{"name": "php"}, nil)
	must(t, err)
	zig, err := RelFirstOrCreate(ctx, ivUserRel.Tags, &other, map[string]any{"name": "zig"}, nil)
	must(t, err)
	if php.ID != 2 || zig.ID != 4 || count("user_id = 2") != int64(4) {
		t.Errorf("php %+v zig %+v", php, zig)
	}

	// UpdateOrCreate updates an existing related model.
	upd, err := RelUpdateOrCreate(ctx, ivUserRel.Tags, &other, map[string]any{"name": "zig"}, map[string]any{"name": "zig2"})
	must(t, err)
	if upd.ID != 4 || upd.Name != "zig2" {
		t.Errorf("updated = %+v", upd)
	}
	created, err := RelUpdateOrCreate(ctx, ivUserRel.Tags, &other, map[string]any{"name": "c"}, map[string]any{"name": "c"})
	must(t, err)
	if !created.StrataState().WasRecentlyCreated || created.ID != 5 {
		t.Errorf("created = %+v", created)
	}

	// FirstOrNew looks among all tags and does not attach.
	found, err := RelFirstOrNew(ctx, ivUserRel.Tags, &u, map[string]any{"name": "zig2"}, nil)
	must(t, err)
	made, err := RelFirstOrNew(ctx, ivUserRel.Tags, &u, map[string]any{"name": "new"}, nil)
	must(t, err)
	if found.ID != 4 || made.ID != 0 || made.Name != "new" || count("user_id = 1") != int64(2) {
		t.Errorf("found %+v made %+v", found, made)
	}

	// Inside a transaction the inserts run in savepoints, so the
	// rejected one does not abort it.
	must(t, c.Transaction(ctx, func(ctx context.Context) error {
		_, err := RelCreateOrFirst(ctx, ivUserRel.Tags, &u, map[string]any{"name": "rust"}, nil)
		return err
	}))
	if count("user_id = 1 and tag_id = 3") != int64(1) {
		t.Error("rust not attached in a transaction")
	}
	// Other unique failures are returned.
	if _, err := RelCreateOrFirst(Unguarded(ctx), ivUserRel.Tags, &u, map[string]any{"id": 1, "name": "nomatch"}, nil); err == nil {
		t.Error("an unmatched unique violation was swallowed")
	}
}
