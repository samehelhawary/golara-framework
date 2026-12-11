package log

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/http/client"
)

// Attachment colors of the Slack payload, as Monolog's SlackRecord.
const (
	slackColorDanger  = "danger"
	slackColorWarning = "warning"
	slackColorGood    = "good"
	slackColorDefault = "#e3e4e6"
)

type slackPayload struct {
	Username    *string           `json:"username,omitempty"`
	Channel     *string           `json:"channel,omitempty"`
	Text        *string           `json:"text,omitempty"`
	Attachments []slackAttachment `json:"attachments,omitempty"`
	IconURL     string            `json:"icon_url,omitempty"`
	IconEmoji   string            `json:"icon_emoji,omitempty"`
}

type slackAttachment struct {
	Fallback   string       `json:"fallback"`
	Text       string       `json:"text"`
	Color      string       `json:"color"`
	Fields     []slackField `json:"fields"`
	MrkdwnIn   []string     `json:"mrkdwn_in"`
	TS         int64        `json:"ts"`
	Footer     *string      `json:"footer"`
	FooterIcon *string      `json:"footer_icon"`
	Title      string       `json:"title"`
}

type slackField struct {
	Title string `json:"title"`
	Value any    `json:"value"`
	Short bool   `json:"short"`
}

// slackHandler posts records to a Slack incoming webhook, with the payload
// of Monolog's SlackWebhookHandler (SlackRecord::getSlackData).
type slackHandler struct {
	webhook       string
	channel       *string
	username      *string
	icon          *string
	attachment    bool
	short         bool
	context       bool
	excludeFields []string
	client        func() *client.Factory
}

// slack builds the "slack" driver, the source framework's createSlackDriver.
// Options: url (required), channel, username (default "Golara"),
// attachment (true), emoji (":boom:"; "" for none), short (false), context (true), level
// (debug), exclude_fields (dotted context paths, e.g. context.password).
func (m *Manager) slack(cfg map[string]any) (slog.Handler, error) {
	webhook := str(cfg, "url", "")
	if webhook == "" {
		return nil, errors.New("log: the slack driver needs a webhook url")
	}
	level, err := ParseLevel(str(cfg, keyLevel, "debug"))
	if err != nil {
		return nil, err
	}
	s := &slackHandler{
		webhook:       webhook,
		attachment:    flag(cfg, "attachment", true),
		short:         flag(cfg, "short", false),
		context:       flag(cfg, "context", true),
		excludeFields: strList(cfg["exclude_fields"]),
		client:        m.httpClient,
	}
	if ch := str(cfg, "channel", ""); ch != "" {
		s.channel = &ch
	}
	username := str(cfg, "username", "Golara")
	s.username = &username
	emoji := ":boom:"
	if e, ok := cfg["emoji"].(string); ok {
		emoji = e // "" sends no icon
	}
	if icon := strings.Trim(emoji, ":"); icon != "" {
		s.icon = &icon
	}
	return &remoteHandler{level: level, channel: m.channelName(cfg), send: s.send}, nil
}

func (s *slackHandler) send(ctx context.Context, r remoteRecord) error {
	body, err := marshalJSON(s.payload(r), "")
	if err != nil {
		return err
	}
	resp, err := s.client().New().WithBody(body, "application/json").Post(ctx, s.webhook)
	if err != nil {
		return fmt.Errorf("log: slack: %w", err)
	}
	if !resp.Successful() {
		return fmt.Errorf("log: slack: webhook answered %d", resp.Status())
	}
	return nil
}

// payload is SlackRecord::getSlackData.
func (s *slackHandler) payload(r remoteRecord) slackPayload {
	p := slackPayload{Username: s.username, Channel: s.channel}
	fs := excludeFields(r.context, s.excludeFields)
	if !s.attachment {
		// The source sets its line formatter on the handler, which is used
		// for the text when there is no attachment.
		r.context = fs
		text := r.line()
		p.Text = &text
	} else {
		a := slackAttachment{
			Fallback:   r.message,
			Text:       r.message,
			Color:      slackColor(r.level),
			Fields:     []slackField{},
			MrkdwnIn:   []string{"fields"},
			TS:         r.time.Unix(),
			Footer:     s.username,
			FooterIcon: s.icon,
		}
		if s.short {
			a.Title = LevelName(r.level)
		} else {
			a.Title = "Message"
			a.Fields = append(a.Fields, slackField{Title: "Level", Value: LevelName(r.level)})
		}
		if s.context && len(fs) > 0 {
			if s.short {
				a.Fields = append(a.Fields, attachmentField("context", fs))
			} else {
				for _, f := range fs {
					a.Fields = append(a.Fields, attachmentField(f.key, f.value()))
				}
			}
		}
		p.Attachments = []slackAttachment{a}
	}
	if s.icon != nil {
		if u, err := url.ParseRequestURI(*s.icon); err == nil && u.Scheme != "" && u.Host != "" {
			p.IconURL = *s.icon
		} else {
			p.IconEmoji = ":" + *s.icon + ":"
		}
	}
	return p
}

// attachmentField is SlackRecord::generateAttachmentField: groups are
// pretty-printed JSON in a code block, cut to 1990 bytes.
func attachmentField(title string, v any) slackField {
	if g, ok := v.(fields); ok {
		js, err := marshalJSON(g, "    ")
		if err != nil {
			js = []byte(fmt.Sprint(g))
		}
		if len(js) > 1990 {
			js = js[:1990]
			for len(js) > 0 && !utf8.Valid(js) {
				js = js[:len(js)-1]
			}
		}
		v = "```" + string(js) + "```"
	}
	return slackField{Title: ucfirst(title), Value: v}
}

func ucfirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// slackColor is SlackRecord::getAttachmentColor.
func slackColor(l slog.Level) string {
	switch {
	case l >= LevelError:
		return slackColorDanger
	case l >= LevelWarning:
		return slackColorWarning
	case l >= LevelInfo:
		return slackColorGood
	default:
		return slackColorDefault
	}
}

// excludeFields removes the dotted context paths ("context.user.password")
// from a copy of the context, as SlackRecord::removeExcludedFields. Paths
// outside the context are ignored.
func excludeFields(ctx fields, paths []string) fields {
	if len(paths) == 0 || len(ctx) == 0 {
		return ctx
	}
	out := cloneFields(ctx)
	for _, p := range paths {
		rest, ok := strings.CutPrefix(p, "context.")
		if !ok {
			continue
		}
		out = removePath(out, strings.Split(rest, "."))
	}
	return out
}

func cloneFields(fs fields) fields {
	out := make(fields, len(fs))
	for i, f := range fs {
		out[i] = f
		if f.group != nil {
			out[i].group = cloneFields(f.group)
		}
	}
	return out
}

func removePath(fs fields, path []string) fields {
	for i, f := range fs {
		if f.key != path[0] {
			continue
		}
		if len(path) == 1 {
			return append(fs[:i:i], fs[i+1:]...)
		}
		if f.group != nil {
			fs[i].group = removePath(f.group, path[1:])
		}
		return fs
	}
	return fs
}

// httpClient returns the HTTP client factory set with WithHTTPClient, or the
// default one.
func (m *Manager) httpClient() *client.Factory {
	if m.http != nil {
		return m.http
	}
	return client.Default()
}

// WithHTTPClient sets the HTTP client factory the slack driver posts with;
// by default it is client.Default(), so client.Fake applies.
func WithHTTPClient(f *client.Factory) Option { return func(m *Manager) { m.http = f } }
