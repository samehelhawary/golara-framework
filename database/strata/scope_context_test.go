package strata

import (
	"context"
	"strings"
	"testing"
)

type tenantKey struct{}

func withTenant(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, tenantKey{}, id)
}

type scProject struct {
	IDModel
	Tenant     string
	Name       string
	TasksCount int64
	Tasks      []*scTask
}

type scTask struct {
	IDModel
	ProjectID int64
	Tenant    string
}

var scProjectTasks = &Relation[*scProject, *scTask]{Name: "tasks", Kind: HasMany, ForeignKey: "project_id", Many: func(m *scProject) *[]*scTask { return &m.Tasks }}

func init() {
	Register(&Meta[*scProject]{
		Name: "ScProject", Table: "sc_projects", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns:  []string{"id", "tenant", "name", "tasks_count"},
		ReadOnly: []string{"tasks_count"},
		Ptr: func(m *scProject, i int) any {
			return []any{&m.ID, &m.Tenant, &m.Name, &m.TasksCount}[i]
		},
		Value:     func(m *scProject, i int) any { return []any{m.ID, m.Tenant, m.Name, m.TasksCount}[i] },
		Model:     func(m *scProject) *Model { return &m.Model },
		Relations: []Relationship[*scProject]{scProjectTasks},
	})
	Register(&Meta[*scTask]{
		Name: "ScTask", Table: "sc_tasks", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns: []string{"id", "project_id", "tenant"},
		Ptr: func(m *scTask, i int) any {
			return []any{&m.ID, &m.ProjectID, &m.Tenant}[i]
		},
		Value: func(m *scTask, i int) any { return []any{m.ID, m.ProjectID, m.Tenant}[i] },
		Model: func(m *scTask) *Model { return &m.Model },
	})
}

// A context scope reads the tenant from the context of the call that runs
// the query, in reads, writes, has-subqueries and aggregates.
func TestGlobalScopeContext(t *testing.T) {
	conn := setup(t)
	ctx := context.Background()
	must(t, conn.Statement(ctx, `create table sc_projects (id integer primary key autoincrement, tenant text, name text)`))
	must(t, conn.Statement(ctx, `create table sc_tasks (id integer primary key autoincrement, project_id integer, tenant text)`))
	must(t, conn.Statement(ctx, `insert into sc_projects (tenant, name) values ('a', 'a1'), ('a', 'a2'), ('b', 'b1')`))
	// Project a1 has a task of tenant a and one of tenant b (bad data the
	// scope hides); b1 has one of tenant b.
	must(t, conn.Statement(ctx, `insert into sc_tasks (project_id, tenant) values (1, 'a'), (1, 'b'), (3, 'b')`))

	scope := func(ctx context.Context, col string, where func(string, any)) {
		if id, ok := ctx.Value(tenantKey{}).(string); ok {
			where(col, id)
		}
	}
	AddGlobalScopeContext("tenant", func(ctx context.Context, q *Q[*scProject]) {
		scope(ctx, "sc_projects.tenant", func(c string, v any) { q.Where(c, v) })
	})
	AddGlobalScopeContext("tenant", func(ctx context.Context, q *Q[*scTask]) {
		scope(ctx, "sc_tasks.tenant", func(c string, v any) { q.Where(c, v) })
	})
	t.Cleanup(FlushGlobalScopes[*scProject])
	t.Cleanup(FlushGlobalScopes[*scTask])
	if !HasGlobalScope[*scProject]("tenant") {
		t.Fatal("scope not registered")
	}

	a, b := withTenant(ctx, "a"), withTenant(ctx, "b")
	if n, err := Query[*scProject](ctx).Count(a); err != nil || n != 2 {
		t.Fatalf("count a = %d, %v", n, err)
	}
	// The context of the call wins over the one of Query.
	if ps, err := Query[*scProject](a).Get(b); err != nil || len(ps) != 1 || ps[0].Name != "b1" {
		t.Fatalf("get b = %v, %v", ps, err)
	}
	if n, err := Query[*scProject](ctx).Count(ctx); err != nil || n != 3 {
		t.Fatalf("no tenant = %d, %v", n, err)
	}
	if sql, err := Query[*scProject](a).ToSQL(); err != nil || !strings.Contains(sql, `"sc_projects"."tenant" = ?`) {
		t.Fatalf("to sql = %s, %v", sql, err)
	}
	// Has-subqueries and aggregates scope the related model with the
	// parent query's context.
	if ps, err := Query[*scProject](b).WhereHas("tasks").Get(b); err != nil || len(ps) != 1 || ps[0].Name != "b1" {
		t.Fatalf("has (b) = %v, %v", ps, err)
	}
	ps, err := Query[*scProject](a).WithCount("tasks").OrderBy("id").Get(a)
	if err != nil || len(ps) != 2 || ps[0].TasksCount != 1 || ps[1].TasksCount != 0 {
		t.Fatalf("with count (a) = %+v, %v", ps, err)
	}
	// Eager loads and relation queries run with the call's context.
	ps, err = Query[*scProject](a).With("tasks").OrderBy("id").Get(a)
	if err != nil || len(ps[0].Tasks) != 1 || ps[0].Tasks[0].Tenant != "a" {
		t.Fatalf("eager (a) = %+v, %v", ps, err)
	}
	// Writes are scoped too.
	if n, err := Query[*scProject](ctx).Update(b, map[string]any{"name": "renamed"}); err != nil || n != 1 {
		t.Fatalf("update b = %d, %v", n, err)
	}
	// WithoutGlobalScopes still removes it.
	if n, err := Query[*scProject](a).WithoutGlobalScopes("tenant").Count(a); err != nil || n != 3 {
		t.Fatalf("without = %d, %v", n, err)
	}
}
