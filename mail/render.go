package mail

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/samehelhawary/golara-framework/translation"
)

// ErrNoContent is returned (wrapped) for a mailable without a view,
// Markdown or HTML.
var ErrNoContent = errors.New("mail: the mailable has no content")

// render renders the mail's HTML and text bodies (the source
// framework's buildView): an HTML string, else Markdown (with the text
// view replacing its text form when set), else the view and text view.
// Embeds add their parts to msg (nil when only previewing).
func (m *Mail) render(ctx context.Context, md *Markdown, msg *Message) (html, text string, err error) {
	if msg != nil {
		ctx = withMessage(ctx, msg)
	}
	switch {
	case m.hasHTML:
		html = m.html
		if !m.text.IsZero() {
			text, err = renderTemplate(ctx, m.text, m.with)
		}
		return html, text, err
	case !m.markdown.IsZero():
		if html, err = md.Render(ctx, m.markdown, m.with, m.theme); err != nil {
			return "", "", err
		}
		if !m.text.IsZero() {
			text, err = renderTemplate(withoutEmbeds(ctx), m.text, m.with)
		} else {
			text, err = md.RenderText(withoutEmbeds(ctx), m.markdown, m.with)
		}
		return html, text, err
	}
	if !m.view.IsZero() {
		if html, err = renderTemplate(ctx, m.view, m.with); err != nil {
			return "", "", err
		}
	}
	if !m.text.IsZero() {
		if text, err = renderTemplate(withoutEmbeds(ctx), m.text, m.with); err != nil {
			return "", "", err
		}
	}
	if html == "" && text == "" {
		return "", "", fmt.Errorf("%w: %s", ErrNoContent, typeName(m.Source()))
	}
	return html, text, nil
}

// RenderBodies renders the HTML and text bodies of the mail with md, as
// they are sent (for previews and assertions).
func (m *Mail) RenderBodies(ctx context.Context, md *Markdown) (html, text string, err error) {
	if md == nil {
		md = NewMarkdown(MarkdownOptions{})
	}
	if m.locale != "" {
		ctx = translation.WithLocale(ctx, m.locale)
	}
	return m.render(ctx, md, NewMessage())
}

// fill renders the mail into msg and builds its headers.
func (m *Mail) fill(ctx context.Context, msg *Message, md *Markdown, disks func(string) (StorageDisk, error)) error {
	html, text, err := m.render(ctx, md, msg)
	if err != nil {
		return err
	}
	msg.HTML, msg.Text = html, text
	return m.build(ctx, msg, disks)
}

type messageKey struct{}

type noEmbedKey struct{}

func withMessage(ctx context.Context, msg *Message) context.Context {
	return context.WithValue(ctx, messageKey{}, msg)
}

func withoutEmbeds(ctx context.Context) context.Context {
	return context.WithValue(ctx, noEmbedKey{}, true)
}

func messageFrom(ctx context.Context) *Message {
	if ctx.Value(noEmbedKey{}) != nil {
		return nil
	}
	msg, _ := ctx.Value(messageKey{}).(*Message)
	return msg
}

// Embed embeds the file at path in the message being rendered and
// returns its "cid:" URL for an <img src>; in the text part, or outside
// a mail render, it returns "" (the source framework's
// $message->embed()). Views call it with w.Context().
func Embed(ctx context.Context, path string) string {
	msg := messageFrom(ctx)
	if msg == nil {
		return ""
	}
	cid, err := msg.Embed(path)
	if err != nil {
		return ""
	}
	return cid
}

// EmbedData embeds data as an inline file named name (see Embed).
func EmbedData(ctx context.Context, data []byte, name string, contentType ...string) string {
	msg := messageFrom(ctx)
	if msg == nil {
		return ""
	}
	ct := ""
	if len(contentType) > 0 {
		ct = contentType[0]
	}
	return msg.EmbedData(data, name, ct)
}

// typeName is the name of a mailable's type without its package path.
func typeName(v any) string {
	name := fmt.Sprintf("%T", v)
	return strings.TrimLeft(name[strings.LastIndex(name, "/")+1:], "*")
}
