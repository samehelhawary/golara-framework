// Package migrations holds the application's database migrations. Each
// file registers its migration when the package is imported (bootstrap
// does); "golara make:migration" adds new ones.
package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("0001_01_01_000000_create_users_table",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			if err := s.Create(ctx, "users", func(t *schema.Blueprint) {
				t.ID()
				t.String("name")
				t.String("email").Unique()
				t.Timestamp("email_verified_at").Nullable()
				t.String("password")
				t.RememberToken()
				t.Timestamps()
			}); err != nil {
				return err
			}
			if err := s.Create(ctx, "password_reset_tokens", func(t *schema.Blueprint) {
				t.String("email").Primary()
				t.String("token")
				t.Timestamp("created_at").Nullable()
			}); err != nil {
				return err
			}
			return s.Create(ctx, "sessions", func(t *schema.Blueprint) {
				t.String("id").Primary()
				t.ForeignID("user_id").Nullable().Index()
				t.String("ip_address", 45).Nullable()
				t.Text("user_agent").Nullable()
				t.LongText("payload")
				t.Integer("last_activity").Index()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			for _, table := range []string{"users", "password_reset_tokens", "sessions"} {
				if err := s.DropIfExists(ctx, table); err != nil {
					return err
				}
			}
			return nil
		},
	)
}
