package mail

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/view"
)

// Mailable is a mail message type (the source framework's Mailable with
// its envelope() and content() methods). The optional interfaces
// HasAttachments, HasHeaders, Themed, Localized, UsesMailer,
// ShouldQueue and queue.Configurable add the rest.
type Mailable interface {
	Envelope() Envelope
	Content() Content
}

// Optional capabilities of a Mailable.
type (
	// HasAttachments lists the mailable's attachments (attachments()).
	HasAttachments interface{ Attachments() []Attachment }
	// HasHeaders gives the mailable's extra headers (headers()).
	HasHeaders interface{ Headers() Headers }
	// Themed names the Markdown theme of the mailable ($theme).
	Themed interface{ Theme() string }
	// Localized gives the locale the mailable renders in ($locale).
	Localized interface{ Locale() string }
	// UsesMailer names the mailer that sends the mailable ($mailer).
	UsesMailer interface{ MailerName() string }
	// ShouldQueue marks a mailable that is queued when sent (the source
	// framework's ShouldQueue contract). It must be registered with
	// Register so the worker can decode it.
	ShouldQueue interface{ ShouldQueue() }
)

// Envelope is a mailable's sender, recipients, subject, tags and
// metadata (Illuminate\Mail\Mailables\Envelope).
type Envelope struct {
	From     *Address
	To       []Address
	Cc       []Address
	Bcc      []Address
	ReplyTo  []Address
	Subject  string
	Tags     []string
	Metadata map[string]string
	// Using are called with the message before it is sent.
	Using []func(*Message)
}

// Content is a mailable's body: a view, a text view, a Markdown view or
// an HTML string, with extra view data
// (Illuminate\Mail\Mailables\Content).
type Content struct {
	View       Template
	Text       Template
	Markdown   Template
	HTMLString string
	// With is view data merged into map data (or used as the data of a
	// view given none).
	With map[string]any
}

// Headers are a mailable's Message-ID, References and extra text
// headers (Illuminate\Mail\Mailables\Headers).
type Headers struct {
	MessageID  string
	References []string
	Text       map[string]string
}

// referencesString formats References as the source framework does.
func (h Headers) referencesString() string {
	refs := make([]string, len(h.References))
	for i, r := range h.References {
		refs[i] = "<" + strings.Trim(r, "<>") + ">"
	}
	return strings.Join(refs, " ")
}

// Template is a view of mail content: a registered view by name with
// its data (View), or a generated view function with its typed data
// (Func).
type Template struct {
	name   string
	data   any
	render func(w *katana.Writer, with map[string]any) error
}

// View is the registered view name rendered with data (a struct of the
// view's data type, a map of its props, or nothing).
func View(name string, data ...any) Template {
	var d any
	if len(data) > 0 {
		d = data[0]
	}
	return Template{name: name, data: d, render: func(w *katana.Writer, with map[string]any) error {
		return view.Include(w, name, mergeData(d, with))
	}}
}

// Func is a generated view function rendered with data.
func Func[D any](fn func(*katana.Writer, D) error, data D) Template {
	return Template{data: data, render: func(w *katana.Writer, _ map[string]any) error { return fn(w, data) }}
}

// IsZero reports whether t is unset.
func (t Template) IsZero() bool { return t.render == nil }

// Name is the view name of a View template ("" for Func).
func (t Template) Name() string { return t.name }

// Data is the template's data.
func (t Template) Data() any { return t.data }

func mergeData(d any, with map[string]any) any {
	if len(with) == 0 {
		return d
	}
	switch x := d.(type) {
	case nil:
		return with
	case map[string]any:
		m := maps.Clone(x)
		maps.Copy(m, with)
		return m
	}
	return d
}

// Mail is a mailable built with methods (the source framework's
// build()-style Mailable), and the prepared form of every mailable: the
// mailer turns a Mailable into a *Mail before sending it.
type Mail struct {
	source      Mailable
	from        []Address
	to, cc, bcc []Address
	replyTo     []Address
	subject     string
	view        Template
	text        Template
	markdown    Template
	html        string
	hasHTML     bool
	with        map[string]any
	attachments []Attachment
	tags        []string
	metadata    []Metadata
	priority    int
	locale      string
	theme       string
	mailer      string
	callbacks   []func(*Message)
	err         error
}

// New returns an empty mailable to build with methods.
func New() *Mail { return &Mail{} }

func (m *Mail) addresses(dst *[]Address, recipients []any) *Mail {
	as, err := Addresses(recipients...)
	if err != nil && m.err == nil {
		m.err = err
	}
	*dst = append(*dst, as...)
	return m
}

// From sets the sender.
func (m *Mail) From(address string, name ...string) *Mail {
	m.from = append(m.from, Addr(address, name...))
	return m
}

// To adds recipients (see Addresses for the accepted values).
func (m *Mail) To(recipients ...any) *Mail { return m.addresses(&m.to, recipients) }

// Cc adds carbon-copy recipients.
func (m *Mail) Cc(recipients ...any) *Mail { return m.addresses(&m.cc, recipients) }

// Bcc adds blind carbon-copy recipients.
func (m *Mail) Bcc(recipients ...any) *Mail { return m.addresses(&m.bcc, recipients) }

// ReplyTo adds reply-to addresses.
func (m *Mail) ReplyTo(recipients ...any) *Mail { return m.addresses(&m.replyTo, recipients) }

// Subject sets the subject.
func (m *Mail) Subject(subject string) *Mail {
	m.subject = subject
	return m
}

// View sets the HTML view.
func (m *Mail) View(t Template) *Mail {
	m.view = t
	return m
}

// Text sets the plain-text view.
func (m *Mail) Text(t Template) *Mail {
	m.text = t
	return m
}

// Markdown sets the Markdown view, rendered to HTML and text.
func (m *Mail) Markdown(t Template) *Mail {
	m.markdown = t
	return m
}

// HTML sets the HTML body.
func (m *Mail) HTML(html string) *Mail {
	m.html, m.hasHTML = html, true
	return m
}

// With adds view data.
func (m *Mail) With(key string, value any) *Mail {
	if m.with == nil {
		m.with = map[string]any{}
	}
	m.with[key] = value
	return m
}

// Attach adds attachments.
func (m *Mail) Attach(attachments ...Attachment) *Mail {
	m.attachments = append(m.attachments, attachments...)
	return m
}

// AttachPath attaches the file at path, optionally named.
func (m *Mail) AttachPath(path string, name ...string) *Mail {
	a := AttachmentFromPath(path)
	if len(name) > 0 {
		a = a.As(name[0])
	}
	return m.Attach(a)
}

// AttachData attaches data as a file named name.
func (m *Mail) AttachData(data []byte, name string, mime ...string) *Mail {
	a := AttachmentFromBytes(data, name)
	if len(mime) > 0 {
		a = a.WithMime(mime[0])
	}
	return m.Attach(a)
}

// AttachFromStorage attaches the file at path on the default disk.
func (m *Mail) AttachFromStorage(path string, name ...string) *Mail {
	return m.AttachFromStorageDisk("", path, name...)
}

// AttachFromStorageDisk attaches the file at path on disk.
func (m *Mail) AttachFromStorageDisk(disk, path string, name ...string) *Mail {
	a := AttachmentFromStorageDisk(disk, path)
	if len(name) > 0 {
		a = a.As(name[0])
	}
	return m.Attach(a)
}

// Tag adds a tag.
func (m *Mail) Tag(tag string) *Mail {
	m.tags = append(m.tags, tag)
	return m
}

// Metadata adds metadata.
func (m *Mail) Metadata(key, value string) *Mail {
	m.metadata = append(m.metadata, Metadata{Key: key, Value: value})
	return m
}

// Priority sets the X-Priority level (1 highest to 5 lowest).
func (m *Mail) Priority(level int) *Mail {
	m.priority = level
	return m
}

// Locale sets the locale the mail renders in.
func (m *Mail) Locale(locale string) *Mail {
	m.locale = locale
	return m
}

// Theme sets the Markdown theme.
func (m *Mail) Theme(theme string) *Mail {
	m.theme = theme
	return m
}

// Mailer names the mailer that sends the mail.
func (m *Mail) Mailer(name string) *Mail {
	m.mailer = name
	return m
}

// Using adds a callback run with the message before it is sent (the
// source framework's withSymfonyMessage).
func (m *Mail) Using(fn func(*Message)) *Mail {
	m.callbacks = append(m.callbacks, fn)
	return m
}

// Envelope implements Mailable.
func (m *Mail) Envelope() Envelope {
	e := Envelope{To: m.to, Cc: m.cc, Bcc: m.bcc, ReplyTo: m.replyTo, Subject: m.subject, Tags: m.tags, Using: m.callbacks}
	if len(m.from) > 0 {
		f := m.from[0]
		e.From = &f
	}
	if len(m.metadata) > 0 {
		e.Metadata = map[string]string{}
		for _, md := range m.metadata {
			e.Metadata[md.Key] = md.Value
		}
	}
	return e
}

// Content implements Mailable.
func (m *Mail) Content() Content {
	c := Content{View: m.view, Text: m.text, Markdown: m.markdown, With: m.with}
	if m.hasHTML {
		c.HTMLString = m.html
	}
	return c
}

// Attachments implements HasAttachments.
func (m *Mail) Attachments() []Attachment { return m.attachments }

// Source returns the mailable m was prepared from (m itself for a
// mailable built with New).
func (m *Mail) Source() Mailable {
	if m.source != nil {
		return m.source
	}
	return m
}

// Prepare turns a mailable into its prepared *Mail: its envelope,
// content, attachments, headers, theme, locale and mailer (the source
// framework's prepareMailableForDelivery). A *Mail is copied.
func Prepare(mb Mailable) *Mail {
	if m, ok := mb.(*Mail); ok {
		c := m.clone()
		if c.source == nil {
			c.source = m
		}
		return c
	}
	m := &Mail{source: mb}
	if h, ok := mb.(HasHeaders); ok {
		hs := h.Headers()
		m.callbacks = append(m.callbacks, func(msg *Message) {
			if hs.MessageID != "" {
				msg.MessageID = strings.Trim(hs.MessageID, "<>")
			}
			if len(hs.References) > 0 {
				msg.AddHeader("References", hs.referencesString())
			}
			for _, k := range slices.Sorted(maps.Keys(hs.Text)) {
				msg.AddHeader(k, hs.Text[k])
			}
		})
	}
	e := mb.Envelope()
	if e.From != nil {
		m.from = append(m.from, *e.From)
	}
	m.to = append(m.to, e.To...)
	m.cc = append(m.cc, e.Cc...)
	m.bcc = append(m.bcc, e.Bcc...)
	m.replyTo = append(m.replyTo, e.ReplyTo...)
	m.subject = e.Subject
	m.tags = append(m.tags, e.Tags...)
	for _, k := range slices.Sorted(maps.Keys(e.Metadata)) {
		m.metadata = append(m.metadata, Metadata{Key: k, Value: e.Metadata[k]})
	}
	m.callbacks = append(m.callbacks, e.Using...)
	c := mb.Content()
	m.view, m.text, m.markdown, m.with = c.View, c.Text, c.Markdown, maps.Clone(c.With)
	if c.HTMLString != "" {
		m.html, m.hasHTML = c.HTMLString, true
	}
	if a, ok := mb.(HasAttachments); ok {
		m.attachments = append(m.attachments, a.Attachments()...)
	}
	if t, ok := mb.(Themed); ok {
		m.theme = t.Theme()
	}
	if l, ok := mb.(Localized); ok {
		m.locale = l.Locale()
	}
	if u, ok := mb.(UsesMailer); ok {
		m.mailer = u.MailerName()
	}
	return m
}

func (m *Mail) clone() *Mail {
	c := *m
	c.from = slices.Clone(m.from)
	c.to = slices.Clone(m.to)
	c.cc = slices.Clone(m.cc)
	c.bcc = slices.Clone(m.bcc)
	c.replyTo = slices.Clone(m.replyTo)
	c.with = maps.Clone(m.with)
	c.attachments = slices.Clone(m.attachments)
	c.tags = slices.Clone(m.tags)
	c.metadata = slices.Clone(m.metadata)
	c.callbacks = slices.Clone(m.callbacks)
	return &c
}

// HasFrom reports whether the mail is from address (and name, when
// given).
func (m *Mail) HasFrom(address string, name ...string) bool {
	return hasAddress(m.from, address, name...)
}

// HasTo reports whether address (and name, when given) is a recipient.
func (m *Mail) HasTo(address string, name ...string) bool { return hasAddress(m.to, address, name...) }

// HasCc reports whether address is a carbon-copy recipient.
func (m *Mail) HasCc(address string, name ...string) bool { return hasAddress(m.cc, address, name...) }

// HasBcc reports whether address is a blind carbon-copy recipient.
func (m *Mail) HasBcc(address string, name ...string) bool {
	return hasAddress(m.bcc, address, name...)
}

// HasReplyTo reports whether address is a reply-to address.
func (m *Mail) HasReplyTo(address string, name ...string) bool {
	return hasAddress(m.replyTo, address, name...)
}

// HasSubject reports whether the subject is subject.
func (m *Mail) HasSubject(subject string) bool { return m.subject == subject }

// HasTag reports whether the mail has the tag.
func (m *Mail) HasTag(tag string) bool { return slices.Contains(m.tags, tag) }

// HasMetadata reports whether the mail has the metadata key with value.
func (m *Mail) HasMetadata(key, value string) bool {
	return slices.Contains(m.metadata, Metadata{Key: key, Value: value})
}

// HasAttachment reports whether the mail attaches a file equivalent to a
// (same path or disk and path, or same data; and the name and MIME type
// a sets).
func (m *Mail) HasAttachment(a Attachment) bool {
	for _, x := range m.attachments {
		if x.equivalent(a) {
			return true
		}
	}
	return false
}

// HasAttachedData reports whether the mail attaches data named name.
func (m *Mail) HasAttachedData(data []byte, name string) bool {
	return m.HasAttachment(AttachmentFromBytes(data, name))
}

// Recipients are the To addresses.
func (m *Mail) Recipients() []Address { return slices.Clone(m.to) }

// GetSubject returns the subject.
func (m *Mail) GetSubject() string { return m.subject }

// GetLocale returns the locale the mail renders in.
func (m *Mail) GetLocale() string { return m.locale }

// MailerName returns the mailer the mail names ("" for the default).
func (m *Mail) MailerName() string { return m.mailer }

// Err returns the error of an invalid recipient given to a method.
func (m *Mail) Err() error { return m.err }

// defaultSubject is the source framework's subject for a mailable
// without one: its type name in title case words ("OrderShipped" →
// "Order Shipped").
func defaultSubject(mb Mailable) string {
	name := fmt.Sprintf("%T", mb)
	name = name[strings.LastIndexAny(name, ".*")+1:]
	var b strings.Builder
	for i, r := range name {
		if i > 0 && unicode.IsUpper(r) {
			b.WriteByte(' ')
		}
		if i == 0 {
			r = unicode.ToUpper(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// build fills msg from the prepared mail (buildFrom, buildRecipients,
// buildSubject, buildTags, buildMetadata, runCallbacks,
// buildAttachments).
func (m *Mail) build(ctx context.Context, msg *Message, disks func(string) (StorageDisk, error)) error {
	if m.err != nil {
		return m.err
	}
	if len(m.from) > 0 {
		msg.From = slices.Clone(m.from)
	}
	msg.To = append(msg.To, m.to...)
	msg.Cc = append(msg.Cc, m.cc...)
	msg.Bcc = append(msg.Bcc, m.bcc...)
	msg.ReplyTo = append(msg.ReplyTo, m.replyTo...)
	msg.Subject = m.subject
	if msg.Subject == "" {
		msg.Subject = defaultSubject(m.Source())
	}
	if m.priority != 0 {
		msg.Priority = m.priority
	}
	msg.Tags = append(msg.Tags, m.tags...)
	msg.Metadata = append(msg.Metadata, m.metadata...)
	for _, fn := range m.callbacks {
		fn(msg)
	}
	for _, a := range m.attachments {
		p, err := a.resolve(ctx, disks)
		if err != nil {
			return err
		}
		msg.Attachments = append(msg.Attachments, p)
	}
	return nil
}
