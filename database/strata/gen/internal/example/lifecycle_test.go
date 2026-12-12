package example

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/database"
	strata "github.com/samehelhawary/golara-framework/database/strata"
)

// TestGeneratedLifecycle drives the generated Article model: ULID keys,
// mass assignment, a creating hook, soft deletes and pruning.
func TestGeneratedLifecycle(t *testing.T) {
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() { database.SetDefault(prev); _ = m.Close() })
	ctx := context.Background()
	if err := database.Conn().Statement(ctx, `create table articles (id text primary key, created_at datetime, updated_at datetime,
		deleted_at datetime, title text, views integer)`); err != nil {
		t.Fatal(err)
	}

	meta, err := strata.MetaOf[*Article]()
	if err != nil || meta.SoftDelete != "deleted_at" || meta.UniqueIDs != "ulid" || meta.KeyType != "string" || meta.Incrementing ||
		!slices.Equal(meta.Fillable, []string{"title"}) || !slices.Equal(meta.Guarded, []string{"*"}) {
		t.Fatalf("meta = %+v, %v", meta, err)
	}
	if u, _ := strata.MetaOf[*User](); !slices.Equal(u.Fillable, []string{"name", "email", "bio"}) {
		t.Errorf("user fillable = %v", u.Fillable)
	}

	// Views is not fillable, so it is ignored; the key is a lower-case ULID.
	a, err := strata.Query[*Article](ctx).Create(ctx, map[string]any{"title": "Hello", "views": 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.ID) != 26 || strings.ToLower(a.ID) != a.ID || a.Views != 0 {
		t.Errorf("created = %+v", a)
	}
	if _, err := strata.Query[*Article](ctx).Create(ctx, map[string]any{}); !errors.Is(err, errNoTitle) {
		t.Errorf("creating hook = %v", err)
	}

	b := Article{Title: "Second"}
	if err := strata.Create(ctx, &b); err != nil {
		t.Fatal(err)
	}
	if err := strata.Delete(ctx, &b); err != nil || !strata.IsTrashed(&b) {
		t.Fatalf("delete: %v", err)
	}
	if n, _ := strata.Query[*Article](ctx).Count(ctx); n != 1 {
		t.Errorf("visible = %d", n)
	}
	if n, _ := strata.Query[*Article](ctx).WithTrashed().Count(ctx); n != 2 {
		t.Errorf("with trashed = %d", n)
	}

	var names []string
	for _, p := range strata.PrunableModels() {
		names = append(names, p.Name)
	}
	if !slices.Contains(names, "Article") {
		t.Errorf("prunable models = %v", names)
	}
	if n, err := strata.Prune[*Article](ctx, strata.PruneOptions{}); err != nil || n != 1 {
		t.Errorf("prune = %d, %v", n, err)
	}
	if n, _ := strata.Query[*Article](ctx).WithTrashed().Count(ctx); n != 1 {
		t.Errorf("after prune = %d", n)
	}
}
