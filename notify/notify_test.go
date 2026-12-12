package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/translation"
)

// SendingMailNotificationsTest::testMailIsSent, testMarkdownNotification:
// the MailMessage renders with the notifications email view.
func TestMailIsSent(t *testing.T) {
	e := newEnv(t)
	user := &testUser{ID: 1, Email: "taylor@laravel.com"}
	check(t, e.m.Send(context.Background(), user, invoicePaid{Channels: []string{Mail}}))
	msgs := e.array.Messages()
	if len(msgs) != 1 {
		t.Fatalf("sent %d", len(msgs))
	}
	m := msgs[0].Message
	if m.To[0].Address != "taylor@laravel.com" || m.Subject != "Invoice Paid" {
		t.Errorf("to/subject = %v %q", m.To, m.Subject)
	}
	for _, want := range []string{"Hello!", "One of your invoices has been paid!", `href="https://example.com/invoices/1"`, "button-primary", "Thank you for using our application!", "Regards,", "Golara", `If you're having trouble clicking the &quot;View Invoice&quot; button`, `<span class="break-all"`} {
		if !strings.Contains(m.HTML, want) {
			t.Errorf("html lacks %q:\n%s", want, m.HTML)
		}
	}
	for _, want := range []string{"One of your invoices has been paid!", "View Invoice: https://example.com/invoices/1", "Regards,"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text lacks %q:\n%s", want, m.Text)
		}
	}
	// testMailIsSentToNamedAddress, testMailIsSentWithSubject.
	e.array.Flush()
	check(t, e.m.Send(context.Background(), &testUser{Email: "taylor@laravel.com", Name: "Taylor Otwell"}, invoicePaid{Channels: []string{Mail}, Subject: "mail custom subject"}))
	m = e.array.Messages()[0].Message
	if m.To[0].Name != "Taylor Otwell" || m.Subject != "mail custom subject" {
		t.Errorf("named = %v %q", m.To, m.Subject)
	}
	// testMailIsSentToMultipleAddresses.
	e.array.Flush()
	multi := &testUser{routes: map[string]any{Mail: []any{"foo_taylor@laravel.com", "bar_taylor@laravel.com"}}}
	check(t, e.m.Send(context.Background(), multi, invoicePaid{Channels: []string{Mail}}))
	if to := e.array.Messages()[0].Message.To; len(to) != 2 || to[1].Address != "bar_taylor@laravel.com" {
		t.Errorf("multiple = %v", to)
	}
	// No route: nothing is sent (MailChannel returns early).
	e.array.Flush()
	check(t, e.m.Send(context.Background(), &testUser{}, invoicePaid{Channels: []string{Mail}}))
	if len(e.array.Messages()) != 0 {
		t.Error("sent without a route")
	}
}

// errorNotice is an error-level message with a greeting and salutation.
type errorNotice struct{}

func (errorNotice) Via(context.Context, any) []string { return []string{Mail} }

func (errorNotice) ToMail(context.Context, any) (MailContent, error) {
	return NewMail().Error().Line("Bad").Action("Retry", "mailto:help@example.com").
		Theme("default").Tag("t1").Metadata("k", "v").Priority(1).Cc("cc@example.com").
		Bcc("bcc@example.com").ReplyTo("reply@example.com").From("from@example.com", "Sender").
		AttachData([]byte("a,b"), "r.csv", "text/csv").Mailer("array").
		Using(func(m *mail.Message) { m.AddHeader("X-Custom", "1") }), nil
}

// NotificationMailMessageTest (cc, bcc, replyTo, tags, metadata,
// callbacks, attachments): the envelope reaches the message.
func TestMailMessageEnvelope(t *testing.T) {
	e := newEnv(t)
	check(t, e.m.Send(context.Background(), &testUser{Email: "a@example.com"}, errorNotice{}))
	m := e.array.Messages()[0].Message
	if !strings.Contains(m.HTML, "Whoops!") || !strings.Contains(m.HTML, "button-error") || strings.Contains(m.HTML, "[mailto:") {
		t.Errorf("error level html:\n%s", m.HTML)
	}
	if m.Cc[0].Address != "cc@example.com" || m.Bcc[0].Address != "bcc@example.com" || m.ReplyTo[0].Address != "reply@example.com" ||
		m.From[0].Name != "Sender" || m.Priority != 1 || m.Tags[0] != "t1" || m.Metadata[0].Key != "k" || len(m.Attachments) != 1 {
		t.Errorf("envelope = %+v", m)
	}
	if v, _ := m.Header("X-Custom"); v != "1" {
		t.Error("callback")
	}
}

// NotificationMessageTest::testLevelCanBeRetrieved,
// testMessageFormatsMultiLineText; NotificationActionTest;
// NotificationMailMessageTest::testConditionableTraitMethods.
func TestSimpleMessage(t *testing.T) {
	m := NewMail()
	if m.Level != LevelInfo || m.Success().Level != LevelSuccess || m.SetLevel("x").Level != "x" {
		t.Error("levels")
	}
	m = NewMail().Line("\n  This is a\n  single line of text.\n").Line([]string{" a ", "b "}).
		LineIf(false, "no").LinesIf(true, "c", Action{Text: "Go", URL: "tel:123"}).Line(`<b>html</b>`).
		Lines("d").LinesIf(false, "e").WithGreeting("Hi").WithSalutation("Bye").
		When(true, func(m *MailMessage) { m.With("k", 1) }).When(false, func(m *MailMessage) { m.With("k", 2) })
	if m.IntroLines[0] != "This is a single line of text." || m.IntroLines[1] != "a b" || len(m.IntroLines) != 3 {
		t.Errorf("intro = %q", m.IntroLines)
	}
	if m.ActionText != "Go" || m.DisplayableActionURL() != "123" || len(m.OutroLines) != 2 {
		t.Errorf("action/outro = %q %q", m.ActionText, m.OutroLines)
	}
	d := m.Data()
	if d["k"] != 1 || d["greeting"] != "Hi" || d["displayableActionUrl"] != "123" {
		t.Errorf("data = %v", d)
	}
	if lines := d["outroLines"]; !strings.Contains(string(lines.([]katana.HTML)[0]), "&lt;b&gt;") {
		t.Errorf("escaped line = %v", lines)
	}
	m.Line(katana.HTML("<i>kept</i>"))
	if got := m.Data()["outroLines"].([]katana.HTML); string(got[2]) != "<i>kept</i>" {
		t.Errorf("html line = %v", got)
	}
	if fl, _ := formatLine(42); fl != "42" {
		t.Error("formatLine")
	}
	if fl, _ := formatLine(nil); fl != "" {
		t.Error("formatLine nil")
	}
	if arr := m.ToArray(); arr["level"] != "x" && arr["actionUrl"] != "tel:123" {
		t.Errorf("toArray = %v", arr)
	}
	html, err := NewMail().Line("Preview").Render(context.Background(), mail.NewMarkdown(mail.MarkdownOptions{}))
	if err != nil || !strings.Contains(html, "Preview") {
		t.Errorf("render = %v %s", err, html)
	}
}

// mailableNotice sends a mailable (SendingMailableNotificationsTest).
type mailableNotice struct{}

func (mailableNotice) Via(context.Context, any) []string { return []string{Mail} }

func (mailableNotice) ToMail(context.Context, any) (MailContent, error) {
	return MailableContent{Mailable: mail.New().To("mailable@example.com").Subject("From a mailable").HTML("<p>hi</p>")}, nil
}

type noMail struct{}

func (noMail) Via(context.Context, any) []string { return []string{Mail} }

// testMailIsSentUsingMailable; a notification without ToMail fails.
func TestMailableNotification(t *testing.T) {
	e := newEnv(t)
	check(t, e.m.Send(context.Background(), &testUser{}, mailableNotice{}))
	if m := e.array.Messages(); len(m) != 1 || m[0].Message.Subject != "From a mailable" {
		t.Fatalf("mailable = %v", m)
	}
	var failed []NotificationFailed
	events.Listen(e.events, func(_ context.Context, f NotificationFailed) error { failed = append(failed, f); return nil })
	if err := e.m.Send(context.Background(), &testUser{Email: "a@b.c"}, noMail{}); !errors.Is(err, ErrMissingMethod) {
		t.Errorf("no ToMail = %v", err)
	}
	if len(failed) != 1 || !errors.Is(failed[0].Err, ErrMissingMethod) {
		t.Errorf("failed events = %v", failed)
	}
}

// localeNotice records the locale it renders in.
type localeNotice struct {
	locale string
	seen   *[]string
}

func (n localeNotice) Via(context.Context, any) []string { return []string{"rec"} }
func (n localeNotice) Locale() string                    { return n.locale }

// SendingNotificationsWithLocaleTest: the notification's locale wins
// over the sender's, which wins over the notifiable's preference.
func TestLocales(t *testing.T) {
	e := newEnv(t)
	var seen []string
	e.m.Extend("rec", ChannelFunc(func(ctx context.Context, d Delivery) (any, error) {
		l, _ := translation.LocaleFrom(ctx)
		seen = append(seen, d.Locale+"/"+l)
		return nil, nil
	}))
	ctx := context.Background()
	user := &testUser{Locale: "fr"}
	check(t, e.m.Send(ctx, user, localeNotice{seen: &seen}))
	check(t, e.m.Locale("es").Send(ctx, user, localeNotice{seen: &seen}))
	check(t, e.m.Locale("es").SendNow(ctx, user, localeNotice{locale: "de", seen: &seen}))
	check(t, Locale("it").Send(ctx, &testUser{}, localeNotice{seen: &seen}))
	e.m.SetLocale("pt")
	check(t, e.m.Send(ctx, &testUser{}, localeNotice{seen: &seen}))
	if strings.Join(seen, ",") != "fr/fr,es/es,de/de,it/it,pt/pt" {
		t.Errorf("locales = %v", seen)
	}
}

// NotificationSenderTest: sending events, cancellation through
// NotificationSending, ShouldSend, AfterSending and failures.
func TestSenderEvents(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var sent, skipped []string
	var responses []any
	e.m.Extend("ok", ChannelFunc(func(context.Context, Delivery) (any, error) { return "resp", nil }))
	e.m.Extend("bad", ChannelFunc(func(context.Context, Delivery) (any, error) { return nil, errors.New("boom") }))
	events.Listen(e.events, func(_ context.Context, s NotificationSent) error {
		sent = append(sent, s.Channel)
		responses = append(responses, s.Response)
		return nil
	})
	events.Listen(e.events, func(_ context.Context, s NotificationSkipped) error { skipped = append(skipped, s.Channel); return nil })
	n := &hookNotice{channels: []string{"ok", "skip", "cancel"}}
	events.Respond(e.events, func(_ context.Context, s NotificationSending) (bool, error) { return s.Channel != "cancel", nil })
	check(t, e.m.Send(ctx, &testUser{}, n))
	if strings.Join(sent, ",") != "ok" || strings.Join(skipped, ",") != "skip,cancel" || responses[0] != "resp" || n.after != "ok:resp" {
		t.Errorf("sent=%v skipped=%v after=%q", sent, skipped, n.after)
	}
	// testNotificationNotSentWhenFailed.
	if err := e.m.SendNow(ctx, &testUser{}, n, "bad"); err == nil || err.Error() != "boom" {
		t.Errorf("failure = %v", err)
	}
	if err := e.m.SendNow(ctx, &testUser{}, n, "nope"); !errors.Is(err, ErrUnknownChannel) {
		t.Errorf("unknown = %v", err)
	}
	// A NotificationSending listener error is returned.
	ev := events.New()
	events.Respond(ev, func(context.Context, NotificationSending) (bool, error) { return false, errors.New("listener") })
	if err := NewManager(WithEvents(ev)).Extend("ok", ChannelFunc(func(context.Context, Delivery) (any, error) { return nil, nil })).
		SendNow(ctx, &testUser{}, n, "ok"); err == nil || err.Error() != "listener" {
		t.Errorf("listener error = %v", err)
	}
	// No dispatcher: plain sends; empty Via sends nothing.
	plain := NewManager().Extend("ok", ChannelFunc(func(context.Context, Delivery) (any, error) { return nil, nil }))
	okOnly := &hookNotice{channels: []string{"ok"}}
	check(t, plain.Send(ctx, []any{&testUser{}, &testUser{}}, okOnly))
	check(t, plain.Send(ctx, nil, okOnly))
	check(t, plain.Send(ctx, &testUser{}, &hookNotice{}))
}

type hookNotice struct {
	channels []string
	after    string
}

func (n *hookNotice) Via(context.Context, any) []string { return n.channels }

func (n *hookNotice) ShouldSend(_ context.Context, _ any, channel string) bool {
	return channel != "skip"
}

func (n *hookNotice) AfterSending(_ context.Context, _ any, channel string, res any) {
	n.after = channel + ":" + fmt.Sprint(res)
}

// NotificationRoutesNotificationsTest, SendingNotificationsViaAnonymousNotifiableTest:
// on-demand routes; the database channel refuses them.
func TestAnonymousNotifiable(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := Route(Mail, "taylor@laravel.com").Route("other", "x")
	if a.Routes()["other"] != "x" || a.RouteNotificationFor(ctx, Mail, nil) != "taylor@laravel.com" {
		t.Error("routes")
	}
	check(t, a.Notify(ctx, invoicePaid{Channels: []string{Mail, Database}}))
	if len(e.array.Messages()) != 1 {
		t.Error("anonymous mail")
	}
	check(t, e.m.Route(Mail, "b@example.com").NotifyNow(ctx, invoicePaid{Channels: []string{Mail}}))
	if len(e.array.Messages()) != 2 {
		t.Error("NotifyNow")
	}
	if err := Route(Database, "x").Notify(ctx, invoicePaid{}); !errors.Is(err, ErrOnDemandDatabase) {
		t.Errorf("database = %v", err)
	}
	if err := Route(Database, "x").NotifyNow(ctx, invoicePaid{}); !errors.Is(err, ErrOnDemandDatabase) {
		t.Errorf("database now = %v", err)
	}
	if RouteFor(ctx, struct{}{}, Mail, nil) != nil {
		t.Error("no router")
	}
}

// NotificationChannelManagerTest::testNotificationCanBeQueued,
// SendingNotificationsViaAnonymousNotifiableTest queue cases: one job
// per notifiable and channel, decoded and sent by the worker.
func TestQueuedNotifications(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	user := Route(Mail, "q@example.com")
	n := queuedInvoice{invoicePaid{Channels: []string{Mail, "rec"}, Subject: "Queued"}}
	check(t, e.m.Send(ctx, user, n))
	if e.queued(t, "mail-queue") != 1 || e.queued(t, "default") != 1 || len(e.array.Messages()) != 0 {
		t.Fatalf("queued = %d/%d", e.queued(t, "mail-queue"), e.queued(t, "default"))
	}
	// The sync connection encodes, decodes and runs the job.
	c, err := e.queue.Connection("memory")
	check(t, err)
	job, err := c.Pop(ctx, "mail-queue")
	check(t, err)
	check(t, queue.NewWorker(e.queue, queue.WorkerOptions{}).Process(ctx, "memory", job))
	if m := e.array.Messages(); len(m) != 1 || m[0].Message.Subject != "Queued" || m[0].Message.To[0].Address != "q@example.com" {
		t.Fatalf("worker sent %v", m)
	}
	// SendNow ignores ShouldQueue.
	check(t, e.m.SendNow(ctx, user, n, Mail))
	if len(e.array.Messages()) != 2 {
		t.Error("SendNow")
	}
	// Unregistered types are refused when encoded.
	if _, err := json.Marshal(SendQueuedNotifications{Notifiable: &testUser{}, Notification: n}); !errors.Is(err, ErrNotQueueable) {
		t.Errorf("unregistered notifiable = %v", err)
	}
	if _, err := json.Marshal(SendQueuedNotifications{Notifiable: user, Notification: noMail{}}); !errors.Is(err, ErrNotQueueable) {
		t.Errorf("unregistered notification = %v", err)
	}
	if err := (&SendQueuedNotifications{}).UnmarshalJSON([]byte(`{"notification":{"type":"x"}}`)); !errors.Is(err, ErrNotQueueable) {
		t.Errorf("unknown type = %v", err)
	}
	if err := NewManager().Send(ctx, user, n); !errors.Is(err, bus.ErrNoDispatcher) {
		t.Errorf("no bus = %v", err)
	}
}

// optionsNotice exercises the per-channel queue options.
type optionsNotice struct{ invoicePaid }

func (optionsNotice) ShouldQueue()            {}
func (optionsNotice) ShouldQueueAfterCommit() {}
func (optionsNotice) ViaConnections() map[string]string {
	return map[string]string{Mail: "memory"}
}

func (optionsNotice) WithDelay(_ context.Context, _ any, channel string) time.Duration {
	if channel == Mail {
		return time.Minute
	}
	return 0
}

func (optionsNotice) Options() queue.Options { return queue.Options{Tries: 4} }

func (optionsNotice) Failed(context.Context, error) {}

// test_it_can_send_queued_with_via_connections_notifications, withDelay:
// the job carries the notification's options.
func TestQueuedOptions(t *testing.T) {
	n := optionsNotice{invoicePaid{Channels: []string{Mail}}}
	if opts := jobOptions(context.Background(), n, nil, Mail); len(opts) != 3 {
		t.Errorf("mail options = %d", len(opts))
	}
	if opts := jobOptions(context.Background(), n, nil, "other"); len(opts) != 1 {
		t.Errorf("other options = %d", len(opts))
	}
	j := SendQueuedNotifications{Notification: n}
	if j.Options().Tries != 4 || j.DisplayName() != "notify.optionsNotice" || (SendQueuedNotifications{Notification: invoicePaid{}}).DisplayName() != "tests.InvoicePaid" {
		t.Errorf("options/name = %v %q", j.Options(), j.DisplayName())
	}
	if (SendQueuedNotifications{Notification: invoicePaid{}}).Options().Tries != 0 {
		t.Error("no options")
	}
	j.Failed(context.Background(), errors.New("x"))
	SendQueuedNotifications{Notification: invoicePaid{}}.Failed(context.Background(), errors.New("x"))
	prev := def.Swap(nil)
	defer def.Store(prev)
	if err := j.Handle(context.Background()); !errors.Is(err, ErrNoManager) {
		t.Errorf("no manager = %v", err)
	}
	for _, err := range []error{Send(context.Background(), nil, n), SendNow(context.Background(), nil, n), SendAll(context.Background(), []int{1}, n), Locale("x").Send(context.Background(), nil, n), Locale("x").SendNow(context.Background(), nil, n), Route(Mail, "x").Notify(context.Background(), n)} {
		if !errors.Is(err, ErrNoManager) {
			t.Errorf("no default = %v", err)
		}
	}
}

// NotificationDatabaseChannelTest, DatabaseNotificationTest: the row
// and the read state.
func TestDatabaseChannel(t *testing.T) {
	newEnv(t)
	sqliteDB(t)
	databaseScenario(t)
}

func databaseScenario(t *testing.T) {
	ctx := context.Background()
	user := &testUser{ID: 7}
	check(t, Send(ctx, user, invoicePaid{Channels: []string{Database}, Amount: 5}))
	check(t, SendNow(ctx, user, typedNotice{}))
	route := DatabaseRoute{Type: "users", ID: int64(7)}
	all, err := NotificationsOf(ctx, route).Get(ctx)
	check(t, err)
	if len(all) != 2 {
		t.Fatalf("stored %d", len(all))
	}
	var inv, typed *DatabaseNotification
	for _, n := range all {
		if n.Type == "notify.invoicePaid" {
			inv = n
		} else {
			typed = n
		}
	}
	if inv.ID == "" || inv.NotifiableType != "users" || inv.NotifiableID != "7" || inv.Data.V["amount"] != float64(5) || !inv.Unread() {
		t.Errorf("row = %+v", inv)
	}
	if typed.Type != "custom" || !typed.Read() || typed.Data.V["x"] != "y" {
		t.Errorf("typed = %+v", typed)
	}
	unread, err := UnreadNotificationsOf(ctx, route).Get(ctx)
	check(t, err)
	if len(unread) != 1 {
		t.Errorf("unread = %d", len(unread))
	}
	check(t, inv.MarkAsRead(ctx))
	check(t, inv.MarkAsRead(ctx))
	read, err := ReadNotificationsOf(ctx, route).Count(ctx)
	check(t, err)
	if read != 2 {
		t.Errorf("read = %d", read)
	}
	check(t, inv.MarkAsUnread(ctx))
	check(t, inv.MarkAsUnread(ctx))
	check(t, MarkAllAsRead(ctx, all))
	if n, _ := UnreadNotificationsOf(ctx, route).Count(ctx); n != 0 || !all[0].Read() {
		t.Errorf("mark all read: %d", n)
	}
	check(t, MarkAllAsUnread(ctx, all))
	if n, _ := UnreadNotificationsOf(ctx, route).Count(ctx); n != 2 {
		t.Errorf("mark all unread: %d", n)
	}
	check(t, MarkAllAsRead(ctx, nil))
	// No route, no data method.
	if err := SendNow(ctx, struct{}{}, invoicePaid{Channels: []string{Database}}); !errors.Is(err, ErrNoDatabaseRoute) {
		t.Errorf("no route = %v", err)
	}
	if err := SendNow(ctx, user, noMail{}, Database); !errors.Is(err, ErrMissingMethod) {
		t.Errorf("no data = %v", err)
	}
	if r := ModelRoute(&DatabaseNotification{}); r.Type != "notify.DatabaseNotification" {
		t.Errorf("model route = %+v", r)
	}
}

// typedNotice customizes the stored type and read_at, through ToDatabase.
type typedNotice struct{}

func (typedNotice) Via(context.Context, any) []string { return []string{Database} }
func (typedNotice) ToDatabase(context.Context, any) (map[string]any, error) {
	return map[string]any{"x": "y"}, nil
}
func (typedNotice) DatabaseType(any) string { return "custom" }
func (typedNotice) InitialDatabaseReadAtValue(any) *time.Time {
	now := time.Now()
	return &now
}

// broadcastUser receives broadcasts on its own channel.
type broadcastUser struct{ testUser }

func (u *broadcastUser) BroadcastChannel() string      { return "App.Models.User.1" }
func (u *broadcastUser) BroadcastChannelRoute() string { return "App.Models.User.{user}" }

type customBroadcast struct{}

func (customBroadcast) Via(context.Context, any) []string { return []string{Broadcast} }
func (customBroadcast) ToBroadcast(context.Context, any) (*BroadcastMessage, error) {
	return NewBroadcast(map[string]any{"invoice": 1}).OnConnection("sync").OnQueue("b"), nil
}
func (customBroadcast) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Public("custom")}
}
func (customBroadcast) BroadcastType() string { return "invoice.paid" }
func (customBroadcast) BroadcastAs() string   { return "InvoicePaid" }

type receiver struct{ testUser }

func (receiver) ReceivesBroadcastNotificationsOn(Notification) []string { return []string{"a", "b"} }

// NotificationBroadcastChannelTest: the event, its channels, name and
// payload, broadcast through the events dispatcher.
func TestBroadcastChannel(t *testing.T) {
	e := newEnv(t)
	rec := broadcast.NewRecorder()
	qm := queue.NewManager(queue.Config{Default: "sync", Connections: map[string]map[string]any{"sync": {"driver": "sync"}}})
	bm := broadcast.NewManager(broadcast.Config{Default: "rec"}, broadcast.WithBus(bus.New(qm)))
	bm.Set("rec", rec)
	prev := broadcast.Default()
	broadcast.Install(e.events, bm)
	t.Cleanup(func() { broadcast.SetDefault(prev) })
	ctx := context.Background()

	check(t, e.m.Send(ctx, &broadcastUser{}, invoicePaid{Channels: []string{Broadcast}, Amount: 3}))
	msgs := rec.Messages()
	if len(msgs) != 1 || msgs[0].Channels[0] != "private-App.Models.User.1" || msgs[0].Event != BroadcastNotificationCreatedName ||
		fmt.Sprint(msgs[0].Payload["amount"]) != "3" || msgs[0].Payload["type"] != "notify.invoicePaid" || msgs[0].Payload["id"] == "" {
		t.Fatalf("broadcast = %+v", msgs)
	}
	check(t, e.m.Send(ctx, &broadcastUser{}, customBroadcast{}))
	m := rec.Messages()[1]
	if m.Channels[0] != "custom" || m.Event != "InvoicePaid" || m.Payload["type"] != "invoice.paid" || fmt.Sprint(m.Payload["invoice"]) != "1" {
		t.Errorf("custom = %+v", m)
	}
	check(t, e.m.Send(ctx, &receiver{}, invoicePaid{Channels: []string{Broadcast}}))
	check(t, Route(Broadcast, []string{"x"}).Notify(ctx, invoicePaid{Channels: []string{Broadcast}}))
	check(t, e.m.Send(ctx, &testUser{routes: map[string]any{Broadcast: broadcast.Presence("room")}}, invoicePaid{Channels: []string{Broadcast}}))
	got := rec.Messages()
	if strings.Join(got[2].Channels, ",") != "private-a,private-b" || got[3].Channels[0] != "private-x" || got[4].Channels[0] != "presence-room" {
		t.Errorf("channels = %v %v %v", got[2].Channels, got[3].Channels, got[4].Channels)
	}
	if err := e.m.Send(ctx, &broadcastUser{}, channelsNotice{[]string{Broadcast}}); !errors.Is(err, ErrMissingMethod) {
		t.Errorf("no data = %v", err)
	}
	// Without an events dispatcher the broadcast manager queues it.
	plain := NewManager(WithBroadcast(func() *broadcast.Manager { return bm }))
	check(t, plain.Send(ctx, &broadcastUser{}, invoicePaid{Channels: []string{Broadcast}}))
	if len(rec.Messages()) != 6 {
		t.Errorf("manager broadcast = %d", len(rec.Messages()))
	}
	ev := BroadcastNotificationCreated{Notifiable: &broadcastUser{}, Notification: payloader{}}
	if ev.BroadcastWith()["all"] != true || ev.Options().Queue != "" || len(channelsOf([]any{"a", broadcast.Public("b"), 1})) != 2 {
		t.Error("payloader")
	}
	if (BroadcastNotificationCreated{Notifiable: struct{}{}, Notification: invoicePaid{}}).BroadcastOn() != nil {
		t.Error("no channels")
	}
	ch := &BroadcastChannel{}
	if _, err := ch.Send(ctx, Delivery{Notifiable: &broadcastUser{}, Notification: invoicePaid{}}); !errors.Is(err, errNoBroadcaster) && err != nil {
		t.Errorf("bare channel = %v", err)
	}
}

type payloader struct{ invoicePaid }

func (payloader) BroadcastWith() map[string]any { return map[string]any{"all": true} }

type channelsNotice struct{ ch []string }

func (n channelsNotice) Via(context.Context, any) []string { return n.ch }

// NotificationFake (testFaking, assertSentTo, assertSentOnDemand, …).
func TestFake(t *testing.T) {
	newEnv(t)
	f := NewFake(t)
	ctx := context.Background()
	user, other := &testUser{ID: 1}, &testUser{ID: 2}
	check(t, Send(ctx, user, invoicePaid{Channels: []string{Mail}, Amount: 1}))
	check(t, SendNow(ctx, user, invoicePaid{Channels: []string{Mail}, Amount: 2}, Database))
	check(t, Route(Mail, "a@b.c").Notify(ctx, invoicePaid{Channels: []string{Mail}}))
	check(t, Send(ctx, other, &hookNotice{channels: []string{"skip"}}))
	AssertSentTo[invoicePaid](t, f, user)
	AssertSentTo(t, f, user, func(n invoicePaid, ch []string) bool { return n.Amount == 2 && ch[0] == Database })
	AssertSentToTimes[invoicePaid](t, f, user, 2)
	AssertNotSentTo[invoicePaid](t, f, other)
	AssertSentTimes[invoicePaid](t, f, 3)
	AssertSentOnDemand(t, f, func(_ Notification, a *AnonymousNotifiable) bool { return a.Routes()[Mail] == "a@b.c" })
	AssertSentOnDemandTimes(t, f, 1)
	AssertNothingSentTo(t, f, other)
	AssertCount(t, f, 3)
	if len(f.All()) != 3 {
		t.Error("All")
	}

	ft := &fakeT{}
	AssertSentTo[invoicePaid](ft, f, other)
	AssertSentToTimes[invoicePaid](ft, f, user, 5)
	AssertNotSentTo[invoicePaid](ft, f, user)
	AssertSentTimes[invoicePaid](ft, f, 1)
	AssertSentOnDemand(ft, f, func(Notification, *AnonymousNotifiable) bool { return false })
	AssertSentOnDemandTimes(ft, f, 2)
	AssertNothingSent(ft, f)
	AssertNothingSentTo(ft, f, user)
	AssertCount(ft, f, 1)
	if ft.errors != 9 {
		t.Errorf("failed assertions = %d", ft.errors)
	}
	if sameNotifiable(map[string]int{}, map[string]int{}) {
		t.Error("maps are not comparable")
	}
	if typeOf[Notification]() == "" {
		t.Error("typeOf")
	}
	empty := FakeOn(t, NewManager())
	AssertNothingSent(t, empty)
}

type fakeT struct{ errors int }

func (*fakeT) Helper()                 {}
func (f *fakeT) Errorf(string, ...any) { f.errors++ }
func (*fakeT) Cleanup(func())          {}

// NotificationChannelManagerTest: channels are created once and Extend
// replaces them.
func TestChannels(t *testing.T) {
	m := NewManager()
	a, err := m.Channel(Mail)
	check(t, err)
	b, _ := m.Channel(Mail)
	if a != b {
		t.Error("channel not cached")
	}
	if _, err := m.Channel("nope"); !errors.Is(err, ErrUnknownChannel) {
		t.Error(err)
	}
	if mc := a.(*MailChannel); mc.Mail() != mail.Default() {
		t.Error("default mail manager")
	}
	if TypeName(&testUser{}) != "notify.testUser" || baseName(invoicePaid{}) != "invoicePaid" {
		t.Error("type names")
	}
	if _, err := (&MailChannel{Mail: func() *mail.Manager { return nil }}).Send(context.Background(), Delivery{Notification: invoicePaid{}}); !errors.Is(err, mail.ErrNoManager) {
		t.Errorf("no mail manager = %v", err)
	}
}

func TestMailRecipients(t *testing.T) {
	got, err := mailRecipients(map[string]any{"b@x.y": "B", "a@x.y": nil})
	if err != nil || len(got) != 2 || got[0].Address != "a@x.y" || got[1].Name != "B" {
		t.Errorf("map = %v %v", got, err)
	}
	got, _ = mailRecipients(map[string]any{"address": "c@x.y", "name": "C"})
	if got[0].Name != "C" {
		t.Errorf("address map = %v", got)
	}
	got, _ = mailRecipients(mail.Addr("d@x.y"))
	if got[0].Address != "d@x.y" {
		t.Error("address")
	}
}

// viewNotice sends its own views.
type viewNotice struct{ html, text, md bool }

func (viewNotice) Via(context.Context, any) []string { return []string{Mail} }

func (n viewNotice) ToMail(context.Context, any) (MailContent, error) {
	m := NewMail().WithSubject("views")
	write := func(s string) mail.Template {
		return mail.Func(func(w *katana.Writer, _ int) error { _, err := w.WriteString(s); return err }, 0)
	}
	if n.html {
		m.View(write("<p>html view</p>"))
	}
	if n.text {
		m.Text(write("plain view"))
	}
	if n.md {
		m.Template("notifications::email").Line("templated")
	}
	return m, nil
}

// NotificationMailMessageTest::testHtmlAndPlainView, testHtmlView,
// testPlainView, testTemplate.
func TestMailMessageViews(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	to := Route(Mail, "a@example.com")
	check(t, to.Notify(ctx, viewNotice{html: true, text: true}))
	check(t, to.Notify(ctx, viewNotice{html: true}))
	check(t, to.Notify(ctx, viewNotice{text: true}))
	check(t, to.Notify(ctx, viewNotice{md: true}))
	msgs := e.array.Messages()
	if msgs[0].Message.HTML != "<p>html view</p>" || msgs[0].Message.Text != "plain view" {
		t.Errorf("html+plain = %q %q", msgs[0].Message.HTML, msgs[0].Message.Text)
	}
	if msgs[1].Message.HTML != "<p>html view</p>" || msgs[2].Message.Text != "plain view" || msgs[2].Message.HTML != "" {
		t.Errorf("html only / plain only = %+v %+v", msgs[1].Message, msgs[2].Message)
	}
	if !strings.Contains(msgs[3].Message.HTML, "templated") {
		t.Errorf("template = %s", msgs[3].Message.HTML)
	}
}
