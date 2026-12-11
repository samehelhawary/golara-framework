package mail

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	gomail "github.com/wneessen/go-mail"
)

// Message is an e-mail being built and sent: what a mailable's callbacks
// (Envelope.Using) and the transports see, the source framework's
// Illuminate\Mail\Message over a Symfony Email. Its address fields are
// set directly; Bcc addresses receive the message but are left out of
// its headers.
type Message struct {
	From    []Address
	Sender  *Address
	To      []Address
	Cc      []Address
	Bcc     []Address
	ReplyTo []Address
	// ReturnPath is the envelope sender (the bounce address).
	ReturnPath string
	Subject    string
	// Priority is the X-Priority level, 1 (highest) to 5 (lowest); 0 sets
	// none.
	Priority int
	HTML     string
	Text     string
	// Attachments are the attached and embedded (Inline) parts.
	Attachments []*Part
	// Headers are extra headers, in order.
	Headers []Header
	// Tags and Metadata are the message's tags and metadata, which
	// provider transports send their own way and SMTP as X-Tag and
	// X-Metadata-<key> headers (as the source framework's Symfony headers
	// do).
	Tags     []string
	Metadata []Metadata
	// MessageID is the Message-ID without angle brackets; Send sets one
	// when it is empty.
	MessageID string
	// Date is the Date header; Send sets it when it is zero.
	Date time.Time
}

// Header is a message header.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Metadata is a key and value of message metadata.
type Metadata struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Part is an attached or embedded file of a message.
type Part struct {
	Filename    string
	ContentType string
	Data        []byte
	// Inline parts are embedded and referred to as cid:ContentID.
	Inline    bool
	ContentID string
}

// NewMessage returns an empty message.
func NewMessage() *Message { return &Message{} }

// Clone returns a copy of m that shares no slices with it.
func (m *Message) Clone() *Message {
	c := *m
	if m.Sender != nil {
		s := *m.Sender
		c.Sender = &s
	}
	c.From = slices.Clone(m.From)
	c.To = slices.Clone(m.To)
	c.Cc = slices.Clone(m.Cc)
	c.Bcc = slices.Clone(m.Bcc)
	c.ReplyTo = slices.Clone(m.ReplyTo)
	c.Attachments = slices.Clone(m.Attachments)
	c.Headers = slices.Clone(m.Headers)
	c.Tags = slices.Clone(m.Tags)
	c.Metadata = slices.Clone(m.Metadata)
	return &c
}

// AddHeader appends a header.
func (m *Message) AddHeader(name, value string) *Message {
	m.Headers = append(m.Headers, Header{Name: name, Value: value})
	return m
}

// Header returns the value of the first header named name (compared
// case-insensitively).
func (m *Message) Header(name string) (string, bool) {
	for _, h := range m.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value, true
		}
	}
	return "", false
}

// RemoveHeader removes every header named name.
func (m *Message) RemoveHeader(name string) {
	m.Headers = slices.DeleteFunc(m.Headers, func(h Header) bool { return strings.EqualFold(h.Name, name) })
}

// AddTag adds a tag.
func (m *Message) AddTag(tag string) *Message {
	m.Tags = append(m.Tags, tag)
	return m
}

// AddMetadata adds a metadata key and value.
func (m *Message) AddMetadata(key, value string) *Message {
	m.Metadata = append(m.Metadata, Metadata{Key: key, Value: value})
	return m
}

// Attach attaches the file at path; name (default the file's base name)
// and mime type (default guessed from the name) are optional.
func (m *Message) Attach(path string, name, contentType string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("mail: attach: %w", err)
	}
	if name == "" {
		name = filepath.Base(path)
	}
	m.AttachData(data, name, contentType)
	return nil
}

// AttachData attaches data as a file named name.
func (m *Message) AttachData(data []byte, name, contentType string) *Message {
	m.Attachments = append(m.Attachments, &Part{Filename: name, ContentType: guessType(name, contentType, data), Data: data})
	return m
}

// Embed embeds the file at path and returns its reference for an img
// src ("cid:…").
func (m *Message) Embed(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("mail: embed: %w", err)
	}
	return m.EmbedData(data, filepath.Base(path), ""), nil
}

// EmbedData embeds data as a file named name and returns its reference
// for an img src ("cid:…"). Embedding the same name twice returns the
// first part's reference.
func (m *Message) EmbedData(data []byte, name, contentType string) string {
	for _, p := range m.Attachments {
		if p.Inline && p.Filename == name {
			return "cid:" + p.ContentID
		}
	}
	p := &Part{Filename: name, ContentType: guessType(name, contentType, data), Data: data, Inline: true, ContentID: randomHex(16) + "@golara"}
	m.Attachments = append(m.Attachments, p)
	return "cid:" + p.ContentID
}

func guessType(name, contentType string, data []byte) string {
	if contentType != "" {
		return contentType
	}
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); t != "" {
		return t
	}
	if len(data) > 0 {
		return httpDetect(data)
	}
	return "application/octet-stream"
}

// Envelope returns the SMTP envelope: the sender (ReturnPath, else
// Sender, else the first From address) and every To, Cc and Bcc
// recipient, as Symfony's Envelope::create does.
func (m *Message) Envelope() (sender Address, recipients []Address, err error) {
	switch {
	case m.ReturnPath != "":
		sender = Address{Address: m.ReturnPath}
	case m.Sender != nil:
		sender = *m.Sender
	case len(m.From) > 0:
		sender = m.From[0]
	default:
		return Address{}, nil, ErrNoSender
	}
	recipients = append(append(append(recipients, m.To...), m.Cc...), m.Bcc...)
	if len(recipients) == 0 {
		return Address{}, nil, ErrNoRecipients
	}
	return Address{Address: sender.Address}, recipients, nil
}

// ErrNoSender and ErrNoRecipients are returned for a message that
// cannot be sent.
var (
	ErrNoSender     = errors.New("mail: the message has no sender (set a from address, such as mail.from)")
	ErrNoRecipients = errors.New("mail: the message has no recipients")
)

// prepare sets the Message-ID and Date when they are unset.
func (m *Message) prepare() {
	if m.MessageID == "" {
		domain := "golara.local"
		if len(m.From) > 0 {
			if _, d, ok := strings.Cut(m.From[0].Address, "@"); ok && d != "" {
				domain = d
			}
		}
		m.MessageID = randomHex(16) + "@" + domain
	}
	if m.Date.IsZero() {
		m.Date = time.Now()
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var priorities = map[int]string{1: "1 (Highest)", 2: "2 (High)", 3: "3 (Normal)", 4: "4 (Low)", 5: "5 (Lowest)"}

// Msg builds the go-mail message of m (MIME encoding and the headers).
func (m *Message) Msg() (*gomail.Msg, error) {
	m.prepare()
	msg := gomail.NewMsg(gomail.WithNoDefaultUserAgent())
	set := func(h gomail.AddrHeader, list []Address) error {
		if len(list) == 0 {
			return nil
		}
		vals := make([]string, len(list))
		for i, a := range list {
			vals[i] = a.String()
		}
		if err := msg.SetAddrHeader(h, vals...); err != nil {
			return fmt.Errorf("mail: %s: %w", h, err)
		}
		return nil
	}
	for _, x := range []struct {
		h    gomail.AddrHeader
		list []Address
	}{{gomail.HeaderFrom, m.From}, {gomail.HeaderTo, m.To}, {gomail.HeaderCc, m.Cc}, {gomail.HeaderBcc, m.Bcc}, {gomail.HeaderReplyTo, m.ReplyTo}} {
		if err := set(x.h, x.list); err != nil {
			return nil, err
		}
	}
	if sender, _, err := m.Envelope(); err == nil {
		if err := msg.EnvelopeFrom(sender.Address); err != nil {
			return nil, fmt.Errorf("mail: envelope sender: %w", err)
		}
	}
	if m.Sender != nil {
		msg.SetGenHeader("Sender", m.Sender.String())
	}
	if m.ReturnPath != "" {
		msg.SetGenHeader("Return-Path", "<"+m.ReturnPath+">")
	}
	msg.Subject(m.Subject)
	msg.SetMessageIDWithValue(m.MessageID)
	msg.SetDateWithValue(m.Date)
	if p, ok := priorities[m.Priority]; ok {
		msg.SetGenHeader("X-Priority", p)
	}
	for _, t := range m.Tags {
		msg.SetGenHeader("X-Tag", appendHeader(msg, "X-Tag", t)...)
	}
	for _, md := range m.Metadata {
		msg.SetGenHeader(gomail.Header("X-Metadata-"+md.Key), md.Value)
	}
	for _, h := range m.Headers {
		msg.SetGenHeader(gomail.Header(h.Name), appendHeader(msg, h.Name, h.Value)...)
	}
	switch {
	case m.Text != "" && m.HTML != "":
		msg.SetBodyString(gomail.TypeTextPlain, m.Text)
		msg.AddAlternativeString(gomail.TypeTextHTML, m.HTML)
	case m.HTML != "":
		msg.SetBodyString(gomail.TypeTextHTML, m.HTML)
	default:
		msg.SetBodyString(gomail.TypeTextPlain, m.Text)
	}
	for _, p := range m.Attachments {
		opts := []gomail.FileOption{gomail.WithFileContentType(gomail.ContentType(p.ContentType))}
		var err error
		if p.Inline {
			opts = append(opts, gomail.WithFileContentID("<"+p.ContentID+">"))
			err = msg.EmbedReader(p.Filename, bytes.NewReader(p.Data), opts...)
		} else {
			err = msg.AttachReader(p.Filename, bytes.NewReader(p.Data), opts...)
		}
		if err != nil {
			return nil, fmt.Errorf("mail: attachment %s: %w", p.Filename, err)
		}
	}
	return msg, nil
}

// TextHeaders are the headers an API transport passes on besides the
// addresses, subject and bodies: X-Priority and the custom headers (not
// the tags and metadata, which API transports map to their own fields).
func (m *Message) TextHeaders() []Header {
	var out []Header
	if p, ok := priorities[m.Priority]; ok {
		out = append(out, Header{Name: "X-Priority", Value: p})
	}
	return append(out, m.Headers...)
}

// appendHeader returns the values of header name with value added, so a
// header given twice keeps both values.
func appendHeader(msg *gomail.Msg, name, value string) []string {
	return append(slices.Clone(msg.GetGenHeader(gomail.Header(name))), value)
}

// WriteTo writes m in MIME format.
func (m *Message) WriteTo(w io.Writer) (int64, error) {
	msg, err := m.Msg()
	if err != nil {
		return 0, err
	}
	return msg.WriteTo(w)
}

// Bytes returns m in MIME format (Symfony's Email::toString).
func (m *Message) Bytes() ([]byte, error) {
	var buf bytes.Buffer
	if _, err := m.WriteTo(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
