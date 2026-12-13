package foundation

import (
	"bytes"
	"context"
	stderrors "errors"
	"sync/atomic"
	"testing"

	"github.com/samehelhawary/golara-framework/concurrency"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// Work deferred in a request runs after the response, and is dropped when
// the response is an error unless it was deferred with DeferAlways.
func TestDeferWaitsForTheResponse(t *testing.T) {
	var ran atomic.Int32
	var during atomic.Int32 // what had run when the handler returned
	var sawApp atomic.Bool
	var app *App
	app, _ = httpApp(t, func(r *routing.Router) {
		r.Get("/ok", func(c *http.Ctx) error {
			app.Defer(c, func(ctx context.Context) error {
				sawApp.Store(FromContext(ctx) == app && ctx.Err() == nil)
				ran.Add(1)
				return nil
			})
			// concurrency.Defer goes the same way.
			concurrency.Defer(WithApp(c, app), func(context.Context) error { ran.Add(10); return nil })
			app.Defer(c, func(context.Context) error { ran.Add(100); return nil }, DeferName("gone"))
			app.ForgetDeferred(c, "gone")
			if err := app.WaitDeferred(c); err != nil {
				return err
			}
			during.Store(ran.Load())
			return c.String(200, "ok")
		})
		r.Get("/fail", func(c *http.Ctx) error {
			app.Defer(c, func(context.Context) error { ran.Add(1); return nil })
			app.Defer(c, func(context.Context) error { ran.Add(1000); return nil }, DeferAlways())
			return c.String(500, "no")
		})
	})

	if w := do(app, "GET", "/ok"); w.Code != 200 {
		t.Fatalf("status = %d", w.Code)
	}
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if during.Load() != 0 {
		t.Errorf("deferred work ran before the response: %d", during.Load())
	}
	if ran.Load() != 11 {
		t.Errorf("ran = %d, want 11", ran.Load())
	}
	if !sawApp.Load() {
		t.Error("the deferred context should carry the app and not be cancelled")
	}

	ran.Store(0)
	do(app, "GET", "/fail")
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ran.Load() != 1000 {
		t.Errorf("after a 500: ran = %d, want 1000 (only DeferAlways)", ran.Load())
	}
}

// Work deferred in a console command runs when the command returns.
func TestDeferWaitsForTheCommand(t *testing.T) {
	var ran, during atomic.Int32
	var app *App
	app = consoleApp(t, func(b *Builder) {
		b.WithCommands(
			console.NewClosure("work", func(ctx context.Context, _ *console.IO) error {
				app.Defer(ctx, func(context.Context) error { ran.Add(1); return nil })
				if err := app.WaitDeferred(ctx); err != nil {
					return err
				}
				during.Store(ran.Load())
				return nil
			}),
			console.NewClosure("broken", func(ctx context.Context, _ *console.IO) error {
				app.Defer(ctx, func(context.Context) error { ran.Add(1); return nil })
				app.Defer(ctx, func(context.Context) error { ran.Add(10); return nil }, DeferAlways())
				return stderrors.New("boom")
			}),
		)
	})
	var out bytes.Buffer
	if code := app.RunWith(context.Background(), []string{"work"}, nil, &out, &out); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if during.Load() != 0 || ran.Load() != 1 {
		t.Errorf("during = %d, ran = %d; want 0 and 1", during.Load(), ran.Load())
	}

	ran.Store(0)
	if code := app.RunWith(context.Background(), []string{"broken"}, nil, &out, &out); code == 0 {
		t.Fatal("broken should fail")
	}
	if err := app.WaitDeferred(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ran.Load() != 10 {
		t.Errorf("after a failed command: ran = %d, want 10 (only DeferAlways)", ran.Load())
	}
}
