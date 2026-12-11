package mail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func testMessage() *Message {
	msg := NewMessage()
	msg.From = []Address{Addr("from@example.com", "From")}
	msg.To = []Address{Addr("to@example.com")}
	msg.Bcc = []Address{Addr("bcc@example.com")}
	msg.Subject = "Test"
	msg.Text = "Hello\n.dot line"
	msg.HTML = "<p>Hello ünïcode</p>"
	return msg
}

func failing(name string) Transport {
	return TransportFunc{Name: name, Fn: func(context.Context, *Message) (*SentMessage, error) { return nil, errors.New(name + " down") }}
}

type countingTransport struct {
	name string
	mu   sync.Mutex
	n    int
}

func (c *countingTransport) Send(_ context.Context, msg *Message) (*SentMessage, error) {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	return NewSentMessage(msg)
}

func (c *countingTransport) String() string { return c.name }

// MailFailoverTransportTest: the first live transport sends; a dead one
// is skipped until retry_after passes.
func TestFailoverTransport(t *testing.T) {
	ctx := context.Background()
	a, b := &countingTransport{name: "a"}, &countingTransport{name: "b"}
	f := NewFailoverTransport([]Transport{a, b}, 0)
	for range 3 {
		if _, err := f.Send(ctx, testMessage()); err != nil {
			t.Fatal(err)
		}
	}
	if a.n != 3 || b.n != 0 || f.String() != "failover(a b)" {
		t.Fatalf("a=%d b=%d %s", a.n, b.n, f)
	}
	now := time.Unix(0, 0)
	bad := failing("bad")
	f = NewFailoverTransport([]Transport{bad, b}, time.Minute)
	f.now = func() time.Time { return now }
	s, err := f.Send(ctx, testMessage())
	if err != nil || s.Transport != "b" || b.n != 1 {
		t.Fatalf("failover: %v %v", s, err)
	}
	if _, err := f.Send(ctx, testMessage()); err != nil || b.n != 2 {
		t.Fatal("sticks to b")
	}
	f = NewFailoverTransport([]Transport{failing("x"), failing("y")}, 0)
	if _, err := f.Send(ctx, testMessage()); !errors.Is(err, ErrAllTransportsFailed) || !strings.Contains(err.Error(), "x down") {
		t.Errorf("all failed: %v", err)
	}
	if _, err := NewFailoverTransport(nil, 0).Send(ctx, testMessage()); !errors.Is(err, ErrAllTransportsFailed) {
		t.Error("no transports")
	}
	// The dead transport is retried after retry_after.
	f = NewFailoverTransport([]Transport{failing("x"), b}, time.Minute)
	f.now = func() time.Time { return now }
	_, _ = f.Send(ctx, testMessage())
	f.mu.Lock()
	until := f.dead[0]
	f.mu.Unlock()
	if !until.Equal(now.Add(time.Minute)) {
		t.Errorf("dead until %v", until)
	}
}

// MailRoundRobinTransportTest: transports take turns.
func TestRoundRobinTransport(t *testing.T) {
	ctx := context.Background()
	a, b, c := &countingTransport{name: "a"}, &countingTransport{name: "b"}, &countingTransport{name: "c"}
	r := NewRoundRobinTransport([]Transport{a, b, c}, 0)
	for range 6 {
		if _, err := r.Send(ctx, testMessage()); err != nil {
			t.Fatal(err)
		}
	}
	if a.n != 2 || b.n != 2 || c.n != 2 || r.String() != "roundrobin(a b c)" {
		t.Errorf("a=%d b=%d c=%d", a.n, b.n, c.n)
	}
	r = NewRoundRobinTransport([]Transport{failing("x"), a}, 0)
	for range 4 {
		if _, err := r.Send(ctx, testMessage()); err != nil {
			t.Fatal(err)
		}
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	r = NewRoundRobinTransport([]Transport{failing("x"), failing("y")}, 0)
	if _, err := r.Send(cctx, testMessage()); !errors.Is(err, ErrAllTransportsFailed) {
		t.Errorf("cancelled: %v", err)
	}
}

// MailLogTransportTest::testItDecodesTheMessageBeforeLogging.
func TestLogTransport(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	tr := NewLogTransport(l)
	if _, err := tr.Send(context.Background(), testMessage()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "ünïcode") || !strings.Contains(buf.String(), "Subject: Test") || tr.String() != "log" {
		t.Errorf("log = %s", buf.String())
	}
	if _, err := NewLogTransport(nil).Send(context.Background(), NewMessage()); !errors.Is(err, ErrNoSender) {
		t.Errorf("no sender: %v", err)
	}
	// Only quoted-printable parts are decoded.
	raw := "A\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nx=3Dy\r\n--b\r\nContent-Transfer-Encoding: base64\r\n\r\neD0zRA=3D\r\n"
	got := decodeQuotedPrintable(raw)
	if !strings.Contains(got, "\r\n\r\nx=y\r\n--b") || !strings.Contains(got, "eD0zRA=3D") {
		t.Errorf("decode = %q", got)
	}
	if decodeQuotedPrintable("plain") != "plain" {
		t.Error("plain")
	}
}

func TestArrayTransport(t *testing.T) {
	tr := NewArrayTransport()
	if _, err := tr.Send(context.Background(), NewMessage()); err == nil {
		t.Error("no sender")
	}
	if _, err := tr.Send(context.Background(), testMessage()); err != nil || len(tr.Messages()) != 1 || tr.String() != "array" {
		t.Fatal(err)
	}
	tr.Flush()
	if len(tr.Messages()) != 0 {
		t.Error("Flush")
	}
}

func TestSMTPTransport(t *testing.T) {
	srv := newFakeSMTPServer(t)
	tr, err := NewSMTPTransport(SMTPConfig{Host: "127.0.0.1", Port: srv.port(), Username: "u", Password: "p", LocalDomain: "golara.test", Timeout: 5 * time.Second, AutoTLS: new(bool)})
	if err != nil {
		t.Fatal(err)
	}
	if tr.String() != fmt.Sprintf("smtp://127.0.0.1:%d", srv.port()) {
		t.Errorf("String = %s", tr)
	}
	msg := testMessage()
	msg.ReturnPath = "bounce@example.com"
	if _, err := tr.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	got := srv.received()
	if len(got) != 1 {
		t.Fatalf("received %d", len(got))
	}
	s := got[0]
	if s.From != "bounce@example.com" || strings.Join(s.Rcpt, ",") != "to@example.com,bcc@example.com" || s.Helo != "golara.test" {
		t.Errorf("session = %+v", s)
	}
	if !strings.Contains(s.Data, "Subject: Test") || strings.Contains(s.Data, "bcc@example.com") {
		t.Errorf("data = %s", s.Data)
	}
	if _, err := tr.Send(context.Background(), NewMessage()); err == nil {
		t.Error("no sender")
	}
	dead, _ := NewSMTPTransport(SMTPConfig{Host: "127.0.0.1", Port: 1, Timeout: time.Second})
	if _, err := dead.Send(context.Background(), testMessage()); !IsTransportError(err) || IsTransportError(errors.New("x")) {
		t.Errorf("dial error: %v", err)
	} else if !strings.Contains(err.Error(), "smtp://127.0.0.1:1") {
		t.Errorf("error = %v", err)
	}
}

func TestSMTPConfig(t *testing.T) {
	for _, c := range []struct {
		cfg  SMTPConfig
		want string
	}{
		{SMTPConfig{}, "smtp://localhost:25"},
		{SMTPConfig{Port: 465}, "smtps://localhost:465"},
		{SMTPConfig{Scheme: "smtps"}, "smtps://localhost:465"},
		{SMTPConfig{Host: "h", Port: 587, RequireTLS: true}, "smtp://h:587"},
		{SMTPConfig{Host: "h", VerifyPeer: new(bool), Dial: nil}, "smtp://h:25"},
	} {
		tr, err := NewSMTPTransport(c.cfg)
		if err != nil || tr.String() != c.want {
			t.Errorf("%+v: %v %v", c.cfg, tr, err)
		}
	}
	if _, err := NewSMTPTransport(SMTPConfig{Scheme: "http"}); err == nil {
		t.Error("bad scheme")
	}
	c, err := ParseSMTPURL("smtps://user:p%40ss@mail.example.com:465?local_domain=x.test&timeout=2.5&require_tls=true&auto_tls=false&verify_peer=0")
	if err != nil || c.Scheme != "smtps" || c.Username != "user" || c.Password != "p@ss" || c.Port != 465 || c.LocalDomain != "x.test" ||
		c.Timeout != 2500*time.Millisecond || !c.RequireTLS || *c.AutoTLS || *c.VerifyPeer {
		t.Errorf("ParseSMTPURL = %+v %v", c, err)
	}
	for _, bad := range []string{"smtp://h:x", "smtp://h?timeout=x", "::"} {
		if _, err := ParseSMTPURL(bad); err == nil {
			t.Errorf("ParseSMTPURL(%q) ok", bad)
		}
	}
}

// The sendmail tests run this test binary as sendmail: with
// GOLARA_FAKE_SENDMAIL set it records its arguments and input (-t) or
// speaks SMTP on stdio (-bs).
func TestMain(m *testing.M) {
	if out := os.Getenv("GOLARA_FAKE_SENDMAIL"); out != "" {
		fakeSendmail(out)
		return
	}
	os.Exit(m.Run())
}

func fakeSendmail(out string) {
	args := os.Args[1:]
	var rec strings.Builder
	rec.WriteString(strings.Join(args, " ") + "\n")
	for _, a := range args {
		if a == "-bs" {
			var mu sync.Mutex
			var sessions []smtpSession
			serveSMTP(struct {
				io.Reader
				io.Writer
			}{os.Stdin, os.Stdout}, &mu, &sessions)
			for _, s := range sessions {
				rec.WriteString(s.From + " " + strings.Join(s.Rcpt, ",") + "\n" + s.Data)
			}
			_ = os.WriteFile(out, []byte(rec.String()), 0o600)
			return
		}
	}
	data, _ := io.ReadAll(os.Stdin)
	rec.Write(data)
	_ = os.WriteFile(out, []byte(rec.String()), 0o600)
	if os.Getenv("GOLARA_FAKE_SENDMAIL_FAIL") != "" {
		fmt.Fprintln(os.Stderr, "sendmail: refused")
		os.Exit(1)
	}
}

func TestSendmailTransport(t *testing.T) {
	exe, err := os.Executable()
	if err != nil || strings.ContainsAny(exe, " \t") {
		t.Skip("test binary path has spaces")
	}
	out := t.TempDir() + "/out"
	t.Setenv("GOLARA_FAKE_SENDMAIL", out)

	tr, err := NewSendmailTransport(exe + " -t")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Send(context.Background(), testMessage()); err != nil {
		t.Fatal(err)
	}
	rec, _ := os.ReadFile(out)
	first, body, _ := strings.Cut(string(rec), "\n")
	if first != "-ffrom@example.com to@example.com bcc@example.com" {
		t.Errorf("-t args = %q", first)
	}
	if strings.Contains(body, "\r\n") || !strings.Contains(body, "Subject: Test") {
		t.Errorf("-t body = %q", body)
	}
	if !strings.HasPrefix(tr.String(), "sendmail://") {
		t.Error("String")
	}

	tr, _ = NewSendmailTransport(exe + " -bs")
	if _, err := tr.Send(context.Background(), testMessage()); err != nil {
		t.Fatal(err)
	}
	rec, _ = os.ReadFile(out)
	if !strings.Contains(string(rec), "-bs\nfrom@example.com to@example.com,bcc@example.com\n") || !strings.Contains(string(rec), "Subject: Test") {
		t.Errorf("-bs = %q", rec)
	}

	t.Setenv("GOLARA_FAKE_SENDMAIL_FAIL", "1")
	tr, _ = NewSendmailTransport(exe + " -t -i")
	if _, err := tr.Send(context.Background(), testMessage()); !IsTransportError(err) || !strings.Contains(err.Error(), "refused") {
		t.Errorf("failure: %v", err)
	}
	if _, err := tr.Send(context.Background(), NewMessage()); err == nil {
		t.Error("no sender")
	}
	if _, err := NewSendmailTransport("/usr/sbin/sendmail"); err == nil {
		t.Error("needs -bs or -t")
	}
	if tr, err := NewSendmailTransport(""); err != nil || !strings.Contains(tr.String(), "-bs") {
		t.Error("default path")
	}
	tr, _ = NewSendmailTransport(t.TempDir() + "/missing -bs")
	if _, err := tr.Send(context.Background(), testMessage()); err == nil {
		t.Error("missing binary")
	}
}
