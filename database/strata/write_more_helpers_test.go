package strata

import (
	"context"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// The write tests (write_more.go, push.go, fill_insert.go) use counters
// (the source's EloquentTestCounter), a self-referencing node tree,
// models with a JSON cast and models with a unique string id next to an
// incrementing key (the source's ModelWithUniqueStringIds).

type wmCounter struct {
	IDModel
	Name     string
	Foo      int64
	Bar      int64
	Category *int64
	Score    float64
	Amount   Decimal[Scale2]
}

type wmNode struct {
	Model
	ID       int64
	ParentID int64
	Name     string
	Parent   *wmNode
	Children []*wmNode
}

type wmDoc struct {
	Model
	ID   int64
	Data JSON[map[string]any]
}

type wmUnique struct {
	Model
	ID         int64
	UUID       string
	Name       string
	Role       int64
	RoleString string
}

var wmNodeRel = struct {
	Parent   *Relation[*wmNode, *wmNode]
	Children *Relation[*wmNode, *wmNode]
}{
	Parent:   &Relation[*wmNode, *wmNode]{Name: "parent", Kind: BelongsTo, ForeignKey: "parent_id", One: func(m *wmNode) **wmNode { return &m.Parent }},
	Children: &Relation[*wmNode, *wmNode]{Name: "children", Kind: HasMany, ForeignKey: "parent_id", Many: func(m *wmNode) *[]*wmNode { return &m.Children }},
}

func init() {
	Register(&Meta[*wmCounter]{
		Name: "Counter", Table: "wm_counters", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		Columns: []string{"id", "name", "foo", "bar", "category", "score", "amount", "created_at", "updated_at"},
		Ptr: func(m *wmCounter, i int) any {
			return []any{&m.ID, &m.Name, &m.Foo, &m.Bar, &m.Category, &m.Score, &m.Amount, &m.CreatedAt, &m.UpdatedAt}[i]
		},
		Value: func(m *wmCounter, i int) any {
			return []any{m.ID, m.Name, m.Foo, m.Bar, m.Category, m.Score, m.Amount, m.CreatedAt, m.UpdatedAt}[i]
		},
		State: func(m *wmCounter) *State { return m.StrataState() },
	})
	Register(&Meta[*wmNode]{
		Name: "Node", Table: "wm_nodes", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns:   []string{"id", "parent_id", "name"},
		Relations: []Relationship[*wmNode]{wmNodeRel.Parent, wmNodeRel.Children},
		Ptr:       func(m *wmNode, i int) any { return []any{&m.ID, &m.ParentID, &m.Name}[i] },
		Value:     func(m *wmNode, i int) any { return []any{m.ID, m.ParentID, m.Name}[i] },
		State:     func(m *wmNode) *State { return m.StrataState() },
	})
	Register(&Meta[*wmDoc]{
		Name: "Doc", Table: "wm_docs", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "data"},
		Ptr:     func(m *wmDoc, i int) any { return []any{&m.ID, &m.Data}[i] },
		Value:   func(m *wmDoc, i int) any { return []any{m.ID, m.Data}[i] },
		State:   func(m *wmDoc) *State { return m.StrataState() },
	})
	Register(&Meta[*wmUnique]{
		Name: "Unique", Table: "wm_uniques", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		UniqueIDs: "uuid", UniqueIDColumns: []string{"uuid"},
		Columns: []string{"id", "uuid", "name", "role", "role_string"},
		Ptr: func(m *wmUnique, i int) any {
			return []any{&m.ID, &m.UUID, &m.Name, &m.Role, &m.RoleString}[i]
		},
		Value: func(m *wmUnique, i int) any { return []any{m.ID, m.UUID, m.Name, m.Role, m.RoleString}[i] },
		State: func(m *wmUnique) *State { return m.StrataState() },
	})
}

var wmTableNames = []string{"wm_counters", "wm_nodes", "wm_docs", "wm_uniques"}

// wmTables returns the DDL of the fixtures for a driver.
func wmTables(driver string) []string {
	id, ts, text, num := "integer primary key autoincrement", "datetime", "text", "numeric(10,2)"
	switch driver {
	case "pgsql":
		id, ts, text = "bigserial primary key", "timestamp", "varchar(191)"
	case "mysql", "mariadb":
		id, ts, text = "bigint unsigned auto_increment primary key", "datetime", "varchar(191)"
	}
	return []string{
		"create table wm_counters (id " + id + ", name " + text + " not null default '', foo bigint not null default 0, bar bigint not null default 0," +
			" category bigint null, score double precision not null default 0, amount " + num + " null, created_at " + ts + " null, updated_at " + ts + " null)",
		"create unique index wm_counters_name on wm_counters (name)",
		"create table wm_nodes (id " + id + ", parent_id bigint not null default 0, name " + text + " not null)",
		"create table wm_docs (id " + id + ", data " + text + " null)",
		"create table wm_uniques (id " + id + ", uuid " + text + " not null, name " + text + " not null, role bigint not null default 0, role_string " + text + " not null default '')",
		"create unique index wm_uniques_name on wm_uniques (name)",
	}
}

// wmEvents records the model events of counters.
type wmEvents struct{ got []string }

func (e *wmEvents) take() []string {
	out := e.got
	e.got = nil
	return out
}

func wmPrepare(t testing.TB, conn *database.Connection, driver string) (context.Context, *queryLog, *wmEvents) {
	t.Helper()
	clock := chrono.NewFake(time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC))
	ctx := chrono.WithClock(context.Background(), clock)
	drop := func() {
		for _, name := range wmTableNames {
			_ = conn.Statement(context.Background(), "drop table if exists "+name)
		}
	}
	drop()
	t.Cleanup(drop)
	for _, s := range wmTables(driver) {
		must(t, conn.Statement(ctx, s))
	}
	events := &wmEvents{}
	FlushEventListeners[*wmCounter]()
	t.Cleanup(FlushEventListeners[*wmCounter])
	for e := Retrieved; e < numEvents; e++ {
		if e == Retrieved {
			continue
		}
		On(e, func(_ context.Context, _ *wmCounter) error {
			events.got = append(events.got, e.String())
			return nil
		})
	}
	log := &queryLog{}
	conn.Listen(func(_ context.Context, e database.QueryExecuted) { log.sql = append(log.sql, e.SQL) })
	return ctx, log, events
}

func wmSetup(t testing.TB) (context.Context, *queryLog, *wmEvents) {
	t.Helper()
	return wmPrepare(t, setup(t), "sqlite")
}
