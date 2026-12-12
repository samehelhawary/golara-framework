package foundation

import (
	"context"
	"log/slog"
	"net/url"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/mail/views"
	"github.com/samehelhawary/golara-framework/schedule"
)

// Mail returns the application's mail manager: mailers configured under
// mail.*, the default one used by the mail package functions.
func (a *App) Mail() *mail.Manager {
	m, err := container.Make[*mail.Manager](a.container)
	if err != nil {
		panic(err) // bound at registration
	}
	return m
}

// defaultMailConfig is the source framework's config/mail.php. The
// markdown paths are view-name prefixes of the application's own mail
// components (resources/views/components/mail/{html,text}).
func defaultMailConfig(e *env.Env) map[string]any {
	host := "localhost"
	if u, err := url.Parse(e.String("APP_URL", "http://localhost")); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	return map[string]any{
		"default": e.String("MAIL_MAILER", "log"),
		"mailers": map[string]any{
			"smtp": map[string]any{
				"transport":    "smtp",
				"scheme":       e.String("MAIL_SCHEME", ""),
				"url":          e.String("MAIL_URL", ""),
				"host":         e.String("MAIL_HOST", "127.0.0.1"),
				"port":         e.Int("MAIL_PORT", 2525),
				"username":     e.String("MAIL_USERNAME", ""),
				"password":     e.String("MAIL_PASSWORD", ""),
				"timeout":      nil,
				"local_domain": e.String("MAIL_EHLO_DOMAIN", host),
			},
			"ses":      map[string]any{"transport": "ses"},
			"postmark": map[string]any{"transport": "postmark"},
			"resend":   map[string]any{"transport": "resend"},
			"sendmail": map[string]any{"transport": "sendmail", "path": e.String("MAIL_SENDMAIL_PATH", mail.DefaultSendmailPath)},
			"log":      map[string]any{"transport": "log", "channel": e.String("MAIL_LOG_CHANNEL", "")},
			"array":    map[string]any{"transport": "array"},
			"failover": map[string]any{"transport": "failover", "mailers": []any{"smtp", "log"}, "retry_after": 60},
			"roundrobin": map[string]any{
				"transport": "roundrobin", "mailers": []any{"ses", "postmark"}, "retry_after": 60,
			},
		},
		"from": map[string]any{
			"address": e.String("MAIL_FROM_ADDRESS", "hello@example.com"),
			"name":    e.String("MAIL_FROM_NAME", "Example"),
		},
		"markdown": map[string]any{
			"theme": e.String("MAIL_MARKDOWN_THEME", "default"),
			"paths": []any{"components.mail"},
		},
	}
}

// registerMail builds the mail manager with the application's events,
// bus, log channels and filesystem disks, binds it and makes it the
// default of the mail package.
func (a *App) registerMail() {
	opts := []mail.ManagerOption{
		mail.ManagerEvents(a.events),
		mail.ManagerBus(a.bus),
		mail.ManagerApp(views.App{
			Name:   config.Get[string](a.config, "app.name"),
			URL:    config.Get[string](a.config, "app.url"),
			Locale: config.Get[string](a.config, "app.locale"),
			Now:    a.clock.Now,
		}),
	}
	if a.logManager != nil {
		opts = append(opts, mail.ManagerLogs(func(channel string) (*slog.Logger, error) {
			if channel == "" {
				return a.logManager.Logger(), nil
			}
			return a.logManager.Channel(channel)
		}))
	}
	if a.storage != nil {
		opts = append(opts, mail.ManagerStorage(func(name string) (mail.StorageDisk, error) {
			if name == "" {
				return a.storage.Disk()
			}
			return a.storage.Disk(name)
		}))
	}
	m := mail.NewManager(a.config, opts...)
	container.Instance(a.container, m)
	mail.SetDefault(m)
}

// scheduleMailer sends scheduled task output with the default mailer
// (the schedule's emailOutputTo).
func (a *App) scheduleMailer() schedule.OutputMailer {
	return schedule.OutputMailerFunc(func(ctx context.Context, to []string, subject, text string) error {
		_, err := a.Mail().Raw(ctx, text, func(m *mail.Message) {
			for _, addr := range to {
				m.To = append(m.To, mail.Addr(addr))
			}
			m.Subject = subject
		})
		return err
	})
}
