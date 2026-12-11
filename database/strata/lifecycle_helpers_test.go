package strata

import (
	"context"
	"errors"
	"testing"
	"time"
)

// testPost soft deletes, declares hook methods and is prunable.
type testPost struct {
	Model
	ID        int64
	Title     string
	Votes     int64
	DeletedAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// testDoc has unique IDs in two columns and is totally guarded.
type testDoc struct {
	Model
	ID        string
	Ref       string
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// testLog is mass prunable and does not soft delete.
type testLog struct {
	Model
	ID  int64
	Msg string
}

// hookLog records the hook methods of testPost.
var hookLog []string

// errHalt is returned by the hooks of models titled "halt-<event>".
var errHalt = errors.New("halted")

func (p *testPost) hook(event string) error {
	hookLog = append(hookLog, "hook:"+event)
	if p.Title == "halt-"+event {
		return errHalt
	}
	return nil
}

func (p *testPost) Retrieved(context.Context) error     { return p.hook("retrieved") }
func (p *testPost) Creating(context.Context) error      { return p.hook("creating") }
func (p *testPost) Created(context.Context) error       { return p.hook("created") }
func (p *testPost) Updating(context.Context) error      { return p.hook("updating") }
func (p *testPost) Updated(context.Context) error       { return p.hook("updated") }
func (p *testPost) Saving(context.Context) error        { return p.hook("saving") }
func (p *testPost) Saved(context.Context) error         { return p.hook("saved") }
func (p *testPost) Deleting(context.Context) error      { return p.hook("deleting") }
func (p *testPost) Deleted(context.Context) error       { return p.hook("deleted") }
func (p *testPost) Trashed(context.Context) error       { return p.hook("trashed") }
func (p *testPost) Restoring(context.Context) error     { return p.hook("restoring") }
func (p *testPost) Restored(context.Context) error      { return p.hook("restored") }
func (p *testPost) Replicating(context.Context) error   { return p.hook("replicating") }
func (p *testPost) ForceDeleting(context.Context) error { return p.hook("forceDeleting") }
func (p *testPost) ForceDeleted(context.Context) error  { return p.hook("forceDeleted") }

// pruned counts the Pruning hook calls of testPost.
var pruned int

// Prunable prunes the posts with negative votes.
func (*testPost) Prunable(q *Q[*testPost]) *Q[*testPost] { return q.Where("votes", "<", 0) }

func (p *testPost) Pruning(context.Context) error {
	pruned++
	if p.Title == "halt-pruning" {
		return errHalt
	}
	return nil
}

func (*testPost) PrunableChunkSize() int { return 2 }

// MassPrunable prunes the logs whose message is "old".
func (*testLog) MassPrunable(q *Q[*testLog]) *Q[*testLog] { return q.Where("msg", "old") }

func init() {
	Register(&Meta[*testPost]{
		Name: "Post", Table: "posts", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		SoftDelete: "deleted_at", Fillable: []string{"title"}, Guarded: []string{"*"},
		Columns: []string{"id", "title", "votes", "deleted_at", "created_at", "updated_at"},
		Ptr: func(m *testPost, i int) any {
			switch i {
			case 0:
				return &m.ID
			case 1:
				return &m.Title
			case 2:
				return &m.Votes
			case 3:
				return &m.DeletedAt
			case 4:
				return &m.CreatedAt
			case 5:
				return &m.UpdatedAt
			}
			return nil
		},
		Value: func(m *testPost, i int) any {
			switch i {
			case 0:
				return m.ID
			case 1:
				return m.Title
			case 2:
				return m.Votes
			case 3:
				return m.DeletedAt
			case 4:
				return m.CreatedAt
			case 5:
				return m.UpdatedAt
			}
			return nil
		},
		State: func(m *testPost) *State { return m.StrataState() },
	})
	Register(&Meta[*testDoc]{
		Name: "Doc", Table: "docs", PrimaryKey: "id", KeyType: "string",
		Timestamps: true, CreatedAt: "created_at", UpdatedAt: "updated_at", Track: true,
		UniqueIDs: "uuid", UniqueIDColumns: []string{"id", "ref"}, Guarded: []string{"*"},
		Columns: []string{"id", "ref", "name", "created_at", "updated_at"},
		Ptr: func(m *testDoc, i int) any {
			switch i {
			case 0:
				return &m.ID
			case 1:
				return &m.Ref
			case 2:
				return &m.Name
			case 3:
				return &m.CreatedAt
			case 4:
				return &m.UpdatedAt
			}
			return nil
		},
		Value: func(m *testDoc, i int) any {
			switch i {
			case 0:
				return m.ID
			case 1:
				return m.Ref
			case 2:
				return m.Name
			case 3:
				return m.CreatedAt
			case 4:
				return m.UpdatedAt
			}
			return nil
		},
		State: func(m *testDoc) *State { return m.StrataState() },
	})
	Register(&Meta[*testLog]{
		Name: "Log", Table: "logs", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Columns: []string{"id", "msg"},
		Ptr: func(m *testLog, i int) any {
			if i == 0 {
				return &m.ID
			}
			return &m.Msg
		},
		Value: func(m *testLog, i int) any {
			if i == 0 {
				return m.ID
			}
			return m.Msg
		},
		State: func(m *testLog) *State { return m.StrataState() },
	})
}

// setupLifecycle is setup plus the posts, docs and logs tables, with the
// hook log and listeners reset.
func setupLifecycle(t *testing.T) {
	t.Helper()
	conn := setup(t)
	ctx := context.Background()
	for _, s := range []string{
		`create table posts (id integer primary key autoincrement, title text not null default '', votes integer not null default 0,
			deleted_at datetime, created_at datetime, updated_at datetime)`,
		`create unique index posts_title on posts (title)`,
		`create table docs (id text primary key, ref text not null, name text not null, created_at datetime, updated_at datetime)`,
		`create table logs (id integer primary key autoincrement, msg text not null)`,
	} {
		if err := conn.Statement(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	hookLog = nil
	pruned = 0
	FlushEventListeners[*testPost]()
	FlushGlobalScopes[*testUser]()
	t.Cleanup(func() {
		FlushEventListeners[*testPost]()
		FlushEventListeners[*testUser]()
		FlushGlobalScopes[*testUser]()
		FlushGlobalScopes[*testPost]()
	})
}

// takeLog returns the hook log and clears it.
func takeLog() []string {
	out := hookLog
	hookLog = nil
	return out
}
