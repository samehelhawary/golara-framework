package notify

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/support/str"
	"github.com/samehelhawary/golara-framework/view"
)

// MailNotification is a notification sent on the mail channel (the
// source framework's toMail). ToMail returns a *MailMessage, or a
// mailable wrapped with MailableContent, which is sent as it is.
type MailNotification interface {
	ToMail(ctx context.Context, notifiable any) (MailContent, error)
}

// MailContent is what ToMail returns: a *MailMessage or a
// MailableContent.
type MailContent interface{ mailContent() }

// MailableContent sends a mailable instead of a MailMessage (the source
// framework's toMail returning a Mailable). The mailable addresses
// itself; the notifiable's mail route is not used.
type MailableContent struct{ Mailable mail.Mailable }

func (MailableContent) mailContent() {}

// Action is an action button (the source framework's
// Illuminate\Notifications\Action); a MailMessage line that is an Action
// sets the action.
type Action struct{ Text, URL string }

// The message levels (the source framework's success, error and the
// default info).
const (
	LevelInfo    = "info"
	LevelSuccess = "success"
	LevelError   = "error"
)

// SimpleMessage is the text of a notification: a greeting, lines before
// and after an action button and a salutation (the source framework's
// SimpleMessage). Build it with the chainable methods.
type SimpleMessage struct {
	Level        string
	Subject      string
	Greeting     string
	Salutation   string
	IntroLines   []string
	OutroLines   []string
	ActionText   string
	ActionURL    string
	MailerName   string
	htmlLines    map[string]bool
	actionWasSet bool
}

// MailMessage is a notification mail (the source framework's
// MailMessage): a SimpleMessage rendered with the notifications email
// Markdown view, or with its own view, plus the envelope.
type MailMessage struct {
	SimpleMessage
	view, text   mail.Template
	markdown     mail.Template
	viewData     map[string]any
	theme        string
	from         *mail.Address
	replyTo      []mail.Address
	cc, bcc      []mail.Address
	attachments  []mail.Attachment
	tags         []string
	metadata     [][2]string
	priority     int
	callbacks    []func(*mail.Message)
	conditionErr error
}

// NewMail returns an empty mail message.
func NewMail() *MailMessage {
	return &MailMessage{SimpleMessage: SimpleMessage{Level: LevelInfo}, viewData: map[string]any{}}
}

func (*MailMessage) mailContent() {}

// Success sets the level to success.
func (m *MailMessage) Success() *MailMessage { m.Level = LevelSuccess; return m }

// Error sets the level to error.
func (m *MailMessage) Error() *MailMessage { m.Level = LevelError; return m }

// SetLevel sets the level (the source framework's level()).
func (m *MailMessage) SetLevel(level string) *MailMessage { m.Level = level; return m }

// WithSubject sets the subject (the source framework's subject()).
func (m *MailMessage) WithSubject(subject string) *MailMessage { m.Subject = subject; return m }

// WithGreeting sets the greeting (the source framework's greeting()).
func (m *MailMessage) WithGreeting(greeting string) *MailMessage { m.Greeting = greeting; return m }

// WithSalutation sets the salutation (the source framework's
// salutation()).
func (m *MailMessage) WithSalutation(s string) *MailMessage { m.Salutation = s; return m }

// Line adds a line: before the action while none is set, after it once
// one is (the source framework's line and with). An Action sets the
// action; a katana.HTML line is kept as HTML; []string lines are joined
// with spaces.
func (m *MailMessage) Line(line any) *MailMessage {
	if a, ok := line.(Action); ok {
		return m.Action(a.Text, a.URL)
	}
	text, html := formatLine(line)
	if html {
		if m.htmlLines == nil {
			m.htmlLines = map[string]bool{}
		}
		m.htmlLines[text] = true
	}
	if !m.actionWasSet {
		m.IntroLines = append(m.IntroLines, text)
	} else {
		m.OutroLines = append(m.OutroLines, text)
	}
	return m
}

// LineIf adds line when cond holds.
func (m *MailMessage) LineIf(cond bool, line any) *MailMessage {
	if cond {
		return m.Line(line)
	}
	return m
}

// Lines adds each line.
func (m *MailMessage) Lines(lines ...any) *MailMessage {
	for _, l := range lines {
		m.Line(l)
	}
	return m
}

// LinesIf adds the lines when cond holds.
func (m *MailMessage) LinesIf(cond bool, lines ...any) *MailMessage {
	if cond {
		return m.Lines(lines...)
	}
	return m
}

var newlines = regexp.MustCompile(`\r\n|\r|\n`)

// formatLine joins a line's own lines with spaces, trimming each
// (formatLine).
func formatLine(line any) (string, bool) {
	switch v := line.(type) {
	case katana.HTML:
		return string(v), true
	case []string:
		parts := make([]string, len(v))
		for i, p := range v {
			parts[i] = strings.TrimSpace(p)
		}
		return strings.Join(parts, " "), false
	case string:
		parts := newlines.Split(v, -1)
		for i, p := range parts {
			parts[i] = strings.TrimSpace(p)
		}
		return strings.TrimSpace(strings.Join(parts, " ")), false
	case nil:
		return "", false
	}
	return fmt.Sprint(line), false
}

// Action sets the action button.
func (m *MailMessage) Action(text, url string) *MailMessage {
	m.ActionText, m.ActionURL, m.actionWasSet = text, url, true
	return m
}

// Mailer sets the mailer that sends the message.
func (m *MailMessage) Mailer(name string) *MailMessage { m.MailerName = name; return m }

// View sets the view of the message, instead of the Markdown email (the
// source framework's view()).
func (m *MailMessage) View(t mail.Template) *MailMessage { m.view = t; return m }

// Text sets the plain-text view (the source framework's text()).
func (m *MailMessage) Text(t mail.Template) *MailMessage { m.text = t; return m }

// Markdown sets the Markdown view (the source framework's markdown());
// the message's data is added to the view's map data.
func (m *MailMessage) Markdown(t mail.Template) *MailMessage { m.markdown = t; return m }

// Template sets the Markdown view by name (the source framework's
// template()).
func (m *MailMessage) Template(name string) *MailMessage {
	m.markdown = mail.View(name)
	return m
}

// With adds view data (the source framework's viewData).
func (m *MailMessage) With(key string, value any) *MailMessage { m.viewData[key] = value; return m }

// Theme sets the Markdown theme.
func (m *MailMessage) Theme(theme string) *MailMessage { m.theme = theme; return m }

// From sets the sender.
func (m *MailMessage) From(address string, name ...string) *MailMessage {
	a := mail.Addr(address, name...)
	m.from = &a
	return m
}

func (m *MailMessage) addresses(dst *[]mail.Address, recipients []any) *MailMessage {
	as, err := mail.Addresses(recipients...)
	if err != nil && m.conditionErr == nil {
		m.conditionErr = err
	}
	*dst = append(*dst, as...)
	return m
}

// ReplyTo adds reply-to addresses.
func (m *MailMessage) ReplyTo(recipients ...any) *MailMessage {
	return m.addresses(&m.replyTo, recipients)
}

// Cc adds copy recipients.
func (m *MailMessage) Cc(recipients ...any) *MailMessage { return m.addresses(&m.cc, recipients) }

// Bcc adds blind copy recipients.
func (m *MailMessage) Bcc(recipients ...any) *MailMessage { return m.addresses(&m.bcc, recipients) }

// Attach adds attachments (the source framework's attach, attachMany,
// attachFromStorage and attachData, through mail.Attachment values).
func (m *MailMessage) Attach(attachments ...mail.Attachment) *MailMessage {
	m.attachments = append(m.attachments, attachments...)
	return m
}

// AttachData attaches data under name.
func (m *MailMessage) AttachData(data []byte, name string, mime ...string) *MailMessage {
	a := mail.AttachmentFromBytes(data, name)
	if len(mime) > 0 {
		a = a.WithMime(mime[0])
	}
	return m.Attach(a)
}

// Tag adds a tag header.
func (m *MailMessage) Tag(tag string) *MailMessage { m.tags = append(m.tags, tag); return m }

// Metadata adds a metadata header.
func (m *MailMessage) Metadata(key, value string) *MailMessage {
	m.metadata = append(m.metadata, [2]string{key, value})
	return m
}

// Priority sets the priority (1 highest to 5 lowest).
func (m *MailMessage) Priority(level int) *MailMessage { m.priority = level; return m }

// Using adds a callback that receives the built message (the source
// framework's withSymfonyMessage).
func (m *MailMessage) Using(fn func(*mail.Message)) *MailMessage {
	m.callbacks = append(m.callbacks, fn)
	return m
}

// When calls fn with m when cond holds (Conditionable).
func (m *MailMessage) When(cond bool, fn func(*MailMessage)) *MailMessage {
	if cond {
		fn(m)
	}
	return m
}

// DisplayableActionURL is the action URL without a mailto: or tel:
// scheme.
func (s *SimpleMessage) DisplayableActionURL() string {
	return strings.NewReplacer("mailto:", "", "tel:", "").Replace(s.ActionURL)
}

// ToArray returns the message as the source framework's toArray.
func (s *SimpleMessage) ToArray() map[string]any {
	return map[string]any{
		"level":                s.Level,
		"subject":              s.Subject,
		"greeting":             s.Greeting,
		"salutation":           s.Salutation,
		"introLines":           append([]string{}, s.IntroLines...),
		"outroLines":           append([]string{}, s.OutroLines...),
		"actionText":           s.ActionText,
		"actionUrl":            s.ActionURL,
		"displayableActionUrl": s.DisplayableActionURL(),
	}
}

// Data is the view data: the message's ToArray and its With data (the
// source framework's data()). The lines are katana.HTML, escaped unless
// they were added as HTML.
func (m *MailMessage) Data() map[string]any {
	d := m.ToArray()
	d["introLines"] = m.htmlOf(m.IntroLines)
	d["outroLines"] = m.htmlOf(m.OutroLines)
	maps.Copy(d, m.viewData)
	return d
}

func (s *SimpleMessage) htmlOf(lines []string) []katana.HTML {
	out := make([]katana.HTML, len(lines))
	for i, l := range lines {
		if s.htmlLines[l] {
			out[i] = katana.HTML(l)
		} else {
			out[i] = katana.HTML(katana.EscapeString(l))
		}
	}
	return out
}

// EmailView is the name of the framework's notifications email and
// EmailOverride the name of an application's replacement for it.
const (
	EmailView     = "notifications::email"
	EmailOverride = "vendor.notifications.email"
)

// markdownTemplate is the Markdown view with the message's data.
func (m *MailMessage) markdownTemplate() mail.Template {
	data := m.Data()
	if !m.markdown.IsZero() {
		if extra, ok := m.markdown.Data().(map[string]any); ok {
			maps.Copy(data, extra)
		}
		return mail.View(m.markdown.Name(), data)
	}
	name := EmailView
	if view.Exists(EmailOverride) {
		name = EmailOverride
	}
	return mail.View(name, data)
}

// Build returns the mail that sends the message to recipients, with the
// notification's extra view data (the source framework's MailChannel
// buildView and buildMessage).
func (m *MailMessage) Build(recipients []mail.Address, extra map[string]any, defaultSubject string) *mail.Mail {
	out := mail.New().To(recipients)
	subject := m.Subject
	if subject == "" {
		subject = defaultSubject
	}
	out.Subject(subject)
	if !m.view.IsZero() || !m.text.IsZero() {
		// A view or a text view replaces the Markdown (buildView): a text
		// view alone sends a plain-text message.
		if !m.view.IsZero() {
			out.View(withData(m.view, m.Data()))
		}
		if !m.text.IsZero() {
			out.Text(withData(m.text, m.Data()))
		}
	} else {
		out.Markdown(m.markdownTemplate())
		if m.theme != "" {
			out.Theme(m.theme)
		}
	}
	for k, v := range extra {
		out.With(k, v)
	}
	if m.from != nil {
		out.From(m.from.Address, m.from.Name)
	}
	if len(m.replyTo) > 0 {
		out.ReplyTo(m.replyTo)
	}
	if len(m.cc) > 0 {
		out.Cc(m.cc)
	}
	if len(m.bcc) > 0 {
		out.Bcc(m.bcc)
	}
	if len(m.attachments) > 0 {
		out.Attach(m.attachments...)
	}
	if m.priority != 0 {
		out.Priority(m.priority)
	}
	for _, t := range m.tags {
		out.Tag(t)
	}
	for _, kv := range m.metadata {
		out.Metadata(kv[0], kv[1])
	}
	for _, fn := range m.callbacks {
		out.Using(fn)
	}
	if m.MailerName != "" {
		out.Mailer(m.MailerName)
	}
	return out
}

// withData returns t with the message data merged into its map data.
func withData(t mail.Template, data map[string]any) mail.Template {
	if t.Name() == "" {
		return t
	}
	merged := maps.Clone(data)
	if extra, ok := t.Data().(map[string]any); ok {
		maps.Copy(merged, extra)
	}
	return mail.View(t.Name(), merged)
}

// Render renders the message's HTML with md (the source framework's
// MailMessage::render, for previews).
func (m *MailMessage) Render(ctx context.Context, md *mail.Markdown) (string, error) {
	html, _, err := m.Build(nil, nil, "").RenderBodies(ctx, md)
	return html, err
}

// MailChannel sends notifications as mail (the source framework's
// MailChannel).
type MailChannel struct {
	// Mail returns the mail manager.
	Mail func() *mail.Manager
}

// DefaultMailRouter is a notification that gives the mail route of
// notifiables that have none, such as the auth notices, which mail the
// user's reset or verification address.
type DefaultMailRouter interface {
	DefaultMailRoute(notifiable any) any
}

// Send renders and sends the notification's mail.
func (c *MailChannel) Send(ctx context.Context, d Delivery) (any, error) {
	n, ok := d.Notification.(MailNotification)
	if !ok {
		return nil, fmt.Errorf("%w: %s has no ToMail", ErrMissingMethod, TypeName(d.Notification))
	}
	content, err := n.ToMail(ctx, d.Notifiable)
	if err != nil {
		return nil, err
	}
	mm := c.Mail()
	if mm == nil {
		return nil, mail.ErrNoManager
	}
	if mb, ok := content.(MailableContent); ok {
		return mm.SendNow(ctx, mb.Mailable)
	}
	msg, ok := content.(*MailMessage)
	if !ok || msg == nil {
		return nil, nil
	}
	if msg.conditionErr != nil {
		return nil, msg.conditionErr
	}
	route := d.Route(ctx)
	if route == nil {
		if r, ok := d.Notification.(DefaultMailRouter); ok {
			route = r.DefaultMailRoute(d.Notifiable)
		} else if rc, ok := d.Notifiable.(mail.Recipient); ok {
			route = rc
		}
	}
	recipients, err := mailRecipients(route)
	if err != nil {
		return nil, err
	}
	if len(recipients) == 0 {
		return nil, nil
	}
	extra := map[string]any{
		"__laravel_notification_id":     d.ID,
		"__laravel_notification":        TypeName(d.Notification),
		"__laravel_notification_queued": d.Queued,
	}
	built := msg.Build(recipients, extra, str.Title(str.Snake(baseName(d.Notification), " ")))
	if d.Locale != "" {
		built.Locale(d.Locale)
	}
	mailer, err := mm.Mailer(msg.MailerName)
	if err != nil {
		return nil, err
	}
	return mailer.SendNow(ctx, built)
}

// mailRecipients converts a mail route (getRecipients): an address, a
// recipient, a slice of them, or a map of address to name.
func mailRecipients(route any) ([]mail.Address, error) {
	switch r := route.(type) {
	case nil:
		return nil, nil
	case map[string]string:
		out := make([]mail.Address, 0, len(r))
		for _, k := range sortedKeys(r) {
			out = append(out, mail.Addr(k, r[k]))
		}
		return out, nil
	case map[string]any:
		if a, ok := r["address"].(string); ok {
			name, _ := r["name"].(string)
			return []mail.Address{mail.Addr(a, name)}, nil
		}
		out := make([]mail.Address, 0, len(r))
		for _, k := range sortedKeys(r) {
			name, _ := r[k].(string)
			out = append(out, mail.Addr(k, name))
		}
		return out, nil
	case []any:
		var out []mail.Address
		for _, v := range r {
			as, err := mailRecipients(v)
			if err != nil {
				return nil, err
			}
			out = append(out, as...)
		}
		return out, nil
	}
	return mail.Addresses(route)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
