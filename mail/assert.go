package mail

import (
	"context"
	"html"
	"strings"
)

// Assertion checks a mailable's rendered content and its envelope in a
// test (the source framework's Mailable assert* methods):
//
//	mail.Assert(t, OrderShipped{…}).SeeInHTML("Order #1").HasTo("a@b.c")
type Assertion struct {
	t          TB
	mail       *Mail
	html, text string
	err        error
}

// Assert renders mb for assertions with the default manager's Markdown
// renderer (or md).
func Assert(t TB, mb Mailable, md ...*Markdown) *Assertion {
	t.Helper()
	var r *Markdown
	switch {
	case len(md) > 0:
		r = md[0]
	case Default() != nil:
		r = Default().Markdown()
	}
	p := Prepare(mb)
	h, tx, err := p.RenderBodies(context.Background(), r)
	if err != nil {
		t.Errorf("mail: rendering %s: %v", typeName(mb), err)
	}
	return &Assertion{t: t, mail: p, html: h, text: tx, err: err}
}

// HTML and Text are the rendered bodies.
func (a *Assertion) HTML() string { return a.html }

// Text is the rendered plain-text body.
func (a *Assertion) Text() string { return a.text }

// Mail is the prepared mailable.
func (a *Assertion) Mail() *Mail { return a.mail }

func escaped(s string, escape []bool) string {
	if len(escape) > 0 && !escape[0] {
		return s
	}
	return html.EscapeString(s)
}

func (a *Assertion) check(ok bool, format string, args ...any) *Assertion {
	a.t.Helper()
	if !ok {
		a.t.Errorf("mail: "+format, args...)
	}
	return a
}

// SeeInHTML asserts the HTML contains s (HTML-escaped unless escape is
// false).
func (a *Assertion) SeeInHTML(s string, escape ...bool) *Assertion {
	a.t.Helper()
	return a.check(strings.Contains(a.html, escaped(s, escape)), "did not see expected text [%s] within email body", s)
}

// DontSeeInHTML asserts the HTML does not contain s.
func (a *Assertion) DontSeeInHTML(s string, escape ...bool) *Assertion {
	a.t.Helper()
	return a.check(!strings.Contains(a.html, escaped(s, escape)), "saw unexpected text [%s] within email body", s)
}

// SeeInOrderInHTML asserts the HTML contains the strings in order.
func (a *Assertion) SeeInOrderInHTML(strs []string, escape ...bool) *Assertion {
	a.t.Helper()
	es := make([]string, len(strs))
	for i, s := range strs {
		es[i] = escaped(s, escape)
	}
	return a.check(inOrder(a.html, es), "did not see expected text %q in order within email body", strs)
}

// SeeInText asserts the text body contains s.
func (a *Assertion) SeeInText(s string) *Assertion {
	a.t.Helper()
	return a.check(strings.Contains(a.text, s), "did not see expected text [%s] within text email body", s)
}

// DontSeeInText asserts the text body does not contain s.
func (a *Assertion) DontSeeInText(s string) *Assertion {
	a.t.Helper()
	return a.check(!strings.Contains(a.text, s), "saw unexpected text [%s] within text email body", s)
}

// SeeInOrderInText asserts the text body contains the strings in order.
func (a *Assertion) SeeInOrderInText(strs []string) *Assertion {
	a.t.Helper()
	return a.check(inOrder(a.text, strs), "did not see expected text %q in order within text email body", strs)
}

func inOrder(s string, parts []string) bool {
	for _, p := range parts {
		i := strings.Index(s, p)
		if i < 0 {
			return false
		}
		s = s[i+len(p):]
	}
	return true
}

// HasFrom asserts the sender.
func (a *Assertion) HasFrom(address string, name ...string) *Assertion {
	a.t.Helper()
	return a.check(a.mail.HasFrom(address, name...), "did not see expected sender [%s]", address)
}

// HasTo asserts a recipient.
func (a *Assertion) HasTo(address string, name ...string) *Assertion {
	a.t.Helper()
	return a.check(a.mail.HasTo(address, name...), "did not see expected recipient [%s]", address)
}

// HasCc asserts a carbon-copy recipient.
func (a *Assertion) HasCc(address string, name ...string) *Assertion {
	a.t.Helper()
	return a.check(a.mail.HasCc(address, name...), "did not see expected cc recipient [%s]", address)
}

// HasBcc asserts a blind carbon-copy recipient.
func (a *Assertion) HasBcc(address string, name ...string) *Assertion {
	a.t.Helper()
	return a.check(a.mail.HasBcc(address, name...), "did not see expected bcc recipient [%s]", address)
}

// HasReplyTo asserts a reply-to address.
func (a *Assertion) HasReplyTo(address string, name ...string) *Assertion {
	a.t.Helper()
	return a.check(a.mail.HasReplyTo(address, name...), "did not see expected reply-to [%s]", address)
}

// HasSubject asserts the subject.
func (a *Assertion) HasSubject(subject string) *Assertion {
	a.t.Helper()
	return a.check(a.mail.HasSubject(subject), "did not see expected subject [%s]", subject)
}

// HasTag asserts a tag.
func (a *Assertion) HasTag(tag string) *Assertion {
	a.t.Helper()
	return a.check(a.mail.HasTag(tag), "did not see expected tag [%s]", tag)
}

// HasMetadata asserts a metadata key and value.
func (a *Assertion) HasMetadata(key, value string) *Assertion {
	a.t.Helper()
	return a.check(a.mail.HasMetadata(key, value), "did not see expected key [%s] and value [%s] in email metadata", key, value)
}

// HasAttachment asserts an attachment.
func (a *Assertion) HasAttachment(att Attachment) *Assertion {
	a.t.Helper()
	return a.check(a.mail.HasAttachment(att), "did not find the expected attachment")
}

// HasAttachedData asserts attached data.
func (a *Assertion) HasAttachedData(data []byte, name string) *Assertion {
	a.t.Helper()
	return a.check(a.mail.HasAttachedData(data, name), "did not find the expected attachment [%s]", name)
}
