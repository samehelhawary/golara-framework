package strata

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// wmIntegrationConn connects to the docker compose service of driver:
// pgsql and mysql through integrationManager, mariadb on port 3307.
func wmIntegrationConn(t *testing.T, driver string) *database.Connection {
	t.Helper()
	if driver != "mariadb" {
		return integrationManager(t, driver)
	}
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	url := "mariadb://root@127.0.0.1:3307/golara"
	if u := os.Getenv("GOLARA_DB_MARIADB_URL"); u != "" {
		url = u
	}
	cfg, err := database.ParseConnectionConfig("mariadb", map[string]any{"url": url, "driver": "mariadb", "timezone": "+00:00"})
	must(t, err)
	m := database.NewManager(database.Config{Default: "mariadb", Connections: map[string]database.ConnectionConfig{"mariadb": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() {
		database.SetDefault(prev)
		_ = m.Close()
	})
	conn, err := m.Connection()
	must(t, err)
	return conn
}

// Source: DatabaseEloquentIntegrationTest increment, fillAndInsert and
// DatabaseEloquentModelTest saveOrIgnore and push scenarios, on PostgreSQL,
// MySQL and MariaDB.
func TestIntegrationWriteMore(t *testing.T) {
	for _, driver := range []string{"pgsql", "mysql", "mariadb"} {
		t.Run(driver, func(t *testing.T) {
			conn := wmIntegrationConn(t, driver)
			ctx, log, events := wmPrepare(t, conn, driver)

			counter := wmCounter{Name: "a", Foo: 2, Bar: 5}
			other := wmCounter{Name: "b", Foo: 2}
			must(t, Create(ctx, &counter))
			must(t, Create(ctx, &other))
			events.take()
			n, err := IncrementEach(ctx, &counter, map[string]any{"foo": 3, "bar": 1}, map[string]any{"category": 4})
			if err != nil || n != 1 || counter.Foo != 5 || IsDirty(&counter, "foo") {
				t.Fatalf("IncrementEach = %d %v %+v", n, err, counter)
			}
			if f := wmFresh(ctx, t, &counter); f.Foo != 5 || f.Bar != 6 || *f.Category != 4 || wmFresh(ctx, t, &other).Foo != 2 {
				t.Errorf("fresh = %+v", f)
			}
			if got := strings.Join(events.take(), " "); got != "updating updated" {
				t.Errorf("events = %s", got)
			}

			got, err := Query[*wmCounter](ctx).IncrementOrCreate(ctx, map[string]any{"name": "b"}, IncrementOptions{Column: "foo", Step: 2})
			if err != nil || got.ID != other.ID || got.Foo != 4 {
				t.Errorf("IncrementOrCreate existing = %+v %v", got, err)
			}
			got, err = Query[*wmCounter](ctx).IncrementOrCreate(ctx, map[string]any{"name": "c"}, IncrementOptions{Column: "foo", Default: 7})
			if err != nil || !WasRecentlyCreated(got) || got.Foo != 7 {
				t.Errorf("IncrementOrCreate new = %+v %v", got, err)
			}

			// MariaDB ignores every conflict, so it cannot name the columns.
			var unique []string
			if driver == "mariadb" {
				_, err := SaveOrIgnore(ctx, &wmCounter{Name: "a"}, "name")
				if !errors.Is(err, query.ErrInsertOrIgnoreReturningUnique) {
					t.Errorf("mariadb unique columns = %v", err)
				}
			} else {
				unique = []string{"name"}
			}
			dup := wmCounter{Name: "a"}
			ok, err := SaveOrIgnore(ctx, &dup, unique...)
			fresh := wmCounter{Name: "new"}
			ok2, err2 := SaveOrIgnore(ctx, &fresh)
			if driver == "mysql" {
				if err == nil || err2 == nil {
					t.Errorf("mysql SaveOrIgnore = %v %v", err, err2)
				}
			} else if err != nil || ok || Exists(&dup) || err2 != nil || !ok2 || fresh.ID == 0 {
				t.Errorf("SaveOrIgnore = %v %v / %v %v %+v", ok, err, ok2, err2, fresh)
			}

			log.reset()
			must(t, Query[*wmUnique](ctx).FillAndInsert(ctx, map[string]any{"name": "Taylor", "role": 1}, map[string]any{"name": "Nuno"}))
			if log.count() != 1 {
				t.Errorf("FillAndInsert queries = %d", log.count())
			}
			if n, err := Query[*wmUnique](ctx).FillAndInsertOrIgnore(ctx, map[string]any{"name": "Taylor"}, map[string]any{"name": "Dries"}); err != nil || n != 1 {
				t.Errorf("FillAndInsertOrIgnore = %d %v", n, err)
			}
			id, err := Query[*wmUnique](ctx).FillAndInsertGetID(ctx, map[string]any{"name": "Chris"})
			// Insert-or-ignore may use up keys, so only the row is checked.
			if c, ok, ferr := Query[*wmUnique](ctx).Find(ctx, id); err != nil || ferr != nil || !ok || c.Name != "Chris" {
				t.Errorf("FillAndInsertGetID = %d %v %v", id, err, ferr)
			}
			us, err := Query[*wmUnique](ctx).OrderBy("id").Get(ctx)
			must(t, err)
			if len(us) != 4 || us[0].UUID == "" || us[0].UUID == us[1].UUID || us[0].Role != 1 {
				t.Errorf("unique rows = %+v", us)
			}

			parent := wmNode{Name: "parent"}
			must(t, RelSet(wmNodeRel.Children, &parent, &wmNode{Name: "c1"}, &wmNode{Name: "c2"}))
			for i := range parent.Children {
				must(t, RelSet(wmNodeRel.Parent, parent.Children[i]))
				parent.Children[i].Parent = &parent
			}
			must(t, Push(ctx, &parent))
			if n, _ := Query[*wmNode](ctx).Count(ctx); n != 3 || parent.Children[1].ID == 0 {
				t.Errorf("push = %d %+v", n, parent.Children)
			}

			d := wmDoc{Data: NewJSON(map[string]any{"a": "b"})}
			must(t, Create(ctx, &d))
			d.Data.V["a"] = "c"
			must(t, DiscardChanges(&d))
			if d.Data.V["a"] != "b" || IsDirty(&d) {
				t.Errorf("discard = %v", d.Data.V)
			}
		})
	}
}
