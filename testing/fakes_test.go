package testing

import (
	"context"
	"strings"
	stdtesting "testing"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/queue"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/http/client"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/notify"
	"github.com/samehelhawary/golara-framework/process"
	"github.com/samehelhawary/golara-framework/support"
)

type orderPlaced struct{ ID int }

type welcome struct{ Name string }

func (welcome) Envelope() mail.Envelope { return mail.Envelope{Subject: "Welcome"} }
func (welcome) Content() mail.Content   { return mail.Content{Text: mail.View("x", nil)} }

type invoicePaid struct{}

func (invoicePaid) Via(context.Context, any) []string { return []string{"mail"} }

type customer struct{ Email string }

type sendReport struct{ ID int }

func (sendReport) Handle(context.Context) error { return nil }

func init() { queue.Register[sendReport]("Testing.SendReport") }

func TestFakesActOnTheApp(t *stdtesting.T) {
	app := newTestApp(t)
	ctx := app.Context()

	evs := FakeEvents(app)
	if err := events.Dispatch(events.WithDispatcher(ctx, app.Events()), orderPlaced{ID: 7}); err != nil {
		t.Fatal(err)
	}
	events.AssertDispatched(t, evs, func(e orderPlaced) bool { return e.ID == 7 })

	mails := FakeMail(app)
	if _, err := app.Mail().To("a@example.com").Send(ctx, welcome{Name: "Taylor"}); err != nil {
		t.Fatal(err)
	}
	mail.AssertSent(t, mails, func(w welcome, m *mail.Mail) bool { return w.Name == "Taylor" && m.HasTo("a@example.com") })

	notes := FakeNotifications(app)
	who := &customer{Email: "c@example.com"}
	if err := app.Notifications().Send(ctx, who, invoicePaid{}); err != nil {
		t.Fatal(err)
	}
	notify.AssertSentTo[invoicePaid](t, notes, who)

	disk := FakeStorage(app, "")
	if err := disk.PutBytes(ctx, "avatars/1.png", []byte("png")); err != nil {
		t.Fatal(err)
	}
	disk.AssertExists(t, "avatars/1.png", "png")

	jobs := FakeBus(app)
	if err := bus.Dispatch(bus.WithDispatcher(ctx, app.Bus()), sendReport{ID: 1}); err != nil {
		t.Fatal(err)
	}
	bus.AssertDispatched(t, jobs, func(j sendReport) bool { return j.ID == 1 })

	other := newTestApp(t)
	pushed := FakeQueue(other)
	c, err := other.Queue().Connection()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Push(other.Context(), sendReport{ID: 2}, "reports"); err != nil {
		t.Fatal(err)
	}
	queue.AssertPushedOn(t, pushed, "reports", func(j sendReport) bool { return j.ID == 2 })

	reports := FakeExceptions(app)
	app.Get("/boom").AssertInternalServerError()
	reports.AssertReportedCount(t, 1)

	// A disk the config does not name can be faked too.
	FakeStorage(app, "uploads").AssertEmpty(t)
}

func TestContextScopedFakes(t *stdtesting.T) {
	t.Parallel()
	app := newTestApp(t)

	http := FakeHTTP(app, client.FakeMap{"example.com/*": client.ResponseOf(map[string]any{"ok": true})})
	resp, err := client.New().Get(app.Context(), "https://example.com/ping")
	if err != nil || resp.Status() != 200 {
		t.Fatalf("faked request: %v", err)
	}
	http.AssertSentCount(t, 1)

	procs := FakeProcesses(app, process.FakeMap{"git *": process.FakeResult{Output: "clean"}})
	if r, err := process.Command("git", "status").Run(app.Context()); err != nil || strings.TrimSpace(r.Output()) != "clean" {
		t.Fatalf("faked process: %q %v", r.Output(), err)
	}
	procs.AssertRan(t, "git status")

	sleeps := FakeSleep(app)
	if err := support.Sleep(app.Context(), time.Second); err != nil {
		t.Fatal(err)
	}
	sleeps.AssertSleptTimes(t, 1)
}

func TestContextScopedFakesAreIsolated(t *stdtesting.T) {
	for _, name := range []string{"one", "two"} {
		t.Run(name, func(t *stdtesting.T) {
			t.Parallel()
			app := newTestApp(t)
			http := FakeHTTP(app, client.FakeMap{"*": client.ResponseOf(name)})
			for range 20 {
				resp, err := client.Get(app.Context(), "https://example.com/")
				if err != nil || resp.Body() != name {
					t.Fatalf("got %v, %v; want %s", resp, err, name)
				}
			}
			http.AssertSentCount(t, 20)
		})
	}
}
