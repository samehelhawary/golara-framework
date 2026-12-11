// Package ses provides the Amazon SES and SES v2 mail transports for
// Golara (the source framework's ses and ses-v2 mail transports):
//
//	ses.Register(app.Mail())
//
// A mailer with transport "ses" sends with SendRawEmail, one with
// "ses-v2" with the v2 SendEmail API. The mailer configuration is merged
// over services.ses: key, secret and token (else the SDK's default
// credential chain), region, endpoint, and options (ConfigurationSetName
// and, for v2, ConfigurationSetName). Message metadata becomes SES message
// tags; the X-SES-LIST-MANAGEMENT-OPTIONS and X-SES-TENANT-NAME headers
// set the v2 list management options and tenant.
package ses

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	sesv1 "github.com/aws/aws-sdk-go-v2/service/ses"
	v1types "github.com/aws/aws-sdk-go-v2/service/ses/types"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	v2types "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/aws/smithy-go"

	"github.com/samehelhawary/golara-framework/mail"
)

// API is the part of the SES client the transport uses.
type API interface {
	SendRawEmail(ctx context.Context, in *sesv1.SendRawEmailInput, opts ...func(*sesv1.Options)) (*sesv1.SendRawEmailOutput, error)
}

// V2API is the part of the SES v2 client the transport uses.
type V2API interface {
	SendEmail(ctx context.Context, in *sesv2.SendEmailInput, opts ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error)
}

// Options are the request options of the mailer's "options" key.
type Options struct {
	ConfigurationSetName string
}

// Transport sends with SES SendRawEmail.
type Transport struct {
	Client  API
	Options Options
}

// NewTransport returns an SES transport.
func NewTransport(c API, o Options) *Transport { return &Transport{Client: c, Options: o} }

// V2Transport sends with SES v2 SendEmail.
type V2Transport struct {
	Client  V2API
	Options Options
}

// NewV2Transport returns an SES v2 transport.
func NewV2Transport(c V2API, o Options) *V2Transport { return &V2Transport{Client: c, Options: o} }

// envelope returns the source address and the destinations of msg.
func envelope(msg *mail.Message) (string, []string, error) {
	sender, rcpts, err := msg.Envelope()
	if err != nil {
		return "", nil, err
	}
	source := sender.String()
	if msg.ReturnPath == "" && msg.Sender == nil && len(msg.From) > 0 {
		source = msg.From[0].String()
	}
	dest := make([]string, len(rcpts))
	for i, r := range rcpts {
		dest[i] = r.String()
	}
	return source, dest, nil
}

func reason(err error) string {
	var api smithy.APIError
	if errors.As(err, &api) && api.ErrorMessage() != "" {
		return api.ErrorMessage()
	}
	return err.Error()
}

// Send delivers msg.
func (t *Transport) Send(ctx context.Context, msg *mail.Message) (*mail.SentMessage, error) {
	s, err := mail.NewSentMessage(msg)
	if err != nil {
		return nil, err
	}
	source, dest, err := envelope(msg)
	if err != nil {
		return nil, err
	}
	raw, err := msg.Bytes()
	if err != nil {
		return nil, err
	}
	in := &sesv1.SendRawEmailInput{Source: aws.String(source), Destinations: dest, RawMessage: &v1types.RawMessage{Data: raw}}
	if t.Options.ConfigurationSetName != "" {
		in.ConfigurationSetName = aws.String(t.Options.ConfigurationSetName)
	}
	for _, md := range msg.Metadata {
		in.Tags = append(in.Tags, v1types.MessageTag{Name: aws.String(md.Key), Value: aws.String(md.Value)})
	}
	out, err := t.Client.SendRawEmail(ctx, in)
	if err != nil {
		return nil, &mail.TransportError{Transport: t.String(), Err: fmt.Errorf("request to AWS SES API failed. Reason: %s: %w", reason(err), err)}
	}
	return sent(s, msg, aws.ToString(out.MessageId)), nil
}

func (*Transport) String() string { return "ses" }

var listOptions = regexp.MustCompile(`(?i)^(?:contactListName=)*([^;]+)(?:;\s?topicName=(.+))?$`)

// Send delivers msg.
func (t *V2Transport) Send(ctx context.Context, msg *mail.Message) (*mail.SentMessage, error) {
	s, err := mail.NewSentMessage(msg)
	if err != nil {
		return nil, err
	}
	source, dest, err := envelope(msg)
	if err != nil {
		return nil, err
	}
	raw, err := msg.Bytes()
	if err != nil {
		return nil, err
	}
	in := &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(source),
		Destination:      &v2types.Destination{ToAddresses: dest},
		Content:          &v2types.EmailContent{Raw: &v2types.RawMessage{Data: raw}},
	}
	if t.Options.ConfigurationSetName != "" {
		in.ConfigurationSetName = aws.String(t.Options.ConfigurationSetName)
	}
	if h, ok := msg.Header("X-SES-LIST-MANAGEMENT-OPTIONS"); ok {
		if m := listOptions.FindStringSubmatch(h); m != nil {
			in.ListManagementOptions = &v2types.ListManagementOptions{ContactListName: aws.String(m[1])}
			if m[2] != "" {
				in.ListManagementOptions.TopicName = aws.String(m[2])
			}
		}
	}
	if h, ok := msg.Header("X-SES-TENANT-NAME"); ok && h != "" {
		in.TenantName = aws.String(h)
	}
	for _, md := range msg.Metadata {
		in.EmailTags = append(in.EmailTags, v2types.MessageTag{Name: aws.String(md.Key), Value: aws.String(md.Value)})
	}
	out, err := t.Client.SendEmail(ctx, in)
	if err != nil {
		return nil, &mail.TransportError{Transport: t.String(), Err: fmt.Errorf("request to AWS SES V2 API failed. Reason: %s: %w", reason(err), err)}
	}
	return sent(s, msg, aws.ToString(out.MessageId)), nil
}

func (*V2Transport) String() string { return "ses-v2" }

// sent records the SES message ID, as the source framework's X-Message-ID
// and X-SES-Message-ID headers.
func sent(s *mail.SentMessage, msg *mail.Message, id string) *mail.SentMessage {
	msg.AddHeader("X-Message-ID", id)
	msg.AddHeader("X-SES-Message-ID", id)
	s.MessageID = id
	return s
}

// Register registers the ses and ses-v2 transports with m. opts change
// the AWS configuration (an HTTP client, a custom endpoint resolver, …).
func Register(m *mail.Manager, opts ...func(*awsconfig.LoadOptions) error) {
	m.Extend("ses", func(m *mail.Manager, cfg map[string]any) (mail.Transport, error) {
		c, o, err := load(m, cfg, opts)
		if err != nil {
			return nil, err
		}
		return NewTransport(sesv1.NewFromConfig(c.aws, func(so *sesv1.Options) {
			if c.endpoint != "" {
				so.BaseEndpoint = aws.String(c.endpoint)
			}
		}), o), nil
	})
	m.Extend("ses-v2", func(m *mail.Manager, cfg map[string]any) (mail.Transport, error) {
		c, o, err := load(m, cfg, opts)
		if err != nil {
			return nil, err
		}
		return NewV2Transport(sesv2.NewFromConfig(c.aws, func(so *sesv2.Options) {
			if c.endpoint != "" {
				so.BaseEndpoint = aws.String(c.endpoint)
			}
		}), o), nil
	})
}

type loaded struct {
	aws      aws.Config
	endpoint string
}

// load merges the mailer configuration over services.ses and loads the
// AWS configuration (createSesTransport, addSesCredentials).
func load(m *mail.Manager, cfg map[string]any, extra []func(*awsconfig.LoadOptions) error) (loaded, Options, error) {
	merged := map[string]any{}
	if s, ok := m.Config().Get("services.ses").(map[string]any); ok {
		maps.Copy(merged, s)
	}
	maps.Copy(merged, cfg)
	var loads []func(*awsconfig.LoadOptions) error
	if r := mail.String(merged["region"]); r != "" {
		loads = append(loads, awsconfig.WithRegion(r))
	}
	if key, secret := mail.String(merged["key"]), mail.String(merged["secret"]); key != "" && secret != "" {
		loads = append(loads, awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(key, secret, mail.String(merged["token"]))))
	}
	ac, err := awsconfig.LoadDefaultConfig(context.Background(), append(loads, extra...)...)
	if err != nil {
		return loaded{}, Options{}, fmt.Errorf("ses: loading the AWS configuration: %w", err)
	}
	var o Options
	if opts, ok := merged["options"].(map[string]any); ok {
		o.ConfigurationSetName = mail.String(opts["ConfigurationSetName"])
	}
	return loaded{aws: ac, endpoint: mail.String(merged["endpoint"])}, o, nil
}
