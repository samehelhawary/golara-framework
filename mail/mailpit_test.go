package mail

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMailpit sends Markdown mail with an attachment over SMTP to
// mailpit (docker-compose service mailpit) and reads it back with its
// API. Set GOLARA_MAILPIT_SMTP (host:port) and GOLARA_MAILPIT_URL.
func TestMailpit(t *testing.T) {
	smtpAddr, api := os.Getenv("GOLARA_MAILPIT_SMTP"), os.Getenv("GOLARA_MAILPIT_URL")
	if smtpAddr == "" || api == "" {
		t.Skip("GOLARA_MAILPIT_SMTP and GOLARA_MAILPIT_URL are not set")
	}
	host, port, err := net.SplitHostPort(smtpAddr)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(port)
	tr, err := NewSMTPTransport(SMTPConfig{Host: host, Port: p, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	m := NewMailer("smtp", tr, WithMarkdown(testMarkdown()))
	m.AlwaysFrom("hello@example.com", "Golara")
	subject := fmt.Sprintf("Golara mailpit %d", time.Now().UnixNano())
	mb := New().Subject(subject).Markdown(View("mail.basic", map[string]any{"name": "Mailpit"})).
		AttachData([]byte("a,b\n1,2\n"), "report.csv", "text/csv").Tag("integration")
	sent, err := m.To("Taylor <taylor@example.com>").Bcc("hidden@example.com").Send(context.Background(), mb)
	if err != nil {
		t.Fatal(err)
	}

	var list struct {
		Messages []struct {
			ID          string
			MessageID   string
			Subject     string
			To          []struct{ Address, Name string }
			Bcc         []struct{ Address string }
			Tags        []string
			Attachments int
		} `json:"messages"`
	}
	getJSON(t, api+"/api/v1/search?query="+url.QueryEscape(`subject:"`+subject+`"`), &list)
	if len(list.Messages) != 1 {
		t.Fatalf("mailpit found %d messages", len(list.Messages))
	}
	got := list.Messages[0]
	if got.MessageID != sent.MessageID || got.To[0].Address != "taylor@example.com" || got.To[0].Name != "Taylor" || got.Attachments != 1 {
		t.Errorf("message = %+v (sent %s)", got, sent.MessageID)
	}
	var msg struct {
		HTML, Text string
		Bcc        []struct{ Address string }
	}
	getJSON(t, api+"/api/v1/message/"+got.ID, &msg)
	if !strings.Contains(msg.HTML, "Hello Mailpit") || !strings.Contains(msg.HTML, `class="button button-success"`) || !strings.Contains(msg.Text, "View Order: https://example.com/orders/1") {
		t.Errorf("bodies:\n%s\n%s", msg.HTML, msg.Text)
	}
	if len(msg.Bcc) != 1 || msg.Bcc[0].Address != "hidden@example.com" {
		t.Errorf("bcc = %+v", msg.Bcc)
	}
	var headers map[string][]string
	getJSON(t, api+"/api/v1/message/"+got.ID+"/headers", &headers)
	if headers["X-Tag"][0] != "integration" {
		t.Errorf("headers = %v", headers)
	}
}

func getJSON(t *testing.T, u string, v any) {
	t.Helper()
	resp, err := http.Get(u) //nolint:noctx // test
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %s", u, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}
