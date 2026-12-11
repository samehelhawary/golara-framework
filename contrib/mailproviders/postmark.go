package mailproviders

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/samehelhawary/golara-framework/mail"
)

// PostmarkTransport sends with Postmark's email API (Symfony's
// PostmarkApiTransport, the source framework's postmark transport).
type PostmarkTransport struct {
	Token string
	// MessageStream is the default message stream (message_stream_id);
	// an X-PM-Message-Stream header overrides it.
	MessageStream string
	// Endpoint is the API host or base URL (api.postmarkapp.com).
	Endpoint string
	Client   *http.Client
}

// NewPostmarkTransport returns a Postmark transport.
func NewPostmarkTransport(token, messageStream string, client *http.Client) *PostmarkTransport {
	return &PostmarkTransport{Token: token, MessageStream: messageStream, Endpoint: "api.postmarkapp.com", Client: client}
}

func newPostmarkFromConfig(m *mail.Manager, cfg map[string]any) (mail.Transport, error) {
	token := first(m, cfg, "postmark", "token", "key")
	if token == "" {
		return nil, errors.New("mailproviders: postmark needs a token")
	}
	return NewPostmarkTransport(token, mail.String(cfg["message_stream_id"]), httpClient(cfg)), nil
}

type postmarkHeader struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

type postmarkAttachment struct {
	Name        string `json:"Name"`
	Content     string `json:"Content"`
	ContentType string `json:"ContentType"`
	ContentID   string `json:"ContentID,omitempty"`
}

// ErrPostmarkSingleTag is returned for a message with more than one tag.
var ErrPostmarkSingleTag = errors.New("postmark only allows a single tag per email")

// Payload returns the API request body of msg (exported for tests and
// inspection).
func (t *PostmarkTransport) Payload(msg *mail.Message) (map[string]any, error) {
	sender, _, err := msg.Envelope()
	if err != nil {
		return nil, err
	}
	p := map[string]any{
		"From":        sender.String(),
		"To":          strings.Join(formatted(msg.To), ","),
		"Cc":          strings.Join(formatted(msg.Cc), ","),
		"Bcc":         strings.Join(formatted(msg.Bcc), ","),
		"ReplyTo":     strings.Join(formatted(msg.ReplyTo), ","),
		"Subject":     msg.Subject,
		"TextBody":    msg.Text,
		"HtmlBody":    msg.HTML,
		"Attachments": []postmarkAttachment{},
	}
	if len(msg.From) > 0 {
		p["From"] = msg.From[0].String()
	}
	atts := []postmarkAttachment{}
	for _, a := range msg.Attachments {
		pa := postmarkAttachment{Name: a.Filename, Content: b64(a.Data), ContentType: a.ContentType}
		if a.Inline {
			pa.ContentID = "cid:" + a.ContentID
		}
		atts = append(atts, pa)
	}
	p["Attachments"] = atts
	if len(msg.Tags) > 1 {
		return nil, ErrPostmarkSingleTag
	}
	if len(msg.Tags) == 1 {
		p["Tag"] = msg.Tags[0]
	}
	if len(msg.Metadata) > 0 {
		md := map[string]string{}
		for _, m := range msg.Metadata {
			md[m.Key] = m.Value
		}
		p["Metadata"] = md
	}
	var headers []postmarkHeader
	for _, h := range msg.TextHeaders() {
		if strings.EqualFold(h.Name, "X-PM-Message-Stream") {
			p["MessageStream"] = h.Value
			continue
		}
		headers = append(headers, postmarkHeader{h.Name, h.Value})
	}
	if len(headers) > 0 {
		p["Headers"] = headers
	}
	if _, ok := p["MessageStream"]; !ok && t.MessageStream != "" {
		p["MessageStream"] = t.MessageStream
	}
	return p, nil
}

// Send delivers msg.
func (t *PostmarkTransport) Send(ctx context.Context, msg *mail.Message) (*mail.SentMessage, error) {
	s, err := mail.NewSentMessage(msg)
	if err != nil {
		return nil, err
	}
	payload, err := t.Payload(msg)
	if err != nil {
		return nil, transportError(t.String(), "%w", err)
	}
	h := http.Header{}
	h.Set("X-Postmark-Server-Token", t.Token)
	var res struct {
		MessageID string `json:"MessageID"`
		ErrorCode int    `json:"ErrorCode"`
		Message   string `json:"Message"`
	}
	code, err := postJSON(ctx, t.Client, baseURL(t.Endpoint)+"/email", h, payload, &res)
	if err != nil {
		return nil, transportError(t.String(), "%w", err)
	}
	if code != http.StatusOK {
		return nil, transportError(t.String(), "unable to send an email: %s (code %d)", res.Message, res.ErrorCode)
	}
	s.MessageID = res.MessageID
	return s, nil
}

func (t *PostmarkTransport) String() string { return "postmark+api://" + t.Endpoint }
