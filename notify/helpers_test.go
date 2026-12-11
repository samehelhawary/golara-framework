package notify

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/mail"
	mailviews "github.com/samehelhawary/golara-framework/mail/views"
	"github.com/samehelhawary/golara-framework/queue"

	_ "github.com/samehelhawary/golara-framework/notify/views"
)

// testUser is a notifiable routing mail to its address and the database
// to the users morph type.
type testUser struct {
	ID     int64
	Email  string
	Name   string
	Locale string
	routes map[string]any
}

func (u *testUser) RouteNotificationFor(_ context.Context, channel string, _ Notification) any {
	if r, ok := u.routes[channel]; ok {
		return r
	}
	switch channel {
	case Mail:
		if u.Email == "" {
			return nil
		}
		if u.Name != "" {
			return map[string]string{u.Email: u.Name}
		}
		return u.Email
	case Database:
		return DatabaseRoute{Type: "users", ID: u.ID}
	}
	return nil
}

func (u *testUser) PreferredLocale() string { return u.Locale }

// invoicePaid is sent on the channels it is given.
type invoicePaid struct {
	Channels []string `json:"channels"`
	Amount   int      `json:"amount"`
	Subject  string   `json:"subject"`
}

func (n invoicePaid) Via(context.Context, any) []string { return n.Channels }

func (n invoicePaid) ToMail(context.Context, any) (MailContent, error) {
	return NewMail().WithSubject(n.Subject).Line("One of your invoices has been paid!").
		Action("View Invoice", "https://example.com/invoices/1").Line("Thank you for using our application!"), nil
}

func (n invoicePaid) ToArray(context.Context, any) (map[string]any, error) {
	return map[string]any{"amount": n.Amount}, nil
}

// queuedInvoice is queued when sent.
type queuedInvoice struct{ invoicePaid }

func (queuedInvoice) ShouldQueue() {}

func (queuedInvoice) ViaQueues() map[string]string { return map[string]string{Mail: "mail-queue"} }

func init() {
	Register[queuedInvoice]("tests.QueuedInvoice")
	Register[invoicePaid]("tests.InvoicePaid")
}

type env struct {
	m      *Manager
	mail   *mail.Manager
	array  *mail.ArrayTransport
	events *events.Dispatcher
	queue  *queue.Manager
}

// newEnv returns a manager sending mail through an array transport, with
// an events dispatcher and a bus over a memory queue (and the sync
// connection), installed as the default.
func newEnv(t *testing.T) *env {
	t.Helper()
	ev := events.New()
	qm := queue.NewManager(queue.Config{Default: "memory", Connections: map[string]map[string]any{
		"sync":   {"driver": "sync"},
		"memory": {"driver": "memory"},
	}}, queue.WithEvents(ev))
	b := bus.New(qm)
	cfg := config.New(map[string]any{"mail": map[string]any{
		"default": "array",
		"mailers": map[string]any{"array": map[string]any{"transport": "array"}},
		"from":    map[string]any{"address": "hello@example.com", "name": "Example"},
	}})
	mm := mail.NewManager(cfg, mail.ManagerEvents(ev), mail.ManagerBus(b), mail.ManagerApp(mailviews.App{Name: "Golara", URL: "https://example.com"}))
	m := NewManager(WithEvents(ev), WithBus(b), WithMail(func() *mail.Manager { return mm }))
	prev := def.Swap(m)
	t.Cleanup(func() { def.Store(prev) })
	return &env{m: m, mail: mm, array: mm.MustMailer().Transport().(*mail.ArrayTransport), events: ev, queue: qm}
}

func (e *env) queued(t *testing.T, q string) int64 {
	t.Helper()
	c, err := e.queue.Connection("memory")
	if err != nil {
		t.Fatal(err)
	}
	n, err := c.Size(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// sqliteDB installs an in-memory SQLite default database with the
// notifications table.
func sqliteDB(t *testing.T) *database.Manager {
	t.Helper()
	return dbWith(t, "sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
}

func dbWith(t *testing.T, driver string, raw map[string]any) *database.Manager {
	t.Helper()
	cfg, err := database.ParseConnectionConfig(driver, raw)
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: driver, Connections: map[string]database.ConnectionConfig{driver: cfg}})
	prev := database.Default()
	database.SetDefault(m)
	t.Cleanup(func() {
		database.SetDefault(prev)
		_ = m.Close()
	})
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := schema.For(conn)
	if err := s.DropIfExists(ctx, "notifications"); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "notifications", Columns); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DropIfExists(context.Background(), "notifications") })
	return m
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
