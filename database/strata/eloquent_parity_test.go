package strata

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// Source: DatabaseEloquentComparesRelatedModelsTest::testIsNotNull,
// testIsComparesKeysTableAndConnection (HasOne, MorphOne, BelongsTo,
// MorphTo; the table and connection are R's type in Go).
func TestIsComparesRelatedModels(t *testing.T) {
	ctx, _, u := ivSetup(t)
	img := ivImage{ImageableType: "iv_user", ImageableID: u.ID}
	if RelIs(ivImageable, &img, nil) || !RelIsNot(ivImageable, &img, nil) {
		t.Error("Is(nil)")
	}
	if !RelIs(ivImageable, &img, &Morph{Type: "iv_user", Model: &u}) {
		t.Error("morphTo Is the user")
	}
	other := ivUser{IDModel: IDModel{ID: 9}}
	for _, m := range []*Morph{{Type: "iv_user", Model: &other}, {Type: "nope", Model: &u}, {Type: "iv_user"}, {Type: "iv_user", Model: &ivTag{ID: 1}}} {
		if RelIs(ivImageable, &img, m) {
			t.Errorf("morphTo Is %+v", m)
		}
	}
	if RelIs(ivImageable, &ivImage{}, &Morph{Type: "iv_user", Model: &u}) {
		t.Error("an empty morph Is a model")
	}
	post := ivPost{UserID: u.ID}
	if !RelIs(ivPostRel.User, &post, &u) || RelIs(ivPostRel.User, &post, &other) {
		t.Error("belongsTo Is")
	}
	p, ok, err := ivUserRel.Profile.First(ctx, &u)
	must(t, err)
	if !ok || RelIs(ivUserRel.Profile, &u, p) == false || RelIs(ivUserRel.Profile, &u, &ivProfile{UserID: 9}) {
		t.Error("hasOne Is")
	}
}

// Source: DatabaseEloquentIntegrationWithTablePrefixTest::testBasicModelHydration,
// testTablePrefixWithClonedConnection.
func TestTablePrefix(t *testing.T) {
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:", "prefix": "pre_"})
	must(t, err)
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() { database.SetDefault(prev); _ = m.Close() })
	ctx := context.Background()
	conn, err := m.Connection()
	must(t, err)
	must(t, conn.Statement(ctx, `create table pre_iv_users (id integer primary key autoincrement, name text not null)`))
	must(t, conn.Statement(ctx, `create table pre_iv_posts (id integer primary key autoincrement, user_id integer not null default 0, type text not null default '', title text not null, parent_id integer not null default 0)`))
	u := ivUser{Name: "taylor"}
	must(t, Create(ctx, &u))
	_, err = ivUserRel.Featured.Create(ctx, &u, map[string]any{"title": "hi"})
	must(t, err)
	users, err := Query[*ivUser](ctx).Where("name", "taylor").With("featured").WhereHas("featured").Get(ctx)
	must(t, err)
	if len(users) != 1 || len(users[0].Featured) != 1 || users[0].Featured[0].Type != "featured" {
		t.Errorf("users = %+v", users)
	}
	sqlText, err := Query[*ivUser](ctx).WhereHas("featured").ToSQL()
	must(t, err)
	if want := `select * from "pre_iv_users" where exists (select * from "pre_iv_posts" where "pre_iv_users"."id" = "pre_iv_posts"."user_id" and "pre_iv_posts"."type" = ?)`; sqlText != want {
		t.Errorf("sql = %s", sqlText)
	}
}

// Source: DatabaseEloquentIrregularPluralTest::testItPluralizesTheTableName (the
// generator's table, see gen), testItPluralizesMorphToManyRelationships.
func TestIrregularPluralMorphTable(t *testing.T) {
	if got := morphTable("cool_motto"); got != "cool_mottoes" {
		t.Errorf("morphTable = %s", got)
	}
}

// Source: DatabaseEloquentBuilderTest::testFindSoleMethod, testValueOrFailMethodWithModelFound,
// testValueOrFailMethodWithModelNotFoundThrowsModelNotFoundException, testTouch,
// testTouchWithCustomColumn, testTouchWithoutUpdatedAtColumn.
func TestFindSoleValueOrFailTouch(t *testing.T) {
	ctx, clock, log := rlSetup(t)
	users := rlSeed(ctx, t, 2, 1, 0)
	got, err := Query[*rlUser](ctx).FindSole(ctx, users[1].ID)
	must(t, err)
	if got.ID != users[1].ID {
		t.Errorf("FindSole = %+v", got)
	}
	if _, err := Query[*rlUser](ctx).FindSole(ctx, 99); !errors.Is(err, ErrModelNotFound) {
		t.Errorf("FindSole(99) = %v", err)
	}
	v, err := Query[*rlUser](ctx).WhereKey(users[0].ID).ValueOrFail(ctx, "name")
	must(t, err)
	if v != users[0].Name {
		t.Errorf("ValueOrFail = %v", v)
	}
	if _, err := Query[*rlUser](ctx).WhereKey(99).ValueOrFail(ctx, "name"); !errors.Is(err, ErrModelNotFound) {
		t.Errorf("ValueOrFail missing = %v", err)
	}
	if _, err := Query[*rlUser](ctx).Where(query.Raw("nope(")).ValueOrFail(ctx, "name"); err == nil {
		t.Error("ValueOrFail sql error")
	}
	clock.Travel(time.Hour)
	log.reset()
	n, err := Query[*rlUser](ctx).WhereKey(users[0].ID).Touch(ctx)
	must(t, err)
	if n != 1 || !strings.HasPrefix(log.sql[0], `update "rl_users" set "updated_at" = ?`) {
		t.Errorf("touch = %d, %v", n, log.sql)
	}
	n, err = Query[*rlUser](ctx).Touch(ctx, "created_at")
	must(t, err)
	fresh, _, _ := Fresh(ctx, users[0])
	if n != 2 || !fresh.CreatedAt.Equal(FreshTimestamp(ctx)) {
		t.Errorf("touch created_at = %d, %v", n, fresh.CreatedAt)
	}
	if n, err := Query[*rlProfile](ctx).Touch(ctx); n != 0 || err != nil {
		t.Errorf("touch without timestamps = %d, %v", n, err)
	}
	if _, err := Query[*rlUser](ctx).Where(query.Raw("nope(")).Touch(ctx); err == nil {
		t.Error("touch sql error")
	}
	bad := Query[*ivNoMeta](ctx)
	if _, err := bad.Touch(ctx); err == nil {
		t.Error("touch with a failed query")
	}
	if _, err := bad.ValueOrFail(ctx, "name"); err == nil {
		t.Error("valueOrFail with a failed query")
	}
}
