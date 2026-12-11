package example

import (
	"context"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	strata "github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// exampleDB opens an in-memory SQLite default connection with the
// tables, and returns a context with a fake clock.
func exampleDB(t *testing.T, tables ...string) context.Context {
	t.Helper()
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() { database.SetDefault(prev); _ = m.Close() })
	ctx := chrono.WithClock(context.Background(), chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)))
	for _, s := range tables {
		if err := database.Conn().Statement(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	return ctx
}

// TestGeneratedThroughAndOfMany drives the generated through and
// one-of-many relations: eager loads with a query count, a relation
// query and withDefault.
func TestGeneratedThroughAndOfMany(t *testing.T) {
	ctx := exampleDB(t,
		`create table regions (id integer primary key autoincrement, name text, created_at datetime, updated_at datetime)`,
		`create table stores (id integer primary key autoincrement, region_id integer, name text, created_at datetime, updated_at datetime)`,
		`create table sales (id integer primary key autoincrement, store_id integer, amount integer, created_at datetime, updated_at datetime)`,
	)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	north, empty := Region{Name: "north"}, Region{Name: "empty"}
	must(strata.Create(ctx, &north))
	must(strata.Create(ctx, &empty))
	for _, name := range []string{"a", "b"} {
		store := Store{RegionID: north.ID, Name: name}
		must(strata.Create(ctx, &store))
		for _, amount := range []int64{5, 50, 20} {
			must(strata.Create(ctx, &Sale{StoreID: store.ID, Amount: amount}))
		}
	}

	queries := 0
	database.Conn().Listen(func(context.Context, database.QueryExecuted) { queries++ })
	regions, err := strata.Query[*Region](ctx).With(RegionRel.Sales, RegionRel.FirstSale).OrderBy(RegionColID).Get(ctx)
	must(err)
	if queries != 3 {
		t.Errorf("%d queries, want 3", queries)
	}
	if len(regions[0].Sales) != 6 || len(regions[1].Sales) != 0 {
		t.Errorf("sales %d / %d", len(regions[0].Sales), len(regions[1].Sales))
	}
	if regions[0].FirstSale == nil || regions[0].FirstSale.Amount != 5 || regions[1].FirstSale == nil || strata.Exists(regions[1].FirstSale) {
		t.Errorf("first sale %+v / default %+v", regions[0].FirstSale, regions[1].FirstSale)
	}
	big, err := RegionRel.Sales.Query(ctx, &north).Where(SaleColAmount, ">", 10).Count(ctx)
	if err != nil || big != 4 {
		t.Errorf("big sales = %d, %v", big, err)
	}

	queries = 0
	stores, err := strata.Query[*Store](ctx).With("latestSale", "biggestSale").OrderBy(StoreColID).Get(ctx)
	must(err)
	if queries != 3 {
		t.Errorf("%d queries, want 3", queries)
	}
	for _, s := range stores {
		if s.LatestSale == nil || s.LatestSale.Amount != 20 || s.BiggestSale == nil || s.BiggestSale.Amount != 50 {
			t.Errorf("store %s: latest %+v biggest %+v", s.Name, s.LatestSale, s.BiggestSale)
		}
	}
	latest, ok, err := StoreRel.LatestSale.First(ctx, stores[1])
	if err != nil || !ok || latest.ID != 6 {
		t.Errorf("latest sale = %+v %v %v", latest, ok, err)
	}

	// One of many through the stores: the region's latest sale is the
	// last one created, its biggest the newer 50 (ties broken on the
	// key).
	queries = 0
	regions, err = strata.Query[*Region](ctx).With(RegionRel.LatestSale, RegionRel.BiggestSale).OrderBy(RegionColID).Get(ctx)
	must(err)
	if queries != 3 {
		t.Errorf("%d queries, want 3", queries)
	}
	if regions[0].LatestSale == nil || regions[0].LatestSale.ID != 6 || regions[0].BiggestSale == nil || regions[0].BiggestSale.ID != 5 ||
		regions[1].LatestSale != nil || regions[1].BiggestSale != nil {
		t.Errorf("region latest %+v biggest %+v / %+v %+v", regions[0].LatestSale, regions[0].BiggestSale, regions[1].LatestSale, regions[1].BiggestSale)
	}
	biggest, ok, err := RegionRel.BiggestSale.First(ctx, &north)
	if err != nil || !ok || biggest.ID != 5 {
		t.Errorf("biggest sale = %+v %v %v", biggest, ok, err)
	}
	withLatest, err := strata.Query[*Region](ctx).Has(RegionRel.LatestSale).Count(ctx)
	if err != nil || withLatest != 1 {
		t.Errorf("regions with a latest sale = %d, %v", withLatest, err)
	}
}
