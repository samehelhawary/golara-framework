package strata

import (
	"context"
	"testing"
)

// Source: DatabaseEloquentHasOneThroughOfManyTest::testItEagerLoadsCorrectModels,
// testEagerLoadingWithMultipleAggregates, testHasCount and
// testItGetsCorrectResultUsingAtLeastTwoAggregatesDistinctFromId, on
// PostgreSQL and MySQL (MariaDB through GOLARA_DB_MYSQL_URL): the
// grouped aggregate subqueries must hold on strict servers.
func TestIntegrationThroughOfMany(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			conn := integrationManager(t, driver)
			ctx := context.Background()
			id := "id bigserial primary key"
			if driver == "mysql" {
				id = "id bigint unsigned auto_increment primary key"
			}
			tables := map[string]string{
				"ot_users":         id,
				"ot_intermediates": id + ", user_id bigint not null, deleted_at timestamp null",
				"ot_logins":        id + ", intermediate_id bigint not null, deleted_at timestamp null",
				"ot_states":        id + ", state varchar(20) not null, type varchar(20) not null, intermediate_id bigint not null, created_at varchar(30) not null, updated_at varchar(30) not null",
				"ot_prices":        id + ", published_at varchar(30) not null, intermediate_id bigint not null",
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
			for _, s := range []string{
				`insert into ot_users (id) values (1), (2), (3)`,
				`insert into ot_intermediates (user_id) values (1), (1), (2), (2)`,
				`insert into ot_logins (intermediate_id) values (2), (1), (3)`,
				`insert into ot_prices (intermediate_id, published_at) values (2, '2021-05-01'), (1, '2021-05-01'), (1, '2021-04-01'), (4, '2021-05-01'), (3, '2021-04-01')`,
				`insert into ot_states (state, type, intermediate_id, created_at, updated_at) values ('s', 'foo', 2, '2023-01-01', '2023-01-03'), ('s', 'foo', 1, '2023-01-01', '2023-01-02')`,
			} {
				must(t, conn.Statement(ctx, s))
			}
			users, err := Query[otUser](ctx).With("latest_login", "price", "latest_updated_latest_created_state", "foo_state").
				WithCount("latest_login").OrderBy("id").Get(ctx)
			must(t, err)
			if users[0].LatestLogin == nil || users[0].LatestLogin.ID != 2 || users[1].LatestLogin == nil || users[1].LatestLogin.ID != 3 || users[2].LatestLogin != nil {
				t.Errorf("latest = %+v %+v %+v", users[0].LatestLogin, users[1].LatestLogin, users[2].LatestLogin)
			}
			if users[0].Price == nil || users[0].Price.ID != 2 || users[1].Price == nil || users[1].Price.ID != 4 {
				t.Errorf("price = %+v %+v", users[0].Price, users[1].Price)
			}
			if users[0].LatestUpdCreated == nil || users[0].LatestUpdCreated.ID != 1 || users[0].FooState == nil || users[0].FooState.ID != 2 {
				t.Errorf("states = %+v %+v", users[0].LatestUpdCreated, users[0].FooState)
			}
			for i, want := range []int64{1, 1, 0} {
				if n, ok := AggregateInt(&users[i], "latest_login_count"); !ok || n != want {
					t.Errorf("user %d count = %d %v", i+1, n, ok)
				}
			}
			p, ok, err := otUserRel.Price.First(ctx, &users[1])
			if err != nil || !ok || p.ID != 4 {
				t.Errorf("price first = %+v %v %v", p, ok, err)
			}
			cur, err := RelIsCurrent(ctx, otUserRel.LatestLogin, &users[0], users[0].LatestLogin)
			if err != nil || !cur {
				t.Errorf("is current = %v %v", cur, err)
			}
		})
	}
}
