package ctxdata

import (
	"context"
	"testing"
)

func resetHooks(t *testing.T) {
	t.Helper()
	ResetHooks()
	t.Cleanup(ResetHooks)
}

// Source: ContextTest::test_it_can_listen_to_the_hydrating_event
func TestHydratedHook(t *testing.T) {
	resetHooks(t)
	Hydrated(func(ctx context.Context) context.Context {
		ctx = Add(ctx, "two", 99)
		return Add(ctx, "three", 3)
	})
	ctx := Import(context.Background(), []Entry{{"one", 1}, {"two", 2}}, nil)
	if v, _ := Get(ctx, "one"); v != 1 {
		t.Errorf("one = %v", v)
	}
	if v, _ := Get(ctx, "two"); v != 99 {
		t.Errorf("two = %v", v)
	}
	if v, _ := Get(ctx, "three"); v != 3 {
		t.Errorf("three = %v", v)
	}
}

// Source: ContextTest::test_it_can_listen_to_the_dehydrated_event,
// test_it_can_modify_context_while_dehydrating_without_impacting_global_instance
func TestDehydratingHook(t *testing.T) {
	resetHooks(t)
	Dehydrating(func(ctx context.Context) context.Context {
		ctx = Add(ctx, "one", 99)
		return AddHidden(ctx, "secret", "s")
	})
	Dehydrating(func(context.Context) context.Context { return nil }) // keeps ctx
	ctx := Add(context.Background(), "one", 1)
	data, hidden := Export(ctx)
	if v, _ := Get(ctx, "one"); v != 1 {
		t.Errorf("caller's context changed: %v", v)
	}
	if len(data) != 1 || data[0] != (Entry{"one", 99}) || len(hidden) != 1 || hidden[0] != (Entry{"secret", "s"}) {
		t.Errorf("exported %v %v", data, hidden)
	}
	b, err := Dehydrate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	back, err := Hydrate(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := Get(back, "one"); v != 99 {
		t.Errorf("hydrated one = %v", v)
	}
}

// Source: ContextTest::test_dehydrate_returns_null_when_empty,
// test_hydrating_null_triggers_hydrating_event,
// ContextIntegrationTest::test_it_can_hydrate_null
func TestHydrateNullRunsHooks(t *testing.T) {
	resetHooks(t)
	if data, hidden := Export(context.Background()); data != nil || hidden != nil {
		t.Errorf("empty export = %v %v", data, hidden)
	}
	called := 0
	Hydrated(func(ctx context.Context) context.Context { called++; return ctx })
	ctx, err := Hydrate(Add(context.Background(), "kept", 1), nil)
	if err != nil || called != 1 || !Has(ctx, "kept") {
		t.Errorf("Hydrate(nil): called %d, %v", called, err)
	}
	// Import replaces the data, as the source's hydrate flushes first.
	ctx = Import(Add(context.Background(), "old", 1), nil, nil)
	if called != 2 || !IsEmpty(ctx) {
		t.Errorf("Import(nil): called %d, %v", called, All(ctx))
	}
}
