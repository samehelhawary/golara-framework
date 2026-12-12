package mail

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/katana"
)

func sentOne(t *testing.T, tr *ArrayTransport) *SentMessage {
	t.Helper()
	msgs := tr.Messages()
	if len(msgs) != 1 {
		t.Fatalf("sent %d messages, want 1", len(msgs))
	}
	return msgs[0]
}

// MailMailerTest::testMailerSendSendsMessageWithProperViewContent.
func TestMailerSendView(t *testing.T) {
	m, tr := arrayMailer()
	sent, err := m.To("taylor@example.com").Send(context.Background(), WelcomeMail{})
	if err != nil || sent == nil {
		t.Fatal(sent, err)
	}
	s := sentOne(t, tr)
	if !strings.Contains(s.Message.HTML, "<p>Hello Taylor</p>") || !strings.Contains(s.Message.Text, "Hello Taylor (text)") {
		t.Errorf("bodies: %q / %q", s.Message.HTML, s.Message.Text)
	}
	if s.Message.Subject != "Welcome Mail" || s.Sender.Address != "hello@example.com" || s.Recipients[0].Address != "taylor@example.com" {
		t.Errorf("sent = %+v", s)
	}
	raw, err := s.Message.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"From: \"Example\" <hello@example.com>", "To: <taylor@example.com>", "Subject: Welcome Mail", "multipart/alternative"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("MIME lacks %q:\n%s", want, raw)
		}
	}
}

// testMailerSendSendsMessageWithCcAndBccRecipients.
func TestMailerCcBcc(t *testing.T) {
	m, tr := arrayMailer()
	_, err := m.To("a@example.com").Cc("b@example.com").Bcc("c@example.com").Send(context.Background(), New().HTML("<b>x</b>").Subject("S"))
	if err != nil {
		t.Fatal(err)
	}
	s := sentOne(t, tr)
	if len(s.Recipients) != 3 || len(s.Message.Cc) != 1 || len(s.Message.Bcc) != 1 {
		t.Errorf("recipients = %+v", s.Recipients)
	}
	raw, _ := s.Message.Bytes()
	// Match the address as written in a header: the random Message-ID
	// (hex@example.com) can end in "c@example.com".
	if strings.Contains(string(raw), "<c@example.com>") || strings.Contains(string(raw), "\nBcc:") {
		t.Errorf("Bcc must not be in the headers:\n%s", raw)
	}
}

// testMailerSendSendsMessageWithProperViewContentUsingHtmlMethod, Raw, Plain.
func TestMailerRawHTMLPlain(t *testing.T) {
	ctx := context.Background()
	m, tr := arrayMailer()
	to := func(msg *Message) { msg.To = []Address{Addr("t@example.com")}; msg.Subject = "S" }
	if _, err := m.HTML(ctx, "<p>Hello</p>", to); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Raw(ctx, "raw text", to); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Plain(ctx, View("mail.plaintext", map[string]any{"name": "P"}), to); err != nil {
		t.Fatal(err)
	}
	msgs := tr.Messages()
	if len(msgs) != 3 || msgs[0].Message.HTML != "<p>Hello</p>" || msgs[1].Message.Text != "raw text" || !strings.Contains(msgs[2].Message.Text, "Hello P (text)") {
		t.Fatalf("messages = %+v", msgs)
	}
	if _, err := m.Plain(ctx, View("mail.missing"), to); err == nil {
		t.Error("Plain of a missing view")
	}
	if _, err := m.Raw(ctx, "x", nil); !errors.Is(err, ErrNoRecipients) {
		t.Errorf("no recipients: %v", err)
	}
}

// testGlobalFromIsRespectedOnAllMessages, …ReplyTo, …To, …ReturnPath.
func TestMailerGlobalAddresses(t *testing.T) {
	m, tr := arrayMailer()
	m.AlwaysReplyTo("reply@example.com")
	m.AlwaysReturnPath("bounce@example.com")
	m.AlwaysTo("dev@example.com", "Dev")
	_, err := m.To("a@example.com").Cc("c@example.com").Bcc("d@example.com").Send(context.Background(), New().HTML("x"))
	if err != nil {
		t.Fatal(err)
	}
	s := sentOne(t, tr)
	msg := s.Message
	if msg.From[0].Address != "hello@example.com" || msg.ReplyTo[0].Address != "reply@example.com" || msg.ReturnPath != "bounce@example.com" {
		t.Errorf("globals: %+v", msg)
	}
	if len(msg.To) != 1 || msg.To[0].Address != "dev@example.com" || msg.Cc != nil || msg.Bcc != nil {
		t.Errorf("AlwaysTo: %+v", msg)
	}
	if s.Sender.Address != "bounce@example.com" {
		t.Errorf("envelope sender = %v", s.Sender)
	}
	// A mailable's own from wins over the global one.
	tr.Flush()
	if _, err := m.Send(context.Background(), New().From("own@example.com").To("a@example.com").HTML("x")); err != nil {
		t.Fatal(err)
	}
	if got := sentOne(t, tr).Message.From[0].Address; got != "own@example.com" {
		t.Errorf("from = %s", got)
	}
}

// testEventsAreDispatched; MessageSending can cancel the send.
func TestMailerEvents(t *testing.T) {
	d := events.New()
	m, tr := arrayMailer(WithEvents(d))
	var sending, sent int
	events.Listen(d, func(_ context.Context, e MessageSending) error {
		sending++
		if e.Data["mailable"] != "mail.WelcomeMail" || e.Mail == nil || e.Mailer != "array" {
			t.Errorf("MessageSending = %+v", e)
		}
		return nil
	})
	events.Listen(d, func(_ context.Context, e MessageSent) error {
		sent++
		if e.Sent == nil || e.Sent.MessageID == "" {
			t.Errorf("MessageSent = %+v", e)
		}
		return nil
	})
	if _, err := m.To("a@example.com").Send(context.Background(), WelcomeMail{}); err != nil {
		t.Fatal(err)
	}
	if sending != 1 || sent != 1 || len(tr.Messages()) != 1 {
		t.Fatalf("sending=%d sent=%d", sending, sent)
	}
	events.Respond(d, func(_ context.Context, e MessageSending) (bool, error) { return false, nil })
	s, err := m.To("a@example.com").Send(context.Background(), WelcomeMail{})
	if err != nil || s != nil || len(tr.Messages()) != 1 || sent != 1 {
		t.Errorf("cancelled send: %v %v", s, err)
	}
	boom := errors.New("boom")
	d2 := events.New()
	events.Listen(d2, func(context.Context, MessageSending) error { return boom })
	m2, _ := arrayMailer(WithEvents(d2))
	if _, err := m2.To("a@example.com").Send(context.Background(), WelcomeMail{}); !errors.Is(err, boom) {
		t.Errorf("listener error: %v", err)
	}
	d3 := events.New()
	events.Listen(d3, func(context.Context, MessageSent) error { return boom })
	m3, _ := arrayMailer(WithEvents(d3))
	if s, err := m3.To("a@example.com").Send(context.Background(), WelcomeMail{}); !errors.Is(err, boom) || s == nil {
		t.Errorf("MessageSent error: %v %v", s, err)
	}
	// Events from the context's dispatcher.
	d4 := events.New()
	var n int
	events.Listen(d4, func(context.Context, MessageSent) error { n++; return nil })
	m4, _ := arrayMailer()
	if _, err := m4.To("a@example.com").Send(events.WithDispatcher(context.Background(), d4), WelcomeMail{}); err != nil || n != 1 {
		t.Errorf("ctx dispatcher: %d %v", n, err)
	}
}

func TestMailerSendMessage(t *testing.T) {
	m, tr := arrayMailer()
	m.AlwaysReplyTo("r@example.com")
	m.AlwaysReturnPath("b@example.com")
	msg := NewMessage()
	msg.To = []Address{Addr("a@example.com")}
	msg.Text = "x"
	if _, err := m.SendMessage(context.Background(), msg, map[string]any{"notification": "X"}); err != nil {
		t.Fatal(err)
	}
	s := sentOne(t, tr)
	if s.Message.From[0].Address != "hello@example.com" || s.Message.ReplyTo[0].Address != "r@example.com" || s.Message.ReturnPath != "b@example.com" {
		t.Errorf("SendMessage = %+v", s.Message)
	}
}

func TestMailerErrors(t *testing.T) {
	ctx := context.Background()
	m := NewMailer("none", nil)
	m.AlwaysFrom("a@example.com")
	if _, err := m.To("b@example.com").Send(ctx, New().HTML("x")); !errors.Is(err, ErrNoTransport) {
		t.Errorf("no transport: %v", err)
	}
	m.SetTransport(TransportFunc{Name: "fail", Fn: func(context.Context, *Message) (*SentMessage, error) { return nil, errors.New("down") }})
	if m.Transport().String() != "fail" || m.Name() != "none" || m.Markdown() == nil {
		t.Error("getters")
	}
	if _, err := m.To("b@example.com").Send(ctx, New().HTML("x")); err == nil {
		t.Error("transport error")
	}
	if _, err := m.To("b@example.com").Send(ctx, New()); !errors.Is(err, ErrNoContent) {
		t.Errorf("no content: %v", err)
	}
	if _, err := m.To(1).Send(ctx, New().HTML("x")); !errors.Is(err, ErrInvalidRecipient) {
		t.Errorf("bad recipient: %v", err)
	}
	if err := m.To(1).Queue(ctx, New().HTML("x")); !errors.Is(err, ErrInvalidRecipient) {
		t.Errorf("bad recipient queue: %v", err)
	}
	m.SetTransport(NewArrayTransport())
	if _, err := m.To("b@example.com").Send(ctx, New().HTML("x").AttachFromStorage("x")); !errors.Is(err, ErrNoStorage) {
		t.Errorf("storage: %v", err)
	}
}

// SendingMarkdownMailTest::testEmbed, testEmbedData: embeds in the HTML
// part only.
func TestMailerEmbed(t *testing.T) {
	m, tr := arrayMailer()
	view := Func(func(w *katana.Writer, _ int) error {
		w.Raw(`<img src="` + EmbedData(w.Context(), []byte("png"), "logo.png", "image/png") + `">`)
		return nil
	}, 0)
	text := Func(func(w *katana.Writer, _ int) error {
		w.Raw("[" + EmbedData(w.Context(), []byte("png"), "logo.png") + "]")
		return nil
	}, 0)
	if _, err := m.To("a@example.com").Send(context.Background(), New().View(view).Text(text)); err != nil {
		t.Fatal(err)
	}
	s := sentOne(t, tr)
	if !strings.HasPrefix(s.Message.HTML, `<img src="cid:`) || s.Message.Text != "[]" || len(s.Message.Attachments) != 1 || !s.Message.Attachments[0].Inline {
		t.Errorf("embed: %q %q %+v", s.Message.HTML, s.Message.Text, s.Message.Attachments)
	}
	if Embed(context.Background(), "x.png") != "" || EmbedData(context.Background(), nil, "x") != "" {
		t.Error("embed outside a render")
	}
	if Embed(withMessage(context.Background(), NewMessage()), "missing.png") != "" {
		t.Error("embed of a missing file")
	}
}

// SendingMailWithLocaleTest: the locale of a LocalePreferrer recipient.
type localeUser struct{ email, locale string }

func (u localeUser) MailAddress() Address    { return Addr(u.email) }
func (u localeUser) PreferredLocale() string { return u.locale }

func TestPendingMailLocale(t *testing.T) {
	m, tr := arrayMailer()
	var seen string
	view := Func(func(w *katana.Writer, _ int) error {
		seen = localeOf(w.Context())
		w.Raw("x")
		return nil
	}, 0)
	if _, err := m.To(localeUser{"a@example.com", "fr"}).Send(context.Background(), New().View(view)); err != nil {
		t.Fatal(err)
	}
	if seen != "fr" {
		t.Errorf("locale = %q", seen)
	}
	if _, err := m.To(localeUser{"a@example.com", "fr"}).Locale("de").Send(context.Background(), New().View(view)); err != nil || seen != "de" {
		t.Errorf("explicit locale = %q %v", seen, err)
	}
	if len(tr.Messages()) != 2 {
		t.Error("sent")
	}
	html, err := m.Render(context.Background(), New().View(view).Locale("es"))
	if err != nil || html != "x" || seen != "es" {
		t.Errorf("Render = %q %q %v", html, seen, err)
	}
}
