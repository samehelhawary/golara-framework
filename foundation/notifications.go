package foundation

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/samehelhawary/golara-framework/auth/notifications"
	"github.com/samehelhawary/golara-framework/broadcast"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/mail"
	"github.com/samehelhawary/golara-framework/notify"
	"github.com/samehelhawary/golara-framework/routing"

	// The notifications::email view that mail notifications render.
	_ "github.com/samehelhawary/golara-framework/internal/notify/views"
)

// Notifications returns the notification manager (the source framework's
// ChannelManager, the Notification facade).
func (a *App) Notifications() *notify.Manager {
	m, _ := container.Make[*notify.Manager](a.container)
	return m
}

// registerNotifications builds the notification manager with the
// application's events, bus, mailer and broadcaster, binds it, makes it
// the default of the notify package, and makes the auth notices
// (ResetPassword, VerifyEmail) the senders of reset links and
// verification notices; a provider that sets passwords.SendUsing or
// auth.SendVerificationUsing replaces them.
func (a *App) registerNotifications() {
	m := notify.NewManager(
		notify.WithEvents(a.events),
		notify.WithBus(a.bus),
		notify.WithMail(func() *mail.Manager { return a.Mail() }),
		notify.WithBroadcast(func() *broadcast.Manager { return a.broadcast }),
	)
	container.Instance(a.container, m)
	notify.SetDefault(m)
	notifications.Configure(notifications.Settings{
		URL: func(ctx context.Context) routing.URL {
			c, _ := ctx.(*http.Ctx)
			return a.URL().For(c)
		},
		ResetExpire: func() int {
			broker := config.Get[string](a.config, "auth.defaults.passwords")
			if broker == "" {
				broker = "users"
			}
			return config.Get(a.config, "auth.passwords."+broker+".expire", 60)
		},
		VerifyExpire: func() time.Duration {
			return time.Duration(config.Get(a.config, "auth.verification.expire", 60)) * time.Minute
		},
	})
	notifications.Install()
}

func notificationCommands(a *App) []console.Command {
	return []console.Command{&makeNotificationsTableCommand{app: a}}
}

// notificationsTableStub is the source framework's notifications table
// migration stub, as a Go migration (notify.Columns builds the same
// table).
const notificationsTableStub = `package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("{{ migration }}",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "notifications", func(t *schema.Blueprint) {
				t.UUID("id").Primary()
				t.String("type")
				t.Morphs("notifiable")
				t.Text("data")
				t.Timestamp("read_at").Nullable()
				t.Timestamps()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "notifications")
		},
	)
}
`

// makeNotificationsTableCommand is the source framework's
// make:notifications-table (alias notifications:table): it writes the
// migration creating the notifications table of the database channel.
type makeNotificationsTableCommand struct{ app *App }

func (*makeNotificationsTableCommand) Signature() string { return "make:notifications-table" }

func (*makeNotificationsTableCommand) Description() string {
	return "Create a migration for the notifications table"
}

func (*makeNotificationsTableCommand) Aliases() []string { return []string{"notifications:table"} }

func (c *makeNotificationsTableCommand) Handle(_ context.Context, io *console.IO) error {
	dir := c.app.DatabasePath("migrations")
	if matches, _ := filepath.Glob(filepath.Join(dir, "*_*_*_*_create_notifications_table.go")); len(matches) > 0 {
		io.Components().Error("Migration already exists.")
		return console.Exit(1)
	}
	stubs, err := os.MkdirTemp("", "golara-notifications-stub")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stubs)
	if err := os.WriteFile(filepath.Join(stubs, "migration.create.stub"), []byte(notificationsTableStub), 0o600); err != nil {
		return err
	}
	creator := &migrate.Creator{CustomStubPath: stubs, Now: c.app.migrationNow}
	if _, err := creator.Create("create_notifications_table", dir, migrate.CreateOptions{Table: "notifications", Create: true}); err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info("Migration created successfully.")
	return nil
}
