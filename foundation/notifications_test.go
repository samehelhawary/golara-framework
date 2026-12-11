package foundation

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/auth/notifications"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/notify"
)

// Source: Notifications\Console\NotificationTableCommand
// (make:notifications-table, alias notifications:table).
func TestMakeNotificationsTable(t *testing.T) {
	a := consoleApp(t)
	out, code := call(t, a, "make:notifications-table")
	if code != 0 {
		t.Fatalf("code = %d\n%s", code, out)
	}
	wantContains(t, out, "Migration created successfully.")
	files, _ := filepath.Glob(filepath.Join(a.DatabasePath("migrations"), "*_create_notifications_table.go"))
	if len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
	got, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimSuffix(filepath.Base(files[0]), ".go")
	if want := strings.ReplaceAll(notificationsTableStub, "{{ migration }}", name); string(got) != want {
		t.Errorf("migration =\n%s\nwant\n%s", got, want)
	}
	out, code = call(t, a, "notifications:table")
	if code != 1 {
		t.Errorf("second run code = %d", code)
	}
	wantContains(t, out, "Migration already exists.")
}

// The stub's columns are the ones notify.Columns builds.
func TestNotificationsTableStubMatchesColumns(t *testing.T) {
	bp := &schema.Blueprint{}
	notify.Columns(bp)
	for _, c := range bp.Columns() {
		if !strings.Contains(notificationsTableStub, `("`+c.Name+`")`) && !strings.Contains(c.Name, "notifiable") && c.Name != "created_at" && c.Name != "updated_at" {
			t.Errorf("stub lacks column %s", c.Name)
		}
	}
}

// The application binds the notification manager, makes it the default
// and installs the auth notices as the reset link and verification
// senders.
func TestNotificationsWiring(t *testing.T) {
	a := consoleApp(t)
	m := a.Notifications()
	if m == nil || notify.Default() != m {
		t.Fatal("notification manager")
	}
	f := notify.FakeOn(t, m)
	n := notifications.ResetPassword{Token: "x"}
	if err := notify.Send(context.Background(), notify.Route(notify.Mail, "a@b.c"), n); err != nil {
		t.Fatal(err)
	}
	notify.AssertCount(t, f, 1)
	if _, err := m.Channel(notify.Broadcast); err != nil {
		t.Error(err)
	}
}
