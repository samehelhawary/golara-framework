package strata

import (
	"strings"
	"testing"
)

// ntTicket has a nullable belongsTo foreign key: a ticket without an
// agent.
type ntTicket struct {
	IDModel
	AgentID *int64
	Title   string
	Agent   *ivUser
}

var ntTicketAgent = &Relation[*ntTicket, *ivUser]{Name: "agent", Kind: BelongsTo, ForeignKey: "agent_id", OwnerKey: "id", One: func(m *ntTicket) **ivUser { return &m.Agent }}

func init() {
	Register(&Meta[*ntTicket]{
		Name: "Ticket", Table: "nt_tickets", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "agent_id", "title"}, Guarded: []string{},
		Relations: []Relationship[*ntTicket]{ntTicketAgent},
		Ptr:       func(m *ntTicket, i int) any { return []any{&m.ID, &m.AgentID, &m.Title}[i] },
		Value:     func(m *ntTicket, i int) any { return []any{m.ID, m.AgentID, m.Title}[i] },
		Model:     func(m *ntTicket) *Model { return &m.Model },
	})
}

// Source: BelongsTo::getResults and getEagerModelKeys: a NULL foreign
// key loads no model and runs no query, lazily or eagerly; eager loading
// binds only the keys that are not NULL.
func TestBelongsToNullKeyRunsNoQuery(t *testing.T) {
	ctx, log, u := ivSetup(t)
	meta, err := MetaOf[*ntTicket]()
	must(t, err)
	conn, err := meta.conn(ctx)
	must(t, err)
	must(t, conn.Statement(ctx, `create table nt_tickets (id integer primary key autoincrement, agent_id integer, title text not null)`))
	must(t, Create(ctx, &ntTicket{Title: "open"}))
	must(t, Create(ctx, &ntTicket{Title: "assigned", AgentID: &u.ID}))
	must(t, Create(ctx, &ntTicket{Title: "unassigned"}))

	tk, ok, err := Query[*ntTicket](ctx).Where("title", "open").First(ctx)
	must(t, err)
	if !ok || tk.AgentID != nil {
		t.Fatalf("ticket = %+v, %v", tk, ok)
	}
	none := func(name string, fn func() error) {
		t.Helper()
		log.reset()
		if err := fn(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if log.count() != 0 {
			t.Errorf("%s ran %q, want no query", name, log.sql)
		}
		if tk.Agent != nil {
			t.Errorf("%s: agent = %+v, want nil", name, tk.Agent)
		}
	}

	// Lazy.
	none("First", func() error {
		a, found, err := ntTicketAgent.First(ctx, tk)
		if found || a != nil {
			t.Errorf("First = %+v, %v; want nil, false", a, found)
		}
		return err
	})
	none("Get", func() error {
		got, err := ntTicketAgent.Get(ctx, tk)
		if got == nil || len(got) != 0 {
			t.Errorf("Get = %#v, want an empty slice", got)
		}
		return err
	})
	none("Load", func() error { return Load(ctx, tk, ntTicketAgent) })
	if !RelLoaded(ntTicketAgent, tk) {
		t.Error("Load did not mark the relation loaded")
	}
	none("LoadMissing", func() error {
		must(t, UnsetRelation(tk))
		return LoadMissing(ctx, tk, "agent")
	})

	// Eager, every key NULL: only the tickets query runs.
	log.reset()
	open, err := Query[*ntTicket](ctx).WhereNull("agent_id").With(ntTicketAgent).Get(ctx)
	must(t, err)
	if len(open) != 2 || log.count() != 1 {
		t.Fatalf("got %d tickets with queries %q, want 2 with one query", len(open), log.sql)
	}
	for _, o := range open {
		if o.Agent != nil || !RelLoaded(ntTicketAgent, o) {
			t.Errorf("ticket %d agent = %+v, loaded %v", o.ID, o.Agent, RelLoaded(ntTicketAgent, o))
		}
	}
	log.reset()
	must(t, LoadMany(ctx, open, "agent"))
	if log.count() != 0 {
		t.Errorf("LoadMany ran %q, want no query", log.sql)
	}

	// Eager, NULL and non-NULL keys mixed: one query for the one key.
	log.reset()
	all, err := Query[*ntTicket](ctx).OrderBy("id").With(ntTicketAgent).Get(ctx)
	must(t, err)
	if log.count() != 2 {
		t.Fatalf("queries = %q, want 2", log.sql)
	}
	if q := log.sql[1]; !strings.Contains(q, `"iv_users"."id" in (?)`) {
		t.Errorf("eager query = %q, want one bound key", q)
	}
	if len(all) != 3 || all[0].Agent != nil || all[1].Agent == nil || all[1].Agent.ID != u.ID || all[2].Agent != nil {
		t.Errorf("tickets = %+v", all)
	}
	// A non-NULL key still queries lazily.
	log.reset()
	a, found, err := ntTicketAgent.First(ctx, all[1])
	must(t, err)
	if !found || a.ID != u.ID || log.count() != 1 {
		t.Errorf("First = %+v, %v with queries %q", a, found, log.sql)
	}
}
