package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// DBResolver resolves database connections; *database.Manager is one.
type DBResolver interface {
	Connection(name ...string) (*database.Connection, error)
}

// failedDateFormat is the format failed_at is written in (PHP's
// Y-m-d H:i:s), so that comparisons work on every database.
const failedDateFormat = "2006-01-02 15:04:05"

// DatabaseFailedJobProvider stores failed jobs in a database table: the
// source framework's DatabaseFailedJobProvider (ids are the row ids) and,
// with UUIDs, its DatabaseUuidFailedJobProvider (ids are the jobs'
// UUIDs, kept in a uuid column). FailedJobsColumns defines the table.
type DatabaseFailedJobProvider struct {
	db         DBResolver
	connection string
	table      string
	uuids      bool
	now        func() time.Time
}

// NewDatabaseFailedJobProvider stores failed jobs in table on the
// database connection (the default one when empty), identified by row id.
func NewDatabaseFailedJobProvider(db DBResolver, connection, table string) *DatabaseFailedJobProvider {
	return &DatabaseFailedJobProvider{db: db, connection: connection, table: table, now: time.Now}
}

// NewDatabaseUUIDFailedJobProvider stores failed jobs in table on the
// database connection, identified by the job's UUID.
func NewDatabaseUUIDFailedJobProvider(db DBResolver, connection, table string) *DatabaseFailedJobProvider {
	p := NewDatabaseFailedJobProvider(db, connection, table)
	p.uuids = true
	return p
}

// WithClock sets the provider's clock (time.Now by default).
func (p *DatabaseFailedJobProvider) WithClock(now func() time.Time) *DatabaseFailedJobProvider {
	if now != nil {
		p.now = now
	}
	return p
}

// FailedJobsColumns defines the failed_jobs table on a Blueprint, the
// source framework's failed_jobs migration:
//
//	s.Create(ctx, "failed_jobs", queue.FailedJobsColumns)
func FailedJobsColumns(t *schema.Blueprint) {
	t.ID()
	t.String("uuid").Unique()
	t.String("connection")
	t.String("queue")
	t.LongText("payload")
	t.LongText("exception")
	t.Timestamp("failed_at").UseCurrent()
	t.Index([]string{"connection", "queue", "failed_at"})
}

func (p *DatabaseFailedJobProvider) query() (*query.Builder, error) {
	var (
		conn *database.Connection
		err  error
	)
	if p.connection == "" {
		conn, err = p.db.Connection()
	} else {
		conn, err = p.db.Connection(p.connection)
	}
	if err != nil {
		return nil, err
	}
	return query.Table(conn, p.table).UseWriteConnection(), nil
}

// idColumn is the column ids are read from and matched against.
func (p *DatabaseFailedJobProvider) idColumn() string {
	if p.uuids {
		return "uuid"
	}
	return "id"
}

// Log inserts the failed job.
func (p *DatabaseFailedJobProvider) Log(ctx context.Context, connection, queue string, payload []byte, err error) (string, error) {
	q, qerr := p.query()
	if qerr != nil {
		return "", qerr
	}
	row := map[string]any{
		"connection": connection,
		"queue":      queue,
		"payload":    string(payload),
		"exception":  FormatException(err),
		"failed_at":  p.now().Format(failedDateFormat),
	}
	if p.uuids {
		uuid := payloadUUID(payload)
		row["uuid"] = uuid
		if ierr := q.Insert(ctx, row); ierr != nil {
			return "", fmt.Errorf("queue: log failed job: %w", ierr)
		}
		return uuid, nil
	}
	id, ierr := q.InsertGetID(ctx, row)
	if ierr != nil {
		return "", fmt.Errorf("queue: log failed job: %w", ierr)
	}
	return strconv.FormatInt(id, 10), nil
}

// IDs returns the ids, newest first.
func (p *DatabaseFailedJobProvider) IDs(ctx context.Context, queue string) ([]string, error) {
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	if queue != "" {
		q.Where("queue", queue)
	}
	vals, err := q.OrderBy("id", "desc").Pluck(ctx, p.idColumn())
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(vals))
	for i, v := range vals {
		ids[i] = dbString(v)
	}
	return ids, nil
}

// All returns the failed jobs, newest first.
func (p *DatabaseFailedJobProvider) All(ctx context.Context) ([]FailedJob, error) {
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	recs, err := q.OrderBy("id", "desc").Get(ctx)
	if err != nil {
		return nil, err
	}
	jobs := make([]FailedJob, len(recs))
	for i, r := range recs {
		jobs[i] = p.record(r)
	}
	return jobs, nil
}

// Find returns the failed job id, or nil.
func (p *DatabaseFailedJobProvider) Find(ctx context.Context, id string) (*FailedJob, error) {
	if !p.validID(id) {
		return nil, nil
	}
	q, err := p.query()
	if err != nil {
		return nil, err
	}
	r, ok, err := q.Where(p.idColumn(), p.idValue(id)).First(ctx)
	if err != nil || !ok {
		return nil, err
	}
	j := p.record(r)
	return &j, nil
}

// Forget deletes the failed job id.
func (p *DatabaseFailedJobProvider) Forget(ctx context.Context, id string) (bool, error) {
	if !p.validID(id) {
		return false, nil
	}
	q, err := p.query()
	if err != nil {
		return false, err
	}
	n, err := q.Where(p.idColumn(), p.idValue(id)).Delete(ctx)
	return n > 0, err
}

// Flush deletes the jobs that failed at least hours ago, of queue.
func (p *DatabaseFailedJobProvider) Flush(ctx context.Context, hours int, queue string) error {
	q, err := p.query()
	if err != nil {
		return err
	}
	if hours > 0 {
		q.Where("failed_at", "<=", p.now().Add(-time.Duration(hours)*time.Hour).Format(failedDateFormat))
	}
	if queue != "" {
		q.Where("queue", queue)
	}
	_, err = q.Delete(ctx)
	return err
}

// Prune deletes the jobs that failed before before, 1,000 at a time.
func (p *DatabaseFailedJobProvider) Prune(ctx context.Context, before time.Time) (int64, error) {
	var total int64
	for {
		q, err := p.query()
		if err != nil {
			return total, err
		}
		n, err := q.Where("failed_at", "<", before.Format(failedDateFormat)).Limit(1000).Delete(ctx)
		total += n
		if err != nil || n == 0 {
			return total, err
		}
	}
}

// Count counts the failed jobs of connection and queue.
func (p *DatabaseFailedJobProvider) Count(ctx context.Context, connection, queue string) (int64, error) {
	q, err := p.query()
	if err != nil {
		return 0, err
	}
	if connection != "" {
		q.Where("connection", connection)
	}
	if queue != "" {
		q.Where("queue", queue)
	}
	return q.Count(ctx)
}

// validID reports whether id can name a row: row ids are integers, and
// some databases reject comparing other text with them.
func (p *DatabaseFailedJobProvider) validID(id string) bool {
	if p.uuids {
		return true
	}
	_, err := strconv.ParseInt(id, 10, 64)
	return err == nil
}

// idValue is id as matched against the id column: a number for row ids.
func (p *DatabaseFailedJobProvider) idValue(id string) any {
	if p.uuids {
		return id
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	return n
}

func (p *DatabaseFailedJobProvider) record(r database.Record) FailedJob {
	id := dbString(r.Value("id"))
	if p.uuids {
		id = dbString(r.Value("uuid"))
	}
	return FailedJob{
		ID:         id,
		Connection: dbString(r.Value("connection")),
		Queue:      dbString(r.Value("queue")),
		Payload:    []byte(dbString(r.Value("payload"))),
		Exception:  dbString(r.Value("exception")),
		FailedAt:   dbTime(r.Value("failed_at"), p.now().Location()),
	}
}

// payloadUUID is the uuid of a job payload.
func payloadUUID(payload []byte) string {
	var p struct {
		UUID string `json:"uuid"`
	}
	_ = json.Unmarshal(payload, &p)
	return p.UUID
}

func dbString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case time.Time:
		return t.Format(failedDateFormat)
	}
	return fmt.Sprint(v)
}

// dbTime reads a timestamp column, which drivers return as a time.Time or
// as text. The column has no time zone: its wall clock is read in loc, the
// zone of the clock that wrote it.
func dbTime(v any, loc *time.Location) time.Time {
	switch t := v.(type) {
	case time.Time:
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), loc)
	case []byte:
		return dbTime(string(t), loc)
	case string:
		for _, layout := range []string{failedDateFormat, "2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999Z07:00", "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02T15:04:05"} {
			if tm, err := time.ParseInLocation(layout, t, loc); err == nil {
				return tm
			}
		}
	case int64:
		return time.Unix(t, 0)
	}
	return time.Time{}
}
