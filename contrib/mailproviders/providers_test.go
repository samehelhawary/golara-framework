package mailproviders

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/mail"
)

func message() *mail.Message {
	m := mail.NewMessage()
	m.From = []mail.Address{mail.Addr("from@example.com", "From")}
	m.To = []mail.Address{mail.Addr("to@example.com", "To")}
	m.Cc = []mail.Address{mail.Addr("cc@example.com")}
	m.Bcc = []mail.Address{mail.Addr("bcc@example.com")}
	m.ReplyTo = []mail.Address{mail.Addr("reply@example.com", "Reply")}
	m.Subject = "Hello"
	m.Text = "text body"
	m.HTML = "<p>html body</p>"
	m.Priority = 1
	m.AddHeader("X-Custom", "v")
	m.AddTag("welcome")
	m.AddMetadata("user", "42")
	m.AttachData([]byte("a,b"), "data.csv", "text/csv")
	m.EmbedData([]byte("png"), "logo.png", "image/png")
	return m
}

type recorded struct {
	r    *http.Request
	body []byte
}

func server(t *testing.T, status int, response string) (*httptest.Server, *recorded) {
	t.Helper()
	rec := &recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.r = r
		rec.body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

// Symfony MailgunHttpTransportTest::testSend: the MIME message and the
// recipients posted to /v3/{domain}/messages.mime with basic auth.
func TestMailgun(t *testing.T) {
	srv, rec := server(t, 200, `{"id":"<foobar@example.com>","message":"Queued. Thank you."}`)
	tr := NewMailgunTransport("key", "example.com", srv.URL, srv.Client())
	s, err := tr.Send(context.Background(), message())
	if err != nil {
		t.Fatal(err)
	}
	if s.MessageID != "foobar@example.com" {
		t.Errorf("MessageID = %q", s.MessageID)
	}
	if rec.r.URL.Path != "/v3/example.com/messages.mime" {
		t.Errorf("path = %s", rec.r.URL.Path)
	}
	if u, p, ok := rec.r.BasicAuth(); !ok || u != "api" || p != "key" {
		t.Error("basic auth")
	}
	_, params, _ := mime.ParseMediaType(rec.r.Header.Get("Content-Type"))
	form, err := multipart.NewReader(strings.NewReader(string(rec.body)), params["boundary"]).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	if got := form.Value["to"][0]; got != `"To" <to@example.com>,cc@example.com,bcc@example.com` {
		t.Errorf("to = %q", got)
	}
	f, _ := form.File["message"][0].Open()
	raw, _ := io.ReadAll(f)
	for _, want := range []string{"X-Mailgun-Tag: welcome", `X-Mailgun-Variables: {"user":"42"}`, "Subject: Hello"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("MIME lacks %q", want)
		}
	}
	if strings.Contains(string(raw), "X-Tag:") || strings.Contains(string(raw), "X-Metadata-") {
		t.Error("tags and metadata must be mailgun headers")
	}

	srv, _ = server(t, 401, `{"message":"Forbidden"}`)
	tr = NewMailgunTransport("key", "example.com", srv.URL, nil)
	if _, err := tr.Send(context.Background(), message()); err == nil || !strings.Contains(err.Error(), "unable to send an email: Forbidden (code 401)") {
		t.Errorf("error = %v", err)
	}
	if NewMailgunTransport("k", "d", "", nil).String() != "mailgun+https://api.mailgun.net" {
		t.Error("default endpoint")
	}
}

// Symfony PostmarkApiTransportTest::testCustomHeader, testTagAndMetadataHeaders, testMessageStream.
func TestPostmark(t *testing.T) {
	srv, rec := server(t, 200, `{"MessageID":"pm-1","ErrorCode":0}`)
	tr := NewPostmarkTransport("token", "broadcasts", srv.Client())
	tr.Endpoint = srv.URL
	s, err := tr.Send(context.Background(), message())
	if err != nil {
		t.Fatal(err)
	}
	if s.MessageID != "pm-1" || rec.r.URL.Path != "/email" || rec.r.Header.Get("X-Postmark-Server-Token") != "token" {
		t.Errorf("request: %s %v", rec.r.URL.Path, rec.r.Header)
	}
	var p map[string]any
	if err := json.Unmarshal(rec.body, &p); err != nil {
		t.Fatal(err)
	}
	if p["From"] != `"From" <from@example.com>` || p["To"] != `"To" <to@example.com>` || p["Cc"] != "cc@example.com" || p["Tag"] != "welcome" ||
		p["MessageStream"] != "broadcasts" || p["Metadata"].(map[string]any)["user"] != "42" || p["HtmlBody"] != "<p>html body</p>" {
		t.Errorf("payload = %v", p)
	}
	headers := p["Headers"].([]any)
	if len(headers) != 2 || headers[0].(map[string]any)["Name"] != "X-Priority" {
		t.Errorf("headers = %v", headers)
	}
	atts := p["Attachments"].([]any)
	if len(atts) != 2 || atts[0].(map[string]any)["Content"] != "YSxi" || !strings.HasPrefix(atts[1].(map[string]any)["ContentID"].(string), "cid:") {
		t.Errorf("attachments = %v", atts)
	}
	m := message()
	m.AddHeader("X-PM-Message-Stream", "outbound")
	if p, _ := tr.Payload(m); p["MessageStream"] != "outbound" {
		t.Error("stream header")
	}
	m.AddTag("second")
	if _, err := tr.Send(context.Background(), m); !errors.Is(err, ErrPostmarkSingleTag) {
		t.Errorf("two tags: %v", err)
	}
	srv, _ = server(t, 422, `{"ErrorCode":300,"Message":"Invalid email request"}`)
	tr.Endpoint = srv.URL
	if _, err := tr.Send(context.Background(), message()); err == nil || !strings.Contains(err.Error(), "Invalid email request (code 300)") {
		t.Errorf("error = %v", err)
	}
}

// MailResendTransportTest.
func TestResend(t *testing.T) {
	srv, rec := server(t, 200, `{"id":"re_123"}`)
	tr := NewResendTransport("re_key", srv.Client())
	tr.Endpoint = srv.URL
	msg := message()
	s, err := tr.Send(context.Background(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := msg.Header("X-Resend-Email-ID"); s.MessageID != "re_123" || v != "re_123" {
		t.Errorf("id = %q", s.MessageID)
	}
	if rec.r.URL.Path != "/emails" || rec.r.Header.Get("Authorization") != "Bearer re_key" {
		t.Errorf("request = %s %v", rec.r.URL.Path, rec.r.Header)
	}
	var p map[string]any
	_ = json.Unmarshal(rec.body, &p)
	if p["from"] != `"From" <from@example.com>` || p["to"].([]any)[0] != "to@example.com" || p["bcc"].([]any)[0] != "bcc@example.com" ||
		p["reply_to"].([]any)[0] != "reply@example.com" || p["headers"].(map[string]any)["X-Custom"] != "v" || p["text"] != "text body" {
		t.Errorf("payload = %v", p)
	}
	atts := p["attachments"].([]any)
	if atts[0].(map[string]any)["filename"] != "data.csv" || atts[1].(map[string]any)["content_id"] == nil {
		t.Errorf("attachments = %v", atts)
	}
	srv, _ = server(t, 422, `{"statusCode":422,"message":"Invalid to field","name":"validation_error"}`)
	tr.Endpoint = srv.URL
	if _, err := tr.Send(context.Background(), message()); err == nil || !strings.Contains(err.Error(), "Reason: Invalid to field") {
		t.Errorf("error = %v", err)
	}
}

// MailCloudflareTransportTest.
func TestCloudflare(t *testing.T) {
	srv, rec := server(t, 200, `{"success":true,"errors":[]}`)
	tr := NewCloudflareTransport("acc", "cf-token", srv.Client())
	tr.Endpoint = srv.URL
	if _, err := tr.Send(context.Background(), message()); err != nil {
		t.Fatal(err)
	}
	if rec.r.URL.Path != "/client/v4/accounts/acc/email/sending/send" || rec.r.Header.Get("Authorization") != "Bearer cf-token" {
		t.Errorf("request = %s", rec.r.URL.Path)
	}
	var p map[string]any
	_ = json.Unmarshal(rec.body, &p)
	from := p["from"].(map[string]any)
	if from["name"] != "From" || from["address"] != "from@example.com" || p["reply_to"].(map[string]any)["name"] != "Reply" || p["to"].([]any)[0] != "to@example.com" {
		t.Errorf("payload = %v", p)
	}
	atts := p["attachments"].([]any)
	if atts[0].(map[string]any)["disposition"] != "attachment" || atts[1].(map[string]any)["disposition"] != "inline" {
		t.Errorf("attachments = %v", atts)
	}
	m := mail.NewMessage()
	m.From = []mail.Address{mail.Addr("a@example.com")}
	m.To = []mail.Address{mail.Addr("b@example.com")}
	if p, _ := tr.Payload(m); p["from"] != "a@example.com" || p["subject"] != nil || p["cc"] != nil || p["headers"] != nil || p["attachments"] != nil {
		t.Errorf("empty fields are left out: %v", p)
	}
	srv, _ = server(t, 400, `{"success":false,"errors":[{"code":10001,"message":"bad sender"}]}`)
	tr.Endpoint = srv.URL
	if _, err := tr.Send(context.Background(), message()); err == nil || !strings.Contains(err.Error(), "bad sender (code 400)") {
		t.Errorf("error = %v", err)
	}
	srv, _ = server(t, 500, `{}`)
	tr.Endpoint = srv.URL
	if _, err := tr.Send(context.Background(), message()); err == nil || !strings.Contains(err.Error(), "Unknown error") {
		t.Errorf("error = %v", err)
	}
}

func TestErrors(t *testing.T) {
	ctx := context.Background()
	empty := mail.NewMessage()
	for _, tr := range []mail.Transport{NewMailgunTransport("k", "d", "x", nil), NewPostmarkTransport("t", "", nil), NewResendTransport("k", nil), NewCloudflareTransport("a", "t", nil)} {
		if _, err := tr.Send(ctx, empty); !errors.Is(err, mail.ErrNoSender) {
			t.Errorf("%s: %v", tr, err)
		}
	}
	srv, _ := server(t, 200, `not json`)
	for _, tr := range []mail.Transport{
		NewMailgunTransport("k", "d", srv.URL, nil),
		&PostmarkTransport{Endpoint: srv.URL},
		&ResendTransport{Endpoint: srv.URL},
		&CloudflareTransport{Endpoint: srv.URL},
	} {
		if _, err := tr.Send(ctx, message()); !mail.IsTransportError(err) || !strings.Contains(err.Error(), "unexpected response") {
			t.Errorf("%s: %v", tr, err)
		}
	}
	for _, tr := range []mail.Transport{
		NewMailgunTransport("k", "d", "http://127.0.0.1:1", nil),
		&PostmarkTransport{Endpoint: "http://127.0.0.1:1"},
		&ResendTransport{Endpoint: "http://127.0.0.1:1"},
		&CloudflareTransport{Endpoint: "http://127.0.0.1:1"},
	} {
		if _, err := tr.Send(ctx, message()); !mail.IsTransportError(err) {
			t.Errorf("%s: %v", tr, err)
		}
	}
}

// MailManager::createMailgunTransport and friends: config, then services.*.
func TestRegister(t *testing.T) {
	cfg := config.New(map[string]any{
		"services": map[string]any{
			"mailgun":    map[string]any{"secret": "s", "domain": "mg.example.com", "endpoint": "api.eu.mailgun.net"},
			"postmark":   map[string]any{"token": "pt"},
			"resend":     map[string]any{"key": "rk"},
			"cloudflare": map[string]any{"account_id": "acc", "token": "ct"},
		},
		"mail": map[string]any{"mailers": map[string]any{
			"mailgun":    map[string]any{"transport": "mailgun"},
			"mailgun2":   map[string]any{"transport": "mailgun", "secret": "own", "domain": "d", "client": map[string]any{"timeout": 5}},
			"postmark":   map[string]any{"transport": "postmark", "message_stream_id": "s"},
			"resend":     map[string]any{"transport": "resend"},
			"cloudflare": map[string]any{"transport": "cloudflare"},
		}},
	})
	m := mail.NewManager(cfg)
	Register(m)
	for name, want := range map[string]string{
		"mailgun":    "mailgun+https://api.eu.mailgun.net",
		"mailgun2":   "mailgun+https://api.mailgun.net",
		"postmark":   "postmark+api://api.postmarkapp.com",
		"resend":     "resend",
		"cloudflare": "cloudflare",
	} {
		mm, err := m.Mailer(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if mm.Transport().String() != want {
			t.Errorf("%s = %s", name, mm.Transport())
		}
	}
	if tr := m.MustMailer("mailgun2").Transport().(*MailgunTransport); tr.Client.Timeout.Seconds() != 5 || tr.Key != "own" {
		t.Error("mailgun2 config")
	}
	bare := mail.NewManager(config.New(nil))
	Register(bare)
	for _, transport := range []string{"mailgun", "postmark", "resend", "cloudflare"} {
		if _, err := bare.Build(map[string]any{"transport": transport}); err == nil {
			t.Errorf("%s without credentials", transport)
		}
	}
}
