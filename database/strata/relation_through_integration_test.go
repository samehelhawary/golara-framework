package strata

import (
	"context"
	"testing"
)

// Source: tests/Integration/Database/EloquentHasManyThroughTest and
// EloquentHasOneOfManyTest, on PostgreSQL and MySQL.
func TestIntegrationThroughAndOfMany(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			conn := integrationManager(t, driver)
			ctx := context.Background()
			id := "id bigserial primary key"
			if driver == "mysql" {
				id = "id bigint unsigned auto_increment primary key"
			}
			tables := map[string]string{
				"th_countries": id + ", name varchar(50) not null",
				"th_users":     id + ", country_id bigint null, name varchar(50) not null, deleted_at timestamp null",
				"th_posts":     id + ", user_id bigint null, title varchar(50) not null",
				"th_comments":  id + ", post_id bigint null, body varchar(50) not null",
				"th_logins":    id + ", user_id bigint null, at varchar(50) not null",
				"th_prices":    id + ", user_id bigint null, price bigint not null, published_at varchar(50) not null",
			}
			for name, cols := range tables {
				must(t, conn.Statement(ctx, "drop table if exists "+name))
				must(t, conn.Statement(ctx, "create table "+name+" ("+cols+")"))
			}
			t.Cleanup(func() {
				for name := range tables {
					_ = conn.Statement(context.Background(), "drop table if exists "+name)
				}
			})
			for _, s := range thSeed {
				must(t, conn.Statement(ctx, s))
			}

			countries, err := Query[*thCountry](ctx).With("posts.comments", "firstPost", "anyPost").OrderBy("id").Get(ctx)
			must(t, err)
			if got := thTitles(countries[0].Posts); got != "p1,p2,p3" {
				t.Errorf("egypt posts = %s", got)
			}
			if len(countries[1].Posts) != 1 || len(countries[1].Posts[0].Comments) != 2 || countries[0].FirstPost.Title != "p1" ||
				countries[2].FirstPost != nil || countries[2].AnyPost == nil {
				t.Errorf("countries = %+v", countries)
			}
			all, err := thCountryRel.Posts.Query(ctx, countries[0]).WithTrashedParents().OrderBy("th_posts.id").Get(ctx)
			must(t, err)
			if got := thTitles(all); got != "p1,p2,p3,p5" {
				t.Errorf("with trashed = %s", got)
			}

			users, err := Query[*thUser](ctx).With("latestLogin", "th_logins", "topPrice", "cheapPrice").OrderBy("id").Get(ctx)
			must(t, err)
			if users[0].LatestLogin.ID != 3 || users[0].FirstLogin.ID != 1 || users[0].TopPrice.ID != 3 || users[0].CheapPrice.ID != 1 ||
				users[1].TopPrice.ID != 5 || users[2].LatestLogin != nil || users[2].CheapPrice == nil {
				t.Errorf("one of many = %+v / %+v / %+v", users[0], users[1], users[2])
			}
			top, ok, err := thUserRel.TopPrice.First(ctx, users[0])
			if err != nil || !ok || top.ID != 3 {
				t.Errorf("top price = %+v %v %v", top, ok, err)
			}
		})
	}
}
