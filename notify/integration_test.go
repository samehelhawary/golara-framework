package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/queue"
)

// The database channel against the docker compose services
// (GOLARA_DB_INTEGRATION=1, see the database package).
func TestDatabaseIntegration(t *testing.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	urls := map[string]string{
		"pgsql": envOr("GOLARA_DB_PGSQL_URL", "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable"),
		"mysql": envOr("GOLARA_DB_MYSQL_URL", "mysql://root@127.0.0.1:3306/golara"),
	}
	for driver, u := range urls {
		t.Run(driver, func(t *testing.T) {
			newEnv(t)
			dbWith(t, driver, map[string]any{"url": u})
			databaseScenario(t)
		})
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// DatabaseNotification rows serve as model notifiables in the tests.
func init() { RegisterNotifiable[*DatabaseNotification]() }

// SendQueuedNotifications with a model notifiable (testSerializationOfNotifiableModel):
// the payload stores the model's identifier and the worker loads it again.
func TestQueuedModelNotifiable(t *testing.T) {
	e := newEnv(t)
	sqliteDB(t)
	queue.UseModels(strata.QueueModels())
	t.Cleanup(func() { queue.UseModels(nil) })
	ctx := context.Background()
	check(t, SendNow(ctx, &testUser{ID: 1}, invoicePaid{Channels: []string{Database}, Amount: 9}))
	rows, err := NotificationsOf(ctx, DatabaseRoute{Type: "users", ID: int64(1)}).Get(ctx)
	check(t, err)
	row := rows[0]

	var seen []string
	e.m.Extend("rec", ChannelFunc(func(_ context.Context, d Delivery) (any, error) {
		seen = append(seen, d.Notifiable.(*DatabaseNotification).ID+"/"+d.ID+"/"+d.Locale)
		return nil, nil
	}))
	n := queuedInvoice{invoicePaid{Channels: []string{"rec"}}}
	b, err := json.Marshal(SendQueuedNotifications{Notifiable: row, Notification: n, Channels: []string{"rec"}, ID: "nid", Locale: "fr"})
	check(t, err)
	var payload struct {
		Notifiables struct{ Type string } `json:"notifiables"`
		Channels    []string              `json:"channels"`
	}
	check(t, json.Unmarshal(b, &payload))
	if payload.Notifiables.Type != "notify.DatabaseNotification" || payload.Channels[0] != "rec" {
		t.Errorf("payload = %s", b)
	}
	var back SendQueuedNotifications
	check(t, json.Unmarshal(b, &back))
	check(t, back.Handle(ctx))
	if len(seen) != 1 || seen[0] != row.ID+"/nid/fr" {
		t.Errorf("handled = %v", seen)
	}
	// A deleted model fails the job.
	_, err = strata.Query[*DatabaseNotification](ctx).Where(DatabaseNotificationColID, row.ID).Delete(ctx)
	check(t, err)
	var gone SendQueuedNotifications
	check(t, json.Unmarshal(b, &gone))
	if err := gone.Handle(ctx); err == nil {
		t.Error("deleted model handled")
	}
	var unknown SendQueuedNotifications
	check(t, json.Unmarshal([]byte(`{"notifiables":{"type":"nope"},"notification":{"type":"tests.InvoicePaid","data":{}}}`), &unknown))
	if err := unknown.Handle(ctx); !errors.Is(err, ErrNotQueueable) {
		t.Errorf("unknown notifiable = %v", err)
	}
}

// SendingMailNotificationsTest end to end through mailpit
// (GOLARA_MAILPIT_SMTP, GOLARA_MAILPIT_URL).
func TestMailpit(t *testing.T) {
	smtpAddr, api := os.Getenv("GOLARA_MAILPIT_SMTP"), os.Getenv("GOLARA_MAILPIT_URL")
	if smtpAddr == "" || api == "" {
		t.Skip("GOLARA_MAILPIT_SMTP and GOLARA_MAILPIT_URL are not set")
	}
	host, port, err := net.SplitHostPort(smtpAddr)
	check(t, err)
	p, _ := strconv.Atoi(port)
	tr, err := mail.NewSMTPTransport(mail.SMTPConfig{Host: host, Port: p, Timeout: 10 * time.Second})
	check(t, err)
	e := newEnv(t)
	e.mail.MustMailer().SetTransport(tr)
	subject := fmt.Sprintf("Golara notification %d", time.Now().UnixNano())
	check(t, Route(Mail, "Taylor <taylor@example.com>").Notify(context.Background(), invoicePaid{Channels: []string{Mail}, Subject: subject}))

	var list struct {
		Messages []struct {
			ID      string
			Subject string
			To      []struct{ Address, Name string }
		} `json:"messages"`
	}
	getJSON(t, api+"/api/v1/search?query="+url.QueryEscape(`subject:"`+subject+`"`), &list)
	if len(list.Messages) != 1 || list.Messages[0].To[0].Address != "taylor@example.com" {
		t.Fatalf("mailpit = %+v", list)
	}
	var msg struct{ HTML, Text string }
	getJSON(t, api+"/api/v1/message/"+list.Messages[0].ID, &msg)
	if !strings.Contains(msg.HTML, "One of your invoices has been paid!") || !strings.Contains(msg.Text, "View Invoice: https://example.com/invoices/1") {
		t.Errorf("mailpit message = %+v", msg)
	}
}

func getJSON(t *testing.T, u string, out any) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, u, nil)
	check(t, err)
	res, err := http.DefaultClient.Do(req)
	check(t, err)
	defer res.Body.Close()
	check(t, json.NewDecoder(res.Body).Decode(out))
}
