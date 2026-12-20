package mail

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/translation"
)

// OrderShipped is a modern-API mailable (MailableAlternativeSyntaxTest).
type OrderShipped struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func (o OrderShipped) Envelope() Envelope {
	return Envelope{
		Subject:  "Order Shipped",
		Cc:       []Address{Addr("cc@example.com")},
		Tags:     []string{"shipment"},
		Metadata: map[string]string{"order_id": "1"},
	}
}

func (o OrderShipped) Content() Content {
	return Content{Markdown: View("mail.basic", map[string]any{"name": o.Name, "url": o.URL})}
}

func (o OrderShipped) Attachments() []Attachment {
	return []Attachment{AttachmentFromBytes([]byte("a,b"), "order.csv").WithMime("text/csv")}
}

func (o OrderShipped) Headers() Headers {
	return Headers{MessageID: "<custom@example.com>", References: []string{"a@example.com", "<b@example.com>"}, Text: map[string]string{"X-Custom": "1"}}
}

// WelcomeMail has no subject, so its type name is used.
type WelcomeMail struct{}

func (WelcomeMail) Envelope() Envelope { return Envelope{} }
func (WelcomeMail) Content() Content {
	return Content{View: View("mail.plain", map[string]any{"name": "Taylor"}), Text: View("mail.plaintext", map[string]any{"name": "Taylor"})}
}

// MailableAlternativeSyntaxTest::testBasicMailableInspection
func TestPrepareModernMailable(t *testing.T) {
	p := Prepare(OrderShipped{Name: "Taylor"})
	if !p.HasSubject("Order Shipped") || !p.HasCc("cc@example.com") || !p.HasTag("shipment") || !p.HasMetadata("order_id", "1") {
		t.Fatalf("prepared = %+v", p)
	}
	if !p.HasAttachedData([]byte("a,b"), "order.csv") || p.HasAttachedData([]byte("x"), "order.csv") {
		t.Error("HasAttachedData")
	}
	if _, ok := p.Source().(OrderShipped); !ok {
		t.Errorf("Source = %T", p.Source())
	}
	msg := NewMessage()
	if err := p.build(context.Background(), msg, nil); err != nil {
		t.Fatal(err)
	}
	refs, _ := msg.Header("References")
	custom, _ := msg.Header("X-Custom")
	if msg.MessageID != "custom@example.com" || refs != "<a@example.com> <b@example.com>" || custom != "1" {
		t.Errorf("headers: id=%q refs=%q", msg.MessageID, refs)
	}
	if len(msg.Attachments) != 1 || msg.Attachments[0].ContentType != "text/csv" {
		t.Errorf("attachments = %+v", msg.Attachments)
	}
}

// MailMailableTest::testMailableSetsRecipientsCorrectly and friends.
func TestMailBuilder(t *testing.T) {
	m := New().From("from@example.com", "From").
		To("Taylor <taylor@example.com>", Addr("b@example.com", "B")).
		Cc("c@example.com").Bcc([]string{"d@example.com"}).ReplyTo("r@example.com").
		Subject("Hi").Tag("t").Metadata("k", "v").Priority(1).Locale("es").Theme("x").Mailer("smtp").
		HTML("<p>Hi</p>").With("a", 1).AttachData([]byte("x"), "x.txt", "text/plain")
	if !m.HasFrom("from@example.com", "From") || !m.HasTo("taylor@example.com", "Taylor") || !m.HasTo("B@example.com") ||
		!m.HasCc("c@example.com") || !m.HasBcc("d@example.com") || !m.HasReplyTo("r@example.com") {
		t.Fatal("recipients")
	}
	if m.HasTo("taylor@example.com", "Other") {
		t.Error("HasTo with the wrong name")
	}
	if m.GetSubject() != "Hi" || m.GetLocale() != "es" || m.MailerName() != "smtp" || len(m.Recipients()) != 2 {
		t.Error("getters")
	}
	e := m.Envelope()
	if e.From == nil || e.Metadata["k"] != "v" || e.Subject != "Hi" {
		t.Errorf("Envelope = %+v", e)
	}
	if c := m.Content(); c.HTMLString != "<p>Hi</p>" || c.With["a"] != 1 {
		t.Errorf("Content = %+v", c)
	}
	p := Prepare(m)
	p.To("x@example.com")
	if m.HasTo("x@example.com") {
		t.Error("Prepare must copy a *Mail")
	}
	msg := NewMessage()
	if err := p.build(context.Background(), msg, nil); err != nil {
		t.Fatal(err)
	}
	if msg.Priority != 1 || msg.Subject != "Hi" || len(msg.To) != 3 {
		t.Errorf("msg = %+v", msg)
	}
}

func TestMailInvalidRecipient(t *testing.T) {
	m := New().To(42)
	if !errors.Is(m.Err(), ErrInvalidRecipient) {
		t.Fatalf("Err = %v", m.Err())
	}
	if !strings.Contains(m.Err().Error(), "MailAddress()") {
		t.Errorf("the error does not say what to do: %v", m.Err())
	}
	if err := m.build(context.Background(), NewMessage(), nil); !errors.Is(err, ErrInvalidRecipient) {
		t.Errorf("build = %v", err)
	}
}

// Mailable::buildSubject: Str::title(Str::snake(class_basename($this), ' ')).
func TestDefaultSubject(t *testing.T) {
	if got := defaultSubject(WelcomeMail{}); got != "Welcome Mail" {
		t.Errorf("defaultSubject = %q", got)
	}
	if got := defaultSubject(&WelcomeMail{}); got != "Welcome Mail" {
		t.Errorf("defaultSubject(ptr) = %q", got)
	}
}

// AttachmentTest / AttachingFromStorageTest.
func TestAttachments(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "report.pdf")
	if err := os.WriteFile(path, []byte("%PDF-1.4"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := AttachmentFromPath(path).resolve(ctx, nil)
	if err != nil || p.Filename != "report.pdf" || p.ContentType != "application/pdf" {
		t.Fatalf("path: %+v %v", p, err)
	}
	p, err = AttachmentFromPath(path).As("x.bin").WithMime("application/x").resolve(ctx, nil)
	if err != nil || p.Filename != "x.bin" || p.ContentType != "application/x" {
		t.Fatalf("as/mime: %+v %v", p, err)
	}
	if _, err := AttachmentFromPath(filepath.Join(dir, "missing")).resolve(ctx, nil); err == nil {
		t.Error("missing file")
	}
	disks := func(name string) (StorageDisk, error) {
		if name == "bad" {
			return nil, errors.New("no disk")
		}
		return memDisk{"reports/a.csv": "1,2"}, nil
	}
	p, err = AttachmentFromStorage("reports/a.csv").resolve(ctx, disks)
	if err != nil || string(p.Data) != "1,2" || p.Filename != "a.csv" || p.ContentType != "text/csv" {
		t.Fatalf("storage: %+v %v", p, err)
	}
	if _, err := AttachmentFromStorage("x").resolve(ctx, nil); !errors.Is(err, ErrNoStorage) {
		t.Errorf("no storage: %v", err)
	}
	if _, err := AttachmentFromStorageDisk("bad", "x").resolve(ctx, disks); err == nil {
		t.Error("bad disk")
	}
	if _, err := AttachmentFromStorage("missing").resolve(ctx, disks); err == nil {
		t.Error("missing storage file")
	}
	boom := errors.New("boom")
	if _, err := AttachmentFromData(func(context.Context) ([]byte, error) { return nil, boom }, "x").resolve(ctx, nil); !errors.Is(err, boom) {
		t.Errorf("data error: %v", err)
	}
	a := AttachmentFromStorageDisk("s3", "a.csv").As("b.csv").WithMime("text/csv")
	if a.Disk() != "s3" || a.Path() != "a.csv" || a.Name() != "b.csv" || a.Mime() != "text/csv" || !a.IsStorage() {
		t.Error("getters")
	}
	m := New().AttachFromStorageDisk("s3", "a.csv", "b.csv").AttachPath(path, "r.pdf").AttachFromStorage("c.csv")
	if !m.HasAttachment(AttachmentFromStorageDisk("s3", "a.csv").As("b.csv")) || !m.HasAttachment(AttachmentFromPath(path)) ||
		m.HasAttachment(AttachmentFromStorageDisk("s3", "a.csv").As("other.csv")) || !m.HasAttachment(AttachmentFromStorage("c.csv")) {
		t.Error("HasAttachment")
	}
}

type attachableModel struct{ path string }

func (a attachableModel) ToMailAttachment() Attachment { return AttachmentFromStorage(a.path) }

// AttachableTest.
func TestAttachable(t *testing.T) {
	var a Attachable = attachableModel{"photo.jpg"}
	m := New().Attach(a.ToMailAttachment())
	if !m.HasAttachment(AttachmentFromStorage("photo.jpg")) {
		t.Error("attachable")
	}
}

func TestTemplates(t *testing.T) {
	ctx := context.Background()
	v := View("mail.plain", map[string]any{"name": "A"})
	if v.Name() != "mail.plain" || v.IsZero() || v.Data() == nil {
		t.Error("View getters")
	}
	out, err := renderTemplate(ctx, v, map[string]any{"name": "B"})
	if err != nil || !strings.Contains(out, "Hello B") {
		t.Errorf("with overrides map data: %q %v", out, err)
	}
	out, err = renderTemplate(ctx, View("mail.plain"), map[string]any{"name": "C"})
	if err != nil || !strings.Contains(out, "Hello C") {
		t.Errorf("with as data: %q %v", out, err)
	}
	f := Func(func(w *katana.Writer, s string) error { w.Raw("fn:" + s); return nil }, "x")
	out, err = renderTemplate(ctx, f, nil)
	if err != nil || out != "fn:x" || f.Name() != "" {
		t.Errorf("Func: %q %v", out, err)
	}
	if out, err := renderTemplate(ctx, Template{}, nil); out != "" || err != nil {
		t.Error("zero template")
	}
	if _, err := renderTemplate(ctx, View("mail.missing"), nil); err == nil {
		t.Error("missing view")
	}
	if mergeData(struct{}{}, map[string]any{"a": 1}) != struct{}{} {
		t.Error("struct data is kept")
	}
}

// RenderingMailWithLocaleTest: the mailable's locale is the render's.
func TestRenderBodiesLocale(t *testing.T) {
	loc := Func(func(w *katana.Writer, _ int) error {
		l, _ := translation.LocaleFrom(w.Context())
		w.Raw("locale:" + l)
		return nil
	}, 0)
	h, _, err := New().View(loc).Locale("es").RenderBodies(context.Background(), nil)
	if err != nil || h != "locale:es" {
		t.Errorf("RenderBodies = %q %v", h, err)
	}
	if _, _, err := New().RenderBodies(context.Background(), nil); !errors.Is(err, ErrNoContent) {
		t.Errorf("no content: %v", err)
	}
}
