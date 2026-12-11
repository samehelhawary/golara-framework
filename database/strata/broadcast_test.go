package strata

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// bcPost broadcasts; bcPlain is the same model without broadcasting.
type bcPost struct {
	Model
	ID        int64
	Title     string
	DeletedAt *time.Time
}

type bcPlain struct {
	Model
	ID    int64
	Title string
}

func (p *bcPost) BroadcastOn(event string) []string {
	if p.Title == "silent" {
		return nil
	}
	return []string{ModelChannel(p), "posts"}
}

func (p *bcPost) BroadcastAs(event string) string {
	if p.Title == "named" {
		return "post." + event
	}
	return ""
}

func (p *bcPost) BroadcastWith(event string) map[string]any {
	return map[string]any{"title": p.Title}
}

func (*bcPost) BroadcastConnection() string { return "pusher" }
func (*bcPost) BroadcastQueue() string      { return "broadcasts" }
func (*bcPost) BroadcastAfterCommit() bool  { return true }

func init() {
	cols := []string{"id", "title", "deleted_at"}
	Register(&Meta[*bcPost]{
		Name: "BcPost", Table: "bc_posts", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		SoftDelete: "deleted_at", Guarded: []string{"*"}, Columns: cols, Track: true,
		Ptr: func(m *bcPost, i int) any {
			return [](any){&m.ID, &m.Title, &m.DeletedAt}[i]
		},
		Value: func(m *bcPost, i int) any {
			return [](any){m.ID, m.Title, m.DeletedAt}[i]
		},
		State: func(m *bcPost) *State { return m.StrataState() },
	})
	Register(&Meta[*bcPlain]{
		Name: "BcPlain", Table: "bc_plain", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Guarded: []string{"*"}, Columns: []string{"id", "title"}, Track: true,
		Ptr:   func(m *bcPlain, i int) any { return [](any){&m.ID, &m.Title}[i] },
		Value: func(m *bcPlain, i int) any { return [](any){m.ID, m.Title}[i] },
		State: func(m *bcPlain) *State { return m.StrataState() },
	})
}

func bcSetup(t *testing.T) (context.Context, *[]ModelBroadcast) {
	t.Helper()
	conn := setup(t)
	ctx := context.Background()
	must(t, conn.Statement(ctx, "create table bc_posts (id integer primary key autoincrement, title text not null, deleted_at datetime)"))
	must(t, conn.Statement(ctx, "create table bc_plain (id integer primary key autoincrement, title text not null)"))
	var got []ModelBroadcast
	prev := SetModelBroadcaster(func(_ context.Context, b ModelBroadcast) error {
		got = append(got, b)
		return nil
	})
	t.Cleanup(func() { SetModelBroadcaster(prev) })
	return ctx, &got
}

func broadcastNames(bs []ModelBroadcast) []string {
	out := make([]string, len(bs))
	for i, b := range bs {
		out[i] = b.Name
	}
	return out
}

func TestModelBroadcasting(t *testing.T) {
	ctx, got := bcSetup(t)
	p := bcPost{Title: "a"}
	must(t, Save(ctx, &p))
	p.Title = "b"
	must(t, Save(ctx, &p))
	must(t, Delete(ctx, &p))
	must(t, Restore(ctx, &p)) // restoring saves: updated, then restored, as in the source
	must(t, ForceDelete(ctx, &p))
	want := []string{"BcPostCreated", "BcPostUpdated", "BcPostTrashed", "BcPostDeleted", "BcPostUpdated", "BcPostRestored", "BcPostDeleted"}
	if !slices.Equal(broadcastNames(*got), want) {
		t.Fatalf("broadcasts %v, want %v", broadcastNames(*got), want)
	}
	b := (*got)[0]
	if b.Event != "created" || !slices.Equal(b.Channels, []string{"BcPost.1", "posts"}) ||
		b.Payload["title"] != "a" || b.Model != &p ||
		b.Connection != "pusher" || b.Queue != "broadcasts" || !b.AfterCommit {
		t.Fatalf("broadcast %+v", b)
	}
}

func TestModelBroadcastingSkips(t *testing.T) {
	ctx, got := bcSetup(t)
	must(t, Save(ctx, &bcPost{Title: "silent"}))
	must(t, Save(WithoutBroadcasting(ctx), &bcPost{Title: "off"}))
	must(t, Save(WithoutEvents(ctx), &bcPost{Title: "quiet"}))
	must(t, Save(ctx, &bcPlain{Title: "plain"}))
	if len(*got) != 0 {
		t.Fatalf("broadcast %v", broadcastNames(*got))
	}
	n := bcPost{Title: "named"}
	must(t, Save(ctx, &n))
	if !slices.Equal(broadcastNames(*got), []string{"post.created"}) {
		t.Fatalf("named %v", broadcastNames(*got))
	}

	// The broadcaster's error fails the operation, like a listener's.
	boom := errors.New("boom")
	SetModelBroadcaster(func(context.Context, ModelBroadcast) error { return boom })
	if err := Save(ctx, &bcPost{Title: "x"}); !errors.Is(err, boom) {
		t.Fatalf("broadcaster error %v", err)
	}

	// Without a broadcaster nothing is sent.
	if SetModelBroadcaster(nil) == nil {
		t.Fatal("previous broadcaster not returned")
	}
	if SetModelBroadcaster(nil) != nil {
		t.Fatal("nil broadcaster returned")
	}
	must(t, Save(ctx, &bcPost{Title: "none"}))
}

func TestBroadcastHelpers(t *testing.T) {
	if studlyEvent("") != "" || studlyEvent("Created") != "Created" || studlyEvent("updated") != "Updated" {
		t.Fatal("studlyEvent")
	}
	if isBroadcaster[*bcPlain]() || !isBroadcaster[*bcPost]() {
		t.Fatal("isBroadcaster")
	}
	if err := broadcastModel(context.Background(), Saving, &bcPost{}); err != nil {
		t.Fatal(err)
	}
}
