package ses

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	sesv1 "github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/smithy-go"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/mail"
)

type fakeV1 struct {
	in  *sesv1.SendRawEmailInput
	err error
}

func (f *fakeV1) SendRawEmail(_ context.Context, in *sesv1.SendRawEmailInput, _ ...func(*sesv1.Options)) (*sesv1.SendRawEmailOutput, error) {
	f.in = in
	if f.err != nil {
		return nil, f.err
	}
	return &sesv1.SendRawEmailOutput{MessageId: aws.String("ses-message-id")}, nil
}

type fakeV2 struct {
	in  *sesv2.SendEmailInput
	err error
}

func (f *fakeV2) SendEmail(_ context.Context, in *sesv2.SendEmailInput, _ ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error) {
	f.in = in
	if f.err != nil {
		return nil, f.err
	}
	return &sesv2.SendEmailOutput{MessageId: aws.String("ses-v2-message-id")}, nil
}

func message() *mail.Message {
	m := mail.NewMessage()
	m.From = []mail.Address{mail.Addr("myself@example.com", "Me")}
	m.To = []mail.Address{mail.Addr("me@example.com")}
	m.Bcc = []mail.Address{mail.Addr("you@example.com")}
	m.Subject = "Foo subject"
	m.Text = "Bar body"
	m.AddMetadata("FooTag", "TagValue")
	return m
}

// MailSesTransportTest::testSend: SendRawEmail with the envelope, the raw
// message and the metadata as tags; the message ID comes back.
func TestSend(t *testing.T) {
	f := &fakeV1{}
	tr := NewTransport(f, Options{ConfigurationSetName: "Laravel"})
	msg := message()
	s, err := tr.Send(context.Background(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if aws.ToString(f.in.Source) != `"Me" <myself@example.com>` || strings.Join(f.in.Destinations, ",") != "me@example.com,you@example.com" {
		t.Errorf("envelope = %s %v", aws.ToString(f.in.Source), f.in.Destinations)
	}
	if aws.ToString(f.in.ConfigurationSetName) != "Laravel" || aws.ToString(f.in.Tags[0].Name) != "FooTag" || !strings.Contains(string(f.in.RawMessage.Data), "Subject: Foo subject") {
		t.Errorf("input = %+v", f.in)
	}
	if v, _ := msg.Header("X-SES-Message-ID"); s.MessageID != "ses-message-id" || v != "ses-message-id" || tr.String() != "ses" {
		t.Errorf("id = %s", s.MessageID)
	}
	f.err = &smithy.GenericAPIError{Code: "MessageRejected", Message: "Email address is not verified."}
	if _, err := tr.Send(context.Background(), message()); !mail.IsTransportError(err) || !strings.Contains(err.Error(), "Reason: Email address is not verified.") {
		t.Errorf("error = %v", err)
	}
	if _, err := tr.Send(context.Background(), mail.NewMessage()); !errors.Is(err, mail.ErrNoSender) {
		t.Error("no sender")
	}
}

// MailSesV2TransportTest::testSend, testSesV2LocalConfiguration.
func TestSendV2(t *testing.T) {
	f := &fakeV2{}
	tr := NewV2Transport(f, Options{ConfigurationSetName: "Laravel"})
	msg := message()
	msg.ReturnPath = "bounce@example.com"
	msg.AddHeader("X-SES-LIST-MANAGEMENT-OPTIONS", "contactListName=TestList;topicName=TestTopic")
	msg.AddHeader("X-SES-TENANT-NAME", "tenant")
	s, err := tr.Send(context.Background(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if aws.ToString(f.in.FromEmailAddress) != "bounce@example.com" || len(f.in.Destination.ToAddresses) != 2 || aws.ToString(f.in.EmailTags[0].Value) != "TagValue" {
		t.Errorf("input = %+v", f.in)
	}
	if lo := f.in.ListManagementOptions; lo == nil || aws.ToString(lo.ContactListName) != "TestList" || aws.ToString(lo.TopicName) != "TestTopic" {
		t.Errorf("list options = %+v", lo)
	}
	if aws.ToString(f.in.TenantName) != "tenant" || aws.ToString(f.in.ConfigurationSetName) != "Laravel" || s.MessageID != "ses-v2-message-id" || tr.String() != "ses-v2" {
		t.Error("tenant/config set/id")
	}
	msg = message()
	msg.AddHeader("X-SES-LIST-MANAGEMENT-OPTIONS", "OnlyList")
	if _, err := tr.Send(context.Background(), msg); err != nil || aws.ToString(f.in.ListManagementOptions.ContactListName) != "OnlyList" || f.in.ListManagementOptions.TopicName != nil {
		t.Errorf("list only: %+v %v", f.in.ListManagementOptions, err)
	}
	f.err = errors.New("network down")
	if _, err := tr.Send(context.Background(), message()); !mail.IsTransportError(err) || !strings.Contains(err.Error(), "SES V2 API failed. Reason: network down") {
		t.Errorf("error = %v", err)
	}
	if _, err := tr.Send(context.Background(), mail.NewMessage()); !errors.Is(err, mail.ErrNoSender) {
		t.Error("no sender")
	}
}

// MailManager::createSesTransport: services.ses merged with the mailer's
// configuration; requests go to the configured endpoint.
func TestRegister(t *testing.T) {
	var paths []string
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		_ = r.ParseForm()
		bodies = append(bodies, r.Form.Encode())
		if strings.HasPrefix(r.URL.Path, "/v2/") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"MessageId":"v2-id"}`))
			return
		}
		w.Header().Set("Content-Type", "text/xml")
		_, _ = w.Write([]byte(`<SendRawEmailResponse xmlns="http://ses.amazonaws.com/doc/2010-12-01/"><SendRawEmailResult><MessageId>v1-id</MessageId></SendRawEmailResult></SendRawEmailResponse>`))
	}))
	defer srv.Close()
	cfg := config.New(map[string]any{
		"services": map[string]any{"ses": map[string]any{"key": "AKID", "secret": "SECRET", "region": "us-east-1"}},
		"mail": map[string]any{"mailers": map[string]any{
			"ses":    map[string]any{"transport": "ses", "endpoint": srv.URL, "options": map[string]any{"ConfigurationSetName": "set"}},
			"ses-v2": map[string]any{"transport": "ses-v2", "endpoint": srv.URL, "region": "eu-west-1"},
		}},
	})
	m := mail.NewManager(cfg)
	Register(m, awsconfig.WithHTTPClient(srv.Client()))
	for name, id := range map[string]string{"ses": "v1-id", "ses-v2": "v2-id"} {
		mm, err := m.Mailer(name)
		if err != nil {
			t.Fatal(err)
		}
		s, err := mm.SendMessage(context.Background(), message(), nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if s.MessageID != id {
			t.Errorf("%s id = %s", name, s.MessageID)
		}
	}
	joined := strings.Join(paths, " ")
	if len(paths) != 2 || !strings.Contains(strings.Join(bodies, " "), "ConfigurationSetName=set") || !strings.Contains(joined, "/v2/email/outbound-emails") {
		t.Errorf("requests = %v %v", paths, bodies)
	}
	if tr := m.MustMailer("ses").Transport().(*Transport); tr.Options.ConfigurationSetName != "set" {
		t.Error("options")
	}
	bad := mail.NewManager(config.New(nil))
	Register(bad, func(*awsconfig.LoadOptions) error { return errors.New("broken") })
	for _, tr := range []string{"ses", "ses-v2"} {
		if _, err := bad.Build(map[string]any{"transport": tr}); err == nil {
			t.Errorf("%s: no error", tr)
		}
	}
}
