// Package mailproviders provides HTTP API mail transports for Golara:
// Mailgun, Postmark, Resend and Cloudflare Email Sending (the source
// framework's mailgun, postmark, resend and cloudflare mail transports).
// SES and SES v2 are in contrib/aws/ses.
//
//	mailproviders.Register(app.Mail())
//
// registers the transports with a mail manager; mailers then name them:
//
//	"mailers": {"postmark": {"transport": "postmark", "token": "…"}}
//
// Credentials missing from the mailer configuration are read from
// services.<provider> (services.mailgun.secret and .domain,
// services.postmark.token, services.resend.key,
// services.cloudflare.account_id and .token), as in the source
// framework.
//
// It is a separate Go module, so applications that do not use it do not
// download it.
package mailproviders
