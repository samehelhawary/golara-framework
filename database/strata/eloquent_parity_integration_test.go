package strata

import (
	"context"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// TestIntegrationEloquentParity runs the scenarios of the slice's new
// features (chaperone, pending attributes, pivot values, pivot closure
// wheres, BelongsToMany createOrFirst) on PostgreSQL and MySQL, where a
// unique violation inside a transaction needs its savepoint.
func TestIntegrationEloquentParity(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			conn := integrationManager(t, driver)
			ctx := context.Background()
			id := "bigserial primary key"
			if driver == "mysql" {
				id = "bigint auto_increment primary key"
			}
			tables := []string{"iv_tag_user", "iv_tags", "iv_images", "iv_profiles", "iv_posts", "iv_users"}
			drop := func() {
				for _, tb := range tables {
					must(t, conn.Statement(ctx, "drop table if exists "+tb))
				}
			}
			drop()
			t.Cleanup(drop)
			for _, s := range []string{
				`create table iv_users (id ` + id + `, name varchar(100) not null)`,
				`create table iv_posts (id ` + id + `, user_id bigint not null default 0, type varchar(20) not null default '', title varchar(100) not null, parent_id bigint not null default 0)`,
				`create table iv_profiles (id ` + id + `, user_id bigint not null, bio varchar(100) not null)`,
				`create table iv_images (id ` + id + `, imageable_type varchar(20) not null, imageable_id bigint not null, url varchar(100) not null)`,
				`create table iv_tags (id ` + id + `, name varchar(100) not null unique)`,
				`create table iv_tag_user (user_id bigint not null, tag_id bigint not null, pinned integer not null default 0, primary key (user_id, tag_id))`,
			} {
				must(t, conn.Statement(ctx, s))
			}
			runEloquentParity(ctx, t, conn)
		})
	}
}

func runEloquentParity(ctx context.Context, t *testing.T, conn *database.Connection) {
	u := ivUser{Name: "taylor"}
	must(t, Create(ctx, &u))
	for _, title := range []string{"a", "b"} {
		_, err := ivUserRel.Posts.Create(ctx, &u, map[string]any{"title": title})
		must(t, err)
	}
	_, err := ivUserRel.Featured.Create(ctx, &u, map[string]any{"title": "f"})
	must(t, err)
	users, err := Query[ivUser](ctx).With("posts", "featured").WithCount("featured").Get(ctx)
	must(t, err)
	if len(users[0].Posts) != 3 || users[0].Posts[2].User != &users[0] || len(users[0].Featured) != 1 {
		t.Errorf("posts %d featured %d", len(users[0].Posts), len(users[0].Featured))
	}
	if n, _ := AggregateInt(&users[0], "featured_count"); n != 1 {
		t.Errorf("featured_count = %d", n)
	}

	pinned, err := ivUserRel.Pinned.Create(ctx, &u, map[string]any{"name": "go"})
	must(t, err)
	plain, err := RelCreateOrFirst(ctx, ivUserRel.Tags, &u, map[string]any{"name": "php"}, nil)
	must(t, err)
	tags, err := ivUserRel.Tags.Query(ctx, &u).WherePivotFunc(func(b *query.Builder) { b.Where("pinned", 1) }).Get(ctx)
	must(t, err)
	if len(tags) != 1 || tags[0].ID != pinned.ID {
		t.Errorf("pinned tags = %+v", tags)
	}
	// In a transaction: the duplicate name and the duplicate attach are
	// rejected in savepoints and the transaction goes on.
	must(t, conn.Transaction(ctx, func(ctx context.Context) error {
		got, err := RelCreateOrFirst(ctx, ivUserRel.Tags, &u, map[string]any{"name": "php"}, nil)
		if err != nil {
			return err
		}
		if got.ID != plain.ID {
			t.Errorf("createOrFirst in a transaction = %+v", got)
		}
		got, err = RelFirstOrCreate(ctx, ivUserRel.Tags, &u, map[string]any{"name": "go"}, nil)
		if err != nil {
			return err
		}
		if got.ID != pinned.ID {
			t.Errorf("firstOrCreate = %+v", got)
		}
		return nil
	}))
	n, err := ivUserRel.Pinned.Detach(ctx, &u)
	must(t, err)
	all, err := ivUserRel.Tags.Get(ctx, &u)
	must(t, err)
	if n != 1 || len(all) != 1 || !strings.EqualFold(all[0].Name, "php") {
		t.Errorf("detached %d, left %+v", n, all)
	}
}
