package mail

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type user struct{ email, name string }

func (u user) MailAddress() Address { return Addr(u.email, u.name) }

// MailMailerTest::testToAllowsEmailAndName, testMailerRejectsAddressesContainingLineBreaks.
func TestAddresses(t *testing.T) {
	a := Addr("x@example.com")
	got, err := Addresses("Taylor <taylor@example.com>", Addr("a@example.com", "A"), &a, (*Address)(nil), nil,
		user{"u@example.com", "U"}, []string{"s@example.com"}, []Address{Addr("b@example.com")},
		[]Recipient{user{"r@example.com", ""}}, []any{"c@example.com", user{"d@example.com", ""}}, "not an address")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"taylor@example.com", "a@example.com", "x@example.com", "u@example.com", "s@example.com", "b@example.com", "r@example.com", "c@example.com", "d@example.com", "not an address"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i, w := range want {
		if got[i].Address != w {
			t.Errorf("%d = %v, want %s", i, got[i], w)
		}
	}
	if got[0].Name != "Taylor" || got[0].String() != `"Taylor" <taylor@example.com>` || got[2].String() != "x@example.com" {
		t.Errorf("names: %v", got[0])
	}
	for _, bad := range []any{"", "a@example.com\r\nBcc: evil@example.com", []string{""}, []any{1}, 3.5} {
		if _, err := Addresses(bad); !errors.Is(err, ErrInvalidRecipient) {
			t.Errorf("Addresses(%#v) = %v", bad, err)
		}
	}
	if !Addr("A@Example.com", "N").Is("a@example.com") || Addr("a@example.com", "N").Is("a@example.com", "M") || !Addr("a@example.com").Is("a@example.com", "") {
		t.Error("Is")
	}
}

// MailMessageTest: headers, tags, metadata, attachments and embeds.
func TestMessage(t *testing.T) {
	m := NewMessage()
	m.From = []Address{Addr("from@example.com")}
	m.Sender = &Address{Address: "sender@example.com"}
	m.To = []Address{Addr("to@example.com")}
	m.ReplyTo = []Address{Addr("reply@example.com")}
	m.Subject = "Subject"
	m.HTML = "<p>x</p>"
	m.Priority = 2
	m.AddHeader("X-A", "1").AddHeader("X-A", "2").AddHeader("X-B", "3")
	if v, ok := m.Header("x-a"); !ok || v != "1" {
		t.Error("Header")
	}
	m.RemoveHeader("X-B")
	if _, ok := m.Header("X-B"); ok {
		t.Error("RemoveHeader")
	}
	m.AddTag("t1").AddTag("t2").AddMetadata("k", "v")
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.txt")
	_ = os.WriteFile(path, []byte("hello"), 0o600)
	if err := m.Attach(path, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.Attach(filepath.Join(dir, "missing"), "", ""); err == nil {
		t.Error("Attach of a missing file")
	}
	m.AttachData([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, "noext", "")
	m.AttachData(nil, "empty", "")
	cid := m.EmbedData([]byte("img"), "logo.png", "")
	if again := m.EmbedData([]byte("img"), "logo.png", ""); again != cid {
		t.Error("embedding a name twice reuses the part")
	}
	if _, err := m.Embed(filepath.Join(dir, "missing.png")); err == nil {
		t.Error("Embed of a missing file")
	}
	if c, err := m.Embed(path); err != nil || !strings.HasPrefix(c, "cid:") {
		t.Errorf("Embed = %q %v", c, err)
	}
	if m.Attachments[0].ContentType != "text/plain; charset=utf-8" || m.Attachments[1].ContentType != "image/png" || m.Attachments[2].ContentType != "application/octet-stream" {
		t.Errorf("types: %s %s %s", m.Attachments[0].ContentType, m.Attachments[1].ContentType, m.Attachments[2].ContentType)
	}
	c := m.Clone()
	c.To[0] = Addr("other@example.com")
	c.Sender.Address = "x"
	if m.To[0].Address != "to@example.com" || m.Sender.Address != "sender@example.com" {
		t.Error("Clone shares slices")
	}
	raw, err := m.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"X-Priority: 2 (High)", "X-Tag: t1, t2", "X-Metadata-k: v", "X-A: 1, 2", "Sender: sender@example.com", "Reply-To: <reply@example.com>", "Content-Disposition: attachment; filename=\"doc.txt\"", "Content-Id: <", "text/html", "@golara>"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("MIME lacks %q", want)
		}
	}
	if hs := m.TextHeaders(); len(hs) != 3 || hs[0].Name != "X-Priority" {
		t.Errorf("TextHeaders = %v", hs)
	}
	sender, rcpts, err := m.Envelope()
	if err != nil || sender.Address != "sender@example.com" || len(rcpts) != 1 {
		t.Errorf("Envelope = %v %v %v", sender, rcpts, err)
	}
	m.ReturnPath = "bounce@example.com"
	if raw, _ := m.Bytes(); !strings.Contains(string(raw), "Return-Path: <bounce@example.com>") {
		t.Error("Return-Path")
	}
	empty := NewMessage()
	if _, _, err := empty.Envelope(); !errors.Is(err, ErrNoSender) {
		t.Error("no sender")
	}
	empty.From = []Address{Addr("a@example.com")}
	if _, _, err := empty.Envelope(); !errors.Is(err, ErrNoRecipients) {
		t.Error("no recipients")
	}
	if raw, err := empty.Bytes(); err != nil || !strings.Contains(string(raw), "text/plain") {
		t.Errorf("text-only message: %v", err)
	}
	bad := NewMessage()
	bad.From = []Address{{Address: "not an address"}}
	if _, err := bad.Bytes(); err == nil {
		t.Error("invalid from")
	}
	if (&TransportError{Transport: "x", Err: errors.New("mail: y")}).Error() != "mail: x: y" || !errors.Is(errors.Unwrap(&TransportError{Err: ErrNoSender}), ErrNoSender) {
		t.Error("TransportError")
	}
}
