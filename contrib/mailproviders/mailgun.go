package mailproviders

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"

	"github.com/samehelhawary/golara-framework/mail"
)

// MailgunTransport sends the MIME message to Mailgun's messages.mime API
// (Symfony's MailgunHttpTransport, the source framework's mailgun
// transport). Tags become X-Mailgun-Tag headers and metadata the
// X-Mailgun-Variables header.
type MailgunTransport struct {
	Key    string
	Domain string
	// Endpoint is the API host (api.mailgun.net, api.eu.mailgun.net) or
	// a base URL.
	Endpoint string
	Client   *http.Client
}

// NewMailgunTransport returns a Mailgun transport; endpoint "" or
// "default" is api.mailgun.net.
func NewMailgunTransport(key, domain, endpoint string, client *http.Client) *MailgunTransport {
	if endpoint == "" || endpoint == "default" {
		endpoint = "api.mailgun.net"
	}
	return &MailgunTransport{Key: key, Domain: domain, Endpoint: endpoint, Client: client}
}

func newMailgunFromConfig(m *mail.Manager, cfg map[string]any) (mail.Transport, error) {
	if mail.String(cfg["secret"]) == "" {
		if s, ok := m.Config().Get("services.mailgun").(map[string]any); ok {
			cfg = s
		}
	}
	key, domain := mail.String(cfg["secret"]), mail.String(cfg["domain"])
	if key == "" || domain == "" {
		return nil, fmt.Errorf("mailproviders: mailgun needs a secret and a domain")
	}
	return NewMailgunTransport(key, domain, mail.String(cfg["endpoint"]), httpClient(cfg)), nil
}

// Send delivers msg.
func (t *MailgunTransport) Send(ctx context.Context, msg *mail.Message) (*mail.SentMessage, error) {
	s, err := mail.NewSentMessage(msg)
	if err != nil {
		return nil, err
	}
	m := msg.Clone()
	for _, tag := range m.Tags {
		m.AddHeader("X-Mailgun-Tag", tag)
	}
	if len(m.Metadata) > 0 {
		vars := map[string]string{}
		for _, md := range m.Metadata {
			vars[md.Key] = md.Value
		}
		b, _ := json.Marshal(vars)
		m.AddHeader("X-Mailgun-Variables", string(b))
	}
	m.Tags, m.Metadata = nil, nil
	raw, err := m.Bytes()
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("to", strings.Join(formatted(s.Recipients), ","))
	part, _ := w.CreateFormFile("message", "message.mime")
	_, _ = part.Write(raw)
	if err := w.Close(); err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("%s/v3/%s/messages.mime", baseURL(t.Endpoint), url.PathEscape(t.Domain))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("api", t.Key)
	req.Header.Set("Content-Type", w.FormDataContentType())
	var res struct {
		ID      string `json:"id"`
		Message string `json:"message"`
	}
	code, err := do(t.Client, req, &res)
	if err != nil {
		return nil, transportError(t.String(), "%w", err)
	}
	if code != http.StatusOK {
		return nil, transportError(t.String(), "unable to send an email: %s (code %d)", res.Message, code)
	}
	s.MessageID = strings.Trim(res.ID, "<>")
	return s, nil
}

func (t *MailgunTransport) String() string { return "mailgun+https://" + t.Endpoint }
