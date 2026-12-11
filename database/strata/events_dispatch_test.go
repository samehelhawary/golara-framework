package strata

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/samehelhawary/golara-framework/events"
)

type benchFireModel struct{ ID int64 }

// BenchmarkFireNoListeners is a model event that nothing listens to, the
// cost every save pays.
func BenchmarkFireNoListeners(b *testing.B) {
	b.ReportAllocs()
	ctx := context.WithValue(context.Background(), struct{ k int }{1}, 1)
	m := &benchFireModel{ID: 1}
	for b.Loop() {
		if err := fire(ctx, Saving, m); err != nil {
			b.Fatal(err)
		}
	}
}

// Model events are also dispatched by name through the event dispatcher,
// the source framework's "eloquent.created: App\Models\User" events, so
// wildcard listeners, Event::fake and Defer see them.
func TestModelEventsThroughDispatcher(t *testing.T) {
	setupLifecycle(t)
	d := events.New()
	ctx := events.WithDispatcher(context.Background(), d)
	var log []string
	events.ListenName(d, "eloquent.*", func(_ context.Context, name string, payload any) error {
		p, ok := payload.(*testPost)
		if !ok {
			t.Errorf("%s payload %T", name, payload)
		}
		log = append(log, name+" "+p.Title)
		return nil
	})
	p := testPost{Title: "a"}
	must(t, Create(ctx, &p))
	want := []string{
		"eloquent.saving: strata.testPost a", "eloquent.creating: strata.testPost a",
		"eloquent.created: strata.testPost a", "eloquent.saved: strata.testPost a",
	}
	if !slices.Equal(log, want) {
		t.Errorf("log = %q", log)
	}
	log = nil
	if _, _, err := Find[*testPost](ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(log, []string{"eloquent.retrieved: strata.testPost a"}) {
		t.Errorf("retrieved: %q", log)
	}
	// Without a dispatcher listening nothing is dispatched.
	log = nil
	must(t, Save(context.Background(), &p))
	if len(log) != 0 {
		t.Errorf("default dispatcher saw %q", log)
	}
}

// A listener error on an "-ing" event cancels the operation, as returning
// false does in the source.
func TestModelEventDispatcherHalts(t *testing.T) {
	setupLifecycle(t)
	d := events.New()
	ctx := events.WithDispatcher(context.Background(), d)
	stop := errors.New("no")
	events.ListenName(d, "eloquent.creating: strata.testPost", func(context.Context, string, any) error { return stop })
	p := testPost{Title: "b"}
	if err := Create(ctx, &p); !errors.Is(err, stop) || Exists(&p) {
		t.Fatalf("err = %v, exists = %v", err, Exists(&p))
	}
	// WithoutEvents silences the dispatcher too.
	if err := Create(WithoutEvents(ctx), &p); err != nil || !Exists(&p) {
		t.Fatalf("quiet create: %v", err)
	}
}

func TestModelEventsFaked(t *testing.T) {
	setupLifecycle(t)
	d := events.New()
	f := events.Fake(t, d)
	p := testPost{Title: "c"}
	must(t, Create(events.WithDispatcher(context.Background(), d), &p))
	f.AssertDispatchedName(t, "eloquent.created: strata.testPost", 1)
	f.AssertNotDispatchedName(t, "eloquent.deleted: strata.testPost")
}

// Source: DeferEventsTest::testDeferModelEvents, testDeferMultipleModelEvents,
// testDeferSpecificModelEvents. Model events reach dispatcher listeners
// after the deferred callback; the model's own hooks and On listeners
// are not dispatcher listeners and run at once.
func TestDeferModelEvents(t *testing.T) {
	setupLifecycle(t)
	d := events.New()
	ctx := events.WithDispatcher(context.Background(), d)
	var log []string
	events.ListenName(d, "eloquent.saved: strata.testPost", func(context.Context, string, any) error {
		log = append(log, "saved")
		return nil
	})
	events.ListenName(d, "eloquent.creating: strata.testPost", func(context.Context, string, any) error {
		log = append(log, "creating")
		return nil
	})
	err := d.Defer(ctx, func(ctx context.Context) error {
		p := testPost{Title: "d"}
		if err := Create(ctx, &p); err != nil {
			return err
		}
		log = append(log, "callback")
		return nil
	})
	must(t, err)
	if want := []string{"callback", "creating", "saved"}; !slices.Equal(log, want) {
		t.Errorf("deferred all: %q", log)
	}
	log = nil
	err = d.Defer(ctx, func(ctx context.Context) error {
		p := testPost{Title: "e"}
		if err := Create(ctx, &p); err != nil {
			return err
		}
		log = append(log, "callback")
		return nil
	}, events.Name("eloquent.saved: strata.testPost"))
	must(t, err)
	if want := []string{"creating", "callback", "saved"}; !slices.Equal(log, want) {
		t.Errorf("deferred saved only: %q", log)
	}
}
