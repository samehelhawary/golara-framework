package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("0001_01_01_000002_create_jobs_table",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			if err := s.Create(ctx, "jobs", func(t *schema.Blueprint) {
				t.ID()
				t.String("queue").Index()
				t.LongText("payload")
				t.UnsignedTinyInteger("attempts")
				t.UnsignedInteger("reserved_at").Nullable()
				t.UnsignedInteger("available_at")
				t.UnsignedInteger("created_at")
			}); err != nil {
				return err
			}
			if err := s.Create(ctx, "job_batches", func(t *schema.Blueprint) {
				t.String("id").Primary()
				t.String("name")
				t.Integer("total_jobs")
				t.Integer("pending_jobs")
				t.Integer("failed_jobs")
				t.LongText("failed_job_ids")
				t.MediumText("options").Nullable()
				t.Integer("cancelled_at").Nullable()
				t.Integer("created_at")
				t.Integer("finished_at").Nullable()
			}); err != nil {
				return err
			}
			return s.Create(ctx, "failed_jobs", func(t *schema.Blueprint) {
				t.ID()
				t.String("uuid").Unique()
				t.Text("connection")
				t.Text("queue")
				t.LongText("payload")
				t.LongText("exception")
				t.Timestamp("failed_at").UseCurrent()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			for _, table := range []string{"jobs", "job_batches", "failed_jobs"} {
				if err := s.DropIfExists(ctx, table); err != nil {
					return err
				}
			}
			return nil
		},
	)
}
