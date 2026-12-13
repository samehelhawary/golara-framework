package testing

import (
	"context"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/http/client"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/notify"
	"github.com/samehelhawary/golara-framework/process"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/support"
)

// The Fake* functions put a fake in place of one of the application's
// services until the test ends (the source framework's Bus::fake(),
// Event::fake(), Mail::fake() and the others). Each returns the fake,
// whose methods and package-level generic functions make the assertions:
//
//	mails := gtest.FakeMail(app)
//	app.Post("/orders", order).AssertCreated()
//	mail.AssertQueued[OrderShipped](t, mails)
//
// The events, mail, notifications, storage, bus, queue and exceptions
// fakes act on the application's own instances, so tests that run in
// parallel each fake their own app. The HTTP client, process and sleep
// fakes travel in the context of the app's requests, commands and
// Context: work started with a context of its own (context.Background in
// a goroutine, say) uses the real services. client.Fake, process.Fake and
// support.FakeSleep still replace the process-wide defaults when that is
// wanted.

// FakeEvents makes the application's event dispatcher record events
// instead of calling listeners; options narrow the events it fakes
// (events.FakeOnly, events.FakeExcept).
func FakeEvents(a *App, opts ...events.FakeOption) *events.EventFake {
	a.t.Helper()
	return events.Fake(a.t, a.Events(), opts...)
}

// FakeMail makes the application's mailer record mail instead of
// sending it.
func FakeMail(a *App) *mail.MailFake {
	a.t.Helper()
	return mail.Fake(a.t, a.Mail())
}

// FakeNotifications makes the application record notifications instead
// of sending them.
func FakeNotifications(a *App) *notify.NotificationFake {
	a.t.Helper()
	return notify.Fake(a.t, a.Notifications())
}

// FakeStorage replaces a disk (the default one when disk is empty) with
// an empty local disk under the app's storage path, until the app shuts
// down. cfg adds to the disk configuration.
func FakeStorage(a *App, disk string, cfg ...map[string]any) *filesystem.Adapter {
	a.t.Helper()
	d, err := a.Storage().Fake(disk, cfg...)
	if err != nil {
		a.t.Fatalf("testing: fake the %q disk: %v", disk, err)
		return nil
	}
	return d
}

// FakeHTTP fakes the HTTP client for this application (see
// client.Factory.Fake): requests made through the default client factory
// with a context from this App (its requests, Context, commands) are
// answered by fakes and recorded. Other tests, even parallel ones, keep
// their own client.
func FakeHTTP(a *App, rules ...any) *client.Factory {
	a.t.Helper()
	f := client.NewFactory().Fake(rules...)
	a.WithContext(func(ctx context.Context) context.Context { return client.WithFactory(ctx, f) })
	return f
}

// FakeProcesses fakes processes for this application (see
// process.Factory.Fake): processes built on the default factory and run
// with a context from this App are answered by fakes and recorded.
func FakeProcesses(a *App, rules ...any) *process.Factory {
	a.t.Helper()
	f := process.NewFactory().Fake(rules...)
	a.WithContext(func(ctx context.Context) context.Context { return process.WithFactory(ctx, f) })
	return f
}

// FakeSleep makes support.Sleep record durations instead of sleeping, for
// sleeps with a context from this App.
func FakeSleep(a *App) *support.SleepFake {
	a.t.Helper()
	_, f := support.FakeSleepContext(context.Background())
	a.WithContext(func(ctx context.Context) context.Context { return support.WithSleeper(ctx, f) })
	return f
}

// FakeExceptions makes the application's error handler record reported
// errors instead of logging them; only narrows the errors it fakes
// (errors.Matches[E]()).
func FakeExceptions(a *App, only ...func(error) bool) *errors.ReportFake {
	a.t.Helper()
	return errors.Fake(a.t, a.ErrorHandler(), only...)
}

// FakeBus makes the application's job dispatcher record dispatches,
// chains and batches instead of running or queueing them; options narrow
// the jobs it fakes (bus.FakeOnly, bus.FakeExcept).
func FakeBus(a *App, opts ...bus.FakeOption) *bus.BusFake {
	a.t.Helper()
	return bus.Fake(a.t, a.Bus(), opts...)
}

// FakeQueue makes every connection of the application's queue manager
// record pushed jobs instead of queueing them.
func FakeQueue(a *App, opts ...queue.FakeOption) *queue.QueueFake {
	a.t.Helper()
	return queue.Fake(a.t, a.Queue(), opts...)
}
