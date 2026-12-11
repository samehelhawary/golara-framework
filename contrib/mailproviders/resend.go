package mailproviders

import (
	"context"
	"errors"
	"net/http"

	"github.com/samehelhawary/golara-framework/mail"
)

// ResendTransport sends with Resend's emails API (the source framework's
// ResendTransport).
type ResendTransport struct {
	Key string
	// Endpoint is the API host or base URL (api.resend.com).
	Endpoint string
	Client   *http.Client
}

// NewResendTransport returns a Resend transport.
func NewResendTransport(key string, client *http.Client) *ResendTransport {
	return &ResendTransport{Key: key, Endpoint: "api.resend.com", Client: client}
}

func newResendFromConfig(m *mail.Manager, cfg map[string]any) (mail.Transport, error) {
	key := first(m, cfg, "resend", "key")
	if key == "" {
		return nil, errors.New("mailproviders: resend needs a key")
	}
	return NewResendTransport(key, httpClient(cfg)), nil
}

type resendAttachment struct {
	Filename    string `json:"filename"`
	Content     string `json:"content"`
	ContentType string `json:"content_type"`
	ContentID   string `json:"content_id,omitempty"`
}

// Payload returns the API request body of msg.
func (t *ResendTransport) Payload(msg *mail.Message) (map[string]any, error) {
	sender, _, err := msg.Envelope()
	if err != nil {
		return nil, err
	}
	from := sender.String()
	if len(msg.From) > 0 {
		from = msg.From[0].String()
	}
	headers := map[string]string{}
	for _, h := range msg.TextHeaders() {
		headers[h.Name] = h.Value
	}
	for _, tag := range msg.Tags {
		headers["X-Tag"] = tag
	}
	for _, md := range msg.Metadata {
		headers["X-Metadata-"+md.Key] = md.Value
	}
	atts := []resendAttachment{}
	for _, a := range msg.Attachments {
		ra := resendAttachment{Filename: a.Filename, Content: b64(a.Data), ContentType: a.ContentType}
		if a.Inline {
			ra.ContentID = a.ContentID
		}
		atts = append(atts, ra)
	}
	return map[string]any{
		"from":        from,
		"to":          addresses(msg.To),
		"cc":          addresses(msg.Cc),
		"bcc":         addresses(msg.Bcc),
		"reply_to":    addresses(msg.ReplyTo),
		"headers":     headers,
		"subject":     msg.Subject,
		"html":        msg.HTML,
		"text":        msg.Text,
		"attachments": atts,
	}, nil
}

// Send delivers msg; the Resend email ID is the SentMessage's MessageID
// (and the message's X-Resend-Email-ID header).
func (t *ResendTransport) Send(ctx context.Context, msg *mail.Message) (*mail.SentMessage, error) {
	s, err := mail.NewSentMessage(msg)
	if err != nil {
		return nil, err
	}
	payload, err := t.Payload(msg)
	if err != nil {
		return nil, err
	}
	h := http.Header{}
	h.Set("Authorization", "Bearer "+t.Key)
	var res struct {
		ID      string `json:"id"`
		Message string `json:"message"`
	}
	code, err := postJSON(ctx, t.Client, baseURL(t.Endpoint)+"/emails", h, payload, &res)
	if err != nil {
		return nil, transportError(t.String(), "request to Resend API failed. Reason: %w", err)
	}
	if code != http.StatusOK {
		return nil, transportError(t.String(), "request to Resend API failed. Reason: %s", res.Message)
	}
	s.MessageID = res.ID
	msg.AddHeader("X-Resend-Email-ID", res.ID)
	return s, nil
}

func (t *ResendTransport) String() string { return "resend" }
