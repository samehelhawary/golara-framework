package foundation

import (
	"context"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/mail"
)

func TestMailWiring(t *testing.T) {
	env := map[string]string{"MAIL_MAILER": "array", "MAIL_FROM_ADDRESS": "app@example.com", "MAIL_FROM_NAME": "App", "APP_NAME": "Shop", "APP_URL": "https://shop.test"}
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).
		WithEnvLookup(func(k string) (string, bool) { v, ok := env[k]; return v, ok }))
	t.Cleanup(func() { _ = app.Shutdown(context.Background()) })

	m := app.Mail()
	if got, err := container.Make[*mail.Manager](app.Container()); err != nil || got != m || mail.Default() != m {
		t.Fatalf("binding: %v", err)
	}
	if m.DefaultMailer() != "array" || m.Config().Get("mail.mailers.smtp.local_domain") != "shop.test" {
		t.Errorf("config: %s %v", m.DefaultMailer(), m.Config().Get("mail.mailers.smtp.local_domain"))
	}
	ctx := context.Background()
	if _, err := mail.To("a@example.com").Send(ctx, mail.New().Subject("Hi").HTML("<p>x</p>")); err != nil {
		t.Fatal(err)
	}
	msgs := m.MustMailer().Transport().(*mail.ArrayTransport).Messages()
	last := msgs[len(msgs)-1].Message
	if last.From[0] != mail.Addr("app@example.com", "App") {
		t.Errorf("from = %v", last.From)
	}
	// Scheduled task output goes through the default mailer.
	if err := app.scheduleMailer().SendOutput(ctx, []string{"ops@example.com"}, "Task", "output"); err != nil {
		t.Fatal(err)
	}
	msgs = m.MustMailer().Transport().(*mail.ArrayTransport).Messages()
	if last := msgs[len(msgs)-1].Message; last.Subject != "Task" || last.Text != "output" || last.To[0].Address != "ops@example.com" {
		t.Errorf("schedule output = %+v", last)
	}
	if _, err := m.Mailer("log"); err != nil {
		t.Errorf("log mailer: %v", err)
	}
	if _, err := m.Mailer("sendmail"); err != nil || !strings.Contains(m.MustMailer("sendmail").Transport().String(), "-bs -i") {
		t.Errorf("sendmail mailer: %v", err)
	}
}
