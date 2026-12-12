package example

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	strata "github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

func init() {
	strata.MorphAlias[*Photo]("photo")
	strata.MorphAlias[*Clip]("clip")
}

// TestGeneratedMorphRoundTrip drives the generated morph relations
// through the database: morphMany writes and eager loads, morphTo eager
// loading over two types, the latest-of-many morphOne and morphToMany
// attach with its inverse.
func TestGeneratedMorphRoundTrip(t *testing.T) {
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() { database.SetDefault(prev); _ = m.Close() })
	ctx := chrono.WithClock(context.Background(), chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)))
	ctx = strata.Unguarded(ctx)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	conn := database.Conn()
	for _, s := range []string{
		`create table photos (id integer primary key autoincrement, title text, created_at datetime, updated_at datetime)`,
		`create table clips (id integer primary key autoincrement, title text, created_at datetime, updated_at datetime)`,
		`create table reactions (id integer primary key autoincrement, reactable_type text, reactable_id integer, body text, created_at datetime, updated_at datetime)`,
		`create table covers (id integer primary key autoincrement, coverable_type text, coverable_id integer, url text, created_at datetime, updated_at datetime)`,
		`create table labels (id integer primary key autoincrement, name text, secret text, created_at datetime, updated_at datetime)`,
		`create table labelables (label_id integer, labelable_id integer, labelable_type text)`,
	} {
		must(conn.Statement(ctx, s))
	}
	queries := 0
	conn.Listen(func(context.Context, database.QueryExecuted) { queries++ })

	photo := Photo{Title: "sunset"}
	clip := Clip{Title: "intro"}
	must(strata.Create(ctx, &photo))
	must(strata.Create(ctx, &clip))
	for _, body := range []string{"wow", "nice"} {
		_, err := PhotoRel.Reactions.Create(ctx, &photo, map[string]any{ReactionColBody: body})
		must(err)
	}
	r, err := ClipRel.Reactions.Create(ctx, &clip, map[string]any{ReactionColBody: "meh"})
	must(err)
	if r.ReactableType != "clip" || r.ReactableID != clip.ID {
		t.Fatalf("created reaction %+v", r)
	}
	for _, url := range []string{"a.png", "b.png"} {
		_, err := PhotoRel.Cover.Create(ctx, &photo, map[string]any{CoverColURL: url})
		must(err)
	}

	queries = 0
	reactions, err := strata.Query[*Reaction](ctx).With(ReactionRel.Reactable).OrderBy("id").Get(ctx)
	must(err)
	if queries != 3 {
		t.Errorf("morphTo eager over two types ran %d queries, want 3", queries)
	}
	if p, ok := strata.As[*Photo](reactions[0].Reactable); !ok || p.Title != "sunset" {
		t.Errorf("reaction 1 = %+v", reactions[0].Reactable)
	}
	if c, ok := strata.As[*Clip](reactions[2].Reactable); !ok || c.Title != "intro" {
		t.Errorf("reaction 3 = %+v", reactions[2].Reactable)
	}

	photos, err := strata.Query[*Photo](ctx).With(PhotoRel.Reactions, PhotoRel.Cover).Get(ctx)
	must(err)
	if len(photos[0].Reactions) != 2 || photos[0].Cover == nil || photos[0].Cover.URL != "b.png" {
		t.Errorf("photo = %d reactions, cover %+v", len(photos[0].Reactions), photos[0].Cover)
	}

	labels := []*Label{{Name: "nature"}, {Name: "sky"}}
	for i := range labels {
		must(strata.Create(ctx, labels[i]))
	}
	must(PhotoRel.Labels.Attach(ctx, &photo, []any{labels[0].ID, labels[1].ID}))
	got, err := PhotoRel.Labels.Get(ctx, &photo)
	must(err)
	names := []string{got[0].Name, got[1].Name}
	slices.Sort(names)
	if !slices.Equal(names, []string{"nature", "sky"}) || strata.PivotOf(got[0])["labelable_type"] != "photo" {
		t.Errorf("labels = %v pivot %v", names, strata.PivotOf(got[0]))
	}
	withPhotos, err := strata.Query[*Label](ctx).With(LabelRel.Photos).OrderBy("id").Get(ctx)
	must(err)
	if len(withPhotos[0].Photos) != 1 || withPhotos[0].Photos[0].ID != photo.ID {
		t.Errorf("label photos = %+v", withPhotos[0].Photos)
	}
}
