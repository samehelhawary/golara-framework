package bus

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/support/str"
)

// DatabaseBatchRepository stores batches in the source framework's
// job_batches table (BatchesColumns defines it). The options column holds
// JSON, where the source stores PHP-serialized closures: batches are not
// shared with PHP applications.
type DatabaseBatchRepository struct {
	db         queue.DBResolver
	connection string
	table      string
	now        func() time.Time
}

var _ PrunableBatchRepository = (*DatabaseBatchRepository)(nil)

// NewDatabaseBatchRepository stores batches in table on the database
// connection (the default one when empty).
func NewDatabaseBatchRepository(db queue.DBResolver, connection, table string) *DatabaseBatchRepository {
	return &DatabaseBatchRepository{db: db, connection: connection, table: table, now: time.Now}
}

// WithClock sets the clock (time.Now by default).
func (r *DatabaseBatchRepository) WithClock(now func() time.Time) *DatabaseBatchRepository {
	if now != nil {
		r.now = now
	}
	return r
}

// BatchesColumns defines the job_batches table on a Blueprint, the source
// framework's job_batches migration:
//
//	s.Create(ctx, "job_batches", bus.BatchesColumns)
func BatchesColumns(t *schema.Blueprint) {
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
}

func (r *DatabaseBatchRepository) conn() (*database.Connection, error) {
	if r.connection == "" {
		return r.db.Connection()
	}
	return r.db.Connection(r.connection)
}

func (r *DatabaseBatchRepository) query() (*query.Builder, *database.Connection, error) {
	c, err := r.conn()
	if err != nil {
		return nil, nil, err
	}
	return query.Table(c, r.table).UseWriteConnection(), c, nil
}

// Get returns batches, newest first.
func (r *DatabaseBatchRepository) Get(ctx context.Context, limit int, before string) ([]*Batch, error) {
	q, _, err := r.query()
	if err != nil {
		return nil, err
	}
	q.OrderByDesc("id")
	if limit > 0 {
		q.Limit(limit)
	}
	if before != "" {
		q.Where("id", "<", before)
	}
	recs, err := q.Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*Batch, 0, len(recs))
	for _, rec := range recs {
		b, err := toBatch(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// Find returns the batch id, or nil.
func (r *DatabaseBatchRepository) Find(ctx context.Context, id string) (*Batch, error) {
	q, _, err := r.query()
	if err != nil {
		return nil, err
	}
	rec, ok, err := q.Where("id", id).First(ctx)
	if err != nil || !ok {
		return nil, err
	}
	return toBatch(rec)
}

// Store inserts an empty batch with an ordered UUID.
func (r *DatabaseBatchRepository) Store(ctx context.Context, name string, options BatchOptions) (*Batch, error) {
	q, _, err := r.query()
	if err != nil {
		return nil, err
	}
	opts, err := json.Marshal(options)
	if err != nil {
		return nil, err
	}
	id := str.OrderedUUIDFor(ctx).String()
	if err := q.Insert(ctx, map[string]any{
		"id": id, "name": name, "total_jobs": 0, "pending_jobs": 0, "failed_jobs": 0,
		"failed_job_ids": "[]", "options": string(opts), "created_at": r.now().Unix(),
		"cancelled_at": nil, "finished_at": nil,
	}); err != nil {
		return nil, fmt.Errorf("bus: store batch: %w", err)
	}
	return r.Find(ctx, id)
}

// IncrementTotalJobs adds n pending jobs.
func (r *DatabaseBatchRepository) IncrementTotalJobs(ctx context.Context, id string, n int) error {
	q, _, err := r.query()
	if err != nil {
		return err
	}
	_, err = q.Where("id", id).Update(ctx, map[string]any{
		"total_jobs":   query.Raw("total_jobs + " + strconv.Itoa(n)),
		"pending_jobs": query.Raw("pending_jobs + " + strconv.Itoa(n)),
		"finished_at":  nil,
	})
	return err
}

// DecrementPendingJobs records a successful job.
func (r *DatabaseBatchRepository) DecrementPendingJobs(ctx context.Context, id, jobID string) (UpdatedBatchJobCounts, error) {
	return r.updateAtomic(ctx, id, func(c *UpdatedBatchJobCounts, ids []string) []string {
		c.PendingJobs--
		return slices.DeleteFunc(ids, func(s string) bool { return s == jobID })
	})
}

// IncrementFailedJobs records a failed job.
func (r *DatabaseBatchRepository) IncrementFailedJobs(ctx context.Context, id, jobID string) (UpdatedBatchJobCounts, error) {
	return r.updateAtomic(ctx, id, func(c *UpdatedBatchJobCounts, ids []string) []string {
		c.FailedJobs++
		if !slices.Contains(ids, jobID) {
			ids = append(ids, jobID)
		}
		return ids
	})
}

// updateAtomic is the source framework's updateAtomicValues: the row is
// read with a lock and updated in one transaction.
func (r *DatabaseBatchRepository) updateAtomic(ctx context.Context, id string, fn func(c *UpdatedBatchJobCounts, ids []string) []string) (UpdatedBatchJobCounts, error) {
	q, c, err := r.query()
	if err != nil {
		return UpdatedBatchJobCounts{}, err
	}
	var counts UpdatedBatchJobCounts
	err = c.Transaction(ctx, func(ctx context.Context) error {
		rec, ok, err := q.Clone().Where("id", id).LockForUpdate().First(ctx)
		if err != nil || !ok {
			return err
		}
		counts = UpdatedBatchJobCounts{PendingJobs: int(dbInt(rec.Value("pending_jobs"))), FailedJobs: int(dbInt(rec.Value("failed_jobs")))}
		var ids []string
		_ = json.Unmarshal(dbBytes(rec.Value("failed_job_ids")), &ids)
		ids = fn(&counts, ids)
		if ids == nil {
			ids = []string{}
		}
		enc, _ := json.Marshal(ids)
		_, err = q.Clone().Where("id", id).Update(ctx, map[string]any{
			"pending_jobs": counts.PendingJobs, "failed_jobs": counts.FailedJobs, "failed_job_ids": string(enc),
		})
		return err
	})
	return counts, err
}

// MarkAsFinished sets finished_at.
func (r *DatabaseBatchRepository) MarkAsFinished(ctx context.Context, id string) error {
	q, _, err := r.query()
	if err != nil {
		return err
	}
	_, err = q.Where("id", id).Update(ctx, map[string]any{"finished_at": r.now().Unix()})
	return err
}

// Cancel sets cancelled_at and finished_at.
func (r *DatabaseBatchRepository) Cancel(ctx context.Context, id string) error {
	q, _, err := r.query()
	if err != nil {
		return err
	}
	now := r.now().Unix()
	_, err = q.Where("id", id).Update(ctx, map[string]any{"cancelled_at": now, "finished_at": now})
	return err
}

// Delete removes the batch.
func (r *DatabaseBatchRepository) Delete(ctx context.Context, id string) error {
	q, _, err := r.query()
	if err != nil {
		return err
	}
	_, err = q.Where("id", id).Delete(ctx)
	return err
}

// Transaction runs fn in a database transaction.
func (r *DatabaseBatchRepository) Transaction(ctx context.Context, fn func(ctx context.Context) error) error {
	c, err := r.conn()
	if err != nil {
		return err
	}
	return c.Transaction(ctx, fn)
}

// pruneWhere deletes matching rows 1000 at a time, as the source does.
func (r *DatabaseBatchRepository) pruneWhere(ctx context.Context, where func(q *query.Builder)) (int64, error) {
	q, _, err := r.query()
	if err != nil {
		return 0, err
	}
	where(q)
	var total int64
	for {
		n, err := q.Clone().Limit(1000).Delete(ctx)
		if err != nil {
			return total, err
		}
		total += n
		if n == 0 {
			return total, nil
		}
	}
}

// Prune deletes the batches finished before before.
func (r *DatabaseBatchRepository) Prune(ctx context.Context, before time.Time) (int64, error) {
	return r.pruneWhere(ctx, func(q *query.Builder) {
		q.WhereNotNull("finished_at").Where("finished_at", "<", before.Unix())
	})
}

// PruneUnfinished deletes the unfinished batches created before before.
func (r *DatabaseBatchRepository) PruneUnfinished(ctx context.Context, before time.Time) (int64, error) {
	return r.pruneWhere(ctx, func(q *query.Builder) {
		q.WhereNull("finished_at").Where("created_at", "<", before.Unix())
	})
}

// PruneCancelled deletes the cancelled batches created before before.
func (r *DatabaseBatchRepository) PruneCancelled(ctx context.Context, before time.Time) (int64, error) {
	return r.pruneWhere(ctx, func(q *query.Builder) {
		q.WhereNotNull("cancelled_at").Where("created_at", "<", before.Unix())
	})
}

func toBatch(rec database.Record) (*Batch, error) {
	b := &Batch{
		ID:          dbStr(rec.Value("id")),
		Name:        dbStr(rec.Value("name")),
		TotalJobs:   int(dbInt(rec.Value("total_jobs"))),
		PendingJobs: int(dbInt(rec.Value("pending_jobs"))),
		FailedJobs:  int(dbInt(rec.Value("failed_jobs"))),
		CreatedAt:   time.Unix(dbInt(rec.Value("created_at")), 0),
		CancelledAt: dbTime(rec.Value("cancelled_at")),
		FinishedAt:  dbTime(rec.Value("finished_at")),
	}
	if err := json.Unmarshal(dbBytes(rec.Value("failed_job_ids")), &b.FailedJobIDs); err != nil || b.FailedJobIDs == nil {
		b.FailedJobIDs = []string{}
	}
	if opts := dbBytes(rec.Value("options")); len(opts) > 0 {
		// The source framework returns no options for ones it cannot read.
		_ = json.Unmarshal(opts, &b.Options)
	}
	return b, nil
}

func dbBytes(v any) []byte {
	switch t := v.(type) {
	case []byte:
		return t
	case string:
		return []byte(t)
	}
	return nil
}

func dbStr(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	}
	return fmt.Sprint(v)
}

func dbInt(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case int32:
		return int64(t)
	case int:
		return int64(t)
	case float64:
		return int64(t)
	case []byte:
		n, _ := strconv.ParseInt(string(t), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	}
	return 0
}

func dbTime(v any) *time.Time {
	if v == nil {
		return nil
	}
	t := time.Unix(dbInt(v), 0)
	return &t
}
