package strata

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Source: EloquentBelongsToManyTest (attach, sync, toggle, eager loading
// with pivot columns) on PostgreSQL and MySQL.
func TestIntegrationBelongsToMany(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			conn := integrationManager(t, driver)
			bg := context.Background()
			id := "id bigserial primary key"
			if driver == "mysql" {
				id = "id bigint unsigned auto_increment primary key"
			}
			tables := []string{"pv_role_pv_user", "pv_user_tags", "pv_users", "pv_roles", "tags"}
			drop := func() {
				for _, tb := range tables {
					_ = conn.Statement(context.Background(), "drop table if exists "+tb)
				}
			}
			drop()
			t.Cleanup(drop)
			for _, s := range []string{
				"create table pv_users (" + id + ", name varchar(50) not null, created_at timestamp null, updated_at timestamp null)",
				"create table pv_roles (" + id + ", name varchar(50) not null, created_at timestamp null, updated_at timestamp null)",
				"create table pv_role_pv_user (pv_user_id bigint not null, pv_role_id bigint not null, expires varchar(20) null, created_at timestamp null, updated_at timestamp null)",
				"create table tags (slug varchar(20) primary key, label varchar(50) not null)",
				"create table pv_user_tags (user_ref bigint not null, tag_slug varchar(20) not null)",
			} {
				must(t, conn.Statement(bg, s))
			}
			clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
			ctx := chrono.WithClock(bg, clock)
			users, roles := pvSeed(ctx, t)

			must(t, pvUserRoles.Attach(ctx, &users[0], []pvRole{roles[0], roles[1]}, map[string]any{"expires": "soon"}))
			ch, err := pvUserRoles.Sync(ctx, &users[1], []PivotRecord{{ID: roles[1].ID}, {ID: roles[2].ID, Attrs: map[string]any{"expires": "later"}}})
			must(t, err)
			assertChanges(t, "sync", ch, []any{roles[1].ID, roles[2].ID}, nil, nil)
			ch, err = RelToggle(ctx, pvUserRoles, &users[1], []int64{roles[1].ID, roles[0].ID})
			must(t, err)
			assertChanges(t, "toggle", ch, []any{roles[0].ID}, []any{roles[1].ID}, nil)
			clock.Travel(time.Hour)
			n, err := RelUpdateExistingPivot(ctx, pvUserRoles, &users[0], roles[0].ID, map[string]any{"expires": "now"})
			must(t, err)
			if n != 1 {
				t.Errorf("updated = %d", n)
			}

			parents := []*pvUser{&users[0], &users[1], &users[2]}
			q := relBelongsToManyBase(ctx, pvUserRoles).OrderBy("pv_roles.id")
			must(t, relBelongsToManyEager(ctx, pvUserRoles, parents, q))
			if !slices.Equal(roleNames(users[0].Roles), []string{"admin", "editor"}) ||
				!slices.Equal(roleNames(users[1].Roles), []string{"admin", "viewer"}) || users[2].Roles != nil {
				t.Errorf("roles %v / %v / %v", roleNames(users[0].Roles), roleNames(users[1].Roles), roleNames(users[2].Roles))
			}
			piv := PivotOf(&users[0].Roles[0])
			ua, _ := asTime(piv["updated_at"])
			ca, _ := asTime(piv["created_at"])
			if piv["expires"] != "now" || !ua.Equal(clock.Now().Truncate(time.Second)) || ua.Equal(ca) {
				t.Errorf("pivot %v", piv)
			}
			if IsDirty(&users[0].Roles[0]) {
				t.Errorf("dirty %v", GetDirty(&users[0].Roles[0]))
			}
			got, err := relBelongsToManyQuery(ctx, pvUserRoles, &users[1]).WherePivot("expires", "later").Get(ctx)
			must(t, err)
			if len(got) != 1 || got[0].Name != "viewer" {
				t.Errorf("wherePivot = %v", roleNames(got))
			}
			typed, ok, err := PivotAs[pvRoleUser](&got[0])
			must(t, err)
			if !ok || typed.UserID != users[1].ID || typed.RoleID != roles[2].ID {
				t.Errorf("PivotAs = %+v", typed)
			}

			// String keys.
			tags := []testTag{{Slug: "go", Label: "Go"}, {Slug: "php", Label: "PHP"}}
			for i := range tags {
				must(t, Create(ctx, &tags[i]))
			}
			must(t, pvUserTags.Attach(ctx, &users[0], tags))
			ch, err = pvUserTags.Sync(ctx, &users[0], []string{"php"})
			must(t, err)
			assertChanges(t, "tags", ch, nil, []any{"go"}, nil)

			// Touching the related models.
			pvUserRoles.Touch = true
			defer func() { pvUserRoles.Touch = false }()
			clock.Travel(time.Hour)
			must(t, relTouchBelongsToMany(ctx, pvUserRoles, &users[0]))
			r0, err := FindOrFail[pvRole](ctx, roles[0].ID)
			must(t, err)
			if !r0.UpdatedAt.Equal(clock.Now().Truncate(time.Second)) {
				t.Errorf("not touched: %v", r0.UpdatedAt)
			}

			n, err = pvUserRoles.Detach(ctx, &users[0])
			must(t, err)
			if n != 2 {
				t.Errorf("detached = %d", n)
			}
		})
	}
}
