package mail

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
)

func testConfig(mailers map[string]any, extra ...map[string]any) *config.Repository {
	mail := map[string]any{
		"default": "array",
		"mailers": mailers,
		"from":    map[string]any{"address": "hello@example.com", "name": "Example"},
	}
	for _, e := range extra {
		for k, v := range e {
			mail[k] = v
		}
	}
	return config.New(map[string]any{"mail": mail})
}

// MailManagerTest and the mailer resolution of MailManager.
func TestManagerResolvesMailers(t *testing.T) {
	var logBuf bytes.Buffer
	cfg := testConfig(map[string]any{
		"array":      map[string]any{"transport": "array"},
		"smtp":       map[string]any{"transport": "smtp", "host": "mail.example.com", "port": 587, "username": "u", "password": "p", "timeout": 5, "local_domain": "x", "require_tls": false, "auto_tls": true, "verify_peer": true},
		"smtps":      map[string]any{"transport": "smtp", "encryption": "ssl", "host": "h", "port": "465"},
		"url":        map[string]any{"url": "smtps://u:p@h:465"},
		"sendmail":   map[string]any{"transport": "sendmail", "path": "/usr/sbin/sendmail -t -i"},
		"mail":       map[string]any{"transport": "mail"},
		"log":        map[string]any{"transport": "log", "channel": "mail"},
		"failover":   map[string]any{"transport": "failover", "mailers": []any{"smtp", "log"}, "retry_after": 30},
		"roundrobin": map[string]any{"transport": "roundrobin", "mailers": []string{"array", "log"}},
		"bad":        map[string]any{"transport": "nope"},
		"badurl":     map[string]any{"url": "::"},
		"badfail":    map[string]any{"transport": "failover", "mailers": "missing"},
		"badfail2":   map[string]any{"transport": "failover", "mailers": []any{"bad"}},
		"badsmtp":    map[string]any{"transport": "smtp", "url": "smtp://h:x"},
		"own":        map[string]any{"transport": "array", "from": map[string]any{"address": "own@example.com"}, "reply_to": "r@example.com", "to": map[string]string{"address": "dev@example.com"}, "return_path": "b@example.com"},
	}, map[string]any{"log_channel": "default-mail"})
	var channels []string
	m := NewManager(cfg, ManagerLogs(func(ch string) (*slog.Logger, error) {
		channels = append(channels, ch)
		if ch == "broken" {
			return nil, errors.New("no channel")
		}
		return slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})), nil
	}))
	for name, want := range map[string]string{
		"array":      "array",
		"smtp":       "smtp://mail.example.com:587",
		"smtps":      "smtps://h:465",
		"url":        "smtps://h:465",
		"sendmail":   "sendmail:///usr/sbin/sendmail -t -i",
		"mail":       "sendmail:///usr/sbin/sendmail -bs -i",
		"log":        "log",
		"failover":   "failover(smtp://mail.example.com:587 log)",
		"roundrobin": "roundrobin(array log)",
	} {
		mm, err := m.Mailer(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := mm.Transport().String(); got != want {
			t.Errorf("%s transport = %s, want %s", name, got, want)
		}
	}
	if channels[0] != "mail" {
		t.Errorf("log channels = %v", channels)
	}
	for _, name := range []string{"bad", "badurl", "badfail", "badfail2", "badsmtp", "missing"} {
		if _, err := m.Mailer(name); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := m.Mailer("missing"); !errors.Is(err, ErrUnknownMailer) {
		t.Error("ErrUnknownMailer")
	}
	if _, err := m.Mailer("bad"); !errors.Is(err, ErrUnknownTransport) {
		t.Error("ErrUnknownTransport")
	}
	a1, _ := m.Mailer()
	a2 := m.MustMailer("array")
	if a1 != a2 || a1.Name() != "array" {
		t.Error("the default mailer is cached")
	}
	m.Purge("")
	if a3 := m.MustMailer(); a3 == a1 {
		t.Error("Purge")
	}
	m.SetDefaultMailer("log")
	if m.DefaultMailer() != "log" {
		t.Error("SetDefaultMailer")
	}
	if _, err := m.Build(map[string]any{"transport": "log", "channel": "broken"}); err == nil {
		t.Error("broken log channel")
	}
	if mm, err := m.Build(map[string]any{"transport": "array"}); err != nil || mm.Name() != "ondemand" {
		t.Errorf("Build = %v %v", mm, err)
	}
	defer func() {
		if recover() == nil {
			t.Error("MustMailer panics")
		}
	}()
	m.MustMailer("missing")
}

func TestManagerGlobalAddresses(t *testing.T) {
	cfg := testConfig(map[string]any{
		"array": map[string]any{"transport": "array"},
		"own":   map[string]any{"transport": "array", "from": map[string]any{"address": "own@example.com"}, "reply_to": "r@example.com", "to": map[string]string{"address": "dev@example.com"}, "return_path": "b@example.com"},
	}, map[string]any{"reply_to": map[string]any{"address": "global-reply@example.com"}})
	m := NewManager(cfg)
	ctx := context.Background()
	s, err := m.To("a@example.com").SendNow(ctx, New().HTML("x"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Message.From[0] != Addr("hello@example.com", "Example") || s.Message.ReplyTo[0].Address != "global-reply@example.com" {
		t.Errorf("globals = %+v", s.Message)
	}
	s, err = m.To("a@example.com").Send(ctx, New().HTML("x").Mailer("own"))
	if err != nil {
		t.Fatal(err)
	}
	msg := s.Message
	if msg.From[0].Address != "own@example.com" || msg.ReplyTo[0].Address != "r@example.com" || msg.To[0].Address != "dev@example.com" || msg.ReturnPath != "b@example.com" {
		t.Errorf("per-mailer = %+v", msg)
	}
}

func TestManagerExtendAndDefaults(t *testing.T) {
	m := NewManager(nil)
	if m.DefaultMailer() != "smtp" || m.Config() == nil || m.Markdown() == nil {
		t.Error("defaults")
	}
	tr := NewArrayTransport()
	m.Extend("custom", func(mgr *Manager, cfg map[string]any) (Transport, error) {
		if String(cfg["key"]) != "k" || Int(cfg["n"]) != 2 || Duration(cfg["d"]) != 1500*time.Millisecond {
			t.Errorf("cfg = %v", cfg)
		}
		return tr, nil
	})
	mm, err := m.Build(map[string]any{"transport": "custom", "key": "k", "n": 2.0, "d": "1.5"})
	if err != nil || mm.Transport() != tr {
		t.Fatal(err)
	}
	// url schemes pick the transport.
	m.Extend("mailgun", func(*Manager, map[string]any) (Transport, error) { return tr, nil })
	if mm, err := m.Build(map[string]any{"url": "mailgun://key@default"}); err != nil || mm.Transport() != tr {
		t.Errorf("url scheme: %v", err)
	}
	if _, err := m.Raw(context.Background(), "x", nil); err == nil {
		t.Error("Raw without the smtp mailer config")
	}
	if _, err := m.Render(context.Background(), New().HTML("x")); err == nil {
		t.Error("Render without the smtp mailer config")
	}
}

func TestConfigValues(t *testing.T) {
	for _, c := range []struct {
		v    any
		want time.Duration
	}{{time.Second, time.Second}, {2, 2 * time.Second}, {int64(3), 3 * time.Second}, {0.5, 500 * time.Millisecond}, {"2s", 2 * time.Second}, {"x", 0}, {nil, 0}} {
		if got := Duration(c.v); got != c.want {
			t.Errorf("Duration(%v) = %v", c.v, got)
		}
	}
	if Int(int64(4)) != 4 || Int("5") != 5 || Int(nil) != 0 || str(3) != "3" || str(time.Second) != "1s" || str(nil) != "" {
		t.Error("Int/str")
	}
	if got := strings1("a,b"); len(got) != 2 || strings1(1) != nil {
		t.Error("strings1")
	}
	if NewManager(config.New(map[string]any{"mail": map[string]any{"markdown": map[string]any{"paths": []string{"x"}}}})).markdown.paths[0] != "x" {
		t.Error("markdown paths []string")
	}
	if NewManager(config.New(map[string]any{"mail": map[string]any{"markdown": map[string]any{"paths": []any{"y"}, "theme": "t"}}})).Markdown().Theme() != "t" {
		t.Error("markdown theme")
	}
}

func TestPackageFunctionsWithoutManager(t *testing.T) {
	prev := def.Swap(nil)
	t.Cleanup(func() { def.Store(prev) })
	ctx := context.Background()
	if _, err := Send(ctx, New()); !errors.Is(err, ErrNoManager) {
		t.Error("Send")
	}
	if err := Queue(ctx, New()); !errors.Is(err, ErrNoManager) {
		t.Error("Queue")
	}
	if err := Later(ctx, time.Second, New()); !errors.Is(err, ErrNoManager) {
		t.Error("Later")
	}
	if _, err := Raw(ctx, "x", nil); !errors.Is(err, ErrNoManager) {
		t.Error("Raw")
	}
	if _, err := MailerNamed("x"); !errors.Is(err, ErrNoManager) {
		t.Error("MailerNamed")
	}
	if _, err := To("a@example.com").Send(ctx, New()); !errors.Is(err, ErrNoManager) {
		t.Error("To")
	}
	if err := (SendQueuedMailable{}).Handle(ctx); !errors.Is(err, ErrNoManager) {
		t.Error("Handle")
	}
}

func TestPackageFunctions(t *testing.T) {
	m := NewManager(testConfig(map[string]any{"array": map[string]any{"transport": "array"}}))
	prev := def.Swap(m)
	t.Cleanup(func() { def.Store(prev) })
	ctx := context.Background()
	if _, err := Send(ctx, New().To("a@example.com").HTML("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := To("a@example.com").Send(ctx, New().HTML("y")); err != nil {
		t.Fatal(err)
	}
	if _, err := Raw(ctx, "z", func(msg *Message) { msg.To = []Address{Addr("a@example.com")} }); err != nil {
		t.Fatal(err)
	}
	mm, err := MailerNamed("array")
	if err != nil || len(mm.Transport().(*ArrayTransport).Messages()) != 3 {
		t.Fatalf("sent: %v", err)
	}
	if h, err := m.Render(ctx, New().HTML("<b>r</b>")); err != nil || h != "<b>r</b>" {
		t.Errorf("Render = %q %v", h, err)
	}
	if _, err := m.Cc("c@example.com").Bcc("d@example.com").To("a@example.com").SendNow(ctx, New().HTML("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := mm.Cc("c@example.com").Send(ctx, New().HTML("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := mm.Bcc("c@example.com").Send(ctx, New().HTML("x")); err != nil {
		t.Fatal(err)
	}
}
