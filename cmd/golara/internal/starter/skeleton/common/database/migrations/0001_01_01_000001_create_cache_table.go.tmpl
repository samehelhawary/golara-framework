package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("0001_01_01_000001_create_cache_table",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			if err := s.Create(ctx, "cache", func(t *schema.Blueprint) {
				t.String("key").Primary()
				t.MediumText("value")
				t.BigInteger("expiration").Index()
			}); err != nil {
				return err
			}
			return s.Create(ctx, "cache_locks", func(t *schema.Blueprint) {
				t.String("key").Primary()
				t.String("owner")
				t.BigInteger("expiration").Index()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			if err := s.DropIfExists(ctx, "cache"); err != nil {
				return err
			}
			return s.DropIfExists(ctx, "cache_locks")
		},
	)
}
