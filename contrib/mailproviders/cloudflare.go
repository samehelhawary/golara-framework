package mailproviders

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/samehelhawary/golara-framework/mail"
)

// CloudflareTransport sends with Cloudflare Email Sending (the source
// framework's CloudflareTransport).
type CloudflareTransport struct {
	AccountID string
	Token     string
	// Endpoint is the API host or base URL (api.cloudflare.com).
	Endpoint string
	Client   *http.Client
}

// NewCloudflareTransport returns a Cloudflare transport.
func NewCloudflareTransport(accountID, token string, client *http.Client) *CloudflareTransport {
	return &CloudflareTransport{AccountID: accountID, Token: token, Endpoint: "api.cloudflare.com", Client: client}
}

func newCloudflareFromConfig(m *mail.Manager, cfg map[string]any) (mail.Transport, error) {
	account, token := first(m, cfg, "cloudflare", "account_id"), first(m, cfg, "cloudflare", "token", "key")
	if account == "" || token == "" {
		return nil, errors.New("mailproviders: cloudflare needs an account_id and a token")
	}
	return NewCloudflareTransport(account, token, httpClient(cfg)), nil
}

type cloudflareAttachment struct {
	Content     string `json:"content"`
	Filename    string `json:"filename"`
	Type        string `json:"type"`
	Disposition string `json:"disposition"`
	ContentID   string `json:"content_id,omitempty"`
}

func cloudflareAddress(a mail.Address) any {
	if a.Name != "" {
		return map[string]string{"name": a.Name, "address": a.Address}
	}
	return a.Address
}

// Payload returns the API request body of msg; empty fields are left
// out, as the source framework's array_filter does.
func (t *CloudflareTransport) Payload(msg *mail.Message) (map[string]any, error) {
	sender, _, err := msg.Envelope()
	if err != nil {
		return nil, err
	}
	if len(msg.From) > 0 {
		sender = msg.From[0]
	}
	p := map[string]any{"from": cloudflareAddress(sender), "subject": msg.Subject}
	set := func(k string, v []string) {
		if len(v) > 0 {
			p[k] = v
		}
	}
	set("to", addresses(msg.To))
	set("cc", addresses(msg.Cc))
	set("bcc", addresses(msg.Bcc))
	if len(msg.ReplyTo) > 0 {
		p["reply_to"] = cloudflareAddress(msg.ReplyTo[0])
	}
	if msg.HTML != "" {
		p["html"] = msg.HTML
	}
	if msg.Text != "" {
		p["text"] = msg.Text
	}
	if msg.Subject == "" {
		delete(p, "subject")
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
	if len(headers) > 0 {
		p["headers"] = headers
	}
	var atts []cloudflareAttachment
	for _, a := range msg.Attachments {
		ca := cloudflareAttachment{Content: b64(a.Data), Filename: a.Filename, Type: a.ContentType, Disposition: "attachment"}
		if a.Inline {
			ca.Disposition, ca.ContentID = "inline", a.ContentID
		}
		atts = append(atts, ca)
	}
	if len(atts) > 0 {
		p["attachments"] = atts
	}
	return p, nil
}

// Send delivers msg.
func (t *CloudflareTransport) Send(ctx context.Context, msg *mail.Message) (*mail.SentMessage, error) {
	s, err := mail.NewSentMessage(msg)
	if err != nil {
		return nil, err
	}
	payload, err := t.Payload(msg)
	if err != nil {
		return nil, err
	}
	h := http.Header{}
	h.Set("Authorization", "Bearer "+t.Token)
	var res struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	endpoint := baseURL(t.Endpoint) + "/client/v4/accounts/" + url.PathEscape(t.AccountID) + "/email/sending/send"
	code, err := postJSON(ctx, t.Client, endpoint, h, payload, &res)
	if err != nil {
		return nil, transportError(t.String(), "request to Cloudflare API failed. Reason: %w", err)
	}
	if code != http.StatusOK {
		reason := "Unknown error"
		if len(res.Errors) > 0 {
			reason = res.Errors[0].Message
		}
		return nil, transportError(t.String(), "%s (code %d)", strings.TrimSpace(reason), code)
	}
	return s, nil
}

func (t *CloudflareTransport) String() string { return "cloudflare" }
